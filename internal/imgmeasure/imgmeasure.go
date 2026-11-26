// Package imgmeasure measures pictures: section bands, palettes, text lines. It is shared by
// inspect_image (a reference measured for a model) and compare (a result scored against a reference).
package imgmeasure

import (
	"fmt"
	"image"
	"image/color"
	"sort"
)

type InkLine struct {
	Y      int `json:"y"`
	Height int `json:"height"`
	// Baseline: the last dense row (descenders are sparse) — the distance between the baselines
	// of two lines of a paragraph is its line height.
	Baseline int    `json:"baseline"`
	X0       int    `json:"x0"`
	X1       int    `json:"x1"`
	Color    string `json:"color"`
	rows     []int
}

type Band struct {
	Y          int    `json:"y"`
	Height     int    `json:"height"`
	Background string `json:"background"`
}

type Swatch struct {
	Color string  `json:"color"`
	Share float64 `json:"share"`
}

func Hex(c color.RGBA) string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }

func RGBAAt(img image.Image, x, y int) color.RGBA {
	r, g, b, _ := img.At(x, y).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
}

// Quantize groups near colours: 5 bits per channel, the bucket's centre as its colour.
func Quantize(c color.RGBA) color.RGBA {
	q := func(v uint8) uint8 { return v&0xF8 | 0x04 }
	return color.RGBA{q(c.R), q(c.G), q(c.B), 255}
}

func Lum(c color.RGBA) float64 { return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B) }

// Distance is the squared RGB distance.
func Distance(a, b color.RGBA) float64 {
	d := func(x, y uint8) float64 { v := float64(x) - float64(y); return v * v }
	return d(a.R, b.R) + d(a.G, b.G) + d(a.B, b.B)
}

// Dominant is the most frequent quantized colour of a set of pixels.
func Dominant(img image.Image, r image.Rectangle, step int) color.RGBA {
	counts := map[color.RGBA]int{}
	for y := r.Min.Y; y < r.Max.Y; y += step {
		for x := r.Min.X; x < r.Max.X; x += step {
			counts[Quantize(RGBAAt(img, x, y))]++
		}
	}
	var best color.RGBA
	n := -1
	for c, k := range counts {
		if k > n || (k == n && Hex(c) < Hex(best)) {
			best, n = c, k
		}
	}
	return best
}

// Mixed marks rows (and stripes) without one background: photos, gradients, illustrations.
const Mixed = "mixed (photo or graphics)"

// RowBackground is a row's dominant colour, or Mixed when it covers less than half of the row.
func RowBackground(img image.Image, b image.Rectangle, y int) string {
	counts := map[color.RGBA]int{}
	total := 0
	for x := b.Min.X; x < b.Max.X; x += 2 {
		counts[Quantize(RGBAAt(img, x, y))]++
		total++
	}
	var best color.RGBA
	n := -1
	for c, k := range counts {
		if k > n || (k == n && Hex(c) < Hex(best)) {
			best, n = c, k
		}
	}
	if float64(n) < 0.5*float64(total) {
		return Mixed
	}
	return Hex(best)
}

// BandsOf splits the picture into horizontal stripes by each row's background; stripes thinner
// than minHeight are merged into the one above.
func BandsOf(img image.Image, minHeight int) []Band {
	b := img.Bounds()
	var out []Band
	for y := b.Min.Y; y < b.Max.Y; y++ {
		c := RowBackground(img, b, y)
		if len(out) > 0 && out[len(out)-1].Background == c {
			out[len(out)-1].Height++
			continue
		}
		out = append(out, Band{Y: y, Height: 1, Background: c})
	}
	var merged []Band
	for _, s := range out {
		if len(merged) > 0 && (s.Height < minHeight || merged[len(merged)-1].Background == s.Background) {
			merged[len(merged)-1].Height += s.Height
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

func PaletteOf(img image.Image, r image.Rectangle, top int) []Swatch {
	counts := map[color.RGBA]int{}
	total := 0
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			counts[Quantize(RGBAAt(img, x, y))]++
			total++
		}
	}
	type kv struct {
		c color.RGBA
		n int
	}
	var list []kv
	for c, n := range counts {
		list = append(list, kv{c, n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return Hex(list[i].c) < Hex(list[j].c)
	})
	var out []Swatch
	for _, e := range list {
		if len(out) == top || float64(e.n)/float64(total) < 0.002 {
			break
		}
		out = append(out, Swatch{Color: Hex(e.c), Share: float64(int(float64(e.n)/float64(total)*1000)) / 1000})
	}
	return out
}

// LinesOf finds rows of ink (pixels far from the region's background) and groups them into lines.
func LinesOf(img image.Image, r image.Rectangle) []InkLine {
	bg := Dominant(img, r, 2)
	ink := func(c color.RGBA) bool { return Distance(c, bg) > 60*60 }
	var out []InkLine
	var cur *InkLine
	// The ink colour is the pixel farthest from the background: anti-aliasing (coloured fringes of
	// subpixel rendering included) only adds pixels between the two.
	var far color.RGBA
	farD := -1.0
	flush := func() {
		if cur == nil {
			return
		}
		cur.Color = Hex(far)
		farD = -1
		peak := 0
		for _, n := range cur.rows {
			if n > peak {
				peak = n
			}
		}
		for i, n := range cur.rows {
			if float64(n) >= 0.35*float64(peak) {
				cur.Baseline = cur.Y + i
			}
		}
		out = append(out, *cur)
		cur = nil
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		x0, x1, count := -1, -1, 0
		for x := r.Min.X; x < r.Max.X; x++ {
			c := RGBAAt(img, x, y)
			if ink(c) {
				if x0 < 0 {
					x0 = x
				}
				x1 = x
				count++
				if d := Distance(c, bg); d > farD {
					far, farD = c, d
				}
			}
		}
		if x0 < 0 {
			flush()
			continue
		}
		if cur == nil {
			cur = &InkLine{Y: y, X0: x0, X1: x1}
		}
		cur.rows = append(cur.rows, count)
		cur.Height = y - cur.Y + 1
		if x0 < cur.X0 {
			cur.X0 = x0
		}
		if x1 > cur.X1 {
			cur.X1 = x1
		}
	}
	flush()
	// A short mark just above a line (a breve, a dot, an accent) belongs to that line.
	var joined []InkLine
	for i := 0; i < len(out); i++ {
		l := out[i]
		if i+1 < len(out) && l.Height <= 6 && out[i+1].Y-(l.Y+l.Height) <= 3 && l.X1-l.X0 < (out[i+1].X1-out[i+1].X0)/2 {
			next := out[i+1]
			next.Height += next.Y - l.Y
			next.Y = l.Y
			out[i+1] = next
			continue
		}
		joined = append(joined, l)
	}
	return joined
}

func Clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ScaleDown shrinks an image (nearest neighbour over box averages) so its longer side is at most max.
func ScaleDown(src image.Image, max int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	side := w
	if h > side {
		side = h
	}
	if max <= 0 || side <= max {
		return src
	}
	k := float64(side) / float64(max)
	nw, nh := int(float64(w)/k), int(float64(h)/k)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			x0, y0 := b.Min.X+int(float64(x)*k), b.Min.Y+int(float64(y)*k)
			x1, y1 := b.Min.X+int(float64(x+1)*k), b.Min.Y+int(float64(y+1)*k)
			var r, g, bl, n uint32
			for yy := y0; yy < y1 && yy < b.Max.Y; yy++ {
				for xx := x0; xx < x1 && xx < b.Max.X; xx++ {
					c := RGBAAt(src, xx, yy)
					r, g, bl, n = r+uint32(c.R), g+uint32(c.G), bl+uint32(c.B), n+1
				}
			}
			if n == 0 {
				n = 1
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return dst
}
