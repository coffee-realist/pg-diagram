// Package layout places boxes and routes orthogonal edges between them.
//
// It knows nothing about databases: a node is a box with ports on its left
// and right sides, an edge joins a port of one node to a port of another.
// The algorithm is a layered (Sugiyama-style) layout in the left-to-right
// direction: edge targets (To) go to the left of edge sources (From), so in an
// ER diagram referenced tables end up left of the tables that reference them.
// See docs/design.md for the stages.
package layout

import "context"

// Point is a position in diagram coordinates: X grows to the right, Y down.
type Point struct{ X, Y float64 }

// Rect is an axis-aligned rectangle given by its top-left corner and size.
type Rect struct{ X, Y, W, H float64 }

// Side is the side of a node an edge leaves or enters.
type Side int

// The sides an edge can leave or enter a node by.
const (
	SideLeft Side = iota + 1
	SideRight
)

// Port is an attachment point on a node. The layout picks the side (left or
// right) per edge; the port fixes only the vertical offset.
type Port struct {
	// Y is the offset from the top of the node, 0 < Y < Node.Height.
	Y float64
}

// Node is a box to place.
type Node struct {
	ID     string
	Width  float64
	Height float64
	Ports  []Port
}

// Edge joins From.FromPort to To.ToPort. From == To is a self-loop.
type Edge struct {
	ID       string
	From     int // index into Graph.Nodes
	FromPort int // index into Graph.Nodes[From].Ports
	To       int
	ToPort   int
	// LabelWidth and LabelHeight give the size of the label drawn along the
	// first segment of the edge, next to the From node; zero means no label.
	// LabelHeight must not exceed the vertical distance between neighbouring
	// ports, otherwise labels of one node may overlap.
	LabelWidth  float64
	LabelHeight float64
}

// Graph is the input of Layout. It may be disconnected.
type Graph struct {
	Nodes []Node
	Edges []Edge
}

// Options tune the layout. Zero values take the defaults of DefaultOptions.
type Options struct {
	// NodeGap is the minimum vertical gap between nodes of one layer.
	NodeGap float64
	// LayerGap is the minimum horizontal gap between layers, before routing
	// tracks and labels widen it.
	LayerGap float64
	// EdgeSpacing is the minimum distance between parallel segments of
	// different edges, and between a segment and a node it does not touch.
	EdgeSpacing float64
	// PortStub is the minimum length of the horizontal segment at a port
	// before the first bend.
	PortStub float64
	// ComponentGap separates connected components when they are packed.
	ComponentGap float64
	// AspectRatio is the desired width/height ratio of the whole drawing;
	// it bounds the height of layers and drives component packing.
	AspectRatio float64
	// MergeTargets lets edges that end at the same port share their last
	// vertical segment and long-edge path, like a bus. It reduces crossings
	// and clutter when many tables reference one key.
	MergeTargets bool
	// Effort scales the number of crossing-minimisation iterations
	// (1 = fast, 3 = thorough).
	Effort int
}

// DefaultOptions returns the options used for zero fields of Options.
func DefaultOptions() Options {
	return Options{
		NodeGap:      28,
		LayerGap:     56,
		EdgeSpacing:  10,
		PortStub:     12,
		ComponentGap: 64,
		AspectRatio:  16.0 / 10.0,
		MergeTargets: true,
		Effort:       2,
	}
}

// Result is the output of Layout. Indexes match those of Graph.
type Result struct {
	// Nodes holds the top-left corner of each node.
	Nodes []Point
	Edges []Route
	// Width and Height bound the drawing; all coordinates are within
	// [0, Width] x [0, Height].
	Width, Height float64
	Stats         Stats
}

// Route is the path of one edge.
type Route struct {
	// Points is an orthogonal polyline: consecutive points differ in X or in
	// Y, never both. It starts on the From node's side at the From port and
	// ends on the To node's side at the To port.
	Points   []Point
	FromSide Side
	ToSide   Side
	// Label is where to draw the label; zero when the edge has none.
	Label Rect
}

// Stats measure the quality of a layout.
type Stats struct {
	Layers int
	// Crossings counts proper crossings between segments of different
	// edges; segments shared by merged edges do not count.
	Crossings int
	Bends     int
	// EdgeLength is the total length of all routes.
	EdgeLength float64
}

// Layout places the nodes of g and routes its edges. It is deterministic:
// the same graph and options give the same result. It returns ctx.Err() if
// the context is cancelled, and an error for an invalid graph (an index out
// of range, a non-positive node size, a port outside its node).
func Layout(ctx context.Context, g Graph, opts Options) (Result, error) {
	return layout(ctx, g, opts.withDefaults())
}

func (o Options) withDefaults() Options {
	d := DefaultOptions()
	if o.NodeGap <= 0 {
		o.NodeGap = d.NodeGap
	}
	if o.LayerGap <= 0 {
		o.LayerGap = d.LayerGap
	}
	if o.EdgeSpacing <= 0 {
		o.EdgeSpacing = d.EdgeSpacing
	}
	if o.PortStub <= 0 {
		o.PortStub = d.PortStub
	}
	if o.ComponentGap <= 0 {
		o.ComponentGap = d.ComponentGap
	}
	if o.AspectRatio <= 0 {
		o.AspectRatio = d.AspectRatio
	}
	if o.Effort <= 0 {
		o.Effort = d.Effort
	}
	return o
}
