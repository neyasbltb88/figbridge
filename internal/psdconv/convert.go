package psdconv

import (
	"fmt"
	"math"
	"strings"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

var figmaBlendModes = map[string]string{
	"normal":       "",
	"passthru":     "PASS_THROUGH",
	"darken":       "DARKEN",
	"multiply":     "MULTIPLY",
	"linear_burn":  "LINEAR_BURN",
	"color_burn":   "COLOR_BURN",
	"lighten":      "LIGHTEN",
	"screen":       "SCREEN",
	"linear_dodge": "LINEAR_DODGE",
	"color_dodge":  "COLOR_DODGE",
	"overlay":      "OVERLAY",
	"soft_light":   "SOFT_LIGHT",
	"hard_light":   "HARD_LIGHT",
	"difference":   "DIFFERENCE",
	"exclusion":    "EXCLUSION",
	"hue":          "HUE",
	"saturation":   "SATURATION",
	"color":        "COLOR",
	"luminosity":   "LUMINOSITY",
}

type converter struct {
	doc   *PsdDoc
	opts  Options
	scale float64
	res   *htmlconv.Result
	imgs  []ImageRequest
	svgs  []SVGRequest
	abBox map[string]Rect
	used  map[string]int
}

// Convert turns a normalized PsdDoc into a create_tree Result and asset requests.
func Convert(doc *PsdDoc, opts Options) *ConvertResult {
	scale := opts.Scale
	if scale <= 0 {
		dpi := doc.DPI
		if dpi <= 0 {
			dpi = 72
		}
		scale = 72.0 / dpi
	}

	c := &converter{
		doc:   doc,
		opts:  opts,
		scale: scale,
		res:   &htmlconv.Result{},
		abBox: make(map[string]Rect),
		used:  make(map[string]int),
	}

	docW := round2(float64(doc.Width) * scale)
	docH := round2(float64(doc.Height) * scale)
	root := &htmlconv.Node{
		Type: "frame",
		Key:  c.allocKey("root"),
		Name: "PSD",
		Props: map[string]interface{}{
			"width":        docW,
			"height":       docH,
			"clipsContent": true,
		},
	}
	root.SetBox(0, 0, docW, docH)

	hasArtboards := false
	for _, l := range doc.Layers {
		if l.Artboard != nil {
			hasArtboards = true
			break
		}
	}

	if hasArtboards {
		root.Props["unwrap"] = true
		abIdx := 0
		for i := len(doc.Layers) - 1; i >= 0; i-- {
			l := doc.Layers[i]
			if l.Artboard == nil {
				continue
			}
			abIdx++
			if !matchArtboard(opts.Artboards, abIdx, l.Name) {
				continue
			}
			if !opts.Hidden && !l.Visible {
				continue
			}
			abNode := c.convertArtboard(&l)
			root.Children = append(root.Children, abNode)
			c.res.Frames = append(c.res.Frames, abNode.Key)
			b := l.Artboard.Bounds
			c.res.FrameRefs = append(c.res.FrameRefs, htmlconv.FrameRef{
				Key:   abNode.Key,
				Title: l.Name,
				X:     round2(b.Left * scale),
				Y:     round2(b.Top * scale),
				W:     round2(b.Width() * scale),
				H:     round2(b.Height() * scale),
			})
			c.abBox[abNode.Key] = b
		}
	} else {
		root.Children = c.convertSiblings(doc.Layers, 0, 0)
	}

	c.res.Root = root
	c.res.Screen = root.Key
	return &ConvertResult{
		Result:       c.res,
		Scale:        scale,
		Images:       c.imgs,
		SVGs:         c.svgs,
		ArtboardRect: c.abBox,
	}
}

func (c *converter) allocKey(name string) string {
	base := slug(name, "layer")
	n := c.used[base]
	c.used[base] = n + 1
	if n == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, n+1)
}

func (c *converter) warn(key, msg string) {
	c.res.Warnings = append(c.res.Warnings, htmlconv.Warning{Key: key, Message: msg})
}

func matchArtboard(filter []string, idx int, name string) bool {
	if len(filter) == 0 {
		return true
	}
	idxStr := fmt.Sprintf("%d", idx)
	low := strings.ToLower(name)
	for _, f := range filter {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if f == idxStr || strings.Contains(low, strings.ToLower(f)) {
			return true
		}
	}
	return false
}

func (c *converter) convertArtboard(l *PsdLayer) *htmlconv.Node {
	b := l.Artboard.Bounds
	x := round2(b.Left * c.scale)
	y := round2(b.Top * c.scale)
	w := round2(b.Width() * c.scale)
	h := round2(b.Height() * c.scale)
	key := c.allocKey(l.Name)
	props := map[string]interface{}{
		"x":            x,
		"y":            y,
		"width":        math.Max(1, w),
		"height":       math.Max(1, h),
		"clipsContent": true,
	}
	if l.Artboard.Background != nil {
		props["fillColor"] = hexRGBA(*l.Artboard.Background)
	}
	if !l.Visible {
		props["visible"] = false
	}
	n := &htmlconv.Node{
		Type:     "frame",
		Key:      key,
		Name:     l.Name,
		Props:    props,
		Children: c.convertSiblings(l.Children, b.Left, b.Top),
	}
	n.SetBox(x, y, w, h)
	return n
}

func (c *converter) convertSiblings(layers []PsdLayer, parentLeft, parentTop float64) []*htmlconv.Node {
	var out []*htmlconv.Node
	// PSD layers are top-to-bottom; Figma draws later children on top.
	for i := len(layers) - 1; i >= 0; i-- {
		l := layers[i]
		if l.Clipped {
			// Orphans (clipped with no base below) convert normally with a warning.
			if !c.opts.Hidden && !l.Visible {
				continue
			}
			node := c.convertLayer(&l, parentLeft, parentTop)
			if node != nil {
				c.warn(node.Key, "clipped layer has no base layer below it")
				out = append(out, node)
			}
			continue
		}

		// Collect consecutive clipped layers above this base (smaller indices).
		var clipped []PsdLayer
		j := i - 1
		for j >= 0 && layers[j].Clipped {
			clipped = append(clipped, layers[j])
			j--
		}
		if len(clipped) > 0 {
			i = j + 1 // loop will decrement i to j
		}

		if !c.opts.Hidden && !l.Visible {
			continue
		}

		if len(clipped) == 0 {
			node := c.convertLayer(&l, parentLeft, parentTop)
			if node != nil {
				out = append(out, node)
			}
			continue
		}

		clipFrame := c.convertClippingGroup(&l, clipped, parentLeft, parentTop)
		if clipFrame != nil {
			out = append(out, clipFrame)
		}
	}
	return out
}

func (c *converter) convertClippingGroup(base *PsdLayer, clipped []PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	bx := base.Bounds.Left
	by := base.Bounds.Top
	bw := math.Max(1, round2(base.Bounds.Width()*c.scale))
	bh := math.Max(1, round2(base.Bounds.Height()*c.scale))

	frameKey := c.allocKey("clip-" + base.Name)
	frame := &htmlconv.Node{
		Type: "frame",
		Key:  frameKey,
		Name: "Clip / " + base.Name,
		Props: map[string]interface{}{
			"x":      round2((bx - parentLeft) * c.scale),
			"y":      round2((by - parentTop) * c.scale),
			"width":  bw,
			"height": bh,
		},
	}
	frame.SetBox(round2((bx-parentLeft)*c.scale), round2((by-parentTop)*c.scale), bw, bh)

	baseNode := c.convertLayer(base, bx, by)
	if baseNode == nil {
		return nil
	}
	frame.Children = append(frame.Children, baseNode)

	// Mask copy of base without effects.
	maskLayer := *base
	maskLayer.Effects = nil
	maskLayer.Name = base.Name + " (mask)"
	maskNode := c.convertLayer(&maskLayer, bx, by)
	if maskNode != nil {
		maskNode.Props["isMask"] = true
		maskNode.Props["maskType"] = "ALPHA"
		delete(maskNode.Props, "effects")
		frame.Children = append(frame.Children, maskNode)
	}

	for _, cl := range clipped {
		if !c.opts.Hidden && !cl.Visible {
			continue
		}
		cn := c.convertLayer(&cl, bx, by)
		if cn != nil {
			frame.Children = append(frame.Children, cn)
		}
	}
	return frame
}

func (c *converter) convertLayer(l *PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	if l.Kind == "adjustment" {
		key := c.allocKey(l.Name)
		c.warn(key, fmt.Sprintf("adjustment layer %q (%s) skipped", l.Name, l.Adjustment))
		return nil
	}

	if l.Kind == "group" {
		children := c.convertSiblings(l.Children, l.Bounds.Left, l.Bounds.Top)
		if len(children) == 0 {
			return nil
		}
		x := round2((l.Bounds.Left - parentLeft) * c.scale)
		y := round2((l.Bounds.Top - parentTop) * c.scale)
		w := math.Max(1, round2(l.Bounds.Width()*c.scale))
		h := math.Max(1, round2(l.Bounds.Height()*c.scale))
		key := c.allocKey(l.Name)
		props := map[string]interface{}{
			"x":      x,
			"y":      y,
			"width":  w,
			"height": h,
		}
		c.applyCommonProps(l, key, props, true)
		n := &htmlconv.Node{
			Type:     "frame",
			Key:      key,
			Name:     l.Name,
			Props:    props,
			Children: children,
		}
		n.SetBox(x, y, w, h)
		return c.wrapMasks(l, n, parentLeft, parentTop)
	}

	var n *htmlconv.Node
	switch l.Kind {
	case "text":
		n = c.convertText(l, parentLeft, parentTop)
	case "shape":
		n = c.convertShape(l, parentLeft, parentTop)
	case "fill":
		n = c.convertFillLayer(l, parentLeft, parentTop)
	default:
		n = c.convertRaster(l, "layer", parentLeft, parentTop)
	}
	if n == nil {
		return nil
	}
	return c.wrapMasks(l, n, parentLeft, parentTop)
}

func (c *converter) convertRaster(l *PsdLayer, variant string, parentLeft, parentTop float64) *htmlconv.Node {
	if !l.HasPixels || l.Bounds.Width() <= 0 || l.Bounds.Height() <= 0 {
		return nil
	}
	if l.Bounds.Width() > 4096 || l.Bounds.Height() > 4096 {
		key := c.allocKey(l.Name)
		c.warn(key, fmt.Sprintf("image %dx%d exceeds 4096px and will be downscaled by Figma", int(l.Bounds.Width()), int(l.Bounds.Height())))
		return c.buildRasterNode(l, key, variant, parentLeft, parentTop)
	}
	key := c.allocKey(l.Name)
	return c.buildRasterNode(l, key, variant, parentLeft, parentTop)
}

func (c *converter) buildRasterNode(l *PsdLayer, key, variant string, parentLeft, parentTop float64) *htmlconv.Node {
	x := round2((l.Bounds.Left - parentLeft) * c.scale)
	y := round2((l.Bounds.Top - parentTop) * c.scale)
	w := math.Max(1, round2(l.Bounds.Width()*c.scale))
	h := math.Max(1, round2(l.Bounds.Height()*c.scale))
	props := map[string]interface{}{
		"x":         x,
		"y":         y,
		"width":     w,
		"height":    h,
		"scaleMode": "FILL",
	}
	c.applyCommonProps(l, key, props, false)
	n := &htmlconv.Node{
		Type:  "image",
		Key:   key,
		Name:  l.Name,
		Props: props,
	}
	n.SetBox(x, y, w, h)
	c.imgs = append(c.imgs, ImageRequest{
		ID:      l.ID,
		Variant: variant,
		Slug:    key,
		Node:    n,
	})
	return n
}

func (c *converter) convertFillLayer(l *PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	if l.Fill == nil || l.Fill.Type == "none" {
		return nil
	}
	if l.Fill.Type == "pattern" {
		key := c.allocKey(l.Name)
		c.warn(key, "pattern fill layer rasterized")
		return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
	}
	x := round2(-parentLeft * c.scale)
	y := round2(-parentTop * c.scale)
	w := round2(float64(c.doc.Width) * c.scale)
	h := round2(float64(c.doc.Height) * c.scale)
	key := c.allocKey(l.Name)
	props := map[string]interface{}{
		"x":      x,
		"y":      y,
		"width":  w,
		"height": h,
	}
	if l.Fill.Type == "solid" && l.Fill.Color != nil {
		props["fillColor"] = hexRGBA(*l.Fill.Color)
	} else if l.Fill.Type == "gradient" && l.Fill.Gradient != nil {
		if paint, ok := gradientToFigmaPaint(l.Fill.Gradient); ok {
			props["fills"] = []interface{}{paint}
		} else {
			c.warn(key, "reflected gradient fill layer rasterized")
			return c.buildRasterNode(l, key, "raw", parentLeft, parentTop)
		}
	}
	c.applyCommonProps(l, key, props, false)
	n := &htmlconv.Node{
		Type:  "rectangle",
		Key:   key,
		Name:  l.Name,
		Props: props,
	}
	n.SetBox(x, y, w, h)
	return n
}

func (c *converter) wrapMasks(l *PsdLayer, n *htmlconv.Node, parentLeft, parentTop float64) *htmlconv.Node {
	// Raster pixel masks are baked into the PNG by entry.ts.
	needsPixelMask := l.Mask != nil && l.Kind != "pixel" && l.Kind != "smartObject"
	needsVectorMask := l.VectorMask != nil && len(l.VectorMask.Paths) > 0 && l.Kind != "shape"
	if !needsPixelMask && !needsVectorMask {
		return n
	}

	if needsVectorMask {
		allCombine := true
		for _, p := range l.VectorMask.Paths {
			if p.Op != 1 {
				allCombine = false
				break
			}
		}
		if !allCombine {
			c.warn(n.Key, "complex vector mask (subtract/intersect/exclude) rasterized")
			if l.HasPixels {
				return c.buildRasterNode(l, n.Key, "raw", parentLeft, parentTop)
			}
			return n
		}
	}

	ux0 := l.Bounds.Left
	uy0 := l.Bounds.Top
	ux1 := l.Bounds.Right
	uy1 := l.Bounds.Bottom
	if needsPixelMask {
		if l.Mask.Bounds.Left < ux0 {
			ux0 = l.Mask.Bounds.Left
		}
		if l.Mask.Bounds.Top < uy0 {
			uy0 = l.Mask.Bounds.Top
		}
		if l.Mask.Bounds.Right > ux1 {
			ux1 = l.Mask.Bounds.Right
		}
		if l.Mask.Bounds.Bottom > uy1 {
			uy1 = l.Mask.Bounds.Bottom
		}
	}
	fx := round2((ux0 - parentLeft) * c.scale)
	fy := round2((uy0 - parentTop) * c.scale)
	fw := math.Max(1, round2((ux1-ux0)*c.scale))
	fh := math.Max(1, round2((uy1-uy0)*c.scale))

	// Shift wrapped node relative to mask frame.
	nx := round2((l.Bounds.Left - ux0) * c.scale)
	ny := round2((l.Bounds.Top - uy0) * c.scale)
	n.Props["x"] = nx
	n.Props["y"] = ny

	frame := &htmlconv.Node{
		Type:  "frame",
		Key:   c.allocKey("mask-" + l.Name),
		Name:  "Mask / " + l.Name,
		Props: map[string]interface{}{"x": fx, "y": fy, "width": fw, "height": fh},
	}
	frame.SetBox(fx, fy, fw, fh)

	if needsPixelMask {
		mk := c.allocKey(l.Name + "-mask")
		mNode := &htmlconv.Node{
			Type: "image",
			Key:  mk,
			Name: l.Name + " (mask)",
			Props: map[string]interface{}{
				"x":         0.0,
				"y":         0.0,
				"width":     fw,
				"height":    fh,
				"scaleMode": "FILL",
				"isMask":    true,
				"maskType":  "LUMINANCE",
			},
		}
		mNode.SetBox(0, 0, fw, fh)
		c.imgs = append(c.imgs, ImageRequest{ID: l.ID, Variant: "mask", Slug: mk, Node: mNode})
		frame.Children = append(frame.Children, mNode)
	}
	if needsVectorMask {
		vk := c.allocKey(l.Name + "-vmask")
		svgBytes := buildSVGFromPaths(l.VectorMask.Paths, float64(c.doc.Width), float64(c.doc.Height))
		vNode := &htmlconv.Node{
			Type: "svg",
			Key:  vk,
			Name: l.Name + " (vector mask)",
			Props: map[string]interface{}{
				"x":        round2(-ux0 * c.scale),
				"y":        round2(-uy0 * c.scale),
				"width":    round2(float64(c.doc.Width) * c.scale),
				"height":   round2(float64(c.doc.Height) * c.scale),
				"isMask":   true,
				"maskType": "ALPHA",
			},
		}
		vNode.SetBox(round2(-ux0*c.scale), round2(-uy0*c.scale), round2(float64(c.doc.Width)*c.scale), round2(float64(c.doc.Height)*c.scale))
		c.svgs = append(c.svgs, SVGRequest{Slug: vk, Data: svgBytes, Node: vNode})
		frame.Children = append(frame.Children, vNode)
	}

	frame.Children = append(frame.Children, n)
	return frame
}

func (c *converter) applyCommonProps(l *PsdLayer, key string, props map[string]interface{}, isGroup bool) {
	if !l.Visible {
		props["visible"] = false
	}
	if l.Opacity < 1 {
		props["opacity"] = round3(l.Opacity)
	}
	bm := strings.ToLower(strings.TrimSpace(l.BlendMode))
	if bm != "" && bm != "normal" {
		if fm, ok := figmaBlendModes[bm]; ok {
			if fm != "" && (fm != "PASS_THROUGH" || isGroup) {
				props["blendMode"] = fm
			}
		} else {
			props["blendMode"] = "NORMAL"
			c.warn(key, fmt.Sprintf("blendMode %q not supported in Figma, mapped to NORMAL", l.BlendMode))
		}
	}
	c.applyEffects(l, key, props)
}

func hexRGBA(c RGBA) string {
	if c[3] == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c[0], c[1], c[2])
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c[0], c[1], c[2], c[3])
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// Stubs implemented in text.go (item 7), shape.go (item 8), and effects.go (item 8).
func (c *converter) convertText(l *PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	return c.convertRaster(l, "raw", parentLeft, parentTop)
}

func (c *converter) convertShape(l *PsdLayer, parentLeft, parentTop float64) *htmlconv.Node {
	return c.convertRaster(l, "raw", parentLeft, parentTop)
}

func (c *converter) applyEffects(l *PsdLayer, key string, props map[string]interface{}) {}

func gradientToFigmaPaint(g *Gradient) (map[string]interface{}, bool) {
	return nil, false
}

func buildSVGFromPaths(paths []SvgPath, docW, docH float64) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g">`, docW, docH)
	for _, p := range paths {
		fmt.Fprintf(&b, `<path fill-rule="evenodd" d="%s" fill="#000000"/>`, p.D)
	}
	b.WriteString("</svg>")
	return []byte(b.String())
}
