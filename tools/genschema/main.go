// Command genschema writes a deterministic, plausible PostgreSQL schema of a
// chosen size for layout and parser tests: business modules (one schema
// each, 8-25 tables) around shared hub tables (organizations, users,
// products), with hierarchies, self-references, a few reference cycles,
// views and indexes.
//
//	go run ./tools/genschema -tables 220 -seed 1 > testdata/large.sql
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
)

func main() {
	tables := flag.Int("tables", 220, "approximate number of tables")
	seed := flag.Uint64("seed", 1, "random seed; the same seed gives the same schema")
	out := flag.String("o", "-", "output file, - for standard output")
	flag.Parse()
	if *tables < 10 || *tables > 100000 {
		fmt.Fprintln(os.Stderr, "genschema: -tables must be between 10 and 100000")
		os.Exit(2)
	}
	if err := run(*out, *tables, *seed); err != nil {
		fmt.Fprintln(os.Stderr, "genschema:", err)
		os.Exit(1)
	}
}

func run(out string, tables int, seed uint64) error {
	var w io.Writer = os.Stdout
	var f *os.File
	if out != "-" {
		var err error
		if f, err = os.Create(out); err != nil {
			return err
		}
		w = f
	}
	bw := bufio.NewWriter(w)
	generate(bw, tables, seed)
	err := bw.Flush()
	if f != nil {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

// module is a business area: a schema and the nouns its tables are named
// after.
type module struct {
	schema string
	nouns  []string
}

var modules = []module{
	{"sales", []string{"quotes", "quote_lines", "orders", "order_lines", "price_lists", "price_list_items", "discounts", "sales_regions", "territories", "commissions", "contracts", "contract_terms", "renewals", "opportunities", "forecasts", "targets", "channels", "partners", "deal_stages", "deal_notes", "returns", "return_lines", "rebates", "bundles", "bundle_items"}},
	{"crm", []string{"accounts", "contacts", "leads", "lead_sources", "activities", "calls", "meetings", "notes", "segments", "segment_members", "campaign_links", "account_teams", "contact_roles", "relationships", "interests", "preferences", "consents", "lifecycle_events", "scores", "duplicates", "merges", "imports", "import_rows", "custom_fields", "custom_values"}},
	{"inventory", []string{"warehouses", "locations", "bins", "stock_items", "stock_levels", "movements", "movement_lines", "adjustments", "counts", "count_lines", "lots", "serials", "transfers", "transfer_lines", "reservations", "replenishments", "suppliers", "supplier_items", "units", "unit_conversions", "kits", "kit_components", "reorder_rules", "valuations", "cycles"}},
	{"hr", []string{"departments", "positions", "employees", "contracts", "salaries", "salary_changes", "leaves", "leave_types", "leave_balances", "timesheets", "timesheet_lines", "reviews", "review_goals", "skills", "employee_skills", "trainings", "enrollments", "benefits", "benefit_plans", "dependents", "documents", "offboardings", "onboardings", "holidays", "shifts"}},
	{"support", []string{"tickets", "ticket_messages", "ticket_tags", "queues", "agents", "agent_queues", "slas", "sla_breaches", "macros", "articles", "article_versions", "categories", "satisfaction", "escalations", "attachments", "watchers", "statuses", "priorities", "channels", "routing_rules", "canned_replies", "incidents", "incident_links", "problems", "changes"}},
	{"marketing", []string{"campaigns", "campaign_steps", "audiences", "audience_rules", "emails", "email_variants", "sends", "opens", "clicks", "unsubscribes", "landing_pages", "forms", "form_fields", "submissions", "utm_sources", "budgets", "spend", "assets", "asset_tags", "events", "event_registrations", "webinars", "sponsors", "surveys", "survey_answers"}},
	{"finance", []string{"ledgers", "accounts", "journals", "journal_lines", "fiscal_years", "periods", "cost_centers", "budgets", "budget_lines", "invoices", "invoice_lines", "payments", "payment_allocations", "bank_accounts", "bank_statements", "statement_lines", "reconciliations", "tax_codes", "tax_returns", "assets", "depreciations", "expenses", "expense_lines", "currencies", "exchange_rates"}},
	{"logistics", []string{"carriers", "services", "shipments", "shipment_items", "packages", "tracking_events", "routes", "route_stops", "vehicles", "drivers", "deliveries", "delivery_attempts", "zones", "zone_rates", "pickups", "manifests", "manifest_lines", "customs_forms", "customs_items", "returns", "return_labels", "docks", "dock_slots", "fuel_logs", "incidents"}},
	{"projects", []string{"projects", "milestones", "tasks", "task_dependencies", "task_comments", "assignments", "time_entries", "sprints", "sprint_tasks", "boards", "columns", "labels", "task_labels", "risks", "issues", "deliverables", "approvals", "baselines", "resources", "resource_bookings", "portfolios", "portfolio_projects", "templates", "template_tasks", "status_reports"}},
	{"content", []string{"sites", "pages", "page_versions", "blocks", "media", "media_folders", "menus", "menu_items", "redirects", "authors", "posts", "post_versions", "comments", "taxonomies", "terms", "post_terms", "translations", "locales", "snippets", "forms", "layouts", "themes", "widgets", "seo_meta", "schedules"}},
	{"analytics", []string{"sources", "datasets", "dataset_columns", "metrics", "dimensions", "reports", "report_widgets", "dashboards", "dashboard_reports", "schedules", "deliveries", "alerts", "alert_rules", "snapshots", "queries", "query_runs", "exports", "annotations", "goals", "funnels", "funnel_steps", "cohorts", "cohort_members", "experiments", "variants"}},
	{"manufacturing", []string{"plants", "work_centers", "machines", "boms", "bom_lines", "routings", "routing_steps", "work_orders", "work_order_ops", "material_issues", "outputs", "scrap", "quality_checks", "check_results", "defects", "maintenance_plans", "maintenance_jobs", "downtime", "shifts", "operators", "tools", "tool_usage", "batches", "batch_genealogy", "certificates"}},
}

// column is one generated column definition.
type column struct {
	name, typ string
	notNull   bool
	def       string
}

// table is one generated table and the facts later tables refer to.
type table struct {
	schema, name string
	columns      []column
	fks          []fk
	org          bool // has organization_id
}

type fk struct {
	cols  []string
	ref   string // qualified table
	onDel string
}

func (t *table) qname() string { return t.schema + "." + t.name }

type gen struct {
	rnd   *rand.Rand
	w     *bufio.Writer
	later []string // statements written after all tables (cycle FKs)
}

func generate(w *bufio.Writer, n int, seed uint64) {
	g := &gen{rnd: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), w: w} //nolint:gosec // test data, not security
	fmt.Fprintf(w, "-- Generated by tools/genschema -tables %d -seed %d. Do not edit.\n\n", n, seed)
	g.hubs()
	remaining := n - 6
	for i := 0; remaining > 0; i++ {
		m := modules[i%len(modules)]
		if i >= len(modules) {
			m.schema = fmt.Sprintf("%s%d", m.schema, i/len(modules)+1)
		}
		size := min(8+g.rnd.IntN(18), remaining, len(m.nouns))
		if remaining-size < 8 && remaining-size > 0 && remaining <= len(m.nouns) {
			size = remaining // avoid a tiny last module
		}
		g.module(m, size)
		remaining -= size
	}
	for _, s := range g.later {
		fmt.Fprintln(w, s)
	}
}

// hubs writes the shared tables that many modules reference.
func (g *gen) hubs() {
	fmt.Fprint(g.w, `CREATE SCHEMA core;

CREATE TABLE core.countries (
    code character(2) PRIMARY KEY,
    name text NOT NULL
);

CREATE TABLE core.currencies (
    code character(3) PRIMARY KEY,
    name text NOT NULL,
    minor_units smallint NOT NULL DEFAULT 2
);

CREATE TABLE core.organizations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    parent_id bigint REFERENCES core.organizations,
    country_code character(2) REFERENCES core.countries,
    owner_id bigint,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE TABLE core.users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id bigint NOT NULL REFERENCES core.organizations,
    email text NOT NULL,
    full_name text,
    manager_id bigint REFERENCES core.users,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON core.users (lower(email));

ALTER TABLE core.organizations ADD CONSTRAINT organizations_owner_id_fkey
    FOREIGN KEY (owner_id) REFERENCES core.users;

CREATE TABLE core.products (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id bigint NOT NULL REFERENCES core.organizations,
    sku varchar(40) NOT NULL,
    name text NOT NULL,
    currency_code character(3) NOT NULL REFERENCES core.currencies,
    price numeric(12,2) NOT NULL DEFAULT 0,
    attributes jsonb NOT NULL DEFAULT '{}',
    UNIQUE (organization_id, sku)
);
CREATE INDEX products_attributes_idx ON core.products USING gin (attributes);

CREATE TABLE core.settings (
    key text PRIMARY KEY,
    value jsonb NOT NULL
);

`)
}

var extraColumns = []column{
	{"name", "text", true, ""},
	{"code", "varchar(32)", false, ""},
	{"description", "text", false, ""},
	{"amount", "numeric(14,2)", true, "0"},
	{"quantity", "integer", true, "1"},
	{"is_active", "boolean", true, "true"},
	{"starts_on", "date", false, ""},
	{"ends_on", "date", false, ""},
	{"payload", "jsonb", false, ""},
	{"position", "smallint", true, "0"},
	{"notes", "text", false, ""},
	{"rate", "numeric(8,4)", false, ""},
	{"external_ref", "uuid", false, ""},
	{"tags", "text[]", false, ""},
}

func (g *gen) module(m module, size int) {
	w := g.w
	fmt.Fprintf(w, "-- module %s\n\nCREATE SCHEMA %s;\n\n", m.schema, m.schema)
	status := m.schema + ".status"
	fmt.Fprintf(w, "CREATE TYPE %s AS ENUM ('new', 'active', 'on_hold', 'done', 'cancelled');\n\n", status)

	var tables []*table
	for i := range size {
		t := &table{schema: m.schema, name: m.nouns[i]}
		t.columns = append(t.columns, column{"id", "bigint", true, ""})
		// Every module table hangs off the organization hub, most also
		// off a user; the first table is the module's root.
		if i == 0 || g.rnd.IntN(3) > 0 {
			t.org = true
			t.columns = append(t.columns, column{"organization_id", "bigint", true, ""})
			t.fks = append(t.fks, fk{cols: []string{"organization_id"}, ref: "core.organizations", onDel: "CASCADE"})
		}
		// Hierarchy: one or two parents among earlier tables of the module.
		if i > 0 {
			parents := 1 + g.rnd.IntN(2)
			used := map[int]bool{}
			for range parents {
				p := g.rnd.IntN(i)
				if i > 3 && g.rnd.IntN(2) == 0 {
					p = i - 1 - g.rnd.IntN(min(3, i)) // prefer recent tables: deeper chains
				}
				if used[p] {
					continue
				}
				used[p] = true
				col := singular(tables[p].name) + "_id"
				if t.hasColumn(col) {
					continue
				}
				t.columns = append(t.columns, column{col, "bigint", g.rnd.IntN(3) > 0, ""})
				onDel := ""
				if g.rnd.IntN(2) == 0 {
					onDel = "CASCADE"
				}
				t.fks = append(t.fks, fk{cols: []string{col}, ref: tables[p].qname(), onDel: onDel})
			}
		}
		if g.rnd.IntN(4) == 0 {
			t.columns = append(t.columns, column{"product_id", "bigint", false, ""})
			t.fks = append(t.fks, fk{cols: []string{"product_id"}, ref: "core.products"})
		}
		if g.rnd.IntN(6) == 0 {
			t.columns = append(t.columns, column{"parent_id", "bigint", false, ""})
			t.fks = append(t.fks, fk{cols: []string{"parent_id"}, ref: t.qname(), onDel: "CASCADE"})
		}
		if g.rnd.IntN(3) == 0 {
			t.columns = append(t.columns, column{"status", status, true, "'new'"})
		}
		if g.rnd.IntN(8) == 0 {
			t.columns = append(t.columns, column{"currency_code", "character(3)", false, ""})
			t.fks = append(t.fks, fk{cols: []string{"currency_code"}, ref: "core.currencies"})
		}
		for _, c := range g.pick(extraColumns, 2+g.rnd.IntN(4)) {
			if !t.hasColumn(c.name) {
				t.columns = append(t.columns, c)
			}
		}
		t.columns = append(t.columns, column{"created_at", "timestamp with time zone", true, "now()"})
		if g.rnd.IntN(2) == 0 {
			t.columns = append(t.columns,
				column{"created_by", "bigint", false, ""},
				column{"updated_by", "bigint", false, ""})
			t.fks = append(t.fks,
				fk{cols: []string{"created_by"}, ref: "core.users"},
				fk{cols: []string{"updated_by"}, ref: "core.users"})
		} else if g.rnd.IntN(2) == 0 {
			t.columns = append(t.columns, column{"user_id", "bigint", false, ""})
			t.fks = append(t.fks, fk{cols: []string{"user_id"}, ref: "core.users", onDel: "SET NULL"})
		}
		g.writeTable(t)
		tables = append(tables, t)
	}

	// A reference back from an early table to a later one closes a cycle.
	if size > 5 && g.rnd.IntN(3) == 0 {
		from, to := tables[1+g.rnd.IntN(2)], tables[size-1-g.rnd.IntN(2)]
		col := "current_" + singular(to.name) + "_id"
		g.later = append(g.later,
			fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s bigint;", from.qname(), col),
			fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s_%s_fkey FOREIGN KEY (%s) REFERENCES %s (id) NOT VALID;\n",
				from.qname(), from.name, col, col, to.qname()))
	}
	g.views(m, tables)
}

func (t *table) hasColumn(name string) bool {
	return slices.ContainsFunc(t.columns, func(c column) bool { return c.name == name })
}

func (g *gen) writeTable(t *table) {
	w := g.w
	fmt.Fprintf(w, "CREATE TABLE %s (\n", t.qname())
	for _, c := range t.columns {
		fmt.Fprintf(w, "    %s %s", c.name, c.typ)
		if c.name == "id" {
			fmt.Fprint(w, " GENERATED ALWAYS AS IDENTITY PRIMARY KEY")
		} else {
			if c.notNull {
				fmt.Fprint(w, " NOT NULL")
			}
			if c.def != "" {
				fmt.Fprintf(w, " DEFAULT %s", c.def)
			}
		}
		fmt.Fprint(w, ",\n")
	}
	for i, f := range t.fks {
		fmt.Fprintf(w, "    CONSTRAINT %s_%s_fkey FOREIGN KEY (%s) REFERENCES %s",
			t.name, strings.Join(f.cols, "_"), strings.Join(f.cols, ", "), f.ref)
		if f.onDel != "" {
			fmt.Fprintf(w, " ON DELETE %s", f.onDel)
		}
		if i < len(t.fks)-1 || t.hasColumn("code") && t.org {
			fmt.Fprint(w, ",")
		}
		fmt.Fprint(w, "\n")
	}
	if t.hasColumn("code") && t.org {
		fmt.Fprintf(w, "    CONSTRAINT %s_org_code_key UNIQUE (organization_id, code)\n", t.name)
	}
	fmt.Fprint(w, ");\n")
	// Index the first two foreign keys that are not covered by a key.
	for i, f := range t.fks {
		if i >= 2 {
			break
		}
		fmt.Fprintf(w, "CREATE INDEX %s_%s_idx ON %s (%s);\n", t.name, f.cols[0], t.qname(), f.cols[0])
	}
	if t.hasColumn("status") && g.rnd.IntN(2) == 0 {
		fmt.Fprintf(w, "CREATE INDEX %s_open_idx ON %s (created_at) WHERE status <> 'done';\n", t.name, t.qname())
	}
	if t.hasColumn("payload") && g.rnd.IntN(2) == 0 {
		fmt.Fprintf(w, "CREATE INDEX %s_payload_idx ON %s USING gin (payload);\n", t.name, t.qname())
	}
	if g.rnd.IntN(10) == 0 {
		fmt.Fprintf(w, "COMMENT ON TABLE %s IS '%s of the %s module.';\n", t.qname(), strings.ReplaceAll(t.name, "_", " "), t.schema)
	}
	fmt.Fprintln(w)
}

// views writes one or two views per module that join a table with one of
// its parents, and sometimes a materialized summary.
func (g *gen) views(m module, tables []*table) {
	w := g.w
	written := 0
	for _, t := range tables {
		if written >= 1+g.rnd.IntN(2) {
			break
		}
		var parent *fk
		for i := range t.fks {
			if strings.HasPrefix(t.fks[i].ref, m.schema+".") && t.fks[i].ref != t.qname() {
				parent = &t.fks[i]
				break
			}
		}
		if parent == nil || g.rnd.IntN(2) == 0 {
			continue
		}
		if parentTable(tables, parent.ref).org {
			fmt.Fprintf(w, "CREATE VIEW %s.%s_overview AS\n    SELECT c.id, c.created_at, p.id AS parent_id, o.name AS organization\n"+
				"    FROM %s c\n    JOIN %s p ON p.id = c.%s\n    LEFT JOIN core.organizations o ON o.id = p.organization_id;\n\n",
				m.schema, t.name, t.qname(), parent.ref, parent.cols[0])
		} else {
			fmt.Fprintf(w, "CREATE VIEW %s.%s_overview AS\n    SELECT c.id, c.created_at, p.id AS parent_id\n"+
				"    FROM %s c\n    JOIN %s p ON p.id = c.%s;\n\n", m.schema, t.name, t.qname(), parent.ref, parent.cols[0])
		}
		written++
	}
	if g.rnd.IntN(3) == 0 {
		t := tables[0]
		fmt.Fprintf(w, "CREATE MATERIALIZED VIEW %s.daily_%s AS\n    WITH d AS (SELECT date_trunc('day', created_at) AS day FROM %s)\n"+
			"    SELECT day, count(*) AS n FROM d GROUP BY day\nWITH NO DATA;\n\n", m.schema, t.name, t.qname())
	}
}

// parentTable finds a module table by qualified name.
func parentTable(tables []*table, qname string) *table {
	for _, t := range tables {
		if t.qname() == qname {
			return t
		}
	}
	return &table{}
}

// pick returns k distinct elements in a random order.
func (g *gen) pick(xs []column, k int) []column {
	idx := g.rnd.Perm(len(xs))[:min(k, len(xs))]
	out := make([]column, len(idx))
	for i, j := range idx {
		out[i] = xs[j]
	}
	return out
}

// singular makes a crude singular for a column name: "order_lines" ->
// "order_line", "categories" -> "category", "boxes" -> "boxe" is fine here.
func singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies"):
		return strings.TrimSuffix(s, "ies") + "y"
	case strings.HasSuffix(s, "ss"):
		return s
	case strings.HasSuffix(s, "s"):
		return strings.TrimSuffix(s, "s")
	}
	return s
}
