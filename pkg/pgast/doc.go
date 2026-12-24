// Package pgast holds PostgreSQL parse trees as plain Go structs: the
// statements, expressions and other nodes that package pgparser builds and
// that pgdiagram reads a schema from.
//
// Node names, fields and enum values follow PostgreSQL's parse nodes
// (nodes/parsenodes.h and primnodes.h), and the JSON encoding is the one
// libpg_query's pg_query_parse writes, so a tree can be compared with the
// tree libpg_query gives for the same SQL. A Node holds one node of any
// kind through a wrapper (&Node{Node: &Node_RangeVar{RangeVar: ...}}), and
// every field has a getter that is safe on a nil node. Walk and Inspect
// traverse a tree as their namesakes in go/ast do. Decoding JSON refuses
// keys the structs have no field for.
//
// The package holds only the nodes that pgparser builds, that its tests
// read from trees recorded with libpg_query, and the nodes they refer to.
//
// The schema is hand-maintained in the files schema_*.go: node structs
// with the JSON key of each field in its json tag, enums, and directives
// that tell the generator the rest. The files *_gen.go are generated from
// it by tools/pgastgen, whose documentation describes the schema. After a
// change to the schema, regenerate them with
//
//	go generate ./pkg/pgast
//
// or make pgast.
package pgast

//go:generate go run ../../tools/pgastgen -dir .
