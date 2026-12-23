package schema

import "testing"

func TestUnquoteType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
	}{
		{"integer", "integer"},
		{"character varying(20)[]", "character varying(20)[]"},
		{`"Mood"`, "Mood"},
		{`"Mood"[]`, "Mood[]"},
		{`"Billing".status`, "Billing.status"},
		{`"Odd ""Name"""."T"(3)`, `Odd "Name".T(3)`},
		{`"char"`, `"char"`},
		{`"char"[]`, `"char"[]`},
		{`s."char"`, "s.char"},
		{`"unterminated`, "unterminated"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := UnquoteType(tt.in); got != tt.want {
				t.Errorf("UnquoteType(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
