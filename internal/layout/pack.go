package layout

import (
	"cmp"
	"math"
	"slices"
)

// gridBlock lays out nodes without edges as a grid sorted by ID, choosing
// the number of columns that brings the block closest to AspectRatio.
func gridBlock(g *Graph, nodes []int, o Options) *block {
	sorted := slices.Clone(nodes)
	slices.SortStableFunc(sorted, func(a, b int) int { return cmp.Compare(g.Nodes[a].ID, g.Nodes[b].ID) })
	gapX, gapY := o.LayerGap/2, o.NodeGap
	n := len(sorted)
	bestCols, bestScore := 1, math.Inf(1)
	for cols := 1; cols <= n; cols++ {
		w, h := gridSize(g, sorted, cols, gapX, gapY, nil)
		score := math.Abs(math.Log(w / h / o.AspectRatio))
		if score < bestScore-eps {
			bestCols, bestScore = cols, score
		}
	}
	b := &block{nodes: sorted, isolated: true, first: slices.Min(nodes)}
	b.pos = make([]Point, n)
	b.size = make([]Point, n)
	b.w, b.h = gridSize(g, sorted, bestCols, gapX, gapY, b.pos)
	for i, v := range sorted {
		b.size[i] = Point{g.Nodes[v].Width, g.Nodes[v].Height}
	}
	return b
}

// gridSize measures a row-major grid with the given number of columns and,
// if pos is not nil, stores the top-left corner of every node in it.
func gridSize(g *Graph, nodes []int, cols int, gapX, gapY float64, pos []Point) (w, h float64) {
	rows := (len(nodes) + cols - 1) / cols
	colW := make([]float64, cols)
	rowH := make([]float64, rows)
	for i, v := range nodes {
		colW[i%cols] = max(colW[i%cols], g.Nodes[v].Width)
		rowH[i/cols] = max(rowH[i/cols], g.Nodes[v].Height)
	}
	if pos != nil {
		for i := range nodes {
			x, y := 0.0, 0.0
			for c := range i % cols {
				x += colW[c] + gapX
			}
			for r := range i / cols {
				y += rowH[r] + gapY
			}
			pos[i] = Point{x, y}
		}
	}
	for _, x := range colW {
		w += x
	}
	for _, x := range rowH {
		h += x
	}
	return w + float64(cols-1)*gapX, h + float64(rows-1)*gapY
}

// pack places the blocks with a skyline (bottom-left) packer, tallest
// first and the isolated grid last, trying several widths and keeping the
// arrangement whose bounding box is closest to AspectRatio and least
// wasteful. Unlike shelves, a skyline fills the space a tall component
// leaves next to shorter ones. It returns the offset of every block and the
// size of the drawing.
func pack(blocks []*block, o Options) (offsets []Point, width, height float64) {
	order := make([]int, len(blocks))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := blocks[a], blocks[b]
		if x.isolated != y.isolated {
			if x.isolated {
				return 1
			}
			return -1
		}
		if c := cmp.Compare(y.h, x.h); c != 0 {
			return c
		}
		if c := cmp.Compare(y.w, x.w); c != 0 {
			return c
		}
		return x.first - y.first
	})
	gap := o.ComponentGap
	area, widest := 0.0, 0.0
	for _, b := range blocks {
		area += (b.w + gap) * (b.h + gap)
		widest = max(widest, b.w)
	}
	ideal := math.Sqrt(area * o.AspectRatio)
	best := math.Inf(1)
	cur := make([]Point, len(blocks))
	offsets = make([]Point, len(blocks))
	for f := 0.4; f <= 3.01; f += 0.05 {
		limit := max(widest, ideal*f)
		w, h := skyline(blocks, order, limit, gap, cur)
		score := math.Abs(math.Log(w/h/o.AspectRatio)) + math.Log(w*h/area)
		if score < best-eps {
			best, width, height = score, w, h
			copy(offsets, cur)
		}
	}
	return offsets, width, height
}

// skySeg is a horizontal piece of the skyline: from x, w wide, at height y.
type skySeg struct{ x, w, y float64 }

// skyline places every block at the lowest position where it fits within
// limit (ties go left), padding each block by gap on its right and bottom.
func skyline(blocks []*block, order []int, limit, gap float64, out []Point) (w, h float64) {
	sky := []skySeg{{0, limit + gap, 0}}
	for _, i := range order {
		b := blocks[i]
		bw, bh := b.w+gap, b.h+gap
		bestI, bestY, bestX := -1, math.Inf(1), 0.0
		for s := range sky {
			x := sky[s].x
			if x+bw > limit+gap+eps {
				break
			}
			// The block rests on the highest segment under its width.
			y, covered := 0.0, 0.0
			for t := s; t < len(sky) && covered < bw-eps; t++ {
				y = max(y, sky[t].y)
				covered += sky[t].w
			}
			if covered < bw-eps {
				break
			}
			if y < bestY-eps {
				bestI, bestY, bestX = s, y, x
			}
		}
		if bestI < 0 { // wider than the limit: start a new row at the top of the skyline
			bestX, bestY = 0, 0
			for _, sg := range sky {
				bestY = max(bestY, sg.y)
			}
			sky = []skySeg{{0, max(limit, bw) + gap, bestY}}
		}
		out[i] = Point{bestX, bestY}
		w = max(w, bestX+b.w)
		h = max(h, bestY+b.h)
		sky = raise(sky, bestX, bw, bestY+bh)
	}
	return w, h
}

// raise sets the skyline over [x, x+w) to height y, merging neighbours of
// equal height.
func raise(sky []skySeg, x, w, y float64) []skySeg {
	end := x + w
	next := make([]skySeg, 0, len(sky)+2)
	for _, sg := range sky {
		se := sg.x + sg.w
		if se <= x+eps || sg.x >= end-eps {
			next = append(next, sg)
			continue
		}
		if sg.x < x-eps {
			next = append(next, skySeg{sg.x, x - sg.x, sg.y})
		}
		if len(next) == 0 || next[len(next)-1].x+next[len(next)-1].w <= x+eps {
			next = append(next, skySeg{x, w, y})
		}
		if se > end+eps {
			next = append(next, skySeg{end, se - end, sg.y})
		}
	}
	merged := next[:0]
	for _, sg := range next {
		if n := len(merged); n > 0 && math.Abs(merged[n-1].y-sg.y) < eps {
			merged[n-1].w += sg.w
			continue
		}
		merged = append(merged, sg)
	}
	return merged
}
