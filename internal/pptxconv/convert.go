package pptxconv

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"path"
	"strings"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

// Options control Convert(pkg, opts).
type Options struct {
	Scale          float64
	Hidden         bool
	Slides         []string
	OutDir         string
	AvailableFonts map[string]bool
	FigmaFonts     map[string][]string
	FontDirs       []string
}

// ImageRequest describes one raster image to write to images/.
type ImageRequest struct {
	Slug    string
	Ext     string
	Data    []byte
	SrcRect SrcRect
	Node    *htmlconv.Node
}

// SVGRequest describes one SVG icon/vector shape to write to icons/.
type SVGRequest struct {
	Slug string
	Data []byte
	Node *htmlconv.Node
}

// ConvertResult holds the converted tree and pending assets.
type ConvertResult struct {
	Result        *htmlconv.Result
	DPI           float64
	PtToPx        float64
	Images        []ImageRequest
	SVGs          []SVGRequest
	EmbeddedFonts []ExtractedFont
	SlideIndices  []int // 1-based slide indices matching Result.FrameRefs
}

type converter struct {
	pkg      *Package
	pres     *Presentation
	theme    *Theme
	opts     Options
	emuPerPx float64
	ptToPx   float64
	dpi      float64
	res      *htmlconv.Result
	fonts    *fontResolver
	imgs     []ImageRequest
	svgs     []SVGRequest
	used     map[string]int
}

// Convert parses a PPTX Package and converts selected slides into a create_tree Result.
func Convert(pkg *Package, opts Options) (*ConvertResult, error) {
	pres, err := pkg.ParsePresentation()
	if err != nil {
		return nil, err
	}

	var theme *Theme
	if len(pres.ThemePaths) > 0 {
		if tData, err := pkg.ReadFile(pres.ThemePaths[0]); err == nil {
			theme, _ = ParseTheme(tData)
		}
	}
	if theme == nil && pkg.Exists("ppt/theme/theme1.xml") {
		if tData, err := pkg.ReadFile("ppt/theme/theme1.xml"); err == nil {
			theme, _ = ParseTheme(tData)
		}
	}
	if theme == nil {
		theme = &Theme{ClrScheme: defaultSchemeColors}
	}

	embedded, fontWarns := ExtractEmbeddedFonts(pkg, pres, opts.OutDir)
	emuPerPx, ptToPx, dpi := ScaleParams(pres.SlideSize.CX, pres.SlideSize.CY, opts.Scale)

	c := &converter{
		pkg:      pkg,
		pres:     pres,
		theme:    theme,
		opts:     opts,
		emuPerPx: emuPerPx,
		ptToPx:   ptToPx,
		dpi:      dpi,
		res:      &htmlconv.Result{},
		fonts:    newFontResolver(theme, opts.AvailableFonts, opts.FigmaFonts, embedded, opts.FontDirs),
		used:     make(map[string]int),
	}

	slideW := math.Max(1, round2(float64(pres.SlideSize.CX)/emuPerPx))
	slideH := math.Max(1, round2(float64(pres.SlideSize.CY)/emuPerPx))

	root := &htmlconv.Node{
		Type: "frame",
		Key:  c.allocKey("root"),
		Name: "PPTX",
		Props: map[string]interface{}{
			"width":        slideW,
			"height":       slideH,
			"clipsContent": false,
			"unwrap":       true,
		},
	}
	root.SetBox(0, 0, slideW, slideH)

	for _, w := range fontWarns {
		c.warn(root.Key, w)
	}

	masters := make(map[string]*SlideData)
	layouts := make(map[string]*SlideData)
	loadPart := func(p string, cache map[string]*SlideData) *SlideData {
		if p == "" {
			return nil
		}
		if sd, ok := cache[p]; ok {
			return sd
		}
		raw, err := pkg.ReadFile(p)
		if err != nil {
			return nil
		}
		rels, _ := pkg.ReadRels(p)
		sd, err := ParseSlideData(raw, p, rels)
		if err != nil {
			return nil
		}
		cache[p] = sd
		return sd
	}

	var slideIndices []int
	curY := 0.0
	for i, spath := range pres.SlidePaths {
		idx := i + 1
		raw, err := pkg.ReadFile(spath)
		if err != nil {
			c.warn(root.Key, fmt.Sprintf("slide %d (%s): %v", idx, spath, err))
			continue
		}
		rels, _ := pkg.ReadRels(spath)
		sd, err := ParseSlideData(raw, spath, rels)
		if err != nil {
			c.warn(root.Key, fmt.Sprintf("slide %d: %v", idx, err))
			continue
		}
		title := sd.Name
		if title == "" {
			title = fmt.Sprintf("Slide %d", idx)
		}
		if !matchSlide(opts.Slides, idx, title) {
			continue
		}
		if !opts.Hidden && !sd.Visible {
			c.warn(root.Key, fmt.Sprintf("hidden slide %d (%s) skipped", idx, title))
			continue
		}

		layout := loadPart(sd.LayoutRel, layouts)
		var master *SlideData
		if layout != nil {
			master = loadPart(layout.MasterRel, masters)
		}
		if master == nil && len(pres.MasterPaths) > 0 {
			master = loadPart(pres.MasterPaths[0], masters)
		}

		clrMap := DefaultClrMap()
		if master != nil && len(master.ClrMap) > 0 {
			for k, v := range master.ClrMap {
				clrMap[k] = v
			}
		}
		if layout != nil && len(layout.ClrMap) > 0 {
			for k, v := range layout.ClrMap {
				clrMap[k] = v
			}
		}
		if len(sd.ClrMap) > 0 {
			for k, v := range sd.ClrMap {
				clrMap[k] = v
			}
		}

		slideNode := c.convertSlide(sd, layout, master, title, curY, slideW, slideH, clrMap)
		root.Children = append(root.Children, slideNode)
		c.res.Frames = append(c.res.Frames, slideNode.Key)
		c.res.FrameRefs = append(c.res.FrameRefs, htmlconv.FrameRef{
			Key:   slideNode.Key,
			Title: title,
			X:     0,
			Y:     curY,
			W:     slideW,
			H:     slideH,
		})
		slideIndices = append(slideIndices, idx)
		curY += slideH + 160
	}

	c.res.Root = root
	c.res.Screen = root.Key
	c.res.Fonts = c.fonts.order
	for _, w := range c.fonts.warnings {
		c.warn(root.Key, w)
	}

	return &ConvertResult{
		Result:        c.res,
		DPI:           c.dpi,
		PtToPx:        c.ptToPx,
		Images:        c.imgs,
		SVGs:          c.svgs,
		EmbeddedFonts: embedded,
		SlideIndices:  slideIndices,
	}, nil
}

func (c *converter) convertSlide(sd, layout, master *SlideData, title string, y, w, h float64, clrMap map[string]string) *htmlconv.Node {
	key := c.allocKey(title)
	props := map[string]interface{}{
		"x":            0.0,
		"y":            round2(y),
		"width":        w,
		"height":       h,
		"clipsContent": true,
		"fillColor":    "#FFFFFF",
	}
	if !sd.Visible {
		props["visible"] = false
	}

	bg := sd.Bg
	if bg == nil && layout != nil {
		bg = layout.Bg
	}
	if bg == nil && master != nil {
		bg = master.Bg
	}
	if bg != nil {
		c.applyFillProps(*bg, clrMap, key, props)
	}

	var children []*htmlconv.Node
	for i := range sd.Elements {
		if ch := c.convertElement(&sd.Elements[i], sd.Rels, clrMap, 1.0, 1.0, 0, 0); ch != nil {
			children = append(children, ch)
		}
	}

	n := &htmlconv.Node{
		Type:     "frame",
		Key:      key,
		Name:     title,
		Props:    props,
		Children: children,
	}
	n.SetBox(0, round2(y), w, h)
	groupSlideContainers(n)
	return n
}

func (c *converter) convertElement(el *Element, rels map[string]Rel, clrMap map[string]string, sx, sy, offX, offY float64) *htmlconv.Node {
	if !c.opts.Hidden && el.Hidden {
		return nil
	}

	x := round2((float64(el.Xfrm.X)*sx + offX) / c.emuPerPx)
	y := round2((float64(el.Xfrm.Y)*sy + offY) / c.emuPerPx)
	w := round2((float64(el.Xfrm.CX) * sx) / c.emuPerPx)
	h := round2((float64(el.Xfrm.CY) * sy) / c.emuPerPx)

	switch el.Kind {
	case "sp", "cxnSp":
		return c.convertShape(el, clrMap, x, y, w, h)
	case "pic":
		return c.convertPicture(el, rels, clrMap, x, y, w, h)
	case "grpSp":
		return c.convertGroup(el, rels, clrMap, x, y, w, h)
	case "table":
		return c.convertTable(el, x, y, w, h, clrMap)
	default:
		key := c.allocKey(el.Name)
		name := el.Name
		if name == "" {
			name = el.Kind
		}
		if el.Warning != "" {
			c.warn(key, el.Warning)
		} else {
			c.warn(key, fmt.Sprintf("unsupported element %q (placeholder created)", el.Kind))
		}
		props := map[string]interface{}{
			"x":      x,
			"y":      y,
			"width":  math.Max(1, w),
			"height": math.Max(1, h),
		}
		if el.Hidden {
			props["visible"] = false
		}
		n := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: props}
		n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		return n
	}
}

func (c *converter) convertGroup(el *Element, rels map[string]Rel, clrMap map[string]string, x, y, w, h float64) *htmlconv.Node {
	key := c.allocKey(el.Name)
	name := el.Name
	if name == "" {
		name = "Group"
	}
	props := map[string]interface{}{
		"x":            x,
		"y":            y,
		"width":        math.Max(1, w),
		"height":       math.Max(1, h),
		"clipsContent": false,
	}
	if el.Hidden {
		props["visible"] = false
	}
	if el.Xfrm.Rot != 0 {
		props["rotation"] = round2(-el.Xfrm.Rot)
	}

	childSX, childSY := 1.0, 1.0
	if el.Xfrm.HasCh && el.Xfrm.ChCX > 0 && el.Xfrm.CX > 0 {
		childSX = float64(el.Xfrm.CX) / float64(el.Xfrm.ChCX)
	}
	if el.Xfrm.HasCh && el.Xfrm.ChCY > 0 && el.Xfrm.CY > 0 {
		childSY = float64(el.Xfrm.CY) / float64(el.Xfrm.ChCY)
	}
	childOffX := -float64(el.Xfrm.ChX) * childSX
	childOffY := -float64(el.Xfrm.ChY) * childSY

	var children []*htmlconv.Node
	for i := range el.Children {
		if ch := c.convertElement(&el.Children[i], rels, clrMap, childSX, childSY, childOffX, childOffY); ch != nil {
			children = append(children, ch)
		}
	}

	n := &htmlconv.Node{
		Type:     "frame",
		Key:      key,
		Name:     name,
		Props:    props,
		Children: children,
	}
	n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
	return n
}

func (c *converter) convertPicture(el *Element, rels map[string]Rel, clrMap map[string]string, x, y, w, h float64) *htmlconv.Node {
	key := c.allocKey(el.Name)
	name := el.Name
	if name == "" {
		name = "Image"
	}

	rel, ok := rels[el.BlipRID]
	if !ok || rel.Target == "" {
		c.warn(key, fmt.Sprintf("missing image relationship %q", el.BlipRID))
		props := map[string]interface{}{"x": x, "y": y, "width": math.Max(1, w), "height": math.Max(1, h)}
		n := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: props}
		n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		return n
	}

	raw, err := c.pkg.ReadFile(rel.Target)
	if err != nil {
		c.warn(key, fmt.Sprintf("read image %s: %v", rel.Target, err))
		props := map[string]interface{}{"x": x, "y": y, "width": math.Max(1, w), "height": math.Max(1, h)}
		n := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: props}
		n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		return n
	}

	ext := strings.ToLower(path.Ext(rel.Target))
	if ext == ".emf" || ext == ".wmf" {
		c.warn(key, fmt.Sprintf("vector metafile %s (%s) is not supported (placeholder created)", ext, rel.Target))
		props := map[string]interface{}{"x": x, "y": y, "width": math.Max(1, w), "height": math.Max(1, h)}
		if el.Hidden {
			props["visible"] = false
		}
		n := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: props}
		n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		return n
	}

	if ext == ".svg" {
		props := map[string]interface{}{"x": x, "y": y, "width": math.Max(1, w), "height": math.Max(1, h)}
		if el.Hidden {
			props["visible"] = false
		}
		n := &htmlconv.Node{Type: "svg", Key: key, Name: name, Props: props}
		n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		c.svgs = append(c.svgs, SVGRequest{Slug: key, Data: raw, Node: n})
		return n
	}

	props := map[string]interface{}{
		"x":         x,
		"y":         y,
		"width":     math.Max(1, w),
		"height":    math.Max(1, h),
		"scaleMode": "FILL",
	}
	if el.Hidden {
		props["visible"] = false
	}
	if el.AlphaMod > 0 && el.AlphaMod < 1 {
		props["opacity"] = round3(el.AlphaMod)
	}
	if el.Xfrm.Rot != 0 {
		props["rotation"] = round2(-el.Xfrm.Rot)
	}
	applyPresetCornerRadii(el.Geom, w, h, props)
	c.applyStrokeProps(el.Stroke, clrMap, key, props)
	c.applyEffects(el.Effects, clrMap, key, props)

	imgData := raw
	outExt := ext
	if outExt == "" {
		outExt = ".png"
	}
	if el.SrcRect.Has && (el.SrcRect.L != 0 || el.SrcRect.T != 0 || el.SrcRect.R != 0 || el.SrcRect.B != 0) {
		if cropped, ok := cropImageBytes(raw, el.SrcRect); ok {
			imgData = cropped
			outExt = ".png"
		} else {
			c.warn(key, "srcRect crop failed; using full image")
		}
	}

	n := &htmlconv.Node{Type: "image", Key: key, Name: name, Props: props}
	n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
	c.imgs = append(c.imgs, ImageRequest{
		Slug: key,
		Ext:  outExt,
		Data: imgData,
		Node: n,
	})
	return n
}

func (c *converter) convertShape(el *Element, clrMap map[string]string, x, y, w, h float64) *htmlconv.Node {
	key := c.allocKey(el.Name)
	name := el.Name
	if name == "" {
		name = "Shape"
	}

	fill := el.Fill
	if fill.Kind == "" && el.StyleRef != nil && el.StyleRef.FillIdx > 0 && el.StyleRef.FillColor != nil {
		fill = Fill{Kind: "solid", Color: el.StyleRef.FillColor}
	}
	stroke := el.Stroke
	if stroke == nil && el.StyleRef != nil && el.StyleRef.LnIdx > 0 && el.StyleRef.LnColor != nil {
		stroke = &Stroke{WidthEMU: 12700, Fill: Fill{Kind: "solid", Color: el.StyleRef.LnColor}}
	}

	hasText := el.Text != nil && hasNonEmptyText(el.Text)
	hasVisibleFill := fill.Kind != "" && fill.Kind != "none"
	hasVisibleStroke := stroke != nil && !stroke.IsNone && stroke.Fill.Kind != "" && stroke.Fill.Kind != "none"

	// Non-primitive preset or custom geometry -> SVG (or frame with SVG + text).
	if el.Geom != nil && (el.Geom.Kind == "cust" || (el.Geom.Kind == "prst" && !isPrimitivePreset(el.Geom.Preset))) {
		fillAttr, strokeAttr := c.svgFillStrokeAttrs(fill, stroke, clrMap)
		var svgBytes []byte
		if el.Geom.Kind == "cust" {
			svgBytes = buildCustGeomSVG(el.Geom, el.Xfrm.CX, el.Xfrm.CY, math.Max(1, w), math.Max(1, h), el.Xfrm.FlipH, el.Xfrm.FlipV, fillAttr, strokeAttr)
		} else {
			var ok bool
			svgBytes, ok = buildPresetSVG(el.Geom, math.Max(1, w), math.Max(1, h), fillAttr, strokeAttr)
			if !ok {
				c.warn(key, fmt.Sprintf("preset geometry %q approximated as rectangle", el.Geom.Preset))
				goto primitivePath
			}
		}

		if !hasText {
			props := map[string]interface{}{
				"x":      x,
				"y":      y,
				"width":  math.Max(1, w),
				"height": math.Max(1, h),
			}
			if el.Hidden {
				props["visible"] = false
			}
			if el.Xfrm.Rot != 0 {
				props["rotation"] = round2(-el.Xfrm.Rot)
			}
			c.applyEffects(el.Effects, clrMap, key, props)
			n := &htmlconv.Node{Type: "svg", Key: key, Name: name, Props: props}
			n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
			c.svgs = append(c.svgs, SVGRequest{Slug: key, Data: svgBytes, Node: n})
			return n
		}

		// Shape has both custom/preset SVG and text -> wrap in frame.
		frameProps := map[string]interface{}{
			"x":            x,
			"y":            y,
			"width":        math.Max(1, w),
			"height":       math.Max(1, h),
			"clipsContent": false,
		}
		if el.Hidden {
			frameProps["visible"] = false
		}
		if el.Xfrm.Rot != 0 {
			frameProps["rotation"] = round2(-el.Xfrm.Rot)
		}
		c.applyEffects(el.Effects, clrMap, key, frameProps)

		svgKey := c.allocKey(name + "-bg")
		svgNode := &htmlconv.Node{
			Type:  "svg",
			Key:   svgKey,
			Name:  name + " (shape)",
			Props: map[string]interface{}{"x": 0.0, "y": 0.0, "width": math.Max(1, w), "height": math.Max(1, h)},
		}
		svgNode.SetBox(0, 0, math.Max(1, w), math.Max(1, h))
		c.svgs = append(c.svgs, SVGRequest{Slug: svgKey, Data: svgBytes, Node: svgNode})

		txtNode := c.buildTextNode(el.Text, key+"-txt", name+" (text)", 0, 0, math.Max(1, w), math.Max(1, h), clrMap, el.StyleRef)
		var children []*htmlconv.Node
		children = append(children, svgNode)
		if txtNode != nil {
			children = append(children, txtNode)
		}
		frame := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: frameProps, Children: children}
		frame.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		return frame
	}

primitivePath:
	// Pure text box without visible fill or stroke -> standalone text node.
	if hasText && !hasVisibleFill && !hasVisibleStroke && len(el.Effects) == 0 {
		txtNode := c.buildTextNode(el.Text, key, name, x, y, math.Max(1, w), math.Max(1, h), clrMap, el.StyleRef)
		if txtNode != nil {
			if el.Hidden {
				txtNode.Props["visible"] = false
			}
			if el.Xfrm.Rot != 0 {
				rot := round2(-el.Xfrm.Rot)
				if prev, ok := txtNode.Props["rotation"].(float64); ok {
					rot = round2(prev + rot)
				}
				txtNode.Props["rotation"] = rot
			}
			return txtNode
		}
	}

	// Shape with text -> frame containing text.
	if hasText {
		props := map[string]interface{}{
			"x":            x,
			"y":            y,
			"width":        math.Max(1, w),
			"height":       math.Max(1, h),
			"clipsContent": false,
		}
		if el.Hidden {
			props["visible"] = false
		}
		if el.Xfrm.Rot != 0 {
			props["rotation"] = round2(-el.Xfrm.Rot)
		}
		applyPresetCornerRadii(el.Geom, w, h, props)
		c.applyFillProps(fill, clrMap, key, props)
		c.applyStrokeProps(stroke, clrMap, key, props)
		c.applyEffects(el.Effects, clrMap, key, props)

		txtNode := c.buildTextNode(el.Text, key+"-txt", "Text", 0, 0, math.Max(1, w), math.Max(1, h), clrMap, el.StyleRef)
		var children []*htmlconv.Node
		if txtNode != nil {
			children = append(children, txtNode)
		}
		frame := &htmlconv.Node{Type: "frame", Key: key, Name: name, Props: props, Children: children}
		frame.SetBox(x, y, math.Max(1, w), math.Max(1, h))
		return frame
	}

	// Plain primitive shape without text.
	typ := "rectangle"
	if el.Geom != nil && el.Geom.Preset == "ellipse" {
		typ = "ellipse"
	}
	if el.Kind == "cxnSp" || (el.Geom != nil && (el.Geom.Preset == "line" || el.Geom.Preset == "straightConnector1")) {
		if h == 0 {
			h = 1
		}
		if w == 0 {
			w = 1
		}
	}
	props := map[string]interface{}{
		"x":      x,
		"y":      y,
		"width":  math.Max(1, w),
		"height": math.Max(1, h),
	}
	if el.Hidden {
		props["visible"] = false
	}
	if el.Xfrm.Rot != 0 {
		props["rotation"] = round2(-el.Xfrm.Rot)
	}
	applyPresetCornerRadii(el.Geom, w, h, props)
	c.applyFillProps(fill, clrMap, key, props)
	c.applyStrokeProps(stroke, clrMap, key, props)
	c.applyEffects(el.Effects, clrMap, key, props)

	n := &htmlconv.Node{Type: typ, Key: key, Name: name, Props: props}
	n.SetBox(x, y, math.Max(1, w), math.Max(1, h))
	return n
}

func cropImageBytes(raw []byte, sr SrcRect) ([]byte, bool) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, false
	}
	x0 := b.Min.X + int(math.Round(sr.L*float64(w)))
	y0 := b.Min.Y + int(math.Round(sr.T*float64(h)))
	x1 := b.Max.X - int(math.Round(sr.R*float64(w)))
	y1 := b.Max.Y - int(math.Round(sr.B*float64(h)))
	cropRect := image.Rect(x0, y0, x1, y1).Intersect(b)
	if cropRect.Empty() {
		return nil, false
	}
	dst := image.NewNRGBA(image.Rect(0, 0, cropRect.Dx(), cropRect.Dy()))
	draw.Draw(dst, dst.Bounds(), img, cropRect.Min, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func (c *converter) allocKey(name string) string {
	base := slug(name, "node")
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

func matchSlide(filter []string, idx int, title string) bool {
	if len(filter) == 0 {
		return true
	}
	idxStr := fmt.Sprintf("%d", idx)
	low := strings.ToLower(title)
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

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
