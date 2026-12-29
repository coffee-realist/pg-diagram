package cli

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const shop = "../../testdata/shop.sql"

func run(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Run(context.Background(), args, IO{In: strings.NewReader(stdin), Out: &out, Err: &errb})
	return code, out.String(), errb.String()
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no input", []string{"render"}, "accepts 1 arg"},
		{"unknown command", []string{"bogus"}, "unknown command"},
		{"unknown flag", []string{"render", shop, "--nope"}, "unknown flag"},
		{"bad theme", []string{"render", shop, "--theme", "neon"}, "neon"},
		{"bad columns", []string{"render", shop, "--columns", "some"}, "some"},
		{"bad effort", []string{"render", shop, "--effort", "9"}, "--effort"},
		{"bad scale", []string{"render", shop, "--scale", "0"}, "--scale"},
		{"unknown extension", []string{"render", shop, "-o", "x.pdf"}, "x.pdf"},
		{"two stdouts", []string{"render", shop, "-o", "-", "-o", "-"}, "only once"},
		{"overwrite input", []string{"render", shop, "-o", shop, "-f", "svg"}, "overwrite the input"},
		{"bad glob", []string{"render", shop, "--include", "[", "-o", "-"}, "["},
		{"bad collapse glob", []string{"render", shop, "--collapse-ref", "[", "-o", "-"}, "--collapse-ref"},
		{"negative collapse threshold", []string{"render", shop, "--collapse-threshold", "-1"}, "--collapse-threshold"},
		{"bad embed mode", []string{"render", shop, "-f", "embed", "--embed-mode", "object"}, "--embed-mode"},
		{"bad embed height", []string{"render", shop, "-f", "embed", "--embed-height", "10"}, "--embed-height"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, _, stderr := run(t, "", tt.args...)
			if code != ExitUsage {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitUsage, stderr)
			}
			if !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr %q does not mention %q", stderr, tt.want)
			}
		})
	}
}

func TestMissingFile(t *testing.T) {
	t.Parallel()
	code, _, stderr := run(t, "", "render", "no-such-file.sql")
	if code != ExitError || !strings.Contains(stderr, "no-such-file.sql") {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
}

func TestInspect(t *testing.T) {
	t.Parallel()
	code, out, stderr := run(t, "", "inspect", shop)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"auth.users", "materialized view", "foreign keys"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary lacks %q", want)
		}
	}
}

func TestInspectJSONRoundTrip(t *testing.T) {
	t.Parallel()
	code, js, stderr := run(t, "", "inspect", "--json", shop)
	if code != ExitOK {
		t.Fatalf("inspect: exit %d: %s", code, stderr)
	}
	// The JSON model is an input format too.
	code, again, stderr := run(t, js, "inspect", "--json", "-")
	if code != ExitOK {
		t.Fatalf("inspect -: exit %d: %s", code, stderr)
	}
	if js != again {
		t.Error("JSON changed after a round trip")
	}
}

func TestQuery(t *testing.T) {
	t.Parallel()
	code, out, _ := run(t, "", "query")
	if code != ExitOK || !strings.Contains(out, "pg_catalog") {
		t.Fatalf("code %d, output %.80q", code, out)
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()
	code, out, _ := run(t, "", "version")
	if code != ExitOK || !strings.HasPrefix(out, "pgdiagram ") {
		t.Fatalf("code %d, output %q", code, out)
	}
}

func TestRenderStdout(t *testing.T) {
	t.Parallel()
	code, out, stderr := run(t, "", "render", shop, "--embed-fonts=false", "--stats")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "<svg") || !strings.Contains(out, "users") {
		t.Errorf("stdout is not an SVG of the schema: %.100q", out)
	}
	if !strings.Contains(stderr, "crossings") {
		t.Errorf("--stats printed nothing: %q", stderr)
	}
}

func TestRenderFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	svgPath := filepath.Join(dir, "er.svg")
	htmlPath := filepath.Join(dir, "er.html")
	pngPath := filepath.Join(dir, "er.png")
	code, _, stderr := run(t, "", "render", shop, "-q",
		"-o", svgPath, "-o", htmlPath, "-o", pngPath, "--scale", "1",
		"--theme", "classic", "--indexes", "section", "--edge-style", "rounded")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, p := range []string{svgPath, htmlPath} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte("<svg")) {
			t.Errorf("%s has no SVG", p)
		}
	}
	f, err := os.Open(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := png.Decode(f); err != nil {
		t.Errorf("PNG does not decode: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Errorf("want only the 3 outputs in %s, got %d entries (temporary files left?)", dir, len(entries))
	}
}

func TestRenderFocus(t *testing.T) {
	t.Parallel()
	code, out, stderr := run(t, "", "render", shop, "--focus", "auth.roles", "--depth", "1", "--embed-fonts=false")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Contains(out, `data-rel="billing.`) {
		t.Error("focus on auth.roles drew billing tables")
	}
	if !strings.Contains(out, `data-rel="auth.user_roles"`) {
		t.Error("focus lost a direct neighbour")
	}
}

func TestRenderNothingLeft(t *testing.T) {
	t.Parallel()
	code, _, stderr := run(t, "", "render", shop, "--schema", "nope")
	if code != ExitError || !strings.Contains(stderr, "nothing to draw") {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
}

func TestRenderCollapse(t *testing.T) {
	t.Parallel()
	code, out, stderr := run(t, "", "render", shop, "--embed-fonts=false", "--stats", "--collapse-ref", "auth.users")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `class="t-ref"`) || !strings.Contains(out, "→ auth.users") {
		t.Errorf("no reference notes in the SVG")
	}
	if !strings.Contains(stderr, "collapsed 25 references into 1 relation: auth.users (25)") {
		t.Errorf("--stats does not report the collapsed relation: %q", stderr)
	}
	if strings.Contains(stderr, "hint:") {
		t.Errorf("hint printed although collapsing is on: %q", stderr)
	}
}

func TestRenderHubHint(t *testing.T) {
	t.Parallel()
	// A hub referenced by 26 tables.
	var ddl strings.Builder
	ddl.WriteString("CREATE TABLE public.hub (id bigint PRIMARY KEY);\n")
	for i := range 26 {
		fmt.Fprintf(&ddl, "CREATE TABLE public.t%d (id bigint PRIMARY KEY, hub_id bigint REFERENCES public.hub (id));\n", i)
	}
	const want = "hint: public.hub is referenced by 26 tables; --collapse-threshold 25 draws such references as column notes\n"
	tests := []struct {
		name string
		args []string
		hint bool
	}{
		{"default", nil, true},
		{"quiet", []string{"-q"}, false},
		{"threshold", []string{"--collapse-threshold", "25"}, false},
		{"glob", []string{"--collapse-ref", "nothing"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			args := append([]string{"render", "-", "--embed-fonts=false"}, tt.args...)
			code, out, stderr := run(t, ddl.String(), args...)
			if code != ExitOK {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			if got := strings.Count(stderr, want); got != map[bool]int{true: 1, false: 0}[tt.hint] {
				t.Errorf("stderr %q: hint printed %d times, want it: %v", stderr, got, tt.hint)
			}
			if tt.name == "threshold" && strings.Count(out, `class="t-ref"`) != 26 {
				t.Errorf("--collapse-threshold 25 drew %d notes, want 26", strings.Count(out, `class="t-ref"`))
			}
		})
	}
}

func TestRenderKeepsOutputMode(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "er.svg")
	if err := os.WriteFile(out, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(t, "", "render", shop, "-q", "--embed-fonts=false", "-o", out); code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want the old 0600 kept", fi.Mode().Perm())
	}
}

func TestRenderEmbed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	inline := filepath.Join(dir, "er.EMBED.html")
	page := filepath.Join(dir, "er.html")
	code, _, stderr := run(t, "", "render", shop, "-q", "--embed-fonts=false", "--embed-height", "480", "-o", inline, "-o", page)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	frag, err := os.ReadFile(inline)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(frag, []byte(`<div id="pgd-`)) || !bytes.Contains(frag, []byte("--pgd-h:480px")) {
		t.Errorf("%s is not an inline fragment 480px high: %.100q", inline, frag)
	}
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("<!DOCTYPE html>")) {
		t.Errorf("%s is not a page", page)
	}

	code, out, stderr := run(t, "", "render", shop, "-q", "--embed-fonts=false", "-f", "embed", "--embed-mode", "iframe")
	if code != ExitOK {
		t.Fatalf("iframe to stdout: exit %d: %s", code, stderr)
	}
	if !strings.HasPrefix(out, `<iframe class="pgd-frame"`) || !strings.Contains(out, "height:640px") {
		t.Errorf("stdout is not an iframe of the default height: %.100q", out)
	}
}

// TestFlagSyntax covers the GNU flag syntax that the hand-written parser
// keeps from pflag: flags after the input, short groups, values glued to a
// flag, flags before the command name and "--".
func TestFlagSyntax(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string // after "render" and the input
		want string   // the output file written into DIR, or "" for stdout
	}{
		{"flags after input", []string{"-q", "--embed-fonts=false", "-o", "DIR/er.svg"}, "er.svg"},
		{"short group", []string{"-qo", "DIR/er.svg", "--embed-fonts=0"}, "er.svg"},
		{"glued short value", []string{"-oDIR/er.png", "-q", "--scale", "1"}, "er.png"},
		{"short with equals", []string{"-o=DIR/er.html", "-q=true"}, "er.html"},
		{"long with equals", []string{"--output=DIR/er.svg", "--quiet", "--theme=dark"}, "er.svg"},
		{"stdout", []string{"-q", "-f", "html", "--views=false"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			args := []string{"render", shop}
			for _, a := range tt.args {
				args = append(args, strings.Replace(a, "DIR", dir, 1))
			}
			code, out, stderr := run(t, "", args...)
			if code != ExitOK {
				t.Fatalf("%q: exit %d: %s", args, code, stderr)
			}
			if tt.want == "" {
				if !strings.HasPrefix(out, "<!DOCTYPE html>") {
					t.Errorf("stdout is not an HTML page: %.60q", out)
				}
				return
			}
			if _, err := os.Stat(filepath.Join(dir, tt.want)); err != nil {
				t.Errorf("%q: %v", args, err)
			}
		})
	}
}

func TestCommandAfterFlags(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"-q", "inspect", shop},
		{"--json", "inspect", shop},
		{"--theme", "dark", "render", shop, "-q", "--embed-fonts=false"},
	} {
		if code, _, stderr := run(t, "", args...); code != ExitOK {
			t.Errorf("%q: exit %d: %s", args, code, stderr)
		}
	}
}

// TestFlagErrors pins the messages, which keep pflag's wording.
func TestFlagErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown long", []string{"render", shop, "--nope=1"}, "pgdiagram: unknown flag: --nope\n"},
		{"unknown short", []string{"render", shop, "-qx"}, "pgdiagram: unknown shorthand flag: 'x' in -x\n"},
		{"single dash long", []string{"render", shop, "-embed-fonts=false"}, "unknown shorthand flag: 'e' in -embed-fonts=false\n"},
		{"bad syntax", []string{"render", shop, "---x"}, "pgdiagram: bad flag syntax: ---x\n"},
		{"missing long value", []string{"render", shop, "--theme"}, "pgdiagram: flag needs an argument: --theme\n"},
		{"missing short value", []string{"render", shop, "-o"}, "pgdiagram: flag needs an argument: 'o' in -o\n"},
		{"bad int", []string{"render", shop, "--effort", "abc"},
			`pgdiagram: invalid argument "abc" for "--effort" flag: strconv.ParseInt: parsing "abc": invalid syntax` + "\n"},
		{"bad bool", []string{"render", shop, "-q=maybe"},
			`pgdiagram: invalid argument "maybe" for "-q, --quiet" flag: strconv.ParseBool: parsing "maybe": invalid syntax` + "\n"},
		{"bool takes no value", []string{"render", shop, "--embed-fonts", "false"}, "accepts 1 arg(s), received 2\n"},
		{"after double dash", []string{"render", shop, "--", "-o"}, "accepts 1 arg(s), received 2\n"},
		{"extra argument", []string{"query", "extra"}, `pgdiagram: unknown command "extra" for "pgdiagram query"` + "\n"},
		{"typo", []string{"rendr", shop}, "unknown command \"rendr\" for \"pgdiagram\"\n\nDid you mean this?\n\trender\n\n"},
		{"prefix", []string{"insp"}, "Did you mean this?\n\tinspect\n\n"},
		{"completion is gone", []string{"completion", "bash"}, `unknown command "completion"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, _, stderr := run(t, "", tt.args...)
			if code != ExitUsage {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitUsage, stderr)
			}
			if !strings.Contains(stderr, tt.want) || !strings.HasSuffix(stderr, "Run 'pgdiagram --help' for usage.\n") {
				t.Errorf("stderr %q does not contain %q and the hint", stderr, tt.want)
			}
		})
	}
}

func TestHelp(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"root", []string{"--help"}, []string{
			"pgdiagram draws an ER diagram",
			"Usage:\n  pgdiagram [command]\n\nExamples:\n  pg_dump --schema-only mydb > schema.sql\n",
			"\n  render      Draw a schema as SVG, PNG or interactive HTML\n",
			"\n  -h, --help   help for pgdiagram\n",
			"\nUse \"pgdiagram [command] --help\" for more information about a command.\n",
		}},
		{"no arguments", nil, []string{"Available Commands:"}},
		{"render", []string{"render", "-h"}, []string{
			"Render reads a schema file",
			"Usage:\n  pgdiagram render <schema-file | migrations-dir | -> [flags]\n\nExamples:\n",
			"\n  -o, --output stringArray         output file;",
			"\n      --depth int                  neighbourhood size for --focus, in references (default 1)\n",
			"\n      --views                      draw views and materialized views (default true)\n",
			"\n      --columns string             columns to show: all, keys, none (default \"all\")\n",
			"\n      --scale float                PNG pixels per diagram pixel (default 2)\n",
			"\n      --title string               title drawn above the diagram\n",
			"\n  -h, --help                       help for render\n",
		}},
		{"help command", []string{"help", "inspect"}, []string{
			"Usage:\n  pgdiagram inspect <schema-file | migrations-dir | -> [flags]\n\nFlags:\n      --changes int   for a migrations directory",
		}},
		{"help after errors in arguments", []string{"version", "-h", "extra"}, []string{"pgdiagram version [flags]"}},
		{"unknown topic", []string{"help", "bogus"}, []string{"Unknown help topic [`bogus`]\nUsage:\n  pgdiagram [command]\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, out, stderr := run(t, "", tt.args...)
			if code != ExitOK || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("help lacks %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestMigrationsDirectory(t *testing.T) {
	t.Parallel()
	const dir = "../../testdata/migrations"
	code, stdout, stderr := run(t, "", "inspect", dir, "--changes", "1")
	if code != 0 {
		t.Fatalf("inspect: exit %d: %s", code, stderr)
	}
	for _, want := range []string{"public.customers", "built from 10 migrations, the last 0010 audit log",
		"0010 audit log (0010_audit_log.up.sql)", "  add relation public.audit_log: table"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("inspect output lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "0009 cancelled orders") {
		t.Error("--changes 1 lists more than the last migration")
	}

	out := filepath.Join(t.TempDir(), "er.html")
	code, _, stderr = run(t, "", "render", dir, "--changes", "2", "-o", out)
	if code != 0 {
		t.Fatalf("render: exit %d: %s", code, stderr)
	}
	page, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `class="pgd-hn" type="number" min="0" max="10" value="2"`) {
		t.Error("the page does not start with the last 2 migrations")
	}

	if code, _, stderr = run(t, "", "render", dir, "--changes", "-1"); code != 2 || !strings.Contains(stderr, "--changes") {
		t.Errorf("--changes -1: exit %d, stderr %q; want a usage error", code, stderr)
	}
}
