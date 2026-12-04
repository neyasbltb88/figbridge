package internal

import (
	"context"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestPSDToTreeRegisteredInBothProfiles(t *testing.T) {
	for _, prof := range []string{ToolsCore, ToolsAll} {
		s := server.NewMCPServer("test", "0.0.0")
		RegisterTools(s, nil, RegisterOptions{Tools: prof})
		if s.GetTool("psd_to_tree") == nil {
			t.Fatalf("profile %s: psd_to_tree not registered", prof)
		}
	}
}

func TestPSDToTreeValidationReachesResponse(t *testing.T) {
	s := server.NewMCPServer("test", "0.0.0")
	RegisterTools(s, nil, RegisterOptions{Tools: ToolsCore})
	tl := s.GetTool("psd_to_tree")
	if tl == nil {
		t.Fatal("psd_to_tree not registered")
	}
	res, err := tl.Handler(context.Background(), mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      "psd_to_tree",
			Arguments: map[string]interface{}{"filePath": "photo.png"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected tool error for .png")
	}
	txt := res.Content[0].(mcp.TextContent).Text
	if !strings.Contains(txt, ".psd") {
		t.Fatalf("unexpected error text: %q", txt)
	}
}
