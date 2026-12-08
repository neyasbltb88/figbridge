package internal

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
)

// The tool tables of both docs/tools pages list every tool of the all profile and every prompt, and nothing else.
func TestDocsToolTables(t *testing.T) {
	s := server.NewMCPServer("figbridge", "test")
	RegisterTools(s, nil, RegisterOptions{WithSkills: true, Tools: ToolsAll})
	if err := RegisterPrompts(s, true); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for name := range s.ListTools() {
		want[name] = true
	}
	for _, raw := range call(t, s, "prompts/list", `{}`)["prompts"].([]interface{}) {
		want[raw.(map[string]interface{})["name"].(string)] = true
	}

	row := regexp.MustCompile("(?m)^[|] (`[^|]+)[|]")
	name := regexp.MustCompile("`([^`]+)`")
	for _, file := range []string{"../docs/tools.md", "../docs/tools.ru.md"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		got := map[string]bool{}
		for _, m := range row.FindAllStringSubmatch(text, -1) {
			for _, n := range name.FindAllStringSubmatch(m[1], -1) {
				got[n[1]] = true
			}
		}
		var missing, extra []string
		for n := range want {
			if !got[n] {
				missing = append(missing, n)
			}
		}
		for n := range got {
			if !want[n] {
				extra = append(extra, n)
			}
		}
		slices.Sort(missing)
		slices.Sort(extra)
		if len(missing) > 0 || len(extra) > 0 {
			t.Errorf("%s: missing %v, not registered %v", file, missing, extra)
		}
	}
}
