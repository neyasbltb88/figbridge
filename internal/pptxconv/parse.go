package pptxconv

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Transform represents a:xfrm (position, size, rotation, flips, group child box).
type Transform struct {
	X, Y   int64
	CX, CY int64
	ChX    int64
	ChY    int64
	ChCX   int64
	ChCY   int64
	HasCh  bool
	Rot    float64 // degrees
	FlipH  bool
	FlipV  bool
}

// SrcRect represents a:srcRect crop percentages (0..100000 in 1/1000th percent).
type SrcRect struct {
	L, T, R, B float64 // normalized 0..1
	Has        bool
}

// GradientStop is one stop in a:gradFill.
type GradientStop struct {
	Pos   float64 // 0..1
	Color *ColorSpec
}

// Gradient represents a:gradFill.
type Gradient struct {
	Kind  string // "linear" | "radial"
	Angle float64
	Stops []GradientStop
}

// Fill represents a shape/background/table fill.
type Fill struct {
	Kind     string // "" (inherit/unspecified), "none", "solid", "gradient", "blip", "pattern"
	Color    *ColorSpec
	Gradient *Gradient
	BlipRID  string
	SrcRect  SrcRect
	AlphaMod float64 // 0..1 (1 = opaque)
}

// Stroke represents a:ln.
type Stroke struct {
	WidthEMU int64
	Fill     Fill
	Dash     string // solid, dash, dot, sysDash, etc.
	IsNone   bool
}

// Effect represents one item inside a:effectLst.
type Effect struct {
	Kind    string // "outerShdw", "innerShdw", "glow", "blur", "reflection", "softEdge"
	BlurRad int64
	Dist    int64
	Dir     float64 // degrees
	Rad     int64
	Color   *ColorSpec
}

// PathCmd represents a drawing command inside a:custGeom/a:pathLst/a:path.
type PathCmd struct {
	Op  string // "M", "L", "C", "Q", "A", "Z"
	Pts [][2]float64
	// For arcTo: wR, hR, stAng, swAng
	WR, HR, StAng, SwAng float64
}

// CustomPath represents one a:path inside a:custGeom.
type CustomPath struct {
	W, H int64
	Cmds []PathCmd
}

// ShapeGeom represents a:prstGeom or a:custGeom.
type ShapeGeom struct {
	Kind     string // "prst" | "cust"
	Preset   string
	Guides   map[string]float64
	Paths    []CustomPath
}

// TextRun represents one a:r or a:br or a:fld inside a:p.
type TextRun struct {
	Text      string
	IsBreak   bool
	SizePt    float64 // >0 when specified
	Bold      *bool
	Italic    *bool
	Underline string // "sng", "dbl", "none", etc.
	Strike    string // "sngStrike", "dblStrike", "none"
	Cap       string // "all", "small", "none"
	Spacing   float64 // spc in 1/100 pt
	HasSpc    bool
	LatinFont string
	EAFont    string
	Fill      Fill
}

// TextParagraph represents one a:p inside p:txBody.
type TextParagraph struct {
	Align     string  // "l", "ctr", "r", "just"
	Level     int
	LineSpc   float64 // >0: percent (e.g. 1.2) or negative: points (e.g. -14)
	SpcBefPt  float64
	SpcAftPt  float64
	Bullet    string // char or "auto"
	BulletNum int    // startAt for buAutoNum
	BuNone    bool
	Runs      []TextRun
	DefRPr    *TextRun
}

// TextBody represents p:txBody.
type TextBody struct {
	Anchor      string // "t", "ctr", "b"
	Wrap        string // "square", "none"
	Vert        string // "horz", "vert", "vert270", "eaVert", "wordArtVert"
	LIns, TIns  int64
	RIns, BIns  int64
	HasLIns     bool
	HasTIns     bool
	HasRIns     bool
	HasBIns     bool
	Paragraphs  []TextParagraph
	LstStyle    map[int]*TextParagraph // level -> default paragraph/run props
}

// TableCell represents a:tc.
type TableCell struct {
	Text     *TextBody
	Fill     Fill
	LnL      *Stroke
	LnR      *Stroke
	LnT      *Stroke
	LnB      *Stroke
	GridSpan int
	RowSpan  int
	HMerge   bool
	VMerge   bool
	Anchor   string
	MarL     int64
	MarR     int64
	MarT     int64
	MarB     int64
}

// TableRow represents a:tr.
type TableRow struct {
	HeightEMU int64
	Cells     []TableCell
}

// TableData represents a:tbl.
type TableData struct {
	ColWidths []int64
	Rows      []TableRow
}

// Element represents any drawable item in p:spTree.
type Element struct {
	Kind     string // "sp", "cxnSp", "pic", "grpSp", "table", "chart", "smartArt", "ole", "unknown"
	ID       string
	Name     string
	Hidden   bool
	PHType   string // placeholder type: title, ctrTitle, subTitle, body, etc.
	PHIdx    string
	Xfrm     Transform
	Geom     *ShapeGeom
	Fill     Fill
	Stroke   *Stroke
	Effects  []Effect
	StyleRef *ShapeStyleRef
	Text     *TextBody
	BlipRID  string
	SrcRect  SrcRect
	AlphaMod float64
	Children []Element
	Table    *TableData
	Warning  string
}

// ShapeStyleRef stores p:style references (fillRef, lnRef, fontRef).
type ShapeStyleRef struct {
	FillIdx   int
	FillColor *ColorSpec
	LnIdx     int
	LnColor   *ColorSpec
	FontColor *ColorSpec
}

// SlideData holds parsed slide, layout, or master content.
type SlideData struct {
	Path      string
	Name      string
	Visible   bool
	LayoutRel string
	MasterRel string
	ClrMap    map[string]string
	Bg        *Fill
	Elements  []Element
	Rels      map[string]Rel
}

// ParseSlideData parses a slide, slideLayout, or slideMaster XML.
func ParseSlideData(data []byte, partPath string, rels map[string]Rel) (*SlideData, error) {
	sd := &SlideData{
		Path:    partPath,
		Visible: true,
		Rels:    rels,
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", partPath, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "sld":
			if attrVal(se.Attr, "show") == "0" {
				sd.Visible = false
			}
		case "cSld":
			if n := attrVal(se.Attr, "name"); n != "" {
				sd.Name = n
			}
		case "clrMap":
			sd.ClrMap = parseClrMapAttrs(se.Attr)
		case "clrMapOvr":
			m, err := parseClrMapOvr(dec)
			if err == nil && len(m) > 0 {
				sd.ClrMap = m
			}
		case "bg":
			bg, err := parseBg(dec)
			if err == nil && bg != nil {
				sd.Bg = bg
			}
		case "spTree":
			elems, err := parseSpTree(dec)
			if err != nil {
				return nil, fmt.Errorf("parse spTree in %s: %w", partPath, err)
			}
			sd.Elements = elems
		}
	}

	for _, rel := range rels {
		if strings.HasSuffix(rel.Type, "/slideLayout") {
			sd.LayoutRel = rel.Target
		} else if strings.HasSuffix(rel.Type, "/slideMaster") {
			sd.MasterRel = rel.Target
		}
	}
	return sd, nil
}

func parseClrMapAttrs(attrs []xml.Attr) map[string]string {
	m := make(map[string]string)
	for _, a := range attrs {
		if a.Name.Local != "" && a.Value != "" {
			m[a.Name.Local] = a.Value
		}
	}
	return m
}

func parseClrMapOvr(dec *xml.Decoder) (map[string]string, error) {
	var m map[string]string
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return m, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "overrideClrMapping" {
				m = parseClrMapAttrs(t.Attr)
			}
		case xml.EndElement:
			depth--
		}
	}
	return m, nil
}

func parseBg(dec *xml.Decoder) (*Fill, error) {
	var fill *Fill
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return fill, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "bgPr":
				f, err := parseBgPr(dec)
				if err == nil && f.Kind != "" {
					fill = &f
				}
				depth--
			case "bgRef":
				c, err := parseColorContainer(dec)
				if err == nil && c != nil {
					fill = &Fill{Kind: "solid", Color: c}
				}
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	return fill, nil
}

func parseBgPr(dec *xml.Decoder) (Fill, error) {
	var f Fill
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return f, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if parsed, handled, err := tryParseFillElement(dec, t); handled {
				depth--
				if err == nil {
					f = parsed
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return f, nil
}

func parseSpTree(dec *xml.Decoder) ([]Element, error) {
	var elems []Element
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return elems, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "sp":
				el, err := parseShapeElem(dec, "sp")
				depth--
				if err == nil {
					elems = append(elems, el)
				}
			case "cxnSp":
				el, err := parseShapeElem(dec, "cxnSp")
				depth--
				if err == nil {
					elems = append(elems, el)
				}
			case "pic":
				el, err := parsePicElem(dec)
				depth--
				if err == nil {
					elems = append(elems, el)
				}
			case "grpSp":
				el, err := parseGroupElem(dec)
				depth--
				if err == nil {
					elems = append(elems, el)
				}
			case "graphicFrame":
				el, err := parseGraphicFrameElem(dec)
				depth--
				if err == nil {
					elems = append(elems, el)
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return elems, nil
}

func parseCNvPrAttrs(attrs []xml.Attr, el *Element) {
	el.ID = attrVal(attrs, "id")
	el.Name = attrVal(attrs, "name")
	if attrVal(attrs, "hidden") == "1" || attrVal(attrs, "hidden") == "true" {
		el.Hidden = true
	}
}

func parseShapeElem(dec *xml.Decoder, kind string) (Element, error) {
	el := Element{Kind: kind, AlphaMod: 1}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return el, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "cNvPr":
				parseCNvPrAttrs(t.Attr, &el)
			case "ph":
				el.PHType = attrVal(t.Attr, "type")
				el.PHIdx = attrVal(t.Attr, "idx")
			case "spPr":
				parseSpPr(dec, &el)
				depth--
			case "style":
				el.StyleRef = parseShapeStyle(dec)
				depth--
			case "txBody":
				el.Text = parseTxBody(dec)
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	return el, nil
}

func parsePicElem(dec *xml.Decoder) (Element, error) {
	el := Element{Kind: "pic", AlphaMod: 1}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return el, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "cNvPr":
				parseCNvPrAttrs(t.Attr, &el)
			case "blipFill":
				f := parseBlipFill(dec)
				el.BlipRID = f.BlipRID
				el.SrcRect = f.SrcRect
				el.AlphaMod = f.AlphaMod
				depth--
			case "spPr":
				parseSpPr(dec, &el)
				depth--
			case "style":
				el.StyleRef = parseShapeStyle(dec)
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	return el, nil
}

func parseGroupElem(dec *xml.Decoder) (Element, error) {
	el := Element{Kind: "grpSp", AlphaMod: 1}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return el, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "cNvPr":
				parseCNvPrAttrs(t.Attr, &el)
			case "grpSpPr":
				parseSpPr(dec, &el)
				depth--
			case "sp":
				ch, err := parseShapeElem(dec, "sp")
				depth--
				if err == nil {
					el.Children = append(el.Children, ch)
				}
			case "cxnSp":
				ch, err := parseShapeElem(dec, "cxnSp")
				depth--
				if err == nil {
					el.Children = append(el.Children, ch)
				}
			case "pic":
				ch, err := parsePicElem(dec)
				depth--
				if err == nil {
					el.Children = append(el.Children, ch)
				}
			case "grpSp":
				ch, err := parseGroupElem(dec)
				depth--
				if err == nil {
					el.Children = append(el.Children, ch)
				}
			case "graphicFrame":
				ch, err := parseGraphicFrameElem(dec)
				depth--
				if err == nil {
					el.Children = append(el.Children, ch)
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return el, nil
}

func parseGraphicFrameElem(dec *xml.Decoder) (Element, error) {
	el := Element{Kind: "unknown", AlphaMod: 1}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return el, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "cNvPr":
				parseCNvPrAttrs(t.Attr, &el)
			case "xfrm":
				el.Xfrm = parseXfrm(dec, t.Attr)
				depth--
			case "tbl":
				el.Kind = "table"
				el.Table = parseTable(dec)
				depth--
			case "chart":
				if el.Kind == "unknown" {
					el.Kind = "chart"
					el.Warning = "chart graphicFrame is not supported (placeholder created)"
				}
			case "relIds":
				if strings.Contains(t.Name.Space, "diagram") && el.Kind == "unknown" {
					el.Kind = "smartArt"
					el.Warning = "SmartArt diagram is not supported (placeholder created)"
				}
			case "oleObj":
				if el.Kind == "unknown" {
					el.Kind = "ole"
					el.Warning = "OLE object is not supported (placeholder created)"
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return el, nil
}

func parseSpPr(dec *xml.Decoder, el *Element) {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "xfrm":
				el.Xfrm = parseXfrm(dec, t.Attr)
				depth--
			case "prstGeom":
				el.Geom = parsePrstGeom(dec, t.Attr)
				depth--
			case "custGeom":
				el.Geom = parseCustGeom(dec)
				depth--
			case "ln":
				el.Stroke = parseLn(dec, t.Attr)
				depth--
			case "effectLst":
				el.Effects = parseEffectLst(dec)
				depth--
			default:
				if f, handled, err := tryParseFillElement(dec, t); handled {
					depth--
					if err == nil {
						el.Fill = f
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}

func parseXfrm(dec *xml.Decoder, attrs []xml.Attr) Transform {
	var tr Transform
	if r := attrVal(attrs, "rot"); r != "" {
		if v, err := strconv.ParseFloat(r, 64); err == nil {
			tr.Rot = v / 60000.0
		}
	}
	tr.FlipH = attrVal(attrs, "flipH") == "1" || attrVal(attrs, "flipH") == "true"
	tr.FlipV = attrVal(attrs, "flipV") == "1" || attrVal(attrs, "flipV") == "true"

	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return tr
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "off":
				tr.X = parseInt64Attr(t.Attr, "x")
				tr.Y = parseInt64Attr(t.Attr, "y")
			case "ext":
				tr.CX = parseInt64Attr(t.Attr, "cx")
				tr.CY = parseInt64Attr(t.Attr, "cy")
			case "chOff":
				tr.HasCh = true
				tr.ChX = parseInt64Attr(t.Attr, "x")
				tr.ChY = parseInt64Attr(t.Attr, "y")
			case "chExt":
				tr.HasCh = true
				tr.ChCX = parseInt64Attr(t.Attr, "cx")
				tr.ChCY = parseInt64Attr(t.Attr, "cy")
			}
		case xml.EndElement:
			depth--
		}
	}
	return tr
}

func parsePrstGeom(dec *xml.Decoder, attrs []xml.Attr) *ShapeGeom {
	g := &ShapeGeom{
		Kind:   "prst",
		Preset: attrVal(attrs, "prst"),
		Guides: make(map[string]float64),
	}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return g
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "gd" {
				name := attrVal(t.Attr, "name")
				fmla := attrVal(t.Attr, "fmla")
				if strings.HasPrefix(fmla, "val ") {
					if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(fmla, "val ")), 64); err == nil {
						g.Guides[name] = v
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return g
}

func parseCustGeom(dec *xml.Decoder) *ShapeGeom {
	g := &ShapeGeom{Kind: "cust"}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return g
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "path" {
				p := parseCustomPath(dec, t.Attr)
				depth--
				g.Paths = append(g.Paths, p)
			}
		case xml.EndElement:
			depth--
		}
	}
	return g
}

func parseCustomPath(dec *xml.Decoder, attrs []xml.Attr) CustomPath {
	p := CustomPath{
		W: parseInt64Attr(attrs, "w"),
		H: parseInt64Attr(attrs, "h"),
	}
	var curCmd *PathCmd
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return p
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "moveTo":
				curCmd = &PathCmd{Op: "M"}
			case "lnTo":
				curCmd = &PathCmd{Op: "L"}
			case "cubicBezTo":
				curCmd = &PathCmd{Op: "C"}
			case "quadBezTo":
				curCmd = &PathCmd{Op: "Q"}
			case "arcTo":
				wR := parseFloatAttr(t.Attr, "wR")
				hR := parseFloatAttr(t.Attr, "hR")
				stAng := parseFloatAttr(t.Attr, "stAng") / 60000.0
				swAng := parseFloatAttr(t.Attr, "swAng") / 60000.0
				p.Cmds = append(p.Cmds, PathCmd{Op: "A", WR: wR, HR: hR, StAng: stAng, SwAng: swAng})
			case "close":
				p.Cmds = append(p.Cmds, PathCmd{Op: "Z"})
			case "pt":
				if curCmd != nil {
					x := parseFloatAttr(t.Attr, "x")
					y := parseFloatAttr(t.Attr, "y")
					curCmd.Pts = append(curCmd.Pts, [2]float64{x, y})
				}
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "moveTo", "lnTo", "cubicBezTo", "quadBezTo":
				if curCmd != nil {
					p.Cmds = append(p.Cmds, *curCmd)
					curCmd = nil
				}
			}
		}
	}
	return p
}

func tryParseFillElement(dec *xml.Decoder, start xml.StartElement) (Fill, bool, error) {
	switch start.Name.Local {
	case "noFill":
		skipElement(dec)
		return Fill{Kind: "none"}, true, nil
	case "solidFill":
		c, err := parseColorContainer(dec)
		return Fill{Kind: "solid", Color: c}, true, err
	case "gradFill":
		g, err := parseGradFill(dec)
		return Fill{Kind: "gradient", Gradient: g}, true, err
	case "blipFill":
		f := parseBlipFill(dec)
		return f, true, nil
	case "pattFill":
		c, _ := parseColorContainer(dec)
		return Fill{Kind: "pattern", Color: c}, true, nil
	}
	return Fill{}, false, nil
}

func parseColorContainer(dec *xml.Decoder) (*ColorSpec, error) {
	var spec *ColorSpec
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return spec, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "srgbClr", "schemeClr", "prstClr", "sysClr":
				s := parseSingleColor(dec, t)
				depth--
				if spec == nil {
					spec = s
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return spec, nil
}

func parseSingleColor(dec *xml.Decoder, start xml.StartElement) *ColorSpec {
	kind := strings.TrimSuffix(start.Name.Local, "Clr")
	val := attrVal(start.Attr, "val")
	if kind == "sys" {
		if lc := attrVal(start.Attr, "lastClr"); lc != "" {
			val = lc
		}
	}
	spec := &ColorSpec{Kind: kind, Val: val}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return spec
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "alpha", "lumMod", "lumOff", "tint", "shade":
				if v, err := strconv.ParseFloat(attrVal(t.Attr, "val"), 64); err == nil {
					spec.Mods = append(spec.Mods, ColorMod{Name: t.Name.Local, Val: v / 100000.0})
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return spec
}

func parseGradFill(dec *xml.Decoder) (*Gradient, error) {
	g := &Gradient{Kind: "linear"}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return g, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "gs":
				pos := parseFloatAttr(t.Attr, "pos") / 100000.0
				c, _ := parseColorContainer(dec)
				depth--
				g.Stops = append(g.Stops, GradientStop{Pos: pos, Color: c})
			case "lin":
				g.Kind = "linear"
				g.Angle = parseFloatAttr(t.Attr, "ang") / 60000.0
			case "path":
				if p := attrVal(t.Attr, "path"); p == "circle" || p == "rect" || p == "shape" {
					g.Kind = "radial"
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return g, nil
}

func parseBlipFill(dec *xml.Decoder) Fill {
	f := Fill{Kind: "blip", AlphaMod: 1}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return f
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "blip":
				for _, a := range t.Attr {
					if a.Name.Local == "embed" || a.Name.Local == "link" {
						f.BlipRID = a.Value
						break
					}
				}
			case "alphaModFix":
				if amt := attrVal(t.Attr, "amt"); amt != "" {
					if v, err := strconv.ParseFloat(amt, 64); err == nil {
						f.AlphaMod = clamp01(v / 100000.0)
					}
				}
			case "srcRect":
				f.SrcRect = SrcRect{
					L:   parseFloatAttr(t.Attr, "l") / 100000.0,
					T:   parseFloatAttr(t.Attr, "t") / 100000.0,
					R:   parseFloatAttr(t.Attr, "r") / 100000.0,
					B:   parseFloatAttr(t.Attr, "b") / 100000.0,
					Has: true,
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return f
}

func parseLn(dec *xml.Decoder, attrs []xml.Attr) *Stroke {
	s := &Stroke{
		WidthEMU: parseInt64Attr(attrs, "w"),
	}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return s
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "prstDash":
				s.Dash = attrVal(t.Attr, "val")
			default:
				if f, handled, err := tryParseFillElement(dec, t); handled {
					depth--
					if err == nil {
						s.Fill = f
						if f.Kind == "none" {
							s.IsNone = true
						}
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return s
}

func parseEffectLst(dec *xml.Decoder) []Effect {
	var out []Effect
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "outerShdw", "innerShdw":
				c, _ := parseColorContainer(dec)
				depth--
				out = append(out, Effect{
					Kind:    t.Name.Local,
					BlurRad: parseInt64Attr(t.Attr, "blurRad"),
					Dist:    parseInt64Attr(t.Attr, "dist"),
					Dir:     parseFloatAttr(t.Attr, "dir") / 60000.0,
					Color:   c,
				})
			case "glow":
				c, _ := parseColorContainer(dec)
				depth--
				out = append(out, Effect{
					Kind:  "glow",
					Rad:   parseInt64Attr(t.Attr, "rad"),
					Color: c,
				})
			case "blur":
				skipElement(dec)
				depth--
				out = append(out, Effect{
					Kind: "blur",
					Rad:  parseInt64Attr(t.Attr, "rad"),
				})
			case "reflection", "softEdge":
				skipElement(dec)
				depth--
				out = append(out, Effect{Kind: t.Name.Local})
			}
		case xml.EndElement:
			depth--
		}
	}
	return out
}

func parseShapeStyle(dec *xml.Decoder) *ShapeStyleRef {
	ref := &ShapeStyleRef{}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return ref
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "fillRef":
				ref.FillIdx = int(parseInt64Attr(t.Attr, "idx"))
				c, _ := parseColorContainer(dec)
				depth--
				ref.FillColor = c
			case "lnRef":
				ref.LnIdx = int(parseInt64Attr(t.Attr, "idx"))
				c, _ := parseColorContainer(dec)
				depth--
				ref.LnColor = c
			case "fontRef":
				c, _ := parseColorContainer(dec)
				depth--
				ref.FontColor = c
			}
		case xml.EndElement:
			depth--
		}
	}
	return ref
}

func parseTxBody(dec *xml.Decoder) *TextBody {
	tb := &TextBody{
		Anchor:   "t",
		Wrap:     "square",
		LstStyle: make(map[int]*TextParagraph),
	}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return tb
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "bodyPr":
				if a := attrVal(t.Attr, "anchor"); a != "" {
					tb.Anchor = a
				}
				if w := attrVal(t.Attr, "wrap"); w != "" {
					tb.Wrap = w
				}
				if v := attrVal(t.Attr, "vert"); v != "" {
					tb.Vert = v
				}
				if v := attrVal(t.Attr, "lIns"); v != "" {
					if n, err := strconv.ParseInt(v, 10, 64); err == nil {
						tb.LIns, tb.HasLIns = n, true
					}
				}
				if v := attrVal(t.Attr, "tIns"); v != "" {
					if n, err := strconv.ParseInt(v, 10, 64); err == nil {
						tb.TIns, tb.HasTIns = n, true
					}
				}
				if v := attrVal(t.Attr, "rIns"); v != "" {
					if n, err := strconv.ParseInt(v, 10, 64); err == nil {
						tb.RIns, tb.HasRIns = n, true
					}
				}
				if v := attrVal(t.Attr, "bIns"); v != "" {
					if n, err := strconv.ParseInt(v, 10, 64); err == nil {
						tb.BIns, tb.HasBIns = n, true
					}
				}
			case "lstStyle":
				parseLstStyle(dec, tb.LstStyle)
				depth--
			case "p":
				p := parseParagraph(dec)
				depth--
				tb.Paragraphs = append(tb.Paragraphs, p)
			}
		case xml.EndElement:
			depth--
		}
	}
	return tb
}

func parseLstStyle(dec *xml.Decoder, dst map[int]*TextParagraph) {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if strings.HasPrefix(t.Name.Local, "lvl") && strings.HasSuffix(t.Name.Local, "pPr") {
				lvlStr := strings.TrimSuffix(strings.TrimPrefix(t.Name.Local, "lvl"), "pPr")
				if lvl, err := strconv.Atoi(lvlStr); err == nil && lvl >= 1 && lvl <= 9 {
					p := &TextParagraph{}
					parsePPr(dec, t.Attr, p)
					depth--
					dst[lvl-1] = p
				}
			} else if t.Name.Local == "defPPr" {
				p := &TextParagraph{}
				parsePPr(dec, t.Attr, p)
				depth--
				dst[-1] = p
			}
		case xml.EndElement:
			depth--
		}
	}
}

func parseParagraph(dec *xml.Decoder) TextParagraph {
	var p TextParagraph
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return p
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "pPr":
				parsePPr(dec, t.Attr, &p)
				depth--
			case "r", "fld":
				r := parseTextRun(dec)
				depth--
				p.Runs = append(p.Runs, r)
			case "br":
				skipElement(dec)
				depth--
				p.Runs = append(p.Runs, TextRun{Text: "\n", IsBreak: true})
			case "endParaRPr":
				r := parseRPr(dec, t.Attr)
				depth--
				if p.DefRPr == nil {
					p.DefRPr = &r
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return p
}

func parsePPr(dec *xml.Decoder, attrs []xml.Attr, p *TextParagraph) {
	if a := attrVal(attrs, "algn"); a != "" {
		p.Align = a
	}
	if lvl := attrVal(attrs, "lvl"); lvl != "" {
		if n, err := strconv.Atoi(lvl); err == nil {
			p.Level = n
		}
	}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "lnSpc":
				p.LineSpc = parseSpacingVal(dec)
				depth--
			case "spcBef":
				v := parseSpacingVal(dec)
				depth--
				if v < 0 {
					p.SpcBefPt = -v
				}
			case "spcAft":
				v := parseSpacingVal(dec)
				depth--
				if v < 0 {
					p.SpcAftPt = -v
				}
			case "buChar":
				p.Bullet = attrVal(t.Attr, "char")
			case "buAutoNum":
				p.Bullet = "auto"
				if sa := attrVal(t.Attr, "startAt"); sa != "" {
					if n, err := strconv.Atoi(sa); err == nil {
						p.BulletNum = n
					}
				}
				if p.BulletNum <= 0 {
					p.BulletNum = 1
				}
			case "buNone":
				p.BuNone = true
			case "defRPr":
				r := parseRPr(dec, t.Attr)
				depth--
				p.DefRPr = &r
			}
		case xml.EndElement:
			depth--
		}
	}
}

func parseSpacingVal(dec *xml.Decoder) float64 {
	var val float64
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return val
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "spcPct":
				val = parseFloatAttr(t.Attr, "val") / 100000.0
			case "spcPts":
				val = -(parseFloatAttr(t.Attr, "val") / 100.0)
			}
		case xml.EndElement:
			depth--
		}
	}
	return val
}

func parseTextRun(dec *xml.Decoder) TextRun {
	var r TextRun
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return r
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "rPr":
				props := parseRPr(dec, t.Attr)
				depth--
				txt := r.Text
				r = props
				r.Text = txt
			case "t":
				txt, _ := readCharData(dec)
				depth--
				r.Text += txt
			}
		case xml.EndElement:
			depth--
		}
	}
	return r
}

func parseRPr(dec *xml.Decoder, attrs []xml.Attr) TextRun {
	var r TextRun
	if sz := attrVal(attrs, "sz"); sz != "" {
		if v, err := strconv.ParseFloat(sz, 64); err == nil {
			r.SizePt = v / 100.0
		}
	}
	if b := attrVal(attrs, "b"); b != "" {
		v := b == "1" || b == "true"
		r.Bold = &v
	}
	if i := attrVal(attrs, "i"); i != "" {
		v := i == "1" || i == "true"
		r.Italic = &v
	}
	if u := attrVal(attrs, "u"); u != "" {
		r.Underline = u
	}
	if st := attrVal(attrs, "strike"); st != "" {
		r.Strike = st
	}
	if capVal := attrVal(attrs, "cap"); capVal != "" {
		r.Cap = capVal
	}
	if spc := attrVal(attrs, "spc"); spc != "" {
		if v, err := strconv.ParseFloat(spc, 64); err == nil {
			r.Spacing = v / 100.0
			r.HasSpc = true
		}
	}

	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return r
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "latin":
				r.LatinFont = attrVal(t.Attr, "typeface")
			case "ea":
				r.EAFont = attrVal(t.Attr, "typeface")
			default:
				if f, handled, err := tryParseFillElement(dec, t); handled {
					depth--
					if err == nil {
						r.Fill = f
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return r
}

func parseTable(dec *xml.Decoder) *TableData {
	tbl := &TableData{}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return tbl
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "gridCol":
				tbl.ColWidths = append(tbl.ColWidths, parseInt64Attr(t.Attr, "w"))
			case "tr":
				row := parseTableRow(dec, t.Attr)
				depth--
				tbl.Rows = append(tbl.Rows, row)
			}
		case xml.EndElement:
			depth--
		}
	}
	return tbl
}

func parseTableRow(dec *xml.Decoder, attrs []xml.Attr) TableRow {
	row := TableRow{HeightEMU: parseInt64Attr(attrs, "h")}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return row
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "tc" {
				cell := parseTableCell(dec, t.Attr)
				depth--
				row.Cells = append(row.Cells, cell)
			}
		case xml.EndElement:
			depth--
		}
	}
	return row
}

func parseTableCell(dec *xml.Decoder, attrs []xml.Attr) TableCell {
	cell := TableCell{
		GridSpan: int(parseInt64Attr(attrs, "gridSpan")),
		RowSpan:  int(parseInt64Attr(attrs, "rowSpan")),
		HMerge:   attrVal(attrs, "hMerge") == "1" || attrVal(attrs, "hMerge") == "true",
		VMerge:   attrVal(attrs, "vMerge") == "1" || attrVal(attrs, "vMerge") == "true",
	}
	if cell.GridSpan <= 0 {
		cell.GridSpan = 1
	}
	if cell.RowSpan <= 0 {
		cell.RowSpan = 1
	}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return cell
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "txBody":
				cell.Text = parseTxBody(dec)
				depth--
			case "tcPr":
				parseTcPr(dec, t.Attr, &cell)
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	return cell
}

func parseTcPr(dec *xml.Decoder, attrs []xml.Attr, cell *TableCell) {
	cell.Anchor = attrVal(attrs, "anchor")
	cell.MarL = parseInt64Attr(attrs, "marL")
	cell.MarR = parseInt64Attr(attrs, "marR")
	cell.MarT = parseInt64Attr(attrs, "marT")
	cell.MarB = parseInt64Attr(attrs, "marB")
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "lnL":
				cell.LnL = parseLn(dec, t.Attr)
				depth--
			case "lnR":
				cell.LnR = parseLn(dec, t.Attr)
				depth--
			case "lnT":
				cell.LnT = parseLn(dec, t.Attr)
				depth--
			case "lnB":
				cell.LnB = parseLn(dec, t.Attr)
				depth--
			default:
				if f, handled, err := tryParseFillElement(dec, t); handled {
					depth--
					if err == nil {
						cell.Fill = f
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}

func skipElement(dec *xml.Decoder) {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
}

func readCharData(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return b.String(), err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return b.String(), nil
}

func parseInt64Attr(attrs []xml.Attr, local string) int64 {
	v := attrVal(attrs, local)
	if v == "" {
		return 0
	}
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

func parseFloatAttr(attrs []xml.Attr, local string) float64 {
	v := attrVal(attrs, local)
	if v == "" {
		return 0
	}
	n, _ := strconv.ParseFloat(v, 64)
	return n
}
