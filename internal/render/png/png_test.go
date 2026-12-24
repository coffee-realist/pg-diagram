package png_test

import (
	"bytes"
	"context"
	"errors"
	stdpng "image/png"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/coffee-realist/pg-diagram/internal/diagram"
	"github.com/coffee-realist/pg-diagram/internal/diagram/diagramtest"
	"github.com/coffee-realist/pg-diagram/internal/render/png"
	"github.com/coffee-realist/pg-diagram/internal/theme"
)

func scene(t *testing.T, th theme.Theme) *diagram.Scene {
	t.Helper()
	sc, err := diagram.Build(context.Background(), diagramtest.Shop(),
		diagram.Options{Theme: th, Types: true, ViewEdges: true, Notation: diagram.NotationCrowsFoot, Title: "Shop"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return sc
}

func TestRender(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		theme theme.Theme
		opts  png.Options
		scale float64
	}{
		{"default scale", theme.Minimal(), png.Options{}, 2},
		{"scale 1 rounded", theme.Classic(), png.Options{Scale: 1, Rounded: true}, 1},
		{"dark scale 1.5", theme.Dark(), png.Options{Scale: 1.5}, 1.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sc := scene(t, tt.theme)
			var buf bytes.Buffer
			if err := png.Render(&buf, sc, tt.opts); err != nil {
				t.Fatalf("Render: %v", err)
			}
			img, err := stdpng.Decode(&buf)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			b := img.Bounds()
			if w, h := int(math.Ceil(sc.Width*tt.scale)), int(math.Ceil(sc.Height*tt.scale)); b.Dx() != w || b.Dy() != h {
				t.Errorf("size %dx%d, want %dx%d", b.Dx(), b.Dy(), w, h)
			}
			// The corner pixel is the background.
			r, g, bl, _ := img.At(0, 0).RGBA()
			br, bg, bb, _ := tt.theme.Background.RGBA()
			if r != br || g != bg || bl != bb {
				t.Errorf("corner pixel is not the background")
			}
		})
	}
}

func TestRender_MaxPixels(t *testing.T) {
	t.Parallel()
	sc := scene(t, theme.Minimal())
	var warned []string
	var buf bytes.Buffer
	err := png.Render(&buf, sc, png.Options{Scale: 2, MaxPixels: 100_000, Warn: func(s string) { warned = append(warned, s) }})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	cfg, err := stdpng.DecodeConfig(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if px := cfg.Width * cfg.Height; px > 101_000 {
		t.Errorf("image has %d pixels, limit 100000", px)
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "scale") {
		t.Errorf("warnings = %q", warned)
	}
}

func TestRender_Errors(t *testing.T) {
	t.Parallel()
	if err := png.Render(io.Discard, nil, png.Options{}); !errors.Is(err, png.ErrNilScene) {
		t.Errorf("nil scene: %v", err)
	}
	if err := png.Render(io.Discard, &diagram.Scene{}, png.Options{}); err == nil {
		t.Error("empty scene accepted")
	}
}
