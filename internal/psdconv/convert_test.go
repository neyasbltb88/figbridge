package psdconv

import (
	"strings"
	"testing"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

func findNodeByName(n *htmlconv.Node, name string) *htmlconv.Node {
	if n.Name == name {
		return n
	}
	for _, ch := range n.Children {
		if found := findNodeByName(ch, name); found != nil {
			return found
		}
	}
	return nil
}

func TestConvertGoldenTreeFixtures(t *testing.T) {
	for _, name := range []string{"groups", "layer-mask", "pass-through", "fill-opacity"} {
		doc := loadGoldenDoc(t, name)
		conv := Convert(doc, Options{Hidden: true})
		if conv.Result.Root == nil {
			t.Fatalf("%s: nil root", name)
		}
		if conv.Result.Root.Type != "frame" {
			t.Fatalf("%s: root type = %s", name, conv.Result.Root.Type)
		}
	}

	gr := Convert(loadGoldenDoc(t, "groups"), Options{Hidden: true})
	var foundGroup bool
	var walk func(*htmlconv.Node)
	walk = func(n *htmlconv.Node) {
		if n.Type == "frame" && n.Key != "root" {
			foundGroup = true
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(gr.Result.Root)
	if !foundGroup {
		t.Fatalf("groups: expected a group frame")
	}
}

func TestConvertClippingArtboardsScaleHiddenBlend(t *testing.T) {
	doc := &PsdDoc{
		Width:  1000,
		Height: 800,
		DPI:    144, // default scale 0.5
		Layers: []PsdLayer{
			// Top-to-bottom: clipped overlay, base layer, hidden layer, unknown blend layer
			{
				ID: 1, Name: "Overlay", Kind: "pixel", Visible: true, Opacity: 1, FillOpacity: 1,
				BlendMode: "dissolve", Clipped: true, HasPixels: true,
				Bounds: Rect{Left: 20, Top: 30, Right: 120, Bottom: 130},
			},
			{
				ID: 2, Name: "Card", Kind: "pixel", Visible: true, Opacity: 0.8, FillOpacity: 1,
				BlendMode: "normal", Clipped: false, HasPixels: true,
				Bounds: Rect{Left: 10, Top: 10, Right: 210, Bottom: 210},
			},
			{
				ID: 3, Name: "Hidden", Kind: "pixel", Visible: false, Opacity: 1, FillOpacity: 1,
				BlendMode: "normal", HasPixels: true,
				Bounds: Rect{Left: 0, Top: 0, Right: 50, Bottom: 50},
			},
		},
	}

	// Hidden=false drops hidden layer, default scale=0.5 from 144dpi.
	res := Convert(doc, Options{Hidden: false})
	if res.Scale != 0.5 {
		t.Fatalf("scale = %v, want 0.5", res.Scale)
	}
	if res.Result.Root.Props["width"] != 500.0 || res.Result.Root.Props["height"] != 400.0 {
		t.Fatalf("root size = %v x %v", res.Result.Root.Props["width"], res.Result.Root.Props["height"])
	}
	if findNodeByName(res.Result.Root, "Hidden") != nil {
		t.Fatalf("hidden layer should be dropped when Hidden=false")
	}

	clip := findNodeByName(res.Result.Root, "Clip / Card")
	if clip == nil || len(clip.Children) != 3 {
		t.Fatalf("expected Clip / Card with 3 children (base, mask, clipped), got %+v", clip)
	}
	if clip.Children[1].Props["isMask"] != true || clip.Children[1].Props["maskType"] != "ALPHA" {
		t.Fatalf("second child should be ALPHA mask, got %+v", clip.Children[1].Props)
	}
	if clip.Children[2].Props["blendMode"] != "NORMAL" {
		t.Fatalf("dissolve should map to NORMAL, got %v", clip.Children[2].Props["blendMode"])
	}
	if len(res.Result.Warnings) == 0 || !strings.Contains(res.Result.Warnings[0].Message, "dissolve") {
		t.Fatalf("expected warning for dissolve blendMode, got %+v", res.Result.Warnings)
	}

	// Artboards test
	abDoc := &PsdDoc{
		Width: 1000, Height: 500, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 10, Name: "Desktop", Kind: "group", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "passthru",
				Artboard: &ArtboardInfo{Bounds: Rect{Left: 0, Top: 0, Right: 400, Bottom: 300}, Background: &RGBA{255, 255, 255, 255}},
				Children: []PsdLayer{
					{ID: 11, Name: "Bg", Kind: "pixel", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal", HasPixels: true, Bounds: Rect{Left: 10, Top: 20, Right: 110, Bottom: 120}},
					{
						ID: 12, Name: "PT", Kind: "group", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "passthru",
						Bounds: Rect{Left: 10, Top: 20, Right: 60, Bottom: 70},
						Children: []PsdLayer{
							{ID: 13, Name: "Child", Kind: "pixel", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal", HasPixels: true, Bounds: Rect{Left: 10, Top: 20, Right: 60, Bottom: 70}},
						},
					},
				},
			},
		},
	}
	abRes := Convert(abDoc, Options{Hidden: true})
	if abRes.Result.Root.Props["unwrap"] != true {
		t.Fatalf("expected unwrap: true on artboard root")
	}
	if len(abRes.Result.FrameRefs) != 1 || abRes.Result.FrameRefs[0].Title != "Desktop" {
		t.Fatalf("FrameRefs = %+v", abRes.Result.FrameRefs)
	}
	ptNode := findNodeByName(abRes.Result.Root, "PT")
	if ptNode == nil || ptNode.Props["blendMode"] != "PASS_THROUGH" {
		t.Fatalf("expected PASS_THROUGH on PT group, got %+v", ptNode)
	}
}

func TestFallbackSkipsEmptyPixelsLayer(t *testing.T) {
	doc := &PsdDoc{
		Width: 200, Height: 200, DPI: 72,
		Layers: []PsdLayer{
			{
				ID: 1, Name: "EmptyWarp", Kind: "text", Visible: true, Opacity: 1, FillOpacity: 1, BlendMode: "normal",
				HasPixels: false,
				Bounds:    Rect{Left: 10, Top: 10, Right: 100, Bottom: 40},
				Text: &TextInfo{
					Text:   "Arc",
					Warped: true,
					Runs:   []TextRun{{Start: 0, End: 3, Font: "Inter-Regular", Size: 12}},
				},
			},
		},
	}

	res := Convert(doc, Options{Hidden: true})
	if len(res.Result.Root.Children) != 0 {
		t.Fatalf("expected no image node without filePath, got %+v", res.Result.Root.Children)
	}
	if len(res.Images) != 0 {
		t.Fatalf("expected 0 image requests, got %d", len(res.Images))
	}
	if len(res.Result.Warnings) < 2 {
		t.Fatalf("expected warp + skipped warnings, got %+v", res.Result.Warnings)
	}
}
