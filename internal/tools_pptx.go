package internal

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
	"github.com/neyasbltb88/figbridge/internal/pptxconv"
)

const pptxToTreeDescription = `Convert a PowerPoint (.pptx) presentation into a Figma-ready tree on disk — tree.json (create_tree tree), summary.json, frames/NN-<slide>.png (when PowerPoint or LibreOffice is available), images/, icons/ and fonts/ (unpacked embedded .fntdata fonts). Text, shapes, vector paths (custGeom), groups, tables and native effects become editable Figma nodes; unsupported elements (charts, SmartArt, EMF/WMF) fall back to placeholders with a warning in the summary.

With the plugin connected the tool also places one "Reference / <slide>" per slide on the current page, locked and left of the layout (create_page first). A repeated call replaces the reference it placed before; placeReference: false turns placement off.

Next: 1) install any fonts marked "NOT in Figma" (the summary lists TTF files unpacked into fonts/ or found in system fonts); 2) create_tree with treePath = the tree.json path and keys = [root] from the summary; 3) lint_layout on each slide frame, then score_layout against its frames/ file. Use key to inspect one node from tree.json without re-parsing the PPTX.`

func registerPPTXTools(s *server.MCPServer, node *Node) {
	s.AddTool(mcp.NewTool("pptx_to_tree",
		mcp.WithDescription(pptxToTreeDescription),
		mcp.WithString("filePath", mcp.Description("The .pptx file on disk (absolute, or relative to the working directory); alias: path")),
		mcp.WithString("path", mcp.Description("Alias for filePath")),
		mcp.WithNumber("scale", mcp.Description("Coordinate and size multiplier relative to 72 DPI (default: auto — 96 DPI for standard 16:9/4:3, 72 DPI for custom sizes)")),
		mcp.WithArray("slides", mcp.Description("Convert only these slides, by 1-based number or part of the title"), mcp.WithStringItems()),
		mcp.WithBoolean("hidden", mcp.Description("Include hidden slides and shapes with visible: false (default true)")),
		mcp.WithNumber("depth", mcp.Description("Depth of the outline in the summary (default 3)")),
		mcp.WithBoolean("placeReference", mcp.Description("Place the slide references (Reference / <slide>) on the current page, locked and left of the layout (default true; needs the plugin)")),
		mcp.WithString("key", mcp.Description("Print the node with this key from the tree.json of an earlier run, without parsing again")),
		mcp.WithReadOnlyHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return pptxToTree(ctx, node, req.GetArguments())
	})
}

func pptxToTree(ctx context.Context, node *Node, args map[string]interface{}) (*mcp.CallToolResult, error) {
	if msg := ValidatePPTXToTree(args); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	file, _ := args["filePath"].(string)

	if key, _ := args["key"].(string); key != "" {
		data, err := os.ReadFile(filepath.Join(pptxconv.OutDir(file, ""), "tree.json"))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("%v (call pptx_to_tree without key first)", err)), nil
		}
		sub, err := htmlconv.Subtree(data, key)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(string(sub)), nil
	}

	avail, figmaFonts := availableAndFigmaFonts(ctx, node)
	o := pptxconv.RunOptions{
		File:           file,
		Hidden:         true,
		AvailableFonts: avail,
		FigmaFonts:     figmaFonts,
	}
	if v, ok := args["scale"].(float64); ok {
		o.Scale = v
	}
	if v, ok := args["hidden"].(bool); ok {
		o.Hidden = v
	}
	if raw, ok := args["slides"].([]interface{}); ok {
		o.Slides = toStringSlice(raw)
	}
	if v, ok := args["depth"].(float64); ok {
		o.Depth = int(v)
	}

	s, err := pptxconv.ConvertFile(ctx, o)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var out bytes.Buffer
	s.Text(&out)

	placeRef := true
	if v, ok := args["placeReference"].(bool); ok {
		placeRef = v
	}
	allPlaced := false
	refs := pptxReferencePlacements(s, file)
	if len(refs) > 0 {
		if placeRef && avail != nil {
			allPlaced = writePlacements(&out, placeReferences(ctx, node, refs))
		} else {
			reason := "Figma not connected"
			if !placeRef {
				reason = "placeReference is off"
			}
			fmt.Fprintf(&out, "\n%s — place the references yourself:\n", reason)
			writeImportCalls(&out, refs)
		}
	}

	keys := `"` + s.Root.Key + `"`
	if allPlaced {
		fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_tree {\"treePath\": %q, \"keys\": [%s]} (the references are on the page already); one node in full: pptx_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
			s.Tree, keys, file)
	} else {
		fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_page, create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: pptx_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
			s.Tree, keys, file)
	}
	return mcp.NewToolResultText(out.String()), nil
}

func pptxReferencePlacements(s *htmlconv.Summary, file string) []referencePlacement {
	abs, err := filepath.Abs(file)
	if err != nil {
		abs = file
	}
	var out []referencePlacement
	for _, fr := range s.FrameRefs {
		if fr.File != "" && fr.W > 0 && fr.H > 0 {
			out = append(out, referencePlacement{
				Name: "Reference / " + fr.Title,
				File: filepath.Join(pptxconv.OutDir(abs, ""), filepath.FromSlash(fr.File)),
				X:    fr.X - (fr.W + 100),
				Y:    fr.Y,
				W:    fr.W,
				H:    fr.H,
			})
		}
	}
	return out
}
