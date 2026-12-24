package diagram_test

import (
	"fmt"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
)

// checkEnum checks that every listed value parses and prints back.
func checkEnum[T fmt.Stringer](t *testing.T, values []string, parse func(string) (T, error)) {
	t.Helper()
	for _, v := range values {
		got, err := parse(v)
		if err != nil {
			t.Errorf("parse %q: %v", v, err)
			continue
		}
		if got.String() != v {
			t.Errorf("parse(%q).String() = %q", v, got.String())
		}
	}
	if _, err := parse("bogus"); err == nil {
		t.Error(`parse("bogus") returned no error`)
	}
}

func TestParseEnums(t *testing.T) {
	t.Parallel()
	t.Run("columns", func(t *testing.T) {
		t.Parallel()
		checkEnum(t, diagram.ColumnModeValues(), diagram.ParseColumnMode)
	})
	t.Run("indexes", func(t *testing.T) {
		t.Parallel()
		checkEnum(t, diagram.IndexModeValues(), diagram.ParseIndexMode)
	})
	t.Run("labels", func(t *testing.T) {
		t.Parallel()
		checkEnum(t, diagram.LabelModeValues(), diagram.ParseLabelMode)
	})
	t.Run("notation", func(t *testing.T) {
		t.Parallel()
		checkEnum(t, diagram.NotationValues(), diagram.ParseNotation)
	})
}

func TestParseEnums_Forms(t *testing.T) {
	t.Parallel()
	parseColumns := func(s string) (fmt.Stringer, error) { return diagram.ParseColumnMode(s) }
	parseNotation := func(s string) (fmt.Stringer, error) { return diagram.ParseNotation(s) }
	tests := []struct {
		name  string
		parse func(string) (fmt.Stringer, error)
		in    string
		want  string
	}{
		{"case and spaces", parseColumns, " Keys ", "keys"},
		{"crows-foot alias", parseNotation, "crows-foot", "crowsfoot"},
		{"crowfoot alias", parseNotation, "crowfoot", "crowsfoot"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := tt.parse(tt.in)
			if err != nil || got.String() != tt.want {
				t.Errorf("parse(%q) = %v, %v; want %s", tt.in, got, err, tt.want)
			}
		})
	}
	if s := diagram.ColumnMode(0).String(); s != "ColumnMode(0)" {
		t.Errorf("String of an invalid value = %q", s)
	}
	if d := diagram.ColumnModeValues()[0]; d != "all" {
		t.Errorf("default column mode listed first = %q", d)
	}
}
