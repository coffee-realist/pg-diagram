package diagram_test

import (
	"context"
	"errors"
	"path"
	"slices"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/diagram/diagramtest"
	"github.com/coffee-realist/pg-diagram/internal/schema"
)

func buildHubs(t *testing.T, opts diagram.Options) *diagram.Scene {
	t.Helper()
	sc, err := diagram.Build(context.Background(), diagramtest.Hubs("users"), opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return sc
}

// notes maps "table.column" to the reference note of every row that has one.
func notes(sc *diagram.Scene) map[string]string {
	m := map[string]string{}
	for i := range sc.Boxes {
		b := &sc.Boxes[i]
		for _, r := range b.Rows {
			if r.RefText != nil {
				m[b.Name+"."+r.Name] = r.RefText.S + " @" + r.RefTarget
			}
		}
	}
	return m
}

func edgeNames(sc *diagram.Scene) []string {
	var names []string
	for _, e := range sc.Edges {
		names = append(names, e.Name)
	}
	slices.Sort(names)
	return names
}

func TestBuild_CollapseOff(t *testing.T) {
	t.Parallel()
	sc := buildHubs(t, diagram.Options{Types: true})
	if len(sc.Edges) != 9 || len(sc.Collapsed) != 0 || len(notes(sc)) != 0 {
		t.Errorf("edges %d, collapsed %v, notes %v; want 9 edges and nothing collapsed", len(sc.Edges), sc.Collapsed, notes(sc))
	}
}

func TestBuild_Collapse(t *testing.T) {
	t.Parallel()
	usersNotes := map[string]string{
		"orgs.owner_id":       "→ users @public.users",
		"projects.created_by": "→ users @public.users",
		"tasks.created_by":    "→ users @public.users",
		"tasks.updated_by":    "→ users @public.users",
		// Composite key: only on its first column, not on members.org_id.
		"members.user_id": "→ users @public.users",
	}
	tests := []struct {
		name      string
		opts      diagram.Options
		collapsed []string
		edges     []string
		notes     map[string]string
		refCounts map[string]int
	}{
		{
			// users has four referring tables, orgs two.
			name:      "threshold",
			opts:      diagram.Options{CollapseThreshold: 3},
			collapsed: []string{"public.users"},
			edges:     []string{"hub_manager_fkey", "members_org_fkey", "projects_org_fkey", "tasks_project_fkey"},
			notes:     usersNotes,
			refCounts: map[string]int{"users": 5},
		},
		{
			name:      "threshold below every hub",
			opts:      diagram.Options{CollapseThreshold: 1},
			collapsed: []string{"public.users", "public.orgs"},
			edges:     []string{"hub_manager_fkey", "tasks_project_fkey"},
			refCounts: map[string]int{"users": 5, "orgs": 2},
		},
		{
			name:      "glob on the qualified name",
			opts:      diagram.Options{CollapseRefs: []string{"public.u*"}},
			collapsed: []string{"public.users"},
			edges:     []string{"hub_manager_fkey", "members_org_fkey", "projects_org_fkey", "tasks_project_fkey"},
			notes:     usersNotes,
			refCounts: map[string]int{"users": 5},
		},
		{
			name:      "glob on the bare name",
			opts:      diagram.Options{CollapseRefs: []string{"orgs", "nothing*"}},
			collapsed: []string{"public.orgs"},
			edges: []string{"hub_manager_fkey", "members_user_fkey", "orgs_owner_fkey", "projects_created_by_fkey",
				"tasks_created_by_fkey", "tasks_project_fkey", "tasks_updated_by_fkey"},
			notes: map[string]string{
				"projects.org_id": "→ orgs @public.orgs",
				// members.org_id is not the first column of the composite
				// key into users, so it gets the note of members_org_fkey.
				"members.org_id": "→ orgs @public.orgs",
			},
			refCounts: map[string]int{"orgs": 2},
		},
		{
			name:      "glob and threshold together",
			opts:      diagram.Options{CollapseRefs: []string{"orgs"}, CollapseThreshold: 3},
			collapsed: []string{"public.users", "public.orgs"},
			edges:     []string{"hub_manager_fkey", "tasks_project_fkey"},
			refCounts: map[string]int{"users": 5, "orgs": 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.opts.Types = true
			sc := buildHubs(t, tt.opts)
			if !slices.Equal(sc.Collapsed, tt.collapsed) {
				t.Errorf("collapsed = %v, want %v", sc.Collapsed, tt.collapsed)
			}
			if got := edgeNames(sc); !slices.Equal(got, tt.edges) {
				t.Errorf("edges = %v, want %v", got, tt.edges)
			}
			if tt.notes != nil {
				got := notes(sc)
				if len(got) != len(tt.notes) {
					t.Errorf("notes = %v, want %v", got, tt.notes)
				}
				for k, v := range tt.notes {
					if got[k] != v {
						t.Errorf("note of %s = %q, want %q", k, got[k], v)
					}
				}
			}
			for i := range sc.Boxes {
				b := &sc.Boxes[i]
				want := tt.refCounts[b.Name]
				if b.RefCount != want || (b.RefNote != nil) != (want > 0) {
					t.Errorf("%s: RefCount %d, RefNote %v; want %d", b.Name, b.RefCount, b.RefNote, want)
				}
			}
		})
	}
}

func TestBuild_CollapseGeometry(t *testing.T) {
	t.Parallel()
	plain := buildHubs(t, diagram.Options{Types: true})
	sc := buildHubs(t, diagram.Options{Types: true, CollapseThreshold: 3})
	_, before := boxByID(t, plain, "public.tasks")
	_, tasks := boxByID(t, sc, "public.tasks")
	if tasks.W <= before.W {
		t.Errorf("tasks box is %v wide with notes, %v without: the notes must widen it", tasks.W, before.W)
	}
	for _, r := range tasks.Rows {
		if r.RefText == nil {
			continue
		}
		n := r.RefText
		if n.Y != r.NameText.Y || n.X < r.NameText.X+r.NameText.W {
			t.Errorf("%s: note at %v,%v overlaps the name ending at %v,%v", r.Name, n.X, n.Y, r.NameText.X+r.NameText.W, r.NameText.Y)
		}
		if r.TypeText == nil || n.X+n.W > r.TypeText.X {
			t.Errorf("%s: note ends at %v, type starts at %v", r.Name, n.X+n.W, r.TypeText)
		}
	}
	_, users := boxByID(t, sc, "public.users")
	if h := users.RefNote; h == nil || h.X > users.X+users.W || h.Y > users.Y+users.HeaderH {
		t.Errorf("header note %+v is outside the header of %+v", h, users)
	}
}

func TestBuild_CollapseBadGlob(t *testing.T) {
	t.Parallel()
	_, err := diagram.Build(context.Background(), diagramtest.Hubs("users"), diagram.Options{CollapseRefs: []string{"["}})
	if !errors.Is(err, path.ErrBadPattern) {
		t.Errorf("bad glob: err = %v, want path.ErrBadPattern", err)
	}
	_, err = diagram.Build(context.Background(), diagramtest.Hubs("users"), diagram.Options{CollapseThreshold: -1})
	if err == nil {
		t.Error("negative threshold: no error")
	}
}

func TestMostReferenced(t *testing.T) {
	t.Parallel()
	name, n := diagram.MostReferenced(diagramtest.Hubs("users"))
	if name != (schema.Name{Schema: "public", Name: "users"}) || n != 4 {
		t.Errorf("MostReferenced = %v, %d; want public.users, 4", name, n)
	}
	if name, n := diagram.MostReferenced(&schema.Schema{}); n != 0 || name != (schema.Name{}) {
		t.Errorf("empty schema: %v, %d", name, n)
	}
}

func TestBuild_CollapseWithoutRowsDrawsEdges(t *testing.T) {
	t.Parallel()
	// Headers only: a collapsed reference would have no row for its note.
	sc := buildHubs(t, diagram.Options{Columns: diagram.ColumnsNone, CollapseRefs: []string{"users"}})
	if len(sc.Edges) != 9 || len(sc.Collapsed) != 0 {
		t.Errorf("edges %d, collapsed %v; want all 9 edges drawn", len(sc.Edges), sc.Collapsed)
	}
	for _, b := range sc.Boxes {
		if b.RefCount != 0 || b.RefNote != nil {
			t.Errorf("%s: header counts %d collapsed references that are drawn as edges", b.ID, b.RefCount)
		}
	}
	_, err := diagram.Build(context.Background(), diagramtest.Hubs("users"),
		diagram.Options{Columns: diagram.ColumnsNone, CollapseRefs: []string{"["}})
	if !errors.Is(err, path.ErrBadPattern) {
		t.Errorf("bad glob with --columns none: err = %v, want ErrBadPattern", err)
	}
}
