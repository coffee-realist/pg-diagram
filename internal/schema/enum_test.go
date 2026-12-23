package schema

import (
	"slices"
	"testing"
)

func TestEnumLabels(t *testing.T) {
	t.Parallel()
	s := &Schema{Enums: map[string][]string{
		"public.mood":   {"sad", "happy"},
		"billing.state": {"open"},
		"public.Mood":   {"a"},
		"Billing.State": {"b"},
	}}
	tests := []struct {
		typ  string
		want []string
	}{
		{"mood", []string{"sad", "happy"}},
		{"public.mood", []string{"sad", "happy"}},
		{"mood[]", []string{"sad", "happy"}},
		{"billing.state", []string{"open"}},
		{"state", nil},
		{"integer", nil},
		{"", nil},
		{`"Mood"`, []string{"a"}},
		{`"Mood"[]`, []string{"a"}},
		{"Mood", []string{"a"}},
		{`"Billing"."State"`, []string{"b"}},
		{"Billing.State", []string{"b"}},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			t.Parallel()
			if got := s.EnumLabels(tt.typ); !slices.Equal(got, tt.want) {
				t.Errorf("EnumLabels(%q) = %v, want %v", tt.typ, got, tt.want)
			}
		})
	}
}
