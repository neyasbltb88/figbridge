package internal

import (
	"strings"
	"testing"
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
