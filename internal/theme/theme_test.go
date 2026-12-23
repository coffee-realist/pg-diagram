package theme

import (
	"image/color"
	"testing"
)

func TestByName(t *testing.T) {
	t.Parallel()
	for _, name := range Names() {
		th, err := ByName(name)
		if err != nil {
			t.Fatalf("ByName(%q): %v", name, err)
		}
		if th.Name != name || th.RowHeight <= 0 || th.HeaderHeight <= th.RowHeight/2 || th.Background.A != 255 {
			t.Errorf("theme %q is incomplete: %+v", name, th)
		}
	}
	if th, err := ByName(""); err != nil || th.Name != Default {
		t.Errorf("ByName(\"\") = %q, %v; want the default", th.Name, err)
	}
	if _, err := ByName("neon"); err == nil {
		t.Error("unknown theme accepted")
	}
}

func TestClone(t *testing.T) {
	t.Parallel()
	a := Classic()
	b := a.Clone()
	b.Palette[0] = Hex("#000")
	if a.Palette[0] == b.Palette[0] {
		t.Error("Clone shares the palette")
	}
}

func TestColor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, hex string
	}{
		{"#fff", "#ffffff"},
		{"#1f2937", "#1f2937"},
	}
	for _, tt := range tests {
		c, err := ParseHex(tt.in)
		if err != nil || c.Hex() != tt.hex {
			t.Errorf("ParseHex(%q) = %v, %v", tt.in, c.Hex(), err)
		}
	}
	for _, bad := range []string{"", "fff", "#ggg", "#12345"} {
		if _, err := ParseHex(bad); err == nil {
			t.Errorf("ParseHex(%q) accepted", bad)
		}
	}
	half := Color{R: 255, A: 128}
	if got := half.Hex(); got != "rgba(255,0,0,0.502)" {
		t.Errorf("Hex of a translucent colour = %q", got)
	}
	r, _, _, a := color.Color(half).RGBA()
	if a != 128*0x101 || r != 128*0x101 {
		t.Errorf("RGBA is not premultiplied: r=%d a=%d", r, a)
	}
}

func TestHeaderFor(t *testing.T) {
	t.Parallel()
	m := Minimal()
	if m.HeaderFor(3, false) != m.HeaderFill || m.HeaderFor(3, true) != m.ViewHeader {
		t.Error("minimal header fill depends on the schema")
	}
	c := Classic()
	if c.HeaderFor(0, false) == c.HeaderFor(1, false) {
		t.Error("classic gives two schemas the same colour")
	}
	if c.HeaderFor(len(c.Palette), false) != c.Palette[0] {
		t.Error("palette does not wrap")
	}
}
