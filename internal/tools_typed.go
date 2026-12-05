package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Typed write tools: one property vocabulary (normalized by plugin/src/typed-props.ts) shared by
// create_tree, create_frame, create_text, update_node and the rest.

// ── Shared parameter sets ────────────────────────────────────────────────────

func placementProps() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("parentId", mcp.Description("Parent node id (\"12:34\"). Default: the current page, placed right of everything on it.")),
		mcp.WithNumber("index", mcp.Description("Position among the parent's children (0 = first). Default: last.")),
	}
}

func commonProps() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("name", mcp.Description("Layer name: what it is (\"Header\", \"Card / Price\")")),
		mcp.WithNumber("x", mcp.Description("X in the parent; ignored inside auto-layout unless layoutPositioning ABSOLUTE")),
		mcp.WithNumber("y", mcp.Description("Y, as x")),
		mcp.WithNumber("width", mcp.Description("Width (px), kept FIXED; leave it out to hug the content")),
		mcp.WithNumber("height", mcp.Description("Height (px), as width")),
		mcp.WithString("layoutSizingHorizontal", mcp.Description("HUG fits the content (auto-layout frames, text); FILL stretches in an auto-layout parent"), mcp.Enum("FIXED", "HUG", "FILL")),
		mcp.WithString("layoutSizingVertical", mcp.Description("As layoutSizingHorizontal, for height"), mcp.Enum("FIXED", "HUG", "FILL")),
		mcp.WithString("layoutPositioning", mcp.Description("ABSOLUTE: out of the auto-layout flow, placed by x/y (decorations only); AUTO: back in"), mcp.Enum("AUTO", "ABSOLUTE")),
		mcp.WithString("fillColor", mcp.Description("Hex \"#RRGGBB\" or \"#RRGGBBAA\", \"none\" for no fill; nested frames have none by default")),
		mcp.WithString("fillStyle", mcp.Description("Local color style (name or id)")),
		mcp.WithString("fillVariable", mcp.Description("Local COLOR variable (name or id) to bind to fill")),
		mcp.WithString("strokeColor", mcp.Description("Border hex; \"none\" removes it")),
		mcp.WithString("strokeVariable", mcp.Description("Local COLOR variable (name or id) to bind to stroke")),
		mcp.WithNumber("strokeWeight", mcp.Description("Border width (px), all sides")),
		mcp.WithNumber("strokeTopWeight", mcp.Description("Top side only (px); sides not given get 0 on new nodes")),
		mcp.WithNumber("strokeRightWeight", mcp.Description("Right side only (px)")),
		mcp.WithNumber("strokeBottomWeight", mcp.Description("Bottom side only (px): a divider under a list item")),
		mcp.WithNumber("strokeLeftWeight", mcp.Description("Left side only (px)")),
		mcp.WithString("strokeAlign", mcp.Description("Default INSIDE on frames"), mcp.Enum("INSIDE", "OUTSIDE", "CENTER")),
		mcp.WithArray("effects", mcp.Description("[{type: DROP_SHADOW|INNER_SHADOW|LAYER_BLUR|BACKGROUND_BLUR, color: \"#00000026\", offsetX, offsetY, radius, spread}]; [] clears"), mcp.Items(map[string]any{"type": "object"})),
		mcp.WithNumber("opacity", mcp.Description("0–1")),
		mcp.WithBoolean("visible", mcp.Description("false hides the layer")),
		mcp.WithString("blendMode", mcp.Description("Layer blend mode"), mcp.Enum("PASS_THROUGH", "NORMAL", "DARKEN", "MULTIPLY", "LINEAR_BURN", "COLOR_BURN", "LIGHTEN", "SCREEN", "LINEAR_DODGE", "COLOR_DODGE", "OVERLAY", "SOFT_LIGHT", "HARD_LIGHT", "DIFFERENCE", "EXCLUSION", "HUE", "SATURATION", "COLOR", "LUMINOSITY")),
		mcp.WithBoolean("isMask", mcp.Description("true turns the node into a mask for following siblings")),
		mcp.WithString("maskType", mcp.Description("Mask mode (requires isMask: true on new nodes)"), mcp.Enum("ALPHA", "VECTOR", "LUMINANCE")),
	}
}

func frameProps() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("layoutMode", mcp.Description("Auto-layout: VERTICAL (stack), HORIZONTAL (row); use it whenever children line up"), mcp.Enum("HORIZONTAL", "VERTICAL", "NONE")),
		mcp.WithString("layoutWrap", mcp.Description("WRAP: a HORIZONTAL row wraps onto new lines (tags, grids)"), mcp.Enum("NO_WRAP", "WRAP")),
		mcp.WithString("primaryAxisAlignItems", mcp.Description("Along the direction; SPACE_BETWEEN puts the first and last at the edges (logo left, menu right)"), mcp.Enum("MIN", "CENTER", "MAX", "SPACE_BETWEEN")),
		mcp.WithString("counterAxisAlignItems", mcp.Description("Across the direction; no STRETCH: give the children FILL"), mcp.Enum("MIN", "CENTER", "MAX", "BASELINE")),
		mcp.WithNumber("itemSpacing", mcp.Description("Gap between children (px)")),
		mcp.WithNumber("counterAxisSpacing", mcp.Description("Gap between wrapped lines")),
		mcp.WithAny("padding", mcp.Description("24, [vertical, horizontal] or [top, right, bottom, left]")),
		mcp.WithNumber("paddingTop", mcp.Description("Overrides padding on its side; so do paddingRight/Bottom/Left")),
		mcp.WithNumber("paddingRight"),
		mcp.WithNumber("paddingBottom"),
		mcp.WithNumber("paddingLeft"),
		mcp.WithAny("cornerRadius", mcp.Description("12 or [topLeft, topRight, bottomRight, bottomLeft]")),
		mcp.WithBoolean("clipsContent", mcp.Description("Clip children to the frame")),
		mcp.WithObject("variableModes", mcp.Description("Explicit variable modes on this container: {\"Collection name or id\": \"Mode name or id\"}")),
	}
}

func textProps() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("fontFamily", mcp.Description("Default Inter; get_fonts lists the file's fonts")),
		mcp.WithString("fontStyle", mcp.Description("Exact Figma style name: \"Regular\", \"Bold\", \"Semi Bold\" (with the space in Inter); a wrong one fails with the nearest real ones")),
		mcp.WithNumber("fontSize", mcp.Description("px")),
		mcp.WithAny("lineHeight", mcp.Description("24 (px), \"150%\" or \"AUTO\"")),
		mcp.WithAny("letterSpacing", mcp.Description("-0.5 (px) or \"2%\"")),
		mcp.WithNumber("paragraphSpacing", mcp.Description("Between paragraphs (px)")),
		mcp.WithString("textAlignHorizontal", mcp.Enum("LEFT", "CENTER", "RIGHT", "JUSTIFIED")),
		mcp.WithString("textAlignVertical", mcp.Enum("TOP", "CENTER", "BOTTOM")),
		mcp.WithString("textCase", mcp.Enum("ORIGINAL", "UPPER", "LOWER", "TITLE", "SMALL_CAPS", "SMALL_CAPS_FORCED")),
		mcp.WithString("textDecoration", mcp.Enum("NONE", "UNDERLINE", "STRIKETHROUGH")),
		mcp.WithString("textAutoResize", mcp.Description("WIDTH_AND_HEIGHT: one line; HEIGHT: wraps at the width (paragraphs; the default when a width or FILL is given); NONE: a fixed box"), mcp.Enum("NONE", "WIDTH_AND_HEIGHT", "HEIGHT", "TRUNCATE")),
		mcp.WithString("textStyle", mcp.Description("Local text style (name or id)")),
		mcp.WithArray("ranges", mcp.Description("Styled parts of this one text node, never neighbouring nodes: [{text: \"банк\", fillColor: \"#00B3A4\"}] or [{start: 0, end: 7, fontStyle: \"Bold\"}]; keys fillColor, fontFamily, fontStyle, fontSize, textCase, textDecoration, letterSpacing, lineHeight"), mcp.Items(map[string]any{"type": "object"})),
	}
}

func joinOpts(groups ...[]mcp.ToolOption) []mcp.ToolOption {
	var out []mcp.ToolOption
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

func tool(name, description string, groups ...[]mcp.ToolOption) mcp.Tool {
	return mcp.NewTool(name, append([]mcp.ToolOption{mcp.WithDescription(description)}, joinOpts(groups...)...)...)
}

// ── Sending ──────────────────────────────────────────────────────────────────

// normalizeIDs fixes hyphen ids ("12-34") in the id lists and id params before validation.
func normalizeIDs(nodeIDs []string, params map[string]interface{}) {
	for i, id := range nodeIDs {
		nodeIDs[i] = NormalizeNodeID(id)
	}
	for _, key := range []string{"nodeId", "parentId", "componentId", "pageId", "referenceNodeId"} {
		if v, ok := params[key].(string); ok {
			params[key] = NormalizeNodeID(v)
		}
	}
}

// sendTyped validates like the leader's RPC path does, then sends.
func sendTyped(ctx context.Context, node *Node, tool string, nodeIDs []string, params map[string]interface{}) (*mcp.CallToolResult, error) {
	normalizeIDs(nodeIDs, params)
	if msg := ValidateRPC(tool, nodeIDs, params); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	resp, err := node.Send(ctx, tool, nodeIDs, params)
	return renderResponse(resp, err)
}

// idList reads one id ("nodeId") or several ("nodeIds") from the arguments.
func idList(args map[string]interface{}, one, many string) []string {
	var ids []string
	if raw, ok := args[many].([]interface{}); ok {
		ids = toStringSlice(raw)
	}
	if id, ok := args[one].(string); ok && id != "" {
		ids = append([]string{id}, ids...)
	}
	return ids
}

func without(args map[string]interface{}, keys ...string) map[string]interface{} {
	out := make(map[string]interface{}, len(args))
	for k, v := range args {
		out[k] = v
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// ── Files from disk ──────────────────────────────────────────────────────────

const maxAssetBytes = 20 * 1024 * 1024

var imageMagic = map[string][]byte{
	"png": {0x89, 'P', 'N', 'G'},
	"jpg": {0xFF, 0xD8, 0xFF},
	"gif": {'G', 'I', 'F', '8'},
}

// readImageFile reads a PNG/JPG/GIF from disk (absolute, or relative to the working directory)
// as base64, so the model never pushes image bytes through its own context.
func readImageFile(path string) (string, error) {
	data, err := readImageBytes(path)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// readImageBytes reads a PNG/JPG/GIF from disk and checks its magic bytes.
func readImageBytes(path string) ([]byte, error) {
	data, err := readAsset(path)
	if err != nil {
		return nil, err
	}
	for _, magic := range imageMagic {
		if len(data) >= len(magic) && string(data[:len(magic)]) == string(magic) {
			return data, nil
		}
	}
	return nil, fmt.Errorf("filePath %s is not a PNG, JPG or GIF image (Figma imports only these; convert WebP/SVG first, or use import_svg for SVG)", path)
}

func readSvgFile(path string) (string, error) {
	data, err := readAsset(path)
	if err != nil {
		return "", err
	}
	text := string(data)
	if !strings.Contains(text, "<svg") {
		return "", fmt.Errorf("filePath %s does not contain SVG markup", path)
	}
	return text, nil
}

func readAsset(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(wd, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("filePath: %v", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("filePath %s is a directory", path)
	}
	if info.Size() > maxAssetBytes {
		return nil, fmt.Errorf("filePath %s is %d MiB, over the %d MiB limit", path, info.Size()/(1024*1024), maxAssetBytes/(1024*1024))
	}
	return os.ReadFile(path)
}

// maxTreeBytes bounds a treePath file: a converted page with its texts is a few MiB.
const maxTreeBytes = 64 * 1024 * 1024

// readTreeFile reads a create_tree root node from a JSON file and returns it with the file's
// folder, which relative filePath values inside the tree are taken from.
func readTreeFile(path string) (map[string]interface{}, string, error) {
	abs := path
	if !filepath.IsAbs(abs) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, "", err
		}
		abs = filepath.Join(wd, path)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, "", fmt.Errorf("treePath: %v", err)
	}
	if info.IsDir() {
		return nil, "", fmt.Errorf("treePath %s is a folder; give the tree.json inside it", path)
	}
	if info.Size() > maxTreeBytes {
		return nil, "", fmt.Errorf("treePath %s is %d MiB, over the %d MiB limit", path, info.Size()/(1024*1024), maxTreeBytes/(1024*1024))
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, "", fmt.Errorf("treePath: %v", err)
	}
	var tree map[string]interface{}
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, "", fmt.Errorf("treePath %s is not a JSON node object: %v", path, err)
	}
	return tree, filepath.Dir(abs), nil
}

var treeLogger = log.New(os.Stderr, "[create_tree] ", 0)

// treeImages is the images table of a create_tree request: each picture file is read and sent
// once, and every image node showing it points at it by imageRef.
type treeImages struct {
	refs  map[string]string      // absolute file path → ref
	table map[string]interface{} // ref → base64
	// nodes counts the image nodes pointing into the table; inline is what they would carry
	// as imageData each.
	nodes, inline int
}

func newTreeImages() *treeImages {
	return &treeImages{refs: map[string]string{}, table: map[string]interface{}{}}
}

// add reads the picture at path unless the table has it already and returns its ref.
func (t *treeImages) add(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	ref, ok := t.refs[abs]
	if !ok {
		b64, err := readImageFile(abs)
		if err != nil {
			return "", err
		}
		ref = fmt.Sprintf("img%d", len(t.refs)+1)
		t.refs[abs] = ref
		t.table[ref] = b64
	}
	t.nodes++
	t.inline += len(t.table[ref].(string))
	return ref, nil
}

// size is the base64 the table carries.
func (t *treeImages) size() int {
	n := 0
	for _, v := range t.table {
		n += len(v.(string))
	}
	return n
}

// resolveTreeFiles replaces filePath on image/svg nodes of a create_tree tree with their content
// and fixes hyphen component ids. A relative filePath is taken from baseDir when one is given
// (the folder of a treePath file), else from the working directory. With images, a picture goes
// into that table and its node gets an imageRef; without, the node carries it as imageData.
func resolveTreeFiles(n interface{}, path, baseDir string, images *treeImages) error {
	m, ok := n.(map[string]interface{})
	if !ok {
		return nil
	}
	if id, ok := m["componentId"].(string); ok {
		m["componentId"] = NormalizeNodeID(id)
	}
	if fp, ok := m["filePath"].(string); ok && fp != "" {
		if baseDir != "" && !filepath.IsAbs(fp) {
			fp = filepath.Join(baseDir, filepath.FromSlash(fp))
		}
		switch m["type"] {
		case "image":
			if images != nil {
				ref, err := images.add(fp)
				if err != nil {
					return fmt.Errorf("%s: %v", path, err)
				}
				m["imageRef"] = ref
				break
			}
			b64, err := readImageFile(fp)
			if err != nil {
				return fmt.Errorf("%s: %v", path, err)
			}
			m["imageData"] = b64
		case "svg":
			svg, err := readSvgFile(fp)
			if err != nil {
				return fmt.Errorf("%s: %v", path, err)
			}
			m["svg"] = svg
		default:
			return fmt.Errorf("%s: filePath works on image and svg nodes", path)
		}
		delete(m, "filePath")
	}
	if children, ok := m["children"].([]interface{}); ok {
		for i, c := range children {
			if err := resolveTreeFiles(c, fmt.Sprintf("%s.children[%d]", path, i), baseDir, images); err != nil {
				return err
			}
		}
	}
	return nil
}

// treeKeys reads and checks the keys param of create_tree before the handler strips it from
// the args (the ValidateRPC case never sees it).
func treeKeys(args map[string]interface{}, short bool) ([]string, string) {
	v, ok := args["keys"]
	if !ok {
		return nil, ""
	}
	list, isList := v.([]interface{})
	if !isList || len(toStringSlice(list)) != len(list) {
		return nil, "keys must be a list of tree key strings"
	}
	if !short {
		return nil, "keys works with treePath only — an inline tree answers with every key's id anyway"
	}
	return toStringSlice(list), ""
}

// renderShortTreeAnswer trims a create_tree answer that came from a treePath file: the full
// key→id map of a converted page is tens of KB, so only the keys the caller asked for are
// returned, beside the root, the count and the warnings.
func renderShortTreeAnswer(data interface{}, keys []string) (*mcp.CallToolResult, error) {
	m, ok := data.(map[string]interface{})
	if !ok {
		return renderResponse(BridgeResponse{Data: data}, nil)
	}
	out := map[string]interface{}{}
	for _, k := range []string{"root", "createdCount", "warnings"} {
		if v, exists := m[k]; exists {
			out[k] = v
		}
	}
	if len(keys) > 0 {
		for _, field := range []string{"ids", "nodes"} {
			all, ok := m[field].(map[string]interface{})
			if !ok {
				continue
			}
			picked := map[string]interface{}{}
			for _, k := range keys {
				if v, exists := all[k]; exists {
					picked[k] = v
				}
			}
			out[field] = picked
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}

// ── Descriptions ─────────────────────────────────────────────────────────────

const createTreeDescription = `Build a whole section — or a whole screen — in ONE call: a JSON tree of nodes created in the right order (fonts loaded first, auto-layout set before sizes, FILL applied after the child is inside its parent). The preferred way to lay out anything with more than one or two layers.

Node: {"type": ..., "key": "unique-name", ...properties, "children": [...]}
- type: autoLayout (a frame with auto-layout; layoutMode HORIZONTAL by default, give "VERTICAL" for a stack), frame, component, text, rectangle, ellipse, image, svg, instance. Only autoLayout, frame and component take children.
- key: your own name for the node; the result maps every key to its new node id ("ids").
- properties: the same as update_node — layout, padding, itemSpacing, alignment, sizing, fillColor, fillVariable, strokes, strokeVariable, cornerRadius, effects, opacity, visible, blendMode, isMask, maskType, variableModes, and on text nodes text, fontFamily, fontStyle, fontSize, lineHeight, ranges. On text nodes, optional lines (positive integer): expected line count from the browser — stored in h2t.lines, warns on mismatch after build, and checked by lint_layout as text-wrap-mismatch.
- image: filePath (PNG/JPG on disk; a file shown by many nodes is read and sent once) or imageData (base64) or imageHash, + scaleMode and size.
- svg: svg markup or filePath (.svg) — icons and simple graphics, sized by width/height.
- unwrap (root only, boolean): after building, moves the root's children directly onto its parent at the same coordinates and removes the wrapper (used by html_to_tree so the screen and Components sit directly on the page).
- instance: componentId (an existing component) or componentKey (the key of a component in this tree); texts {"Layer name": "text"}, props {"Property": value} and nestedProps {"Nested instance": {"props": ..., "texts": ...}} set its content.
- inside a component: textProperty "Title" on a text node makes it a text property of the component, visibleProperty "Show icon" on any node a boolean property, swapProperty "Icon" on an instance (the icon) a swap property — then each copy picks its icon with props {"Icon": "<icon component id or key in this tree>"}.

Rules the tool follows for you: a given width/height is kept (FIXED), a missing one hugs the content (HUG); "layoutSizingHorizontal": "FILL" stretches a child across its auto-layout parent; a text with a width or FILL wraps (one node per paragraph — never one node per line); nested frames have no fill unless you give fillColor.

Typical section: {"type":"autoLayout","layoutMode":"VERTICAL","width":1280,"padding":[80,120],"itemSpacing":32,"children":[{"type":"text","text":"Heading","fontSize":48,"fontStyle":"Bold","layoutSizingHorizontal":"FILL"},{"type":"autoLayout","itemSpacing":16,"layoutSizingHorizontal":"FILL","primaryAxisAlignItems":"SPACE_BETWEEN","children":[...]}]}

Repeated items (list rows, cards): build the component first — create_component, or a create_tree whose root is an autoLayout "Components" frame holding {"type":"component",...} nodes with textProperty on their texts — then place every copy in the layout as {"type":"instance","componentId":"…","props":{"Title":"…"}}. The layout holds only instances; the masters stay beside it.

A tree too large to send — a whole page converted by html_to_tree or psd_to_tree (the figbridge html-to-tree / psd-to-tree commands) — goes as treePath, the tree.json on disk, instead of tree: it is read by the server and never passes through your context; its relative filePath values point into its own folder (icons/, images/). Install the fonts the converter lists first. With treePath the answer is short — root, createdCount, warnings — because the full key→id map of a converted page is tens of KB; list the keys you need the new node ids of (the screen frame, the Components frame) in keys.

If the call returns an error, nothing is created: fix the tree and call again. A timeout is not such an error — the plugin may still be building, so read the canvas (get_metadata) before calling again. Check the result with lint_layout and get_screenshot. Warnings in the result point at likely mistakes (text squeezed to a sliver, FILL inside a hugging parent, a size or text line count that came out different).`

// ── Registration ─────────────────────────────────────────────────────────────

func registerTypedTools(s *server.MCPServer, node *Node) {
	s.AddTool(tool("create_tree", createTreeDescription,
		[]mcp.ToolOption{
			mcp.WithObject("tree", mcp.Description("Root node: {\"type\": \"autoLayout\", \"key\": \"section\", ..., \"children\": [...]}. Give tree or treePath")),
			mcp.WithString("treePath", mcp.Description("Instead of tree: a .json file on disk holding the root node (absolute, or relative to the working directory), e.g. the tree.json that html_to_tree / psd_to_tree writes; relative filePath values inside it are taken from the file's folder")),
			mcp.WithArray("keys", mcp.Description("With treePath: also return the new node ids of these keys of the tree (the answer is short otherwise — root, createdCount, warnings)"), mcp.WithStringItems()),
		},
		placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		baseDir := ""
		short := false
		if p, _ := args["treePath"].(string); p != "" {
			if args["tree"] != nil {
				return mcp.NewToolResultError("give tree or treePath, not both"), nil
			}
			tree, dir, err := readTreeFile(p)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			args = without(args, "treePath")
			args["tree"], baseDir = tree, dir
			short = true
		}
		delete(args, "treePath")
		images := newTreeImages()
		if err := resolveTreeFiles(args["tree"], "tree", baseDir, images); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if len(images.table) > 0 {
			args["images"] = images.table
			treeLogger.Printf("%d image nodes share %d files: %s sent (%s inline)",
				images.nodes, len(images.table), formatSize(images.size()), formatSize(images.inline))
		}
		keys, msg := treeKeys(args, short)
		if msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		args = without(args, "keys")
		if !short {
			return sendTyped(ctx, node, "create_tree", nil, args)
		}
		normalizeIDs(nil, args)
		if msg := ValidateRPC("create_tree", nil, args); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		resp, err := node.Send(ctx, "create_tree", nil, args)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if resp.Error != "" {
			return mcp.NewToolResultError(resp.Error), nil
		}
		return renderShortTreeAnswer(resp.Data, keys)
	})

	s.AddTool(tool("update_node",
		`Change properties of existing nodes: geometry, auto-layout (layoutMode, padding, itemSpacing, alignment), sizing (FIXED/HUG/FILL), fills, strokes and stroke sides, corner radius, effects, opacity, visibility, locking, and on text nodes the text and its styling (font, size, lineHeight, ranges). Takes the same properties as the nodes of create_tree, applied in the right order (layout mode → size → font → the rest → text → ranges); a size change keeps the other axis hugging if it did. Instances also take texts {"Layer name": "text"} and props.

Use it to fix what lint_layout reports, e.g. {"nodeId": "12:34", "layoutMode": "VERTICAL", "itemSpacing": 16} or {"nodeIds": [...], "layoutSizingHorizontal": "FILL"}. To move a node into another parent use reparent_nodes. Undo: Ctrl+Z in Figma.`,
		[]mcp.ToolOption{
			mcp.WithString("nodeId", mcp.Description("Node to change")),
			mcp.WithArray("nodeIds", mcp.Description("Several nodes to change the same way"), mcp.WithStringItems()),
			mcp.WithString("text", mcp.Description("New text of a TEXT node")),
			mcp.WithObject("texts", mcp.Description("Instances/frames: {\"Layer name\": \"new text\"} for text layers inside")),
			mcp.WithObject("props", mcp.Description("Instances: component property values {\"Label\": \"Buy\", \"State\": \"Hover\"}")),
			mcp.WithObject("nestedProps", mcp.Description("Instances: nested/exposed instance overrides {\"Nested name\": {\"props\": ..., \"texts\": ...}}")),
			mcp.WithBoolean("locked", mcp.Description("true locks the layer on the canvas (a reference picture), false unlocks it")),
		},
		commonProps(), frameProps(), textProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		ids := idList(args, "nodeId", "nodeIds")
		return sendTyped(ctx, node, "update_node", ids, without(args, "nodeId", "nodeIds"))
	})

	s.AddTool(tool("reparent_nodes",
		"Move nodes into another parent (an auto-layout frame, a section, a page) and/or to a given position among its children — also to reorder children of the same parent. Several nodes keep the given order, starting at index. Inside auto-layout the order is the visual order. Use it for layers that ended up in the wrong container or out of reading order (lint_layout: layer-order).",
		[]mcp.ToolOption{
			mcp.WithArray("nodeIds", mcp.Required(), mcp.Description("Nodes to move, in the order they should end up"), mcp.WithStringItems()),
			mcp.WithString("parentId", mcp.Required(), mcp.Description("New parent (can be the current one, to reorder)")),
			mcp.WithNumber("index", mcp.Description("Position of the first node among the parent's children (0 = first). Default: at the end")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		raw, _ := args["nodeIds"].([]interface{})
		return sendTyped(ctx, node, "reparent_nodes", toStringSlice(raw), without(args, "nodeIds"))
	})

	s.AddTool(tool("wrap_in_auto_layout",
		"Wrap sibling nodes that sit side by side or stacked by x/y into a new auto-layout frame, in their place. Direction and gap are read from how they are arranged now (stacked → VERTICAL, side by side → HORIZONTAL) unless given; children are ordered by position. The quickest fix for lint_layout's no-auto-layout. Takes frame properties (padding, alignment, fillColor…) for the new wrapper.",
		[]mcp.ToolOption{
			mcp.WithArray("nodeIds", mcp.Required(), mcp.Description("Siblings to wrap (same parent)"), mcp.WithStringItems()),
		},
		commonProps(), frameProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		raw, _ := args["nodeIds"].([]interface{})
		return sendTyped(ctx, node, "wrap_in_auto_layout", toStringSlice(raw), without(args, "nodeIds"))
	})

	// ── Components ──

	s.AddTool(tool("create_component",
		`Make a component — the master of a repeated element (list item, card, button). Either turn an existing frame into one (nodeId), or build a new one from a tree (tree: the same node format as create_tree; its root becomes the component). textProperties names the text layers that change between copies ("Title", "Price") and makes them text properties, so instances set them by name. Calling it on an existing component with textProperties adds them.

Then place copies with create_instance (items: one entry per copy, each with its own texts). Build the component once, before the layout that repeats it.`,
		[]mcp.ToolOption{
			mcp.WithString("nodeId", mcp.Description("Frame to turn into a component (or an existing component, to add textProperties)")),
			mcp.WithObject("tree", mcp.Description("Content of a new component, as a create_tree node (type is set to component)")),
			mcp.WithAny("textProperties", mcp.Description("Text layer names to expose as text properties, e.g. [\"Title\", \"Price\"], or \"all\"")),
			mcp.WithString("name", mcp.Description("Component name")),
		},
		placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		if err := resolveTreeFiles(args["tree"], "tree", "", nil); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return sendTyped(ctx, node, "create_component", nil, args)
	})

	s.AddTool(tool("create_instance",
		`Place instances (linked copies) of a component. texts {"Layer name": "text"} replaces the text of named layers (or text properties of that name); props sets component properties, including the variant ("State": "Hover"). items creates several instances in one call, in order — e.g. five list items: "items": [{"texts": {"Title": "Кэшбэк"}}, {"texts": {"Title": "Без комиссии"}}, ...]. Inside auto-layout give layoutSizingHorizontal "FILL" to stretch them.`,
		[]mcp.ToolOption{
			mcp.WithString("componentId", mcp.Required(), mcp.Description("Component (or component set) id")),
			mcp.WithObject("texts", mcp.Description("{\"Layer name\": \"text\"} for every instance (items can override)")),
			mcp.WithObject("props", mcp.Description("Component property values for every instance")),
			mcp.WithObject("nestedProps", mcp.Description("Nested/exposed instance overrides {\"Nested name\": {\"props\": ..., \"texts\": ...}}")),
			mcp.WithArray("items", mcp.Description("One object per instance: {texts?, props?, nestedProps?, name?}"), mcp.Items(map[string]any{"type": "object"})),
			mcp.WithString("name", mcp.Description("Instance name")),
			mcp.WithNumber("x", mcp.Description("X (outside auto-layout)")),
			mcp.WithNumber("y", mcp.Description("Y (outside auto-layout)")),
			mcp.WithString("layoutSizingHorizontal", mcp.Description("FIXED, HUG or FILL"), mcp.Enum("FIXED", "HUG", "FILL")),
			mcp.WithString("layoutSizingVertical", mcp.Description("FIXED, HUG or FILL"), mcp.Enum("FIXED", "HUG", "FILL")),
		},
		placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_instance", nil, req.GetArguments())
	})

	s.AddTool(tool("set_instance_properties",
		"Change the content of instances: props sets component properties (text, boolean, variant — by their names), texts replaces text layers by name, nestedProps configures exposed/nested instances. Several instances at once with nodeIds.",
		[]mcp.ToolOption{
			mcp.WithString("nodeId", mcp.Description("Instance id")),
			mcp.WithArray("nodeIds", mcp.Description("Several instances"), mcp.WithStringItems()),
			mcp.WithObject("props", mcp.Description("{\"Title\": \"New\", \"Show icon\": false, \"State\": \"Hover\"}")),
			mcp.WithObject("texts", mcp.Description("{\"Layer name\": \"text\"}")),
			mcp.WithObject("nestedProps", mcp.Description("{\"Nested instance name\": {\"props\": {...}, \"texts\": {...}}}")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		return sendTyped(ctx, node, "set_instance_properties", idList(args, "nodeId", "nodeIds"), without(args, "nodeId", "nodeIds"))
	})

	s.AddTool(tool("combine_as_variants",
		"Join components into a component set (variants of one element: states, sizes). Their names must be \"Property=Value\" (\"State=Default\", \"State=Hover, Size=L\") — pass variantNames to rename them in the same call. The set is laid out as an auto-layout row so the variants do not overlap.",
		[]mcp.ToolOption{
			mcp.WithArray("componentIds", mcp.Required(), mcp.Description("Components to combine (at least two)"), mcp.WithStringItems()),
			mcp.WithArray("variantNames", mcp.Description("New names, one per component, e.g. [\"State=Default\", \"State=Hover\"]"), mcp.WithStringItems()),
			mcp.WithString("name", mcp.Description("Component set name, e.g. \"Button\"")),
			mcp.WithString("parentId", mcp.Description("Where the set goes (default: where the first component is)")),
			mcp.WithString("layoutMode", mcp.Description("HORIZONTAL (default) or VERTICAL"), mcp.Enum("HORIZONTAL", "VERTICAL")),
			mcp.WithNumber("itemSpacing", mcp.Description("Gap between variants (default 24)")),
			mcp.WithAny("padding", mcp.Description("Padding of the set (default 24)")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		raw, _ := args["componentIds"].([]interface{})
		return sendTyped(ctx, node, "combine_as_variants", toStringSlice(raw), without(args, "componentIds"))
	})

	// ── SVG, pages, effects, styles ──

	s.AddTool(tool("import_svg",
		"Create vector layers from SVG markup — icons, logo marks, simple decorative graphics. Prefer this to a raster image for anything flat. width/height scale it (keeping the aspect ratio when only one is given).",
		[]mcp.ToolOption{
			mcp.WithString("svg", mcp.Description("SVG markup \"<svg …>…</svg>\"")),
			mcp.WithString("filePath", mcp.Description("Path to an .svg file (absolute or relative to the server's working directory) instead of svg; alias: path")),
			mcp.WithString("path", mcp.Description("Alias for filePath")),
			mcp.WithString("name", mcp.Description("Layer name")),
			mcp.WithNumber("x", mcp.Description("X (outside auto-layout)")),
			mcp.WithNumber("y", mcp.Description("Y (outside auto-layout)")),
			mcp.WithNumber("width", mcp.Description("Width to draw it at")),
			mcp.WithNumber("height", mcp.Description("Height to draw it at")),
			mcp.WithString("layoutPositioning", mcp.Description("ABSOLUTE for a decoration on top of an auto-layout flow"), mcp.Enum("AUTO", "ABSOLUTE")),
		},
		placementProps(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		if msg := ResolveFilePathAlias(args); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		if fp, ok := args["filePath"].(string); ok && fp != "" {
			svg, err := readSvgFile(fp)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			args["svg"] = svg
			delete(args, "filePath")
		}
		return sendTyped(ctx, node, "import_svg", nil, args)
	})

	s.AddTool(tool("create_page",
		"Create a page (and switch to it unless switchTo is false). Use a new page for a new layout instead of putting it next to existing work.",
		[]mcp.ToolOption{
			mcp.WithString("name", mcp.Description("Page name")),
			mcp.WithString("background", mcp.Description("Canvas background, an opaque hex colour like \"#1E1E1E\"; omitted → Figma's default")),
			mcp.WithBoolean("switchTo", mcp.Description("Make it the current page (default true) — new nodes go to the current page")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_page", nil, req.GetArguments())
	})

	s.AddTool(tool("set_current_page",
		"Switch the current page (by id or name). Tools that create nodes without parentId put them on the current page. get_pages lists the pages.",
		[]mcp.ToolOption{
			mcp.WithString("pageId", mcp.Description("Page id")),
			mcp.WithString("name", mcp.Description("Page name, instead of pageId")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "set_current_page", nil, req.GetArguments())
	})

	s.AddTool(tool("set_effects",
		"Set shadows and blurs on nodes, replacing their effects. effects: [{type: \"DROP_SHADOW\", color: \"#0000001A\", offsetX: 0, offsetY: 4, radius: 12, spread: 0}], INNER_SHADOW the same, LAYER_BLUR/BACKGROUND_BLUR take radius; [] removes all.",
		[]mcp.ToolOption{
			mcp.WithArray("nodeIds", mcp.Required(), mcp.Description("Nodes to change"), mcp.WithStringItems()),
			mcp.WithArray("effects", mcp.Required(), mcp.Description("Effects list (see above)"), mcp.Items(map[string]any{"type": "object"})),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		raw, _ := args["nodeIds"].([]interface{})
		return sendTyped(ctx, node, "set_effects", toStringSlice(raw), without(args, "nodeIds"))
	})

	s.AddTool(tool("create_style",
		"Create a local style to reuse: PAINT (color), TEXT (font, size, line height…) or EFFECT (shadows). Apply it by name with fillStyle / strokeStyle / textStyle / effectStyle in create_tree and update_node.",
		[]mcp.ToolOption{
			mcp.WithString("styleType", mcp.Required(), mcp.Description("PAINT, TEXT or EFFECT"), mcp.Enum("PAINT", "TEXT", "EFFECT")),
			mcp.WithString("name", mcp.Required(), mcp.Description("Style name; \"/\" groups, e.g. \"Brand/Primary\", \"Heading/H1\"")),
			mcp.WithString("color", mcp.Description("PAINT: hex color")),
			mcp.WithString("fontFamily", mcp.Description("TEXT: font family (default Inter)")),
			mcp.WithString("fontStyle", mcp.Description("TEXT: font style (default Regular)")),
			mcp.WithNumber("fontSize", mcp.Description("TEXT: font size")),
			mcp.WithAny("lineHeight", mcp.Description("TEXT: px, \"150%\" or \"AUTO\"")),
			mcp.WithAny("letterSpacing", mcp.Description("TEXT: px or \"2%\"")),
			mcp.WithString("textCase", mcp.Description("TEXT: ORIGINAL, UPPER, LOWER, TITLE")),
			mcp.WithString("textDecoration", mcp.Description("TEXT: NONE, UNDERLINE, STRIKETHROUGH")),
			mcp.WithArray("effects", mcp.Description("EFFECT: as in set_effects"), mcp.Items(map[string]any{"type": "object"})),
			mcp.WithString("description", mcp.Description("Style description")),
		},
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return sendTyped(ctx, node, "create_style", nil, req.GetArguments())
	})
}
