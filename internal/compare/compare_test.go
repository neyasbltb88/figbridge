package compare

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

var (
	white = color.RGBA{255, 255, 255, 255}
	dark  = color.RGBA{0x1C, 0x1C, 0x1C, 255}
	ink   = color.RGBA{0x1D, 0x1D, 0x1F, 255}
)

// page draws a 400×300 screen: a dark header with a white logo line, a white body with text
// lines, a filled button. Each option changes one thing.
type page struct {
	headerBg  color.RGBA
	gapAbove  int  // extra space above the second block of lines
	dropLine  bool // the third line is not drawn
	bigTitle  bool // the title is 20 px tall instead of 14
	extraLine bool
}

func fill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// text draws a line of "glyphs": 2 px strokes 2 px apart, so it is ink of text density.
func text(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for xx := x; xx < x+w; xx += 4 {
		fill(img, image.Rect(xx, y, xx+2, y+h), c)
	}
}

func (p page) draw() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	fill(img, img.Bounds(), white)
	bg := p.headerBg
	if bg == (color.RGBA{}) {
		bg = dark
	}
	fill(img, image.Rect(0, 0, 400, 60), bg)
	text(img, 20, 22, 80, 16, white)
	title := 14
	if p.bigTitle {
		title = 20
	}
	text(img, 20, 80, 160, title, ink)
	text(img, 20, 110, 300, 12, ink)
	if !p.dropLine {
		text(img, 20, 130, 260, 12, ink)
	}
	g := p.gapAbove
	text(img, 20, 170+g, 200, 12, ink)
	text(img, 20, 190+g, 220, 12, ink)
	fill(img, image.Rect(20, 230+g, 140, 262+g), color.RGBA{0xFF, 0x5A, 0x1F, 255})
	text(img, 50, 240+g, 60, 12, white)
	if p.extraLine {
		text(img, 240, 230, 120, 12, ink)
	}
	return img
}

func score(t *testing.T, ref, res image.Image, boxes ...Box) Result {
	t.Helper()
	r, err := Compare(Input{Reference: ref, Result: res, Boxes: boxes, MaxFindings: 50})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func codes(r Result) map[string]int {
	m := map[string]int{}
	for _, f := range r.Findings {
		m[f.Code]++
	}
	return m
}

func TestIdentical(t *testing.T) {
	ref := page{}.draw()
	r := score(t, ref, page{}.draw())
	if r.Similarity != 100 || len(r.Findings) != 0 {
		t.Fatalf("similarity %v, findings %+v", r.Similarity, r.Findings)
	}
	if r.Stats.ReferenceSections != 2 || r.Stats.ReferenceElements < 7 {
		t.Fatalf("stats %+v", r.Stats)
	}
}

func TestBlockMovedDownIsOneGapFinding(t *testing.T) {
	ref := page{}.draw()
	r := score(t, ref, page{gapAbove: 20}.draw())
	c := codes(r)
	if c["element_position"] != 1 || c["element_missing"] != 0 || r.Parts.B1 != 100 {
		t.Fatalf("codes %v parts %+v findings %+v", c, r.Parts, r.Findings)
	}
	if r.Parts.B2 >= 100 {
		t.Fatalf("B2 %v should drop", r.Parts.B2)
	}
}

func TestMissingLineNamesItsNode(t *testing.T) {
	ref := page{}.draw()
	boxes := []Box{
		{ID: "1:1", Name: "Screen", X: 0, Y: 0, Width: 400, Height: 300, Depth: 0},
		{ID: "1:2", Name: "Body", X: 0, Y: 60, Width: 400, Height: 240, Depth: 1},
		{ID: "1:3", Name: "Intro", X: 10, Y: 100, Width: 320, Height: 50, Depth: 2},
		{ID: "1:4", Name: "Intro text", X: 20, Y: 110, Width: 300, Height: 12, Depth: 3},
	}
	r := score(t, ref, page{dropLine: true}.draw(), boxes...)
	var f *Finding
	for i := range r.Findings {
		if r.Findings[i].Code == "element_missing" {
			f = &r.Findings[i]
		}
	}
	if f == nil || f.NodeID != "1:3" || f.Part != "B1" || f.Region != [4]int{20, 130, 258, 12} {
		t.Fatalf("finding %+v (all %+v)", f, r.Findings)
	}
	if r.Parts.B1 >= 100 || r.Parts.B3 != 100 {
		t.Fatalf("parts %+v", r.Parts)
	}
}

func TestOtherBackground(t *testing.T) {
	r := score(t, page{}.draw(), page{headerBg: color.RGBA{0x30, 0x60, 0xC0, 255}}.draw())
	c := codes(r)
	if c["section_background"] != 1 || r.Parts.B3 >= 100 || r.Parts.B1 != 100 {
		t.Fatalf("codes %v parts %+v", c, r.Parts)
	}
}

func TestOtherFontSize(t *testing.T) {
	r := score(t, page{}.draw(), page{bigTitle: true}.draw())
	c := codes(r)
	if c["element_size"] != 1 || r.Parts.B3 >= 100 {
		t.Fatalf("codes %v parts %+v findings %+v", c, r.Parts, r.Findings)
	}
}

func TestExtraLine(t *testing.T) {
	r := score(t, page{}.draw(), page{extraLine: true}.draw())
	if c := codes(r); c["element_extra"] != 1 || r.Parts.B1 >= 100 {
		t.Fatalf("codes %v parts %+v", c, r.Parts)
	}
}

func TestRootSize(t *testing.T) {
	ref := page{}.draw()
	r, _ := Compare(Input{Reference: ref, Result: page{}.draw(), RootWidth: 450, RootHeight: 340})
	if c := codes(r); c["root_size"] != 1 || r.Parts.B2 >= 90 {
		t.Fatalf("codes %v parts %+v", c, r.Parts)
	}
}

func load(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// Past runs on the catalog reference, screenshots at half scale: D2b (with skills, close) and
// M1 (without the header and the footer).
func TestPastRuns(t *testing.T) {
	ref := load(t, "testdata/catalog-reference.png")
	d2b, _ := Compare(Input{Reference: ref, Result: load(t, "testdata/catalog-D2b-half.png"), RootWidth: 1280, RootHeight: 1316})
	m1, _ := Compare(Input{Reference: ref, Result: load(t, "testdata/catalog-M1-half.png"), RootWidth: 1280, RootHeight: 1001})
	t.Logf("D2b %v %+v; M1 %v %+v", d2b.Similarity, d2b.Parts, m1.Similarity, m1.Parts)
	if d2b.Similarity < 75 || d2b.Similarity > 95 || m1.Similarity > 60 || m1.Similarity > d2b.Similarity-20 {
		t.Fatalf("D2b %v, M1 %v", d2b.Similarity, m1.Similarity)
	}
	if c := codes(m1); c["section_missing"] != 1 || c["root_size"] != 1 {
		t.Fatalf("M1 codes %v", c)
	}
}

// A dashboard: a dark sidebar along the left edge, white cards covering most of some rows of a
// light page. It is one section — the cards and the sidebar do not cut it into stripes (S3 of the
// past runs was scored 47 instead of 90 when they did).
func TestSidebarAndCardsAreOneSection(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	fill(img, img.Bounds(), color.RGBA{0xF4, 0xF4, 0xFC, 255})
	fill(img, image.Rect(0, 0, 80, 300), color.RGBA{0x14, 0x1C, 0x24, 255})
	fill(img, image.Rect(100, 50, 380, 250), white)
	if s := sectionsOf(img); len(s) != 1 || s[0].H != 300 {
		t.Fatalf("sections %+v", s)
	}
}

// A Retina reference (2×) is compared at 1×: no root_size finding, regions and sizes in root units.
func TestRetinaReference(t *testing.T) {
	ref := resize(page{}.draw(), 800, 600)
	r, _ := Compare(Input{Reference: ref, Result: page{dropLine: true}.draw(), RootWidth: 400, RootHeight: 300})
	var f *Finding
	for i := range r.Findings {
		switch r.Findings[i].Code {
		case "root_size":
			t.Fatalf("root_size for a 2× reference: %+v", r.Findings[i])
		case "element_missing":
			f = &r.Findings[i]
		}
	}
	if f == nil || abs(f.Region[0]-20) > 2 || abs(f.Region[1]-130) > 2 || abs(f.Region[2]-258) > 4 {
		t.Fatalf("finding %+v (all %+v)", f, r.Findings)
	}
}
