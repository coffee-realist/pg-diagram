// Package schema is the source-independent model of a PostgreSQL schema:
// relations (tables, views, ...), their columns, keys, references and indexes.
// Sources (SQL dumps, catalog JSON) produce it; the diagram builder consumes it.
package schema

import (
	"fmt"
	"strings"
)

// Kind is the kind of a relation.
type Kind int

// Relation kinds. KindUnknown is the zero value and never appears in a
// valid schema.
const (
	KindUnknown Kind = iota
	KindTable
	KindPartitionedTable
	KindView
	KindMaterializedView
	KindForeignTable
)

// String returns the lower-case PostgreSQL name of the kind.
func (k Kind) String() string {
	switch k {
	case KindTable:
		return "table"
	case KindPartitionedTable:
		return "partitioned table"
	case KindView:
		return "view"
	case KindMaterializedView:
		return "materialized view"
	case KindForeignTable:
		return "foreign table"
	default:
		return "unknown"
	}
}

// IsView reports whether the relation is defined by a query.
func (k Kind) IsView() bool { return k == KindView || k == KindMaterializedView }

var kindTokens = map[Kind]string{
	KindTable:            "table",
	KindPartitionedTable: "partitioned_table",
	KindView:             "view",
	KindMaterializedView: "materialized_view",
	KindForeignTable:     "foreign_table",
}

// MarshalText encodes the kind as a snake_case token for the JSON format.
func (k Kind) MarshalText() ([]byte, error) {
	if s, ok := kindTokens[k]; ok {
		return []byte(s), nil
	}
	return nil, fmt.Errorf("schema: unknown relation kind %d", int(k))
}

// UnmarshalText decodes a token written by MarshalText.
func (k *Kind) UnmarshalText(b []byte) error {
	for kind, s := range kindTokens {
		if s == string(b) {
			*k = kind
			return nil
		}
	}
	return fmt.Errorf("schema: unknown relation kind %q", b)
}

// Name is a schema-qualified relation name. Schema is never empty once a
// source has resolved it ("public" by default).
type Name struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
}

// String returns "schema.name".
func (n Name) String() string { return n.Schema + "." + n.Name }

// Display returns the name without the schema when it is "public".
func (n Name) Display() string {
	if n.Schema == "" || n.Schema == "public" {
		return n.Name
	}
	return n.String()
}

// Schema is a whole parsed database schema.
type Schema struct {
	Relations []*Relation `json:"relations"`
	// Enums maps "schema.type" to its labels; used to annotate columns.
	Enums map[string][]string `json:"enums,omitempty"`
	// Migrations is the history the schema was built from, oldest first,
	// when it was read from a migrations directory.
	Migrations []Migration `json:"migrations,omitempty"`
}

// Relation returns the relation with the given name, or nil.
func (s *Schema) Relation(n Name) *Relation {
	for _, r := range s.Relations {
		if r.Name == n {
			return r
		}
	}
	return nil
}

// Relation is a table, a view or another relation shown as a box.
type Relation struct {
	Name    Name     `json:"name"`
	Kind    Kind     `json:"kind"`
	Comment string   `json:"comment,omitempty"`
	Columns []Column `json:"columns"`
	// PrimaryKey lists the column names of the primary key in key order.
	PrimaryKey  []string     `json:"primaryKey,omitempty"`
	Uniques     []Unique     `json:"uniques,omitempty"`
	ForeignKeys []ForeignKey `json:"foreignKeys,omitempty"`
	Indexes     []Index      `json:"indexes,omitempty"`
	// DependsOn lists the relations a view selects from, sorted, without duplicates.
	DependsOn []Name `json:"dependsOn,omitempty"`
	// PartitionOf names the parent of a partition; Inherits the parents of
	// an inheriting table.
	PartitionOf *Name  `json:"partitionOf,omitempty"`
	Inherits    []Name `json:"inherits,omitempty"`
}

// Column returns the index of the named column, or -1.
func (r *Relation) Column(name string) int {
	for i := range r.Columns {
		if r.Columns[i].Name == name {
			return i
		}
	}
	return -1
}

// IsPrimaryKey reports whether the column is part of the primary key.
func (r *Relation) IsPrimaryKey(col string) bool { return contains(r.PrimaryKey, col) }

// IsForeignKey reports whether the column takes part in a foreign key.
func (r *Relation) IsForeignKey(col string) bool {
	for _, fk := range r.ForeignKeys {
		if contains(fk.Columns, col) {
			return true
		}
	}
	return false
}

// IsUnique reports whether the column alone is unique: a one-column unique
// constraint or unique index, or a one-column primary key.
func (r *Relation) IsUnique(col string) bool {
	if len(r.PrimaryKey) == 1 && r.PrimaryKey[0] == col {
		return true
	}
	for _, u := range r.Uniques {
		if len(u.Columns) == 1 && u.Columns[0] == col {
			return true
		}
	}
	for _, ix := range r.Indexes {
		if ix.Unique && ix.Predicate == "" && len(ix.Columns) == 1 && ix.Columns[0] == col {
			return true
		}
	}
	return false
}

// IsIndexed reports whether the column is the leading column of some index,
// the primary key or a unique constraint.
func (r *Relation) IsIndexed(col string) bool {
	if len(r.PrimaryKey) > 0 && r.PrimaryKey[0] == col {
		return true
	}
	for _, u := range r.Uniques {
		if len(u.Columns) > 0 && u.Columns[0] == col {
			return true
		}
	}
	for _, ix := range r.Indexes {
		if len(ix.Columns) > 0 && ix.Columns[0] == col {
			return true
		}
	}
	return false
}

// Column is a column of a relation.
type Column struct {
	Name string `json:"name"`
	// Type is the type as PostgreSQL's format_type prints it: "integer",
	// "character varying(255)", "timestamp with time zone", "text[]",
	// "billing.order_status" (types of public are unqualified), except that
	// identifiers are never quoted: "Billing.Mood", not "\"Billing\".\"Mood\"".
	// See UnquoteType.
	Type    string `json:"type"`
	NotNull bool   `json:"notNull,omitempty"`
	Default string `json:"default,omitempty"`
	// Generated holds the expression of a GENERATED ALWAYS AS column, or
	// "identity" for an identity column.
	Generated string `json:"generated,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

// Unique is a UNIQUE constraint.
type Unique struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
}

// ForeignKey is a FOREIGN KEY constraint of the relation that owns it.
type ForeignKey struct {
	Name     string   `json:"name"`
	Columns  []string `json:"columns"`
	RefTable Name     `json:"refTable"`
	// RefColumns pairs with Columns one to one. It is empty when the
	// referenced key is unknown: a SQL dump wrote "REFERENCES t" and t is
	// missing or has no primary key of the right width.
	RefColumns []string `json:"refColumns"`
	// OnDelete and OnUpdate are "" for NO ACTION, else "CASCADE", "SET NULL",
	// "SET DEFAULT" or "RESTRICT".
	OnDelete string `json:"onDelete,omitempty"`
	OnUpdate string `json:"onUpdate,omitempty"`
}

// Index is an index that is not the implicit index of a primary key or
// unique constraint.
type Index struct {
	Name   string `json:"name"`
	Unique bool   `json:"unique,omitempty"`
	// Method is the access method: "btree", "gin", "gist", "hash", "brin", ...
	Method string `json:"method"`
	// Columns holds column names, or deparsed expressions for expression
	// keys such as "lower(email)".
	Columns []string `json:"columns"`
	// Include lists the INCLUDE columns of a covering index.
	Include   []string `json:"include,omitempty"`
	Predicate string   `json:"predicate,omitempty"`
}

// Definition returns a compact one-line description such as
// "UNIQUE btree (lower(email)) INCLUDE (id) WHERE deleted_at IS NULL".
func (ix Index) Definition() string {
	var b strings.Builder
	if ix.Unique {
		b.WriteString("UNIQUE ")
	}
	b.WriteString(ix.Method)
	b.WriteString(" (")
	b.WriteString(strings.Join(ix.Columns, ", "))
	b.WriteString(")")
	if len(ix.Include) > 0 {
		b.WriteString(" INCLUDE (")
		b.WriteString(strings.Join(ix.Include, ", "))
		b.WriteString(")")
	}
	if ix.Predicate != "" {
		b.WriteString(" WHERE ")
		b.WriteString(ix.Predicate)
	}
	return b.String()
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
