// Package diagramtest holds small hand-made schemas for the tests of the
// diagram and render packages.
package diagramtest

import "github.com/coffee-realist/pg-diagram/internal/schema"

// Hostile is a name that breaks markup when it is not escaped.
const Hostile = `<script>alert("x")</script>&'`

func n(s, name string) schema.Name { return schema.Name{Schema: s, Name: name} }

// Shop returns a small schema: customers, coupons, orders (nullable FK to
// coupons, required FK to customers, a dangling FK to a table that is not
// in the schema), order_lines (composite key), a self-referencing
// categories table with products referencing it, and an order_summary view
// with a dangling dependency.
func Shop() *schema.Schema {
	return &schema.Schema{
		Enums: map[string][]string{"public.order_status": {"new", "paid", "shipped"}},
		Relations: []*schema.Relation{
			{
				Name: n("public", "customers"), Kind: schema.KindTable, Comment: "People who buy.",
				Columns: []schema.Column{
					{Name: "id", Type: "bigint", NotNull: true, Generated: "identity"},
					{Name: "email", Type: "character varying(255)", NotNull: true, Comment: "Login."},
					{Name: "name", Type: "text"},
				},
				PrimaryKey: []string{"id"},
				Uniques:    []schema.Unique{{Name: "customers_email_key", Columns: []string{"email"}}},
			},
			{
				Name: n("public", "coupons"), Kind: schema.KindTable,
				Columns: []schema.Column{
					{Name: "code", Type: "text", NotNull: true},
					{Name: "percent", Type: "integer", NotNull: true},
				},
				PrimaryKey: []string{"code"},
			},
			{
				Name: n("public", "orders"), Kind: schema.KindTable,
				Columns: []schema.Column{
					{Name: "id", Type: "bigint", NotNull: true},
					{Name: "customer_id", Type: "bigint", NotNull: true},
					{Name: "coupon_code", Type: "text"},
					{Name: "status", Type: "order_status", NotNull: true, Default: "'new'::order_status"},
					{Name: "placed_at", Type: "timestamp with time zone"},
					{Name: "warehouse_id", Type: "integer"},
				},
				PrimaryKey: []string{"id"},
				ForeignKeys: []schema.ForeignKey{
					{Name: "orders_customer_id_fkey", Columns: []string{"customer_id"}, RefTable: n("public", "customers"),
						RefColumns: []string{"id"}, OnDelete: "CASCADE"},
					{Name: "orders_coupon_code_fkey", Columns: []string{"coupon_code"}, RefTable: n("public", "coupons"),
						RefColumns: []string{"code"}},
					{Name: "orders_warehouse_id_fkey", Columns: []string{"warehouse_id"}, RefTable: n("stock", "warehouses"),
						RefColumns: []string{"id"}},
				},
				Indexes: []schema.Index{
					{Name: "orders_customer_idx", Method: "btree", Columns: []string{"customer_id", "placed_at"},
						Predicate: "status <> 'shipped'::order_status"},
				},
			},
			{
				Name: n("public", "order_lines"), Kind: schema.KindTable,
				Columns: []schema.Column{
					{Name: "order_id", Type: "bigint", NotNull: true},
					{Name: "line_no", Type: "smallint", NotNull: true},
					{Name: "qty", Type: "integer", NotNull: true},
				},
				PrimaryKey: []string{"order_id", "line_no"},
				ForeignKeys: []schema.ForeignKey{
					{Name: "order_lines_order_id_fkey", Columns: []string{"order_id"}, RefTable: n("public", "orders"),
						RefColumns: []string{"id"}, OnDelete: "CASCADE"},
				},
			},
			{
				Name: n("catalog", "categories"), Kind: schema.KindTable,
				Columns: []schema.Column{
					{Name: "id", Type: "integer", NotNull: true},
					{Name: "parent_id", Type: "integer"},
				},
				PrimaryKey: []string{"id"},
				ForeignKeys: []schema.ForeignKey{
					{Name: "categories_parent_id_fkey", Columns: []string{"parent_id"}, RefTable: n("catalog", "categories"),
						RefColumns: []string{"id"}},
				},
			},
			{
				Name: n("catalog", "products"), Kind: schema.KindTable,
				Columns: []schema.Column{
					{Name: "id", Type: "integer", NotNull: true},
					{Name: "category_id", Type: "integer", NotNull: true},
				},
				PrimaryKey: []string{"id"},
				ForeignKeys: []schema.ForeignKey{
					{Name: "products_category_id_fkey", Columns: []string{"category_id"}, RefTable: n("catalog", "categories"),
						RefColumns: []string{"id"}},
				},
			},
			{
				Name: n("public", "order_summary"), Kind: schema.KindView,
				Columns: []schema.Column{
					{Name: "order_id", Type: "bigint"},
					{Name: "email", Type: "character varying(255)"},
				},
				DependsOn: []schema.Name{n("public", "customers"), n("public", "orders"), n("stock", "missing")},
			},
		},
	}
}

// HostileSchema returns a schema whose names and comments are markup.
func HostileSchema() *schema.Schema {
	return &schema.Schema{
		Relations: []*schema.Relation{
			{
				Name: n("public", Hostile), Kind: schema.KindTable, Comment: Hostile + "\x01",
				Columns: []schema.Column{
					{Name: Hostile, Type: "text", NotNull: true, Comment: Hostile},
					{Name: "ref", Type: "bigint"},
				},
				PrimaryKey: []string{Hostile},
				ForeignKeys: []schema.ForeignKey{
					{Name: Hostile, Columns: []string{"ref"}, RefTable: n("public", "target"), RefColumns: []string{"id"}},
				},
			},
			{
				Name: n("public", "target"), Kind: schema.KindView, Comment: "-->]]>",
				Columns: []schema.Column{{Name: "id", Type: "bigint"}},
			},
		},
	}
}

// Hubs returns a schema with one hub table, public.<hub>, that most tables
// refer to: users-like columns id, org_id and a self-referencing
// manager_id; orgs (owner_id → hub); projects (org_id → orgs, created_by →
// hub); tasks (project_id → projects, created_by and updated_by → hub);
// members with a composite foreign key (user_id, org_id) → hub (id, org_id)
// and org_id → orgs. Four other tables refer to the hub with five foreign
// keys, two to orgs.
func Hubs(hub string) *schema.Schema {
	h := n("public", hub)
	id := schema.Column{Name: "id", Type: "bigint", NotNull: true}
	col := func(name string) schema.Column { return schema.Column{Name: name, Type: "bigint"} }
	fk := func(name string, cols []string, ref schema.Name, refCols ...string) schema.ForeignKey {
		return schema.ForeignKey{Name: name, Columns: cols, RefTable: ref, RefColumns: refCols}
	}
	return &schema.Schema{Relations: []*schema.Relation{
		{
			Name: h, Kind: schema.KindTable,
			Columns:     []schema.Column{id, col("org_id"), col("manager_id")},
			PrimaryKey:  []string{"id"},
			Uniques:     []schema.Unique{{Name: "hub_id_org_key", Columns: []string{"id", "org_id"}}},
			ForeignKeys: []schema.ForeignKey{fk("hub_manager_fkey", []string{"manager_id"}, h, "id")},
		},
		{
			Name: n("public", "orgs"), Kind: schema.KindTable,
			Columns:     []schema.Column{id, col("owner_id")},
			PrimaryKey:  []string{"id"},
			ForeignKeys: []schema.ForeignKey{fk("orgs_owner_fkey", []string{"owner_id"}, h, "id")},
		},
		{
			Name: n("public", "projects"), Kind: schema.KindTable,
			Columns:    []schema.Column{id, col("org_id"), col("created_by")},
			PrimaryKey: []string{"id"},
			ForeignKeys: []schema.ForeignKey{
				fk("projects_org_fkey", []string{"org_id"}, n("public", "orgs"), "id"),
				fk("projects_created_by_fkey", []string{"created_by"}, h, "id"),
			},
		},
		{
			Name: n("public", "tasks"), Kind: schema.KindTable,
			Columns:    []schema.Column{id, col("project_id"), col("created_by"), col("updated_by")},
			PrimaryKey: []string{"id"},
			ForeignKeys: []schema.ForeignKey{
				fk("tasks_project_fkey", []string{"project_id"}, n("public", "projects"), "id"),
				fk("tasks_created_by_fkey", []string{"created_by"}, h, "id"),
				fk("tasks_updated_by_fkey", []string{"updated_by"}, h, "id"),
			},
		},
		{
			Name: n("public", "members"), Kind: schema.KindTable,
			Columns:    []schema.Column{col("user_id"), col("org_id")},
			PrimaryKey: []string{"user_id", "org_id"},
			ForeignKeys: []schema.ForeignKey{
				fk("members_user_fkey", []string{"user_id", "org_id"}, h, "id", "org_id"),
				fk("members_org_fkey", []string{"org_id"}, n("public", "orgs"), "id"),
			},
		},
	}}
}
