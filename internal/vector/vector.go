// Copyright 2016 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package vector is the part of golang.org/x/image/vector v0.49.0 that
// pg-diagram uses: a rasterizer of lines and quadratic curves that fills an
// alpha mask (glyphs) or blends a uniform colour over an RGBA image (shapes).
//
// It is copied rather than imported to keep the module free of dependencies.
// Left out are cubic curves, the other draw operators and sources, and the
// SSE4.1 assembly. The floating-point accumulation adds in the order of that
// assembly, so the output matches x/image on amd64 bit for bit.
package vector

import (
	"image"
	"image/color"
	"math"
)

// floatingPointMathThreshold is the width or height above which a
// Rasterizer uses floating point math instead of fixed point math.
//
// Both implementations have the same API, but the fixed point one is faster
// for small areas and overflows for large ones.
const floatingPointMathThreshold = 512

func lerp(t, px, py, qx, qy float32) (x, y float32) {
	return px + t*(qx-px), py + t*(qy-py)
}

// clamp returns i clamped to [0, width]. It returns int where x/image
// returns uint, to compare with len without a conversion.
func clamp(i, width int32) int {
	if i < 0 {
		return 0
	}
	if i < width {
		return int(i)
	}
	return int(width)
}

// Rasterizer is a 2-D vector graphics rasterizer. The zero value is usable
// after Reset.
type Rasterizer struct {
	// bufXxx are buffers of float32 or uint32 values, holding either the
	// individual or cumulative area values.
	//
	// We don't actually need both values at any given time, and to conserve
	// memory, the integration of the individual to the cumulative could modify
	// the buffer in place. In other words, we could use a single buffer, say
	// of type []uint32, and add some math.Float32bits and math.Float32frombits
	// calls to satisfy the compiler's type checking. As of Go 1.7, though,
	// there is a performance penalty between:
	//	bufF32[i] += x
	// and
	//	bufU32[i] = math.Float32bits(x + math.Float32frombits(bufU32[i]))
	//
	// See golang.org/issue/17220 for some discussion.
	bufF32 []float32
	bufU32 []uint32

	useFloatingPointMath bool

	size     image.Point
	w32, h32 int32 // size, for the fixed and floating point code
	firstX   float32
	firstY   float32
	penX     float32
	penY     float32
}

// Reset clears the rasterizer and sets the size of its area to w×h pixels.
// It panics if w or h is negative or does not fit in an int32.
func (z *Rasterizer) Reset(w, h int) {
	if w < 0 || h < 0 || w > math.MaxInt32 || h > math.MaxInt32 {
		panic("vector: area size out of range")
	}
	z.size = image.Point{w, h}
	z.w32, z.h32 = int32(w), int32(h)
	z.firstX = 0
	z.firstY = 0
	z.penX = 0
	z.penY = 0
	z.setUseFloatingPointMath(w > floatingPointMathThreshold || h > floatingPointMathThreshold)
}

func (z *Rasterizer) setUseFloatingPointMath(b bool) {
	z.useFloatingPointMath = b

	// Make z.bufF32 or z.bufU32 large enough to hold width * height samples.
	if z.useFloatingPointMath {
		if n := z.size.X * z.size.Y; n > cap(z.bufF32) {
			z.bufF32 = make([]float32, n)
		} else {
			z.bufF32 = z.bufF32[:n]
			clear(z.bufF32)
		}
	} else {
		if n := z.size.X * z.size.Y; n > cap(z.bufU32) {
			z.bufU32 = make([]uint32, n)
		} else {
			z.bufU32 = z.bufU32[:n]
			clear(z.bufU32)
		}
	}
}

// ClosePath closes the current path.
func (z *Rasterizer) ClosePath() {
	z.LineTo(z.firstX, z.firstY)
}

// MoveTo starts a new path and moves the pen to (ax, ay).
//
// The coordinates are allowed to be out of the Rasterizer's bounds.
func (z *Rasterizer) MoveTo(ax, ay float32) {
	z.firstX = ax
	z.firstY = ay
	z.penX = ax
	z.penY = ay
}

// LineTo adds a line segment, from the pen to (bx, by), and moves the pen to
// (bx, by).
//
// The coordinates are allowed to be out of the Rasterizer's bounds.
func (z *Rasterizer) LineTo(bx, by float32) {
	if z.useFloatingPointMath {
		z.floatingLineTo(bx, by)
	} else {
		z.fixedLineTo(bx, by)
	}
}

// QuadTo adds a quadratic Bézier segment, from the pen via (bx, by) to (cx,
// cy), and moves the pen to (cx, cy).
//
// The coordinates are allowed to be out of the Rasterizer's bounds.
func (z *Rasterizer) QuadTo(bx, by, cx, cy float32) {
	ax, ay := z.penX, z.penY
	devsq := devSquared(ax, ay, bx, by, cx, cy)
	if devsq >= 0.333 {
		const tol = 3
		n := 1 + int(math.Sqrt(math.Sqrt(tol*float64(devsq))))
		t, nInv := float32(0), 1/float32(n)
		for range n - 1 {
			t += nInv
			abx, aby := lerp(t, ax, ay, bx, by)
			bcx, bcy := lerp(t, bx, by, cx, cy)
			z.LineTo(lerp(t, abx, aby, bcx, bcy))
		}
	}
	z.LineTo(cx, cy)
}

// devSquared returns a measure of how curvy the sequence (ax, ay) to (bx, by)
// to (cx, cy) is. It determines how many line segments will approximate a
// Bézier curve segment.
//
// http://lists.nongnu.org/archive/html/freetype-devel/2016-08/msg00080.html
// gives the rationale for this evenly spaced heuristic instead of a recursive
// de Casteljau approach:
//
// The reason for the subdivision by n is that I expect the "flatness"
// computation to be semi-expensive (it's done once rather than on each
// potential subdivision) and also because you'll often get fewer subdivisions.
// Taking a circular arc as a simplifying assumption (ie a spherical cow),
// where I get n, a recursive approach would get 2^⌈lg n⌉, which, if I haven't
// made any horrible mistakes, is expected to be 33% more in the limit.
func devSquared(ax, ay, bx, by, cx, cy float32) float32 {
	devx := ax - 2*bx + cx
	devy := ay - 2*by + cy
	return devx*devx + devy*devy
}

// DrawAlpha sets dst to the coverage of the accumulated paths under the
// non-zero winding rule, like x/image's Draw with draw.Src and an opaque
// source. dst must have the rasterizer's bounds: Rect (0, 0)-(w, h).
func (z *Rasterizer) DrawAlpha(dst *image.Alpha) {
	if dst.Rect != (image.Rectangle{Max: z.size}) {
		panic("vector: DrawAlpha onto an image of another size")
	}
	if z.useFloatingPointMath {
		floatingAccumulateOpSrc(dst.Pix, z.bufF32)
	} else {
		fixedAccumulateOpSrc(dst.Pix, z.bufU32)
	}
}

// DrawOver blends the uniform colour c, masked by the coverage of the
// accumulated paths, over the rectangle r of dst, like x/image's Draw with
// draw.Over and an *image.Uniform source. The rasterizer's (0, 0) maps to
// r.Min; r must lie within dst and be no larger than the rasterizer.
func (z *Rasterizer) DrawOver(dst *image.RGBA, r image.Rectangle, c color.Color) {
	sr, sg, sb, sa := c.RGBA()
	z.accumulateMask()
	pix := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y):]
	for y, y1 := 0, r.Max.Y-r.Min.Y; y < y1; y++ {
		for x, x1 := 0, r.Max.X-r.Min.X; x < x1; x++ {
			ma := z.bufU32[y*z.size.X+x]

			// Porter-Duff over in 16 bits per channel, as image/draw does.
			a := 0xffff - (sa * ma / 0xffff)
			i := y*dst.Stride + 4*x
			pix[i+0] = uint8(((uint32(pix[i+0])*0x101*a + sr*ma) / 0xffff) >> 8) //nolint:gosec // at most 0xffff >> 8
			pix[i+1] = uint8(((uint32(pix[i+1])*0x101*a + sg*ma) / 0xffff) >> 8) //nolint:gosec // at most 0xffff >> 8
			pix[i+2] = uint8(((uint32(pix[i+2])*0x101*a + sb*ma) / 0xffff) >> 8) //nolint:gosec // at most 0xffff >> 8
			pix[i+3] = uint8(((uint32(pix[i+3])*0x101*a + sa*ma) / 0xffff) >> 8) //nolint:gosec // at most 0xffff >> 8
		}
	}
}

// accumulateMask turns the individual area values into the cumulative mask
// in bufU32.
func (z *Rasterizer) accumulateMask() {
	if z.useFloatingPointMath {
		if n := z.size.X * z.size.Y; n > cap(z.bufU32) {
			z.bufU32 = make([]uint32, n)
		} else {
			z.bufU32 = z.bufU32[:n]
		}
		floatingAccumulateMask(z.bufU32, z.bufF32)
	} else {
		fixedAccumulateMask(z.bufU32)
	}
}
