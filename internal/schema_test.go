package internal

import (
	"strings"
	"testing"
)

func TestValidateComponentsFlag(t *testing.T) {
	if msg := ValidateHTMLToTree(map[string]interface{}{"filePath": "a.html", "components": false}); msg != "" {
		t.Fatalf("valid components=false: %s", msg)
	}
	if msg := ValidateHTMLToTree(map[string]interface{}{"filePath": "a.html", "components": "false"}); !strings.Contains(msg, "components must be true or false") {
		t.Fatalf("non-bool components: %q", msg)
	}
	if msg := ValidateHTMLToTree(map[string]interface{}{
		"filePath":          "a.html",
		"components":        false,
		"excludeComponents": []interface{}{"card-1"},
	}); !strings.Contains(msg, "excludeComponents cannot be used when components is false") {
		t.Fatalf("excludeComponents with components=false: %q", msg)
	}

	if msg := ValidateRPC("lint_layout", nil, map[string]interface{}{"components": false}); msg != "" {
		t.Fatalf("lint_layout components=false: %s", msg)
	}
	if msg := ValidateRPC("lint_layout", nil, map[string]interface{}{"components": "no"}); !strings.Contains(msg, "components must be true or false") {
		t.Fatalf("lint_layout non-bool components: %q", msg)
	}
	if msg := ValidateRPC("score_layout", nil, map[string]interface{}{"nodeId": "5:1", "referencePath": "ref.png", "components": false}); msg != "" {
		t.Fatalf("score_layout components=false: %s", msg)
	}
	if msg := ValidateRPC("score_layout", nil, map[string]interface{}{"nodeId": "5:1", "referencePath": "ref.png", "components": 1.0}); !strings.Contains(msg, "components must be true or false") {
		t.Fatalf("score_layout non-bool components: %q", msg)
	}
}

func TestCoerceNumericStringsAndPathAlias(t *testing.T) {
	p := map[string]interface{}{"rotation": "24", "x": "-12.5", "width": "100"}
	if msg := ValidateRPC("update_node", []string{"12:34"}, p); msg != "" {
		t.Fatalf("update_node numeric strings: %s", msg)
	}
	if p["rotation"] != 24.0 || p["x"] != -12.5 || p["width"] != 100.0 {
		t.Fatalf("coerced = %#v", p)
	}

	h := map[string]interface{}{"path": "page.html", "width": "1920", "height": "1080"}
	if msg := ValidateHTMLToTree(h); msg != "" {
		t.Fatalf("html_to_tree path alias: %s", msg)
	}
	if h["filePath"] != "page.html" || h["width"] != 1920.0 || h["height"] != 1080.0 {
		t.Fatalf("html_to_tree coerced = %#v", h)
	}
	if _, hasPath := h["path"]; hasPath {
		t.Fatalf("path should be removed after aliasing")
	}

	both := map[string]interface{}{"filePath": "a.html", "path": "b.html"}
	if msg := ValidateHTMLToTree(both); !strings.Contains(msg, "not both") {
		t.Fatalf("both filePath and path: %q", msg)
	}

	img := map[string]interface{}{"path": "pic.png", "imageData": "abc"}
	if msg := ValidateRPC("import_image", nil, img); msg != "" {
		t.Fatalf("import_image path alias: %s", msg)
	}
	if img["filePath"] != "pic.png" {
		t.Fatalf("import_image filePath = %v", img["filePath"])
	}

	svg := map[string]interface{}{"path": "icon.svg", "svg": "<svg/>"}
	if msg := ValidateRPC("import_svg", nil, svg); msg != "" {
		t.Fatalf("import_svg path alias: %s", msg)
	}
	if svg["filePath"] != "icon.svg" {
		t.Fatalf("import_svg filePath = %v", svg["filePath"])
	}
}

func TestValidateScreenshotSizeParams(t *testing.T) {
	if msg := ValidateRPC("get_screenshot", []string{"1:2"}, map[string]interface{}{"scale": "4", "fitSide": float64(1600), "maxSide": float64(7680)}); msg != "" {
		t.Fatalf("valid size params: %s", msg)
	}
	for _, key := range []string{"scale", "fitSide", "maxSide"} {
		if msg := ValidateRPC("get_screenshot", nil, map[string]interface{}{key: float64(0)}); !strings.Contains(msg, key+" must be a positive number") {
			t.Errorf("%s=0: %q", key, msg)
		}
		if msg := ValidateRPC("get_screenshot", nil, map[string]interface{}{key: "big"}); !strings.Contains(msg, key+" must be a positive number") {
			t.Errorf("%s=big: %q", key, msg)
		}
	}
}

func TestValidateBlendAndMask(t *testing.T) {
	if msg := ValidateRPC("create_frame", nil, map[string]interface{}{"blendMode": "MULTIPLY", "isMask": true, "maskType": "LUMINANCE"}); msg != "" {
		t.Fatalf("valid blend/mask: %s", msg)
	}
	if msg := ValidateRPC("create_rectangle", nil, map[string]interface{}{"blendMode": "ADD"}); !strings.Contains(msg, "blendMode") {
		t.Fatalf("invalid blendMode: %q", msg)
	}
	if msg := ValidateRPC("create_rectangle", nil, map[string]interface{}{"maskType": "ALPHA"}); !strings.Contains(msg, "isMask") {
		t.Fatalf("maskType without isMask: %q", msg)
	}
	if msg := ValidateRPC("update_node", []string{"1:2"}, map[string]interface{}{"maskType": "VECTOR"}); msg != "" {
		t.Fatalf("update_node maskType without isMask: %s", msg)
	}
	if msg := ValidateRPC("update_node", []string{"1:2"}, map[string]interface{}{"maskType": "RGBA"}); !strings.Contains(msg, "maskType") {
		t.Fatalf("invalid maskType: %q", msg)
	}
}

func TestValidatePSDToTree(t *testing.T) {
	if msg := ValidatePSDToTree(map[string]interface{}{"path": "design.PSB", "scale": "0.5", "depth": "4", "hidden": false}); msg != "" {
		t.Fatalf("valid psd_to_tree: %s", msg)
	}
	if msg := ValidatePSDToTree(map[string]interface{}{"filePath": "a.png"}); !strings.Contains(msg, ".psd") {
		t.Fatalf("non-psd extension: %q", msg)
	}
	if msg := ValidatePSDToTree(map[string]interface{}{"filePath": "a.psd", "scale": 0.0}); !strings.Contains(msg, "scale must be a positive number") {
		t.Fatalf("scale=0: %q", msg)
	}
	if msg := ValidatePSDToTree(map[string]interface{}{"filePath": "a.psd", "artboards": []interface{}{1}}); !strings.Contains(msg, "artboards must be a list of strings") {
		t.Fatalf("non-string artboards: %q", msg)
	}
	if msg := ValidatePSDToTree(map[string]interface{}{"filePath": "a.psd", "hidden": "yes"}); !strings.Contains(msg, "hidden must be true or false") {
		t.Fatalf("non-bool hidden: %q", msg)
	}
}

func TestValidatePPTXToTree(t *testing.T) {
	if msg := ValidatePPTXToTree(map[string]interface{}{"path": "deck.PPTX", "scale": "1.0", "depth": "3", "hidden": false}); msg != "" {
		t.Fatalf("valid pptx_to_tree: %s", msg)
	}
	if msg := ValidatePPTXToTree(map[string]interface{}{"filePath": "a.psd"}); !strings.Contains(msg, ".pptx") {
		t.Fatalf("non-pptx extension: %q", msg)
	}
	if msg := ValidatePPTXToTree(map[string]interface{}{"filePath": "a.pptx", "scale": 0.0}); !strings.Contains(msg, "scale must be a positive number") {
		t.Fatalf("scale=0: %q", msg)
	}
	if msg := ValidatePPTXToTree(map[string]interface{}{"filePath": "a.pptx", "slides": []interface{}{1}}); !strings.Contains(msg, "slides must be a list of strings") {
		t.Fatalf("non-string slides: %q", msg)
	}
	if msg := ValidatePPTXToTree(map[string]interface{}{"filePath": "a.pptx", "hidden": "yes"}); !strings.Contains(msg, "hidden must be true or false") {
		t.Fatalf("non-bool hidden: %q", msg)
	}
}

func TestValidateDesignSystemAndLocalComponents(t *testing.T) {
	if msg := ValidateRPC("search_design_system", nil, map[string]interface{}{
		"queries": []interface{}{
			map[string]interface{}{"entity": "component", "query": "Button"},
			map[string]interface{}{"entity": "variable", "query": "dark"},
		},
		"includeLibraryKeys": []interface{}{"lib-1"},
		"pageId":             "0:1",
		"limit":              float64(25),
	}); msg != "" {
		t.Fatalf("valid search_design_system with queries: %s", msg)
	}
	if msg := ValidateRPC("search_design_system", nil, map[string]interface{}{
		"query":             "input",
		"includeComponents": true,
		"includeVariables":  false,
	}); msg != "" {
		t.Fatalf("valid search_design_system with shorthand query: %s", msg)
	}
	if msg := ValidateRPC("search_design_system", nil, map[string]interface{}{}); !strings.Contains(msg, "queries or query is required") {
		t.Fatalf("missing query/queries: %q", msg)
	}
	if msg := ValidateRPC("search_design_system", nil, map[string]interface{}{
		"queries": []interface{}{map[string]interface{}{"entity": "font", "query": "Inter"}},
	}); !strings.Contains(msg, "entity") {
		t.Fatalf("invalid entity: %q", msg)
	}
	if msg := ValidateRPC("search_design_system", nil, map[string]interface{}{
		"query":  "btn",
		"pageId": "bad",
	}); !strings.Contains(msg, "pageId") {
		t.Fatalf("invalid pageId: %q", msg)
	}
	if msg := ValidateRPC("search_design_system", nil, map[string]interface{}{
		"query": "btn",
		"limit": float64(0),
	}); !strings.Contains(msg, "limit") {
		t.Fatalf("zero limit: %q", msg)
	}

	if msg := ValidateRPC("get_local_components", nil, map[string]interface{}{
		"query":           "Input",
		"pageId":          "0:1",
		"limit":           float64(20),
		"includeVariants": false,
	}); msg != "" {
		t.Fatalf("valid get_local_components: %s", msg)
	}
	if msg := ValidateRPC("get_local_components", nil, map[string]interface{}{
		"includeVariants": "yes",
	}); !strings.Contains(msg, "includeVariants") {
		t.Fatalf("non-bool includeVariants: %q", msg)
	}

	if msg := ValidateRPC("get_design_context", nil, map[string]interface{}{
		"detail":          "compact",
		"expandInstances": true,
	}); msg != "" {
		t.Fatalf("valid get_design_context expandInstances: %s", msg)
	}
	if msg := ValidateRPC("get_design_context", nil, map[string]interface{}{
		"expandInstances": "yes",
	}); !strings.Contains(msg, "expandInstances") {
		t.Fatalf("non-bool expandInstances: %q", msg)
	}
}

func TestValidateNestedProps(t *testing.T) {
	validNP := map[string]interface{}{
		"LeadingIcon": map[string]interface{}{
			"props": map[string]interface{}{"Name": "check"},
			"texts": map[string]interface{}{"Badge": "1"},
		},
	}
	if msg := ValidateRPC("set_instance_properties", []string{"1:2"}, map[string]interface{}{"nestedProps": validNP}); msg != "" {
		t.Fatalf("valid set_instance_properties nestedProps: %s", msg)
	}
	if msg := ValidateRPC("create_instance", nil, map[string]interface{}{
		"componentId": "1:2",
		"items":       []interface{}{map[string]interface{}{"nestedProps": validNP}},
	}); msg != "" {
		t.Fatalf("valid create_instance items nestedProps: %s", msg)
	}
	if msg := ValidateRPC("update_node", []string{"1:2"}, map[string]interface{}{"nestedProps": "bad"}); !strings.Contains(msg, "nestedProps must be an object") {
		t.Fatalf("invalid nestedProps: %q", msg)
	}
	if msg := ValidateRPC("set_instance_properties", []string{"1:2"}, map[string]interface{}{
		"nestedProps": map[string]interface{}{"Icon": map[string]interface{}{"props": "bad"}},
	}); !strings.Contains(msg, "props must be an object") {
		t.Fatalf("invalid nestedProps.props: %q", msg)
	}
}

func TestValidateVariablesAndModes(t *testing.T) {
	if msg := ValidateRPC("create_frame", nil, map[string]interface{}{
		"fillVariable":   "colors/bg",
		"strokeVariable": "colors/border",
		"variableModes":  map[string]interface{}{"Theme": "Dark"},
	}); msg != "" {
		t.Fatalf("valid variables/modes: %s", msg)
	}
	if msg := ValidateRPC("create_frame", nil, map[string]interface{}{
		"fillVariable": "colors/bg",
		"fillColor":    "#FFFFFF",
	}); !strings.Contains(msg, "cannot be combined") {
		t.Fatalf("fillVariable + fillColor conflict: %q", msg)
	}
	if msg := ValidateRPC("update_node", []string{"1:2"}, map[string]interface{}{
		"strokeVariable": "colors/border",
		"strokeStyle":    "S:1",
	}); !strings.Contains(msg, "cannot be combined") {
		t.Fatalf("strokeVariable + strokeStyle conflict: %q", msg)
	}
	if msg := ValidateRPC("update_node", []string{"1:2"}, map[string]interface{}{
		"variableModes": "Dark",
	}); !strings.Contains(msg, "variableModes must be an object") {
		t.Fatalf("invalid variableModes: %q", msg)
	}
}

func TestValidateLintDesignParams(t *testing.T) {
	if msg := ValidateRPC("lint_layout", nil, map[string]interface{}{"design": true, "locale": "ru"}); msg != "" {
		t.Fatalf("valid design+locale: %s", msg)
	}
	if msg := ValidateRPC("lint_layout", nil, map[string]interface{}{"design": false, "locale": "pt-BR"}); msg != "" {
		t.Fatalf("valid design=false+locale: %s", msg)
	}
	if msg := ValidateRPC("lint_layout", nil, map[string]interface{}{"design": "yes"}); !strings.Contains(msg, "design must be true or false") {
		t.Fatalf("non-bool design: %q", msg)
	}
	for _, bad := range []interface{}{123, "", "ru_RU", "english-long-tag-invalid"} {
		if msg := ValidateRPC("lint_layout", nil, map[string]interface{}{"locale": bad}); !strings.Contains(msg, "locale must be a language tag") {
			t.Fatalf("invalid locale %v: %q", bad, msg)
		}
	}
}
