package internal

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
)

func TestValidateTypedTools(t *testing.T) {
	cases := []struct {
		tool    string
		ids     []string
		params  map[string]interface{}
		wantErr string
	}{
		{"create_tree", nil, map[string]interface{}{}, "tree or treePath is required"},
		{"create_tree", nil, map[string]interface{}{"tree": map[string]interface{}{}}, "tree.type is required"},
		{"create_tree", nil, map[string]interface{}{"tree": map[string]interface{}{"type": "frame"}, "index": -1.0}, "index must be a whole number"},
		{"create_tree", nil, map[string]interface{}{"tree": map[string]interface{}{"type": "frame"}, "parentId": "12:3"}, ""},
		{"update_node", nil, map[string]interface{}{"width": 10.0}, "nodeId (or nodeIds) is required"},
		{"update_node", []string{"1:2"}, map[string]interface{}{}, "nothing to change"},
		{"update_node", []string{"1:2"}, map[string]interface{}{"itemSpacing": 4.0}, ""},
		{"update_node", []string{"1:2"}, map[string]interface{}{"locked": true}, ""},
		{"update_node", []string{"1:2"}, map[string]interface{}{"locked": "yes"}, "locked must be true or false"},
		{"reparent_nodes", []string{"1:2"}, map[string]interface{}{}, "parentId is required"},
		{"reparent_nodes", []string{"bad"}, map[string]interface{}{"parentId": "1:3"}, "invalid node id: bad"},
		{"create_component", nil, map[string]interface{}{}, "pass nodeId"},
		{"create_component", nil, map[string]interface{}{"nodeId": "1:2", "textProperties": "Title"}, "textProperties must be a list"},
		{"create_component", nil, map[string]interface{}{"nodeId": "1:2", "textProperties": []interface{}{"Title"}}, ""},
		{"create_instance", nil, map[string]interface{}{"componentId": "1:2", "items": []interface{}{"x"}}, "items[0] must be an object"},
		{"set_instance_properties", []string{"1:2"}, map[string]interface{}{}, "pass props"},
		{"combine_as_variants", []string{"1:2"}, map[string]interface{}{}, "at least two"},
		{"combine_as_variants", []string{"1:2", "1:3"}, map[string]interface{}{"variantNames": []interface{}{"State=A"}}, "variantNames has 1 names for 2"},
		{"import_svg", nil, map[string]interface{}{"svg": "<path/>"}, "svg (markup"},
		{"import_image", nil, map[string]interface{}{}, "filePath (a PNG/JPG on disk) or imageData"},
		{"create_page", nil, map[string]interface{}{"background": "#1E1E1E80"}, "background must be an opaque hex"},
		{"create_page", nil, map[string]interface{}{"background": "#1E1E1E"}, ""},
		{"set_current_page", nil, map[string]interface{}{}, "pageId or name is required"},
		{"set_effects", []string{"1:2"}, map[string]interface{}{}, "effects must be a list"},
		{"create_style", nil, map[string]interface{}{"styleType": "GRID", "name": "x"}, "styleType must be PAINT, TEXT or EFFECT"},
		{"lint_layout", nil, map[string]interface{}{"nodeId": "34-58"}, "nodeId must use colon format"},
		{"lint_layout", nil, map[string]interface{}{}, ""},
		{"create_frame", nil, map[string]interface{}{"index": 1.5}, "index must be a whole number"},
	}
	for _, c := range cases {
		got := ValidateRPC(c.tool, c.ids, c.params)
		if c.wantErr == "" && got != "" {
			t.Errorf("%s %v: unexpected error %q", c.tool, c.params, got)
		}
		if c.wantErr != "" && !strings.Contains(got, c.wantErr) {
			t.Errorf("%s %v: error %q, want it to contain %q", c.tool, c.params, got, c.wantErr)
		}
	}
}

func TestNormalizeIDsBeforeValidation(t *testing.T) {
	ids := []string{"34-58"}
	params := map[string]interface{}{"parentId": "1-2", "componentId": "3-4"}
	normalizeIDs(ids, params)
	if ids[0] != "34:58" || params["parentId"] != "1:2" || params["componentId"] != "3:4" {
		t.Fatalf("ids=%v params=%v", ids, params)
	}
}

func TestIDListAndWithout(t *testing.T) {
	args := map[string]interface{}{"nodeId": "1:1", "nodeIds": []interface{}{"1:2", "1:3"}, "width": 10.0}
	if got := idList(args, "nodeId", "nodeIds"); strings.Join(got, ",") != "1:1,1:2,1:3" {
		t.Fatalf("idList = %v", got)
	}
	rest := without(args, "nodeId", "nodeIds")
	if len(rest) != 1 || rest["width"] != 10.0 || args["nodeId"] == nil {
		t.Fatalf("without = %v (args %v)", rest, args)
	}
}

func TestResolveTreeFiles(t *testing.T) {
	dir := t.TempDir()
	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3}
	pngPath := filepath.Join(dir, "photo.png")
	svgPath := filepath.Join(dir, "icon.svg")
	txtPath := filepath.Join(dir, "notes.png")
	if err := os.WriteFile(pngPath, png, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svgPath, []byte(`<svg viewBox="0 0 1 1"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(txtPath, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree := map[string]interface{}{
		"type": "autoLayout",
		"children": []interface{}{
			map[string]interface{}{"type": "image", "filePath": pngPath},
			map[string]interface{}{"type": "svg", "filePath": svgPath},
			map[string]interface{}{"type": "instance", "componentId": "5-6"},
		},
	}
	if err := resolveTreeFiles(tree, "tree", "", nil); err != nil {
		t.Fatal(err)
	}
	kids := tree["children"].([]interface{})
	img := kids[0].(map[string]interface{})
	if img["imageData"] != base64.StdEncoding.EncodeToString(png) || img["filePath"] != nil {
		t.Fatalf("image node = %v", img)
	}
	if svg := kids[1].(map[string]interface{}); !strings.Contains(svg["svg"].(string), "<svg") {
		t.Fatalf("svg node = %v", svg)
	}
	if inst := kids[2].(map[string]interface{}); inst["componentId"] != "5:6" {
		t.Fatalf("instance node = %v", inst)
	}

	bad := map[string]interface{}{"type": "frame", "children": []interface{}{map[string]interface{}{"type": "image", "filePath": txtPath}}}
	if err := resolveTreeFiles(bad, "tree", "", nil); err == nil || !strings.Contains(err.Error(), "tree.children[0]: filePath") || !strings.Contains(err.Error(), "not a PNG, JPG or GIF") {
		t.Fatalf("err = %v", err)
	}
	wrong := map[string]interface{}{"type": "frame", "filePath": pngPath}
	if err := resolveTreeFiles(wrong, "tree", "", nil); err == nil || !strings.Contains(err.Error(), "image and svg nodes") {
		t.Fatalf("err = %v", err)
	}
	if _, err := readImageFile(filepath.Join(dir, "missing.png")); err == nil {
		t.Fatal("missing file should fail")
	}
}

func TestTreePathWithRelativeFiles(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "images"), 0o755)
	os.MkdirAll(filepath.Join(dir, "icons"), 0o755)
	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 9}
	os.WriteFile(filepath.Join(dir, "images", "a.png"), png, 0o644)
	os.WriteFile(filepath.Join(dir, "icons", "i.svg"), []byte(`<svg viewBox="0 0 1 1"/>`), 0o644)
	treeJSON := `{"type":"autoLayout","children":[{"type":"image","filePath":"images/a.png"},{"type":"svg","filePath":"icons/i.svg"}]}`
	path := filepath.Join(dir, "tree.json")
	os.WriteFile(path, []byte(treeJSON), 0o644)

	tree, base, err := readTreeFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if base != dir {
		t.Fatalf("base = %s, want %s", base, dir)
	}
	images := newTreeImages()
	if err := resolveTreeFiles(tree, "tree", base, images); err != nil {
		t.Fatal(err)
	}
	kids := tree["children"].([]interface{})
	if kids[0].(map[string]interface{})["imageRef"] != "img1" || images.table["img1"] != base64.StdEncoding.EncodeToString(png) {
		t.Errorf("image = %v, images = %v", kids[0], images.table)
	}
	if !strings.Contains(kids[1].(map[string]interface{})["svg"].(string), "<svg") {
		t.Errorf("svg = %v", kids[1])
	}
	if ValidateRPC("create_tree", nil, map[string]interface{}{"tree": tree, "images": images.table}) != "" {
		t.Error("a tree read from treePath should validate")
	}

	if _, _, err := readTreeFile(dir); err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Errorf("folder: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("[1,2]"), 0o644)
	if _, _, err := readTreeFile(bad); err == nil || !strings.Contains(err.Error(), "not a JSON node object") {
		t.Errorf("bad JSON: %v", err)
	}
	if _, _, err := readTreeFile(filepath.Join(dir, "none.json")); err == nil {
		t.Error("a missing file should fail")
	}
}

func TestAllArraySchemasDeclareItems(t *testing.T) {
	s := server.NewMCPServer("figma-mcp-go", "test")
	RegisterTools(s, nil, RegisterOptions{WithSkills: true, Tools: ToolsAll})
	list := call(t, s, "tools/list", `{}`)
	var check func(path string, node map[string]interface{})
	check = func(path string, node map[string]interface{}) {
		if node["type"] == "array" {
			items, ok := node["items"].(map[string]interface{})
			if !ok || len(items) == 0 {
				t.Errorf("%s: array schema is missing items", path)
				return
			}
			check(path+".items", items)
		}
		if props, ok := node["properties"].(map[string]interface{}); ok {
			for k, v := range props {
				if sub, ok := v.(map[string]interface{}); ok {
					check(path+"."+k, sub)
				}
			}
		}
	}
	for _, raw := range list["tools"].([]interface{}) {
		tool := raw.(map[string]interface{})
		name := tool["name"].(string)
		schema := tool["inputSchema"].(map[string]interface{})
		check(name, schema)
	}
}

func TestTreeImagesShareFiles(t *testing.T) {
	dir := t.TempDir()
	a := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 1}
	b := []byte{0xFF, 0xD8, 0xFF, 2}
	os.WriteFile(filepath.Join(dir, "a.png"), a, 0o644)
	os.WriteFile(filepath.Join(dir, "b.jpg"), b, 0o644)
	card := func(path string) interface{} {
		return map[string]interface{}{"type": "frame", "children": []interface{}{map[string]interface{}{"type": "image", "filePath": path}}}
	}
	// The same picture by a relative path, a ./ path and an absolute one; another picture once.
	tree := map[string]interface{}{"type": "autoLayout", "children": []interface{}{
		card("a.png"), card("./a.png"), card(filepath.Join(dir, "a.png")), card("b.jpg"),
	}}
	images := newTreeImages()
	if err := resolveTreeFiles(tree, "tree", dir, images); err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, c := range tree["children"].([]interface{}) {
		img := c.(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
		if img["imageData"] != nil || img["filePath"] != nil {
			t.Fatalf("image node = %v", img)
		}
		refs = append(refs, img["imageRef"].(string))
	}
	if strings.Join(refs, ",") != "img1,img1,img1,img2" || len(images.table) != 2 || images.nodes != 4 {
		t.Fatalf("refs %v, table %v, nodes %d", refs, images.table, images.nodes)
	}
	a64, b64 := base64.StdEncoding.EncodeToString(a), base64.StdEncoding.EncodeToString(b)
	if images.table["img1"] != a64 || images.table["img2"] != b64 || images.size() != len(a64)+len(b64) || images.inline != 3*len(a64)+len(b64) {
		t.Fatalf("table %v, size %d, inline %d", images.table, images.size(), images.inline)
	}

	cases := []struct {
		params  map[string]interface{}
		wantErr string
	}{
		{map[string]interface{}{"tree": tree, "images": images.table}, ""},
		{map[string]interface{}{"tree": tree}, `tree.children[0].children[0].imageRef "img1" is not in images`},
		{map[string]interface{}{"tree": tree, "images": map[string]interface{}{"img1": a64}}, `tree.children[3].children[0].imageRef "img2" is not in images`},
		{map[string]interface{}{"tree": tree, "images": []interface{}{a64}}, "images must be an object"},
		{map[string]interface{}{"tree": tree, "images": map[string]interface{}{"img1": a64, "img2": ""}}, `images["img2"] must be a base64 image`},
		{map[string]interface{}{"tree": map[string]interface{}{"type": "image", "imageRef": 3.0}, "images": images.table}, "tree.imageRef 3 is not in images"},
	}
	for _, c := range cases {
		got := ValidateRPC("create_tree", nil, c.params)
		if (c.wantErr == "") != (got == "") || !strings.Contains(got, c.wantErr) {
			t.Errorf("ValidateRPC(%v) = %q, want %q", c.params["images"], got, c.wantErr)
		}
	}

	if err := resolveTreeFiles(card("missing.png"), "tree", dir, newTreeImages()); err == nil || !strings.Contains(err.Error(), "tree.children[0]: filePath") {
		t.Errorf("missing file: %v", err)
	}
}
