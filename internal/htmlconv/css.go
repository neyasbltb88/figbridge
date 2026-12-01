package htmlconv

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Parsing of computed CSS values (the forms getComputedStyle returns) into create_tree values.

type rgba struct{ R, G, B, A float64 } // 0..1

// parseColor reads rgb()/rgba() and #hex; ok is false for anything else (oklch, color(), …).
func parseColor(s string) (rgba, bool) {
	s = strings.TrimSpace(s)
	switch {
	case s == "transparent":
		return rgba{}, true
	case strings.HasPrefix(s, "#"):
		h := s[1:]
		if len(h) == 3 || len(h) == 4 {
			var b strings.Builder
			for _, c := range h {
				b.WriteRune(c)
				b.WriteRune(c)
			}
			h = b.String()
		}
		if len(h) != 6 && len(h) != 8 {
			return rgba{}, false
		}
		v, err := strconv.ParseUint(h, 16, 64)
		if err != nil {
			return rgba{}, false
		}
		if len(h) == 6 {
			v = v<<8 | 0xff
		}
		return rgba{float64(v>>24&0xff) / 255, float64(v>>16&0xff) / 255, float64(v>>8&0xff) / 255, float64(v&0xff) / 255}, true
	case strings.HasPrefix(s, "rgb"):
		open, close := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if open < 0 || close < open {
			return rgba{}, false
		}
		parts := strings.FieldsFunc(s[open+1:close], func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		if len(parts) < 3 {
			return rgba{}, false
		}
		c := rgba{A: 1}
		for i, p := range parts[:3] {
			v, err := strconv.ParseFloat(strings.TrimSuffix(p, "%"), 64)
			if err != nil {
				return rgba{}, false
			}
			if strings.HasSuffix(p, "%") {
				v = v * 255 / 100
			}
			switch i {
			case 0:
				c.R = v / 255
			case 1:
				c.G = v / 255
			case 2:
				c.B = v / 255
			}
		}
		if len(parts) > 3 {
			v, err := strconv.ParseFloat(strings.TrimSuffix(parts[3], "%"), 64)
			if err != nil {
				return rgba{}, false
			}
			if strings.HasSuffix(parts[3], "%") {
				v /= 100
			}
			c.A = v
		}
		return c, true
	}
	return rgba{}, false
}

// hex is the color as #RRGGBB, or #RRGGBBAA when not opaque.
func (c rgba) hex() string {
	b := func(v float64) int { return int(math.Round(math.Max(0, math.Min(1, v)) * 255)) }
	if c.A >= 0.999 {
		return fmt.Sprintf("#%02X%02X%02X", b(c.R), b(c.G), b(c.B))
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", b(c.R), b(c.G), b(c.B), b(c.A))
}

func (c rgba) paintColor() map[string]interface{} {
	return map[string]interface{}{"r": round4(c.R), "g": round4(c.G), "b": round4(c.B), "a": round4(c.A)}
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// px reads "12px" / "12" → 12; anything else → 0.
func px(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 64)
	return v
}

// splitTop splits by sep outside parentheses.
func splitTop(s string, sep rune) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// fieldsTop splits by spaces outside parentheses.
func fieldsTop(s string) []string {
	var out []string
	for _, f := range splitTop(s, ' ') {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// ── Shadows ──────────────────────────────────────────────────────────────────

// parseShadows reads a computed box-shadow list ("rgba(0, 0, 0, 0.1) 0px 4px 12px 0px inset, …")
// into create_tree effects. Text shadows take the same form without spread.
func parseShadows(s string) []interface{} {
	if s == "" || s == "none" {
		return nil
	}
	var out []interface{}
	for _, one := range splitTop(s, ',') {
		var color rgba
		var nums []float64
		inset := false
		haveColor := false
		for _, f := range fieldsTop(one) {
			switch {
			case f == "inset":
				inset = true
			case strings.HasPrefix(f, "rgb") || strings.HasPrefix(f, "#"):
				if c, ok := parseColor(f); ok {
					color, haveColor = c, true
				}
			default:
				nums = append(nums, px(f))
			}
		}
		if !haveColor || len(nums) < 2 || color.A == 0 {
			continue
		}
		e := map[string]interface{}{"type": "DROP_SHADOW", "color": color.hex(), "offsetX": nums[0], "offsetY": nums[1]}
		if inset {
			e["type"] = "INNER_SHADOW"
		}
		e["radius"] = 0.0
		if len(nums) > 2 {
			e["radius"] = nums[2]
		}
		if len(nums) > 3 && nums[3] != 0 {
			e["spread"] = nums[3]
		}
		out = append(out, e)
	}
	return out
}

// blurOf reads "blur(8px)" out of a filter value.
func blurOf(s string) float64 {
	i := strings.Index(s, "blur(")
	if i < 0 {
		return 0
	}
	rest := s[i+5:]
	if j := strings.IndexByte(rest, ')'); j >= 0 {
		return px(rest[:j])
	}
	return 0
}

// ── Gradients ────────────────────────────────────────────────────────────────

// parseBackgroundImage reads the layers of a computed background-image: gradients become raw
// Figma paints, url() layers image sources. Layers come top first, as CSS lists them.
func parseBackgroundImage(s string, w, h float64) (paints []interface{}, urls []string, unsupported []string, warnings []string) {
	if s == "" || s == "none" {
		return nil, nil, nil, nil
	}
	for _, layer := range splitTop(s, ',') {
		switch {
		case strings.HasPrefix(layer, "url("):
			u := strings.TrimSuffix(strings.TrimPrefix(layer, "url("), ")")
			urls = append(urls, strings.Trim(u, `"'`))
		case strings.HasPrefix(layer, "linear-gradient("), strings.HasPrefix(layer, "repeating-linear-gradient("):
			rep := strings.HasPrefix(layer, "repeating-")
			if p, warn := linearGradientRep(inner(layer), w, h, rep); p != nil {
				paints = append(paints, p)
				if warn != "" {
					warnings = append(warnings, warn)
				}
			} else {
				unsupported = append(unsupported, layer)
			}
		case strings.HasPrefix(layer, "radial-gradient("), strings.HasPrefix(layer, "repeating-radial-gradient("):
			rep := strings.HasPrefix(layer, "repeating-")
			if p, warn := radialGradientRep(inner(layer), w, h, rep); p != nil {
				paints = append(paints, p)
				if warn != "" {
					warnings = append(warnings, warn)
				}
			} else {
				unsupported = append(unsupported, layer)
			}
		default:
			unsupported = append(unsupported, layer)
		}
	}
	return paints, urls, unsupported, warnings
}

func inner(fn string) string {
	open, close := strings.IndexByte(fn, '('), strings.LastIndexByte(fn, ')')
	if open < 0 || close < open {
		return ""
	}
	return fn[open+1 : close]
}

type stop struct {
	pos   float64 // 0..1, or -1 when not given
	color rgba
}

// stopsOf reads color stops; positions in px are taken along a gradient line of the given length.
func stopsOf(parts []string, length float64) []stop {
	var stops []stop
	for _, p := range parts {
		f := fieldsTop(p)
		if len(f) == 0 {
			continue
		}
		c, ok := parseColor(f[0])
		if !ok {
			return nil
		}
		positions := f[1:]
		if len(positions) == 0 {
			stops = append(stops, stop{-1, c})
		}
		for _, pos := range positions {
			v := -1.0
			if strings.HasSuffix(pos, "%") {
				v, _ = strconv.ParseFloat(strings.TrimSuffix(pos, "%"), 64)
				v /= 100
			} else if length > 0 {
				v = px(pos) / length
			}
			stops = append(stops, stop{v, c})
		}
	}
	if len(stops) < 2 {
		return nil
	}
	// Missing positions: the ends at 0 and 1, the rest spread evenly between known ones.
	if stops[0].pos < 0 {
		stops[0].pos = 0
	}
	if stops[len(stops)-1].pos < 0 {
		stops[len(stops)-1].pos = 1
	}
	for i := 1; i < len(stops); i++ {
		if stops[i].pos >= 0 {
			if stops[i].pos < stops[i-1].pos {
				stops[i].pos = stops[i-1].pos
			}
			continue
		}
		j := i
		for stops[j].pos < 0 {
			j++
		}
		step := (stops[j].pos - stops[i-1].pos) / float64(j-i+1)
		for k := i; k < j; k++ {
			stops[k].pos = stops[i-1].pos + step*float64(k-i+1)
		}
	}
	return stops
}

func gradientStops(stops []stop) []interface{} {
	out := make([]interface{}, len(stops))
	for i, s := range stops {
		out[i] = map[string]interface{}{"position": round4(math.Max(0, math.Min(1, s.pos))), "color": s.color.paintColor()}
	}
	return out
}

const maxRepeatingStops = 64

// repeatStops tiles a repeating gradient's stops across [0, 1] by the span between the first
// and last stop. More than maxRepeatingStops stops are truncated and reported.
func repeatStops(stops []stop) ([]stop, bool) {
	if len(stops) < 2 {
		return stops, false
	}
	first, last := stops[0].pos, stops[len(stops)-1].pos
	period := last - first
	if period <= 1e-6 || (first <= 1e-6 && last >= 1-1e-6) {
		return stops, false
	}
	startK := 0
	if first > 0 {
		startK = -int(math.Ceil(first / period))
	}
	var out []stop
	truncated := false
	for k := startK; ; k++ {
		shift := float64(k) * period
		if first+shift >= 1-1e-6 {
			break
		}
		for _, s := range stops {
			p := s.pos + shift
			if p < -1e-6 {
				continue
			}
			if len(out) >= maxRepeatingStops {
				truncated = true
				return out, truncated
			}
			out = append(out, stop{pos: p, color: s.color})
			if p >= 1-1e-6 {
				break
			}
		}
	}
	if len(out) < 2 {
		return stops, false
	}
	return out, truncated
}

func linearGradient(args string, w, h float64) map[string]interface{} {
	p, _ := linearGradientRep(args, w, h, false)
	return p
}

// linearGradientRep → GRADIENT_LINEAR. Figma's gradientTransform maps the layer's unit square onto
// gradient space, where the gradient runs from (0, 0.5) to (1, 0.5); it is the inverse of the
// matrix that places those handles on the layer.
func linearGradientRep(args string, w, h float64, repeating bool) (map[string]interface{}, string) {
	if w <= 0 || h <= 0 {
		return nil, ""
	}
	parts := splitTop(args, ',')
	angle := 180.0
	if len(parts) > 0 {
		first := parts[0]
		switch {
		case strings.HasSuffix(first, "deg") && !strings.Contains(first, "("):
			angle, _ = strconv.ParseFloat(strings.TrimSuffix(first, "deg"), 64)
			parts = parts[1:]
		case strings.HasSuffix(first, "turn"):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(first, "turn"), 64)
			angle = v * 360
			parts = parts[1:]
		case strings.HasSuffix(first, "rad") && !strings.Contains(first, "("):
			v, _ := strconv.ParseFloat(strings.TrimSuffix(first, "rad"), 64)
			angle = v * 180 / math.Pi
			parts = parts[1:]
		case strings.HasPrefix(first, "to "):
			angle = toAngle(strings.Fields(first)[1:], w, h)
			parts = parts[1:]
		}
	}
	rad := angle * math.Pi / 180
	dx, dy := math.Sin(rad), -math.Cos(rad)
	length := math.Abs(w*dx) + math.Abs(h*dy)
	stops := stopsOf(parts, length)
	if stops == nil {
		return nil, ""
	}
	warn := ""
	if repeating {
		var truncated bool
		stops, truncated = repeatStops(stops)
		if truncated {
			warn = fmt.Sprintf("repeating-linear-gradient truncated to %d stops", maxRepeatingStops)
		}
	}
	cx, cy := w/2, h/2
	x0, y0 := cx-dx*length/2, cy-dy*length/2
	x1, y1 := cx+dx*length/2, cy+dy*length/2
	// Handles in the unit square: start, end, and the perpendicular (any length works for a linear gradient).
	a, b := (x1-x0)/w, (y1-y0)/h
	c, d := -dy*length/w, dx*length/h
	e, f := x0/w-0.5*c, y0/h-0.5*d
	t, ok := invert(a, b, c, d, e, f)
	if !ok {
		return nil, ""
	}
	return map[string]interface{}{"type": "GRADIENT_LINEAR", "gradientTransform": t, "gradientStops": gradientStops(stops)}, warn
}

// toAngle turns "to right", "to top left", … into degrees (corners depend on the box's ratio).
func toAngle(dirs []string, w, h float64) float64 {
	var horiz, vert string
	for _, d := range dirs {
		switch d {
		case "left", "right":
			horiz = d
		case "top", "bottom":
			vert = d
		}
	}
	corner := math.Atan2(w, h) * 180 / math.Pi
	switch {
	case vert == "top" && horiz == "":
		return 0
	case vert == "bottom" && horiz == "":
		return 180
	case horiz == "right" && vert == "":
		return 90
	case horiz == "left" && vert == "":
		return 270
	case vert == "top" && horiz == "right":
		return 90 - corner
	case vert == "bottom" && horiz == "right":
		return 90 + corner
	case vert == "bottom" && horiz == "left":
		return 270 - corner
	case vert == "top" && horiz == "left":
		return 270 + corner
	}
	return 180
}

func radialGradient(args string, w, h float64) map[string]interface{} {
	p, _ := radialGradientRep(args, w, h, false)
	return p
}

// radialGradientRep → GRADIENT_RADIAL: an ellipse at the given position (center by default) sized
// to the farthest corner, or by explicit radii.
func radialGradientRep(args string, w, h float64, repeating bool) (map[string]interface{}, string) {
	if w <= 0 || h <= 0 {
		return nil, ""
	}
	parts := splitTop(args, ',')
	cx, cy := w/2, h/2
	shape, size := "ellipse", "farthest-corner"
	var radii []float64
	if len(parts) > 0 {
		if _, ok := parseColor(fieldsTop(parts[0])[0]); !ok {
			desc := parts[0]
			parts = parts[1:]
			pos := ""
			if i := strings.Index(desc, "at "); i >= 0 {
				pos = desc[i+3:]
				desc = desc[:i]
			}
			for _, f := range strings.Fields(desc) {
				switch {
				case f == "circle" || f == "ellipse":
					shape = f
				case strings.HasSuffix(f, "side") || strings.HasSuffix(f, "corner"):
					size = f
				case strings.HasSuffix(f, "px"):
					radii = append(radii, px(f))
				case strings.HasSuffix(f, "%"):
					v, _ := strconv.ParseFloat(strings.TrimSuffix(f, "%"), 64)
					if len(radii) == 0 {
						radii = append(radii, v/100*w)
					} else {
						radii = append(radii, v/100*h)
					}
				}
			}
			if pos != "" {
				cx, cy = position(strings.Fields(pos), w, h)
			}
		}
	}
	var rx, ry float64
	switch {
	case len(radii) == 1:
		rx, ry = radii[0], radii[0]
	case len(radii) >= 2:
		rx, ry = radii[0], radii[1]
	default:
		sx := math.Max(cx, w-cx)
		sy := math.Max(cy, h-cy)
		if strings.HasPrefix(size, "closest") {
			sx, sy = math.Min(cx, w-cx), math.Min(cy, h-cy)
		}
		if shape == "circle" {
			r := math.Max(sx, sy)
			if strings.HasSuffix(size, "corner") {
				r = math.Hypot(sx, sy)
			} else if strings.HasPrefix(size, "closest") {
				r = math.Min(sx, sy)
			}
			rx, ry = r, r
		} else if strings.HasSuffix(size, "corner") {
			rx, ry = sx*math.Sqrt2, sy*math.Sqrt2
		} else {
			rx, ry = sx, sy
		}
	}
	if rx <= 0 || ry <= 0 {
		return nil, ""
	}
	stops := stopsOf(parts, rx)
	if stops == nil {
		return nil, ""
	}
	warn := ""
	if repeating {
		var truncated bool
		stops, truncated = repeatStops(stops)
		if truncated {
			warn = fmt.Sprintf("repeating-radial-gradient truncated to %d stops", maxRepeatingStops)
		}
	}
	// Gradient space: center (0.5, 0.5), radius 0.5 along both axes.
	a, d := 2*rx/w, 2*ry/h
	e, f := cx/w-0.5*a, cy/h-0.5*d
	t, ok := invert(a, 0, 0, d, e, f)
	if !ok {
		return nil, ""
	}
	return map[string]interface{}{"type": "GRADIENT_RADIAL", "gradientTransform": t, "gradientStops": gradientStops(stops)}, warn
}

// position reads a computed background/gradient position ("50% 50%", "30px 10%", "left top").
func position(f []string, w, h float64) (float64, float64) {
	val := func(s string, size float64) float64 {
		switch s {
		case "left", "top":
			return 0
		case "right", "bottom":
			return size
		case "center":
			return size / 2
		}
		if strings.HasSuffix(s, "%") {
			v, _ := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
			return v / 100 * size
		}
		return px(s)
	}
	x, y := w/2, h/2
	if len(f) > 0 {
		if f[0] == "top" || f[0] == "bottom" {
			y = val(f[0], h)
			if len(f) > 1 {
				x = val(f[1], w)
			}
			return x, y
		}
		x = val(f[0], w)
	}
	if len(f) > 1 {
		y = val(f[1], h)
	}
	return x, y
}

// invert inverts the affine map (u, v) → (a·u + c·v + e, b·u + d·v + f), returned as Figma's
// [[a, c, e], [b, d, f]].
func invert(a, b, c, d, e, f float64) ([][]float64, bool) {
	det := a*d - b*c
	if math.Abs(det) < 1e-12 {
		return nil, false
	}
	ia, ib, ic, id := d/det, -b/det, -c/det, a/det
	ie := -(ia*e + ic*f)
	iF := -(ib*e + id*f)
	return [][]float64{{round4(ia), round4(ic), round4(ie)}, {round4(ib), round4(id), round4(iF)}}, true
}

// ── Transforms ───────────────────────────────────────────────────────────────

// rotationOf reads the rotation (CSS degrees, clockwise) and whether the matrix also scales or
// skews, from a computed transform "matrix(a, b, c, d, e, f)".
func rotationOf(s string) (deg float64, other bool) {
	if s == "" || s == "none" {
		return 0, false
	}
	if !strings.HasPrefix(s, "matrix(") {
		return 0, true // matrix3d and the like
	}
	var m []float64
	for _, p := range strings.Split(inner(s), ",") {
		v, _ := strconv.ParseFloat(strings.TrimSpace(p), 64)
		m = append(m, v)
	}
	if len(m) != 6 {
		return 0, true
	}
	deg = math.Atan2(m[1], m[0]) * 180 / math.Pi
	sx := math.Hypot(m[0], m[1])
	sy := math.Hypot(m[2], m[3])
	skew := m[0]*m[2] + m[1]*m[3]
	other = math.Abs(sx-1) > 0.01 || math.Abs(sy-1) > 0.01 || math.Abs(skew) > 0.01
	return deg, other
}

// ── Fonts ────────────────────────────────────────────────────────────────────

var weightNames = map[int]string{100: "Thin", 200: "ExtraLight", 300: "Light", 400: "Regular", 500: "Medium", 600: "SemiBold", 700: "Bold", 800: "ExtraBold", 900: "Black"}

// styleName is the usual style name of a weight (Google Fonts naming), with Italic.
func styleName(weight int, italic bool) string {
	w := (weight + 50) / 100 * 100
	if w < 100 {
		w = 100
	}
	if w > 900 {
		w = 900
	}
	name := weightNames[w]
	if italic {
		if name == "Regular" {
			return "Italic"
		}
		return name + " Italic"
	}
	return name
}

// squashName lowercases a font name and drops its spaces, for name comparisons.
func squashName(s string) string { return strings.ToLower(strings.ReplaceAll(s, " ", "")) }

// styleWords: words a family name may end with instead of Figma carrying them as the style.
var styleWords = map[string]bool{
	"thin": true, "extralight": true, "light": true, "regular": true, "medium": true,
	"semibold": true, "bold": true, "extrabold": true, "black": true, "italic": true,
}

// stripStyleWords drops the style words at the end of a family name until Figma lists the
// result ("Manrope ExtraLight" → "Manrope"); "" when no stripped name is available.
func stripStyleWords(family, style string, avail map[string]bool) string {
	words := strings.Fields(family)
	for len(words) > 1 && styleWords[squashName(words[len(words)-1])] {
		words = words[:len(words)-1]
		if avail[FontKey(strings.Join(words, " "), style)] {
			return strings.Join(words, " ")
		}
	}
	return ""
}

// cssFamilies lists the families of a font-family value, unquoted.
func cssFamilies(s string) []string {
	var out []string
	for _, f := range splitTop(s, ',') {
		f = strings.Trim(strings.TrimSpace(f), `"'`)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// platformStyle splits a platform font into the family and style Figma lists it under, from its
// PostScript name: "SegoeUI-Semibold" with family "Segoe UI Semibold" → ("Segoe UI", "Semibold"),
// "Arial-BoldItalicMT" → ("Arial", "Bold Italic"), "ArialMT" → ("Arial", "Regular").
func platformStyle(family, postscript string) (string, string) {
	style := "Regular"
	if i := strings.LastIndexByte(postscript, '-'); i >= 0 {
		s := postscript[i+1:]
		for _, suf := range []string{"MT", "PS"} {
			s = strings.TrimSuffix(s, suf)
		}
		if s != "" && s != "Roman" {
			style = s
		}
	}
	if style != "Italic" && strings.HasSuffix(style, "Italic") {
		style = strings.TrimSuffix(style, "Italic") + " Italic"
	}
	if style != "Oblique" && strings.HasSuffix(style, "Oblique") {
		style = strings.TrimSuffix(style, "Oblique") + " Oblique"
	}
	// A legacy family name carries the style: "Segoe UI Semibold".
	squash := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, " ", "")) }
	words := strings.Fields(family)
	for n := len(words) - 1; n >= 1; n-- {
		tail := strings.Join(words[n:], " ")
		if squash(tail) == squash(style) || strings.HasPrefix(squash(style), squash(tail)) {
			family = strings.Join(words[:n], " ")
			break
		}
	}
	return family, style
}

func weightOf(s string) int {
	switch s {
	case "normal", "":
		return 400
	case "bold":
		return 700
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 400
	}
	return v
}
