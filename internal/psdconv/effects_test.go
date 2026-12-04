package psdconv

import (
	"math"
	"strings"
	"testing"
)

func TestConvertGoldenEffectsFixture(t *testing.T) {
	doc := loadGoldenDoc(t, "effects")
	res := Convert(doc, Options{Hidden: true})

	// Every effect in the fixture either became a Figma effect/fill/stroke or produced a warning.
	hasEffects := false
	var walk func(n interface{})
	_ = walk
	for _, ch := range res.Result.Root.Children {
		if _, ok := ch.Props["effects"]; ok {
			hasEffects = true
		}
	}
	if !hasEffects {
		t.Fatalf("effects fixture: expected at least one node with effects")
	}
	hasBevelOrSatinWarn := false
	for _, w := range res.Result.Warnings {
		if strings.Contains(w.Message, "bevel") || strings.Contains(w.Message, "satin") {
			hasBevelOrSatinWarn = true
		}
	}
	if !hasBevelOrSatinWarn {
		t.Fatalf("effects fixture: expected bevel/satin warnings, got %+v", res.Result.Warnings)
	}
}

func TestConvertSyntheticShadowAndOverlayEffects(t *testing.T) {
	doc := &PsdDoc{
		Width: 200, Height: 200, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "Box", Kind: "shape", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				Bounds: Rect{Left: 10, Top: 10, Right: 110, Bottom: 110},
				Shape: &ShapeInfo{
					Primitives: []ShapePrimitive{{Type: "rectangle", Bounds: Rect{Left: 10, Top: 10, Right: 110, Bottom: 110}}},
					Fill:       Fill{Type: "solid", Color: &RGBA{255, 255, 255, 255}},
				},
				Effects: []Effect{
					{Type: "dropShadow", Opacity: 0.5, Color: &RGBA{0, 0, 0, 255}, Angle: 120, Distance: 10, Size: 8, Spread: 25},
					{Type: "colorOverlay", Opacity: 1, Color: &RGBA{255, 0, 0, 255}},
					{Type: "bevel", Opacity: 1, Size: 5},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	rects := collectNodesByType(res.Result.Root, "rectangle")
	if len(rects) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(rects))
	}
	r := rects[0]
	if r.Props["fillColor"] != "#FF0000" {
		t.Fatalf("colorOverlay fillColor = %v, want #FF0000", r.Props["fillColor"])
	}
	fxs := r.Props["effects"].([]map[string]interface{})
	if len(fxs) != 1 || fxs[0]["type"] != "DROP_SHADOW" {
		t.Fatalf("effects = %#v", fxs)
	}
	// angle=120, distance=10 -> offsetX = -cos(120)*10 = +5, offsetY = sin(120)*10 = +8.66
	ox := fxs[0]["offsetX"].(float64)
	oy := fxs[0]["offsetY"].(float64)
	if math.Abs(ox-5.0) > 0.05 || math.Abs(oy-8.66) > 0.05 {
		t.Fatalf("offset = (%v, %v), want (5, 8.66)", ox, oy)
	}
	if fxs[0]["spread"] != 2.0 { // 8 * 25 / 100
		t.Fatalf("spread = %v, want 2", fxs[0]["spread"])
	}
	if len(res.Result.Warnings) == 0 || !strings.Contains(res.Result.Warnings[0].Message, "bevel") {
		t.Fatalf("expected bevel warning, got %+v", res.Result.Warnings)
	}
}

func TestSVGShapeColorOverlayAndStrokeBakedIntoSVG(t *testing.T) {
	doc := &PsdDoc{
		Width: 200, Height: 200, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "Blob", Kind: "shape", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				Bounds: Rect{Left: 10, Top: 10, Right: 60, Bottom: 60},
				Shape: &ShapeInfo{
					Paths: []SvgPath{{Op: 1, D: "M10 10 L60 10 L60 60 Z"}},
					Fill:  Fill{Type: "solid", Color: &RGBA{0, 0, 0, 255}},
				},
				Effects: []Effect{
					{Type: "colorOverlay", Opacity: 1, Color: &RGBA{0, 255, 0, 255}},
					{Type: "stroke", Opacity: 1, Size: 2, Position: "center", Color: &RGBA{0, 0, 255, 255}},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	svgs := collectNodesByType(res.Result.Root, "svg")
	if len(svgs) != 1 {
		t.Fatalf("expected 1 svg node, got %d", len(svgs))
	}
	if _, ok := svgs[0].Props["fillColor"]; ok {
		t.Fatalf("svg node should not have fillColor on outer frame")
	}
	if _, ok := svgs[0].Props["strokeColor"]; ok {
		t.Fatalf("svg node should not have strokeColor on outer frame")
	}
	if len(res.SVGs) != 1 {
		t.Fatalf("expected 1 SVG asset, got %d", len(res.SVGs))
	}
	markup := string(res.SVGs[0].Data)
	if !strings.Contains(markup, "#00FF00") || !strings.Contains(markup, "#0000FF") {
		t.Fatalf("expected overlay fill and stroke in SVG markup, got %s", markup)
	}
}
