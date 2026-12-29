package migrations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func files(m map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, data := range m {
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
	}
	return fsys
}

func paths(fs []file) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.path
	}
	return out
}

func TestList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"golang-migrate: numeric order, down skipped", map[string]string{
			"10_c.up.sql": "", "2_b.up.sql": "", "1_a.up.sql": "", "1_a.down.sql": "", "README.md": "", ".hidden.sql": "",
		}, []string{"1_a.up.sql", "2_b.up.sql", "10_c.up.sql"}},
		{"plain files and timestamps", map[string]string{
			"20240102000000_b.sql": "", "20240101000000_a.sql": "", "atlas.sum": "", "x_undo.sql": "", "x-rollback.sql": "",
		}, []string{"20240101000000_a.sql", "20240102000000_b.sql"}},
		{"flyway: versions, then repeatable, undo skipped", map[string]string{
			"V1_10__d.sql": "", "V1_2__c.sql": "", "V1__a.sql": "", "U1__a.sql": "", "R__views.sql": "", "R__a_funcs.sql": "",
		}, []string{"V1__a.sql", "V1_2__c.sql", "V1_10__d.sql", "R__a_funcs.sql", "R__views.sql"}},
		{"one directory per migration", map[string]string{
			"20210102000000_b/migration.sql": "", "20210101000000_a/migration.sql": "", "migration_lock.toml": "",
			"2020-01-01-000000_init/up.sql": "", "2020-01-01-000000_init/down.sql": "", "empty/notes.txt": "",
		}, []string{"2020-01-01-000000_init/up.sql", "20210101000000_a/migration.sql", "20210102000000_b/migration.sql"}},
		{"sqitch plan order", map[string]string{
			"sqitch.plan": "%syntax-version=1.0.0\n%project=shop\n\nusers 2024-01-01T00:00:00Z A <a@example.com> # users\n" +
				"@v1.0 2024-01-02T00:00:00Z A <a@example.com>\n# comment\norders [users] 2024-01-03T00:00:00Z A <a@example.com>\n",
			"deploy/orders.sql": "", "deploy/users.sql": "", "revert/users.sql": "",
		}, []string{"deploy/users.sql", "deploy/orders.sql"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := list(files(tt.files))
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			if !slices.Equal(paths(got), tt.want) {
				t.Errorf("list = %q, want %q", paths(got), tt.want)
			}
		})
	}
}

func TestListNames(t *testing.T) {
	t.Parallel()
	got, err := list(files(map[string]string{
		"0042_add_invoice_status.up.sql": "", "V1_2__Add__users.sql": "", "R__refresh_views.sql": "", "init.sql": "",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, f := range got {
		labels = append(labels, f.version+"|"+f.name)
	}
	want := []string{"|init", "0042|add invoice status", "1.2|Add users", "R|refresh views"}
	slices.Sort(labels)
	slices.Sort(want)
	if !slices.Equal(labels, want) {
		t.Errorf("versions and names = %q, want %q", labels, want)
	}
}

func TestListErrors(t *testing.T) {
	t.Parallel()
	if _, err := list(files(map[string]string{"README.md": "", "0001_a.down.sql": ""})); !errors.Is(err, ErrNoMigrations) {
		t.Errorf("no up files: err = %v, want ErrNoMigrations", err)
	}
	if _, err := list(files(map[string]string{"sqitch.plan": "missing 2024-01-01T00:00:00Z A <a@example.com>\n"})); err == nil {
		t.Error("sqitch.plan naming a missing file: no error")
	}
}

func TestNaturalCompare(t *testing.T) {
	t.Parallel()
	ordered := []string{"", "1", "1.2", "1.10", "2", "002_a", "10", "a", "a2", "a10", "b"}
	for i := 1; i < len(ordered); i++ {
		if c := naturalCompare(ordered[i-1], ordered[i]); c >= 0 {
			t.Errorf("naturalCompare(%q, %q) = %d, want < 0", ordered[i-1], ordered[i], c)
		}
		if c := naturalCompare(ordered[i], ordered[i-1]); c <= 0 {
			t.Errorf("naturalCompare(%q, %q) = %d, want > 0", ordered[i], ordered[i-1], c)
		}
	}
}

func TestUpSection(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, src, want string }{
		{"no markers", "CREATE TABLE a ();\n", "CREATE TABLE a ();\n"},
		{"goose",
			"-- +goose Up\n-- +goose StatementBegin\nCREATE TABLE a ();\n-- +goose StatementEnd\n-- +goose Down\nDROP TABLE a;\n",
			"\n-- +goose StatementBegin\nCREATE TABLE a ();\n-- +goose StatementEnd\n\n\n"},
		{"dbmate", "-- migrate:up\nCREATE TABLE a ();\n\n-- migrate:down\nDROP TABLE a;", "\nCREATE TABLE a ();\n\n\n"},
		{"sql-migrate, down first", "-- +migrate Down\nDROP TABLE a;\n--  +migrate   UP\nCREATE TABLE a ();\n",
			"\n\n\nCREATE TABLE a ();\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := string(upSection([]byte(tt.src)))
			if got != tt.want {
				t.Errorf("upSection = %q, want %q", got, tt.want)
			}
			if strings.Count(got, "\n") != strings.Count(tt.src, "\n") {
				t.Errorf("line count changed: %d, want %d", strings.Count(got, "\n"), strings.Count(tt.src, "\n"))
			}
		})
	}
}

// TestLoad replays testdata/migrations: creations, a rename of a table
// and of a column, dropped and changed columns, an enum value, indexes.
func TestLoad(t *testing.T) {
	t.Parallel()
	var warnings []string
	s, err := Load(context.Background(), "../../../testdata/migrations", Options{Warn: func(m string) { warnings = append(warnings, m) }})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(warnings) > 0 {
		t.Errorf("warnings: %q", warnings)
	}
	if len(s.Migrations) != 10 {
		t.Fatalf("%d migrations, want 10", len(s.Migrations))
	}
	var got []string
	for _, m := range s.Migrations[5:] {
		got = append(got, "# "+m.Label())
		for _, c := range m.Changes {
			got = append(got, c.String())
		}
	}
	want := []string{
		"# 0006 rename users to customers",
		"rename relation public.users → public.customers",
		"rename column public.orders.user_id → customer_id",
		"# 0007 create payments",
		"add relation public.payments: table",
		"# 0008 products cleanup",
		"alter column public.products.price: numeric(10,2) → numeric(12,2)",
		"add column public.products.sku: text",
		"drop column public.products.legacy_code",
		"add unique public.products.products_sku_key: (sku)",
		"# 0009 cancelled orders",
		"add relation public.customer_orders: view",
		"alter type public.order_status: 'new' | 'paid' | 'shipped' | 'cancelled'",
		"# 0010 audit log",
		"add relation public.audit_log: table",
		"add index public.orders.orders_customer_created_idx: btree (customer_id, created_at)",
		"drop index public.orders.orders_user_id_idx: btree (customer_id)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s.Relation(n("customers")) == nil || s.Relation(n("users")) != nil {
		t.Error("users was not renamed to customers")
	}
}

func TestLoadLimits(t *testing.T) {
	t.Parallel()
	if _, err := Load(context.Background(), "../../../testdata/migrations", Options{MaxBytes: 100}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("MaxBytes 100: err = %v, want ErrTooLarge", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Load(ctx, "../../../testdata/migrations", Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v, want context.Canceled", err)
	}
	if _, err := Load(context.Background(), t.TempDir(), Options{}); !errors.Is(err, ErrNoMigrations) {
		t.Errorf("empty directory: err = %v, want ErrNoMigrations", err)
	}
}

func n(name string) schema.Name { return schema.Name{Schema: "public", Name: name} }
