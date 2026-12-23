package layout

import (
	"context"
	"math"
	"slices"
)

// lnode is a node of the layered graph: a real node or a dummy that carries
// a long edge through a layer. A dummy is a horizontal line: zero height,
// one port at offset 0.
type lnode struct {
	node  int // local node index, -1 for a dummy
	layer int
	w, h  float64
	ports []float64 // port offsets from the top
	in    []half    // segments to the layer on the left
	out   []half    // segments to the layer on the right
	y     float64   // top
}

func (n *lnode) dummy() bool { return n.node < 0 }

// half is a segment seen from one of its ends.
type half struct {
	seg   int
	port  int // own port
	other int // lnode at the other end
	oport int
}

// segment joins two lnodes of adjacent layers, or a node to itself (loop).
// Edges merged into one target port share segments.
type segment struct {
	left, right  int // lnodes in layers k and k+1; equal for a loop
	lport, rport int // for a loop: from port and to port
	targetRight  bool
	loop         bool
	edges        []int // global edge indexes
}

// path is the sequence of segments an edge follows from From to To.
type path struct {
	segs     []int
	leftward bool // From is right of To: the usual direction
	loop     bool
}

// state holds the layout of one connected component.
type state struct {
	g     *Graph
	o     Options
	nodes []int       // global node indexes
	edges []int       // global edge indexes
	local map[int]int // global node index → local
	layer []int       // per local node
	nl    int         // number of layers

	ln     []lnode
	segs   []segment
	paths  []path  // parallel to edges
	layers [][]int // lnode indexes per layer, top to bottom
	pos    []int   // per lnode: index within its layer
	chans  [][]int // per channel c (between layers c and c+1): non-loop segments
	loops  [][]int // per channel c: loop segments of nodes in layer c

	layerX, layerW []float64
	slack          float64 // height budget of assignY over the tallest layer
	yMin, yMax     float64 // vertical budget of assignY: nodes stay within it
}

func layoutComponent(ctx context.Context, g *Graph, c component, o Options, grp []int) (*block, error) {
	s := &state{g: g, o: o, nodes: c.nodes, edges: c.edges, local: make(map[int]int, len(c.nodes))}
	for i, n := range c.nodes {
		s.local[n] = i
	}
	if err := s.fitLayers(ctx); err != nil {
		return nil, err
	}
	cands, err := s.orderCandidates(ctx)
	if err != nil {
		return nil, err
	}
	// Every order is placed with the loosest height budget, the best order
	// also with the tighter ones.
	var best *block
	var bestOrder [][]int
	bestScore := math.Inf(1)
	try := func(order [][]int, slack float64) error {
		s.setOrder(cloneLayers(order))
		s.slack = slack
		if err := s.placeY(ctx); err != nil {
			return err
		}
		b := s.route()
		if sc := b.score(grp, s.o.AspectRatio); best == nil || sc < bestScore {
			best, bestScore, bestOrder = b, sc, order
		}
		return nil
	}
	loose := heightSlacks[len(heightSlacks)-1]
	for _, c := range cands {
		if err := try(c, loose); err != nil {
			return nil, err
		}
	}
	order := bestOrder
	for _, slack := range heightSlacks[:len(heightSlacks)-1] {
		if err := try(order, slack); err != nil {
			return nil, err
		}
	}
	return best, nil
}

// placeY sets the Y of every lnode: isotonic regression, then dummies that
// were pushed off their line are moved to better slots and the layers are
// placed again.
func (s *state) placeY(ctx context.Context) error {
	if err := s.assignY(ctx); err != nil {
		return err
	}
	if s.reslotDummies() {
		return s.assignY(ctx)
	}
	return nil
}

// Aspect feedback: the layering bounds layer heights by an estimate of the
// drawing's width that cannot know the channels (tracks and labels), so a
// quick layout measures the real aspect and the bound is corrected.
const (
	fitRounds    = 3    // quick layouts at most
	fitTolerance = 1.2  // aspect within this factor of the target is good
	fitAim       = 1.08 // a correction aims this far inside the tolerance
	fitMinNodes  = 6    // smaller components are not worth measuring
)

// fitLayers layers the component and builds the layered graph, correcting
// the layer height bound until a quick layout (effort 1) comes close to
// the desired aspect ratio. The width of a layered drawing grows with the
// number of layers and its height with the bound, so the aspect scales
// with 1/bound²; the layering closest to the target is kept. A correction
// aims just inside the tolerance, not at the target itself: a deep graph
// made taller only gets emptier.
func (s *state) fitLayers(ctx context.Context) error {
	scale := 1.0
	s.assignLayers(scale)
	s.build()
	if len(s.nodes) < fitMinNodes {
		return nil
	}
	bestLayer, bestDev := slices.Clone(s.layer), math.Inf(1)
	// The quick layouts use the middle height budget: the chosen drawing
	// may be a little taller or shorter.
	s.slack = heightSlacks[len(heightSlacks)/2]
	effort := s.o.Effort
	s.o.Effort = 1
	defer func() { s.o.Effort = effort }()
	for round := range fitRounds {
		cands, err := s.orderCandidates(ctx)
		if err != nil {
			return err
		}
		s.setOrder(cands[0])
		if err := s.assignY(ctx); err != nil {
			return err
		}
		b := s.route()
		ratio := b.w / b.h / s.o.AspectRatio
		dev := math.Abs(math.Log(ratio))
		if dev < bestDev {
			bestLayer, bestDev = slices.Clone(s.layer), dev
		}
		if dev < math.Log(fitTolerance) || round == fitRounds-1 {
			break
		}
		prev := slices.Clone(s.layer)
		aim := fitAim
		if ratio < 1 {
			aim = 1 / fitAim
		}
		scale *= min(max(math.Sqrt(ratio/aim), 0.6), 1.8)
		s.assignLayers(scale)
		if slices.Equal(prev, s.layer) {
			break
		}
		s.build()
	}
	if !slices.Equal(bestLayer, s.layer) {
		s.layer = bestLayer
		s.nl = slices.Max(s.layer) + 1
		s.build()
	}
	return nil
}

// Weights of score.
const (
	scoreCrossing = 4   // a crossing costs as much as this many bends
	scoreJog      = 2   // extra cost of each bend beyond the fourth of an edge
	scoreArea     = 0.5 // exponent of the ratio of block area to node area
	scoreSkew     = 3   // cost factor per unit of log aspect beyond fitTolerance
)

// score rates a laid out block for choosing among orders and height
// budgets (lower is better): crossings and bends, where an edge with more
// than four bends costs extra (it no longer reads as one jog), scaled by
// the square root of how much larger the block is than its nodes, so that
// a few saved bends do not buy a sparse drawing, and by how far the aspect
// ratio strays beyond fitTolerance.
func (b *block) score(grp []int, aspect float64) float64 {
	area := 0.0
	for _, sz := range b.size {
		area += sz.X * sz.Y
	}
	var segs []rseg
	bends := 0.0
	for k, rt := range b.routes {
		n := max(len(rt.Points)-2, 0)
		bends += float64(n) + scoreJog*float64(max(n-4, 0))
		for i := 0; i+1 < len(rt.Points); i++ {
			p, q := rt.Points[i], rt.Points[i+1]
			segs = append(segs, rseg{min(p.X, q.X), min(p.Y, q.Y), max(p.X, q.X), max(p.Y, q.Y), b.edges[k], i})
		}
	}
	skew := max(math.Abs(math.Log(b.w/b.h/aspect))-math.Log(fitTolerance), 0)
	return (scoreCrossing*float64(countCrossings(segs, grp)) + bends + 1) * math.Pow(b.w*b.h/area, scoreArea) * (1 + scoreSkew*skew)
}

// assignLayers breaks cycles and layers the component; scale multiplies
// the layer height bound.
func (s *state) assignLayers(scale float64) {
	n := len(s.nodes)
	var arcs []arc
	var weights []int
	fanIn := map[[2]int]int{} // edges per target port
	for _, e := range s.edges {
		ge := &s.g.Edges[e]
		if ge.From != ge.To {
			fanIn[[2]int{ge.To, ge.ToPort}]++
		}
	}
	for _, e := range s.edges {
		ge := &s.g.Edges[e]
		if ge.From != ge.To {
			arcs = append(arcs, arc{child: s.local[ge.From], parent: s.local[ge.To]})
			weights = append(weights, s.spanWeight(fanIn[[2]int{ge.To, ge.ToPort}]))
		}
	}
	rev := feedbackArcSet(n, arcs)
	for i, r := range rev {
		if r {
			arcs[i].child, arcs[i].parent = arcs[i].parent, arcs[i].child
		}
	}
	// A layer takes its width plus a channel: the gap, labels and tracks.
	label, labels := 0.0, 0
	for _, e := range s.edges {
		if w := s.g.Edges[e].LabelWidth; w > 0 {
			label += w + 2*labelPadX
			labels++
		}
	}
	if labels > 0 {
		label /= float64(labels)
	}
	heights := make([]float64, n)
	widths := make([]float64, n)
	for i, gi := range s.nodes {
		heights[i] = s.g.Nodes[gi].Height + s.o.NodeGap
		widths[i] = s.g.Nodes[gi].Width + label + 4*s.o.EdgeSpacing
	}
	s.layer = assignLayers(n, arcs, weights, heights, widths, scale, s.o)
	s.nl = 0
	for _, l := range s.layer {
		s.nl = max(s.nl, l+1)
	}
}

// spanUnit is the layering weight of an edge that shares its target port
// with no other edge.
const spanUnit = 60

// spanWeight is the layering weight of an edge whose target port receives
// fanIn edges. With MergeTargets those edges share one chain of dummies,
// so together they cost about as much as the longest of them: each weighs
// a share of spanUnit (at least 1), and a hub referenced by hundreds of
// tables pulls on them like a few ordinary edges, not hundreds.
func (s *state) spanWeight(fanIn int) int {
	if !s.o.MergeTargets || fanIn <= 1 {
		return spanUnit
	}
	return (spanUnit + fanIn - 1) / fanIn
}

// build creates the layered graph: dummies for edges spanning several
// layers (shared per target port with MergeTargets) and the segments.
func (s *state) build() {
	n := len(s.nodes)
	s.ln = make([]lnode, n, 2*n)
	s.segs = nil
	for i, gi := range s.nodes {
		nd := &s.g.Nodes[gi]
		ports := make([]float64, len(nd.Ports))
		for j, p := range nd.Ports {
			ports[j] = p.Y
		}
		s.ln[i] = lnode{node: i, layer: s.layer[i], w: nd.Width, h: nd.Height, ports: ports}
	}
	merge := s.o.MergeTargets
	dummies := map[[3]int]int{}
	segKeys := map[[4]int]int{}
	s.paths = make([]path, len(s.edges))
	s.chans = make([][]int, s.nl)
	s.loops = make([][]int, s.nl)
	type stop struct{ v, port int }
	var stops []stop
	for ei, e := range s.edges {
		ge := &s.g.Edges[e]
		a, b := s.local[ge.From], s.local[ge.To]
		if a == b {
			s.segs = append(s.segs, segment{left: a, right: a, lport: ge.FromPort, rport: ge.ToPort,
				loop: true, edges: []int{e}})
			s.loops[s.layer[a]] = append(s.loops[s.layer[a]], len(s.segs)-1)
			s.paths[ei] = path{segs: []int{len(s.segs) - 1}, loop: true}
			continue
		}
		la, lb := s.layer[a], s.layer[b]
		step := 1
		if lb < la {
			step = -1
		}
		stops = append(stops[:0], stop{a, ge.FromPort})
		for l := la + step; l != lb; l += step {
			key := [3]int{ge.To, ge.ToPort, l}
			d, ok := dummies[key]
			if !ok || !merge {
				d = len(s.ln)
				s.ln = append(s.ln, lnode{node: -1, layer: l, ports: []float64{0}})
				dummies[key] = d
			}
			stops = append(stops, stop{d, 0})
		}
		stops = append(stops, stop{b, ge.ToPort})
		p := path{leftward: step < 0}
		for k := 0; k+1 < len(stops); k++ {
			l, r := stops[k], stops[k+1]
			targetRight := true
			if s.ln[l.v].layer > s.ln[r.v].layer {
				l, r = r, l
				targetRight = false
			}
			key := [4]int{l.v, l.port, r.v, r.port}
			si, ok := segKeys[key]
			if !ok || !merge {
				si = len(s.segs)
				s.segs = append(s.segs, segment{left: l.v, right: r.v, lport: l.port, rport: r.port,
					targetRight: targetRight})
				segKeys[key] = si
				c := s.ln[l.v].layer
				s.chans[c] = append(s.chans[c], si)
				s.ln[l.v].out = append(s.ln[l.v].out, half{seg: si, port: l.port, other: r.v, oport: r.port})
				s.ln[r.v].in = append(s.ln[r.v].in, half{seg: si, port: r.port, other: l.v, oport: l.port})
			}
			s.segs[si].edges = append(s.segs[si].edges, e)
			p.segs = append(p.segs, si)
		}
		s.paths[ei] = p
	}
	s.pos = make([]int, len(s.ln))
}

// portY is the absolute Y of a port of an lnode.
func (s *state) portY(v, port int) float64 { return s.ln[v].y + s.ln[v].ports[port] }
