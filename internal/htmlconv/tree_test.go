package htmlconv

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestDumpTree converts a raw dump (TestLiveCollect's HTMLCONV_DUMP) given in HTMLCONV_RAW into
// a tree written to HTMLCONV_TREE, for looking at a real page without the browser.
func TestDumpTree(t *testing.T) {
	raw, out := os.Getenv("HTMLCONV_RAW"), os.Getenv("HTMLCONV_TREE")
	if raw == "" || out == "" {
		t.Skip("set HTMLCONV_RAW and HTMLCONV_TREE")
	}
	data, err := os.ReadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc Doc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	res := Convert(&doc, Options{})
	tree, _ := json.MarshalIndent(res.Root, "", " ")
	os.WriteFile(out, tree, 0644)
	for _, w := range res.Warnings {
		t.Logf("%s: %s", w.Key, w.Message)
	}
	for _, f := range res.Fonts {
		t.Logf("font %s %s web=%v", f.Family, f.Style, f.Web)
	}
	for _, r := range FindRepeats(res.Root) {
		t.Logf("repeat %q ×%d variants=%d inside=%q texts=%d icons=%v", r.Name, len(r.Keys), r.Variants, r.Inside, len(r.Texts), r.Icons)
	}
}

// ── Fixtures ─────────────────────────────────────────────────────────────────

func el(cls string, x, y, w, h float64, s map[string]string, kids ...*Box) *Box {
	if s == nil {
		s = map[string]string{}
	}
	return &Box{T: "el", Tag: "div", Cls: cls, X: x, Y: y, W: w, H: h, S: s, Kids: kids}
}

func txt(text string, x, y, w, h float64, lines int) *Box {
	return &Box{T: "text", Text: text, X: x, Y: y, W: w, H: h, Lines: lines, S: map[string]string{},
		Runs: []*Run{{Start: 0, End: utf16Len(text), S: map[string]string{"fontSize": "14px", "color": "rgb(0, 0, 0)", "fontFamily": "Arial"}, Font: "Arial", PostScript: "ArialMT"}}}
}

func page(root *Box) *Doc {
	root.Tag = "body"
	root.PageBg = "rgb(255, 255, 255)"
	return &Doc{Title: "Test", Root: root}
}

func find(n *Node, key string) *Node {
	if n.Key == key {
		return n
	}
	for _, k := range n.Children {
		if f := find(k, key); f != nil {
			return f
		}
	}
	return nil
}

func TestRowWithGapAndPadding(t *testing.T) {
	row := el("toolbar", 0, 0, 400, 40, map[string]string{"display": "flex", "alignItems": "center", "columnGap": "8px",
		"paddingLeft": "16px", "paddingRight": "16px", "backgroundColor": "rgb(240, 240, 240)"},
		el("a", 16, 10, 20, 20, map[string]string{"backgroundColor": "rgb(255, 0, 0)"}),
		el("b", 44, 10, 20, 20, map[string]string{"backgroundColor": "rgb(0, 255, 0)"}),
	)
	res := Convert(page(el("", 0, 0, 400, 40, nil, row)), Options{})
	n := res.Root
	if n.Type != "autoLayout" || n.Props["layoutMode"] != "HORIZONTAL" || n.Props["itemSpacing"] != 8.0 {
		t.Fatalf("root = %s %v", n.Type, n.Props)
	}
	if n.Props["counterAxisAlignItems"] != "CENTER" || n.Props["fillColor"] != "#F0F0F0" {
		t.Errorf("props = %v", n.Props)
	}
	pad, _ := n.Props["padding"].([]float64)
	if len(pad) != 2 || pad[0] != 0 || pad[1] != 16 {
		t.Errorf("padding = %v", n.Props["padding"])
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings: %v", res.Warnings)
	}
}

func TestAutoMarginBecomesGrowingSpacer(t *testing.T) {
	row := el("header", 0, 0, 500, 40, map[string]string{"display": "flex", "columnGap": "10px"},
		el("logo", 0, 0, 40, 40, map[string]string{"backgroundColor": "rgb(0, 0, 0)"}),
		el("nav", 50, 0, 40, 40, map[string]string{"backgroundColor": "rgb(0, 0, 0)"}),
		el("cart", 460, 0, 40, 40, map[string]string{"backgroundColor": "rgb(0, 0, 0)"}),
	)
	res := Convert(page(el("", 0, 0, 500, 40, nil, row)), Options{})
	kids := res.Root.Children
	if len(kids) != 4 || !kids[2].spacer || kids[2].Props["layoutSizingHorizontal"] != "FILL" {
		t.Fatalf("children: %d", len(kids))
	}
}

func TestUnequalGrowKeepsWidths(t *testing.T) {
	grow := func(g string) map[string]string {
		return map[string]string{"flexGrow": g, "backgroundColor": "rgb(0, 0, 0)", "paddingTop": "10px"}
	}
	row := el("mid", 0, 0, 500, 100, map[string]string{"display": "flex", "columnGap": "20px"},
		el("chart", 0, 0, 310, 100, grow("1.8"), el("x", 0, 10, 310, 20, map[string]string{"backgroundColor": "rgb(1, 1, 1)"})),
		el("top", 330, 0, 170, 100, grow("1"), el("y", 330, 10, 170, 20, map[string]string{"backgroundColor": "rgb(1, 1, 1)"})),
	)
	res := Convert(page(el("", 0, 0, 500, 100, nil, row)), Options{})
	for _, k := range res.Root.Children {
		if k.Props["layoutSizingHorizontal"] == "FILL" || k.Props["width"] == nil {
			t.Errorf("%s: %v — FILL would make both the same width", k.Key, k.Props)
		}
	}
	// Equal growing children still fill.
	row = el("mid", 0, 0, 500, 100, map[string]string{"display": "flex", "columnGap": "20px"},
		el("a", 0, 0, 240, 100, grow("1"), el("x", 0, 10, 240, 20, map[string]string{"backgroundColor": "rgb(1, 1, 1)"})),
		el("b", 260, 0, 240, 100, grow("1"), el("y", 260, 10, 240, 20, map[string]string{"backgroundColor": "rgb(1, 1, 1)"})),
	)
	res = Convert(page(el("", 0, 0, 500, 100, nil, row)), Options{})
	for _, k := range res.Root.Children {
		if k.Props["layoutSizingHorizontal"] != "FILL" {
			t.Errorf("%s: %v, want FILL", k.Key, k.Props)
		}
	}
}

func TestRotatedFrameWarns(t *testing.T) {
	tilted := el("tag", 20, 20, 60, 30, map[string]string{"backgroundColor": "rgb(255, 0, 0)", "position": "absolute",
		"transform": "matrix(0.866025, 0.5, -0.5, 0.866025, 0, 0)"})
	res := Convert(page(el("", 0, 0, 200, 100, map[string]string{"backgroundColor": "rgb(0, 0, 0)"}, tilted)), Options{})
	found := 0
	for _, w := range res.Warnings {
		if strings.Contains(w.Message, "rotated 30°") {
			found++
		}
	}
	if found != 1 {
		t.Errorf("want one rotation warning, got %v", res.Warnings)
	}
}

func TestOneSmallIframeIsPartOfThePage(t *testing.T) {
	inner := &Doc{Index: 1, Root: &Box{T: "el", Tag: "body", W: 300, H: 150, PageBg: "rgb(250, 250, 250)", S: map[string]string{},
		Kids: []*Box{txt("Map", 10, 10, 40, 20, 1)}}}
	embed := &Box{T: "iframe", Tag: "iframe", Title: "Map", X: 0, Y: 40, W: 300, H: 150, S: map[string]string{}, Inner: inner}
	heading := &Box{T: "el", Tag: "h1", X: 0, Y: 0, W: 800, H: 30, S: map[string]string{}, Kids: []*Box{txt("Contacts", 0, 0, 90, 30, 1)}}
	res := Convert(page(el("", 0, 0, 800, 600, nil, heading, embed)), Options{})
	if len(res.Frames) != 0 {
		t.Fatalf("a page with one small iframe became a board: %v", res.Frames)
	}
	if find(res.Root, "h1") == nil {
		t.Errorf("the heading outside the iframe is lost")
	}
}

func TestOverlapFallsBackToCoordinates(t *testing.T) {
	box := el("stage", 0, 0, 200, 200, map[string]string{"backgroundColor": "rgb(0, 0, 0)"},
		el("a", 10, 10, 100, 100, map[string]string{"backgroundColor": "rgb(255, 0, 0)"}),
		el("b", 50, 50, 100, 100, map[string]string{"backgroundColor": "rgb(0, 0, 255)"}),
	)
	res := Convert(page(el("", 0, 0, 200, 200, nil, box)), Options{})
	n := res.Root
	if n.Type != "frame" {
		t.Fatalf("type = %s", n.Type)
	}
	b := n.Children[1]
	if b.Props["x"] != 50.0 || b.Props["y"] != 50.0 || b.Props["width"] != 100.0 {
		t.Errorf("b = %v", b.Props)
	}
	if len(res.Warnings) != 1 || res.Warnings[0].Key != n.Key {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestGridBecomesWrap(t *testing.T) {
	var cells []*Box
	for i := 0; i < 4; i++ {
		x, y := float64(i%2)*110, float64(i/2)*60
		cells = append(cells, el("cell", x, y, 100, 50, map[string]string{"backgroundColor": "rgb(0, 0, 0)"}))
	}
	grid := el("grid", 0, 0, 210, 110, map[string]string{"display": "grid", "columnGap": "10px", "rowGap": "10px"}, cells...)
	res := Convert(page(el("", 0, 0, 210, 110, nil, grid)), Options{})
	n := res.Root
	if n.Props["layoutWrap"] != "WRAP" || n.Props["itemSpacing"] != 10.0 || n.Props["counterAxisSpacing"] != 10.0 {
		t.Fatalf("grid = %s %v", n.Type, n.Props)
	}
}

func TestCardColumnFillsAndHugs(t *testing.T) {
	card := el("card", 0, 0, 200, 90, map[string]string{"display": "flex", "flexDirection": "column", "rowGap": "10px",
		"backgroundColor": "rgb(255, 255, 255)"},
		el("title", 0, 0, 200, 20, nil, txt("Title", 0, 2, 40, 16, 1)),
		el("body", 0, 30, 200, 60, nil, txt("A long description that wraps onto three lines", 0, 30, 196, 60, 3)),
	)
	res := Convert(page(el("", 0, 0, 400, 300, nil, card)), Options{})
	c := find(res.Root, "card")
	if c == nil || c.Type != "autoLayout" || c.Props["layoutMode"] != "VERTICAL" {
		t.Fatalf("card = %+v", c)
	}
	if c.Props["width"] != 200.0 || c.Props["height"] != nil {
		t.Errorf("card sizing = %v", c.Props)
	}
	title, body := c.Children[0], c.Children[1]
	if title.Type != "text" || title.Props["layoutSizingHorizontal"] != "FILL" {
		t.Errorf("title = %s %v", title.Type, title.Props)
	}
	if body.Type != "text" || body.Props["layoutSizingHorizontal"] != "FILL" || body.Props["height"] != nil {
		t.Errorf("body = %s %v", body.Type, body.Props)
	}
}

func TestAbsoluteChild(t *testing.T) {
	img := el("img", 0, 0, 200, 200, map[string]string{"display": "flex", "backgroundColor": "rgb(0, 0, 0)", "justifyContent": "center", "alignItems": "center"},
		el("icon", 50, 50, 100, 100, map[string]string{"backgroundColor": "rgb(255, 0, 0)"}),
		el("badge", 12, 12, 40, 20, map[string]string{"position": "absolute", "backgroundColor": "rgb(0, 0, 255)"}),
	)
	res := Convert(page(el("", 0, 0, 200, 200, nil, img)), Options{})
	n := res.Root
	if n.Type != "autoLayout" || len(n.Children) != 2 {
		t.Fatalf("img = %s, %d children", n.Type, len(n.Children))
	}
	badge := n.Children[1]
	if badge.Props["layoutPositioning"] != "ABSOLUTE" || badge.Props["x"] != 12.0 || badge.Props["y"] != 12.0 {
		t.Errorf("badge = %v", badge.Props)
	}
}

func TestTextRangesAndFonts(t *testing.T) {
	b := txt("Hello bold world", 0, 0, 120, 16, 1)
	run := func(start, end int, weight, ps string) *Run {
		return &Run{Start: start, End: end, S: map[string]string{"fontSize": "14px", "fontWeight": weight, "fontFamily": "Inter", "color": "rgb(0, 0, 0)"}, Font: "Inter", PostScript: ps}
	}
	b.Runs = []*Run{run(0, 6, "400", "Inter-Regular"), run(6, 10, "700", "Inter-Bold"), run(10, 16, "400", "Inter-Regular")}
	res := Convert(page(el("", 0, 0, 200, 40, nil, b)), Options{})
	n := res.Root.Children[0]
	if n.Props["fontFamily"] != "Inter" || n.Props["fontStyle"] != "Regular" {
		t.Fatalf("base = %v", n.Props)
	}
	ranges := n.Props["ranges"].([]interface{})
	r := ranges[0].(map[string]interface{})
	if len(ranges) != 1 || r["start"] != 6 || r["end"] != 10 || r["fontStyle"] != "Bold" {
		t.Errorf("ranges = %v", ranges)
	}
	if len(res.Fonts) != 2 {
		t.Errorf("fonts = %v", res.Fonts)
	}
}

func TestWebFontByCSSFamily(t *testing.T) {
	b := txt("Brand", 0, 0, 60, 20, 1)
	b.Runs[0] = &Run{Start: 0, End: 5, S: map[string]string{"fontFamily": `"Cormorant Garamond", serif`, "fontWeight": "600", "fontSize": "20px"},
		Font: "Cormorant Garamond Light", Custom: true}
	doc := page(el("", 0, 0, 200, 40, nil, b))
	doc.Fonts = []*FontFace{{Family: "Cormorant Garamond", Weight: "300 700"}}
	res := Convert(doc, Options{})
	n := res.Root.Children[0]
	if n.Props["fontFamily"] != "Cormorant Garamond" || n.Props["fontStyle"] != "SemiBold" || !res.Fonts[0].Web {
		t.Errorf("font = %v %v web=%v", n.Props["fontFamily"], n.Props["fontStyle"], res.Fonts[0].Web)
	}
}

func TestWrapperCollapses(t *testing.T) {
	inner := el("inner", 10, 10, 50, 50, map[string]string{"backgroundColor": "rgb(0, 0, 0)"})
	wrap := el("wrap", 10, 10, 50, 50, nil, inner)
	res := Convert(page(el("", 0, 0, 100, 100, map[string]string{"paddingTop": "10px", "paddingLeft": "10px"}, wrap)), Options{})
	if len(res.Root.Children) != 1 || res.Root.Children[0].Name != "Inner" {
		t.Fatalf("children = %+v", res.Root.Children)
	}
}

func TestBoardOfIframes(t *testing.T) {
	slide := func(title string, y float64) *Box {
		inner := &Doc{Index: 1, Root: &Box{T: "el", Tag: "body", W: 800, H: 450, PageBg: "rgb(250, 250, 250)", S: map[string]string{},
			Kids: []*Box{txt("Slide "+title, 40, 40, 100, 20, 1)}}}
		return &Box{T: "iframe", Tag: "iframe", Title: title, X: 0, Y: y, W: 800, H: 450, S: map[string]string{}, Inner: inner}
	}
	heading := &Box{T: "el", Tag: "h2", X: 0, Y: 0, W: 800, H: 20, S: map[string]string{}, Kids: []*Box{txt("01 — A", 0, 0, 50, 20, 1)}}
	res := Convert(page(el("", 0, 0, 800, 1000, nil, heading, slide("01 — A", 30), slide("02 — B", 500))), Options{Frames: []string{"2"}})
	if len(res.Root.Children) != 1 || res.Root.Children[0].Name != "02 — B" {
		t.Fatalf("frames = %v", res.Frames)
	}
	s := res.Root.Children[0]
	if s.Props["width"] != 800.0 || s.Props["height"] != 450.0 || s.Props["fillColor"] != "#FAFAFA" {
		t.Errorf("slide = %v", s.Props)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0].Message, "left out") {
		t.Errorf("a board should say the page around the iframes is left out: %v", res.Warnings)
	}
}
