package psdconv

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

func (c *converter) convertText(l *PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	key := c.allocKey(l.Name)
	ti := l.Text
	if ti == nil {
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}
	if ti.Warped {
		c.warn(key, "warped text rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}
	if ti.Vertical {
		c.warn(key, "vertical text rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}

	tr := ti.Transform
	sx := math.Hypot(tr.XX, tr.YX)
	sy := math.Hypot(tr.XY, tr.YY)
	if sx <= 0 {
		sx = 1
	}
	if sy <= 0 {
		sy = 1
	}
	dot := tr.XX*tr.XY + tr.YX*tr.YY
	if math.Abs(sx-sy) > 0.02*math.Max(sx, sy) || math.Abs(dot) > 0.02*sx*sy {
		c.warn(key, "skewed or non-uniformly scaled text rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}

	rawText := strings.ReplaceAll(ti.Text, "\r", "\n")
	rawText = strings.ReplaceAll(rawText, "\u0003", "\u2028")

	runs := ti.Runs
	if len(runs) == 0 {
		runs = []TextRun{{
			Start:   0,
			End:     len(utf16.Encode([]rune(rawText))),
			Font:    "Inter-Regular",
			Size:    12,
			Color:   RGBA{0, 0, 0, 255},
			Leading: "auto",
		}}
	}

	// Pick base run = longest run.
	baseIdx := 0
	maxLen := -1
	for i, r := range runs {
		if d := r.End - r.Start; d > maxLen {
			maxLen = d
			baseIdx = i
		}
	}

	warnFn := func(msg string) { c.warn(key, msg) }
	resolvedRuns := make([]resolvedFont, len(runs))
	for i, r := range runs {
		resolvedRuns[i] = c.fonts.resolve(r.Font, r.FauxBold, r.FauxItalic, warnFn)
		if r.BaselineShift != 0 {
			c.warn(key, fmt.Sprintf("baselineShift %.1f not supported in Figma", r.BaselineShift))
		}
		if r.Baseline == "superscript" || r.Baseline == "subscript" {
			c.warn(key, fmt.Sprintf("text baseline %q not supported in Figma", r.Baseline))
		}
	}

	baseRun := runs[baseIdx]
	baseFont := resolvedRuns[baseIdx]
	baseSize := round2(math.Max(1, baseRun.Size*sx*c.scale))
	baseLH := runLineHeight(baseRun, sx*c.scale)

	align := "LEFT"
	if len(ti.Paragraphs) > 0 {
		align = mapAlign(ti.Paragraphs[0].Align)
		for _, p := range ti.Paragraphs[1:] {
			if mapAlign(p.Align) != align {
				c.warn(key, "mixed paragraph alignments approximated by first paragraph")
				break
			}
		}
	}

	// Geometry: paragraph box vs point text.
	var docX, docY, w, h float64
	autoResize := "HEIGHT"
	omitWidth := false
	alignV := ""
	if ti.Box != nil {
		docX = tr.TX + ti.Box.Left*tr.XX + ti.Box.Top*tr.XY
		docY = tr.TY + ti.Box.Left*tr.YX + ti.Box.Top*tr.YY
		w = math.Max(1, round2(ti.Box.Width()*sx*c.scale))
		h = round2(ti.Box.Height() * sy * c.scale)
		if h > 0 {
			autoResize = "NONE"
		}
		boxH := ti.Box.Height() * sy
		if l.HasPixels && l.Bounds.Height() > 0 && boxH > 0 && l.Bounds.Height() < boxH*0.75 {
			boxCenter := docY + boxH/2
			boundsCenter := (l.Bounds.Top + l.Bounds.Bottom) / 2
			if math.Abs(boundsCenter-boxCenter) <= boxH*0.18 {
				alignV = "CENTER"
			}
		}
	} else {
		var refW float64
		var localLeft float64
		if ti.Frame != nil && ti.Frame.Width() > 0 {
			refW = ti.Frame.Width() * sx * c.scale
			localLeft = ti.Frame.Left
		} else if ti.BBox != nil && ti.BBox.Width() > 0 {
			refW = ti.BBox.Width() * sx * c.scale
			localLeft = ti.BBox.Left
		} else {
			refW = math.Max(1, l.Bounds.Width()*c.scale)
			localLeft = (l.Bounds.Left - tr.TX) / math.Max(1e-6, sx)
		}
		if align == "LEFT" {
			autoResize = "WIDTH_AND_HEIGHT"
			omitWidth = true
			w = math.Max(1, round2(refW))
		} else {
			margin := math.Max(refW*0.20, 16)
			w = math.Max(1, round2(refW+margin))
			switch align {
			case "RIGHT":
				localLeft -= margin / (sx * c.scale)
			case "CENTER":
				localLeft -= (margin / 2) / (sx * c.scale)
			}
		}
		// Baseline Y of first line in local coords (before transform & scale).
		firstFont := resolvedRuns[0]
		firstSize := math.Max(1, runs[0].Size*sx*c.scale)
		firstLH := runLineHeight(runs[0], sx*c.scale)
		asc := firstFont.metrics.ascent * firstSize
		desc := firstFont.metrics.descent * firstSize
		localTop := -(asc + (firstLH-(asc+desc))/2) / (sy * c.scale)
		docX = tr.TX + localLeft*tr.XX + localTop*tr.XY
		docY = tr.TY + localLeft*tr.YX + localTop*tr.YY
		h = round2(firstLH)
	}

	x := round2((docX - parentLeft) * c.scale)
	y := round2((docY - parentTop) * c.scale)

	props := map[string]interface{}{
		"x":                   x,
		"y":                   y,
		"text":                rawText,
		"fontFamily":          baseFont.family,
		"fontStyle":           baseFont.style,
		"fontSize":            baseSize,
		"lineHeight":          round2(baseLH),
		"fillColor":           hexRGBA(baseRun.Color),
		"textAlignHorizontal": align,
		"textAutoResize":      autoResize,
	}
	if !omitWidth {
		props["width"] = w
	}
	if alignV != "" {
		props["textAlignVertical"] = alignV
	}
	if autoResize == "NONE" && h > 0 {
		props["height"] = h
	}
	if baseRun.Tracking != 0 {
		props["letterSpacing"] = fmt.Sprintf("%.2g%%", baseRun.Tracking/10)
	}
	if tc := mapTextCase(baseRun.Caps); tc != "" {
		props["textCase"] = tc
	}
	if td := mapTextDecoration(baseRun); td != "" {
		props["textDecoration"] = td
	}

	angleRad := math.Atan2(tr.YX, tr.XX)
	deg := -angleRad * 180 / math.Pi
	if math.Abs(deg) > 0.05 {
		props["rotation"] = round2(deg)
	}

	// Build ranges for runs that differ from baseRun.
	if len(runs) > 1 {
		var ranges []map[string]interface{}
		for i, r := range runs {
			if r.End <= r.Start {
				continue
			}
			rf := resolvedRuns[i]
			rp := map[string]interface{}{}
			if rf.family != baseFont.family {
				rp["fontFamily"] = rf.family
			}
			if rf.style != baseFont.style {
				rp["fontStyle"] = rf.style
			}
			sz := round2(math.Max(1, r.Size*sx*c.scale))
			if sz != baseSize {
				rp["fontSize"] = sz
			}
			lh := round2(runLineHeight(r, sx*c.scale))
			if lh != round2(baseLH) {
				rp["lineHeight"] = lh
			}
			if r.Color != baseRun.Color {
				rp["fillColor"] = hexRGBA(r.Color)
			}
			if r.Tracking != baseRun.Tracking {
				rp["letterSpacing"] = fmt.Sprintf("%.2g%%", r.Tracking/10)
			}
			if tc := mapTextCase(r.Caps); tc != mapTextCase(baseRun.Caps) {
				if tc == "" {
					tc = "ORIGINAL"
				}
				rp["textCase"] = tc
			}
			if td := mapTextDecoration(r); td != mapTextDecoration(baseRun) {
				if td == "" {
					td = "NONE"
				}
				rp["textDecoration"] = td
			}
			if len(rp) > 0 {
				rp["start"] = r.Start
				rp["end"] = r.End
				ranges = append(ranges, rp)
			}
		}
		if len(ranges) > 0 {
			props["ranges"] = ranges
		}
	}

	c.applyCommonProps(l, key, props, false)
	n := &htmlconv.Node{
		Type:  "text",
		Key:   key,
		Name:  l.Name,
		Props: props,
	}
	n.SetBox(x, y, w, h)
	return n
}

func runLineHeight(r TextRun, scale float64) float64 {
	if v, ok := r.Leading.(float64); ok && v > 0 {
		return v * scale
	}
	return 1.2 * math.Max(1, r.Size*scale)
}

func mapAlign(a string) string {
	switch strings.ToLower(a) {
	case "center", "justify-center":
		return "CENTER"
	case "right", "justify-right":
		return "RIGHT"
	case "justify", "justify-all":
		return "JUSTIFIED"
	default:
		return "LEFT"
	}
}

func mapTextCase(caps string) string {
	switch caps {
	case "all-caps":
		return "UPPER"
	case "small-caps":
		return "SMALL_CAPS"
	default:
		return ""
	}
}

func mapTextDecoration(r TextRun) string {
	if r.Underline {
		return "UNDERLINE"
	}
	if r.Strikethrough {
		return "STRIKETHROUGH"
	}
	return ""
}
