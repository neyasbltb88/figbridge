package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func texts(r *mcp.CallToolResult) []string {
	var out []string
	for _, c := range r.Content {
		if t, ok := c.(mcp.TextContent); ok {
			out = append(out, t.Text)
		}
	}
	return out
}

func TestUseFigmaDescriptionPointsAtSkillsOnlyWhenServed(t *testing.T) {
	for _, ref := range []string{"skill://", "figma-plugin-api", "figma-layout", "figma-edit"} {
		if strings.Contains(useFigmaDescriptionFor(false), ref) {
			t.Errorf("description without skills mentions %q", ref)
		}
		if !strings.Contains(useFigmaDescriptionFor(true), ref) {
			t.Errorf("description with skills lacks %q", ref)
		}
	}
}

func images(r *mcp.CallToolResult) []mcp.ImageContent {
	var out []mcp.ImageContent
	for _, c := range r.Content {
		if i, ok := c.(mcp.ImageContent); ok {
			out = append(out, i)
		}
	}
	return out
}

func TestRenderExecOutputSuccess(t *testing.T) {
	r := renderExecOutput(execOutput{
		OK:       true,
		Result:   json.RawMessage(`{"id":"1:2"}`),
		Logs:     []string{"hello"},
		Warnings: []string{"placeholder left on"},
		Files: []execFile{
			{Name: "Card (10x10 at 0,0).png", MIMEType: "image/png", Base64: "iVBORw0KGgo="},
			{Name: "notes.txt", MIMEType: "text/plain", Text: "plain"},
		},
	})
	if r.IsError {
		t.Fatal("unexpected error result")
	}
	got := texts(r)
	want := []string{`{"id":"1:2"}`, "Warnings:\n- placeholder left on", "console:\nhello", "Card (10x10 at 0,0).png", "notes.txt:\nplain"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("texts = %q, want %q", got, want)
	}
	if imgs := images(r); len(imgs) != 1 || imgs[0].MIMEType != "image/png" {
		t.Fatalf("images = %+v", imgs)
	}
}

func TestRenderExecOutputUndefinedResult(t *testing.T) {
	r := renderExecOutput(execOutput{OK: true})
	if got := texts(r); len(got) != 1 || got[0] != "null" {
		t.Fatalf("texts = %q", got)
	}
}

func TestRenderExecOutputError(t *testing.T) {
	safe := false
	r := renderExecOutput(execOutput{OK: false, Error: "boom (script line 3:7)", Safe: &safe})
	if !r.IsError {
		t.Fatal("expected isError")
	}
	var body map[string]interface{}
	if err := json.Unmarshal([]byte(texts(r)[0]), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "boom (script line 3:7)" || body["safeToRetryWithoutCanvasRead"] != false {
		t.Fatalf("body = %v", body)
	}
}

func TestRenderExecOutputLimits(t *testing.T) {
	big := json.RawMessage(`"` + strings.Repeat("x", maxExecResultBytes) + `"`)
	r := renderExecOutput(execOutput{OK: true, Result: big})
	if !r.IsError || !strings.Contains(texts(r)[0], "Return a narrower selection") {
		t.Fatalf("expected a size error, got %q", texts(r))
	}
	huge := strings.Repeat("A", maxExecImageBytes+4)
	r = renderExecOutput(execOutput{OK: true, Files: []execFile{{Name: "big.png", MIMEType: "image/png", Base64: huge}}})
	if len(images(r)) != 0 || !strings.Contains(strings.Join(texts(r), "\n"), "Not included") {
		t.Fatalf("expected the image to be dropped, got %q", texts(r))
	}
}

func TestExecuteUseFigmaRejectsLargeOrEmptyRequests(t *testing.T) {
	r, _ := executeUseFigma(context.Background(), nil, map[string]interface{}{"code": strings.Repeat("a", maxExecRequestBytes)})
	if !r.IsError || !strings.Contains(texts(r)[0], "over the 100 KiB limit") {
		t.Fatalf("got %q", texts(r))
	}
	r, _ = executeUseFigma(context.Background(), nil, map[string]interface{}{"code": "  "})
	if !r.IsError || texts(r)[0] != "code is required" {
		t.Fatalf("got %q", texts(r))
	}
}

func TestValidateRPCUseFigmaAndNodeIDs(t *testing.T) {
	if msg := ValidateRPC("use_figma", nil, map[string]interface{}{"code": ""}); msg != "code is required" {
		t.Fatalf("got %q", msg)
	}
	if msg := ValidateRPC("use_figma", nil, map[string]interface{}{"code": "return 1"}); msg != "" {
		t.Fatalf("got %q", msg)
	}
	if msg := ValidateRPC("get_metadata", nil, map[string]interface{}{"nodeId": "abc"}); msg == "" {
		t.Fatal("expected an invalid nodeId error")
	}
	if msg := ValidateRPC("get_metadata", nil, map[string]interface{}{}); msg != "" {
		t.Fatalf("got %q", msg)
	}
	if got := NormalizeNodeID("34-58"); got != "34:58" {
		t.Fatalf("NormalizeNodeID = %q", got)
	}
	for _, id := range []string{"I54:407;54:282", "I1:2;3:4;5:6"} {
		if !ValidNodeID(id) {
			t.Fatalf("instance layer id %q rejected", id)
		}
	}
	for _, id := range []string{"I54:407", "54:407;54:282", "I54:407;"} {
		if ValidNodeID(id) {
			t.Fatalf("%q accepted", id)
		}
	}
}

func TestRenderScreenshots(t *testing.T) {
	svg := base64.StdEncoding.EncodeToString([]byte("<svg/>"))
	r, _ := renderScreenshots(BridgeResponse{Data: map[string]interface{}{
		"exports": []interface{}{
			map[string]interface{}{"nodeId": "1:2", "nodeName": "Card", "format": "PNG", "base64": "iVBO", "width": 320.4, "height": 98, "x": 420, "y": 0},
			map[string]interface{}{"nodeId": "1:3", "nodeName": "Icon", "format": "SVG", "base64": svg, "width": 24, "height": 24, "x": 0, "y": 0},
		},
	}}, nil)
	got := texts(r)
	if got[0] != "Card (320x98 at 420,0) — node 1:2, PNG" || got[1] != "Icon (24x24 at 0,0) — node 1:3, SVG\n<svg/>" {
		t.Fatalf("texts = %q", got)
	}
	if imgs := images(r); len(imgs) != 1 || imgs[0].Data != "iVBO" {
		t.Fatalf("images = %+v", imgs)
	}
}

func TestRenderScreenshotsSaysScaleWasLowered(t *testing.T) {
	r, _ := renderScreenshots(BridgeResponse{Data: map[string]interface{}{
		"exports": []interface{}{
			map[string]interface{}{"nodeId": "1:2", "nodeName": "Page", "format": "PNG", "base64": "iVBO", "width": 1440, "height": 6000, "x": 0, "y": 0, "scale": 1.28, "scaledDown": true},
		},
	}}, nil)
	if got := texts(r); got[0] != "Page (1440x6000 at 0,0) — node 1:2, PNG, scale lowered to 1.28 to keep the long side within 7680 px" {
		t.Fatalf("texts = %q", got)
	}
}
