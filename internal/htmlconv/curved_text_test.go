package htmlconv

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestCurvedTextGlyphOutlinesAndFontLookup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "GoRegular.ttf"), goregular.TTF, 0644); err != nil {
		t.Fatal(err)
	}

	// Build characters along a circle of radius 40 around (50, 50).
	word := "HELLO"
	var chars []TextPathChar
	for i, r := range word {
		deg := float64(i) * 30.0
		rad := deg * math.Pi / 180
		chars = append(chars, TextPathChar{
			C:   string(r),
			X:   50 + 40*math.Cos(rad),
			Y:   50 + 40*math.Sin(rad),
			Rot: deg + 90,
		})
	}

	svgBox := &Box{
		T: "svg", Label: "Stamp", X: 0, Y: 0, W: 100, H: 100, S: map[string]string{},
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path id="arc" d="M10 50 A40 40 0 1 1 90 50"/><text><textPath href="#arc">HELLO</textPath></text></svg>`,
		TextPaths: []TextPathInfo{{
			Text:       word,
			FontFamily: `"Go", sans-serif`,
			FontSize:   14,
			FontWeight: "400",
			Fill:       "rgb(17, 34, 51)",
			Chars:      chars,
		}},
	}

	res := Convert(page(el("", 0, 0, 200, 200, nil, svgBox)), Options{FontDirs: []string{dir}})
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", res.Warnings)
	}
	if len(res.Icons) != 1 {
		t.Fatalf("icons = %d, want 1", len(res.Icons))
	}
	markup := res.Icons[0].Markup
	if strings.Contains(markup, "<textPath") {
		t.Errorf("<textPath> should be stripped from SVG:\n%s", markup)
	}
	if !strings.Contains(markup, `id="Curved text / HELLO"`) {
		t.Errorf("missing Curved text group:\n%s", markup)
	}
	if got := strings.Count(markup, "<path "); got < 5 {
		t.Errorf("expected >=5 paths (1 base arc + 5 glyphs), got %d:\n%s", got, markup)
	}
	if !strings.Contains(markup, `fill="#112233"`) {
		t.Errorf("expected fill #112233 in glyph paths:\n%s", markup)
	}
}

func TestCurvedTextFallbackWhenFontMissing(t *testing.T) {
	emptyDir := t.TempDir()
	svgBox := &Box{
		T: "svg", Label: "Stamp", X: 10, Y: 20, W: 100, H: 100, S: map[string]string{},
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><text><textPath href="#arc">AB</textPath></text></svg>`,
		TextPaths: []TextPathInfo{{
			Text:       "AB",
			FontFamily: "NonExistentCurvedFont",
			FontSize:   12,
			Fill:       "#FF0000",
			Chars: []TextPathChar{
				{C: "A", X: 10, Y: 50, Rot: -15},
				{C: "B", X: 30, Y: 40, Rot: 15},
			},
		}},
	}

	res := Convert(page(el("", 0, 0, 200, 200, nil, svgBox)), Options{FontDirs: []string{emptyDir}})
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0].Message, "not found") {
		t.Fatalf("expected font-not-found warning, got %+v", res.Warnings)
	}
	if strings.Contains(res.Icons[0].Markup, "<textPath") {
		t.Errorf("<textPath> should be stripped in fallback too")
	}
	if len(res.Root.Children) != 2 {
		t.Fatalf("expected svg + fallback group, got %d children", len(res.Root.Children))
	}
	grp := res.Root.Children[1]
	if grp.Name != "Curved text / AB" || len(grp.Children) != 2 {
		t.Fatalf("fallback group = %q (%d children)", grp.Name, len(grp.Children))
	}
	if grp.Children[0].Type != "text" || grp.Children[0].Props["rotation"] != 15.0 {
		t.Errorf("first char = %s rot=%v", grp.Children[0].Type, grp.Children[0].Props["rotation"])
	}
	if grp.Children[1].Props["rotation"] != -15.0 {
		t.Errorf("second char rot=%v, want -15", grp.Children[1].Props["rotation"])
	}
}
