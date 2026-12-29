// Package migrations builds a schema by replaying a directory of SQL
// migrations in order, and records what each migration changed.
//
// It reads the layouts of the common tools without being told which:
//   - one file per migration: golang-migrate (0001_x.up.sql, .down.sql
//     skipped), goose, dbmate and sql-migrate (the up section between their
//     markers), Flyway (V1_2__x.sql, then the repeatable R__x.sql; undo
//     files skipped), Atlas, Drizzle and plain numbered files;
//   - one directory per migration: Prisma (migration.sql), Diesel (up.sql);
//   - Sqitch: the order of sqitch.plan, the files of deploy/.
//
// Files sort by the version their name starts with, numerically, so 2 comes
// before 10 and 1.2 before 1.10.
package migrations

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/coffee-realist/pg-diagram/internal/schema"
	"github.com/coffee-realist/pg-diagram/internal/source/sqldump"
)

// Options tune Load.
type Options struct {
	// Warn receives non-fatal problems, such as skipped statements, each
	// prefixed with the file it is about.
	Warn func(msg string)
	// MaxBytes caps the size of all files together; 0 means no cap.
	MaxBytes int64
}

// ErrNoMigrations is returned for a directory without migration files.
var ErrNoMigrations = errors.New("migrations: no .sql migration files found")

// ErrTooLarge is returned when the files together exceed Options.MaxBytes.
var ErrTooLarge = errors.New("migrations: files larger than the input limit")

// maxFiles bounds the files of a directory; real histories have hundreds
// to a few thousand.
const maxFiles = 100_000

// file is one migration to apply.
type file struct {
	path    string // relative to the directory, with slashes
	version string
	name    string
}

// Load replays the migrations of dir and returns the resulting schema, with
// schema.Schema.Migrations listing each migration and its changes.
func Load(ctx context.Context, dir string, opts Options) (*schema.Schema, error) {
	files, err := list(os.DirFS(dir))
	if err != nil {
		return nil, err
	}
	// The session's warnings go to the file being applied.
	var warn func(string)
	sess := sqldump.NewSession(sqldump.Options{Warn: func(msg string) {
		if warn != nil {
			warn(msg)
		}
	}})
	prev := &schema.Schema{}
	var history []schema.Migration
	var total int64
	parsed := 0
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.path)))
		if err != nil {
			return nil, fmt.Errorf("migrations: %w", err)
		}
		total += int64(len(src))
		if opts.MaxBytes > 0 && total > opts.MaxBytes {
			return nil, ErrTooLarge
		}
		src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")) // UTF-8 byte order mark
		warn = prefixed(opts.Warn, f.path)
		n, err := sess.Apply(ctx, upSection(src))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.path, err)
		}
		parsed += n
		cur := sess.Schema()
		history = append(history, schema.Migration{
			Version: f.version,
			Name:    f.name,
			File:    f.path,
			Changes: schema.Diff(prev, cur, renames(sess.TakeRenames())),
		})
		prev = cur
	}
	if parsed == 0 {
		return nil, sqldump.ErrNoStatements
	}
	prev.Migrations = history
	return prev, nil
}

func prefixed(warn func(string), name string) func(string) {
	if warn == nil {
		return nil
	}
	return func(msg string) { warn(name + ": " + msg) }
}

func renames(rs []sqldump.Rename) []schema.Rename {
	out := make([]schema.Rename, len(rs))
	for i, r := range rs {
		out[i] = schema.Rename{Relation: r.Relation, OldRelation: r.OldRelation, Column: r.Column, OldColumn: r.OldColumn}
	}
	return out
}

// list finds the migrations of a directory in the order to apply them.
func list(fsys fs.FS) ([]file, error) {
	if plan, err := fs.ReadFile(fsys, "sqitch.plan"); err == nil {
		return sqitchFiles(fsys, plan)
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	var files, repeatable []file
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 {
			st, err := fs.Stat(fsys, name)
			if err != nil {
				continue
			}
			isDir = st.IsDir()
		}
		if isDir {
			if p, ok := dirMigration(fsys, name); ok {
				v, n := splitName(name)
				files = append(files, file{path: p, version: v, name: n})
			}
			continue
		}
		stem, ok := upFile(name)
		if !ok {
			continue
		}
		if m := flyway.FindStringSubmatch(stem); m != nil {
			switch m[1] {
			case "U", "u":
				continue // undo
			case "R", "r":
				repeatable = append(repeatable, file{path: name, version: "R", name: humanize(m[3])})
				continue
			}
			files = append(files, file{path: name, version: strings.ReplaceAll(m[2], "_", "."), name: humanize(m[3])})
			continue
		}
		v, n := splitName(stem)
		files = append(files, file{path: name, version: v, name: n})
	}
	if len(files)+len(repeatable) > maxFiles {
		return nil, fmt.Errorf("migrations: more than %d files", maxFiles)
	}
	byVersion := func(a, b file) int {
		if c := naturalCompare(a.version, b.version); c != 0 {
			return c
		}
		return naturalCompare(a.path, b.path)
	}
	slices.SortStableFunc(files, byVersion)
	// Flyway applies repeatable migrations after the versioned ones, in
	// the order of their descriptions.
	slices.SortStableFunc(repeatable, func(a, b file) int { return naturalCompare(a.path, b.path) })
	files = append(files, repeatable...)
	if len(files) == 0 {
		return nil, ErrNoMigrations
	}
	return files, nil
}

// flyway matches the stem of a Flyway file name: V1_2__desc, U1__desc,
// R__desc.
var flyway = regexp.MustCompile(`^([VUR])([0-9][0-9._]*)?__(.*)$`)

// upFile reports whether a file name is an up migration and returns it
// without its extensions.
func upFile(name string) (string, bool) {
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".sql") {
		return "", false
	}
	stem := name[:len(name)-len(".sql")]
	if suffix, ok := direction(stem); ok {
		if suffix != "up" {
			return "", false
		}
		stem = stem[:len(stem)-len(suffix)-1]
	}
	return stem, true
}

// direction returns the "up", "down", "undo" or "rollback" a stem ends with
// after a separator: 0001_init.up, 0001_init_down.
func direction(stem string) (string, bool) {
	lower := strings.ToLower(stem)
	for _, d := range []string{"up", "down", "undo", "rollback"} {
		if len(lower) > len(d) && strings.HasSuffix(lower, d) && strings.ContainsRune("._-", rune(lower[len(lower)-len(d)-1])) {
			return d, true
		}
	}
	return "", false
}

// dirMigration returns the up file of a directory that holds one migration:
// up.sql (Diesel), migration.sql (Prisma), or its only up .sql file.
func dirMigration(fsys fs.FS, dir string) (string, bool) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return "", false
	}
	var ups []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch strings.ToLower(e.Name()) {
		case "up.sql", "migration.sql":
			return path.Join(dir, e.Name()), true
		}
		if _, ok := upFile(e.Name()); ok {
			ups = append(ups, e.Name())
		}
	}
	if len(ups) == 1 {
		return path.Join(dir, ups[0]), true
	}
	return "", false
}

// sqitchFiles reads the changes of a Sqitch plan: one per line that is not
// a pragma (%), a tag (@), a comment (#) or blank, applied from deploy/.
func sqitchFiles(fsys fs.FS, plan []byte) ([]file, error) {
	var files []file
	sc := bufio.NewScanner(bytes.NewReader(plan))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.ContainsRune("%@#", rune(line[0])) {
			continue
		}
		change, _, _ := strings.Cut(line, " ")
		change, _, _ = strings.Cut(change, "\t")
		p := path.Join("deploy", change+".sql")
		if _, err := fs.Stat(fsys, p); err != nil {
			return nil, fmt.Errorf("migrations: sqitch.plan names %s: %w", change, err)
		}
		files = append(files, file{path: p, name: humanize(change)})
		if len(files) > maxFiles {
			return nil, fmt.Errorf("migrations: more than %d files", maxFiles)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("migrations: sqitch.plan: %w", err)
	}
	if len(files) == 0 {
		return nil, ErrNoMigrations
	}
	return files, nil
}

// version matches the version a migration name starts with: 0042,
// 20240101120000, 2024-01-01-120000, 1.2.
var version = regexp.MustCompile(`^[0-9]+(?:[._-][0-9]+)*`)

// splitName cuts a file or directory name into its version and its
// description.
func splitName(stem string) (string, string) {
	v := version.FindString(stem)
	return v, humanize(strings.TrimLeft(stem[len(v):], "._- "))
}

// humanize turns a description written for a file name into words.
func humanize(s string) string {
	s = strings.NewReplacer("__", " ", "_", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// naturalCompare orders strings with their digit runs compared as numbers.
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if c := len(na) - len(nb); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// upSection keeps the up part of a file that marks its sections (goose,
// dbmate, sql-migrate) and blanks the rest, so line numbers stay true.
// A file without markers is all up.
func upSection(src []byte) []byte {
	lines := bytes.SplitAfter(src, []byte("\n"))
	marked := false
	for _, ln := range lines {
		if marker(ln) != 0 {
			marked = true
			break
		}
	}
	if !marked {
		return src
	}
	out := make([]byte, 0, len(src))
	up := false
	for _, ln := range lines {
		switch marker(ln) {
		case 'u':
			up = true
		case 'd':
			up = false
		default:
			if up {
				out = append(out, ln...)
				continue
			}
		}
		if bytes.HasSuffix(ln, []byte("\n")) {
			out = append(out, '\n')
		}
	}
	return out
}

// marker returns 'u' or 'd' for a line that starts an up or a down
// section, else 0.
func marker(ln []byte) byte {
	s := strings.ToLower(strings.TrimSpace(string(ln)))
	if !strings.HasPrefix(s, "--") {
		return 0
	}
	s = strings.Join(strings.Fields(strings.TrimPrefix(s, "--")), " ")
	switch s {
	case "+goose up", "migrate:up", "+migrate up":
		return 'u'
	case "+goose down", "migrate:down", "+migrate down":
		return 'd'
	}
	return 0
}
