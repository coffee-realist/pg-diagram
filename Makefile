# GNU make
.DEFAULT_GOAL := help
SHELL := /bin/sh
.SHELLFLAGS := -eu -c

GO      ?= go
BIN     ?= bin/pgdiagram
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS ?= -s -w -X pgdiagram/internal/cli.Version=$(VERSION)
OUT     ?= out

.PHONY: help build build-purego install test test-purego test-race lint fuzz bench examples clean

help: ## list the targets
	@awk 'BEGIN { FS = ":.*## " } /^[a-zA-Z0-9_.\/-]+:.*## / { printf "%-10s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## build the binary into bin/ (with cgo when a C compiler is found, else pure Go)
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/pgdiagram

build-purego: ## build a static pure-Go binary into bin/ (parser in WebAssembly, no C compiler)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-purego ./cmd/pgdiagram

install: ## go install the binary
	$(GO) install -trimpath -ldflags '$(LDFLAGS)' ./cmd/pgdiagram

test: ## run the tests
	$(GO) test ./...

test-purego: ## run the tests of the pure-Go build
	CGO_ENABLED=0 $(GO) test ./...

test-race: ## run the tests with the race detector
	$(GO) test -race ./...

lint: ## run golangci-lint
	golangci-lint run ./...

fuzz: ## fuzz the parsers for 30s each
	$(GO) test ./internal/source/sqldump -run '^$$' -fuzz FuzzParse -fuzztime 30s
	$(GO) test ./internal/source/catalog -run '^$$' -fuzz FuzzParse -fuzztime 30s

bench: ## benchmark the layout engine
	$(GO) test ./internal/layout -run '^$$' -bench . -benchmem

examples: build ## render the test schemas into out/
	mkdir -p $(OUT)
	$(BIN) render testdata/shop.sql -o $(OUT)/shop.svg -o $(OUT)/shop.html -o $(OUT)/shop.png --stats
	$(BIN) render testdata/shop.sql -o $(OUT)/shop-classic.png --theme classic --indexes section
	$(BIN) render testdata/large.sql -o $(OUT)/large.html -o $(OUT)/large.svg --stats --collapse-threshold 20 --labels auto
	$(BIN) render testdata/shop.sql -o $(OUT)/shop.embed.html --embed-fonts=false

clean: ## remove build output
	rm -rf bin $(OUT)
