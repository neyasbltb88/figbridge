package htmlconv

import (
	"encoding/json"
	"fmt"
	"math"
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

func TestMiddleRunRegroups(t *testing.T) {
	// A heading, a list of three with even gaps, a button: the uneven gaps around the list
	// become spacers, but the list itself is one nested stack.
	item := func(y float64, text string) *Box {
		return el("item", 0, y, 200, 20, nil, txt(text, 0, y, 100, 20, 1))
	}
	col := el("col", 0, 0, 200, 200, map[string]string{"display": "flex", "flexDirection": "column"},
		item(0, "Heading"),
		item(28, "One"),
		item(60, "Two"),
		item(92, "Three"),
		el("button", 0, 152, 200, 48, map[string]string{"backgroundColor": "rgb(0, 0, 0)", "paddingTop": "14px"},
			txt("Buy", 80, 166, 40, 20, 1)),
	)
	res := Convert(page(el("", 0, 0, 200, 200, nil, col)), Options{})
	n := find(res.Root, "col")
	if n == nil || n.Type != "autoLayout" {
		t.Fatalf("col = %+v", n)
	}
	var group *Node
	for _, k := range n.Children {
		if k.Name == "Group" || (k.Type == "autoLayout" && len(k.Children) == 3) {
			group = k
		}
	}
	if group == nil || len(group.Children) != 3 {
		t.Fatalf("the even run of three items is not grouped: %v", names(n))
	}
	spacers := 0
	for _, k := range n.Children {
		if k.spacer {
			spacers++
		}
	}
	if spacers > 2 {
		t.Errorf("spacers = %d, want at most 2: %v", spacers, names(n))
	}
}

func TestRegroupPairsTheTightGap(t *testing.T) {
	// Gaps 50, 10, 50: no even run. The tight pair is grouped (the outer stack then has even
	// gaps and no spacers), not the leftmost wide one.
	item := func(y float64, h float64, name string) *Box {
		return el(name, 0, y, 200, h, map[string]string{"backgroundColor": "rgb(240, 240, 240)"},
			txt(name, 0, y+2, 60, 16, 1))
	}
	col := el("col", 0, 0, 200, 200, map[string]string{"display": "flex", "flexDirection": "column"},
		item(0, 20, "A"), item(70, 20, "B"), item(100, 20, "C"), item(170, 20, "D"))
	res := Convert(page(el("", 0, 0, 200, 200, nil, col)), Options{})
	n := find(res.Root, "col")
	if n == nil || n.Type != "autoLayout" {
		t.Fatalf("col = %+v", n)
	}
	for _, k := range n.Children {
		if k.spacer {
			t.Fatalf("spacer left: %v", names(n))
		}
	}
	var group *Node
	for _, k := range n.Children {
		if k.Type == "autoLayout" && len(k.Children) == 2 {
			group = k
		}
	}
	if group == nil {
		t.Fatalf("the tight pair is not grouped: %v", names(n))
	}
	got := names(group)
	if len(got) != 2 || got[0] != "B" || got[1] != "C" {
		t.Errorf("grouped %v, want the tight pair [B C]", got)
	}
}

func names(n *Node) []string {
	var out []string
	for _, k := range n.Children {
		out = append(out, k.Name)
	}
	return out
}

func TestContentNames(t *testing.T) {
	// A frame of same-width rectangles is "Bars", a frame around one icon takes its name.
	bars := el("", 0, 0, 120, 100, map[string]string{"display": "flex", "columnGap": "10px", "alignItems": "flex-end"},
		el("", 0, 40, 20, 60, map[string]string{"backgroundColor": "rgb(1, 1, 1)"}),
		el("", 30, 20, 20, 80, map[string]string{"backgroundColor": "rgb(1, 1, 1)"}),
		el("", 60, 60, 20, 40, map[string]string{"backgroundColor": "rgb(1, 1, 1)"}),
	)
	icon := &Box{T: "svg", Label: "Search", X: 0, Y: 0, W: 20, H: 20, S: map[string]string{},
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20"><path d="M0 0h20v20H0z"/></svg>`}
	wrap := el("", 0, 0, 20, 20, map[string]string{"display": "flex", "paddingTop": "0px", "backgroundColor": "rgb(2, 2, 2)"}, icon)
	res := Convert(page(el("", 0, 0, 400, 300, nil, bars, wrap)), Options{})
	if b := find(res.Root, "frame"); b == nil || b.Name != "Bars" {
		t.Errorf("bars = %+v", b)
	}
	var iconWrap *Node
	forEachNode(res.Root, func(n *Node) {
		if (n.Type == "autoLayout" || n.Type == "frame") && (n.Name == "Frame" || n.Name == "Group") {
			t.Errorf("unnamed container left: %s %v", n.Key, n.Props)
		}
		if len(n.Children) == 1 && n.Children[0].Type == "svg" {
			iconWrap = n
		}
	})
	if iconWrap == nil || iconWrap.Name != "Search" {
		t.Errorf("a frame around one icon takes its name: %+v", iconWrap)
	}
}

func forEachNode(n *Node, fn func(*Node)) {
	fn(n)
	for _, k := range n.Children {
		forEachNode(k, fn)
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

// A custom font whose @font-face rules are unreadable (a cross-origin Google Fonts link):
// the family comes from the CSS list, the style from the CSS weight.
func TestCustomFontWithoutFaces(t *testing.T) {
	convert := func(weight string) *Node {
		b := txt("Шесть чашек", 0, 0, 120, 20, 1)
		b.Runs[0] = &Run{Start: 0, End: 11, S: map[string]string{"fontFamily": `Manrope, sans-serif`, "fontWeight": weight, "fontSize": "16px"},
			Font: "Manrope ExtraLight", PostScript: "Manrope-ExtraLight", Custom: true}
		res := Convert(page(el("", 0, 0, 200, 40, nil, b)), Options{})
		if !res.Fonts[0].Web {
			t.Errorf("a custom font is a web font: %+v", res.Fonts[0])
		}
		return res.Root.Children[0]
	}
	if n := convert("700"); n.Props["fontFamily"] != "Manrope" || n.Props["fontStyle"] != "Bold" {
		t.Errorf("weight 700 = %v %v, want Manrope Bold", n.Props["fontFamily"], n.Props["fontStyle"])
	}
	if n := convert("400"); n.Props["fontFamily"] != "Manrope" || n.Props["fontStyle"] != "Regular" {
		t.Errorf("weight 400 = %v %v, want Manrope Regular", n.Props["fontFamily"], n.Props["fontStyle"])
	}
}

// A platform family Figma does not list, ending in style words, falls back to the family
// Figma has — only when the fonts were checked (Options.Available).
func TestPlatformFamilyStyleWords(t *testing.T) {
	b := txt("Text", 0, 0, 60, 20, 1)
	b.Runs[0] = &Run{Start: 0, End: 4, S: map[string]string{"fontFamily": "Manrope", "fontWeight": "400", "fontSize": "14px"},
		Font: "Manrope ExtraLight", PostScript: ""}
	avail := map[string]bool{FontKey("Manrope", "Regular"): true}
	res := Convert(page(el("", 0, 0, 200, 40, nil, b)), Options{Available: avail})
	if n := res.Root.Children[0]; n.Props["fontFamily"] != "Manrope" || n.Props["fontStyle"] != "Regular" {
		t.Errorf("fallback = %v %v, want Manrope Regular", n.Props["fontFamily"], n.Props["fontStyle"])
	}
	// Without the check the platform name stays as it is.
	res = Convert(page(el("", 0, 0, 200, 40, nil, b)), Options{})
	if n := res.Root.Children[0]; n.Props["fontFamily"] != "Manrope ExtraLight" {
		t.Errorf("no Available → no fallback: %v", n.Props["fontFamily"])
	}
	// A system font Figma has is left alone.
	b2 := txt("Text", 0, 0, 60, 20, 1)
	res = Convert(page(el("", 0, 0, 200, 40, nil, b2)), Options{Available: map[string]bool{FontKey("Arial", "Regular"): true}})
	if n := res.Root.Children[0]; n.Props["fontFamily"] != "Arial" {
		t.Errorf("Arial stays Arial: %v", n.Props["fontFamily"])
	}
}

// A web family whose name ends in a style word is the page's own family ("Archivo Black"):
// it is not traded for a family Figma has, so the summary offers its TTF.
func TestWebFamilyStyleWordsStay(t *testing.T) {
	b := txt("Text", 0, 0, 60, 20, 1)
	b.Runs[0] = &Run{Start: 0, End: 4, S: map[string]string{"fontFamily": `"Archivo Black", sans-serif`, "fontWeight": "400", "fontSize": "14px"},
		Font: "Archivo Black", Custom: true}
	doc := page(el("", 0, 0, 200, 40, nil, b))
	doc.Families = []string{"Archivo Black"}
	res := Convert(doc, Options{Available: map[string]bool{FontKey("Archivo", "Regular"): true}})
	if n := res.Root.Children[0]; n.Props["fontFamily"] != "Archivo Black" || !res.Fonts[0].Web {
		t.Errorf("web family = %v (web %v), want Archivo Black", n.Props["fontFamily"], res.Fonts[0].Web)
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

func TestTextLines(t *testing.T) {
	para := txt("First line and second line", 0, 0, 120, 40, 2)
	label := txt("Short", 0, 50, 50, 20, 1)
	zero := txt("Zero", 0, 80, 50, 20, 0)
	res := Convert(page(el("", 0, 0, 200, 120, nil, para, label, zero)), Options{})
	if got := res.Root.Children[0].Props["lines"]; got != 2 {
		t.Errorf("paragraph lines = %v, want 2", got)
	}
	if got := res.Root.Children[1].Props["lines"]; got != 1 {
		t.Errorf("label lines = %v, want 1", got)
	}
	if _, ok := res.Root.Children[2].Props["lines"]; ok {
		t.Errorf("zero lines should be omitted, got %v", res.Root.Children[2].Props["lines"])
	}
	raw, err := json.Marshal(res.Root.Children[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"lines":2`) {
		t.Errorf("marshaled JSON = %s, want \"lines\":2", raw)
	}
}

func TestRepeatCardsWithDifferentTextLinesBecomeComponent(t *testing.T) {
	card := func(y float64, title string, lines int) *Box {
		return el("card", 0, y, 200, 60, map[string]string{"display": "flex", "flexDirection": "column", "backgroundColor": "rgb(255, 255, 255)"},
			el("title", 0, y, 200, float64(lines*20), nil, txt(title, 0, y, 200, float64(lines*20), lines)),
		)
	}
	res := Convert(page(el("", 0, 0, 400, 200, nil, card(0, "One line", 1), card(80, "Two\nlines", 2))), Options{})
	res.BuildComponents(nil)
	if len(res.Components) != 1 || res.Components[0].Copies != 2 {
		t.Errorf("components = %+v, skipped = %+v", res.Components, res.Skipped)
	}
}

func TestRotateGraphicSubtrees(t *testing.T) {
	// -24° on a graphic container (SVG inside a div) rotates it around its center without warning.
	rotMatrix := func(deg float64) string {
		rad := deg * math.Pi / 180
		return fmt.Sprintf("matrix(%g, %g, %g, %g, 0, 0)", math.Cos(rad), math.Sin(rad), -math.Sin(rad), math.Cos(rad))
	}
	svgBox := &Box{T: "svg", X: 100, Y: 100, W: 80, H: 80, S: map[string]string{},
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80"><rect width="80" height="80"/></svg>`}
	graphicDiv := &Box{T: "el", Tag: "div", Cls: "badge", X: 100, Y: 100, W: 106.2, H: 106.2, OW: 80, OH: 80,
		S: map[string]string{"transform": rotMatrix(-24), "backgroundColor": "rgb(200, 200, 200)"}, Kids: []*Box{svgBox}}

	// 90° on an SVG directly.
	svg90 := &Box{T: "svg", X: 300, Y: 100, W: 40, H: 80, OW: 80, OH: 40,
		S: map[string]string{"transform": rotMatrix(90)},
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 40"><rect width="80" height="40"/></svg>`}

	// Rotated container with text stays upright with a warning.
	textDiv := &Box{T: "el", Tag: "div", Cls: "label", X: 100, Y: 250, W: 100, H: 50, OW: 100, OH: 40,
		S: map[string]string{"transform": rotMatrix(-15), "backgroundColor": "rgb(255, 255, 255)"},
		Kids: []*Box{txt("Rotated", 110, 260, 80, 20, 1)}}

	res := Convert(page(el("", 0, 0, 500, 400, map[string]string{"display": "flex"}, txt("Flow", 10, 10, 50, 20, 1), graphicDiv, svg90, textDiv)), Options{})
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0].Message, "built upright") {
		t.Fatalf("expected 1 upright warning for textDiv only, got %+v", res.Warnings)
	}
	g := res.Root.Children[1]
	if g.Props["rotation"] != 24.0 || g.Props["layoutPositioning"] != "ABSOLUTE" {
		t.Errorf("graphicDiv rotation=%v positioning=%v", g.Props["rotation"], g.Props["layoutPositioning"])
	}
	if g.Props["width"] != 80.0 || g.Props["height"] != 80.0 {
		t.Errorf("graphicDiv size = %vx%v, want 80x80", g.Props["width"], g.Props["height"])
	}
	s90 := res.Root.Children[2]
	if s90.Props["rotation"] != -90.0 || s90.Props["layoutPositioning"] != "ABSOLUTE" {
		t.Errorf("svg90 rotation=%v positioning=%v", s90.Props["rotation"], s90.Props["layoutPositioning"])
	}
	if math.Abs(s90.Props["x"].(float64)-340) > 0.1 || math.Abs(s90.Props["y"].(float64)-100) > 0.1 {
		t.Errorf("svg90 x=%v y=%v, want 340, 100", s90.Props["x"], s90.Props["y"])
	}
	td := res.Root.Children[3]
	if _, hasRot := td.Props["rotation"]; hasRot {
		t.Errorf("textDiv should not have rotation, got %v", td.Props["rotation"])
	}
}
