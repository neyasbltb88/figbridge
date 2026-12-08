package internal

import (
	"context"
	"slices"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// registerWriteTools registers the write tools; core leaves out coreHiddenTools.
func registerWriteTools(s *server.MCPServer, node *Node, core bool) {
	registerTypedTools(s, node)

	add := func(t mcp.Tool, h server.ToolHandlerFunc) {
		if core && slices.Contains(coreHiddenTools, t.Name) {
			return
		}
		s.AddTool(t, h)
	}

	// ── Write — Create ───────────────────────────────────────────────────

	add(tool("create_frame",
		`Create one frame — with auto-layout when its children line up (layoutMode VERTICAL for a stack, HORIZONTAL for a row): then itemSpacing, padding and alignment place the children, and a given width/height is kept while a missing one hugs the content. To build a section with its content in one go, use create_tree instead — it is one call instead of one per layer.

Typical: {"name": "Card", "layoutMode": "VERTICAL", "width": 360, "padding": 24, "itemSpacing": 12, "cornerRadius": 16, "fillColor": "#FFFFFF"}. Button: {"layoutMode": "HORIZONTAL", "padding": [12, 24], "cornerRadius": 999, "fillColor": "#111111", "primaryAxisAlignItems": "CENTER", "counterAxisAlignItems": "CENTER"} and the label as a create_text inside it — never a text placed over a rectangle.
Mistakes to avoid: FILL on a child of a frame without layoutMode (FILL needs an auto-layout parent); itemSpacing to push things apart (use primaryAxisAlignItems SPACE_BETWEEN). A top-level frame is white unless fillColor is given; nested frames are transparent.`,
		commonProps(), frameProps(), placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_frame", nil, req.GetArguments())
	})

	add(tool("create_rectangle",
		"Create a rectangle — for plain shapes and image areas only. A background, a button or a card is a frame (create_frame / create_tree) with fillColor and cornerRadius, not a rectangle with layers on top; a divider is a strokeBottomWeight on the item above it, or a 1px-high rectangle inside an auto-layout stack.",
		commonProps(), []mcp.ToolOption{mcp.WithAny("cornerRadius", mcp.Description("Corner radius: 8 or [topLeft, topRight, bottomRight, bottomLeft]"))}, placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_rectangle", nil, req.GetArguments())
	})

	add(tool("create_ellipse",
		"Create an ellipse (circle when width = height) — dots, avatars' masks, decorative shapes.",
		commonProps(), placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_ellipse", nil, req.GetArguments())
	})

	add(tool("create_text",
		`Create one text node. A paragraph is ONE node: give it a width (or layoutSizingHorizontal "FILL" inside auto-layout) and it wraps by itself (textAutoResize HEIGHT) — never one node per line, never manual line breaks to wrap. Differently styled parts (a colored word, a bold name) are ranges of the same node, not neighbouring nodes. Short labels without a width stay on one line.

fontStyle must be the exact Figma style name ("Semi Bold" with a space for Inter); a wrong one fails and lists the real ones. In layouts of several layers prefer create_tree.`,
		[]mcp.ToolOption{
			mcp.WithString("text", mcp.Required(), mcp.Description("The text; \\n only for real paragraph breaks")),
		},
		textProps(), commonProps(), placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_text", nil, req.GetArguments())
	})

	add(tool("import_image",
		"Put a photo or picture into the design: into an existing node as its fill (nodeId — e.g. an image placeholder) or as a new rectangle. Give filePath to a PNG/JPG/GIF on disk — the server reads it, so the image never passes through your context; imageData (base64) only for small images you already have. Raster images are for photos and pictures the user gives to put in (a logo, an illustration): UI (buttons, text, cards) is built from layers, icons from SVG (import_svg). Figma takes at most 4096px a side: a bigger file comes in as a frame of tiles (a fill of nodeId is scaled down instead — the answer says so). The result carries imageHash: reuse it in create_tree (image imageHash) or use_figma ({type: \"IMAGE\", imageHash}) without reading the file again.",
		[]mcp.ToolOption{
			mcp.WithString("filePath", mcp.Description("Path to a PNG/JPG/GIF (absolute, or relative to the server's working directory); alias: path")),
			mcp.WithString("path", mcp.Description("Alias for filePath")),
			mcp.WithString("imageData", mcp.Description("Base64 PNG/JPG, instead of filePath")),
			mcp.WithString("nodeId", mcp.Description("Fill this existing node with the image instead of creating a rectangle")),
			mcp.WithString("scaleMode", mcp.Description("FILL (cover, default), FIT (contain), CROP or TILE"), mcp.Enum("FILL", "FIT", "CROP", "TILE")),
			mcp.WithString("name", mcp.Description("Layer name")),
			mcp.WithBoolean("locked", mcp.Description("Lock the imported layer (a Reference picture)")),
			mcp.WithBoolean("replace", mcp.Description("Mark the picture as a reference and replace the earlier reference with the same name under the same parent (the page by default) — re-importing a Reference does not pile up copies. Only nodes placed this way (or older locked image references) are replaced, after the new one is created; the user's own layers with that name stay")),
			mcp.WithNumber("x", mcp.Description("X (new rectangle, outside auto-layout)")),
			mcp.WithNumber("y", mcp.Description("Y")),
			mcp.WithNumber("width", mcp.Description("Width (default 200; an image over 4096px keeps its own size)")),
			mcp.WithNumber("height", mcp.Description("Height (default 200; an image over 4096px keeps its own size)")),
			mcp.WithAny("cornerRadius", mcp.Description("Corner radius")),
			mcp.WithString("layoutSizingHorizontal", mcp.Description("FIXED or FILL"), mcp.Enum("FIXED", "FILL")),
			mcp.WithString("layoutSizingVertical", mcp.Description("FIXED or FILL"), mcp.Enum("FIXED", "FILL")),
		},
		placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		if msg := ResolveFilePathAlias(args); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		note, err := prepareImportImage(args)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		res, err := sendTyped(ctx, node, "import_image", nil, args)
		if note != "" && err == nil && res != nil && !res.IsError {
			res.Content = append(res.Content, mcp.NewTextContent(note))
		}
		return res, err
	})

	// ── Write — Modify ───────────────────────────────────────────────────

	add(mcp.NewTool("set_text",
		mcp.WithDescription("Replace the text of a TEXT node (its fonts are loaded for you). For an instance's texts use set_instance_properties; to restyle text use update_node."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("TEXT node ID in colon format e.g. '4029:12345'"),
		),
		mcp.WithString("text",
			mcp.Required(),
			mcp.Description("New text content"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		text, _ := req.GetArguments()["text"].(string)
		resp, err := node.Send(ctx, "set_text", []string{nodeID}, map[string]interface{}{"text": text})
		return renderResponse(resp, err)
	})

	add(mcp.NewTool("set_fills",
		mcp.WithDescription("Set a node's fill to one solid color. To remove a fill use update_node with fillColor \"none\"; for images use import_image with nodeId."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345'"),
		),
		mcp.WithString("color",
			mcp.Required(),
			mcp.Description("Fill color as hex e.g. #FF5733"),
		),
		mcp.WithNumber("opacity", mcp.Description("Fill opacity 0–1 (default 1)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		params := map[string]interface{}{
			"color": req.GetArguments()["color"],
		}
		if op, ok := req.GetArguments()["opacity"].(float64); ok {
			params["opacity"] = op
		}
		resp, err := node.Send(ctx, "set_fills", []string{nodeID}, params)
		return renderResponse(resp, err)
	})

	add(mcp.NewTool("set_strokes",
		mcp.WithDescription("Set a stroke (border) on all sides of a node. For one side only (a divider under a row) use update_node with strokeColor and strokeBottomWeight."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345'"),
		),
		mcp.WithString("color",
			mcp.Required(),
			mcp.Description("Stroke color as hex e.g. #000000"),
		),
		mcp.WithNumber("strokeWeight", mcp.Description("Stroke weight in pixels (default 1)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		params := map[string]interface{}{
			"color": req.GetArguments()["color"],
		}
		if sw, ok := req.GetArguments()["strokeWeight"].(float64); ok {
			params["strokeWeight"] = sw
		}
		resp, err := node.Send(ctx, "set_strokes", []string{nodeID}, params)
		return renderResponse(resp, err)
	})

	add(mcp.NewTool("move_nodes",
		mcp.WithDescription("Set the x/y of nodes inside their parent. Has no effect on children of auto-layout frames (their place comes from the order: use reparent_nodes with index), and does not change the parent — moving a node into another frame is reparent_nodes."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Node IDs in colon format e.g. ['4029:12345']"),
			mcp.WithStringItems(),
		),
		mcp.WithNumber("x", mcp.Description("Target X position")),
		mcp.WithNumber("y", mcp.Description("Target Y position")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		params := map[string]interface{}{}
		if x, ok := req.GetArguments()["x"].(float64); ok {
			params["x"] = x
		}
		if y, ok := req.GetArguments()["y"].(float64); ok {
			params["y"] = y
		}
		resp, err := node.Send(ctx, "move_nodes", nodeIDs, params)
		return renderResponse(resp, err)
	})

	add(mcp.NewTool("resize_nodes",
		mcp.WithDescription("Resize nodes to a fixed size. This makes both axes FIXED: on auto-layout frames and children prefer update_node (width/height keep the other axis hugging, layoutSizingHorizontal/Vertical FILL or HUG)."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Node IDs in colon format e.g. ['4029:12345']"),
			mcp.WithStringItems(),
		),
		mcp.WithNumber("width", mcp.Description("New width in pixels")),
		mcp.WithNumber("height", mcp.Description("New height in pixels")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		params := map[string]interface{}{}
		if w, ok := req.GetArguments()["width"].(float64); ok {
			params["width"] = w
		}
		if h, ok := req.GetArguments()["height"].(float64); ok {
			params["height"] = h
		}
		resp, err := node.Send(ctx, "resize_nodes", nodeIDs, params)
		return renderResponse(resp, err)
	})

	add(mcp.NewTool("rename_node",
		mcp.WithDescription("Rename a node. Name layers by what they are (\"Header\", \"Card / Title\"), not \"Frame 12\" — lint_layout reports default names."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345'"),
		),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("New name for the node"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.GetArguments()["nodeId"].(string)
		name, _ := req.GetArguments()["name"].(string)
		resp, err := node.Send(ctx, "rename_node", []string{nodeID}, map[string]interface{}{"name": name})
		return renderResponse(resp, err)
	})

	add(tool("clone_node",
		"Duplicate a node with everything inside it. The result lists the copy's descendants with the ids of the layers they were copied from (descendants: [{sourceId, id, name}]), so you can edit the copy without reading it again. For repeated elements prefer a component and create_instance — copies are not linked.",
		[]mcp.ToolOption{
			mcp.WithString("nodeId", mcp.Required(), mcp.Description("Node to copy")),
			mcp.WithString("name", mcp.Description("Name of the copy")),
			mcp.WithNumber("x", mcp.Description("X of the copy (outside auto-layout)")),
			mcp.WithNumber("y", mcp.Description("Y of the copy")),
			mcp.WithString("parentId", mcp.Description("Parent of the copy (default: next to the original)")),
			mcp.WithNumber("index", mcp.Description("Position among the parent's children")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		nodeID, _ := args["nodeId"].(string)
		return sendTyped(ctx, node, "clone_node", []string{nodeID}, without(args, "nodeId"))
	})

	// ── Write — Delete ───────────────────────────────────────────────────

	add(mcp.NewTool("delete_nodes",
		mcp.WithDescription("Delete nodes and everything inside them. Each call is one undo step: the user can bring the nodes back with Ctrl+Z (Cmd+Z) in Figma, so deleting a badly built part and building it again properly is fine."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Node IDs to delete in colon format e.g. ['4029:12345']"),
			mcp.WithStringItems(),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		resp, err := node.Send(ctx, "delete_nodes", nodeIDs, nil)
		return renderResponse(resp, err)
	})
}
