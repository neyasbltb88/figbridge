package internal

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const lintLayoutDescription = `Audit the structure of a frame (or the one selected node): what makes it a "picture made of layers" instead of an editable layout. Read-only. Run it after building a section and fix what it finds before moving on; run it again until structuralFindings is 0.

Rules (code = benchmark/RUBRIC.md):
- no-auto-layout (A1): children lined up in a row/column by hand-set x/y → wrap_in_auto_layout;
- divider-rectangles (A1): thin rectangles separating stacked content → stroke sides or an auto-layout stack;
- absolute-content (A2): text/content floating ABSOLUTE inside auto-layout;
- split-paragraph / split-line (A3): one paragraph cut into lines, one line glued from several texts → one text node, ranges for styling;
- manual-line-breaks / text-wrap-mismatch (A4): multi-line text with auto width → width + textAutoResize HEIGHT; or rendered line count differs from expected h2t.lines from the browser → check font (get_fonts) and width, no manual \n;
- fake-button (A5): text lying on a rectangle → auto-layout frame with the text inside;
- repeated-not-component / repeated-loose-layers (A6): same structure repeated as copies or loose layers → create_component + create_instance;
- component-without-properties (A7): component texts not exposed as text properties;
- layer-order (A8): layers not in reading order → reparent_nodes with index;
- default-name (A9): "Frame 12", "Rectangle 3";
- text-collapsed, text-clipped, image-placeholder (B4): text squeezed to a sliver, text cut off (TRUNCATE or sticking out of a clipping frame), empty rectangles standing in for images.

Optional design rules (when design: true; counted in designFindings, never affect structuralFindings or score):
- low-contrast (D1): WCAG contrast below 4.5:1 (normal text) or 3.0:1 (large text / icons) against nearest solid ancestor;
- mixed-control-heights (D2): sibling interactive controls in a HORIZONTAL row differ by >= 4px in height;
- unaligned-row-controls (D3): HORIZONTAL row with mixed-height children uses MIN/MAX instead of CENTER/BASELINE alignment;
- default-copy-leak (D4, when locale is non-English): leftover English UI-kit defaults (e.g. "Button", "Label", "Placeholder") including inside instances;
- duplicate-sibling-icons (D5): distinct sibling nav/menu items share the same icon;
- emoji-as-icon (D6): a text holds an emoji or pictograph (🔒, ⚙, ↻) standing in for an icon, including inside instances;
- unbound-color (D7, when the file has local colour variables): a solid fill or stroke of a node that is neither an instance nor inside one, bound to neither a variable nor a paint style.

Each finding has nodeId (and related nodeIds), why it is a problem, and which tool fixes it. score is rubric part A without A10 (max 66).`

func registerLintTools(s *server.MCPServer, node *Node) {
	s.AddTool(mcp.NewTool("lint_layout",
		mcp.WithDescription(lintLayoutDescription),
		mcp.WithString("nodeId", mcp.Description("Root of the subtree to audit (a section or a whole screen). Default: the single selected node")),
		mcp.WithNumber("maxFindings", mcp.Description("Most findings to return (default 100); counts always cover all")),
		mcp.WithBoolean("components", mcp.Description("Check componentization rules A6/A7 (default true; pass false when the layout was built without components)")),
		mcp.WithBoolean("design", mcp.Description("Run universal UI design checks D1-D7 (default false). Reported in designFindings without affecting structuralFindings or score")),
		mcp.WithString("locale", mcp.Description("Target language tag for design checks (e.g. \"ru\", \"en\"). Enables default-copy-leak when design is true and locale is non-English")),
		mcp.WithReadOnlyHintAnnotation(true),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "lint_layout", nil, req.GetArguments())
	})
}
