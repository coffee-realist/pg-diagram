// Copyright 2016 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The TestRasterize tests and the short accumulation vectors are those of
// golang.org/x/image/vector v0.49.0, adapted to DrawAlpha; the rest is ours.

package vector

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand"
	"testing"
)

// alpha draws the paths added to z, an area of w×h, into a new mask.
func alpha(z *Rasterizer, w, h int) *image.Alpha {
	dst := image.NewAlpha(image.Rect(0, 0, w, h))
	z.DrawAlpha(dst)
	return dst
}

func pointOnCircle(center, radius, index, number int) (x, y float32) {
	c := float64(center)
	r := float64(radius)
	i := float64(index)
	n := float64(number)
	return float32(c + r*(math.Cos(2*math.Pi*i/n))),
		float32(c + r*(math.Sin(2*math.Pi*i/n)))
}

func TestRasterizeOutOfBounds(t *testing.T) {
	t.Parallel()
	// Lines out of the rasterizer's bounds must not panic.
	const center, radius, n = 16, 20, 16
	var z Rasterizer
	for i := range n {
		for j := 1; j < n/2; j++ {
			z.Reset(2*center, 2*center)
			z.MoveTo(1*center, 1*center)
			z.LineTo(pointOnCircle(center, radius, i+0, n))
			z.LineTo(pointOnCircle(center, radius, i+j, n))
			z.ClosePath()

			z.MoveTo(0*center, 0*center)
			z.LineTo(0*center, 2*center)
			z.LineTo(2*center, 2*center)
			z.LineTo(2*center, 0*center)
			z.ClosePath()
			alpha(&z, 2*center, 2*center)
		}
	}
}

// TestRasterizePolygon goes up to radius 512, past the threshold of
// floating point math (x/image stops at 256).
func TestRasterizePolygon(t *testing.T) {
	t.Parallel()
	var z Rasterizer
	for radius := 4; radius <= 512; radius *= 2 {
		for n := 3; n <= 19; n += 4 {
			z.Reset(2*radius, 2*radius)
			z.MoveTo(float32(2*radius), float32(1*radius))
			for i := 1; i < n; i++ {
				z.LineTo(pointOnCircle(radius, radius, i, n))
			}
			z.ClosePath()
			if err := checkCornersCenter(alpha(&z, 2*radius, 2*radius)); err != nil {
				t.Errorf("radius=%d, n=%d: %v", radius, n, err)
			}
		}
	}
}

func TestRasterizeAlmostAxisAligned(t *testing.T) {
	t.Parallel()
	var z Rasterizer
	z.Reset(8, 8)
	z.MoveTo(2, 2)
	z.LineTo(6, math.Nextafter32(2, 0))
	z.LineTo(6, 6)
	z.LineTo(math.Nextafter32(2, 0), 6)
	z.ClosePath()
	if err := checkCornersCenter(alpha(&z, 8, 8)); err != nil {
		t.Error(err)
	}
}

func TestRasterizeWideAlmostHorizontalLines(t *testing.T) {
	t.Parallel()
	var z Rasterizer
	for i := uint(3); i < 16; i++ {
		x := float32(int(1 << i))
		z.Reset(8, 8)
		z.MoveTo(-x, 3)
		z.LineTo(+x, 4)
		z.LineTo(+x, 6)
		z.LineTo(-x, 6)
		z.ClosePath()
		if err := checkCornersCenter(alpha(&z, 8, 8)); err != nil {
			t.Errorf("i=%d: %v", i, err)
		}
	}
}

func TestRasterize30Degrees(t *testing.T) {
	t.Parallel()
	var z Rasterizer
	z.Reset(8, 8)
	z.MoveTo(4, 4)
	z.LineTo(8, 4)
	z.LineTo(4, 6)
	z.ClosePath()
	if err := checkCornersCenter(alpha(&z, 8, 8)); err != nil {
		t.Error(err)
	}
}

func TestRasterizeRandomLineTos(t *testing.T) {
	t.Parallel()
	var z Rasterizer
	for i := 5; i < 50; i++ {
		n, rng := 0, rand.New(rand.NewSource(int64(i)))
		z.Reset(i+2, i+2)
		z.MoveTo(float32(i/2), float32(i/2))
		for ; rng.Intn(16) != 0; n++ {
			x := 1 + rng.Intn(i)
			y := 1 + rng.Intn(i)
			z.LineTo(float32(x), float32(y))
		}
		z.ClosePath()
		if err := checkCorners(alpha(&z, i+2, i+2)); err != nil {
			t.Errorf("i=%d (%d nodes): %v", i, n, err)
		}
	}
}

// checkCornersCenter checks that the corners of the image are all 0x00 and the
// center is 0xff.
func checkCornersCenter(m *image.Alpha) error {
	if err := checkCorners(m); err != nil {
		return err
	}
	size := m.Bounds().Size()
	center := m.Pix[(size.Y/2)*m.Stride+(size.X/2)]
	if center != 0xff {
		return fmt.Errorf("center: got %#02x, want 0xff", center)
	}
	return nil
}

// checkCorners checks that the corners of the image are all 0x00.
func checkCorners(m *image.Alpha) error {
	size := m.Bounds().Size()
	corners := [4]uint8{
		m.Pix[(0*size.Y+0)*m.Stride+(0*size.X+0)],
		m.Pix[(0*size.Y+0)*m.Stride+(1*size.X-1)],
		m.Pix[(1*size.Y-1)*m.Stride+(0*size.X+0)],
		m.Pix[(1*size.Y-1)*m.Stride+(1*size.X-1)],
	}
	if corners != [4]uint8{} {
		return fmt.Errorf("corners were not all zero: %v", corners)
	}
	return nil
}

// The short vectors of x/image: individual areas whose running sums are
// given in the comments, and the masks expected from them. Fixed and
// floating point round 50% coverage differently, both within tolerance.
var (
	fxInShort = []int32{
		+0x08000, // +0.125
		-0x20000, // -0.375
		+0x10000, // -0.125
		+0x18000, // +0.250
		+0x08000, // +0.375
		+0x00000, // +0.375
		-0x40000, // -0.625
		-0x20000, // -1.125
		+0x10000, // -0.875
		+0x38000, // +0.000
		+0x10000, // +0.250
		+0x30000, // +1.000
	}
	flInShort = []float32{
		+0.125, -0.500, +0.250, +0.375, +0.125, +0.000,
		-1.000, -0.500, +0.250, +0.875, +0.250, +0.750,
	}
	fxMaskShort = []uint32{
		0x2000, 0x6000, 0x2000, 0x4000, 0x6000, 0x6000,
		0xa000, 0xffff, 0xe000, 0x0000, 0x4000, 0xffff,
	}
	flMaskShort = []uint32{
		0x1fff, 0x5fff, 0x1fff, 0x3fff, 0x5fff, 0x5fff,
		0x9fff, 0xffff, 0xdfff, 0x0000, 0x3fff, 0xffff,
	}
)

func TestAccumulate(t *testing.T) {
	t.Parallel()
	fxIn := make([]uint32, len(fxInShort))
	for i, v := range fxInShort {
		fxIn[i] = uint32(v)
	}
	for n := range len(fxMaskShort) + 1 {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()
			fxMask := append([]uint32(nil), fxIn[:n]...)
			fixedAccumulateMask(fxMask)
			flMask := make([]uint32, n)
			floatingAccumulateMask(flMask, flInShort[:n])
			fxSrc, flSrc := make([]uint8, n), make([]uint8, n)
			fixedAccumulateOpSrc(fxSrc, fxIn[:n])
			floatingAccumulateOpSrc(flSrc, flInShort[:n])
			for i := range n {
				if fxMask[i] != fxMaskShort[i] || flMask[i] != flMaskShort[i] {
					t.Errorf("mask[%d] = %#x (fixed), %#x (floating); want %#x, %#x",
						i, fxMask[i], flMask[i], fxMaskShort[i], flMaskShort[i])
				}
				if want := uint8(fxMaskShort[i] >> 8); fxSrc[i] != want {
					t.Errorf("fixed src[%d] = %#x, want %#x", i, fxSrc[i], want)
				}
				if want := uint8(flMaskShort[i] >> 8); flSrc[i] != want {
					t.Errorf("floating src[%d] = %#x, want %#x", i, flSrc[i], want)
				}
			}
		})
	}
}

// TestAccumulateOrder pins the order of the floating-point sums to that of
// x/image's SSE4.1 code: for this input a plain left-to-right sum gives
// another last bit at index 5 (0x3f8ccccd), and the PNG output would drift.
func TestAccumulateOrder(t *testing.T) {
	t.Parallel()
	src := []float32{0.1, 0.2, 0.3, 0.4, 0.7, -0.6, 0.15, -0.25, 0.33}
	want := []uint32{
		0x3dcccccd, 0x3e99999a, 0x3f19999a, 0x3f800000,
		0x3fd9999a, 0x3f8ccccc, 0x3fa00000, 0x3f800000,
		0x3faa3d71,
	}
	got := make([]uint32, len(src))
	accumulate(src, func(i int, sum float32) { got[i] = math.Float32bits(sum) })
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sum[%d] = %#08x, want %#08x", i, got[i], want[i])
		}
	}
}

// square adds the square (x0, y0)-(x1, y1), made of a line, a straight
// quadratic segment and ClosePath.
func square(z *Rasterizer, x0, y0, x1, y1 float32) {
	z.MoveTo(x0, y0)
	z.LineTo(x1, y0)
	z.QuadTo(x1, (y0+y1)/2, x1, y1)
	z.LineTo(x0, y1)
	z.ClosePath()
}

// TestDrawAlphaCoverage checks exact coverage of a square on half pixels,
// in both fixed (small) and floating point (large) math.
func TestDrawAlphaCoverage(t *testing.T) {
	t.Parallel()
	for _, size := range []int{8, floatingPointMathThreshold + 8} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			t.Parallel()
			var z Rasterizer
			z.Reset(size, 8)
			square(&z, 1.5, 1.5, 4.5, 4.5)
			m := alpha(&z, size, 8)
			for _, c := range []struct {
				x, y int
				want uint8
			}{
				{0, 0, 0}, {1, 1, 0x3f}, {2, 1, 0x7f}, {2, 2, 0xff}, {3, 3, 0xff},
				{4, 4, 0x3f}, {4, 2, 0x7f}, {5, 5, 0}, {size - 1, 7, 0},
			} {
				// Fixed point math rounds 50% up, floating point down.
				got := m.AlphaAt(c.x, c.y).A
				if got != c.want && (size > floatingPointMathThreshold || got != c.want+1) {
					t.Errorf("(%d, %d) = %#x, want %#x", c.x, c.y, got, c.want)
				}
			}
		})
	}
}

func TestDrawAlphaWrongSize(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("DrawAlpha onto a smaller image did not panic")
		}
	}()
	var z Rasterizer
	z.Reset(4, 4)
	z.DrawAlpha(image.NewAlpha(image.Rect(0, 0, 4, 3)))
}

// TestDrawOver checks the blend over an RGBA image within r, in both fixed
// and floating point math, against image/draw's formula.
func TestDrawOver(t *testing.T) {
	t.Parallel()
	bg := color.RGBA{0x20, 0x40, 0x60, 0xff}
	fg := color.RGBA{0x80, 0x00, 0x40, 0x80} // premultiplied, half opaque
	for _, w := range []int{8, floatingPointMathThreshold + 8} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			t.Parallel()
			dst := image.NewRGBA(image.Rect(0, 0, w+4, 12))
			for i := 0; i < len(dst.Pix); i += 4 {
				dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = bg.R, bg.G, bg.B, bg.A
			}
			var z Rasterizer
			z.Reset(w, 8)
			square(&z, 1, 1, 3, 3)
			z.DrawOver(dst, image.Rect(2, 2, 2+w, 10), fg)

			// Fully covered: fg over bg.
			blend := func(d, s uint8) uint8 {
				a := 0xffff - uint32(fg.A)*0x101
				return uint8((uint32(d)*0x101*a/0xffff + uint32(s)*0x101) >> 8)
			}
			want := color.RGBA{blend(bg.R, fg.R), blend(bg.G, fg.G), blend(bg.B, fg.B), blend(bg.A, fg.A)}
			for _, c := range []struct {
				x, y int
				want color.RGBA
			}{
				{3, 3, want}, {4, 4, want}, {2, 2, bg}, {5, 5, bg}, {0, 0, bg}, {w + 3, 11, bg},
			} {
				if got := dst.RGBAAt(c.x, c.y); got != c.want {
					t.Errorf("(%d, %d) = %v, want %v", c.x, c.y, got, c.want)
				}
			}
		})
	}
}

// TestQuadTo checks that a curved segment is flattened inside its hull: a
// quarter disc covers the corner it bulges towards, not the opposite one.
func TestQuadTo(t *testing.T) {
	t.Parallel()
	var z Rasterizer
	z.Reset(32, 32)
	z.MoveTo(0, 0)
	z.LineTo(30, 0)
	z.QuadTo(30, 30, 0, 30)
	z.ClosePath()
	m := alpha(&z, 32, 32)
	if got := m.AlphaAt(26, 26).A; got != 0 {
		t.Errorf("outside the curve: %#x, want 0", got)
	}
	if got := m.AlphaAt(12, 12).A; got != 0xff {
		t.Errorf("inside the curve: %#x, want 0xff", got)
	}
}
