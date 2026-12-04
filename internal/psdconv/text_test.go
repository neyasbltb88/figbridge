package psdconv

import (
	"math"
	"strings"
	"testing"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

func collectNodesByType(n *htmlconv.Node, typ string) []*htmlconv.Node {
	var out []*htmlconv.Node
	if n.Type == typ {
		out = append(out, n)
	}
	for _, ch := range n.Children {
		out = append(out, collectNodesByType(ch, typ)...)
	}
	return out
}

func TestConvertGoldenTextFixtures(t *testing.T) {
	for _, name := range []string{"text-layer", "text-paragraph-align"} {
		doc := loadGoldenDoc(t, name)
		conv := Convert(doc, Options{Hidden: true})
		texts := collectNodesByType(conv.Result.Root, "text")
		if len(texts) == 0 {
			t.Fatalf("%s: expected text nodes", name)
		}
		if len(conv.Result.Fonts) == 0 {
			t.Fatalf("%s: expected Fonts to be recorded", name)
		}
	}

	// text-complex has warp enabled, so it falls back to raster with a warning.
	tc := Convert(loadGoldenDoc(t, "text-complex"), Options{Hidden: true})
	if imgs := collectNodesByType(tc.Result.Root, "image"); len(imgs) == 0 {
		t.Fatalf("text-complex: expected raster fallback image")
	}
	hasWarp := false
	for _, w := range tc.Result.Warnings {
		if strings.Contains(w.Message, "warped") {
			hasWarp = true
		}
	}
	if !hasWarp {
		t.Fatalf("text-complex: expected warped warning, got %+v", tc.Result.Warnings)
	}
}

func TestConvertSyntheticTextGeometryAndFallback(t *testing.T) {
	doc := &PsdDoc{
		Width: 400, Height: 400, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "Centered", Kind: "text", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				Bounds: Rect{Left: 100, Top: 50, Right: 200, Bottom: 70},
				Text: &TextInfo{
					Text:      "Hi\rWorld\u0003!",
					Transform: TextTransform{XX: 0, XY: -1, YX: 1, YY: 0, TX: 150, TY: 60}, // 90 deg rotation
					Frame:     &Rect{Left: 0, Top: -10, Right: 100, Bottom: 10},
					Runs: []TextRun{
						{Start: 0, End: 2, Font: "Inter-Regular", Size: 20, Color: RGBA{255, 0, 0, 255}, Leading: "auto"},
						{Start: 2, End: 9, Font: "Inter-Regular", Size: 16, Color: RGBA{10, 20, 30, 255}, Leading: "auto", FauxBold: true},
					},
					Paragraphs: []TextParagraph{{Start: 0, End: 9, Align: "center"}},
				},
			},
			{
				ID: 2, Name: "Warped", Kind: "text", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				HasPixels: true, Bounds: Rect{Left: 0, Top: 0, Right: 50, Bottom: 20},
				Text: &TextInfo{
					Text:      "Arc",
					Transform: TextTransform{XX: 1, YY: 1},
					Warped:    true,
					Runs:      []TextRun{{Start: 0, End: 3, Font: "Inter-Regular", Size: 12}},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	texts := collectNodesByType(res.Result.Root, "text")
	if len(texts) != 1 {
		t.Fatalf("expected 1 text node, got %d", len(texts))
	}
	tn := texts[0]
	if tn.Props["text"] != "Hi\nWorld\u2028!" {
		t.Fatalf("text = %q", tn.Props["text"])
	}
	if tn.Props["textAlignHorizontal"] != "CENTER" || tn.Props["textAutoResize"] != "HEIGHT" {
		t.Fatalf("align/autoResize = %v / %v", tn.Props["textAlignHorizontal"], tn.Props["textAutoResize"])
	}
	if rot, ok := tn.Props["rotation"].(float64); !ok || math.Abs(rot-(-90)) > 0.1 {
		t.Fatalf("rotation = %v, want -90", tn.Props["rotation"])
	}
	if tn.Props["width"] != 120.0 { // 100 + 20%
		t.Fatalf("width = %v, want 120", tn.Props["width"])
	}
	if _, ok := tn.Props["ranges"]; !ok {
		t.Fatalf("expected ranges for multi-run text")
	}
	// 90 deg rotation: localTop < 0, tr.XY = -1 -> docX = tr.TX + localTop*(-1) > tr.TX (150)
	if x, ok := tn.Props["x"].(float64); !ok || x <= 150 {
		t.Fatalf("rotated point text x = %v, want > 150", tn.Props["x"])
	}

	imgs := collectNodesByType(res.Result.Root, "image")
	if len(imgs) != 1 || imgs[0].Name != "Warped" {
		t.Fatalf("expected Warped to fall back to image, got %+v", imgs)
	}
	hasWarpWarn := false
	for _, w := range res.Result.Warnings {
		if strings.Contains(w.Message, "warped") {
			hasWarpWarn = true
		}
	}
	if !hasWarpWarn {
		t.Fatalf("expected warped warning, got %+v", res.Result.Warnings)
	}
}

func TestTextColorOverlayStripsRangeColors(t *testing.T) {
	doc := &PsdDoc{
		Width: 300, Height: 200, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "Colored", Kind: "text", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				Bounds: Rect{Left: 10, Top: 10, Right: 150, Bottom: 40},
				Text: &TextInfo{
					Text:      "Hello",
					Transform: TextTransform{XX: 1, YY: 1, TX: 10, TY: 30},
					Runs: []TextRun{
						{Start: 0, End: 2, Font: "Inter-Regular", Size: 16, Color: RGBA{255, 0, 0, 255}, Leading: "auto"},
						{Start: 2, End: 5, Font: "Inter-Regular", Size: 16, Color: RGBA{0, 0, 255, 255}, Leading: "auto"},
					},
					Paragraphs: []TextParagraph{{Start: 0, End: 5, Align: "left"}},
				},
				Effects: []Effect{
					{Type: "colorOverlay", Opacity: 1, Color: &RGBA{0, 255, 0, 255}},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	texts := collectNodesByType(res.Result.Root, "text")
	if len(texts) != 1 {
		t.Fatalf("expected 1 text, got %d", len(texts))
	}
	if texts[0].Props["fillColor"] != "#00FF00" {
		t.Fatalf("fillColor = %v, want #00FF00", texts[0].Props["fillColor"])
	}
	if _, hasRanges := texts[0].Props["ranges"]; hasRanges {
		t.Fatalf("expected ranges to be stripped when only colors differed, got %#v", texts[0].Props["ranges"])
	}
}

func TestPointTextLeftAndBoxVerticalCenter(t *testing.T) {
	doc := &PsdDoc{
		Width: 400, Height: 200, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "LeftPoint", Kind: "text", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				Bounds: Rect{Left: 10, Top: 10, Right: 110, Bottom: 30},
				Text: &TextInfo{
					Text:       "Single line",
					Transform:  TextTransform{XX: 1, YY: 1, TX: 10, TY: 26},
					Runs:       []TextRun{{Start: 0, End: 11, Font: "Inter-Regular", Size: 16, Leading: "auto"}},
					Paragraphs: []TextParagraph{{Start: 0, End: 11, Align: "left"}},
				},
			},
			{
				ID: 2, Name: "BtnLabel", Kind: "text", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				HasPixels: true,
				Bounds:    Rect{Left: 50, Top: 118, Right: 150, Bottom: 132}, // center = 125
				Text: &TextInfo{
					Text:       "Order",
					Transform:  TextTransform{XX: 1, YY: 1, TX: 20, TY: 100},
					Box:        &Rect{Left: 0, Top: 0, Right: 160, Bottom: 50}, // center = 125
					Runs:       []TextRun{{Start: 0, End: 5, Font: "Inter-Regular", Size: 14, Leading: "auto"}},
					Paragraphs: []TextParagraph{{Start: 0, End: 5, Align: "center"}},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	texts := collectNodesByType(res.Result.Root, "text")
	if len(texts) != 2 {
		t.Fatalf("expected 2 text nodes, got %d", len(texts))
	}
	// Bottom-to-top: BtnLabel first, LeftPoint second
	btn, left := texts[0], texts[1]
	if left.Props["textAutoResize"] != "WIDTH_AND_HEIGHT" {
		t.Fatalf("LeftPoint textAutoResize = %v, want WIDTH_AND_HEIGHT", left.Props["textAutoResize"])
	}
	if _, hasW := left.Props["width"]; hasW {
		t.Fatalf("LeftPoint should omit width, got %v", left.Props["width"])
	}
	if btn.Props["textAlignVertical"] != "CENTER" {
		t.Fatalf("BtnLabel textAlignVertical = %v, want CENTER", btn.Props["textAlignVertical"])
	}
}
