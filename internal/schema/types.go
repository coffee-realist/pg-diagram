package schema

import "strings"

// UnquoteType returns a column type in the model's spelling: format_type
// quotes identifiers that need it ("Mood", "Billing".status), the SQL dump
// source sees them unquoted, and the model keeps them unquoted (Mood,
// Billing.status) so that both sources agree and enum lookups work. The
// internal one-byte type stays "char", quoted as format_type prints it, to
// tell it from character(1).
func UnquoteType(t string) string {
	if !strings.Contains(t, `"`) || strings.TrimSuffix(t, "[]") == `"char"` {
		return t
	}
	var b strings.Builder
	b.Grow(len(t))
	for i := 0; i < len(t); i++ {
		if t[i] != '"' {
			b.WriteByte(t[i])
			continue
		}
		// A quoted identifier; "" inside stands for one quote.
		for i++; i < len(t); i++ {
			if t[i] == '"' {
				if i+1 < len(t) && t[i+1] == '"' {
					i++
				} else {
					break
				}
			}
			b.WriteByte(t[i])
		}
	}
	return b.String()
}
