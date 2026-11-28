package internal

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

// html_to_tree converts an HTML file into a create_tree tree on the server, with no plugin
// call (like inspect_image): the model gets the summary, never the HTML or the tree. The one
// bridge call is the list of Figma's fonts, to mark which of the page's fonts are missing.

const htmlToTreeDescription = `Convert an HTML file into a Figma-ready tree — the way to lay out a page, screen or slide deck that exists as HTML. Do not read the HTML or the tree yourself: this renders the file in the installed browser (headless) and writes <file>.figma/ beside it — tree.json (a create_tree tree), summary.json, reference.png (the browser's screenshot of the page — the reference picture), icons/, images/ and fonts/ (a TTF per web font style). The answer is the summary: the outline of the tree with node keys, warnings, the fonts with their status in Figma, the components built from repeated blocks (masters in a Components frame, copies as instances with their property values) and the repeats left as plain copies, with the reason.

Next: 1) install the fonts the summary marks "NOT in Figma" (or agree on substitutes with the user); 2) create_page and import reference.png as Reference, locked and left of the layout, like any reference picture; 3) create_tree with treePath = the tree.json path from the summary and keys = the screen key (and the Components key) — the summary names them; 4) lint_layout on the screen frame, then score_layout with referencePath = reference.png; fix details with update_node by the ids of the keys. The HTML and tree.json stay on disk — a node in full comes from this tool with key.

A page made of iframes (a board of slides) becomes one frame per slide; frames picks some of them.`

func registerHTMLTools(s *server.MCPServer, node *Node) {
	s.AddTool(mcp.NewTool("html_to_tree",
		mcp.WithDescription(htmlToTreeDescription),
		mcp.WithString("filePath", mcp.Required(), mcp.Description("The HTML file on disk (absolute, or relative to the working directory)")),
		mcp.WithNumber("width", mcp.Description("Viewport width in px, the width the page is laid out at (default 1440; a 1920×1080 slide needs 1920)")),
		mcp.WithNumber("height", mcp.Description("Viewport height in px, what 100vh is (default 900)")),
		mcp.WithArray("frames", mcp.Description("A board of slides: convert only these, by 1-based number or part of the title"), mcp.WithStringItems()),
		mcp.WithNumber("depth", mcp.Description("Depth of the outline in the summary (default 3)")),
		mcp.WithArray("excludeComponents", mcp.Description("Copy keys whose repeat groups stay plain copies instead of becoming components (the summary lists the groups)"), mcp.WithStringItems()),
		mcp.WithBoolean("assetsOnly", mcp.Description("Write only the resources (fonts, icons, images) and the summary, not tree.json")),
		mcp.WithString("key", mcp.Description("Print the node with this key from the tree.json of an earlier run, without rendering again")),
		mcp.WithReadOnlyHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return htmlToTree(ctx, node, req.GetArguments())
	})
}

func htmlToTree(ctx context.Context, node *Node, args map[string]interface{}) (*mcp.CallToolResult, error) {
	if msg := ValidateHTMLToTree(args); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	file, _ := args["filePath"].(string)

	// key: one node of the tree an earlier run wrote.
	if key, _ := args["key"].(string); key != "" {
		data, err := os.ReadFile(filepath.Join(htmlconv.OutDir(file, ""), "tree.json"))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("%v (call html_to_tree without key first)", err)), nil
		}
		sub, err := htmlconv.Subtree(data, key)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(string(sub)), nil
	}

	o := htmlconv.RunOptions{File: file, AvailableFonts: availableFonts(ctx, node)}
	if v, ok := args["width"].(float64); ok {
		o.Width = int(v)
	}
	if v, ok := args["height"].(float64); ok {
		o.Height = int(v)
	}
	if v, ok := args["depth"].(float64); ok {
		o.Depth = int(v)
	}
	if raw, ok := args["frames"].([]interface{}); ok {
		o.Frames = toStringSlice(raw)
	}
	if raw, ok := args["excludeComponents"].([]interface{}); ok {
		o.ExcludeComponents = toStringSlice(raw)
	}
	o.AssetsOnly, _ = args["assetsOnly"].(bool)

	s, err := htmlconv.ConvertFile(ctx, o)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var out bytes.Buffer
	s.Text(&out)
	if s.Tree != "" {
		keys := `"` + s.Root.Key + `"`
		if s.Screen != "" {
			keys = `"` + s.Screen + `", "` + s.ComponentsKey + `"`
		}
		fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_page, create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: html_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
			s.Tree, keys, file)
	}
	return mcp.NewToolResultText(out.String()), nil
}

// availableFonts asks the plugin (through the bridge) which of the fonts Figma can use;
// nil when the plugin is not connected — the summary then says "Figma not checked".
func availableFonts(ctx context.Context, node *Node) map[string]bool {
	if node == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := node.Send(ctx, "get_available_fonts", nil, nil)
	if err != nil || resp.Error != "" {
		return nil
	}
	data, ok := resp.Data.(map[string]interface{})
	if !ok {
		return nil
	}
	list, ok := data["fonts"].([]interface{})
	if !ok {
		return nil
	}
	set := map[string]bool{}
	for _, f := range list {
		m, ok := f.(map[string]interface{})
		if !ok {
			continue
		}
		family, _ := m["family"].(string)
		style, _ := m["style"].(string)
		if family != "" {
			set[htmlconv.FontKey(family, style)] = true
		}
	}
	return set
}
