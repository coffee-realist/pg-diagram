// Package pgast holds the PostgreSQL parse tree types of libpg_query: the
// protobuf messages that pg_query_go generates from pg_query.proto
// (pg_query.pb.go) and its node constructors (makefuncs.go), copied
// unchanged from github.com/pganalyze/pg_query_go/v6 v6.2.5 under its BSD
// licence (LICENSE) except for the package clause.
//
// They are copied rather than imported because importing pg_query_go also
// compiles libpg_query through cgo whenever a C compiler is present. The
// pure-Go parser of internal/source/sqldump builds these same trees, so the
// code that reads them is the same as in the cgo and WebAssembly builds.
//
// Do not edit the copied files; to update, copy them again from a newer
// pg_query_go release.
package pgast
