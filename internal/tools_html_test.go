package internal

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

func TestValidateHTMLToTree(t *testing.T) {
	cases := []struct {
		params  map[string]interface{}
		wantErr string
	}{
		{map[string]interface{}{}, "filePath is required"},
		{map[string]interface{}{"filePath": "page.txt"}, "must be an .html file"},
		{map[string]interface{}{"filePath": "page.html"}, ""},
		{map[string]interface{}{"filePath": "page.html", "width": -100.0}, "width must be a positive number"},
		{map[string]interface{}{"filePath": "page.html", "frames": []interface{}{"1", 2.0}}, "frames must be a list of strings"},
		{map[string]interface{}{"filePath": "page.html", "frames": []interface{}{"1", "Логотип"}}, ""},
		{map[string]interface{}{"filePath": "page.html", "excludeComponents": []interface{}{"card"}}, ""},
		{map[string]interface{}{"filePath": "page.html", "assetsOnly": "yes"}, "assetsOnly must be true or false"},
		{map[string]interface{}{"filePath": "page.html", "placeReference": "yes"}, "placeReference must be true or false"},
		{map[string]interface{}{"filePath": "page.html", "placeReference": false}, ""},
		{map[string]interface{}{"filePath": "page.html", "key": "card", "assetsOnly": true}, "drop assetsOnly"},
		{map[string]interface{}{"filePath": "page.html", "key": "card"}, ""},
	}
	for i, c := range cases {
		got := ValidateHTMLToTree(c.params)
		if c.wantErr == "" && got != "" {
			t.Errorf("case %d: unexpected error %q", i, got)
		}
		if c.wantErr != "" && !strings.Contains(got, c.wantErr) {
			t.Errorf("case %d: error %q, want %q", i, got, c.wantErr)
		}
	}
}

func TestReferencePlacements(t *testing.T) {
	// An ordinary page: one Reference the size of the screenshot, left of the layout.
	s := &htmlconv.Summary{Reference: `C:\x\page.figma\reference.png`, ReferenceW: 1920, ReferenceH: 1080}
	refs := referencePlacements(s, "page.html")
	if len(refs) != 1 || refs[0].Name != "Reference" || refs[0].X != -2020 || refs[0].Y != 0 || refs[0].W != 1920 {
		t.Fatalf("refs = %+v", refs)
	}
	// A board: one Reference / <frame> per frame, stacked with the board's 160px step.
	s = &htmlconv.Summary{FrameRefs: []htmlconv.FrameRef{
		{Key: "a", Title: "01 — A", W: 1920, H: 1080, File: "frames/01-01-a.png"},
		{Key: "b", Title: "02 — B", W: 1920, H: 1080, File: "frames/02-02-b.png"},
	}}
	refs = referencePlacements(s, "page.html")
	if len(refs) != 2 || refs[0].Name != "Reference / 01 — A" || refs[1].Y != 1240 {
		t.Fatalf("refs = %+v", refs)
	}
	if !strings.HasSuffix(refs[1].File, filepath.Join("frames", "02-02-b.png")) {
		t.Errorf("file = %q", refs[1].File)
	}
	// Nothing to place without a screenshot.
	if refs := referencePlacements(&htmlconv.Summary{}, "page.html"); refs != nil {
		t.Errorf("no reference → no placements: %+v", refs)
	}
}

func TestTreeKeysValidation(t *testing.T) {
	if _, msg := treeKeys(map[string]interface{}{"keys": "screen"}, true); msg == "" {
		t.Error("a string keys must fail")
	}
	if _, msg := treeKeys(map[string]interface{}{"keys": []interface{}{"screen", 5.0}}, true); msg == "" {
		t.Error("non-string entries must fail")
	}
	if _, msg := treeKeys(map[string]interface{}{"keys": []interface{}{"screen"}}, false); msg == "" {
		t.Error("keys with an inline tree must fail")
	}
	keys, msg := treeKeys(map[string]interface{}{"keys": []interface{}{"screen", "components"}}, true)
	if msg != "" || len(keys) != 2 {
		t.Errorf("keys = %v, %q", keys, msg)
	}
	if keys, msg := treeKeys(map[string]interface{}{}, true); msg != "" || keys != nil {
		t.Errorf("no keys param: %v, %q", keys, msg)
	}
}

func TestRenderShortTreeAnswer(t *testing.T) {
	data := map[string]interface{}{
		"root":         map[string]interface{}{"id": "1:2", "type": "FRAME"},
		"createdCount": 190.0,
		"warnings":     []interface{}{"w1"},
		"ids":          map[string]interface{}{"page": "1:2", "components": "1:3", "card-7": "1:40"},
		"nodes":        map[string]interface{}{"page": map[string]interface{}{"id": "1:2"}, "card-7": map[string]interface{}{"id": "1:40"}},
	}
	res, err := renderShortTreeAnswer(data, []string{"page", "components", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	out := texts(res)[0]
	for _, gone := range []string{"card-7", "1:40"} {
		if strings.Contains(out, gone) {
			t.Errorf("the short answer keeps only the asked keys, found %q in %s", gone, out)
		}
	}
	for _, want := range []string{`"createdCount":190`, `"1:2"`, `"1:3"`, "w1"} {
		if !strings.Contains(out, want) {
			t.Errorf("the short answer lacks %q: %s", want, out)
		}
	}
	// Without keys: no id maps at all.
	res, _ = renderShortTreeAnswer(data, nil)
	out = texts(res)[0]
	if strings.Contains(out, `"ids"`) || strings.Contains(out, `"nodes"`) {
		t.Errorf("no keys asked, no ids returned: %s", out)
	}
}

// A reference that failed to land is not reported as placed: its error and the import_image
// call to place it are printed, and the run does not count as fully placed.
func TestWritePlacementsPartialFailure(t *testing.T) {
	var out bytes.Buffer
	all := writePlacements(&out, []placedReference{
		{referencePlacement: referencePlacement{Name: "Reference / 01 — A", File: "a.png", X: -2020, W: 1920, H: 1080}, ID: "1:2"},
		{referencePlacement: referencePlacement{Name: "Reference / 02 — B", File: "b.png", X: -2020, Y: 1240, W: 1920, H: 1080}, Err: "plugin disconnected"},
	})
	text := out.String()
	if all {
		t.Error("a failed reference → not all placed")
	}
	for _, want := range []string{
		"references placed on the current page, locked, left of the layout: Reference / 01 — A (1:2)\n",
		"Reference / 02 — B: plugin disconnected",
		`import_image {"filePath": "b.png", "name": "Reference / 02 — B", "x": -2020, "y": 1240`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, `"filePath": "a.png"`) {
		t.Errorf("a placed reference gets no import_image call:\n%s", text)
	}
	out.Reset()
	if !writePlacements(&out, []placedReference{{referencePlacement: referencePlacement{Name: "Reference"}, ID: "1:2"}}) {
		t.Error("every reference placed → true")
	}
}
