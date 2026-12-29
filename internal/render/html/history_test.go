package html_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/render/html"
	"github.com/coffee-realist/pg-diagram/internal/source/migrations"
)

type histRel struct {
	ID   string `json:"id"`
	Rows []struct {
		Name string `json:"n"`
	} `json:"rows"`
	Indexes []struct {
		Name string `json:"n"`
	} `json:"ix"`
}

type histData struct {
	Rels []histRel `json:"rels"`
	Migs []struct {
		Version string `json:"v"`
		Changes []struct {
			Op     string   `json:"o"`
			Object string   `json:"k"`
			Name   string   `json:"n"`
			Box    *int     `json:"b"`
			Row    *int     `json:"row"`
			Edge   *int     `json:"e"`
			Index  *int     `json:"ix"`
			Cells  [][2]int `json:"cells"`
		} `json:"c"`
	} `json:"migs"`
}

func pageData(t *testing.T, page string) histData {
	t.Helper()
	const open = `<script type="application/json" class="pgd-data">`
	start := strings.Index(page, open)
	end := strings.Index(page[start:], "</script>")
	if start < 0 || end < 0 {
		t.Fatal("no data script")
	}
	var d histData
	if err := json.Unmarshal([]byte(page[start+len(open):start+end]), &d); err != nil {
		t.Fatalf("data: %v", err)
	}
	return d
}

// TestHistory checks that each change of testdata/migrations points at
// what it is about in today's drawing, following later renames, and at
// nothing when that is gone.
func TestHistory(t *testing.T) {
	t.Parallel()
	s, err := migrations.Load(context.Background(), "../../../testdata/migrations", migrations.Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	page := render(t, s, html.Options{Recent: 3})
	for _, want := range []string{`class="pgd-hist pgd-panel" open`, `pgd-hashist`, `value="3"`, `of 10 migrations`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	d := pageData(t, page)
	if len(d.Migs) != 10 {
		t.Fatalf("%d migrations in the data, want 10", len(d.Migs))
	}
	box := func(id string) int {
		i := slices.IndexFunc(d.Rels, func(r histRel) bool { return r.ID == id })
		if i < 0 {
			t.Fatalf("no box %s", id)
		}
		return i
	}
	rowName := func(b int, row *int) string {
		if row == nil {
			return "<none>"
		}
		return d.Rels[b].Rows[*row].Name
	}
	type want struct {
		mig, change int
		box         string // "" when it points at no box
		row, index  string // "" when it points at none
	}
	for _, w := range []want{
		{0, 0, "public.customers", "", ""},         // users, renamed later
		{3, 0, "public.orders", "status", ""},      // add column status
		{4, 0, "public.orders", "", ""},            // an index dropped later
		{5, 1, "public.orders", "customer_id", ""}, // the column rename
		{7, 1, "public.products", "sku", ""},       // add column sku
		{7, 2, "public.products", "", ""},          // a dropped column
		{9, 1, "public.orders", "", "orders_customer_created_idx"},
		{9, 2, "public.orders", "", ""}, // drop index
	} {
		c := d.Migs[w.mig].Changes[w.change]
		name := d.Migs[w.mig].Version + " " + c.Op + " " + c.Object + " " + c.Name
		if c.Box == nil {
			t.Errorf("%s: no box, want %s", name, w.box)
			continue
		}
		b := box(w.box)
		if *c.Box != b {
			t.Errorf("%s: box %s, want %s", name, d.Rels[*c.Box].ID, w.box)
		}
		if got := rowName(b, c.Row); (w.row == "" && c.Row != nil) || (w.row != "" && got != w.row) {
			t.Errorf("%s: row %s, want %q", name, got, w.row)
		}
		switch {
		case w.index == "" && c.Index != nil:
			t.Errorf("%s: index row %d, want none", name, *c.Index)
		case w.index != "" && (c.Index == nil || d.Rels[b].Indexes[*c.Index].Name != w.index):
			t.Errorf("%s: index row %v, want %s", name, c.Index, w.index)
		}
	}
	// The new value of order_status marks the columns of that type.
	enum := d.Migs[8].Changes[1]
	if enum.Object != "type" || len(enum.Cells) != 2 {
		t.Errorf("enum change %+v: want cells of orders.status and customer_orders.status", enum)
	}
}

func TestHistoryOptions(t *testing.T) {
	t.Parallel()
	s, err := migrations.Load(context.Background(), "../../../testdata/migrations", migrations.Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// More recent migrations than there are: all of them.
	if page := render(t, s, html.Options{Recent: 99}); !strings.Contains(page, `value="10"`) {
		t.Error("Recent above the history is not clamped to it")
	}
	// The fragment starts with the panel closed.
	if page := render(t, s, html.Options{Mode: html.ModeInline}); strings.Contains(page, `pgd-panel" open`) {
		t.Error("the fragment opens the history panel")
	}
	sc, err := diagram.Build(context.Background(), s, diagram.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := html.Render(new(strings.Builder), sc, html.Options{Recent: -1}); err == nil {
		t.Error("Recent -1: no error")
	}
}
