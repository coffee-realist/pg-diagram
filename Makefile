# GNU make
.DEFAULT_GOAL := help
SHELL := /bin/sh
.SHELLFLAGS := -eu -c

GO      ?= go
BIN     ?= bin/pgdiagram
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS ?= -s -w -X github.com/coffee-realist/pg-diagram/internal/cli.Version=$(VERSION)
OUT     ?= out

.PHONY: help build install test test-race lint fuzz bench examples goldens oracle-test pgast clean

help: ## list the targets
	@awk 'BEGIN { FS = ":.*## " } /^[a-zA-Z0-9_.\/-]+:.*## / { printf "%-10s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# The parser is pure Go; without cgo the binary is static as well.
export CGO_ENABLED ?= 0

build: ## build a static binary into bin/ (pure Go, no C compiler needed)
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/pgdiagram

install: ## go install the binary
	$(GO) install -trimpath -ldflags '$(LDFLAGS)' ./cmd/pgdiagram

test: ## run the tests
	$(GO) test ./...

test-race: ## run the tests with the race detector
	$(GO) test -race ./...

lint: ## run golangci-lint
	golangci-lint run ./...

fuzz: ## fuzz the parsers for 30s each
	$(GO) test ./internal/source/sqldump -run '^$$' -fuzz FuzzParse -fuzztime 30s
	$(GO) test ./pkg/pgparser -run '^$$' -fuzz FuzzGramStatement -fuzztime 30s
	$(GO) test ./pkg/pgparser -run '^$$' -fuzz FuzzExpr -fuzztime 30s
	$(GO) test ./internal/source/catalog -run '^$$' -fuzz FuzzParse -fuzztime 30s

bench: ## benchmark the layout engine
	$(GO) test ./internal/layout -run '^$$' -bench . -benchmem

examples: build ## render the test schemas into out/
	mkdir -p $(OUT)
	$(BIN) render testdata/shop.sql -o $(OUT)/shop.svg -o $(OUT)/shop.html -o $(OUT)/shop.png --stats
	$(BIN) render testdata/shop.sql -o $(OUT)/shop-classic.png --theme classic --indexes section
	$(BIN) render testdata/large.sql -o $(OUT)/large.html -o $(OUT)/large.svg --stats --collapse-threshold 20 --labels auto
	$(BIN) render testdata/shop.sql -o $(OUT)/shop.embed.html --embed-fonts=false

ORACLE ?=
PGORACLE ?=
PG_QUERY_GO ?= github.com/pganalyze/pg_query_go/v6@v6.2.5

pgast: ## regenerate pkg/pgast from pg_query.pb.go of PG_QUERY_GO (downloads it if it is not in the module cache)
	$(GO) mod download $(PG_QUERY_GO)
	$(GO) run ./tools/pgastgen -in "$$($(GO) env GOMODCACHE)/$(PG_QUERY_GO)/pg_query.pb.go" -out pkg/pgast

oracle-test: ## compare syntax errors with libpg_query on mutated statements (PGORACLE=<build of tools/pgoracle>)
	@test -n "$(PGORACLE)" || { echo 'set PGORACLE to a build of tools/pgoracle (needs cgo)' >&2; exit 2; }
	PGORACLE=$(PGORACLE) $(GO) test -count=1 -run TestMutationsMatchOracle -timeout 20m ./pkg/pgparser

goldens: ## regenerate testdata/parser/golden with ORACLE=<a cgo build of pgdiagram from branch cgo>
	@test -n "$(ORACLE)" || { echo 'set ORACLE to a cgo build of pgdiagram (branch cgo)' >&2; exit 2; }
	for f in testdata/*.sql testdata/parser/*.sql; do \
		b=$$(basename $$f .sql); \
		$(ORACLE) inspect --json $$f > testdata/parser/golden/$$b.json 2> testdata/parser/golden/$$b.warn || true; \
	done

clean: ## remove build output
	rm -rf bin $(OUT)
