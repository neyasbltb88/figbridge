package internal

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePlugin answers lint_layout and get_screenshot the way the plugin does.
type fakePlugin struct {
	shot  []byte
	calls []string
	scale float64
}

func (f *fakePlugin) Send(_ context.Context, tool string, _ []string, params map[string]interface{}) (BridgeResponse, error) {
	f.calls = append(f.calls, tool)
	switch tool {
	case "lint_layout":
		if params["withBoxes"] != true {
			return BridgeResponse{Error: "withBoxes not asked"}, nil
		}
		return BridgeResponse{Data: map[string]interface{}{
			"nodeId": "5:1", "name": "Screen",
			"score":              map[string]interface{}{"total": 33.0, "max": 66.0, "parts": map[string]interface{}{"A1": 0.0}},
			"structuralFindings": 2.0,
			"findings":           []interface{}{map[string]interface{}{"rule": "no-auto-layout", "nodeId": "5:2"}},
			"boxes": []interface{}{
				map[string]interface{}{"id": "5:1", "name": "Screen", "type": "FRAME", "x": 0.0, "y": 0.0, "width": 400.0, "height": 200.0, "depth": 0.0},
				map[string]interface{}{"id": "5:2", "name": "Header", "type": "FRAME", "x": 0.0, "y": 0.0, "width": 400.0, "height": 60.0, "depth": 1.0},
			},
		}}, nil
	case "get_screenshot":
		f.scale, _ = params["scale"].(float64)
		return BridgeResponse{Data: map[string]interface{}{"exports": []interface{}{
			map[string]interface{}{"nodeId": "5:1", "nodeName": "Screen", "format": "PNG", "base64": base64.StdEncoding.EncodeToString(f.shot)},
		}}}, nil
	}
	return BridgeResponse{Error: "unexpected " + tool}, nil
}

func screenPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if y < h*3/10 {
				c = color.RGBA{28, 28, 28, 255}
			}
			if y > h/2 && y < h/2+h/15 && x > w/10 && x < w/2 && x%(w/100)*2 < w/100 {
				c = color.RGBA{20, 20, 20, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func TestScoreLayoutBuildsTheReport(t *testing.T) {
	dir := t.TempDir()
	ref := filepath.Join(dir, "ref.png")
	os.WriteFile(ref, screenPNG(t, 800, 400), 0644)
	// The root is 400×200, the reference 800 wide: a Retina picture, scaled down to 1×; the root is rendered at scale 1.
	p := &fakePlugin{shot: screenPNG(t, 800, 400)}
	r, shot, err := scoreLayout(context.Background(), p, map[string]interface{}{"nodeId": "5-1", "referencePath": ref})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.calls, ",") != "lint_layout,get_screenshot" || p.scale != 1 || len(shot) == 0 {
		t.Fatalf("calls %v scale %v", p.calls, p.scale)
	}
	// Structure 33 of 66 → 35; the same picture → similarity 100 → total 35 + 30.
	if r.Score.Structure != 35 || r.Score.Similarity != 100 || r.Score.Total != 65 || r.Score.Parts["A"] != 33 {
		t.Fatalf("score %+v", r.Score)
	}
	if r.StructuralFindings != 2 || len(r.LintFindings) != 1 || len(r.Findings) != 0 || r.Root["width"] != 400.0 {
		t.Fatalf("report %+v", r)
	}
}

func TestScoreLayoutErrors(t *testing.T) {
	p := &fakePlugin{}
	cases := []struct {
		args map[string]interface{}
		want string
	}{
		{map[string]interface{}{"referencePath": "ref.png"}, "nodeId is required"},
		{map[string]interface{}{"nodeId": "5:1"}, "pass one of referencePath"},
		{map[string]interface{}{"nodeId": "5:1", "referencePath": "x.png", "referenceNodeId": "5:9"}, "pass one of referencePath"},
		{map[string]interface{}{"nodeId": "5:1", "referenceNodeId": "bad"}, "referenceNodeId must use colon format"},
		{map[string]interface{}{"nodeId": "5:1", "referencePath": "x.png", "maxFindings": 0.0}, "maxFindings must be a positive number"},
		{map[string]interface{}{"nodeId": "5:1", "referencePath": filepath.Join(t.TempDir(), "missing.png")}, "referencePath:"},
	}
	for _, c := range cases {
		_, _, err := scoreLayout(context.Background(), p, c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error %v, want %q", c.args, err, c.want)
		}
	}
	if len(p.calls) != 0 {
		t.Fatalf("the plugin was called: %v", p.calls)
	}
}

type pagesPlugin struct{}

func (pagesPlugin) Send(_ context.Context, tool string, _ []string, params map[string]interface{}) (BridgeResponse, error) {
	switch tool {
	case "get_pages":
		return BridgeResponse{Data: map[string]interface{}{"pages": []interface{}{
			map[string]interface{}{"id": "1:0", "name": "Cover"}, map[string]interface{}{"id": "92:4513", "name": "Run D2b"},
		}}}, nil
	case "get_metadata":
		if params["nodeId"] != "92:4513" {
			return BridgeResponse{Error: "wrong page"}, nil
		}
		return BridgeResponse{Data: map[string]interface{}{"xml": `<page id="92:4513" name="Run D2b">
  <frame id="92:4514" name="Components" x="0" y="0" width="884" height="1470" childCount="35" />
  <frame id="92:4788" name="Catalog · techmart" x="1000" y="0" width="1280" height="1316" childCount="4" />
  <frame id="92:9000" name="Draft" x="0" y="2000" width="200" height="200" />
</page>`}}, nil
	}
	return BridgeResponse{Error: "unexpected " + tool}, nil
}

func TestRootOfPage(t *testing.T) {
	id, err := RootOfPage(context.Background(), pagesPlugin{}, "Run D2b")
	if err != nil || id != "92:4788" {
		t.Fatalf("%q %v", id, err)
	}
	if _, err := RootOfPage(context.Background(), pagesPlugin{}, "Run X"); err == nil || !strings.Contains(err.Error(), `"Cover"`) {
		t.Fatalf("%v", err)
	}
}

func TestScoreLayoutReferenceOnCanvas(t *testing.T) {
	p := &fakePlugin{shot: screenPNG(t, 800, 400)}
	r, _, err := scoreLayout(context.Background(), p, map[string]interface{}{"nodeId": "5:1", "referenceNodeId": "5-9"})
	if err != nil {
		t.Fatal(err)
	}
	// The reference is rendered at its own size first, then the root at the reference's width ÷ its density.
	if strings.Join(p.calls, ",") != "get_screenshot,lint_layout,get_screenshot" || p.scale != 1 {
		t.Fatalf("calls %v scale %v", p.calls, p.scale)
	}
	if r.Score.Similarity != 100 || r.Reference["nodeId"] != "5:9" || r.Reference["width"] != 800 {
		t.Fatalf("score %+v reference %v", r.Score, r.Reference)
	}
}
