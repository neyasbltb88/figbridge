package htmlconv

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func catalogLike() *Result {
	row := el("list", 0, 0, 640, 50, map[string]string{"display": "flex", "columnGap": "20px"},
		card(0, "One", "10 ₽", true), card(1, "Two", "20 ₽", false), card(2, "Three", "30 ₽", false))
	res := Convert(page(el("", 0, 0, 640, 50, nil, row)), Options{Name: "Catalog"})
	res.BuildComponents(nil)
	return res
}

func TestSummaryOutlineAndCounts(t *testing.T) {
	res := catalogLike()
	res.Fonts[0].Status, res.Fonts[0].Files = "install", []string{"fonts/Arial-400-normal.ttf"}
	s := Summarize(res, "page.html", "page.figma/tree.json", 1)
	if s.Root.Name != "Catalog" || s.Counts.Texts == 0 || s.Counts.AutoLayout == 0 {
		t.Fatalf("summary = %+v", s)
	}
	for _, o := range s.Outline {
		if o.Depth > 1 {
			t.Errorf("outline goes below depth 1: %+v", o)
		}
	}
	last := s.Outline[len(s.Outline)-1]
	if last.Hidden == 0 {
		t.Errorf("a card at the depth limit should count its children: %+v", last)
	}
	var out bytes.Buffer
	s.Text(&out)
	text := out.String()
	for _, want := range []string{"tree: page.figma/tree.json", "outline (depth 1", "components autoLayout V", `"Card" ×3 (key card-master) — texts: Title, Price — visible: Badge`, "install  Arial Regular — fonts/Arial-400-normal.ttf"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestSummaryReferenceAndFrameRefs(t *testing.T) {
	res := catalogLike()
	res.FrameRefs = []FrameRef{
		{Key: "frame-1", Title: "01 — A", X: 0, Y: 30, W: 800, H: 450, File: "frames/01-01-a.png"},
		{Key: "frame-2", Title: "02 — B", X: 0, Y: 500, W: 800, H: 450},
	}
	s := Summarize(res, "page.html", "page.figma/tree.json", 1)
	s.Reference, s.ReferenceW, s.ReferenceH = "page.figma/reference.png", 1920, 1080
	if len(s.FrameRefs) != 2 {
		t.Fatalf("frame refs = %+v", s.FrameRefs)
	}
	var out bytes.Buffer
	s.Text(&out)
	text := out.String()
	for _, want := range []string{
		"reference: page.figma/reference.png (1920×1080",
		`frame-1 "01 — A" 800×450 → frames/01-01-a.png`,
		`frame-2 "02 — B" 800×450`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	// The pairs land in summary.json too.
	data, _ := json.Marshal(s)
	for _, want := range []string{`"referenceW":1920`, `"frameRefs"`, `"file":"frames/01-01-a.png"`} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("summary.json lacks %s: %s", want, data)
		}
	}
}

func TestSubtreeByKey(t *testing.T) {
	res := catalogLike()
	tree, _ := json.Marshal(res.Root)
	sub, err := Subtree(tree, "card-2")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(sub, []byte("{\n  \"type\": \"instance\",\n  \"key\": \"card-2\"")) {
		t.Errorf("subtree starts with:\n%s", sub[:80])
	}
	if !bytes.Contains(sub, []byte(`"Two"`)) || bytes.Contains(sub, []byte(`"Three"`)) {
		t.Errorf("subtree is not the second card:\n%s", sub)
	}
	if _, err := Subtree(tree, "nope"); err == nil {
		t.Error("an unknown key should fail")
	}
}
