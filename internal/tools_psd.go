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
	"github.com/vkhanhqui/figma-mcp-go/internal/psdconv"
)

const psdToTreeDescription = `Convert a Photoshop (.psd / .psb) file into a Figma-ready tree on disk — tree.json (create_tree tree), summary.json, reference.png (the PSD composite, when saved with Maximize Compatibility), images/ and icons/. Text and vector shapes become editable Figma nodes; native-equivalent effects (shadows, glows, strokes, overlays) transfer as Figma effects/fills; unsupported features (warped/vertical text, complex vector operations, pattern fills, bevel/satin) fall back to raster with a warning in the summary.

With the plugin connected the tool also places the reference(s) on the current page, locked and left of the layout (create_page first): one Reference sized to the scaled layout, or one "Reference / <artboard>" per artboard with its crop in frames/. A repeated call replaces the reference it placed before; placeReference: false turns placement off.

Next: 1) install any fonts marked "NOT in Figma" (the summary lists local TTF/OTF files found next to the PSD or in system fonts); 2) create_tree with treePath = the tree.json path and keys = [root] from the summary; 3) lint_layout on the root frame, then score_layout with referencePath = reference.png (or each artboard against its frames/ file). Use key to inspect one node from tree.json without re-parsing the PSD.`

func registerPSDTools(s *server.MCPServer, node *Node) {
	s.AddTool(mcp.NewTool("psd_to_tree",
		mcp.WithDescription(psdToTreeDescription),
		mcp.WithString("filePath", mcp.Description("The .psd or .psb file on disk (absolute, or relative to the working directory); alias: path")),
		mcp.WithString("path", mcp.Description("Alias for filePath")),
		mcp.WithNumber("scale", mcp.Description("Coordinate and size multiplier (default 72 / dpi, e.g. 0.5 for 144 dpi)")),
		mcp.WithBoolean("hidden", mcp.Description("Include hidden layers with visible: false (default true)")),
		mcp.WithArray("artboards", mcp.Description("Convert only these artboards, by 1-based number or part of the name"), mcp.WithStringItems()),
		mcp.WithNumber("depth", mcp.Description("Depth of the outline in the summary (default 3)")),
		mcp.WithBoolean("placeReference", mcp.Description("Place the references (Reference, or Reference / <artboard>) on the current page, locked and left of the layout (default true; needs the plugin)")),
		mcp.WithString("key", mcp.Description("Print the node with this key from the tree.json of an earlier run, without parsing again")),
		mcp.WithReadOnlyHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return psdToTree(ctx, node, req.GetArguments())
	})
}

func psdToTree(ctx context.Context, node *Node, args map[string]interface{}) (*mcp.CallToolResult, error) {
	if msg := ValidatePSDToTree(args); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	file, _ := args["filePath"].(string)

	if key, _ := args["key"].(string); key != "" {
		data, err := os.ReadFile(filepath.Join(psdconv.OutDir(file, ""), "tree.json"))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("%v (call psd_to_tree without key first)", err)), nil
		}
		sub, err := htmlconv.Subtree(data, key)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(string(sub)), nil
	}

	avail, figmaFonts := availableAndFigmaFonts(ctx, node)
	o := psdconv.RunOptions{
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
	if raw, ok := args["artboards"].([]interface{}); ok {
		o.Artboards = toStringSlice(raw)
	}
	if v, ok := args["depth"].(float64); ok {
		o.Depth = int(v)
	}

	s, err := psdconv.ConvertFile(ctx, o)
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
	refs := psdReferencePlacements(s, file)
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
		fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_tree {\"treePath\": %q, \"keys\": [%s]} (the references are on the page already); one node in full: psd_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
			s.Tree, keys, file)
	} else {
		fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_page, create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: psd_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
			s.Tree, keys, file)
	}
	return mcp.NewToolResultText(out.String()), nil
}

func psdReferencePlacements(s *htmlconv.Summary, file string) []referencePlacement {
	abs, err := filepath.Abs(file)
	if err != nil {
		abs = file
	}
	if len(s.FrameRefs) > 0 {
		var out []referencePlacement
		for _, fr := range s.FrameRefs {
			if fr.File != "" && fr.W > 0 && fr.H > 0 {
				out = append(out, referencePlacement{
					Name: "Reference / " + fr.Title,
					File: filepath.Join(psdconv.OutDir(abs, ""), filepath.FromSlash(fr.File)),
					X:    fr.X - (fr.W + 100),
					Y:    fr.Y,
					W:    fr.W,
					H:    fr.H,
				})
			}
		}
		return out
	}
	if s.Reference != "" && s.Root.W > 0 && s.Root.H > 0 {
		return []referencePlacement{{
			Name: "Reference",
			File: s.Reference,
			X:    -(s.Root.W + 100),
			Y:    0,
			W:    s.Root.W,
			H:    s.Root.H,
		}}
	}
	return nil
}

func availableAndFigmaFonts(ctx context.Context, node *Node) (map[string]bool, map[string][]string) {
	if node == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := node.Send(ctx, "get_available_fonts", nil, nil)
	if err != nil || resp.Error != "" {
		return nil, nil
	}
	data, ok := resp.Data.(map[string]interface{})
	if !ok {
		return nil, nil
	}
	list, ok := data["fonts"].([]interface{})
	if !ok {
		return nil, nil
	}
	set := map[string]bool{}
	families := map[string][]string{}
	for _, f := range list {
		m, ok := f.(map[string]interface{})
		if !ok {
			continue
		}
		family, _ := m["family"].(string)
		style, _ := m["style"].(string)
		if family != "" {
			set[htmlconv.FontKey(family, style)] = true
			families[family] = append(families[family], style)
		}
	}
	return set, families
}
