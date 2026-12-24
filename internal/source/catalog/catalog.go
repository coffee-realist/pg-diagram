// Package catalog reads the JSON document printed by the introspection query
// Query, run against a live database with psql. The document is
// schema.Schema encoded with its JSON tags.
package catalog

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

// Query is the SQL that prints the JSON document for all user schemas of the
// current database: psql -XAtq -f query.sql > schema.json.
//
//go:embed query.sql
var Query string

// Parse decodes and validates a catalog JSON document. Column types are
// unquoted as the model spells them (schema.UnquoteType).
func Parse(src []byte) (*schema.Schema, error) {
	dec := json.NewDecoder(bytes.NewReader(src))
	var s schema.Schema
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("catalog: decode: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("catalog: unexpected data after the JSON document")
	}
	if err := validate(&s); err != nil {
		return nil, err
	}
	for _, r := range s.Relations {
		for i := range r.Columns {
			r.Columns[i].Type = schema.UnquoteType(r.Columns[i].Type)
		}
	}
	slices.SortFunc(s.Relations, func(a, b *schema.Relation) int {
		return cmp.Or(cmp.Compare(a.Name.Schema, b.Name.Schema), cmp.Compare(a.Name.Name, b.Name.Name))
	})
	return &s, nil
}

// validate checks what the diagram relies on: named relations of a known
// kind, named columns, and foreign keys whose column lists are well-formed.
// References to relations missing from the document, and foreign keys whose
// referenced columns are unknown (empty), are allowed; the diagram draws what
// it can of them.
func validate(s *schema.Schema) error {
	if s.Relations == nil {
		return errors.New(`catalog: no "relations" array: not a pgdiagram catalog document`)
	}
	seen := make(map[schema.Name]bool, len(s.Relations))
	for i, r := range s.Relations {
		if r == nil {
			return fmt.Errorf("catalog: relation %d is null", i)
		}
		if err := validName(r.Name); err != nil {
			return fmt.Errorf("catalog: relation %d: %w", i, err)
		}
		if seen[r.Name] {
			return fmt.Errorf("catalog: relation %s appears twice", r.Name)
		}
		seen[r.Name] = true
		if r.Kind == schema.KindUnknown {
			return fmt.Errorf("catalog: relation %s: missing kind", r.Name)
		}
		if r.Columns == nil {
			r.Columns = []schema.Column{}
		}
		if err := validateRelation(r); err != nil {
			return fmt.Errorf("catalog: relation %s: %w", r.Name, err)
		}
	}
	return nil
}

func validateRelation(r *schema.Relation) error {
	cols := make(map[string]bool, len(r.Columns))
	for j, c := range r.Columns {
		if c.Name == "" {
			return fmt.Errorf("column %d has no name", j)
		}
		cols[c.Name] = true
	}
	for _, k := range r.PrimaryKey {
		if !cols[k] {
			return fmt.Errorf("primary key column %q does not exist", k)
		}
	}
	for _, u := range r.Uniques {
		if len(u.Columns) == 0 {
			return fmt.Errorf("unique constraint %q has no columns", u.Name)
		}
	}
	for _, fk := range r.ForeignKeys {
		if fk.Name == "" {
			return errors.New("foreign key without a name")
		}
		if err := validName(fk.RefTable); err != nil {
			return fmt.Errorf("foreign key %s: %w", fk.Name, err)
		}
		// Empty RefColumns means the referenced key is unknown; see
		// schema.ForeignKey.
		if len(fk.Columns) == 0 || len(fk.RefColumns) > 0 && len(fk.Columns) != len(fk.RefColumns) {
			return fmt.Errorf("foreign key %s: %d columns refer to %d columns",
				fk.Name, len(fk.Columns), len(fk.RefColumns))
		}
		for _, c := range fk.Columns {
			if !cols[c] {
				return fmt.Errorf("foreign key %s: column %q does not exist", fk.Name, c)
			}
		}
		if slices.Contains(fk.RefColumns, "") {
			return fmt.Errorf("foreign key %s: empty referenced column", fk.Name)
		}
	}
	for _, ix := range r.Indexes {
		if ix.Name == "" {
			return errors.New("index without a name")
		}
	}
	for _, d := range r.DependsOn {
		if err := validName(d); err != nil {
			return fmt.Errorf("dependency: %w", err)
		}
	}
	if r.PartitionOf != nil {
		if err := validName(*r.PartitionOf); err != nil {
			return fmt.Errorf("partition parent: %w", err)
		}
	}
	for _, n := range r.Inherits {
		if err := validName(n); err != nil {
			return fmt.Errorf("inherited parent: %w", err)
		}
	}
	return nil
}

func validName(n schema.Name) error {
	if n.Schema == "" || n.Name == "" {
		return fmt.Errorf("incomplete name %q", n.String())
	}
	return nil
}
