package cli

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// flagSet holds the flags of one command on top of flag.FlagSet and parses
// them the GNU way, as the pflag package did before: --name, --name=value,
// short aliases (-o file, -ofile, -o=file, -qo file), and flags anywhere
// among the positional arguments up to "--". Error messages keep pflag's
// wording, so scripts and users see the same text as before.
type flagSet struct {
	fs     *flag.FlagSet
	order  []*flagDef      // declaration order, for the help
	shorts map[byte]string // short alias -> flag name
	// sorted lists the flags by name in the help instead of in declaration
	// order.
	sorted bool
}

// flagDef is what the help shows about a flag besides its flag.Flag.
type flagDef struct {
	name, short string
	typ         string // value placeholder in the help: string, int, ...; "" for bool
}

func newFlagSet(name string) *flagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return &flagSet{fs: fs, shorts: make(map[byte]string)}
}

func (s *flagSet) add(v flag.Value, name, short, typ, usage string) {
	s.fs.Var(v, name, usage)
	if short != "" {
		s.shorts[short[0]] = name
	}
	s.order = append(s.order, &flagDef{name: name, short: short, typ: typ})
}

// StringVar defines a string flag; short is a one-letter alias or "".
func (s *flagSet) StringVar(p *string, name, short, def, usage string) {
	*p = def
	s.add((*stringValue)(p), name, short, "string", usage)
}

// StringsVar defines a repeatable string flag: each use appends a value.
func (s *flagSet) StringsVar(p *[]string, name, short, usage string) {
	s.add((*stringsValue)(p), name, short, "stringArray", usage)
}

// BoolVar defines a bool flag: --name sets it, --name=false clears it.
func (s *flagSet) BoolVar(p *bool, name, short string, def bool, usage string) {
	*p = def
	s.add((*boolValue)(p), name, short, "", usage)
}

// IntVar defines an int flag.
func (s *flagSet) IntVar(p *int, name string, def int, usage string) {
	*p = def
	s.add((*intValue)(p), name, "", "int", usage)
}

// Float64Var defines a float64 flag.
func (s *flagSet) Float64Var(p *float64, name string, def float64, usage string) {
	*p = def
	s.add((*floatValue)(p), name, "", "float", usage)
}

// parse sets the flags given in args and returns the other arguments in
// order. All its errors are usage errors.
func (s *flagSet) parse(args []string) ([]string, error) {
	var pos []string
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		var err error
		switch {
		case a == "--":
			return append(pos, args...), nil
		case len(a) < 2 || a[0] != '-':
			pos = append(pos, a)
		case a[1] == '-':
			args, err = s.parseLong(a, args)
		default:
			args, err = s.parseShort(a, args)
		}
		if err != nil {
			return nil, err
		}
	}
	return pos, nil
}

// parseLong sets the flag of a "--name[=value]" argument; a flag that is
// not bool takes the next argument as its value when there is no "=".
func (s *flagSet) parseLong(a string, args []string) ([]string, error) {
	name, value, hasValue := strings.Cut(a[2:], "=")
	if name == "" || name[0] == '-' {
		return nil, usagef("bad flag syntax: %s", a)
	}
	f := s.fs.Lookup(name)
	if f == nil {
		return nil, usagef("unknown flag: --%s", name)
	}
	switch {
	case hasValue:
	case isBool(f):
		value = "true"
	case len(args) > 0:
		value, args = args[0], args[1:]
	default:
		return nil, usagef("flag needs an argument: %s", a)
	}
	return args, s.set(f, value)
}

// parseShort sets the flags of a "-abc" group of short aliases: bool flags
// take no value, any other one takes the rest of the group ("-ofile",
// "-o=file") or else the next argument.
func (s *flagSet) parseShort(a string, args []string) ([]string, error) {
	for shorts := a[1:]; shorts != ""; {
		c := shorts[0]
		name, ok := s.shorts[c]
		if !ok {
			return nil, usagef("unknown shorthand flag: %q in -%s", c, shorts)
		}
		f := s.fs.Lookup(name)
		var value string
		switch {
		case len(shorts) > 2 && shorts[1] == '=':
			value, shorts = shorts[2:], ""
		case isBool(f):
			value, shorts = "true", shorts[1:]
		case len(shorts) > 1:
			value, shorts = shorts[1:], ""
		case len(args) > 0:
			value, args, shorts = args[0], args[1:], ""
		default:
			return nil, usagef("flag needs an argument: %q in -%s", c, shorts)
		}
		if err := s.set(f, value); err != nil {
			return nil, err
		}
	}
	return args, nil
}

func (s *flagSet) set(f *flag.Flag, value string) error {
	if err := s.fs.Set(f.Name, value); err != nil {
		name := "--" + f.Name
		if d := s.def(f.Name); d.short != "" {
			name = "-" + d.short + ", " + name
		}
		return usagef("invalid argument %q for %q flag: %v", value, name, err)
	}
	return nil
}

func (s *flagSet) def(name string) *flagDef {
	i := slices.IndexFunc(s.order, func(d *flagDef) bool { return d.name == name })
	return s.order[i]
}

func isBool(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// usages returns the flag lines of the help: aliases, name and value type
// in one column, then the description with the default unless it is the
// zero value.
func (s *flagSet) usages() string {
	defs := slices.Clone(s.order)
	if s.sorted {
		slices.SortFunc(defs, func(a, b *flagDef) int { return strings.Compare(a.name, b.name) })
	}
	heads := make([]string, len(defs))
	width := 0
	for i, d := range defs {
		h := "      --" + d.name
		if d.short != "" {
			h = "  -" + d.short + ", --" + d.name
		}
		if d.typ != "" {
			h += " " + d.typ
		}
		heads[i] = h
		width = max(width, len(h))
	}
	var b strings.Builder
	for i, d := range defs {
		f := s.fs.Lookup(d.name)
		fmt.Fprintf(&b, "%-*s   %s", width, heads[i], f.Usage)
		switch {
		case f.DefValue == "" || f.DefValue == "false" || f.DefValue == "0":
		case d.typ == "string":
			fmt.Fprintf(&b, " (default %q)", f.DefValue)
		default:
			fmt.Fprintf(&b, " (default %s)", f.DefValue)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Flag values. Unlike those of package flag they return the strconv errors
// unchanged, which the messages of set quote.

type stringValue string

func (v *stringValue) Set(s string) error { *v = stringValue(s); return nil }
func (v *stringValue) String() string     { return string(*v) }

type stringsValue []string

func (v *stringsValue) Set(s string) error { *v = append(*v, s); return nil }
func (v *stringsValue) String() string     { return strings.Join(*v, ",") }

type boolValue bool

func (v *boolValue) Set(s string) error {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return err
	}
	*v = boolValue(b)
	return nil
}
func (v *boolValue) String() string   { return strconv.FormatBool(bool(*v)) }
func (v *boolValue) IsBoolFlag() bool { return true }

type intValue int

func (v *intValue) Set(s string) error {
	n, err := strconv.ParseInt(s, 0, strconv.IntSize)
	if err != nil {
		return err
	}
	*v = intValue(n)
	return nil
}
func (v *intValue) String() string { return strconv.Itoa(int(*v)) }

type floatValue float64

func (v *floatValue) Set(s string) error {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*v = floatValue(f)
	return nil
}
func (v *floatValue) String() string { return strconv.FormatFloat(float64(*v), 'g', -1, 64) }
