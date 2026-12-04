package internal

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
)

func TestRenderResponseLimit(t *testing.T) {
	r, _ := renderResponse(BridgeResponse{Data: map[string]interface{}{"name": "Page 1"}}, nil)
	if r.IsError || texts(r)[0] != `{"name":"Page 1"}` {
		t.Fatalf("small answer: %q", texts(r))
	}

	big := map[string]interface{}{"children": strings.Repeat("x", maxToolResultBytes)}
	r, _ = renderResponse(BridgeResponse{Data: big}, nil)
	if !r.IsError {
		t.Fatal("an answer over the limit is not an error")
	}
	msg := texts(r)[0]
	for _, want := range []string{"256.0 KiB, over the 256 KiB limit", "get_metadata or get_design_context with nodeId and depth", "search_nodes with limit"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
}

func TestToolsProfile(t *testing.T) {
	list := func(profile string) map[string]*server.ServerTool {
		s := server.NewMCPServer("figma-mcp-go", "test")
		RegisterTools(s, nil, RegisterOptions{WithSkills: true, Tools: profile})
		return s.ListTools()
	}
	all, core := list(ToolsAll), list(ToolsCore)
	if len(all) != 51 || len(core) != 41 || len(list("")) != 41 {
		t.Fatalf("all: %d tools, core: %d, default: %d — want 51, 41, 41", len(all), len(core), len(list("")))
	}
	for _, name := range coreHiddenTools {
		if all[name] == nil {
			t.Errorf("%s is missing from all", name)
		}
		if core[name] != nil {
			t.Errorf("%s is in core", name)
		}
	}

	for in, want := range map[string]string{"": ToolsCore, " All ": ToolsAll, "core": ToolsCore} {
		if got, err := ParseToolsProfile(in); err != nil || got != want {
			t.Errorf("ParseToolsProfile(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseToolsProfile("foo"); err == nil || !strings.Contains(err.Error(), "use core (the default) or all") {
		t.Errorf("ParseToolsProfile(foo): %v", err)
	}
}

// The core profile hides tools: no text the model gets in it may send the model to one of them.
func TestCoreTextsNameNoHiddenTool(t *testing.T) {
	s := server.NewMCPServer("figma-mcp-go", "test")
	RegisterTools(s, nil, RegisterOptions{WithSkills: true, Tools: ToolsCore})
	if err := RegisterPrompts(s, true); err != nil {
		t.Fatal(err)
	}
	hidden := regexp.MustCompile(`\b(` + strings.Join(coreHiddenTools, "|") + `)\b`)
	check := func(what, text string) {
		if m := hidden.FindAllString(text, -1); len(m) > 0 {
			t.Errorf("%s names hidden tools %v", what, m)
		}
	}
	check("instructions", Instructions)
	// lint_layout's findings name the tool that fixes them.
	lint, err := os.ReadFile("../plugin/src/lint.ts")
	if err != nil {
		t.Fatal(err)
	}
	check("plugin/src/lint.ts", string(lint))
	for _, raw := range call(t, s, "tools/list", `{}`)["tools"].([]interface{}) {
		tool := raw.(map[string]interface{})
		b, _ := json.Marshal(tool)
		check("tool "+tool["name"].(string), string(b))
	}
	for _, raw := range call(t, s, "prompts/list", `{}`)["prompts"].([]interface{}) {
		name := raw.(map[string]interface{})["name"].(string)
		b, _ := json.Marshal(call(t, s, "prompts/get", `{"name":"`+name+`"}`))
		check("prompt "+name, string(b))
	}
}

func TestSaveScreenshotsOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shots", "a.png")
	first, second := base64.StdEncoding.EncodeToString([]byte("first")), base64.StdEncoding.EncodeToString([]byte("second!"))
	if _, err := writeBase64(first, path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := writeBase64(second, path, false); !errors.Is(err, errOutputExists) {
		t.Fatalf("second write without overwrite: %v", err)
	}
	if n, err := writeBase64(first, path, true); err != nil || n != 5 {
		t.Fatalf("overwrite: %d, %v", n, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "first" {
		t.Fatalf("file holds %q after overwrite", data)
	}

	items := []interface{}{map[string]interface{}{"nodeId": "1:2", "outputPath": "a.png"}}
	if msg := ValidateRPC("save_screenshots", nil, map[string]interface{}{"items": items, "overwrite": true}); msg != "" {
		t.Errorf("overwrite true: %q", msg)
	}
	if msg := ValidateRPC("save_screenshots", nil, map[string]interface{}{"items": items, "overwrite": "yes"}); msg != "overwrite must be true or false" {
		t.Errorf("overwrite yes: %q", msg)
	}
}

func TestCheckOverwriteTarget(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	os.WriteFile(at("a.png"), []byte("png"), 0o644)
	os.WriteFile(at("a.txt"), []byte("text"), 0o644)
	os.Mkdir(at("dir.png"), 0o755)
	if err := checkOverwriteTarget(at("new.txt")); err != nil {
		t.Errorf("a new path: %v", err)
	}
	if err := checkOverwriteTarget(at("a.png")); err != nil {
		t.Errorf("an existing image: %v", err)
	}
	for _, name := range []string{"a.txt", "dir.png"} {
		if err := checkOverwriteTarget(at(name)); err == nil || !strings.Contains(err.Error(), "overwrite replaces only an existing image file") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := os.Symlink(at("a.png"), at("link.png")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := checkOverwriteTarget(at("link.png")); err == nil {
		t.Error("a symlink to an image passed")
	}
}
