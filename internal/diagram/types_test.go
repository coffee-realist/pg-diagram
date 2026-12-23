package diagram

import "testing"

func TestShortType(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"character varying(255)", "varchar(255)"},
		{"character varying", "varchar"},
		{"character(2)", "char(2)"},
		{"timestamp with time zone", "timestamptz"},
		{"timestamp(3) with time zone", "timestamptz(3)"},
		{"timestamp without time zone[]", "timestamp[]"},
		{"time with time zone", "timetz"},
		{"double precision", "float8"},
		{"bit varying(8)", "varbit(8)"},
		{"numeric(12,2)", "numeric(12,2)"},
		{"public.order_status", "public.order_status"},
		{"text[][]", "text[][]"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := shortType(tt.in); got != tt.want {
				t.Errorf("shortType(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
