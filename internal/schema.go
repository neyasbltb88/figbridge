package internal

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// nodeIDPattern matches Figma node IDs: colon-separated integers e.g. "4029:12345", and ids of
// layers inside instances, "I<instance id>;<layer id>" e.g. "I54:407;54:282".
var nodeIDPattern = regexp.MustCompile(`^(\d+:\d+|I\d+:\d+(;\d+:\d+)+)$`)

// opaqueHexPattern matches an opaque hex colour: "#rgb" or "#rrggbb", the "#" optional.
var opaqueHexPattern = regexp.MustCompile(`^#?([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// localeTagPattern matches a BCP-47-like language tag such as "ru", "en", or "pt-BR".
var localeTagPattern = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)

// NormalizeNodeID converts hyphen-format node IDs (LLM output artifact) to colon format.
// "4029-12345" → "4029:12345". No-ops for already-valid or unrecognized strings.
func NormalizeNodeID(s string) string {
	if strings.Contains(s, "-") && !strings.Contains(s, ":") {
		normalized := strings.ReplaceAll(s, "-", ":")
		if nodeIDPattern.MatchString(normalized) {
			return normalized
		}
	}
	return s
}

// ValidNodeID reports whether s is a valid Figma node ID.
func ValidNodeID(s string) bool {
	return nodeIDPattern.MatchString(s)
}

// ResolveFilePathAlias maps "path" to "filePath" when only "path" is given, or returns an
// error if both are provided.
func ResolveFilePathAlias(params map[string]interface{}) string {
	fp, _ := params["filePath"].(string)
	p, _ := params["path"].(string)
	if fp != "" && p != "" {
		return "pass either filePath or path, not both"
	}
	if p != "" {
		params["filePath"] = p
		delete(params, "path")
	}
	return ""
}

var numericParamKeys = []string{
	"x", "y", "width", "height", "rotation", "opacity", "fontSize",
	"itemSpacing", "counterAxisSpacing",
	"paddingTop", "paddingRight", "paddingBottom", "paddingLeft",
	"paragraphSpacing",
	"strokeWeight", "strokeTopWeight", "strokeRightWeight", "strokeBottomWeight", "strokeLeftWeight",
	"index", "depth", "limit", "scale", "maxFindings", "maxSide", "fitSide",
}

// coerceNumericStrings converts string-encoded numbers (e.g. "24") to float64 in place.
func coerceNumericStrings(params map[string]interface{}, keys ...string) {
	for _, k := range keys {
		s, ok := params[k].(string)
		if !ok {
			continue
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			params[k] = f
		}
	}
}

// ValidateRPC validates an incoming RPC request against the tool's expected
// input shape. Returns an error string on failure, empty string if valid.
func ValidateRPC(tool string, nodeIDs []string, params map[string]interface{}) string {
	coerceNumericStrings(params, numericParamKeys...)
	switch tool {
	case "get_node":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}

	case "get_nodes_info":
		if len(nodeIDs) == 0 {
			return "nodeIds is required and must not be empty"
		}
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}

	case "get_screenshot":
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}
		if format, ok := params["format"].(string); ok {
			if !validExportFormat(format) {
				return fmt.Sprintf("format must be PNG, SVG, JPG, or PDF, got: %s", format)
			}
		}
		for _, key := range []string{"scale", "fitSide", "maxSide"} {
			if v, ok := params[key]; ok {
				if f, isNum := v.(float64); !isNum || f <= 0 {
					return fmt.Sprintf("%s must be a positive number, got: %v", key, v)
				}
			}
		}

	case "save_screenshots":
		items, ok := params["items"]
		if !ok {
			return "items is required"
		}
		itemList, ok := items.([]interface{})
		if !ok || len(itemList) == 0 {
			return "items must be a non-empty array"
		}
		for i, item := range itemList {
			m, ok := item.(map[string]interface{})
			if !ok {
				return fmt.Sprintf("items[%d] must be an object", i)
			}
			nodeID, _ := m["nodeId"].(string)
			if !ValidNodeID(nodeID) {
				return fmt.Sprintf("items[%d].nodeId must use colon format e.g. 4029:12345", i)
			}
			outputPath, _ := m["outputPath"].(string)
			if outputPath == "" {
				return fmt.Sprintf("items[%d].outputPath is required", i)
			}
		}
		if v, ok := params["overwrite"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "overwrite must be true or false"
			}
		}

	case "use_figma":
		code, _ := params["code"].(string)
		if strings.TrimSpace(code) == "" {
			return "code is required"
		}
		if len(code) > maxExecRequestBytes {
			return fmt.Sprintf("code is %d KiB, over the 100 KiB limit", len(code)/1024)
		}

	case "get_metadata", "get_variable_defs":
		if nodeID, ok := params["nodeId"].(string); ok && nodeID != "" && !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}

	case "search_design_system":
		rawQueries, hasQueries := params["queries"]
		_, hasQuery := params["query"].(string)
		if !hasQueries && !hasQuery {
			return "queries or query is required"
		}
		if hasQueries {
			list, ok := rawQueries.([]interface{})
			if !ok || len(list) == 0 {
				return "queries must be a non-empty array of {entity, query}"
			}
			for i, item := range list {
				m, ok := item.(map[string]interface{})
				if !ok {
					return fmt.Sprintf("queries[%d] must be an object", i)
				}
				entity, _ := m["entity"].(string)
				switch entity {
				case "component", "variable", "style":
				default:
					return fmt.Sprintf("queries[%d].entity must be component, variable, or style, got: %q", i, entity)
				}
				if _, ok := m["query"].(string); !ok {
					return fmt.Sprintf("queries[%d].query must be a string", i)
				}
			}
		}
		if v, ok := params["includeLibraryKeys"]; ok {
			list, isList := v.([]interface{})
			if !isList || len(toStringSlice(list)) != len(list) {
				return "includeLibraryKeys must be a list of strings"
			}
		}
		for _, k := range []string{"includeComponents", "includeVariables", "includeStyles"} {
			if v, ok := params[k]; ok {
				if _, isBool := v.(bool); !isBool {
					return fmt.Sprintf("%s must be true or false", k)
				}
			}
		}
		if msg := optionalID(params, "pageId"); msg != "" {
			return msg
		}
		if v, ok := params["limit"]; ok {
			if f, isNum := v.(float64); !isNum || f <= 0 {
				return "limit must be a positive number"
			}
		}

	case "get_local_components":
		if v, ok := params["query"]; ok {
			if _, isStr := v.(string); !isStr {
				return "query must be a string"
			}
		}
		if msg := optionalID(params, "pageId"); msg != "" {
			return msg
		}
		if v, ok := params["limit"]; ok {
			if f, isNum := v.(float64); !isNum || f <= 0 {
				return "limit must be a positive number"
			}
		}
		if v, ok := params["includeVariants"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "includeVariants must be true or false"
			}
		}

	case "get_design_context":
		if nodeID, ok := params["nodeId"].(string); ok && nodeID != "" && !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}
		if depth, ok := params["depth"].(float64); ok {
			if depth < 0 {
				return "depth must be a non-negative number"
			}
		}
		if detail, ok := params["detail"].(string); ok && detail != "" {
			switch detail {
			case "minimal", "compact", "full":
			default:
				return fmt.Sprintf("detail must be minimal, compact, or full, got: %s", detail)
			}
		}
		if v, ok := params["expandInstances"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "expandInstances must be true or false"
			}
		}

	case "search_nodes":
		query, _ := params["query"].(string)
		if query == "" {
			return "query is required"
		}
		if nodeID, ok := params["nodeId"].(string); ok && nodeID != "" {
			if !ValidNodeID(nodeID) {
				return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
			}
		}
		if limit, ok := params["limit"].(float64); ok && limit <= 0 {
			return "limit must be a positive number"
		}

	case "get_reactions":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}

	case "scan_text_nodes", "scan_nodes_by_types":
		nodeID, _ := params["nodeId"].(string)
		if nodeID == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}
		if tool == "scan_nodes_by_types" {
			types, ok := params["types"].([]interface{})
			if !ok || len(types) == 0 {
				return "types must be a non-empty array"
			}
		}

	// ── Write tools ──────────────────────────────────────────────────────────

	case "create_frame":
		if msg := optionalIndex(params); msg != "" {
			return msg
		}
		if w, ok := params["width"].(float64); ok && w <= 0 {
			return "width must be positive"
		}
		if h, ok := params["height"].(float64); ok && h <= 0 {
			return "height must be positive"
		}
		if lm, ok := params["layoutMode"].(string); ok && lm != "" {
			switch lm {
			case "HORIZONTAL", "VERTICAL", "NONE":
			default:
				return fmt.Sprintf("layoutMode must be HORIZONTAL, VERTICAL, or NONE, got: %s", lm)
			}
		}
		if pid, ok := params["parentId"].(string); ok && pid != "" && !ValidNodeID(pid) {
			return fmt.Sprintf("parentId must use colon format e.g. 4029:12345, got: %s", pid)
		}
		if msg := validateCommonVisualProps(params, true); msg != "" {
			return msg
		}

	case "create_rectangle", "create_ellipse":
		if msg := optionalIndex(params); msg != "" {
			return msg
		}
		if w, ok := params["width"].(float64); ok && w <= 0 {
			return "width must be positive"
		}
		if h, ok := params["height"].(float64); ok && h <= 0 {
			return "height must be positive"
		}
		if pid, ok := params["parentId"].(string); ok && pid != "" && !ValidNodeID(pid) {
			return fmt.Sprintf("parentId must use colon format e.g. 4029:12345, got: %s", pid)
		}
		if msg := validateCommonVisualProps(params, true); msg != "" {
			return msg
		}

	case "create_text":
		if text, _ := params["text"].(string); text == "" {
			return "text is required"
		}
		if msg := optionalIndex(params); msg != "" {
			return msg
		}
		if pid, ok := params["parentId"].(string); ok && pid != "" && !ValidNodeID(pid) {
			return fmt.Sprintf("parentId must use colon format e.g. 4029:12345, got: %s", pid)
		}
		if msg := validateCommonVisualProps(params, true); msg != "" {
			return msg
		}

	case "set_text":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}
		if _, ok := params["text"].(string); !ok {
			return "text is required"
		}

	case "set_fills":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}
		if color, _ := params["color"].(string); color == "" {
			return "color is required (hex string e.g. #FF5733)"
		}

	case "set_strokes":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}
		if color, _ := params["color"].(string); color == "" {
			return "color is required (hex string e.g. #FF5733)"
		}

	case "move_nodes":
		if len(nodeIDs) == 0 {
			return "nodeIds is required"
		}
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}
		_, hasX := params["x"]
		_, hasY := params["y"]
		if !hasX && !hasY {
			return "at least one of x or y is required"
		}

	case "resize_nodes":
		if len(nodeIDs) == 0 {
			return "nodeIds is required"
		}
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}
		_, hasW := params["width"]
		_, hasH := params["height"]
		if !hasW && !hasH {
			return "at least one of width or height is required"
		}

	case "delete_nodes":
		if len(nodeIDs) == 0 {
			return "nodeIds is required and must not be empty"
		}
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}

	case "rename_node":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}
		if name, _ := params["name"].(string); name == "" {
			return "name is required"
		}

	case "clone_node":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if msg := optionalIndex(params); msg != "" {
			return msg
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}
		if pid, ok := params["parentId"].(string); ok && pid != "" && !ValidNodeID(pid) {
			return fmt.Sprintf("parentId must use colon format e.g. 4029:12345, got: %s", pid)
		}

	case "import_image":
		if msg := ResolveFilePathAlias(params); msg != "" {
			return msg
		}
		if tiles, ok := params["tiles"].([]interface{}); ok {
			// An oversized image the server cut up: each tile is an image with its canvas rect.
			if len(tiles) == 0 {
				return "tiles must not be empty"
			}
			for i, raw := range tiles {
				t, ok := raw.(map[string]interface{})
				if !ok {
					return fmt.Sprintf("tiles[%d] must be an object", i)
				}
				if d, _ := t["imageData"].(string); d == "" {
					return fmt.Sprintf("tiles[%d].imageData is required", i)
				}
				for _, k := range []string{"x", "y", "width", "height"} {
					if v, ok := t[k].(float64); !ok || v < 0 {
						return fmt.Sprintf("tiles[%d].%s must be a non-negative number", i, k)
					}
				}
			}
		} else if imageData, _ := params["imageData"].(string); imageData == "" {
			return "filePath (a PNG/JPG on disk) or imageData (base64) is required"
		}
		for _, k := range []string{"locked", "replace"} {
			if v, ok := params[k]; ok {
				if _, isBool := v.(bool); !isBool {
					return fmt.Sprintf("%s must be true or false", k)
				}
			}
		}
		if msg := optionalID(params, "nodeId"); msg != "" {
			return msg
		}
		if msg := optionalIndex(params); msg != "" {
			return msg
		}
		if sm, ok := params["scaleMode"].(string); ok && sm != "" {
			switch sm {
			case "FILL", "FIT", "CROP", "TILE":
			default:
				return fmt.Sprintf("scaleMode must be FILL, FIT, CROP, or TILE, got: %s", sm)
			}
		}
		if pid, ok := params["parentId"].(string); ok && pid != "" && !ValidNodeID(pid) {
			return fmt.Sprintf("parentId must use colon format e.g. 4029:12345, got: %s", pid)
		}
	// ── Typed structure tools ───────────────────────────────────────────────

	case "create_tree":
		tree, ok := params["tree"].(map[string]interface{})
		if !ok {
			return `tree or treePath is required: tree is one root node object like {"type": "autoLayout", "layoutMode": "VERTICAL", "children": [...]}, treePath a .json file holding one`
		}
		if t, _ := tree["type"].(string); t == "" {
			return "tree.type is required (autoLayout, frame, component, text, rectangle, ellipse, image, svg or instance)"
		}
		var images map[string]interface{}
		if raw, ok := params["images"]; ok {
			images, ok = raw.(map[string]interface{})
			if !ok {
				return "images must be an object of imageRef → base64 image"
			}
			for ref, v := range images {
				if s, _ := v.(string); s == "" {
					return fmt.Sprintf("images[%q] must be a base64 image", ref)
				}
			}
		}
		if msg := treeImageRefs(tree, "tree", images); msg != "" {
			return msg
		}
		return placementErrors(params)

	case "update_node":
		if msg := idsRequired(nodeIDs, "nodeId (or nodeIds)"); msg != "" {
			return msg
		}
		if len(params) == 0 {
			return `nothing to change: pass at least one property, e.g. "layoutMode": "VERTICAL"`
		}
		if v, ok := params["locked"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "locked must be true or false"
			}
		}
		if msg := validateCommonVisualProps(params, false); msg != "" {
			return msg
		}
		if np, ok := params["nestedProps"]; ok {
			if msg := validateNestedProps(np); msg != "" {
				return msg
			}
		}

	case "reparent_nodes":
		if msg := idsRequired(nodeIDs, "nodeIds"); msg != "" {
			return msg
		}
		if pid, _ := params["parentId"].(string); pid == "" {
			return "parentId is required: the frame (or page) to move the nodes into"
		}
		return placementErrors(params)

	case "wrap_in_auto_layout":
		if msg := idsRequired(nodeIDs, "nodeIds"); msg != "" {
			return msg
		}

	case "create_component":
		nodeID, _ := params["nodeId"].(string)
		_, hasTree := params["tree"].(map[string]interface{})
		if nodeID == "" && !hasTree {
			return "pass nodeId (a frame to turn into a component) or tree (the content of a new one)"
		}
		if nodeID != "" && hasTree {
			return "pass either nodeId or tree, not both"
		}
		if msg := optionalID(params, "nodeId"); msg != "" {
			return msg
		}
		if tp, ok := params["textProperties"]; ok {
			list, isList := tp.([]interface{})
			if str, isStr := tp.(string); (isStr && str != "all") || (!isStr && !isList) || (isList && len(toStringSlice(list)) != len(list)) {
				return `textProperties must be a list of text layer names, or "all"`
			}
		}
		if msg := validateCommonVisualProps(params, true); msg != "" {
			return msg
		}
		return placementErrors(params)

	case "create_instance":
		cid, _ := params["componentId"].(string)
		if cid == "" {
			return "componentId is required"
		}
		if !ValidNodeID(cid) {
			return fmt.Sprintf("componentId must use colon format e.g. 4029:12345, got: %s", cid)
		}
		if items, ok := params["items"]; ok {
			list, isList := items.([]interface{})
			if !isList {
				return `items must be a list of objects like {"texts": {"Title": "…"}}`
			}
			for i, it := range list {
				m, ok := it.(map[string]interface{})
				if !ok {
					return fmt.Sprintf(`items[%d] must be an object like {"texts": {"Title": "…"}}`, i)
				}
				if np, hasNP := m["nestedProps"]; hasNP {
					if msg := validateNestedProps(np); msg != "" {
						return fmt.Sprintf("items[%d].%s", i, msg)
					}
				}
			}
		}
		if np, ok := params["nestedProps"]; ok {
			if msg := validateNestedProps(np); msg != "" {
				return msg
			}
		}
		if msg := validateCommonVisualProps(params, true); msg != "" {
			return msg
		}
		return placementErrors(params)

	case "set_instance_properties":
		if msg := idsRequired(nodeIDs, "nodeId (or nodeIds)"); msg != "" {
			return msg
		}
		_, hasProps := params["props"].(map[string]interface{})
		_, hasTexts := params["texts"].(map[string]interface{})
		np, hasNested := params["nestedProps"]
		if hasNested {
			if msg := validateNestedProps(np); msg != "" {
				return msg
			}
		}
		if !hasProps && !hasTexts && !hasNested {
			return `pass props {"Property": value}, texts {"Layer name": "text"}, and/or nestedProps`
		}

	case "combine_as_variants":
		if len(nodeIDs) < 2 {
			return "componentIds needs at least two components"
		}
		if msg := idsRequired(nodeIDs, "componentIds"); msg != "" {
			return msg
		}
		if names, ok := params["variantNames"].([]interface{}); ok && len(names) != len(nodeIDs) {
			return fmt.Sprintf("variantNames has %d names for %d components — give one per component", len(names), len(nodeIDs))
		}
		if msg := optionalID(params, "parentId"); msg != "" {
			return msg
		}

	case "import_svg":
		if msg := ResolveFilePathAlias(params); msg != "" {
			return msg
		}
		if svg, _ := params["svg"].(string); !strings.Contains(svg, "<svg") {
			return "svg (markup with an <svg> element) or filePath (an .svg file) is required"
		}
		return placementErrors(params)

	case "create_page":
		if bg, ok := params["background"]; ok {
			if s, _ := bg.(string); !opaqueHexPattern.MatchString(s) {
				return "background must be an opaque hex colour like \"#1E1E1E\""
			}
		}

	case "set_current_page":
		pid, _ := params["pageId"].(string)
		name, _ := params["name"].(string)
		if pid == "" && name == "" {
			return "pageId or name is required (get_pages lists the pages)"
		}

	case "set_effects":
		if msg := idsRequired(nodeIDs, "nodeIds"); msg != "" {
			return msg
		}
		if _, ok := params["effects"].([]interface{}); !ok {
			return "effects must be a list (use [] to remove all effects)"
		}

	case "create_style":
		switch st, _ := params["styleType"].(string); strings.ToUpper(st) {
		case "PAINT", "TEXT", "EFFECT":
		default:
			return fmt.Sprintf("styleType must be PAINT, TEXT or EFFECT, got: %q", st)
		}
		if name, _ := params["name"].(string); name == "" {
			return "name is required"
		}

	case "lint_layout":
		if msg := optionalID(params, "nodeId"); msg != "" {
			return msg
		}
		if m, ok := params["maxFindings"].(float64); ok && m <= 0 {
			return "maxFindings must be a positive number"
		}
		if v, ok := params["withBoxes"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "withBoxes must be true or false"
			}
		}
		if v, ok := params["components"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "components must be true or false"
			}
		}
		if v, ok := params["design"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "design must be true or false"
			}
		}
		if v, ok := params["locale"]; ok {
			s, isStr := v.(string)
			if !isStr || !localeTagPattern.MatchString(s) {
				return `locale must be a language tag string (e.g. "ru", "en")`
			}
		}

	case "score_layout":
		id, _ := params["nodeId"].(string)
		if id == "" {
			return "nodeId is required: the root frame of the built screen"
		}
		if !ValidNodeID(id) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", id)
		}
		p, _ := params["referencePath"].(string)
		ref, _ := params["referenceNodeId"].(string)
		if (p == "") == (ref == "") {
			return "pass one of referencePath (the reference picture on disk) or referenceNodeId (the reference on the canvas)"
		}
		if msg := optionalID(params, "referenceNodeId"); msg != "" {
			return msg
		}
		if v, ok := params["maxFindings"]; ok {
			if m, isNum := v.(float64); !isNum || m <= 0 {
				return "maxFindings must be a positive number"
			}
		}
		if v, ok := params["components"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "components must be true or false"
			}
		}
	}

	return ""
}

// ValidateHTMLToTree checks the arguments of the html_to_tree tool. It is a server-side tool
// (no plugin call), so the check runs in its handler rather than in ValidateRPC.
func ValidateHTMLToTree(params map[string]interface{}) string {
	if msg := ResolveFilePathAlias(params); msg != "" {
		return msg
	}
	coerceNumericStrings(params, "width", "height", "depth")
	path, _ := params["filePath"].(string)
	if path == "" {
		return "filePath is required: an HTML file on disk (absolute, or relative to the working directory)"
	}
	if lower := strings.ToLower(path); !strings.HasSuffix(lower, ".html") && !strings.HasSuffix(lower, ".htm") {
		return fmt.Sprintf("filePath must be an .html file, got: %s", path)
	}
	for _, k := range []string{"width", "height", "depth"} {
		if v, ok := params[k]; ok {
			if f, isNum := v.(float64); !isNum || f <= 0 {
				return fmt.Sprintf("%s must be a positive number, got: %v", k, v)
			}
		}
	}
	for _, k := range []string{"frames", "excludeComponents"} {
		if v, ok := params[k]; ok {
			list, isList := v.([]interface{})
			if !isList || len(toStringSlice(list)) != len(list) {
				return fmt.Sprintf("%s must be a list of strings, got: %v", k, v)
			}
		}
	}
	if v, ok := params["assetsOnly"]; ok {
		if _, isBool := v.(bool); !isBool {
			return "assetsOnly must be true or false"
		}
	}
	if v, ok := params["placeReference"]; ok {
		if _, isBool := v.(bool); !isBool {
			return "placeReference must be true or false"
		}
	}
	if v, ok := params["components"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			return "components must be true or false"
		}
		if !b {
			if raw, hasExcl := params["excludeComponents"].([]interface{}); hasExcl && len(raw) > 0 {
				return "excludeComponents cannot be used when components is false"
			}
		}
	}
	if key, _ := params["key"].(string); key != "" {
		if v, _ := params["assetsOnly"].(bool); v {
			return "key reads the tree.json of an earlier run — drop assetsOnly"
		}
	}
	return ""
}

// ValidatePSDToTree checks the arguments of the psd_to_tree tool.
func ValidatePSDToTree(params map[string]interface{}) string {
	if msg := ResolveFilePathAlias(params); msg != "" {
		return msg
	}
	coerceNumericStrings(params, "scale", "depth")
	path, _ := params["filePath"].(string)
	if path == "" {
		return "filePath is required: a .psd or .psb file on disk (absolute, or relative to the working directory)"
	}
	lower := strings.ToLower(path)
	if !strings.HasSuffix(lower, ".psd") && !strings.HasSuffix(lower, ".psb") {
		return fmt.Sprintf("filePath must be a .psd or .psb file, got: %s", path)
	}
	for _, k := range []string{"scale", "depth"} {
		if v, ok := params[k]; ok {
			if f, isNum := v.(float64); !isNum || f <= 0 {
				return fmt.Sprintf("%s must be a positive number, got: %v", k, v)
			}
		}
	}
	if v, ok := params["artboards"]; ok {
		list, isList := v.([]interface{})
		if !isList || len(toStringSlice(list)) != len(list) {
			return fmt.Sprintf("artboards must be a list of strings, got: %v", v)
		}
	}
	for _, k := range []string{"hidden", "placeReference"} {
		if v, ok := params[k]; ok {
			if _, isBool := v.(bool); !isBool {
				return fmt.Sprintf("%s must be true or false", k)
			}
		}
	}
	return ""
}

// ValidatePPTXToTree checks the arguments of the pptx_to_tree tool.
func ValidatePPTXToTree(params map[string]interface{}) string {
	if msg := ResolveFilePathAlias(params); msg != "" {
		return msg
	}
	coerceNumericStrings(params, "scale", "depth")
	path, _ := params["filePath"].(string)
	if path == "" {
		return "filePath is required: a .pptx file on disk (absolute, or relative to the working directory)"
	}
	if !strings.HasSuffix(strings.ToLower(path), ".pptx") {
		return fmt.Sprintf("filePath must be a .pptx file, got: %s", path)
	}
	for _, k := range []string{"scale", "depth"} {
		if v, ok := params[k]; ok {
			if f, isNum := v.(float64); !isNum || f <= 0 {
				return fmt.Sprintf("%s must be a positive number, got: %v", k, v)
			}
		}
	}
	if v, ok := params["slides"]; ok {
		list, isList := v.([]interface{})
		if !isList || len(toStringSlice(list)) != len(list) {
			return fmt.Sprintf("slides must be a list of strings, got: %v", v)
		}
	}
	for _, k := range []string{"hidden", "placeReference"} {
		if v, ok := params[k]; ok {
			if _, isBool := v.(bool); !isBool {
				return fmt.Sprintf("%s must be true or false", k)
			}
		}
	}
	return ""
}

// treeImageRefs checks that every imageRef in a create_tree tree names a picture of images.
func treeImageRefs(n interface{}, path string, images map[string]interface{}) string {
	m, ok := n.(map[string]interface{})
	if !ok {
		return ""
	}
	if raw, has := m["imageRef"]; has {
		ref, _ := raw.(string)
		if _, found := images[ref]; ref == "" || !found {
			return fmt.Sprintf("%s.imageRef %s is not in images", path, summarizeValue(raw))
		}
	}
	children, _ := m["children"].([]interface{})
	for i, c := range children {
		if msg := treeImageRefs(c, fmt.Sprintf("%s.children[%d]", path, i), images); msg != "" {
			return msg
		}
	}
	return ""
}

func idsRequired(ids []string, what string) string {
	if len(ids) == 0 {
		return what + " is required"
	}
	for _, id := range ids {
		if !ValidNodeID(id) {
			return fmt.Sprintf("invalid node id: %s — must use colon format e.g. 4029:12345", id)
		}
	}
	return ""
}

func optionalID(params map[string]interface{}, key string) string {
	if v, ok := params[key].(string); ok && v != "" && !ValidNodeID(v) {
		return fmt.Sprintf("%s must use colon format e.g. 4029:12345, got: %s", key, v)
	}
	return ""
}

func optionalIndex(params map[string]interface{}) string {
	if v, ok := params["index"]; ok {
		f, isNum := v.(float64)
		if !isNum || f < 0 || f != float64(int(f)) {
			return fmt.Sprintf("index must be a whole number ≥ 0 (0 = first child), got: %v", v)
		}
	}
	return ""
}

func placementErrors(params map[string]interface{}) string {
	if msg := optionalID(params, "parentId"); msg != "" {
		return msg
	}
	return optionalIndex(params)
}

func validExportFormat(f string) bool {
	switch f {
	case "PNG", "SVG", "JPG", "PDF":
		return true
	}
	return false
}

func validateCommonVisualProps(params map[string]interface{}, creating bool) string {
	if bm, ok := params["blendMode"]; ok {
		s, isStr := bm.(string)
		if !isStr {
			return fmt.Sprintf("blendMode must be a string, got: %v", bm)
		}
		switch strings.ToUpper(s) {
		case "PASS_THROUGH", "NORMAL", "DARKEN", "MULTIPLY", "LINEAR_BURN", "COLOR_BURN",
			"LIGHTEN", "SCREEN", "LINEAR_DODGE", "COLOR_DODGE", "OVERLAY", "SOFT_LIGHT",
			"HARD_LIGHT", "DIFFERENCE", "EXCLUSION", "HUE", "SATURATION", "COLOR", "LUMINOSITY":
		default:
			return fmt.Sprintf("blendMode must be a valid Figma blend mode, got: %s", s)
		}
	}
	if im, ok := params["isMask"]; ok {
		if _, isBool := im.(bool); !isBool {
			return "isMask must be true or false"
		}
	}
	if mt, ok := params["maskType"]; ok {
		s, isStr := mt.(string)
		if !isStr {
			return fmt.Sprintf("maskType must be a string, got: %v", mt)
		}
		switch strings.ToUpper(s) {
		case "ALPHA", "VECTOR", "LUMINANCE":
		default:
			return fmt.Sprintf("maskType must be ALPHA, VECTOR, or LUMINANCE, got: %s", s)
		}
		if creating {
			if im, _ := params["isMask"].(bool); !im {
				return "maskType requires isMask: true"
			}
		}
	}
	if fv, ok := params["fillVariable"]; ok {
		s, isStr := fv.(string)
		if !isStr || s == "" {
			return "fillVariable must be a variable name or id"
		}
		for _, other := range []string{"fillColor", "fills", "fillStyle"} {
			if _, conflict := params[other]; conflict {
				return fmt.Sprintf("fillVariable cannot be combined with %s", other)
			}
		}
	}
	if sv, ok := params["strokeVariable"]; ok {
		s, isStr := sv.(string)
		if !isStr || s == "" {
			return "strokeVariable must be a variable name or id"
		}
		for _, other := range []string{"strokeColor", "strokes", "strokeStyle"} {
			if _, conflict := params[other]; conflict {
				return fmt.Sprintf("strokeVariable cannot be combined with %s", other)
			}
		}
	}
	if vm, ok := params["variableModes"]; ok {
		m, isMap := vm.(map[string]interface{})
		if !isMap {
			return `variableModes must be an object {"Collection": "Mode"}`
		}
		for col, rawMode := range m {
			if s, isStr := rawMode.(string); !isStr || s == "" {
				return fmt.Sprintf("variableModes[%q] must be a mode name or id", col)
			}
		}
	}
	return ""
}

func validateNestedProps(v interface{}) string {
	m, ok := v.(map[string]interface{})
	if !ok {
		return `nestedProps must be an object {"Nested instance name": {"props": ..., "texts": ...}}`
	}
	for k, rawSpec := range m {
		spec, ok := rawSpec.(map[string]interface{})
		if !ok {
			return fmt.Sprintf("nestedProps[%q] must be an object {props?, texts?}", k)
		}
		if p, hasP := spec["props"]; hasP {
			if _, ok := p.(map[string]interface{}); !ok {
				return fmt.Sprintf("nestedProps[%q].props must be an object", k)
			}
		}
		if t, hasT := spec["texts"]; hasT {
			if _, ok := t.(map[string]interface{}); !ok {
				return fmt.Sprintf("nestedProps[%q].texts must be an object", k)
			}
		}
	}
	return ""
}
