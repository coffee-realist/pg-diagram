# pgdiagram

Draws an ER diagram of a PostgreSQL schema from one file: SVG, PNG, or a
self-contained interactive HTML page.

- **Input**: `pg_dump --schema-only` output, plain DDL, a directory of
  migrations, or a JSON export of a live database's catalog
  (`pgdiagram query`). SQL is parsed by a parser
  written in Go after PostgreSQL's own grammar. It builds the parse trees of
  libpg_query, the PostgreSQL parser as a library, and is tested to give the
  same result as libpg_query; there is no C code in the binary.
- **Tables and views**: views and materialized views are drawn as dashed boxes
  with dashed dependency edges to the relations they read; partitions fold
  into their parent.
- **Layout**: layered (Sugiyama-style) with crossing minimisation, height
  balancing for hub tables, and orthogonal channel routing that keeps parallel
  lines apart. Edges leave and enter at the rows of the key columns; edges into
  the same key merge into one bus. Labels show the constraint and its columns.
- **Interactive HTML**: hover a table to dim everything not connected to it,
  hover an edge for its details, click to pin, search, pan and zoom. One file,
  no network. Also as a fragment for a wiki page (Confluence HTML macro).
- **Migrations**: from a migrations directory, the page lists the
  migrations and highlights what the last N of them changed: new and
  changed tables, columns, keys and indexes in diff colours.

## Install

Needs Go 1.27+, nothing else: the binary is pure Go and static.

```bash
CGO_ENABLED=0 go install github.com/coffee-realist/pg-diagram/cmd/pgdiagram@latest
make build                                                # or build from a checkout into bin/
```

## Use

```bash
pg_dump --schema-only --no-owner mydb > schema.sql
pgdiagram render schema.sql -o er.html -o er.svg
```

Without access to `pg_dump`, export the catalog with `psql` (read-only query):

```bash
pgdiagram query > schema-query.sql
psql -XAtq -f schema-query.sql "postgres://localhost/mydb" > schema.json
pgdiagram render schema.json -o er.html
```

More:

```bash
pgdiagram render schema.sql -o er.png --scale 3 --theme classic --indexes section
pgdiagram render schema.sql --schema billing --exclude '*_audit' > billing.svg
pgdiagram render schema.sql -o orders.svg --focus orders --depth 2
pgdiagram render schema.sql -o er.svg --columns keys --labels columns   # compact view of a big schema
pgdiagram inspect schema.sql          # what was parsed: relations, FKs, indexes
pgdiagram inspect --json schema.sql   # the parsed model; render accepts it as input
```

### From migrations

Point `render` or `inspect` at the migrations directory instead of a file:

```bash
pgdiagram render db/migrations -o er.html               # the page highlights the last migration
pgdiagram render db/migrations -o er.html --changes 5   # ... or the last 5
pgdiagram inspect db/migrations --changes 3             # what the last 3 migrations changed, as text
```

The migrations are applied in order and the diagram shows the result.
The layouts of the common tools are recognised by themselves:

| Tool | Files |
| --- | --- |
| golang-migrate, Atlas, Drizzle, plain numbered files | `0001_init.up.sql` (`.down.sql` skipped), `20240101120000_init.sql` |
| goose, dbmate, sql-migrate | `00001_init.sql` with `-- +goose Up` / `-- migrate:up` / `-- +migrate Up` sections; down sections skipped |
| Flyway | `V1__init.sql`, `V1_2__more.sql`, then the repeatable `R__views.sql`; `U` files skipped |
| Prisma, Diesel | a directory per migration with `migration.sql` or `up.sql` |
| Sqitch | the order of `sqitch.plan`, the files of `deploy/` |

Files are applied in the order of their versions, compared as numbers:
`2_x` before `10_x`, `V1.2` before `V1.10`. Migrations can create, alter,
rename and drop tables, views, columns, keys, indexes and enum types;
data statements (INSERT, UPDATE) and functions are skipped.

In the HTML page, the Changes panel at the right lists the migrations,
newest first:
- **Last N of M**: the field and the slider choose how many of the latest
  migrations to highlight (`--changes` sets the start, 1 by default; keys
  `[` and `]` change it).
- **On the diagram**: new tables get a green frame and a `new` badge.
  Changed tables get an amber frame and a badge with counts (`+2 −1 ~1`:
  added, dropped, changed). Added, changed and renamed columns and indexes
  get a coloured band. New and changed foreign keys are coloured. With
  **fade the rest** the other tables fade.
- **Each migration**: click one to highlight everything since it and to
  see its changes; dropped objects are struck through there. Click a
  change to go to its table. Hover a migration to see its changes alone.
- **Show** zooms to the changed tables.
- **Tooltips** of a table or a column say in which migration it appeared
  and last changed, and for a table, what the highlighted migrations did
  to it.

`-o` may be repeated: the layout is computed once and written in every
format. The format follows the extension (`.svg`, `.png`, `.html`,
`.embed.html`); without `-o` the SVG goes to stdout. Exit codes: 0 success,
1 error, 2 wrong usage.

### In a wiki page (Confluence)

```bash
pgdiagram render schema.sql -o er.embed.html --embed-fonts=false
```

Paste the content of `er.embed.html` into an HTML block of the page (in
Confluence, the HTML macro). The fragment is a box 640 px high
(`--embed-height`) with the same interactivity as the page. Its styles and
script are scoped to the box, so the wiki page does not change it and it
does not change the wiki page. Inside a page:
- the wheel scrolls the page, and Ctrl + wheel zooms;
- keys work after a click on the diagram;
- ⛶ opens the diagram full screen.

What works depends on what the macro lets through:

| The macro keeps | You get |
| --- | --- |
| `<style>` and `<script>` (Confluence Data Center HTML macro) | everything |
| `<style>` only | the whole diagram fitted into the box, and hover dims unrelated tables (pure CSS); no zoom, search or tooltips |
| `<iframe>` with `srcdoc` | everything with `--embed-mode iframe`: the page in a sandboxed iframe, fully isolated from the wiki |
| neither | paste a PNG or SVG instead |

`--embed-fonts=false` makes the fragment about 4 times smaller (about
190 KB instead of 820 KB for 52 tables). Text is then measured for system
fonts, so it may fit a little less snugly. Several diagrams may share one page.

### Options of `render`

| Flag | Values (default first) | What |
| --- | --- | --- |
| `--theme` | `minimal`, `classic`, `dark` | minimal: monochrome hairlines; classic: header colour per schema, coloured key markers |
| `--columns` | `all`, `keys`, `none` | all columns, only PK/FK/unique ones, or headers only |
| `--types` | `true` | column types (nullable types are lighter and end with `?`) |
| `--indexes` | `none`, `marks`, `section` | `marks` flags indexed columns, `section` lists index definitions in the box |
| `--labels` | `full`, `columns`, `name`, `none`, `auto` | `full` = `fk_name: a, b → x, y`; `auto` hides names PostgreSQL generated (`orders_user_id_fkey`) |
| `--label-max-width` | `240` | longer labels are cut with `…`, the full text stays in tooltips |
| `--notation` | `crowsfoot`, `arrow`, `none` | edge ends; crow's foot shows optional (nullable) and one-to-one references |
| `--edge-style` | `square`, `rounded` | corners of edge bends |
| `--views`, `--view-edges` | `true` | draw views; draw their dependency edges |
| `--partitions` | `false` | draw partitions as separate tables |
| `--schema`, `--include`, `--exclude` | globs | select relations; a glob matches `schema.name` and the bare name |
| `--focus`, `--depth` | glob, `1` | only the neighbourhood of some relations, following FKs and view dependencies |
| `--collapse-ref` | glob | foreign keys into matching relations are not drawn: the FK column gets a note `→ users` instead, the target's header counts them (`← 57`); repeatable |
| `--collapse-threshold` | `0` | the same for every relation referenced by more than N other relations (`users`, `organizations`); 0 is off |
| `--title` | | title above the diagram (and the HTML page title) |
| `--scale` | `2` | PNG pixels per diagram pixel (lowered with a warning above 64 Mpx) |
| `--embed-mode` | `inline`, `iframe` | the `.embed.html` fragment: scoped markup, or the page in a sandboxed `<iframe srcdoc>` |
| `--embed-height` | `640` | height of the `.embed.html` fragment, px |
| `--embed-fonts` | `true` | embed the fonts into SVG/HTML, so text renders exactly as measured (about 630 KB) |
| `--changes` | `1` | from a migrations directory: how many of the latest migrations the HTML page highlights when it opens; 0 is none |
| `--aspect` | `1.6` | desired width/height ratio |
| `--effort` | `2` | 1 fast … 3 fewest crossings |
| `--merge-edges` | `true` | edges into the same key share one bus line |
| `--node-gap`, `--layer-gap`, `--edge-spacing` | `28`, `56`, `10` | spacing in px |
| `--stats` | | print crossings, bends, size, timings and collapsed relations to stderr |

For a large schema, the biggest win is `--collapse-threshold 20`: references
to hub tables (`users`, `organizations`) become column notes, and the rest of
the graph falls apart into readable modules. On `testdata/large.sql` (241
relations, 862 edges) this takes crossings from ~3170 to ~190. Then
`--labels auto` (or `columns`) and a lower `--label-max-width`: label width
sets the width of the gaps between table columns. For a whole-database poster
add `--columns keys`; for one area use `--focus`.

## The parser as a Go library

The SQL parser and its parse tree types are packages of their own, with no
dependencies outside the standard library:

- `pkg/pgast`: PostgreSQL parse trees as plain Go structs, `Walk` and
  `Inspect` in the manner of `go/ast`, and `encoding/json` support for
  libpg_query's JSON. Node names and fields follow PostgreSQL's parse nodes
  and enum values keep their PostgreSQL names in JSON, so a tree can be
  compared with the one libpg_query gives for the same SQL. `Node` is an
  interface, as in `go/ast`, and enum constants have Go names (`SortByAsc`
  for `SORTBY_ASC`). It holds the nodes `pgparser` builds: 103 node types
  and 38 enums.
- `pkg/pgparser`: `Parse`, `Split`, `Deparse`, `DeparseSelect`,
  `QuoteIdent`. It parses the statements that describe a schema (CREATE
  TABLE, VIEW, INDEX, TYPE, ALTER TABLE, COMMENT, SET), those migrations
  use to change one (DROP of relations, indexes, types and schemas,
  RENAME, SET SCHEMA, ALTER TYPE ... ADD VALUE) and SELECT with every
  expression of PostgreSQL 17; other statements are skipped unchecked.

```go
res, err := pgparser.Parse("CREATE TABLE t (id int PRIMARY KEY, total numeric CHECK (total >= 0))")
if err != nil {
	var se *pgparser.SyntaxError // message and offset as PostgreSQL reports them
	...
}
pgast.Inspect(res, func(n pgast.Node) bool {
	if c, ok := n.(*pgast.Constraint); ok && c.GetRawExpr() != nil {
		expr, _ := pgparser.Deparse(c.GetRawExpr()) // total >= 0
	}
	return true
})
```

The node types are written by hand in `pkg/pgast/schema_*.go`; each field's
json tag holds its libpg_query key. `tools/pgastgen` (standard library only)
generates the getters, enum names, `Walk` and the JSON of node fields from
them: run `make pgast` after changing the schema, and a test fails if the
generated files are stale.

pgdiagram itself has no dependencies outside the Go standard library either:
`go.mod` lists none.

## Development

```bash
make help        # targets
make test        # unit tests
make lint        # golangci-lint (config in .golangci.yml)
make fuzz        # fuzz the parsers
make bench       # layout benchmark
make examples    # render testdata/ into out/
```

The SQL parser is checked against libpg_query, the C parser PostgreSQL's
grammar is built into:

- `testdata/parser/golden` holds what a cgo build of pgdiagram on libpg_query
  (branch `cgo`) makes of every test schema: `inspect --json` and the
  warnings. `make goldens ORACLE=<that binary>` records them again, and the
  tests compare the parser with them byte for byte.
- `tools/pgoracle` is a separate module with cgo. It prints libpg_query's
  parse tree, deparse or statement split for SQL on stdin. The trees and
  deparses in `testdata/parser/ast` come from it (see
  `tools/pgoracle/tables`).
- `make oracle-test PGORACLE=<build of tools/pgoracle>` mutates every test
  statement (a token deleted, doubled, or the text cut after it) and requires
  the same verdict and the same error as libpg_query, and compares the
  deparse of about 20,000 expressions and statements with libpg_query's.
  `make print-golden PGORACLE=...` records those deparses in
  `pkg/pgparser/testdata/print`, which the tests compare with in every run.

Architecture and the layout algorithm are described in
[docs/design.md](docs/design.md). Test schemas live in `testdata/`:
`shop.sql` (a pg_dump of `shop.ddl.sql`, 55 relations), `shop.json` (the
same database through `pgdiagram query`), `plain.sql` (hand-written DDL),
`large.sql` (241 relations, made by `go run ./tools/genschema`),
`migrations/` (a history of 10 golang-migrate migrations).

## Limits

- CHECK and EXCLUDE constraints, domains and composite types are not drawn.
- View columns computed by expressions have no type in SQL input (the catalog
  JSON has them).
- Dependencies of views that read tables only through functions are not
  found.
- Migrations: changes made inside functions, `DO` blocks or by `psql`
  meta-commands are not seen; expression indexes keep a dropped column's
  name, and a view keeps its column names when a column it reads is
  renamed.
- The SQL parser covers everything a schema dump contains, SQL/JSON and XML
  functions included. Two things are not covered, and libpg_query accepts
  both:
  - data-modifying statements inside a WITH (`WITH x AS (INSERT ...)`),
    which a view cannot contain;
  - in JSON_TABLE, a column named `nested` whose type is named `path`.

## License

pgdiagram is released under the [MIT License](LICENSE).

It contains code derived from other projects, under their own permissive
licences:

- `pkg/pgparser`: the lexer, keywords and grammar follow PostgreSQL's
  `scan.l`, `kwlist.h` and `gram.y`, and the node types of `pkg/pgast` its
  parse node definitions (PostgreSQL Licence, in
  [pkg/pgparser/NOTICE](pkg/pgparser/NOTICE)). The deparser is our own: it
  was written from the output of libpg_query, not from its code.
- `internal/vector`: the part of `golang.org/x/image/vector` pgdiagram uses
  (BSD 3-Clause, [internal/vector/LICENSE](internal/vector/LICENSE)).
- `internal/fonts/gofont`: the Go fonts by Bigelow & Holmes (BSD 3-Clause,
  [internal/fonts/gofont/LICENSE](internal/fonts/gofont/LICENSE)); the
  licence also covers the copies of the fonts that pgdiagram embeds in SVG
  and HTML output.
