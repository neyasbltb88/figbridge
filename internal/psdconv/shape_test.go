package psdconv

import (
	"math"
	"strings"
	"testing"
)

func TestConvertGoldenShapeFixtures(t *testing.T) {
	vl := Convert(loadGoldenDoc(t, "vector-layer"), Options{Hidden: true})
	if len(collectNodesByType(vl.Result.Root, "svg")) == 0 && len(collectNodesByType(vl.Result.Root, "rectangle")) == 0 {
		t.Fatalf("vector-layer: expected editable shape node")
	}

	vc := Convert(loadGoldenDoc(t, "vector-complex"), Options{Hidden: true})
	// vector-complex has either svg/shape or raster fallback with warning
	if len(vc.Result.Root.Children) == 0 {
		t.Fatalf("vector-complex: expected children")
	}
}

func TestConvertSyntheticRoundedRectAndGradient(t *testing.T) {
	doc := &PsdDoc{
		Width: 400, Height: 400, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "Card", Kind: "shape", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				Bounds: Rect{Left: 10, Top: 20, Right: 110, Bottom: 120},
				Shape: &ShapeInfo{
					Primitives: []ShapePrimitive{
						{
							Type:   "roundedRectangle",
							Bounds: Rect{Left: 10, Top: 20, Right: 110, Bottom: 120},
							Radii:  &[4]float64{8, 8, 12, 12},
						},
					},
					Fill: Fill{
						Type: "gradient",
						Gradient: &Gradient{
							Style: "linear",
							Angle: 90,
							Scale: 1,
							Stops: []GradientStop{
								{Position: 0, Color: RGBA{255, 0, 0, 255}},
								{Position: 1, Color: RGBA{0, 0, 255, 255}},
							},
						},
					},
					Stroke: &Stroke{
						Width:     2,
						Alignment: "outside",
						Opacity:   1,
						Dashes:    []float64{4, 2},
						Fill:      Fill{Type: "solid", Color: &RGBA{0, 0, 0, 255}},
					},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	rects := collectNodesByType(res.Result.Root, "rectangle")
	if len(rects) != 1 {
		t.Fatalf("expected 1 rectangle, got %d", len(rects))
	}
	r := rects[0]
	if r.Props["strokeAlign"] != "OUTSIDE" || r.Props["strokeWeight"] != 2.0 {
		t.Fatalf("stroke = %v / %v", r.Props["strokeAlign"], r.Props["strokeWeight"])
	}
	radii, ok := r.Props["cornerRadius"].([]float64)
	if !ok || len(radii) != 4 || radii[0] != 8 || radii[2] != 12 {
		t.Fatalf("cornerRadius = %#v", r.Props["cornerRadius"])
	}
	fills, ok := r.Props["fills"].([]interface{})
	if !ok || len(fills) != 1 {
		t.Fatalf("fills = %#v", r.Props["fills"])
	}
	paint := fills[0].(map[string]interface{})
	if paint["type"] != "GRADIENT_LINEAR" {
		t.Fatalf("gradient type = %v", paint["type"])
	}
	tr := paint["gradientTransform"].([][]float64)
	if math.Abs(tr[0][0]) > 0.01 || math.Abs(tr[0][1]-(-1)) > 0.01 {
		t.Fatalf("90deg gradientTransform = %#v", tr)
	}

	// Reflected gradient -> raster fallback with warning
	doc.Layers[0].Shape.Fill.Gradient.Style = "reflected"
	doc.Layers[0].HasPixels = true
	resRefl := Convert(doc, Options{Hidden: true})
	if len(collectNodesByType(resRefl.Result.Root, "image")) != 1 {
		t.Fatalf("expected reflected gradient to fall back to image")
	}
	if len(resRefl.Result.Warnings) == 0 || !strings.Contains(resRefl.Result.Warnings[0].Message, "reflected") {
		t.Fatalf("expected reflected warning, got %+v", resRefl.Result.Warnings)
	}
}
