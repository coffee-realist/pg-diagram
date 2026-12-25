// Package pgast holds PostgreSQL parse trees as plain Go structs: the
// statements, expressions and other nodes that package pgparser builds and
// that pgdiagram reads a schema from.
//
// Node names and fields follow PostgreSQL's parse nodes
// (nodes/parsenodes.h, primnodes.h and value.h), and the JSON encoding is
// the one libpg_query's pg_query_parse writes, so a tree can be compared
// with the tree libpg_query gives for the same SQL. Node is an interface, as
// in go/ast: every node type implements it, a field or a list that holds
// nodes of any kind has type Node or []Node, and a type switch tells the
// kind. The value nodes Integer, Float, Boolean, String and BitString also
// implement Value, the type of the value of an A_Const. Every field has a
// getter that is safe on a nil node. Walk and Inspect traverse a tree as
// their namesakes in go/ast do. Decoding JSON refuses keys that a node has
// no field for.
//
// The constants of an enum have Go names, such as SortByAsc; their
// PostgreSQL names, such as SORTBY_ASC, are their names in JSON and what
// String returns. They are numbered in PostgreSQL's order from zero, so the
// zero value of an enum field is its first value, as in a node that
// makeNode has just made.
//
// The package holds only the nodes that pgparser builds, that its tests
// read from trees recorded with libpg_query, and the nodes they refer to.
//
// The schema is hand-maintained in the files schema_*.go: node structs
// with the JSON key of each field in its json tag, and enums. The files
// *_gen.go are generated from it by tools/pgastgen, whose documentation
// describes the schema. After a change to the schema, regenerate them with
//
//	go generate ./pkg/pgast
//
// or make pgast.
package pgast

//go:generate go run ../../tools/pgastgen -dir .
