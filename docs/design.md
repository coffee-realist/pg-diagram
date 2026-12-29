# Design

`pgdiagram` turns one file with a PostgreSQL schema into an ER diagram: SVG,
PNG or an interactive HTML page.

## Pipeline

```text
file ──source──▶ schema.Schema ──filter──▶ schema.Schema ──diagram.Build──▶ layout.Graph
                                                                              │
     render (svg | png | html) ◀── diagram.Scene ◀──────── layout.Layout ◀────┘
```

| Package | Job | Knows about |
| --- | --- | --- |
| `cmd/pgdiagram` | `main`: signal-aware context, exit code | `internal/cli` |
| `internal/cli` | cobra commands and flags, wiring | everything below |
| `internal/schema` | the model; filters (include/exclude, focus, partitions) | nothing |
| `internal/source` | `Load`: detects the format and parses | `schema` |
| `internal/source/migrations` | a directory of migrations: finds the files and their order, replays them through a `sqldump.Session`, diffs the schema after each one | `schema`, `sqldump` |
| `internal/source/sqldump` | `pg_dump --schema-only` and plain DDL, via a pure-Go parser after PostgreSQL's grammar | `schema`, `pgast` |
| `internal/pgast` | libpg_query's parse tree types (copied protobuf code) | nothing |
| `internal/source/catalog` | JSON produced by our introspection query run with `psql` | `schema` |
| `internal/layout` | generic layered layout and orthogonal routing of boxes with ports | nothing |
| `internal/diagram` | schema → boxes with measured text and ports → `layout.Graph`; layout result → `Scene` | `schema`, `layout`, `fonts`, `theme` |
| `internal/render/{svg,png,html}` | draw a `Scene` | `diagram`, `theme` |
| `internal/theme` | colours, fonts, sizes of a style | nothing |
| `internal/fonts` | embedded fonts and text measurement | nothing |

Rules: dependencies point down the table only; `layout` and `schema` never
import each other; renderers never re-measure text or move anything, the
`Scene` is final.

### The SQL parser

`sqldump` reads SQL in four steps:

1. **Split.** `splitStatements` is a Go port of libpg_query's
   `pg_query_split_with_scanner` and gives the same statements
   (`split_cases_test.go` holds the C function's output). If the scanner
   fails, for example on an unterminated literal, the text is cut at lines
   that end with a semicolon instead.
2. **Lex.** `lexer.go` follows PostgreSQL's `scan.l`: keyword categories of
   PostgreSQL 17, all literal forms (E'', U&'', $tag$ ... $tag$, B'', X''),
   operators, identifier truncation to 63 bytes.
3. **Parse.** A recursive-descent rendering of `gram.y` builds libpg_query's
   parse trees (`internal/pgast`):
   - statements (`gram_stmt*.go`): CREATE TABLE/INDEX/VIEW/TYPE, ALTER TABLE,
     COMMENT, SET and the forms pg_dump writes, and for migrations DROP of
     relations, indexes, types and schemas, RENAME, SET SCHEMA and ALTER
     TYPE ... ADD VALUE / RENAME VALUE;
   - type names (`gram_type.go`);
   - expressions and SELECT (`gram_expr*.go`), by precedence climbing over
     gram.y's operator table.

   The trees match libpg_query's node for node, locations included. So
   `stmt.go`, `query.go` and `types.go`, which read the trees, are the same
   code as in the libpg_query builds. Statements that cannot shape the
   diagram (functions, grants, sequences, ...) are recognised and skipped.
   Syntax errors are reported at the token where PostgreSQL reports them,
   because a skipped statement's warning names its line.
4. **Deparse.** `deparse*.go` prints expressions (defaults, generated
   columns, index expressions and predicates) exactly as libpg_query's
   deparser does. It is a port of the relevant parts of
   `pg_query_deparse.c`.

The types in `internal/pgast` are copied from pg_query_go rather than
imported. Importing pg_query_go would also compile libpg_query through cgo
whenever a C compiler is present.

Every layer is tested against libpg_query itself:

| Check | Against |
| --- | --- |
| `TestParserGoldens` (internal/source) | `inspect --json` and the warnings of the build of branch `cgo`, for every file in `testdata` and `testdata/parser` |
| `TestExprOracle`, `TestSelectOracle`, `TestGram*` | libpg_query's trees and deparse for about 1200 expressions, SELECTs and statements (`testdata/parser/ast`, `internal/source/sqldump/testdata/ast`), recorded by `tools/pgoracle` |
| `TestSplitStatements` | the output of `pg_query_split_with_scanner` |
| `TestMutationsMatchOracle` (`make oracle-test`) | libpg_query live: every statement mutated, the same verdict and error required |
| `FuzzParse`, `FuzzGramStatement`, `FuzzExpr` | no panics; every parsed expression deparses to text that parses again |

## Layout algorithm

Input: boxes (tables) with ports on both sides at the Y of each column row;
edges from a port of the FK owner (`From`, child) to a port of the referenced
table (`To`, parent). Direction is left-to-right: parents left of children,
so arrows read "refers to ←". An edge leaves the child's left side and
enters the parent's right side; an edge reversed to break a cycle leaves
the right side and enters the left side; a self-loop leaves and enters the
right side. `Route` always runs from `From` to `To`.

1. **Components.** Split into weakly connected components; lay each out on
   its own; isolated nodes (no edges) form one extra block laid out as a
   row-major grid sorted by ID, with the number of columns that brings the
   block closest to `AspectRatio`. Self-loops do not join components or
   layers.
2. **Cycle breaking.** Greedy feedback arc set (Eades–Lin–Smyth) on the
   component, ties to the lowest index; reversed edges are remembered and
   drawn in their real direction at the end.
3. **Layering.** Longest path from sinks (parents at layer 0), then the
   network simplex method (Gansner et al., as in dagre) minimises the
   weighted total span `Σ w·(layer(child) − layer(parent))`. An edge alone
   at its target port weighs 60; with `MergeTargets` the d edges into one
   port share one dummy chain, so each weighs ⌈60/d⌉: a hub referenced by
   hundreds of tables pulls like a few ordinary edges, and a lookup table
   used by one deep table ends up next to it. Then balancing against the
   bound `H = s·sqrt(Σ (h + NodeGap)·(w + mean label width + 4·EdgeSpacing) / AspectRatio)`
   (at least the tallest node): while a layer is taller than `H`, move one
   of its nodes one layer right, together with the children it would
   collide with (at most 6 nodes); the move that adds the least weighted
   span wins, ties to the taller node. New layers are created as needed,
   so the sixty tables referencing `users` spread over several columns.
   Empty layers are removed. *Aspect feedback:* the bound cannot know the
   channels (tracks, labels), so the component (6 nodes or more) is laid
   out quickly (steps 4–10 with `Effort` 1 and the middle height budget of
   step 6), and if its aspect is more than 20% off `AspectRatio` the scale
   `s` (1 at first) is multiplied by `sqrt(ratio/aim)`, clamped to
   0.6..1.8, where `aim` is 1.08 or 1/1.08: just inside the tolerance,
   because a deep graph made taller only gets emptier. At most three quick
   layouts; the layering closest to the target is kept.
4. **Long edges.** An edge over k > 1 layers gets k−1 dummy nodes (height
   0, a single port: a horizontal line through the layer). With
   `MergeTargets`, edges ending at the same port share their dummy in every
   layer they both cross, so they form a tree into that port instead of
   parallel lines.
5. **Ordering (crossing minimisation).** Layer sweeps down and up with the
   barycenter of neighbour *port positions* (order index + port Y / node
   height); nodes without neighbours on that side keep their slots. Within
   a run of equal barycenters (tables joining one bus, and the bus) the
   dummies go to the middle by height, so the bus can run straight with the
   tables spread around it. Then transposition of adjacent nodes while it
   reduces crossings with both neighbour layers; at equal crossings two
   dummies are ordered like their targets, which keeps long edges from
   wanting to swap inside a layer. Deterministic starts: DFS order
   (`Effort` 1); plus input order, BFS and reversed DFS (2); plus reversed
   BFS and reversed input order (3). Each start runs `4 + 4·Effort` sweep
   rounds (stopping after 3 without progress) and offers its order with the
   fewest crossings, counted on the layered graph with ports, as it stood
   after 8, 12 and 16 rounds (as far as the effort goes): a higher effort
   only adds candidates, so the score of the chosen drawing never gets
   worse. *Deviation:* that count ignores how channels route, so every
   candidate order is laid out completely (steps 6–10) and the block with
   the lowest score wins (see below).
6. **Vertical coordinates.** Each node wants the Y that aligns its ports
   with the ports of its neighbours: the lower weighted median of the
   wishes, so that one edge is exactly straight. A dummy follows its
   neighbour towards the target port with weight 10⁹ times the number of
   edges on that segment (the chain is a rigid extension of the target
   port, and a bus of many edges wins over a single long edge: one jog of
   a bus bends every edge on it), the rest of its chain with 30, tables
   with 1; a table wants a dummy with 4 and another table with 1. Each
   layer is solved as isotonic regression with minimum gaps (`NodeGap`
   between tables, `EdgeSpacing` between dummies, the larger of
   `EdgeSpacing` and `NodeGap/2` between both) by pool-adjacent-violators.
   *Deviation:* it minimises `Σw·|y−d|` (each pool takes the weighted
   median) rather than `Σw·(y−d)²`: the squared error spreads a conflict
   over every node of a pool and bends all their edges a little, the
   absolute error keeps most of them exactly straight. *Height budget:*
   every layer may be confined to a band 1.15 or 1.4 times as tall as the
   tallest layer (centred on it), or not at all; the solution is clamped
   to the band, which solves the bounded problem. Without a budget, chains
   of straight edges push tables of short layers far apart; with one, the
   drawing is compact but long edges jog where a layer has no room for
   them. Layers are swept down and up `4 + 4·Effort` rounds or until
   nothing moves by half a pixel, then once more down (dummies catch up
   with their targets, mostly on the left). *Reslot:* a dummy that could
   not stay level with its target moves, left to right, past the tables
   whose middle lies between it and its target's Y (and past lighter
   chains that are off their line too) when the crossings this adds cost
   less than the bends it saves (4 bends per crossing, 2 per edge on the
   chain); then the layers are placed again. Then three clean-ups:
   *straighten* moves each node onto its strongest wish that the free
   space around it (and the budget) allows; *untangle* swaps two adjacent
   dummies whose chains cross with level pins (no pair of trunks could
   route them without overlapping horizontals); *compact* shrinks every
   horizontal band that no node or dummy covers to `2·NodeGap` (only
   vertical segments cross it, so straight edges stay straight). Every
   candidate order is placed without a budget; the best order is placed
   with each budget too.
7. **Channel routing.** Between two adjacent layers is a channel:
   `[labels of left layer | vertical tracks | labels of right layer]`.
   Every segment crossing the channel is a net with endpoints on its left
   side and/or right side (a self-loop has both on the left side of the
   channel right of its node). With `MergeTargets`, nets ending at the same
   target pin join into one hypernet with one trunk. A net whose endpoints
   are all at one Y is a straight line and takes no track. For two nets a
   and b whose spans come closer than `EdgeSpacing`, the crossings of "a
   left of b" are the right endpoints of a inside b's span plus the left
   endpoints of b inside a's span (and symmetrically); an order that would
   make a right pin of the left net and a left pin of the right net overlap
   (closer than `EdgeSpacing` in Y) costs 1000. Constraints for the cheaper
   order are added most decisive first and skipped when the transitive
   closure (bit sets) already implies the opposite, which keeps them
   acyclic; at equal cost the net with the lower top goes right. Nets are
   sorted topologically and each takes the track after its rightmost
   constrained predecessor, so nets that come close never share a track.
   If level opposite pins still overlap, one of the two nodes (a dummy
   first) is nudged to the nearest free Y within its layer's slack, or
   pushes the rest of the layer, and the channels are routed again (at
   most 8 rounds).
8. **Horizontal coordinates.** A layer is as wide as its widest node;
   nodes are left-aligned in it, so a narrower node's right-side ports get
   longer stubs to the channel (dummies pass straight through the layer).
   A channel is `max(LayerGap, leftZone + (tracks+1)·EdgeSpacing + rightZone)`
   wide; each label zone is at least `max(PortStub, EdgeSpacing)` and as
   wide as the labels it holds. Spare width widens the track spacing up to
   `2·EdgeSpacing`, the rest goes to the zones. A channel right of the last
   layer exists only for self-loops.
9. **Packing.** Components (tallest first) are packed in shelves; a block
   that fits under the previous one in its column is stacked there; the
   isolated block goes last. Shelf widths from 0.4 to 3 times the ideal
   width are tried and the arrangement closest to `AspectRatio` with the
   least wasted area wins.
10. **Routes.** Each edge's polyline is assembled from its stubs, channel
    tracks and dummy pass-throughs, then simplified (repeated and collinear
    points removed). Labels sit on the first horizontal segment next to the
    From node, 4 px from the node side and 2 px above the line, inside the
    label zone of its channel; labels of several edges leaving one port on
    one side are lined up along the line.

Score of a laid out component (lower is better), used to choose among
order candidates and height budgets:
`(4·crossings + Σ bends + 2·Σ max(bends − 4, 0) + 1) · sqrt(area / node area) · (1 + 3·skew)`,
where an edge with more than four bends costs extra (it no longer reads
as one jog) and `skew` is how far `|ln(aspect / AspectRatio)|` exceeds
`ln 1.2`.

Quality measures (`layout.Stats`): proper crossings between different
edges (a crossing point between two merge groups counts once, however many
merged edges pass it), bends, total length, layers (of the deepest
component). They are printed by `--stats` and used by tests and tuning.

Invariants, checked by the exported `layout.Validate` in tests over hand-made
cases and several hundred random ER-like graphs: no two nodes overlap; no
route enters a node; every route is orthogonal and starts/ends at its ports
on the sides it reports; a segment keeps `EdgeSpacing` from nodes it does
not touch; parallel segments of different edges are at least `EdgeSpacing`
apart unless the edges are merged into one port or share a port; labels do
not overlap nodes or each other; everything lies within the drawing; the
same input gives an identical result. `EdgeSpacing` must not exceed the
distance between neighbouring ports.

## Diagram

- A table box: header (name, kind marker for views), one row per column
  (key marker, name, type, nullability), an optional index section.
- Ports: one per column row (both sides use the same Y) plus one at the
  header for view dependency edges and for `--columns=none`.
- FK edge: from the first FK column's row of the child to the first
  referenced column's row of the parent. Label: `fk_name (a, b → x, y)`
  or shorter forms by `--edge-labels`.
- View dependencies: dashed edges from the view's header to the header of
  each relation it selects from.
- Collapsed references (`--collapse-ref`, `--collapse-threshold`): foreign
  keys into hub tables referenced from almost everywhere (`users`,
  `organizations`) are not passed to the layout; the first FK column's row
  of the child gets a small note `→ users` after its name, measured into the
  box width, and the hub's header counts them. Self-references stay edges.
  With `--columns none` there is no row to carry the note.
- Ends: crow's foot by default (many at the child, one at the parent,
  zero-or-one when the FK columns are nullable); `--notation=arrow|none`.

### Migrations

A directory given as input is a history of migrations. `internal/source/
migrations` finds the files by the layouts of the common tools
(golang-migrate, goose, dbmate, sql-migrate, Flyway, Prisma, Diesel,
Sqitch, plain numbered files) without being told which: down and undo
files are skipped, goose-style files keep only their up section (the rest
blanked, so warnings keep their line numbers), and files sort by the
version their name starts with, digit runs compared as numbers.

The files go one by one through a `sqldump.Session`, which keeps the
state of `sqldump.Parse` between texts and resets `search_path` for each,
as a new database session would. After each file the loader takes a copy
of the schema and `schema.Diff` compares it with the previous one. Renames
come from the session (`TakeRenames`), so a renamed table or column is a
rename and not a drop plus an add; renamed constraints and indexes are
found by their unchanged definitions. The result is
`schema.Schema.Migrations`: per migration, a list of `schema.Change`
(op, object, relation, name, detail). It goes into `inspect --json`, and
`render` accepts it back.

## HTML

One self-contained file: the SVG inline, CSS and a small vanilla JS (no
CDN): pan and zoom, hover over a table dims every table and edge not
connected to it, click pins the highlight, search box, tooltips with
comments and index definitions.

The same markup comes in three modes (`html.Mode`):

- **page** (`.html`): the diagram fills the browser window.
- **inline** (`.embed.html`, `--embed-mode inline`): a fragment for an HTML
  block of a wiki page, such as the Confluence HTML macro. It is a box
  `--embed-height` pixels high. Nothing in it reaches the host page, and
  the host page's CSS does not reach in:
  - every CSS rule, including the SVG's own, starts with the root's id
    (`#pgd-<hash of the content>`), and the root resets the inherited
    properties;
  - the descendants outside the SVG are reverted with `all: revert`, so the
    host's `button`, `input` or `div` rules do not apply;
  - the script is an IIFE called with the root's id. It finds its root
    through `document.currentScript`, so two copies of one diagram on one
    page both work, and looks up every element inside that root.

  The wheel scrolls the wiki page, Ctrl + wheel zooms, keys work only while
  the diagram has focus, and a button opens it full screen. A host that
  strips `<script>` but keeps `<style>` still gets hover dimming. The root
  carries `pgd-nojs`, which the script removes, and for every relation
  there is a rule `#root.pgd-nojs:has(.rel[data-i=N]:hover) :is(.rel,…)`
  `:not(<its edges, labels and neighbours>) { opacity: .12 }`.
- **iframe** (`--embed-mode iframe`): the page in `<iframe srcdoc>` with
  `sandbox="allow-scripts"`. The page runs in an opaque origin, with no
  access to the host or its cookies. It notices that it is framed and
  behaves as the inline mode does (Ctrl + wheel, full screen).

For a schema with a history the page gets the Changes panel. Each change
in the page data already points at the scene elements it is about today:
`render/html/history.go` walks the migrations newest first and keeps a map
from the names objects had to their names now, so a column added in 0004
and renamed in 0006 points at the renamed row, and an index dropped later
points at nothing. The script then only colours: the frames of changed
boxes, a badge with counts (`new`, `+2 −1 ~1`), a tinted band under
changed rows and index rows, the edges of changed foreign keys, all in
diff colours (green added, amber changed, blue renamed), and fades the
rest. The tooltip of a table or a column says in which migration it
appeared and last changed.
