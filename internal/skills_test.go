package internal

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
)

func call(t *testing.T, s *server.MCPServer, method string, params string) map[string]interface{} {
	t.Helper()
	msg := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`
	out, err := json.Marshal(s.HandleMessage(context.Background(), json.RawMessage(msg)))
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatal(err)
	}
	result, ok := resp["result"].(map[string]interface{})
	if !ok {
		t.Fatalf("%s: %s", method, out)
	}
	return result
}

func TestSkillsServed(t *testing.T) {
	s := server.NewMCPServer("figbridge", "test", server.WithInstructions(Instructions), server.WithResourceCapabilities(false, false))
	if err := RegisterPrompts(s, true); err != nil {
		t.Fatal(err)
	}

	init := call(t, s, "initialize", `{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}`)
	if !strings.Contains(init["instructions"].(string), "skill://<name>/SKILL.md") {
		t.Fatalf("instructions: %v", init["instructions"])
	}

	list := call(t, s, "resources/list", `{}`)
	uris := map[string]bool{}
	for _, r := range list["resources"].([]interface{}) {
		uris[r.(map[string]interface{})["uri"].(string)] = true
	}
	for _, u := range []string{
		"skill://figma-edit/SKILL.md",
		"skill://figma-layout/SKILL.md",
		"skill://figma-ui-design/SKILL.md",
		"skill://figma-ui-design/references/components-and-patterns.md",
		"skill://figma-ui-design/references/critique-checklist.md",
		"skill://figma-ui-design/references/design-foundations.md",
		"skill://figma-ui-design/references/design-system-workflow.md",
		"skill://figma-components/SKILL.md",
		"skill://figma-read/SKILL.md",
		"skill://figma-plugin-api/SKILL.md",
		"skill://figma-plugin-api/references/fig-builder.md",
	} {
		if !uris[u] {
			t.Fatalf("missing resource %s in %v", u, uris)
		}
	}

	read := call(t, s, "resources/read", `{"uri":"skill://figma-layout/SKILL.md"}`)
	text := read["contents"].([]interface{})[0].(map[string]interface{})["text"].(string)
	if !strings.HasPrefix(text, "---\nname: figma-layout") {
		t.Fatalf("resource text starts %q", text[:30])
	}

	prompt := call(t, s, "prompts/get", `{"name":"figma-plugin-api"}`)
	body, _ := json.Marshal(prompt["messages"])
	if !strings.Contains(string(body), "skill://figma-plugin-api/references/fig-builder.md") || strings.Contains(string(body), "name: figma-plugin-api") {
		t.Fatalf("prompt: %s", body)
	}

	prompts := call(t, s, "prompts/list", `{}`)
	for _, p := range prompts["prompts"].([]interface{}) {
		if n := p.(map[string]interface{})["name"]; n == "design_strategy" || n == "read_design_strategy" {
			t.Fatalf("%v should be replaced by a skill", n)
		}
	}
}
