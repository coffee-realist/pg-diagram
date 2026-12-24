package diagram

import (
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func TestIsGeneratedFKName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		table, name string
		cols        []string
		want        bool
	}{
		{"orders", "orders_user_id_fkey", []string{"user_id"}, true},
		{"orders", "orders_user_id_fkey1", []string{"user_id"}, true},
		{"items", "items_order_id_line_no_fkey", []string{"order_id", "line_no"}, true},
		{"orders", "fk_orders_customer", []string{"user_id"}, false},
		{"orders", "orders_customer_fkey", []string{"user_id"}, false},
		{"a_very_long_table_name_for_testing_truncation", "a_very_long_table_name_for_testing_truncation_some_long_col_fkey",
			[]string{"some_long_column_name"}, true},
	}
	for _, tt := range tests {
		got := isGeneratedFKName(tt.table, schema.ForeignKey{Name: tt.name, Columns: tt.cols})
		if got != tt.want {
			t.Errorf("isGeneratedFKName(%q, %q) = %v, want %v", tt.table, tt.name, got, tt.want)
		}
	}
}
