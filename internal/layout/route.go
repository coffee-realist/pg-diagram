package layout

import "math"

// channel is the space right of layer c: [left labels | tracks | right labels].
type channel struct {
	nets      []cnet
	tracks    int
	leftZone  float64 // from the layer's right edge to the first track area
	rightZone float64
	spacing   float64 // between tracks
	width     float64
}

// route builds the channels, places layers horizontally, assembles the
// routes and labels and returns the component as a block.
func (s *state) route() *block {
	segNet := make([]int, len(s.segs))
	chans := make([]channel, s.nl)
	for range maxRepairs {
		var conflicts []pinConflict
		for c := range s.nl {
			chans[c].nets = s.channelNets(c, segNet)
			chans[c].tracks = assignTracks(chans[c].nets, s.o.EdgeSpacing)
			conflicts = append(conflicts, pinConflicts(chans[c].nets, s.o.EdgeSpacing)...)
		}
		if len(conflicts) == 0 || !s.nudge(conflicts) {
			break
		}
	}
	stack := s.labelStacks()
	s.layerW = make([]float64, s.nl)
	for v := range s.ln {
		s.layerW[s.ln[v].layer] = max(s.layerW[s.ln[v].layer], s.ln[v].w)
	}
	stub := max(s.o.PortStub, s.o.EdgeSpacing)
	for c := range s.nl {
		chans[c].leftZone, chans[c].rightZone = stub, stub
	}
	for ei, e := range s.edges {
		ge := &s.g.Edges[e]
		if ge.LabelWidth <= 0 || ge.LabelHeight <= 0 {
			continue
		}
		f := s.local[ge.From]
		p := &s.paths[ei]
		ext := 2*labelPadX + stack[ei] + ge.LabelWidth
		if p.leftward {
			c := s.layer[f] - 1
			chans[c].rightZone = max(chans[c].rightZone, ext)
		} else {
			c := s.layer[f]
			chans[c].leftZone = max(chans[c].leftZone, ext+s.ln[f].w-s.layerW[c])
		}
	}
	S := s.o.EdgeSpacing
	s.layerX = make([]float64, s.nl)
	for c := range s.nl {
		ch := &chans[c]
		last := c == s.nl-1
		if last {
			ch.rightZone = 0
			if ch.tracks == 0 {
				ch.leftZone = 0
			}
		}
		need := ch.leftZone + ch.rightZone
		if ch.tracks > 0 {
			need += float64(ch.tracks+1) * S
		}
		ch.width, ch.spacing = need, S
		if !last && need < s.o.LayerGap {
			extra := s.o.LayerGap - need
			ch.width = s.o.LayerGap
			if ch.tracks > 0 {
				ch.spacing = S + min(extra/float64(ch.tracks+1), S)
				extra -= float64(ch.tracks+1) * (ch.spacing - S)
			}
			ch.leftZone += extra / 2
			ch.rightZone += extra / 2
		}
		if c+1 < s.nl {
			s.layerX[c+1] = s.layerX[c] + s.layerW[c] + ch.width
		}
	}
	b := &block{nodes: s.nodes, edges: s.edges, layers: s.nl, first: s.nodes[0]}
	b.pos = make([]Point, len(s.nodes))
	b.size = make([]Point, len(s.nodes))
	for i := range s.nodes {
		b.pos[i] = Point{s.layerX[s.layer[i]], s.ln[i].y}
		b.size[i] = Point{s.ln[i].w, s.ln[i].h}
	}
	b.routes = make([]Route, len(s.edges))
	trackX := func(si int) (float64, bool) {
		sg := &s.segs[si]
		c := s.ln[sg.left].layer
		n := &chans[c].nets[segNet[si]]
		if n.straight {
			return 0, false
		}
		ch := &chans[c]
		return s.layerX[c] + s.layerW[c] + ch.leftZone + ch.spacing*float64(n.track+1), true
	}
	for ei, e := range s.edges {
		b.routes[ei] = s.assemble(ei, e, trackX, stack[ei])
	}
	b.normalize()
	return b
}

// maxRepairs bounds the rounds of nudging nodes apart and routing again.
const maxRepairs = 8

// pinConflict is a pin p of one net level with a pin q on the other side of
// the channel that belongs to a net whose trunk order makes their horizontal
// segments overlap. avoid holds the Ys of all pins on q's side that are not
// in p's net: a new place for p must keep clear of them.
type pinConflict struct {
	p, q  cpin
	avoid []float64
}

// pinConflicts returns the conflicts of one channel after track assignment.
func pinConflicts(nets []cnet, spacing float64) []pinConflict {
	var out []pinConflict
	// clash returns the Ys of the pins on one side that a pin of net k on
	// the other side must keep clear of: pins of nets whose trunks lie
	// beyond k's in the direction the pin's horizontal runs, and pins of
	// straight nets, which cross the whole channel.
	clash := func(k int, right bool) []float64 {
		var ys []float64
		for m := range nets {
			n := &nets[m]
			if m == k || (!n.straight && (right && n.track >= nets[k].track ||
				!right && n.track <= nets[k].track)) {
				continue
			}
			for _, p := range n.pins {
				if p.right == right {
					ys = append(ys, p.y)
				}
			}
		}
		return ys
	}
	for i := range nets {
		a := &nets[i]
		for j := range nets {
			b := &nets[j]
			if i == j || a.straight || b.straight || a.track >= b.track || !near(a, b, spacing) {
				continue
			}
			// a is left of b: a's right pins against b's left pins.
			for _, p := range a.pins {
				if !p.right {
					continue
				}
				for _, q := range b.pins {
					if q.right || math.Abs(p.y-q.y) >= spacing-eps {
						continue
					}
					out = append(out, pinConflict{p, q, clash(i, false)}, pinConflict{q, p, clash(j, true)})
				}
			}
		}
	}
	return out
}

// nudge separates conflicting pins: for each pin to move (a dummy rather
// than a real node) it finds the nearest Y at least spacing away from all
// the pins it conflicts with and moves the lnode there, within the free
// space of its layer if possible, otherwise pushing the rest of the layer
// along. It reports whether anything moved.
func (s *state) nudge(conflicts []pinConflict) bool {
	S := s.o.EdgeSpacing
	type mover struct {
		pin           cpin
		others, avoid []float64
	}
	var movers []mover
	index := map[[3]int]int{}
	for _, c := range conflicts {
		p, q := c.p, c.q
		// Every conflict comes with its mirror; move only one side: the
		// dummy, or between equals the lnode with the smaller index.
		if dp, dq := s.ln[p.v].dummy(), s.ln[q.v].dummy(); dq && !dp || dp == dq && p.v > q.v {
			continue
		}
		k := [3]int{p.v, p.port, 0}
		if p.right {
			k[2] = 1
		}
		i, ok := index[k]
		if !ok {
			i = len(movers)
			index[k] = i
			movers = append(movers, mover{pin: p})
		}
		movers[i].others = append(movers[i].others, s.portY(q.v, q.port))
		movers[i].avoid = append(movers[i].avoid, c.avoid...)
	}
	for _, m := range movers {
		y := s.portY(m.pin.v, m.pin.port)
		best := nearestFree(y, m.avoid, S)
		if math.IsInf(best, 0) {
			best = nearestFree(y, m.others, S)
		}
		if math.IsInf(best, 0) {
			// Pins on the other side lie closer than spacing to each other
			// (spacing exceeds the port pitch); nothing can be fixed here.
			continue
		}
		if dy := best - y; !s.shift(m.pin.v, dy) {
			s.push(m.pin.v, dy)
		}
	}
	return len(movers) > 0
}

// nearestFree returns the Y closest to y that keeps at least spacing from
// every Y of avoid, trying positions exactly spacing away from them; +Inf if
// there is none.
func nearestFree(y float64, avoid []float64, spacing float64) float64 {
	best := math.Inf(1)
	for _, q := range avoid {
		for _, cand := range []float64{q - spacing, q + spacing} {
			free := true
			for _, o := range avoid {
				if math.Abs(cand-o) < spacing-eps {
					free = false
					break
				}
			}
			if free && math.Abs(cand-y) < math.Abs(best-y) {
				best = cand
			}
		}
	}
	return best
}

// push moves lnode v by dy together with every node below it in its layer
// (dy > 0) or above it (dy < 0), which never breaks the layer's gaps.
func (s *state) push(v int, dy float64) {
	layer := s.layers[s.ln[v].layer]
	i := s.pos[v]
	run := layer[i:]
	if dy < 0 {
		run = layer[:i+1]
	}
	for _, u := range run {
		s.ln[u].y += dy
	}
}

// shift moves lnode v down by dy if the gaps to its layer neighbours allow.
func (s *state) shift(v int, dy float64) bool {
	n := &s.ln[v]
	layer := s.layers[n.layer]
	i := s.pos[v]
	y := n.y + dy
	if i > 0 {
		u := layer[i-1]
		if y < s.ln[u].y+s.ln[u].h+s.gapBelow(u, v)-eps {
			return false
		}
	}
	if i+1 < len(layer) {
		u := layer[i+1]
		if y+n.h+s.gapBelow(v, u) > s.ln[u].y+eps {
			return false
		}
	}
	n.y = y
	return true
}

// channelNets groups the segments of channel c into nets: one per segment,
// or with MergeTargets one per target pin, so that edges into one port share
// a trunk. Loops of nodes in layer c are nets with both pins on the left.
func (s *state) channelNets(c int, segNet []int) []cnet {
	var nets []cnet
	byKey := map[[3]int]int{}
	add := func(si int, key [3]int, pins ...cpin) {
		k, ok := byKey[key]
		if !ok || !s.o.MergeTargets {
			k = len(nets)
			nets = append(nets, cnet{})
			byKey[key] = k
		}
		for _, p := range pins {
			nets[k].addPin(p)
		}
		nets[k].segs = append(nets[k].segs, si)
		segNet[si] = k
	}
	for _, si := range s.chans[c] {
		sg := &s.segs[si]
		l := cpin{y: s.portY(sg.left, sg.lport), v: sg.left, port: sg.lport}
		r := cpin{y: s.portY(sg.right, sg.rport), right: true, v: sg.right, port: sg.rport}
		key := [3]int{sg.left, sg.lport, 0}
		if sg.targetRight {
			key = [3]int{sg.right, sg.rport, 1}
		}
		add(si, key, l, r)
	}
	for _, si := range s.loops[c] {
		sg := &s.segs[si]
		from := cpin{y: s.portY(sg.left, sg.lport), v: sg.left, port: sg.lport}
		to := cpin{y: s.portY(sg.left, sg.rport), v: sg.left, port: sg.rport}
		add(si, [3]int{sg.left, sg.rport, 0}, from, to)
	}
	for k := range nets {
		nets[k].finish()
	}
	return nets
}

// labelStacks returns, per edge, how far its label is shifted along its
// line because earlier edges leave the same port on the same side.
func (s *state) labelStacks() []float64 {
	stack := make([]float64, len(s.edges))
	used := map[[3]int]float64{}
	for ei, e := range s.edges {
		ge := &s.g.Edges[e]
		if ge.LabelWidth <= 0 || ge.LabelHeight <= 0 {
			continue
		}
		side := 0
		if !s.paths[ei].leftward {
			side = 1
		}
		key := [3]int{ge.From, ge.FromPort, side}
		stack[ei] = used[key]
		used[key] += ge.LabelWidth + labelPadX
	}
	return stack
}

// sideX is the X of the left or right side of lnode v.
func (s *state) sideX(v int, right bool) float64 {
	n := &s.ln[v]
	x := s.layerX[n.layer]
	if right {
		if n.dummy() {
			return x + s.layerW[n.layer]
		}
		return x + n.w
	}
	return x
}

// assemble builds the route of edge ei (global index e).
func (s *state) assemble(ei, e int, trackX func(int) (float64, bool), stackOff float64) Route {
	ge := &s.g.Edges[e]
	p := &s.paths[ei]
	var r Route
	var pts []Point
	if p.loop {
		si := p.segs[0]
		sg := &s.segs[si]
		x := s.sideX(sg.left, true)
		yf, yt := s.portY(sg.left, sg.lport), s.portY(sg.left, sg.rport)
		tx, _ := trackX(si)
		pts = []Point{{x, yf}, {tx, yf}, {tx, yt}, {x, yt}}
		r.FromSide, r.ToSide = SideRight, SideRight
	} else {
		for _, si := range p.segs {
			sg := &s.segs[si]
			ev, ep, er := sg.right, sg.rport, false // entry pin, on the right of the channel
			xv, xp, xr := sg.left, sg.lport, true
			if !p.leftward {
				ev, ep, er, xv, xp, xr = xv, xp, xr, ev, ep, er
			}
			ey, xy := s.portY(ev, ep), s.portY(xv, xp)
			pts = append(pts, Point{s.sideX(ev, er), ey})
			if tx, ok := trackX(si); ok {
				pts = append(pts, Point{tx, ey}, Point{tx, xy})
			}
			pts = append(pts, Point{s.sideX(xv, xr), xy})
		}
		r.FromSide, r.ToSide = SideLeft, SideRight
		if !p.leftward {
			r.FromSide, r.ToSide = SideRight, SideLeft
		}
	}
	r.Points = simplify(pts)
	if ge.LabelWidth > 0 && ge.LabelHeight > 0 {
		start := r.Points[0]
		y := start.Y - labelPadY - ge.LabelHeight
		if r.FromSide == SideLeft {
			r.Label = Rect{start.X - labelPadX - stackOff - ge.LabelWidth, y, ge.LabelWidth, ge.LabelHeight}
		} else {
			r.Label = Rect{start.X + labelPadX + stackOff, y, ge.LabelWidth, ge.LabelHeight}
		}
	}
	return r
}

// simplify drops repeated points and middle points of straight runs. The
// first and last points always stay.
func simplify(pts []Point) []Point {
	out := make([]Point, 0, len(pts))
	for _, p := range pts {
		if n := len(out); n > 0 && math.Abs(out[n-1].X-p.X) < eps && math.Abs(out[n-1].Y-p.Y) < eps {
			continue
		}
		for len(out) >= 2 {
			a, b := out[len(out)-2], out[len(out)-1]
			sameX := math.Abs(a.X-b.X) < eps && math.Abs(b.X-p.X) < eps
			sameY := math.Abs(a.Y-b.Y) < eps && math.Abs(b.Y-p.Y) < eps
			if !sameX && !sameY {
				break
			}
			out = out[:len(out)-1]
		}
		out = append(out, p)
	}
	if len(out) == 1 && len(pts) > 1 {
		out = append(out, out[0])
	}
	return out
}

// normalize moves the block so that its bounding box (nodes, routes and
// labels) starts at 0,0 and sets its size.
func (b *block) normalize() {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	grow := func(x0, y0, x1, y1 float64) {
		minX, minY = min(minX, x0), min(minY, y0)
		maxX, maxY = max(maxX, x1), max(maxY, y1)
	}
	for i, p := range b.pos {
		grow(p.X, p.Y, p.X+b.size[i].X, p.Y+b.size[i].Y)
	}
	for _, r := range b.routes {
		for _, p := range r.Points {
			grow(p.X, p.Y, p.X, p.Y)
		}
		if r.Label != (Rect{}) {
			grow(r.Label.X, r.Label.Y, r.Label.X+r.Label.W, r.Label.Y+r.Label.H)
		}
	}
	off := Point{-minX, -minY}
	for i := range b.pos {
		b.pos[i].X += off.X
		b.pos[i].Y += off.Y
	}
	for i := range b.routes {
		b.routes[i] = b.routes[i].translated(off)
	}
	b.w, b.h = maxX-minX, maxY-minY
}
