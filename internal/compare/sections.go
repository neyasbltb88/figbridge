package compare

import (
	"image"
	"image/color"
	"math"

	"github.com/vkhanhqui/figma-mcp-go/internal/imgmeasure"
)

// section is a stripe of one background across the whole picture.
type section struct {
	Y, H  int
	Mixed bool
	Bg    color.RGBA
}

func (s section) rect(width int) image.Rectangle { return image.Rect(0, s.Y, width, s.Y+s.H) }

func (s section) background() string {
	if s.Mixed {
		return imgmeasure.Mixed
	}
	return imgmeasure.Hex(s.Bg)
}

// rowBackground is the colour a row ends with: a section's background runs to the edges, while a
// row of cards or buttons inside it may cover most of the row. The right edge goes first: a
// sidebar along the left edge is not a section boundary. Rows with neither edge of one colour
// (a full-bleed photo) fall back to the colour covering most of the row, or mixed.
func rowBackground(img image.Image, y int) (color.RGBA, bool) {
	b := img.Bounds()
	edge := func(x0, step int) (color.RGBA, bool) {
		c := imgmeasure.Quantize(imgmeasure.RGBAAt(img, x0, y))
		for i := 1; i < edgeWidth; i++ {
			if imgmeasure.Quantize(imgmeasure.RGBAAt(img, x0+i*step, y)) != c {
				return c, false
			}
		}
		return c, true
	}
	if c, ok := edge(b.Max.X-1, -1); ok {
		return c, false
	}
	if c, ok := edge(b.Min.X, 1); ok {
		return c, false
	}
	if imgmeasure.RowBackground(img, b, y) == imgmeasure.Mixed {
		return color.RGBA{}, true
	}
	return imgmeasure.Dominant(img, image.Rect(b.Min.X, y, b.Max.X, y+1), 1), false
}

// sectionsOf splits the picture into stripes of one background, top to bottom; stripes thinner
// than sectionMinHeight join the one above.
func sectionsOf(img image.Image) []section {
	b := img.Bounds()
	var rows []section
	for y := b.Min.Y; y < b.Max.Y; y++ {
		c, mixed := rowBackground(img, y)
		if n := len(rows); n > 0 && rows[n-1].Mixed == mixed && rows[n-1].Bg == c {
			rows[n-1].H++
			continue
		}
		rows = append(rows, section{Y: y - b.Min.Y, H: 1, Mixed: mixed, Bg: c})
	}
	// A stripe of a photo whose edge is flat (a strip of sky) got that colour: a photo's pixels
	// spread over many colours, a section's few colours (background, cards, text) cover most of it.
	for i := range rows {
		r := &rows[i]
		if !r.Mixed && r.H >= sectionMinHeight {
			area := image.Rect(b.Min.X, b.Min.Y+r.Y, b.Max.X, b.Min.Y+r.Y+r.H)
			var top float64
			for _, sw := range imgmeasure.PaletteOf(img, area, 8) {
				top += sw.Share
			}
			if top < photoPalette {
				r.Mixed, r.Bg = true, color.RGBA{}
			}
		}
	}
	var out []section
	for _, s := range rows {
		if n := len(out); n > 0 && (s.H < sectionMinHeight || (out[n-1].Mixed == s.Mixed && out[n-1].Bg == s.Bg)) {
			out[n-1].H += s.H
			continue
		}
		out = append(out, s)
	}
	return out
}

// pairScore says how alike two sections are: background, height and vertical overlap.
func pairScore(a, b section) float64 {
	var bg float64
	switch {
	case a.Mixed && b.Mixed:
		bg = 1
	case a.Mixed || b.Mixed:
		bg = 0.3
	default:
		bg = math.Max(0, 1-deltaE(a.Bg, b.Bg)/30)
	}
	hr := float64(min(a.H, b.H)) / float64(max(a.H, b.H))
	lo, hi := max(a.Y, b.Y), min(a.Y+a.H, b.Y+b.H)
	var iou float64
	if hi > lo {
		iou = float64(hi-lo) / float64(max(a.Y+a.H, b.Y+b.H)-min(a.Y, b.Y))
	}
	return 0.4*bg + 0.3*hr + 0.3*iou
}

// matchSections aligns the two lists in order (the best sum of pair scores, every pair at least
// sectionMatch); pairs[i] is the result section of reference section i, or -1.
func matchSections(ref, res []section) []int {
	n, m := len(ref), len(res)
	dp := make([][]float64, n+1)
	for i := range dp {
		dp[i] = make([]float64, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := math.Max(dp[i+1][j], dp[i][j+1])
			if s := pairScore(ref[i], res[j]); s >= sectionMatch {
				best = math.Max(best, s+dp[i+1][j+1])
			}
			dp[i][j] = best
		}
	}
	pairs := make([]int, n)
	for i := range pairs {
		pairs[i] = -1
	}
	i, j := 0, 0
	for i < n && j < m {
		if s := pairScore(ref[i], res[j]); s >= sectionMatch && math.Abs(dp[i][j]-(s+dp[i+1][j+1])) < 1e-9 {
			pairs[i] = j
			i, j = i+1, j+1
		} else if dp[i][j] == dp[i+1][j] {
			i++
		} else {
			j++
		}
	}
	return pairs
}
