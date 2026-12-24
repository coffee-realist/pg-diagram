package pgparser

import (
	"slices"
	"testing"
)

func TestSplitStatements(t *testing.T) {
	t.Parallel()
	for _, c := range splitCases {
		got, err := splitStatements(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	for _, in := range splitErrors {
		if _, err := splitStatements(in); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}
