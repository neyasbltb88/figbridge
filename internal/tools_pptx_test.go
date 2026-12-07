package internal

import (
	"context"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestPPTXToTreeRegisteredInBothProfiles(t *testing.T) {
	for _, prof := range []string{ToolsCore, ToolsAll} {
		s := server.NewMCPServer("test", "0.0.0")
		RegisterTools(s, nil, RegisterOptions{Tools: prof})
		if s.GetTool("pptx_to_tree") == nil {
			t.Fatalf("profile %s: pptx_to_tree not registered", prof)
		}
	}
}

func TestPPTXToTreeValidationReachesResponse(t *testing.T) {
	s := server.NewMCPServer("test", "0.0.0")
	RegisterTools(s, nil, RegisterOptions{Tools: ToolsCore})
	tl := s.GetTool("pptx_to_tree")
	if tl == nil {
		t.Fatal("pptx_to_tree not registered")
	}
	res, err := tl.Handler(context.Background(), mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      "pptx_to_tree",
			Arguments: map[string]interface{}{"filePath": "deck.psd"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected tool error for .psd")
	}
	txt := res.Content[0].(mcp.TextContent).Text
	if !strings.Contains(txt, ".pptx") {
		t.Fatalf("unexpected error text: %q", txt)
	}
}
