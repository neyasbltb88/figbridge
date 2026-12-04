package psdconv

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

func (c *converter) convertShape(l *PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	key := c.allocKey(l.Name)
	sh := l.Shape
	if sh == nil {
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}

	if len(sh.Primitives) == 1 {
		prim := sh.Primitives[0]
		if prim.Type == "rectangle" || prim.Type == "roundedRectangle" || prim.Type == "ellipse" {
			return c.convertPrimitiveShape(l, key, prim, sh, parentLeft, parentTop)
		}
	}

	if len(sh.Paths) == 0 {
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}
	for _, p := range sh.Paths {
		if p.Op != 1 {
			c.warn(key, "shape with boolean path operation (subtract/intersect/exclude) rasterized")
			return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
		}
	}
	if sh.Stroke != nil && sh.Stroke.Alignment != "" && sh.Stroke.Alignment != "center" {
		c.warn(key, fmt.Sprintf("non-center stroke (%s) on path shape rasterized", sh.Stroke.Alignment))
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}
	if sh.Fill.Type == "pattern" || (sh.Stroke != nil && sh.Stroke.Fill.Type == "pattern") {
		c.warn(key, "pattern fill/stroke on shape rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}

	// Apply colorOverlay, gradientOverlay, and stroke effects into ShapeInfo before building SVG,
	// because Figma's svg node is a FRAME and setting fillColor/strokeColor on it paints the bounding box.
	svgShape := *sh
	for _, fx := range l.Effects {
		switch fx.Type {
		case "colorOverlay":
			if fx.Color != nil {
				col := RGBA{fx.Color[0], fx.Color[1], fx.Color[2], clampByte(fx.Opacity * 255)}
				svgShape.Fill = Fill{Type: "solid", Color: &col}
			}
		case "gradientOverlay":
			if fx.Gradient != nil {
				if fx.Gradient.Style == "reflected" {
					c.warn(key, "reflected gradientOverlay on SVG shape rasterized")
					return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
				}
				svgShape.Fill = Fill{Type: "gradient", Gradient: fx.Gradient}
			}
		case "stroke":
			if svgShape.Stroke == nil {
				if fx.Position != "" && fx.Position != "center" {
					c.warn(key, fmt.Sprintf("non-center stroke effect (%s) on SVG shape rasterized", fx.Position))
					return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
				}
				if fx.Color != nil {
					col := *fx.Color
					svgShape.Stroke = &Stroke{
						Width:     fx.Size,
						Alignment: "center",
						Fill:      Fill{Type: "solid", Color: &col},
						Opacity:   fx.Opacity,
					}
				}
			}
		}
	}

	x := round2((l.Bounds.Left - parentLeft) * c.scale)
	y := round2((l.Bounds.Top - parentTop) * c.scale)
	w := math.Max(1, round2(l.Bounds.Width()*c.scale))
	h := math.Max(1, round2(l.Bounds.Height()*c.scale))
	props := map[string]interface{}{
		"x":      x,
		"y":      y,
		"width":  w,
		"height": h,
	}
	c.applyCommonProps(l, key, props, false)
	// Ensure outer svg FRAME does not receive fill/stroke props from effects.
	delete(props, "fillColor")
	delete(props, "fills")
	delete(props, "strokeColor")
	delete(props, "strokes")
	delete(props, "strokeWeight")
	delete(props, "strokeAlign")

	svgBytes := buildShapeSVG(&svgShape, l.Bounds, c.scale)
	n := &htmlconv.Node{
		Type:  "svg",
		Key:   key,
		Name:  l.Name,
		Props: props,
	}
	n.SetBox(x, y, w, h)
	c.svgs = append(c.svgs, SVGRequest{
		Slug: key,
		Data: svgBytes,
		Node: n,
	})
	return n
}

func (c *converter) convertPrimitiveShape(l *PsdLayer, key string, prim ShapePrimitive, sh *ShapeInfo, parentLeft, parentTop float64) *htmlconv.Node {
	if sh.Fill.Type == "pattern" || (sh.Stroke != nil && sh.Stroke.Fill.Type == "pattern") {
		c.warn(key, "pattern fill/stroke on shape rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}

	nodeType := "rectangle"
	if prim.Type == "ellipse" {
		nodeType = "ellipse"
	}

	b := prim.Bounds
	if b.Width() <= 0 || b.Height() <= 0 {
		b = l.Bounds
	}
	x := round2((b.Left - parentLeft) * c.scale)
	y := round2((b.Top - parentTop) * c.scale)
	w := math.Max(1, round2(b.Width()*c.scale))
	h := math.Max(1, round2(b.Height()*c.scale))

	props := map[string]interface{}{
		"x":      x,
		"y":      y,
		"width":  w,
		"height": h,
	}

	if nodeType == "rectangle" && prim.Radii != nil {
		tl := round2(prim.Radii[0] * c.scale)
		tr := round2(prim.Radii[1] * c.scale)
		br := round2(prim.Radii[2] * c.scale)
		bl := round2(prim.Radii[3] * c.scale)
		if tl > 0 || tr > 0 || br > 0 || bl > 0 {
			if tl == tr && tr == br && br == bl {
				props["cornerRadius"] = tl
			} else {
				props["cornerRadius"] = []float64{tl, tr, br, bl}
			}
		}
	}

	if !applyFillToProps(sh.Fill, props) {
		c.warn(key, "reflected gradient fill on shape rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}

	if sh.Stroke != nil {
		if !applyStrokeToProps(sh.Stroke, c.scale, props) {
			c.warn(key, "reflected gradient stroke on shape rasterized")
			return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
		}
	}

	c.applyCommonProps(l, key, props, false)
	n := &htmlconv.Node{
		Type:  nodeType,
		Key:   key,
		Name:  l.Name,
		Props: props,
	}
	n.SetBox(x, y, w, h)
	return n
}

func applyFillToProps(fill Fill, props map[string]interface{}) bool {
	switch fill.Type {
	case "solid":
		if fill.Color != nil {
			props["fillColor"] = hexRGBA(*fill.Color)
		}
	case "gradient":
		if fill.Gradient != nil {
			paint, ok := gradientToFigmaPaint(fill.Gradient)
			if !ok {
				return false
			}
			props["fills"] = []interface{}{paint}
		}
	case "none":
		props["fillColor"] = "none"
	}
	return true
}

func applyStrokeToProps(st *Stroke, scale float64, props map[string]interface{}) bool {
	if st == nil || st.Width <= 0 {
		return true
	}
	switch st.Fill.Type {
	case "solid":
		if st.Fill.Color != nil {
			col := *st.Fill.Color
			if st.Opacity < 1 {
				col[3] = clampByte(float64(col[3]) * st.Opacity)
			}
			props["strokeColor"] = hexRGBA(col)
		}
	case "gradient":
		if st.Fill.Gradient != nil {
			paint, ok := gradientToFigmaPaint(st.Fill.Gradient)
			if !ok {
				return false
			}
			if st.Opacity < 1 {
				paint["opacity"] = round3(st.Opacity)
			}
			props["strokes"] = []interface{}{paint}
		}
	}
	props["strokeWeight"] = round2(st.Width * scale)
	if st.Alignment != "" {
		props["strokeAlign"] = strings.ToUpper(st.Alignment)
	}
	if len(st.Dashes) > 0 {
		dashes := make([]float64, len(st.Dashes))
		for i, d := range st.Dashes {
			dashes[i] = round2(d * st.Width * scale)
		}
		props["dashPattern"] = dashes
	}
	return true
}

func gradientToFigmaPaint(g *Gradient) (map[string]interface{}, bool) {
	if g == nil {
		return nil, false
	}
	var typ string
	switch g.Style {
	case "linear":
		typ = "GRADIENT_LINEAR"
	case "radial":
		typ = "GRADIENT_RADIAL"
	case "angle":
		typ = "GRADIENT_ANGULAR"
	case "diamond":
		typ = "GRADIENT_DIAMOND"
	default:
		// reflected or unknown -> fallback
		return nil, false
	}

	stops := make([]map[string]interface{}, len(g.Stops))
	type stopItem struct {
		pos   float64
		color RGBA
	}
	items := make([]stopItem, len(g.Stops))
	for i, s := range g.Stops {
		pos := s.Position
		if g.Reverse {
			pos = 1 - pos
		}
		items[i] = stopItem{pos: pos, color: s.Color}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].pos < items[j].pos })
	for i, s := range items {
		stops[i] = map[string]interface{}{
			"position": round3(s.pos),
			"color": map[string]interface{}{
				"r": round3(float64(s.color[0]) / 255.0),
				"g": round3(float64(s.color[1]) / 255.0),
				"b": round3(float64(s.color[2]) / 255.0),
				"a": round3(float64(s.color[3]) / 255.0),
			},
		}
	}

	scale := g.Scale
	if scale <= 0 {
		scale = 1
	}
	rad := -g.Angle * math.Pi / 180.0
	ux := math.Cos(rad)
	uy := math.Sin(rad)
	var transform [][]float64
	if typ == "GRADIENT_LINEAR" {
		a := ux / scale
		b := uy / scale
		c := -uy / scale
		d := ux / scale
		tx := 0.5 - 0.5*(a+b)
		ty := 0.5 - 0.5*(c+d)
		transform = [][]float64{
			{round3(a), round3(b), round3(tx)},
			{round3(c), round3(d), round3(ty)},
		}
	} else {
		inv := 1.0 / scale
		tx := 0.5 - 0.5*inv
		transform = [][]float64{
			{round3(inv), 0, round3(tx)},
			{0, round3(inv), round3(tx)},
		}
	}

	return map[string]interface{}{
		"type":              typ,
		"gradientStops":     stops,
		"gradientTransform": transform,
	}, true
}

func buildShapeSVG(sh *ShapeInfo, bounds Rect, scale float64) []byte {
	vx := bounds.Left
	vy := bounds.Top
	vw := math.Max(1, bounds.Width())
	vh := math.Max(1, bounds.Height())

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%g %g %g %g">`, vx, vy, vw, vh)

	fillAttr := `fill="none"`
	if sh.Fill.Type == "solid" && sh.Fill.Color != nil {
		fillAttr = fmt.Sprintf(`fill="%s"`, hexRGBOnly(*sh.Fill.Color))
		if sh.Fill.Color[3] < 255 {
			fillAttr += fmt.Sprintf(` fill-opacity="%.3g"`, float64(sh.Fill.Color[3])/255.0)
		}
	} else if sh.Fill.Type == "gradient" && sh.Fill.Gradient != nil {
		g := sh.Fill.Gradient
		fmt.Fprintf(&b, `<defs><linearGradient id="g0" x1="0%%" y1="0%%" x2="100%%" y2="0%%">`)
		for _, s := range g.Stops {
			fmt.Fprintf(&b, `<stop offset="%.1f%%" stop-color="%s" stop-opacity="%.3g"/>`,
				s.Position*100, hexRGBOnly(s.Color), float64(s.Color[3])/255.0)
		}
		b.WriteString(`</linearGradient></defs>`)
		fillAttr = `fill="url(#g0)"`
	}

	strokeAttr := ""
	if sh.Stroke != nil && sh.Stroke.Width > 0 && sh.Stroke.Fill.Type == "solid" && sh.Stroke.Fill.Color != nil {
		strokeAttr = fmt.Sprintf(` stroke="%s" stroke-width="%g"`, hexRGBOnly(*sh.Stroke.Fill.Color), sh.Stroke.Width)
		if sh.Stroke.Opacity < 1 {
			strokeAttr += fmt.Sprintf(` stroke-opacity="%.3g"`, sh.Stroke.Opacity)
		}
		if len(sh.Stroke.Dashes) > 0 {
			parts := make([]string, len(sh.Stroke.Dashes))
			for i, d := range sh.Stroke.Dashes {
				parts[i] = fmt.Sprintf("%g", d*sh.Stroke.Width)
			}
			strokeAttr += fmt.Sprintf(` stroke-dasharray="%s"`, strings.Join(parts, ","))
		}
	}

	for _, p := range sh.Paths {
		fmt.Fprintf(&b, `<path fill-rule="evenodd" d="%s" %s%s/>`, p.D, fillAttr, strokeAttr)
	}
	b.WriteString(`</svg>`)
	return []byte(b.String())
}

func hexRGBOnly(c RGBA) string {
	return fmt.Sprintf("#%02X%02X%02X", c[0], c[1], c[2])
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}
