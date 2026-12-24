// Package source loads a schema file in any supported format: catalog JSON
// (internal/source/catalog) or SQL (internal/source/sqldump).
package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/source/catalog"
	"github.com/coffee-realist/pg-diagram/internal/source/sqldump"
)

// MaxInputBytes caps the input size; schema files are far smaller, and
// the cap keeps a wrong file (a data dump, /dev/zero) from eating memory.
const MaxInputBytes = 256 << 20

// ErrTooLarge is returned when the input exceeds MaxInputBytes.
var ErrTooLarge = fmt.Errorf("source: input larger than %d MiB", MaxInputBytes>>20)

// Options tune Load.
type Options struct {
	// Warn receives non-fatal problems such as skipped SQL statements.
	Warn func(msg string)
}

// Load reads a schema from r. A document whose first non-blank byte is "{"
// is catalog JSON; anything else is SQL.
func Load(ctx context.Context, r io.Reader, opts Options) (*schema.Schema, error) {
	return load(ctx, r, opts, MaxInputBytes)
}

func load(ctx context.Context, r io.Reader, opts Options, limit int64) (*schema.Schema, error) {
	src, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("source: read: %w", err)
	}
	if int64(len(src)) > limit {
		return nil, ErrTooLarge
	}
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")) // UTF-8 byte order mark
	if isJSON(src) {
		return catalog.Parse(src)
	}
	return sqldump.Parse(ctx, src, sqldump.Options{Warn: opts.Warn})
}

// LoadFile loads a schema from the named file; "-" reads standard input.
func LoadFile(ctx context.Context, path string, opts Options) (*schema.Schema, error) {
	if path == "-" {
		return Load(ctx, os.Stdin, opts)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	s, err := Load(ctx, f, opts)
	err = errors.Join(err, f.Close())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func isJSON(src []byte) bool {
	trimmed := bytes.TrimLeft(src, " \t\r\n")
	return len(trimmed) > 0 && trimmed[0] == '{'
}
