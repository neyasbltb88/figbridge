package internal

import (
	"context"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// get_screenshot's size limits: the long side of an export without a scale fits screenshotFitSide
// px (a picture the model reads without downscaling), a given scale stops at screenshotMaxSide px.
const (
	screenshotFitSide = 1600
	screenshotMaxSide = 7680
)

func registerReadTools(s *server.MCPServer, node *Node) {
	// ── Document & Selection ─────────────────────────────────────────────

	s.AddTool(mcp.NewTool("get_document",
		mcp.WithDescription("Get the current Figma page document tree — the whole page in one answer, which on a large page goes over the 256 KiB answer limit and comes back as an error. Prefer get_metadata or get_design_context with nodeId and depth."),
	), makeHandler(node, "get_document", nil, nil))

	s.AddTool(mcp.NewTool("get_pages",
		mcp.WithDescription("List all pages in the document with their IDs and names. Lightweight alternative to get_document."),
	), makeHandler(node, "get_pages", nil, nil))

	s.AddTool(mcp.NewTool("get_metadata", withNativeParams(
		mcp.WithDescription("Without nodeId: the current document's file name, pages and current page. With nodeId: that node's subtree as XML (one element per node with id, name, type, x, y, width, height) — a cheap structure overview before reading details."),
		mcp.WithString("nodeId",
			mcp.Description("Optional node or page ID, e.g. '4029:12345' (hyphen form '4029-12345' is accepted)"),
		),
		mcp.WithNumber("depth",
			mcp.Description("With nodeId: how many levels to include (default: all, up to 3000 nodes)"),
		),
	)...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		if d, ok := req.GetArguments()["depth"].(float64); ok && d >= 0 {
			params["depth"] = d
		}
		resp, err := node.Send(ctx, "get_metadata", nil, params)
		if err == nil && resp.Error == "" {
			if m, ok := resp.Data.(map[string]interface{}); ok {
				if xml, ok := m["xml"].(string); ok {
					return mcp.NewToolResultText(xml), nil
				}
			}
		}
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_selection",
		mcp.WithDescription("Get the currently selected nodes in Figma"),
	), makeHandler(node, "get_selection", nil, nil))

	s.AddTool(mcp.NewTool("get_node",
		mcp.WithDescription("Get a specific Figma node by ID. Must use colon format e.g. '4029:12345', never hyphens."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		resp, err := node.Send(ctx, "get_node", []string{nodeID}, nil)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_nodes_info",
		mcp.WithDescription("Get detailed information about multiple Figma nodes by ID in a single call."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("List of node IDs in colon format e.g. ['4029:12345', '4029:67890']"),
			mcp.WithStringItems(),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		resp, err := node.Send(ctx, "get_nodes_info", nodeIDs, nil)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_design_context", withNativeParams(
		mcp.WithDescription("Get a depth-limited tree of a node, the current selection, or the page. More token-efficient than get_document for large files. Includes auto-layout (mode, sizing, alignment, spacing), paints (images and gradients too) and text settings."),
		mcp.WithString("nodeId",
			mcp.Description("Optional node ID to describe, e.g. '4029:12345' (default: the selection, else the page)"),
		),
		mcp.WithNumber("depth",
			mcp.Description("How many levels deep to traverse (default 2)"),
		),
		mcp.WithString("detail",
			mcp.Description("Property verbosity: minimal (id/name/type/bounds only), compact (+fills/strokes/opacity/layout, instances collapsed by default), full (everything, default)"),
		),
		mcp.WithBoolean("expandInstances",
			mcp.Description("Override instance child traversal: true expands instances even in compact mode, false collapses them even in full mode"),
		),
	)...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		if d, ok := req.GetArguments()["depth"].(float64); ok && d > 0 {
			params["depth"] = d
		}
		if det, ok := req.GetArguments()["detail"].(string); ok && det != "" {
			params["detail"] = det
		}
		if exp, ok := req.GetArguments()["expandInstances"].(bool); ok {
			params["expandInstances"] = exp
		}
		resp, err := node.Send(ctx, "get_design_context", nil, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("search_nodes",
		mcp.WithDescription("Search for nodes by name substring and/or type within a subtree. Avoids dumping the entire document tree."),
		mcp.WithString("query",
			mcp.Required(),
			mcp.Description("Name substring to match (case-insensitive)"),
		),
		mcp.WithString("nodeId",
			mcp.Description("Scope search to this subtree (default: current page), colon format e.g. '4029:12345'"),
		),
		mcp.WithArray("types",
			mcp.Description("Filter by Figma node type e.g. ['TEXT', 'FRAME', 'COMPONENT']"),
			mcp.WithStringItems(),
		),
		mcp.WithNumber("limit",
			mcp.Description("Maximum results to return (default: 50)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{
			"query": req.GetArguments()["query"],
		}
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		if raw, ok := req.GetArguments()["types"].([]interface{}); ok && len(raw) > 0 {
			params["types"] = raw
		}
		if limit, ok := req.GetArguments()["limit"].(float64); ok && limit > 0 {
			params["limit"] = limit
		}
		resp, err := node.Send(ctx, "search_nodes", nil, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("scan_text_nodes",
		mcp.WithDescription("Scan all TEXT nodes in a subtree. Useful for extracting all copy from a component or frame."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Root node ID to scan from, colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		resp, err := node.Send(ctx, "scan_text_nodes", nil, map[string]interface{}{"nodeId": nodeID})
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("scan_nodes_by_types",
		mcp.WithDescription("Find all nodes matching specific types (e.g. FRAME, COMPONENT, INSTANCE) within a subtree."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Root node ID to scan from, colon format e.g. '4029:12345'"),
		),
		mcp.WithArray("types",
			mcp.Required(),
			mcp.Description("Node types to find e.g. ['FRAME', 'COMPONENT', 'INSTANCE']"),
			mcp.WithStringItems(),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		raw, _ := req.GetArguments()["types"].([]interface{})
		resp, err := node.Send(ctx, "scan_nodes_by_types", nil, map[string]interface{}{
			"nodeId": nodeID,
			"types":  raw,
		})
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_reactions",
		mcp.WithDescription("Get prototype/interaction reactions on a node. Useful for understanding interactive prototypes."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		resp, err := node.Send(ctx, "get_reactions", []string{nodeID}, nil)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_viewport",
		mcp.WithDescription("Get the current Figma viewport: scroll center, zoom level, and visible bounds."),
	), makeHandler(node, "get_viewport", nil, nil))

	s.AddTool(mcp.NewTool("get_fonts",
		mcp.WithDescription("List all fonts used in the current page, sorted by usage frequency. Useful for understanding typography without scanning all text nodes."),
	), makeHandler(node, "get_fonts", nil, nil))

	// ── Styles & Variables ───────────────────────────────────────────────

	s.AddTool(mcp.NewTool("get_styles",
		mcp.WithDescription("Get all local styles in the document: paint, text, effect, and grid styles"),
	), makeHandler(node, "get_styles", nil, nil))

	s.AddTool(mcp.NewTool("get_variable_defs", withNativeParams(
		mcp.WithDescription("Without nodeId: all local variable definitions (and connected team library variable collections, when accessible) — collections, modes, and values. With nodeId: the variables and styles that node's subtree actually uses, by name, with resolved values."),
		mcp.WithString("nodeId",
			mcp.Description("Optional node ID, e.g. '4029:12345'"),
		),
	)...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		resp, err := node.Send(ctx, "get_variable_defs", nil, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("search_design_system", withNativeParams(
		mcp.WithDescription("Search components, styles, and variables across the open Figma file (and connected team library variable collections, when accessible). Groups variants under their COMPONENT_SET with full property definitions so responses stay compact."),
		mcp.WithArray("queries",
			mcp.Description("List of {entity: \"component\" | \"variable\" | \"style\", query: string} search queries"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithArray("includeLibraryKeys",
			mcp.Description("Optional team library keys (accepted for native MCP compatibility)"),
			mcp.WithStringItems(),
		),
		mcp.WithString("query",
			mcp.Description("Shorthand search string applied across entities when queries is omitted"),
		),
		mcp.WithBoolean("includeComponents",
			mcp.Description("Include components when using shorthand query (default true)"),
		),
		mcp.WithBoolean("includeVariables",
			mcp.Description("Include variables when using shorthand query (default true)"),
		),
		mcp.WithBoolean("includeStyles",
			mcp.Description("Include styles when using shorthand query (default true)"),
		),
		mcp.WithString("pageId",
			mcp.Description("Optional page ID to scope component search, e.g. '0:1'"),
		),
		mcp.WithNumber("limit",
			mcp.Description("Maximum results per entity (default 30, max 100)"),
		),
	)...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		params := map[string]interface{}{}
		for _, k := range []string{"queries", "includeLibraryKeys", "query", "includeComponents", "includeVariables", "includeStyles", "pageId", "limit"} {
			if v, ok := args[k]; ok {
				params[k] = v
			}
		}
		normalizeIDs(nil, params)
		if msg := ValidateRPC("search_design_system", nil, params); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		resp, err := node.Send(ctx, "search_design_system", nil, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_local_components",
		mcp.WithDescription("Get components defined in the current Figma file. By default returns COMPONENT_SETs and standalone COMPONENTs with their property definitions (includeVariants=false) so large UI kits stay under the 256 KiB limit."),
		mcp.WithString("query",
			mcp.Description("Optional name/description filter (case-insensitive)"),
		),
		mcp.WithString("pageId",
			mcp.Description("Optional page ID to scope the scan, e.g. '0:1'"),
		),
		mcp.WithNumber("limit",
			mcp.Description("Maximum components to return (default 50, max 200)"),
		),
		mcp.WithBoolean("includeVariants",
			mcp.Description("Include individual variant COMPONENTs inside COMPONENT_SETs (default false)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		params := map[string]interface{}{}
		for _, k := range []string{"query", "pageId", "limit", "includeVariants"} {
			if v, ok := args[k]; ok {
				params[k] = v
			}
		}
		normalizeIDs(nil, params)
		if msg := ValidateRPC("get_local_components", nil, params); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		resp, err := node.Send(ctx, "get_local_components", nil, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_annotations",
		mcp.WithDescription("Get all dev-mode annotations in the current document or on a specific node."),
		mcp.WithString("nodeId",
			mcp.Description("Optional node ID to filter annotations, colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		resp, err := node.Send(ctx, "get_annotations", nil, params)
		return renderResponse(resp, err)
	})

	// ── Export ───────────────────────────────────────────────────────────

	s.AddTool(mcp.NewTool("get_screenshot", withNativeParams(
		mcp.WithDescription("Export a screenshot of a node, several nodes, or the selection. Returns the images (PNG/JPG inline, SVG as text, PDF as a resource), each captioned with name, size and position. Figma exports only while its window is on screen (not minimized or covered)."),
		mcp.WithString("nodeId",
			mcp.Description("Node ID to export, e.g. '4029:12345'"),
		),
		mcp.WithArray("nodeIds",
			mcp.Description("Optional node IDs to export, colon format. If empty, exports current selection."),
			mcp.WithStringItems(),
		),
		mcp.WithString("format",
			mcp.Description("Export format: PNG (default), SVG, JPG, or PDF"),
		),
		mcp.WithNumber("scale",
			mcp.Description(fmt.Sprintf("Export scale for raster formats. Default: 2, lowered so the long side is at most %d px. A given scale is lowered only past %d px on the long side; the caption then says so.", screenshotFitSide, screenshotMaxSide)),
		),
	)...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			nodeIDs = append([]string{id}, nodeIDs...)
		}
		params := map[string]interface{}{}
		if f, ok := req.GetArguments()["format"].(string); ok && f != "" {
			params["format"] = f
		}
		if s, ok := req.GetArguments()["scale"].(float64); ok && s > 0 {
			params["scale"] = s
		}
		params["fitSide"] = float64(screenshotFitSide)
		params["maxSide"] = float64(screenshotMaxSide)
		resp, err := node.Send(ctx, "get_screenshot", nodeIDs, params)
		return renderScreenshots(resp, err)
	})

	s.AddTool(mcp.NewTool("save_screenshots",
		mcp.WithDescription("Export screenshots of nodes to files inside the server's working directory — the images never pass through your context; the answer is metadata only. An item whose file already exists fails unless it is an image file and overwrite is true."),
		mcp.WithArray("items",
			mcp.Required(),
			mcp.Description("List of {nodeId, outputPath, format?, scale?} objects"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithString("format",
			mcp.Description("Default export format: PNG (default), SVG, JPG, or PDF"),
		),
		mcp.WithNumber("scale",
			mcp.Description("Default export scale for raster formats (default 2)"),
		),
		mcp.WithBoolean("overwrite",
			mcp.Description("Replace image files (.png, .jpg, .jpeg, .svg, .pdf) that already exist at the outputPaths (default false); any other existing file stays an error"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return executeSaveScreenshots(ctx, node, req)
	})
}
