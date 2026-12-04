package htmlconv

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

// Node is one create_tree node. Props hold the typed properties as create_tree takes them;
// the lower-case fields are conversion state and are not written out.
type Node struct {
	Type     string
	Key      string
	Name     string
	Props    map[string]interface{}
	Children []*Node

	x, y, w, h float64 // the box in page coordinates
	item       map[string]string
	abs        bool // out of the parent's flow (absolute, fixed, transformed)
	z          int  // paint order among absolute siblings: <0 below the flow
	hugW, hugH bool // its content gives its size on that axis
	fillW      bool // would stretch across its parent's content on that axis
	fillH      bool
	text       *textInfo
	image      *ImageRef
	icon       *Icon
	spacer     bool
	warns      []string
}

// SetBox sets the node's layout box in page coordinates (used by converters such as psdconv).
func (n *Node) SetBox(x, y, w, h float64) {
	n.x, n.y, n.w, n.h = x, y, w, h
}

type textInfo struct {
	lines    int
	wraps    bool    // needs its width: several lines, or a box wider than the text
	fixedH   float64 // > 0: the box is taller than the text
	fromEl   bool    // sized by the element that held it
	alignRow bool
}

// MarshalJSON writes type, key and name first, the properties in key order, children last.
func (n *Node) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	write := func(k string, v interface{}) error {
		if buf.Len() > 1 {
			buf.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		vb, err := json.Marshal(v)
		if err != nil {
			return err
		}
		buf.Write(vb)
		return nil
	}
	write("type", n.Type)
	if n.Key != "" {
		write("key", n.Key)
	}
	if n.Name != "" {
		write("name", n.Name)
	}
	keys := make([]string, 0, len(n.Props))
	for k := range n.Props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := write(k, n.Props[k]); err != nil {
			return nil, err
		}
	}
	if len(n.Children) > 0 {
		if err := write("children", n.Children); err != nil {
			return nil, err
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Warning points at a node whose result may differ from the page.
type Warning struct {
	Key     string `json:"key,omitempty"`
	Message string `json:"message"`
}

// FontUse is one family + style the tree uses.
type FontUse struct {
	Family string `json:"family"`
	Style  string `json:"style"`
	Weight int    `json:"weight"`
	Italic bool   `json:"italic,omitempty"`
	// Web is true for a font the page loaded (@font-face), false for one installed in the system.
	Web bool `json:"web"`
	Doc int  `json:"-"`
	// Filled in by assets.go.
	Files  []string `json:"files,omitempty"`
	Status string   `json:"status,omitempty"`
	Note   string   `json:"note,omitempty"`
	// Figma is the check against the fonts Figma has: "yes", "no", or "" when not checked
	// (no plugin connected).
	Figma string `json:"figma,omitempty"`
}

// Icon is one distinct SVG; nodes refer to it by Path.
type Icon struct {
	Hash   string
	Markup string
	Path   string
	Nodes  []*Node
}

// ImageRef is one image source; assets.go fetches it and writes Path.
type ImageRef struct {
	Src   string
	Doc   int
	Path  string
	Nodes []*Node
}

// Result is a converted page.
type Result struct {
	Root     *Node
	Warnings []Warning
	Fonts    []*FontUse
	Icons    []*Icon
	Images   []*ImageRef
	Frames   []string // board mode: the slides converted
	// FrameRefs are the board's frames with their rectangles on the HTML page — ConvertFile
	// screenshots each into frames/ and the references are placed from them.
	FrameRefs []FrameRef
	// Screen is the key of the frame to check and screenshot (the tree root, or the layout
	// frame when a Components frame wraps it); ComponentsKey is that frame's key.
	Screen        string
	ComponentsKey string
	// Filled in by BuildComponents.
	Components []ComponentInfo
	Skipped    []SkippedGroup
	curved     []curvedEntry
}

// FrameRef is one frame of a board: its node key, title and rectangle on the HTML page.
// File is the frame's reference screenshot, filled in by ConvertFile.
type FrameRef struct {
	Key   string  `json:"key"`
	Title string  `json:"title"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	File  string  `json:"file,omitempty"`
}

// Options control a conversion.
type Options struct {
	// Name of the root frame (the page title when empty).
	Name string
	// Frames picks iframes (slides) by 1-based index or a part of the title; empty → all.
	Frames []string
	// Available is the set of FontKey(family, style) values Figma has; nil → not checked.
	// fontOf uses it to trade a platform family Figma does not know ("Manrope ExtraLight")
	// for the family it does ("Manrope").
	Available map[string]bool
	// FontDirs overrides the directories searched for TTF/OTF files when resolving <textPath>.
	FontDirs []string
	// DeferCurvedText skips ResolveCurvedText inside Convert (ConvertFile runs it after writing fonts/).
	DeferCurvedText bool
}

type converter struct {
	res    *Result
	keys   map[string]int
	faces  map[int]map[string]bool // doc → lower-case font families (loaded or @font-face)
	fonts  map[string]*FontUse
	icons  map[string]*Icon
	images map[string]*ImageRef
	doc    int
	avail  map[string]bool // FontKey set of the fonts Figma has; nil → not checked
	// Icon components of the swap properties (BuildComponents), by icon file.
	iconComps    map[string]*Node
	iconCompList []*Node
}

const tol = 2.0

// Convert turns the collected document into a create_tree tree. A page whose content is
// iframes (a board of slides) becomes one frame per iframe.
func Convert(doc *Doc, opts Options) *Result {
	c := &converter{res: &Result{}, keys: map[string]int{}, faces: map[int]map[string]bool{},
		fonts: map[string]*FontUse{}, icons: map[string]*Icon{}, images: map[string]*ImageRef{}, avail: opts.Available}
	forEachDoc(doc, func(d *Doc) {
		set := map[string]bool{}
		for _, f := range d.Fonts {
			set[strings.ToLower(f.Family)] = true
		}
		for _, f := range d.Families {
			set[strings.ToLower(f)] = true
		}
		c.faces[d.Index] = set
	})

	var slides []*Box
	forEachBox(doc.Root, func(b *Box) {
		if b.T == "iframe" && b.Inner != nil {
			slides = append(slides, b)
		}
	})
	name := opts.Name
	if name == "" {
		name = doc.Title
	}
	if name == "" {
		name = "Page"
	}
	if len(slides) > 0 && onlyFrames(doc.Root) {
		c.res.Root = c.board(name, slides, opts.Frames)
		c.warn(c.res.Root, fmt.Sprintf("a board: only the %d iframes are built, one frame each; the page around them (titles, captions) is left out", len(slides)))
	} else {
		c.res.Root = c.page(doc, name)
	}
	c.size(c.res.Root, nil)
	c.finish(c.res.Root)
	for _, k := range sortedKeys(c.fonts) {
		c.res.Fonts = append(c.res.Fonts, c.fonts[k])
	}
	if !opts.DeferCurvedText && len(c.res.curved) > 0 {
		c.res.ResolveCurvedText(opts.FontDirs, "")
	}
	return c.res
}

// onlyFrames reports whether the page is a board: besides its iframes it holds only headings
// and wrappers (no images, icons or long texts of its own).
func onlyFrames(root *Box) bool {
	ok := true
	frames, area := 0, 0.0
	var visit func(b *Box)
	visit = func(b *Box) {
		switch b.T {
		case "iframe":
			frames++
			area += b.W * b.H
			return
		case "img", "svg":
			ok = false
		case "text":
			if len([]rune(b.Text)) > 120 {
				ok = false
			}
		}
		for _, k := range b.Kids {
			visit(k)
		}
	}
	visit(root)
	// One iframe makes a board only when it is most of the page (a slide in a viewer), not an
	// embed in an ordinary page.
	return ok && (frames >= 2 || root.W*root.H > 0 && area >= 0.7*root.W*root.H)
}

func hasWarning(n *Node, msg string) bool {
	for _, w := range n.warns {
		if w == msg {
			return true
		}
	}
	return false
}

func (c *converter) page(doc *Doc, name string) *Node {
	c.doc = doc.Index
	root := c.convert(doc.Root, true)
	if root == nil {
		root = &Node{Type: "frame", Props: map[string]interface{}{}, w: doc.Root.W, h: doc.Root.H}
	}
	return c.makeRoot(root, doc.Root, name)
}

func (c *converter) board(name string, slides []*Box, pick []string) *Node {
	root := &Node{Type: "autoLayout", Name: name, Key: c.key("board"), hugW: true, hugH: true,
		Props: map[string]interface{}{"layoutMode": "VERTICAL", "itemSpacing": 160.0, "fillColor": "none"}}
	for i, s := range slides {
		if !picked(pick, i+1, s.Title) {
			continue
		}
		title := s.Title
		if title == "" {
			title = fmt.Sprintf("Frame %d", i+1)
		}
		c.doc = s.Inner.Index
		n := c.convert(s.Inner.Root, true)
		if n == nil {
			continue
		}
		n.w, n.h = s.W, s.H
		n = c.makeRoot(n, s.Inner.Root, title)
		n.w, n.h = s.W, s.H
		n.hugW, n.hugH = false, false
		n.Props["clipsContent"] = true
		root.Children = append(root.Children, n)
		c.res.Frames = append(c.res.Frames, title)
		c.res.FrameRefs = append(c.res.FrameRefs, FrameRef{Key: n.Key, Title: title, X: s.X, Y: s.Y, W: s.W, H: s.H})
	}
	for i, k := range root.Children {
		root.w = math.Max(root.w, k.w)
		root.h += k.h
		if i > 0 {
			root.h += 160
		}
	}
	return root
}

func picked(pick []string, index int, title string) bool {
	if len(pick) == 0 {
		return true
	}
	for _, p := range pick {
		p = strings.TrimSpace(p)
		if p == fmt.Sprint(index) || (p != "" && strings.Contains(strings.ToLower(title), strings.ToLower(p))) {
			return true
		}
	}
	return false
}

// makeRoot gives a document's root frame its name, the page background and a fixed width.
func (c *converter) makeRoot(n *Node, b *Box, name string) *Node {
	if n.Type == "text" || n.Type == "svg" || n.Type == "image" || n.Type == "rectangle" {
		inner := n
		n = &Node{Type: "frame", Key: c.key("frame"), Props: map[string]interface{}{}, Children: []*Node{inner}, x: b.X, y: b.Y, w: b.W, h: b.H}
	}
	// A root that only wraps one frame of its own size gives way to it.
	if len(n.Children) == 1 && (n.Type == "autoLayout" || n.Type == "frame") {
		k := n.Children[0]
		if (k.Type == "autoLayout" || k.Type == "frame") && !k.abs && near(k.x, n.x) && near(k.y, n.y) && near(k.w, n.w) && near(k.h, n.h) && !drawn(n) {
			k.warns = append(k.warns, n.warns...)
			n = k
		}
	}
	n.Name = name
	n.x, n.y = 0, 0
	if bg, ok := parseColor(b.PageBg); ok {
		_, fills := n.Props["fills"]
		_, color := n.Props["fillColor"]
		if !fills && !color {
			n.Props["fillColor"] = bg.hex()
		}
	}
	n.hugW = false
	n.abs = false
	n.fillW, n.fillH = false, false
	delete(n.Props, "layoutSizingHorizontal")
	delete(n.Props, "layoutSizingVertical")
	if n.w < b.W {
		n.w = b.W
	}
	if n.h < b.H-tol {
		n.h = b.H
		n.hugH = false
	}
	return n
}

// drawn: the node paints something of its own.
func drawn(n *Node) bool {
	for _, k := range []string{"fillColor", "fills", "strokeColor", "strokes", "effects", "opacity"} {
		if _, ok := n.Props[k]; ok {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ── Boxes → nodes ────────────────────────────────────────────────────────────

func (c *converter) convert(b *Box, root bool) *Node {
	switch b.T {
	case "text":
		return c.textNode(b, nil)
	case "svg":
		return c.svgNode(b)
	case "img":
		return c.imageNode(b)
	case "iframe":
		return c.iframeNode(b)
	case "pseudo":
		if b.Text != "" {
			n := c.textNode(b, b)
			if n != nil {
				n.item = b.S
				c.applyItem(n, b.S)
			}
			return n
		}
		return c.element(b, root)
	}
	return c.element(b, root)
}

func (c *converter) element(b *Box, root bool) *Node {
	s := b.S
	if s == nil {
		s = map[string]string{}
	}
	// Kids: display:contents boxes are spliced in, pseudo boxes get the host's origin.
	var boxes []*Box
	var splice func(list []*Box)
	splice = func(list []*Box) {
		for _, k := range list {
			if k.T == "el" && k.S["display"] == "contents" {
				splice(k.Kids)
				continue
			}
			if k.T == "pseudo" {
				k.X += b.X
				k.Y += b.Y
			}
			boxes = append(boxes, k)
		}
	}
	splice(b.Kids)
	var kids []*Node
	for _, k := range boxes {
		if n := c.convert(k, false); n != nil {
			kids = append(kids, n)
		}
	}

	n := &Node{Type: "frame", Name: nameOf(b), Props: map[string]interface{}{}, x: b.X, y: b.Y, w: b.W, h: b.H, item: s}
	visual := c.visuals(n, b)
	pad := [4]float64{px(s["paddingTop"]) + borderW(s, "Top"), px(s["paddingRight"]) + borderW(s, "Right"),
		px(s["paddingBottom"]) + borderW(s, "Bottom"), px(s["paddingLeft"]) + borderW(s, "Left")}
	padded := pad != [4]float64{}

	// Background images: a leaf becomes the image, a container gets the image behind its content.
	if ref := c.backgroundImage(b); ref != nil {
		if len(kids) == 0 && !root {
			n.Type = "image"
			n.Props["scaleMode"] = scaleMode(s["backgroundSize"])
			n.Props["filePath"] = ref.Path
			n.image = ref
			ref.Nodes = append(ref.Nodes, n)
			delete(n.Props, "clipsContent")
			c.rotate(n, b)
			c.applyItem(n, s)
			return n
		}
		img := &Node{Type: "image", Name: "Background", Key: c.key("background"), Props: map[string]interface{}{
			"scaleMode": scaleMode(s["backgroundSize"]), "filePath": ref.Path}, x: b.X, y: b.Y, w: b.W, h: b.H, abs: true, z: -1}
		if r, ok := n.Props["cornerRadius"]; ok {
			img.Props["cornerRadius"] = r
		}
		img.image = ref
		ref.Nodes = append(ref.Nodes, img)
		kids = append([]*Node{img}, kids...)
		visual = true
	}

	if !root && !visual && !padded {
		switch {
		case len(kids) == 0:
			return nil
		case len(kids) == 1 && kids[0].Type == "text" && kids[0].text != nil && !kids[0].text.fromEl && !kids[0].abs:
			// An element that only holds text is the text, sized like the element.
			t := kids[0]
			c.textFromElement(t, b)
			if t.Name == "" || t.Name == "Text" {
				t.Name = nameOf(b)
			}
			if base := keyBase(b); base != "frame" {
				t.Key = c.key(base)
			}
			t.item = s
			c.applyItem(t, s)
			return t
		case len(kids) == 1 && near(kids[0].x, b.X) && near(kids[0].y, b.Y) && near(kids[0].w, b.W) && near(kids[0].h, b.H) && !kids[0].abs:
			// A wrapper of exactly its child adds nothing.
			k := kids[0]
			if k.item == nil || len(k.item) == 0 {
				k.item = s
			} else {
				for _, p := range []string{"flexGrow", "alignSelf", "position"} {
					if v, ok := s[p]; ok {
						k.item[p] = v
					}
				}
			}
			c.applyItem(k, k.item)
			return k
		}
	}

	if len(kids) == 0 {
		// A drawn leaf: a rectangle (frames are for content).
		n.Type = "rectangle"
		delete(n.Props, "clipsContent")
		c.rotate(n, b)
		c.applyItem(n, s)
		return n
	}

	n.Key = c.key(keyBase(b))
	n.Children = kids
	c.layout(n, b, pad)
	if onlyGraphics(n) {
		c.rotate(n, b)
	}
	c.applyItem(n, s)
	return n
}

func onlyGraphics(n *Node) bool {
	switch n.Type {
	case "svg", "image", "rectangle", "ellipse":
		return true
	case "text":
		return false
	}
	for _, ch := range n.Children {
		if !onlyGraphics(ch) {
			return false
		}
	}
	return true
}

// applyItem reads how a box sits in its parent: out of flow, growing, its paint order.
func (c *converter) applyItem(n *Node, s map[string]string) {
	if n.Key == "" {
		base := "node"
		switch n.Type {
		case "text":
			base = "text"
		case "svg":
			base = "icon"
		case "image":
			base = "image"
		case "rectangle":
			base = "shape"
		}
		n.Key = c.key(base)
	}
	if s == nil {
		return
	}
	switch s["position"] {
	case "absolute", "fixed":
		n.abs = true
	}
	if deg, other := rotationOf(s["transform"]); deg != 0 || other {
		n.abs = true
		// Warn when the node was not actually rotated (no untransformed size, or non-graphic subtree).
		if _, rotated := n.Props["rotation"]; !rotated && deg != 0 {
			msg := fmt.Sprintf("rotated %g° on the page — built upright at its on-screen bounds", round2(deg))
			if !hasWarning(n, msg) {
				c.warn(n, msg)
			}
		}
	}
	if z := s["zIndex"]; z != "" && strings.HasPrefix(z, "-") {
		n.z = -1
	}
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1 }

func borderW(s map[string]string, side string) float64 {
	if s["border"+side+"Style"] == "" || s["border"+side+"Style"] == "none" || s["border"+side+"Style"] == "hidden" {
		return 0
	}
	return px(s["border"+side+"Width"])
}

// visuals writes fills, strokes, radius, effects, opacity and clipping; reports whether the box
// draws anything of its own.
func (c *converter) visuals(n *Node, b *Box) bool {
	s := b.S
	visual := false
	var fills []interface{}
	if bg, ok := parseColor(s["backgroundColor"]); ok && bg.A > 0 {
		fills = append(fills, bg.hex())
	} else if !ok && s["backgroundColor"] != "" {
		c.warn(n, fmt.Sprintf("background color %q is not rgb()/hex — skipped", s["backgroundColor"]))
	}
	paints, _, unsupported, gradWarns := parseBackgroundImage(s["backgroundImage"], b.W, b.H)
	// CSS lists layers top first, Figma bottom first; the color is below them all.
	for i := len(paints) - 1; i >= 0; i-- {
		fills = append(fills, paints[i])
	}
	for _, u := range unsupported {
		c.warn(n, "background "+truncate(u, 60)+" is not converted")
	}
	for _, gw := range gradWarns {
		c.warn(n, gw)
	}
	if len(fills) == 1 {
		if hexStr, ok := fills[0].(string); ok {
			n.Props["fillColor"] = hexStr
		} else {
			n.Props["fills"] = fills
		}
		visual = true
	} else if len(fills) > 1 {
		n.Props["fills"] = fills
		visual = true
	}

	// Borders: one stroke inside the box; sides with their own weights when they differ.
	type side struct {
		w     float64
		color string
		style string
	}
	var sides [4]side
	for i, name := range []string{"Top", "Right", "Bottom", "Left"} {
		w := borderW(s, name)
		col, _ := parseColor(s["border"+name+"Color"])
		if col.A == 0 {
			w = 0
		}
		sides[i] = side{w, col.hex(), s["border"+name+"Style"]}
	}
	var drawn []side
	for _, sd := range sides {
		if sd.w > 0 {
			drawn = append(drawn, sd)
		}
	}
	if len(drawn) > 0 {
		visual = true
		n.Props["strokeColor"] = drawn[0].color
		n.Props["strokeAlign"] = "INSIDE"
		same := len(drawn) == 4
		for _, sd := range drawn {
			if sd.w != drawn[0].w {
				same = false
			}
			if sd.color != drawn[0].color {
				c.warn(n, "borders of different colors — all drawn in "+drawn[0].color)
				break
			}
		}
		if same {
			n.Props["strokeWeight"] = drawn[0].w
		} else {
			for i, name := range []string{"Top", "Right", "Bottom", "Left"} {
				n.Props["stroke"+name+"Weight"] = sides[i].w
			}
		}
		switch drawn[0].style {
		case "dashed":
			n.Props["dashPattern"] = []float64{drawn[0].w * 3, drawn[0].w * 2}
		case "dotted":
			n.Props["dashPattern"] = []float64{drawn[0].w, drawn[0].w}
		}
	}

	// Radius: percentages of the box, clamped to half its shorter side.
	limit := math.Min(b.W, b.H) / 2
	var radii [4]float64
	for i, corner := range []string{"TopLeft", "TopRight", "BottomRight", "BottomLeft"} {
		v := s["border"+corner+"Radius"]
		r := 0.0
		if strings.HasSuffix(v, "%") {
			p := px(strings.TrimSuffix(strings.Fields(v)[0], "%"))
			r = p / 100 * math.Min(b.W, b.H)
		} else if v != "" {
			r = px(strings.Fields(v)[0])
		}
		radii[i] = round2(math.Min(r, limit))
	}
	if radii != [4]float64{} {
		if radii[0] == radii[1] && radii[1] == radii[2] && radii[2] == radii[3] {
			n.Props["cornerRadius"] = radii[0]
		} else {
			n.Props["cornerRadius"] = []float64{radii[0], radii[1], radii[2], radii[3]}
		}
	}

	var effects []interface{}
	effects = append(effects, parseShadows(s["boxShadow"])...)
	if r := blurOf(s["filter"]); r > 0 {
		effects = append(effects, map[string]interface{}{"type": "LAYER_BLUR", "radius": r})
	}
	if r := blurOf(s["backdropFilter"]); r > 0 {
		effects = append(effects, map[string]interface{}{"type": "BACKGROUND_BLUR", "radius": r})
	}
	if len(effects) > 0 {
		n.Props["effects"] = effects
		visual = true
	}
	if s["filter"] != "" && blurOf(s["filter"]) == 0 {
		c.warn(n, "filter "+truncate(s["filter"], 40)+" is not converted")
	}
	if s["mixBlendMode"] != "" {
		c.warn(n, "mix-blend-mode "+s["mixBlendMode"]+" is not converted")
	}
	if o := s["opacity"]; o != "" {
		if v := px(o); v < 1 {
			n.Props["opacity"] = round4(v)
			visual = true
		}
	}
	clip := false
	for _, k := range []string{"overflowX", "overflowY"} {
		if v := s[k]; v == "hidden" || v == "clip" || v == "auto" || v == "scroll" {
			clip = true
		}
	}
	n.Props["clipsContent"] = clip
	if clip && radii != [4]float64{} {
		visual = true
	}
	return visual
}

func (c *converter) backgroundImage(b *Box) *ImageRef {
	_, urls, _, _ := parseBackgroundImage(b.S["backgroundImage"], b.W, b.H)
	if len(urls) == 0 {
		return nil
	}
	return c.imageRef(urls[0])
}

func scaleMode(size string) string {
	switch {
	case strings.Contains(size, "contain"):
		return "FIT"
	case size == "" || size == "auto" || strings.Contains(size, "auto"):
		return "CROP"
	}
	return "FILL"
}

func (c *converter) imageRef(src string) *ImageRef {
	if r, ok := c.images[src]; ok {
		return r
	}
	r := &ImageRef{Src: src, Doc: c.doc, Path: "images/" + shortHash(src) + ".png"}
	c.images[src] = r
	c.res.Images = append(c.res.Images, r)
	return r
}

func (c *converter) svgNode(b *Box) *Node {
	h := shortHash(b.SVG)
	ic, ok := c.icons[h]
	if !ok {
		ic = &Icon{Hash: h, Markup: b.SVG, Path: "icons/" + slug(iconName(b), "icon") + "-" + h + ".svg"}
		c.icons[h] = ic
		c.res.Icons = append(c.res.Icons, ic)
	}
	name := b.Label
	if name == "" {
		name = "Icon"
	}
	n := &Node{Type: "svg", Name: name, Props: map[string]interface{}{"filePath": ic.Path, "width": round2(b.W), "height": round2(b.H)},
		x: b.X, y: b.Y, w: b.W, h: b.H, item: b.S, icon: ic}
	ic.Nodes = append(ic.Nodes, n)
	if o := px(b.S["opacity"]); b.S["opacity"] != "" && o < 1 {
		n.Props["opacity"] = round4(o)
	}
	c.rotate(n, b)
	c.applyItem(n, b.S)
	if len(b.TextPaths) > 0 {
		c.res.curved = append(c.res.curved, curvedEntry{node: n, textPaths: b.TextPaths})
	}
	return n
}

func iconName(b *Box) string {
	if b.Label != "" {
		return b.Label
	}
	if b.Cls != "" {
		return strings.Fields(b.Cls)[0]
	}
	return "icon"
}

func (c *converter) imageNode(b *Box) *Node {
	ref := c.imageRef(b.Src)
	name := b.Label
	if name == "" {
		name = "Image"
	}
	n := &Node{Type: "image", Name: name, Props: map[string]interface{}{"filePath": ref.Path, "width": round2(b.W), "height": round2(b.H)},
		x: b.X, y: b.Y, w: b.W, h: b.H, item: b.S, image: ref}
	switch b.S["objectFit"] {
	case "contain", "scale-down":
		n.Props["scaleMode"] = "FIT"
	default:
		n.Props["scaleMode"] = "FILL"
	}
	ref.Nodes = append(ref.Nodes, n)
	c.visuals(n, b)
	delete(n.Props, "clipsContent")
	delete(n.Props, "fillColor")
	delete(n.Props, "fills")
	c.rotate(n, b)
	c.applyItem(n, b.S)
	if len(b.TextPaths) > 0 {
		c.res.curved = append(c.res.curved, curvedEntry{node: n, textPaths: b.TextPaths})
	}
	return n
}

// iframeNode: a nested document inside a page, as a frame at the iframe's place.
func (c *converter) iframeNode(b *Box) *Node {
	saved := c.doc
	c.doc = b.Inner.Index
	ox, oy := b.X+borderW(b.S, "Left")+px(b.S["paddingLeft"]), b.Y+borderW(b.S, "Top")+px(b.S["paddingTop"])
	shiftBoxes(b.Inner.Root, ox, oy)
	n := c.convert(b.Inner.Root, true)
	c.doc = saved
	if n == nil {
		return nil
	}
	title := b.Title
	if title == "" {
		title = "Frame"
	}
	n = c.makeRoot(n, b.Inner.Root, title)
	n.x, n.y, n.w, n.h = b.X, b.Y, b.W, b.H
	n.Props["clipsContent"] = true
	n.hugW, n.hugH = false, false
	c.applyItem(n, b.S)
	return n
}

func shiftBoxes(b *Box, dx, dy float64) {
	b.X += dx
	b.Y += dy
	for _, k := range b.Kids {
		if k.T == "pseudo" {
			continue // relative to the host until converted
		}
		shiftBoxes(k, dx, dy)
	}
}

// rotate turns a rotated box into Figma's rotation around its top-left corner, sized as it was
// before the transform.
func (c *converter) rotate(n *Node, b *Box) {
	deg, other := rotationOf(b.S["transform"])
	if other {
		c.warn(n, "transform "+truncate(b.S["transform"], 50)+" (scale/skew) is drawn at its on-screen bounds")
	}
	if deg == 0 || b.OW == 0 {
		return
	}
	w, h := b.OW, b.OH
	cx, cy := b.X+b.W/2, b.Y+b.H/2
	r := -deg * math.Pi / 180 // Figma turns counter-clockwise
	n.Props["rotation"] = round2(-deg)
	n.Props["width"], n.Props["height"] = w, h
	n.hugW, n.hugH = false, false
	// Figma places the unrotated top-left corner; the center stays where the browser drew it.
	n.x = cx - (math.Cos(r)*w/2 + math.Sin(r)*h/2)
	n.y = cy - (-math.Sin(r)*w/2 + math.Cos(r)*h/2)
	n.w, n.h = w, h
}

// ── Text ─────────────────────────────────────────────────────────────────────

func (c *converter) textNode(b *Box, pseudo *Box) *Node {
	if strings.TrimSpace(b.Text) == "" || len(b.Runs) == 0 {
		return nil
	}
	n := &Node{Type: "text", Name: textName(b.Text), Props: map[string]interface{}{"text": b.Text},
		x: b.X, y: b.Y, w: b.W, h: b.H, text: &textInfo{lines: b.Lines}}
	if b.Lines > 0 {
		n.Props["lines"] = b.Lines
	}
	// The base style is the longest run's; the others become ranges.
	base := b.Runs[0]
	for _, r := range b.Runs {
		if r.End-r.Start > base.End-base.Start {
			base = r
		}
	}
	baseProps := c.runProps(n, base)
	for k, v := range baseProps {
		n.Props[k] = v
	}
	var ranges []interface{}
	for _, r := range b.Runs {
		if r == base {
			continue
		}
		rp := c.runProps(n, r)
		diff := map[string]interface{}{}
		for k, v := range rp {
			if fmt.Sprint(baseProps[k]) != fmt.Sprint(v) {
				diff[k] = v
			}
		}
		for k := range baseProps {
			if _, ok := rp[k]; !ok {
				switch k {
				case "textDecoration":
					diff[k] = "NONE"
				case "textCase":
					diff[k] = "ORIGINAL"
				}
			}
		}
		delete(diff, "lineHeight")
		if len(diff) == 0 {
			continue
		}
		if diff["fontStyle"] != nil && diff["fontFamily"] == nil {
			diff["fontFamily"] = rp["fontFamily"]
		}
		diff["start"], diff["end"] = r.Start, r.End
		ranges = append(ranges, diff)
	}
	if len(ranges) > 0 {
		n.Props["ranges"] = mergeRanges(ranges)
	}
	s := b.S
	switch s["textAlign"] {
	case "center", "-webkit-center":
		n.Props["textAlignHorizontal"] = "CENTER"
	case "right", "end", "-webkit-right":
		n.Props["textAlignHorizontal"] = "RIGHT"
	case "justify":
		n.Props["textAlignHorizontal"] = "JUSTIFIED"
	}
	// The line box, not the glyphs' box: what the layout around it measured.
	if lh := px(s["lineHeight"]); lh > 0 && b.Lines > 0 && !b.Field {
		cy := b.Y + b.H/2
		n.h = lh * float64(b.Lines)
		n.y = cy - n.h/2
	}
	n.text.wraps = b.Lines > 1
	if b.Field {
		n.text.wraps = true
	}
	if pseudo == nil {
		c.applyItem(n, nil)
	}
	return n
}

// textFromElement sizes a text by the element that holds it: its width when the element is
// wider than the text (a fixed width or alignment depends on it), its height when it is taller.
func (c *converter) textFromElement(t *Node, b *Box) {
	textW, textH := t.w, t.h
	t.text.fromEl = true
	t.x, t.w = b.X, b.W
	if math.Abs(b.W-textW) > tol {
		t.text.wraps = true
	}
	if math.Abs(b.H-textH) > tol {
		t.text.fixedH = b.H
	}
	t.y, t.h = b.Y, b.H
}

// runProps: the typed text properties of a run.
func (c *converter) runProps(n *Node, r *Run) map[string]interface{} {
	s := r.S
	p := map[string]interface{}{}
	family, style, fu := c.fontOf(r)
	p["fontFamily"] = family
	p["fontStyle"] = style
	_ = fu
	if fs := px(s["fontSize"]); fs > 0 {
		p["fontSize"] = round2(fs)
	}
	if lh := px(s["lineHeight"]); lh > 0 {
		p["lineHeight"] = round2(lh)
	}
	if ls := s["letterSpacing"]; ls != "" && ls != "normal" {
		if v := px(ls); v != 0 {
			p["letterSpacing"] = round2(v)
		}
	}
	if col, ok := parseColor(s["color"]); ok {
		p["fillColor"] = col.hex()
	}
	switch s["textTransform"] {
	case "uppercase":
		p["textCase"] = "UPPER"
	case "lowercase":
		p["textCase"] = "LOWER"
	case "capitalize":
		p["textCase"] = "TITLE"
	}
	switch {
	case strings.Contains(s["textDecorationLine"], "line-through"):
		p["textDecoration"] = "STRIKETHROUGH"
	case strings.Contains(s["textDecorationLine"], "underline"):
		p["textDecoration"] = "UNDERLINE"
	}
	return p
}

// fontOf picks the family and style Figma should use for a run: a web font by its CSS family
// and weight, a system font by what the browser actually drew it with.
func (c *converter) fontOf(r *Run) (string, string, *FontUse) {
	s := r.S
	weight := weightOf(s["fontWeight"])
	italic := s["fontStyle"] == "italic" || s["fontStyle"] == "oblique"
	var family, style string
	web := false
	faces := c.faces[c.doc]
	if r.Custom || r.Font == "" {
		for _, f := range cssFamilies(s["fontFamily"]) {
			if faces[strings.ToLower(f)] {
				family, web = f, true
				break
			}
		}
		// A custom font whose @font-face rules could not be read (a cross-origin
		// fonts.googleapis.com link): the family is the first CSS family the platform
		// family's name starts with, the style comes from the CSS weight — the variable
		// file's platform name ("Manrope ExtraLight" at weight 400) lies about both.
		if family == "" && r.Custom && r.Font != "" {
			for _, f := range cssFamilies(s["fontFamily"]) {
				if strings.HasPrefix(squashName(r.Font), squashName(f)) {
					family, web = f, true
					break
				}
			}
		}
	}
	if family != "" {
		style = styleName(weight, italic)
	} else if r.Font != "" {
		family, style = platformStyle(r.Font, r.PostScript)
		if italic && !strings.Contains(style, "Italic") && !strings.Contains(style, "Oblique") {
			if style == "Regular" {
				style = "Italic"
			} else {
				style += " Italic"
			}
		}
	} else {
		fams := cssFamilies(s["fontFamily"])
		family = "Inter"
		if len(fams) > 0 {
			family = fams[0]
		}
		style = styleName(weight, italic)
	}
	// A platform family Figma does not list, ending in style words ("Manrope ExtraLight"): the
	// family without them may be the one Figma has. A web family is the page's own name
	// ("Archivo Black") — it stays, and the summary offers its TTF.
	if family != "" && !web && c.avail != nil && !c.avail[FontKey(family, style)] {
		if fam := stripStyleWords(family, style, c.avail); fam != "" {
			family = fam
		}
	}
	key := family + "|" + style
	fu, ok := c.fonts[key]
	if !ok {
		fu = &FontUse{Family: family, Style: style, Weight: weight, Italic: italic, Web: web, Doc: c.doc}
		c.fonts[key] = fu
	}
	return family, style, fu
}

// mergeRanges joins neighbouring ranges with the same styling.
func mergeRanges(ranges []interface{}) []interface{} {
	sort.SliceStable(ranges, func(i, j int) bool {
		return ranges[i].(map[string]interface{})["start"].(int) < ranges[j].(map[string]interface{})["start"].(int)
	})
	var out []interface{}
	same := func(a, b map[string]interface{}) bool {
		for k, v := range a {
			if k == "start" || k == "end" {
				continue
			}
			if fmt.Sprint(b[k]) != fmt.Sprint(v) {
				return false
			}
		}
		return len(a) == len(b)
	}
	for _, r := range ranges {
		m := r.(map[string]interface{})
		if len(out) > 0 {
			prev := out[len(out)-1].(map[string]interface{})
			if prev["end"].(int) == m["start"].(int) && same(prev, m) {
				prev["end"] = m["end"]
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// ── Names and keys ───────────────────────────────────────────────────────────

var tagNames = map[string]string{
	"body": "Page", "header": "Header", "footer": "Footer", "nav": "Nav", "main": "Main", "section": "Section",
	"article": "Article", "aside": "Aside", "ul": "List", "ol": "List", "li": "Item", "a": "Link", "button": "Button",
	"form": "Form", "input": "Input", "textarea": "Textarea", "select": "Select", "label": "Label", "table": "Table",
	"tr": "Row", "td": "Cell", "th": "Header cell", "p": "Paragraph", "h1": "Heading", "h2": "Heading", "h3": "Heading",
	"h4": "Heading", "h5": "Heading", "h6": "Heading", "figure": "Figure", "img": "Image", "span": "Span", "div": "Frame", "i": "Icon", "b": "Bold", "strong": "Strong",
	"em": "Emphasis", "small": "Small", "hr": "Divider", "picture": "Picture", "video": "Video",
}

var wordSplit = regexp.MustCompile(`[-_]+`)

// nameOf names a box by meaning: its label, id, first class, then its tag.
func nameOf(b *Box) string {
	if b.Label != "" {
		return truncate(b.Label, 40)
	}
	if b.ID != "" && !strings.HasPrefix(b.ID, "__") {
		return humanize(b.ID)
	}
	if b.Cls != "" {
		for _, cls := range strings.Fields(b.Cls) {
			if !generatedClass(cls) {
				return humanize(cls)
			}
		}
	}
	if b.T == "pseudo" {
		return "::" + b.Which
	}
	if n, ok := tagNames[b.Tag]; ok {
		return n
	}
	if b.Tag != "" {
		return humanize(b.Tag)
	}
	return "Frame"
}

// generatedClass: a class made by a tool (sc-abc123, css-1x2y3z, …), not a name.
func generatedClass(cls string) bool {
	if strings.HasPrefix(cls, "sc-") || strings.HasPrefix(cls, "css-") || strings.HasPrefix(cls, "jsx-") {
		return true
	}
	digits := 0
	for _, r := range cls {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	return len(cls) >= 6 && digits*3 >= len(cls)
}

func humanize(s string) string {
	words := strings.Fields(wordSplit.ReplaceAllString(s, " "))
	if len(words) == 0 {
		return s
	}
	out := strings.Join(words, " ")
	r := []rune(out)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	return string(r)
}

func textName(t string) string {
	t = strings.Join(strings.Fields(t), " ")
	return truncate(t, 40)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func keyBase(b *Box) string {
	if b.ID != "" && !strings.HasPrefix(b.ID, "__") {
		return slug(b.ID, "frame")
	}
	for _, cls := range strings.Fields(b.Cls) {
		if !generatedClass(cls) {
			return slug(cls, "frame")
		}
	}
	if b.Tag != "" && b.Tag != "div" && b.Tag != "span" {
		return slug(b.Tag, "frame")
	}
	return "frame"
}

// slug: lower-case ASCII letters, digits and dashes.
func slug(s, fallback string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimSuffix(b.String(), "-")
	if out == "" {
		return fallback
	}
	if len(out) > 32 {
		out = strings.TrimSuffix(out[:32], "-")
	}
	return out
}

// key returns a unique key from a base: "card", "card-2", …
func (c *converter) key(base string) string {
	c.keys[base]++
	if c.keys[base] == 1 {
		return base
	}
	k := fmt.Sprintf("%s-%d", base, c.keys[base])
	for c.keys[k] > 0 {
		c.keys[base]++
		k = fmt.Sprintf("%s-%d", base, c.keys[base])
	}
	c.keys[k] = 1
	return k
}

func shortHash(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:4])
}

func (c *converter) warn(n *Node, msg string) { n.warns = append(n.warns, msg) }

func firstText(n *Node) string {
	for _, k := range n.Children {
		if k.Type == "text" {
			return k.Name
		}
		if t := firstText(k); t != "" {
			return t
		}
	}
	return ""
}

// contentName names a frame that holds no text: after an only picture or icon, or "Bars" for a
// chart column of same-width rectangles.
func contentName(n *Node) string {
	var flow []*Node
	for _, k := range n.Children {
		if !k.abs && !k.spacer {
			flow = append(flow, k)
		}
	}
	if len(flow) == 1 {
		switch flow[0].Type {
		case "image", "svg":
			return flow[0].Name
		}
		return ""
	}
	if len(flow) >= 3 {
		bars := true
		for _, k := range flow {
			if k.Type != "rectangle" || math.Abs(k.w-flow[0].w) > tol {
				bars = false
				break
			}
		}
		if bars {
			return "Bars"
		}
	}
	return ""
}

// finish gives every node a key and collects the warnings of the nodes that made it into the tree.
func (c *converter) finish(n *Node) {
	if n.Key == "" {
		c.applyItem(n, nil)
	}
	// A frame with no name of its own is named after what is inside: the first text, an only
	// picture, a row of bars.
	if (n.Name == "Frame" || n.Name == "Span" || n.Name == "Group") && (n.Type == "autoLayout" || n.Type == "frame") {
		if t := firstText(n); t != "" {
			n.Name = truncate(t, 30)
		} else if name := contentName(n); name != "" {
			n.Name = name
		}
	}
	// Not clipping is only worth saying when something sticks out.
	if clip, ok := n.Props["clipsContent"].(bool); ok && !clip {
		out := false
		for _, k := range n.Children {
			if k.x < n.x-0.5 || k.y < n.y-0.5 || k.x+k.w > n.x+n.w+0.5 || k.y+k.h > n.y+n.h+0.5 {
				out = true
			}
		}
		if !out {
			delete(n.Props, "clipsContent")
		}
	}
	for _, w := range n.warns {
		c.res.Warnings = append(c.res.Warnings, Warning{Key: n.Key, Message: w})
	}
	for _, k := range n.Children {
		c.finish(k)
	}
}

// utf16Len is the length JavaScript (and Figma) gives a string.
func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// ── Sizing ───────────────────────────────────────────────────────────────────

// size writes width/height and layoutSizing top-down, once every node knows whether it hugs its
// content and whether it would stretch across its parent: FILL only inside an auto-layout parent
// that does not hug on that axis, HUG where the content gives the size, FIXED otherwise.
func (c *converter) size(n *Node, parent *Node) {
	auto := func(p *Node) bool { return p != nil && p.Type == "autoLayout" }
	inFlow := parent != nil && auto(parent) && !n.abs
	pw, ph := false, false
	if parent != nil {
		pw, ph = parent.hugW, parent.hugH
	}
	sizingW, sizingH := "FIXED", "FIXED"
	switch {
	case n.spacer:
		// set by the layout
		sizingW, sizingH = "", ""
	case n.Type == "text":
		sizingH = "HUG"
		sizingW = "HUG"
		if n.text.wraps {
			sizingW = "FIXED"
			if inFlow && n.fillW && !pw {
				sizingW = "FILL"
			}
		}
		if n.text.fixedH > 0 {
			sizingH = "FIXED"
		}
	case n.Type == "autoLayout":
		// Hugging a child that stretches across would keep the child from stretching: the
		// frame takes its size instead, so the child can fill it.
		for _, k := range n.Children {
			if k.abs {
				continue
			}
			if k.fillW {
				n.hugW = false
			}
			if k.fillH {
				n.hugH = false
			}
		}
		if n.hugW {
			sizingW = "HUG"
		}
		if n.hugH {
			sizingH = "HUG"
		}
		if inFlow && n.fillW && !pw {
			sizingW = "FILL"
		}
		if inFlow && n.fillH && !ph {
			sizingH = "FILL"
		}
	default:
		if inFlow && n.fillW && !pw && n.Type != "svg" && n.Type != "image" {
			sizingW = "FILL"
		}
		if inFlow && n.fillH && !ph && n.Type != "svg" && n.Type != "image" {
			sizingH = "FILL"
		}
	}
	// A hugging parent cannot be filled: the child keeps its own size.
	if n.Type == "autoLayout" {
		if sizingW != "HUG" {
			n.hugW = false
		}
		if sizingH != "HUG" {
			n.hugH = false
		}
	}
	switch sizingW {
	case "FIXED":
		n.Props["width"] = round2(n.w)
	case "FILL":
		n.Props["layoutSizingHorizontal"] = "FILL"
		delete(n.Props, "width")
	case "HUG":
		delete(n.Props, "width")
	}
	switch sizingH {
	case "FIXED":
		if n.Type == "text" {
			n.Props["height"] = round2(n.text.fixedH)
		} else {
			n.Props["height"] = round2(n.h)
		}
	case "FILL":
		n.Props["layoutSizingVertical"] = "FILL"
		delete(n.Props, "height")
	case "HUG":
		delete(n.Props, "height")
	}
	if n.Type == "text" && sizingW == "HUG" {
		// A single line hugs; a fixed height alone would make it wrap at the default width.
		if sizingH == "FIXED" {
			n.Props["width"] = round2(n.w)
		}
	}
	// Placement: absolute children and children of frames without auto-layout carry x/y.
	if parent != nil && (!auto(parent) || n.abs) {
		n.Props["x"] = round2(n.x - parent.x)
		n.Props["y"] = round2(n.y - parent.y)
		if auto(parent) {
			n.Props["layoutPositioning"] = "ABSOLUTE"
			delete(n.Props, "layoutSizingHorizontal")
			delete(n.Props, "layoutSizingVertical")
			if _, ok := n.Props["width"]; !ok && n.Type != "text" && sizingW != "HUG" {
				n.Props["width"] = round2(n.w)
			}
			if _, ok := n.Props["height"]; !ok && n.Type != "text" && sizingH != "HUG" {
				n.Props["height"] = round2(n.h)
			}
		}
	}
	for _, k := range n.Children {
		c.size(k, n)
	}
}
