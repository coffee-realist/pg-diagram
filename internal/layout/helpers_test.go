package layout

import (
	"fmt"
	"math/rand/v2"
)

// Box geometry of a table as the diagram package draws it.
const (
	headerH = 28.0
	rowH    = 20.0
)

// table returns a node with a header port (0) and one port per column row.
func table(id string, width float64, cols int) Node {
	n := Node{ID: id, Width: width, Height: headerH + rowH*float64(cols) + 4}
	n.Ports = append(n.Ports, Port{Y: headerH / 2})
	for i := range cols {
		n.Ports = append(n.Ports, Port{Y: headerH + rowH/2 + rowH*float64(i)})
	}
	return n
}

// fk returns an edge from column fromCol of from to column toCol of to
// (columns count from 0, port = column + 1) with a label.
func fk(g *Graph, from, fromCol, to, toCol int) Edge {
	id := fmt.Sprintf("fk_%s_%s_%d", g.Nodes[from].ID, g.Nodes[to].ID, fromCol)
	return Edge{ID: id, From: from, FromPort: fromCol + 1, To: to, ToPort: toCol + 1,
		LabelWidth: float64(6 * len(id)), LabelHeight: 13}
}

func addFK(g *Graph, from, fromCol, to, toCol int) {
	g.Edges = append(g.Edges, fk(g, from, fromCol, to, toCol))
}

func chainGraph(n int) Graph {
	var g Graph
	for i := range n {
		g.Nodes = append(g.Nodes, table(fmt.Sprintf("t%d", i), 180, 4))
	}
	for i := 1; i < n; i++ {
		addFK(&g, i, 1, i-1, 0)
	}
	return g
}

func treeGraph(depth, fanout int) Graph {
	var g Graph
	g.Nodes = append(g.Nodes, table("root", 200, 5))
	level := []int{0}
	for d := range depth {
		var next []int
		for _, p := range level {
			for k := range fanout {
				g.Nodes = append(g.Nodes, table(fmt.Sprintf("n%d_%d_%d", d, p, k), 160+float64(k*30), 3+k))
				c := len(g.Nodes) - 1
				addFK(&g, c, 1, p, 0)
				next = append(next, c)
			}
		}
		level = next
	}
	return g
}

func starGraph(leaves int) Graph {
	var g Graph
	g.Nodes = append(g.Nodes, table("users", 220, 8))
	for i := range leaves {
		g.Nodes = append(g.Nodes, table(fmt.Sprintf("leaf%02d", i), 140+float64(i%7)*35, 2+i%9))
		addFK(&g, i+1, 1, 0, 0)
	}
	return g
}

// erGraph builds a random ER-like schema: global hubs (users, tenants),
// modules with their own hub, 1–2 FKs per table, some self-loops, short
// cycles and isolated tables. The same n and seed give the same graph.
func erGraph(n int, seed uint64) Graph {
	rng := rand.New(rand.NewPCG(seed, 7))
	var g Graph
	cols := make([]int, n)
	for i := range n {
		c := 2 + rng.IntN(10)
		if rng.IntN(10) == 0 {
			c = 14 + rng.IntN(16)
		}
		cols[i] = c
		g.Nodes = append(g.Nodes, table(fmt.Sprintf("t%03d", i), 140+float64(rng.IntN(240)), c))
	}
	g.Nodes[0].ID = "users"
	if n > 1 {
		g.Nodes[1].ID = "tenants"
	}
	isolated := make([]bool, n)
	used := make([]map[int]bool, n) // columns already used as FK sources
	for i := range used {
		used[i] = map[int]bool{}
	}
	nextCol := func(t int) int {
		for c := 1; c < cols[t]; c++ {
			if !used[t][c] {
				used[t][c] = true
				return c
			}
		}
		return -1
	}
	link := func(from, to int) {
		if c := nextCol(from); c >= 0 {
			addFK(&g, from, c, to, 0)
		}
	}
	moduleStart := 2
	for moduleStart < n {
		size := 8 + rng.IntN(13)
		end := min(n, moduleStart+size)
		hub := moduleStart
		if hub > 1 {
			link(hub, 0)
			if rng.IntN(2) == 0 && n > 1 {
				link(hub, 1)
			}
		}
		for t := moduleStart + 1; t < end; t++ {
			if rng.IntN(20) == 0 {
				isolated[t] = true
				continue
			}
			k := 1
			if rng.IntN(3) == 0 {
				k = 2
			}
			for range k {
				switch x := rng.IntN(100); {
				case x < 30:
					link(t, 0)
				case x < 65:
					link(t, hub)
				default:
					cand := moduleStart + rng.IntN(t-moduleStart)
					if !isolated[cand] {
						link(t, cand)
					}
				}
			}
			if rng.IntN(30) == 0 {
				link(t, t) // parent_id → id
			}
			if rng.IntN(30) == 0 && t > moduleStart+1 {
				cand := moduleStart + 1 + rng.IntN(t-moduleStart-1)
				if !isolated[cand] {
					link(cand, t) // closes a cycle when t refers to cand
				}
			}
		}
		moduleStart = end
	}
	return g
}
