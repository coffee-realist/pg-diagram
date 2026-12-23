# Oracle tables of the expression parser

`testdata/parser/ast/exprs.jsonl` and `selects.jsonl` hold expressions and
SELECT statements with the parse tree and deparse that libpg_query gives
them; `internal/source/sqldump/gram_expr_test.go` checks the pure-Go parser
and deparser against them. To regenerate, from the repository root, with a
build of `tools/pgoracle`:

```bash
python3 tools/pgoracle/tables/extract.py testdata/*.sql testdata/parser/*.sql > /tmp/extracted.json
python3 tools/pgoracle/tables/gen.py "$PGORACLE" /tmp/extracted.json \
    tools/pgoracle/tables/edge_exprs.txt tools/pgoracle/tables/edge_selects.txt testdata/parser/ast
```

`edge_exprs.txt` and `edge_selects.txt` are hand-written edge cases, one per
line; `extract.py` collects defaults, CHECKs, index expressions and view
queries from the schemas.
