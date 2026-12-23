package diagram

import "strings"

// typeAliases maps the long names PostgreSQL prints to the short names
// developers write. Longer prefixes come first.
var typeAliases = []struct{ long, short string }{
	{"timestamp without time zone", "timestamp"},
	{"timestamp with time zone", "timestamptz"},
	{"time without time zone", "time"},
	{"time with time zone", "timetz"},
	{"character varying", "varchar"},
	{"bit varying", "varbit"},
	{"character", "char"},
	{"double precision", "float8"},
}

// shortType returns the compact spelling of a column type for display:
// "character varying(64)" becomes "varchar(64)", "timestamp(3) with time
// zone" becomes "timestamptz(3)". Unknown types are returned unchanged.
func shortType(t string) string {
	arr := ""
	base := t
	for strings.HasSuffix(base, "[]") {
		arr += "[]"
		base = strings.TrimSuffix(base, "[]")
	}
	// A precision may sit inside: "timestamp(3) with time zone".
	mod := ""
	if i := strings.IndexByte(base, '('); i >= 0 {
		if j := strings.IndexByte(base[i:], ')'); j >= 0 {
			mod = base[i : i+j+1]
			base = base[:i] + base[i+j+1:]
		}
	}
	for _, a := range typeAliases {
		if base == a.long {
			return a.short + mod + arr
		}
	}
	return t
}
