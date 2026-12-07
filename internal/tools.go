package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/neyasbltb88/figbridge/internal/prompts"
)

// Tool profiles (--tools / FIGMA_MCP_TOOLS): core, the default, leaves out the narrow tools whose
// work create_tree and update_node do, so the model has fewer tools to choose from; all adds them.
const (
	ToolsAll  = "all"
	ToolsCore = "core"
)

// coreHiddenTools are the tools only the all profile offers.
var coreHiddenTools = []string{
	"create_frame", "create_rectangle", "create_ellipse", "create_text",
	"set_text", "set_fills", "set_strokes", "move_nodes", "resize_nodes", "rename_node",
}

// ParseToolsProfile reads a --tools / FIGMA_MCP_TOOLS value; empty means core.
func ParseToolsProfile(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", ToolsCore:
		return ToolsCore, nil
	case ToolsAll:
		return ToolsAll, nil
	}
	return "", fmt.Errorf("unknown tool profile %q: use core (the default) or all (core plus %s)", v, strings.Join(coreHiddenTools, ", "))
}

// RegisterTools registers all MCP tools on the server.
func RegisterTools(s *server.MCPServer, node *Node, opts RegisterOptions) {
	registerReadTools(s, node)
	registerWriteTools(s, node, opts.Tools != ToolsAll)
	registerLintTools(s, node)
	registerImageTools(s)
	registerScoreTools(s, node)
	registerHTMLTools(s, node)
	registerPSDTools(s, node)
	registerPPTXTools(s, node)
	if !opts.NoExec {
		registerExecTools(s, node, opts.WithSkills)
	}
}

// RegisterPrompts registers MCP prompts on the server and, withSkills, the skills (as prompts
// and resources).
func RegisterPrompts(s *server.MCPServer, withSkills bool) error {
	prompts.RegisterAll(s)
	if !withSkills {
		return nil
	}
	return RegisterSkills(s)
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// makeHandler creates a simple tool handler with no parameters.
func makeHandler(node *Node, command string, nodeIDs []string, params map[string]interface{}) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		resp, err := node.Send(ctx, command, nodeIDs, params)
		return renderResponse(resp, err)
	}
}

// maxToolResultBytes bounds a tool's JSON answer, the same bound as use_figma's return value.
const maxToolResultBytes = 256 * 1024

// renderResponse converts a BridgeResponse into an MCP tool result. An answer over
// maxToolResultBytes is replaced by an error naming its size and the narrower reads.
func renderResponse(resp BridgeResponse, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if resp.Error != "" {
		return mcp.NewToolResultError(resp.Error), nil
	}
	text, err := json.Marshal(resp.Data)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response: %v", err)), nil
	}
	if len(text) > maxToolResultBytes {
		return mcp.NewToolResultError(fmt.Sprintf(
			"The answer is %s, over the %d KiB limit, and is not returned (a change the call made is applied). "+
				"Narrow the read: get_metadata or get_design_context with nodeId and depth, search_nodes with limit, scan_* on a subtree.",
			formatSize(len(text)), maxToolResultBytes/1024)), nil
	}
	return mcp.NewToolResultText(string(text)), nil
}

// toStringSlice converts []interface{} to []string.
func toStringSlice(raw []interface{}) []string {
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ── save_screenshots ─────────────────────────────────────────────────────────

type saveItem struct {
	NodeID     string  `json:"nodeId"`
	OutputPath string  `json:"outputPath"`
	Format     string  `json:"format,omitempty"`
	Scale      float64 `json:"scale,omitempty"`
}

type saveResult struct {
	Index        int     `json:"index"`
	NodeID       string  `json:"nodeId"`
	NodeName     string  `json:"nodeName,omitempty"`
	OutputPath   string  `json:"outputPath"`
	Format       string  `json:"format,omitempty"`
	Width        float64 `json:"width,omitempty"`
	Height       float64 `json:"height,omitempty"`
	BytesWritten int     `json:"bytesWritten,omitempty"`
	Success      bool    `json:"success"`
	Error        string  `json:"error,omitempty"`
}

func executeSaveScreenshots(ctx context.Context, node *Node, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()
	rawItems, _ := args["items"].([]interface{})
	for _, raw := range rawItems {
		if m, ok := raw.(map[string]interface{}); ok {
			if id, ok := m["nodeId"].(string); ok {
				m["nodeId"] = NormalizeNodeID(id)
			}
		}
	}
	if msg := ValidateRPC("save_screenshots", nil, args); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	defaultFormat, _ := args["format"].(string)
	defaultScale, _ := args["scale"].(float64)
	overwrite, _ := args["overwrite"].(bool)

	workDir, err := os.Getwd()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("getwd: %v", err)), nil
	}

	results := make([]saveResult, 0, len(rawItems))
	succeeded, failed := 0, 0

	for i, rawItem := range rawItems {
		item, err := parseSaveItem(rawItem)
		if err != nil {
			results = append(results, saveResult{Index: i, Error: err.Error()})
			failed++
			continue
		}

		r := saveScreenshotItem(ctx, node, item, i, workDir, defaultFormat, defaultScale, overwrite)
		results = append(results, r)
		if r.Success {
			succeeded++
		} else {
			failed++
		}
	}

	out, err := json.Marshal(map[string]interface{}{
		"total":     len(results),
		"succeeded": succeeded,
		"failed":    failed,
		"hasErrors": failed > 0,
		"results":   results,
	})
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal results: %v", err)), nil
	}
	return mcp.NewToolResultText(string(out)), nil
}

func saveScreenshotItem(ctx context.Context, node *Node, item saveItem, index int, workDir, defaultFormat string, defaultScale float64, overwrite bool) saveResult {
	resolvedPath, err := resolveOutputPath(item.OutputPath, workDir)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: item.OutputPath, Error: err.Error()}
	}

	format := coalesce(item.Format, defaultFormat)
	inferredFormat := inferFormat(resolvedPath)
	if format == "" {
		format = inferredFormat
	}
	if format == "" {
		format = "PNG"
	}
	if inferredFormat != "" && format != inferredFormat {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath,
			Error: fmt.Sprintf("format %s conflicts with file extension %s", format, inferredFormat)}
	}
	if overwrite {
		if err := checkOverwriteTarget(resolvedPath); err != nil {
			return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: err.Error()}
		}
	}

	scale := item.Scale
	if scale <= 0 {
		scale = defaultScale
	}

	params := map[string]interface{}{"format": format}
	if scale > 0 {
		params["scale"] = scale
	}

	resp, err := node.Send(ctx, "get_screenshot", []string{item.NodeID}, params)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: err.Error()}
	}
	if resp.Error != "" {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: resp.Error}
	}

	export, err := extractScreenshotExport(resp.Data)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: err.Error()}
	}

	bytes, err := writeBase64(export.Base64, resolvedPath, overwrite)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, errOutputExists) && inferredFormat != "" {
			msg += " (pass overwrite: true to replace it)"
		}
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: msg}
	}

	return saveResult{
		Index:        index,
		NodeID:       export.NodeID,
		NodeName:     export.NodeName,
		OutputPath:   resolvedPath,
		Format:       format,
		Width:        export.Width,
		Height:       export.Height,
		BytesWritten: bytes,
		Success:      true,
	}
}

type screenshotExport struct {
	NodeID   string  `json:"nodeId"`
	NodeName string  `json:"nodeName"`
	Format   string  `json:"format"`
	Base64   string  `json:"base64"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	// Scale is the export scale used; ScaledDown — lowered from the one asked to fit the size cap.
	Scale      float64 `json:"scale,omitempty"`
	ScaledDown bool    `json:"scaledDown,omitempty"`
}

func extractScreenshotExports(data interface{}) ([]screenshotExport, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Exports []screenshotExport `json:"exports"`
	}
	if err := json.Unmarshal(b, &wrapper); err != nil {
		return nil, err
	}
	if len(wrapper.Exports) == 0 {
		return nil, errors.New("no screenshot export returned by plugin")
	}
	return wrapper.Exports, nil
}

func extractScreenshotExport(data interface{}) (screenshotExport, error) {
	exports, err := extractScreenshotExports(data)
	if err != nil {
		return screenshotExport{}, err
	}
	return exports[0], nil
}

// screenshotCaption names an export the way Figma's own tools do: "Name (WxH at x,y)".
func screenshotCaption(e screenshotExport) string {
	return fmt.Sprintf("%s (%.0fx%.0f at %.0f,%.0f)", e.NodeName, e.Width, e.Height, e.X, e.Y)
}

// renderScreenshots returns get_screenshot exports as MCP content: PNG/JPG as images,
// SVG as markup, PDF as an embedded resource, each preceded by its caption.
func renderScreenshots(resp BridgeResponse, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if resp.Error != "" {
		return mcp.NewToolResultError(resp.Error), nil
	}
	exports, err := extractScreenshotExports(resp.Data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var content []mcp.Content
	for _, e := range exports {
		caption := fmt.Sprintf("%s — node %s, %s", screenshotCaption(e), e.NodeID, e.Format)
		if e.ScaledDown {
			caption += fmt.Sprintf(", scale lowered to %.2f to keep the long side within %d px", e.Scale, screenshotMaxSide)
		}
		switch e.Format {
		case "SVG":
			svg, err := base64.StdEncoding.DecodeString(e.Base64)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("decode SVG export: %v", err)), nil
			}
			content = append(content, mcp.NewTextContent(caption+"\n"+string(svg)))
		case "PDF":
			content = append(content, mcp.NewTextContent(caption), mcp.NewEmbeddedResource(mcp.BlobResourceContents{
				URI:      "figma-export:///" + e.NodeID + ".pdf",
				MIMEType: "application/pdf",
				Blob:     e.Base64,
			}))
		case "JPG":
			content = append(content, mcp.NewTextContent(caption), mcp.NewImageContent(e.Base64, "image/jpeg"))
		default:
			content = append(content, mcp.NewTextContent(caption), mcp.NewImageContent(e.Base64, "image/png"))
		}
	}
	return &mcp.CallToolResult{Content: content}, nil
}

// withNativeParams adds the parameters Figma's own MCP tools take; they are accepted and
// ignored, so calls written for that server work here unchanged.
func withNativeParams(opts ...mcp.ToolOption) []mcp.ToolOption {
	return append(opts,
		mcp.WithString("fileKey", mcp.Description("Ignored: the file open in Figma is used")),
		mcp.WithString("clientFrameworks", mcp.Description("Ignored")),
		mcp.WithString("clientLanguages", mcp.Description("Ignored")),
	)
}

// errOutputExists is writeBase64's error for a path that already holds a file.
var errOutputExists = errors.New("file already exists at outputPath")

// checkOverwriteTarget lets overwrite replace only an existing regular image file: a new path
// passes; a symlink, a folder or a file of another kind is refused.
func checkOverwriteTarget(path string) error {
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || inferFormat(path) == "" {
		return fmt.Errorf("overwrite replaces only an existing image file (.png, .jpg, .jpeg, .svg, .pdf), not %s", path)
	}
	return nil
}

// writeBase64 writes decoded base64 to outputPath; an existing file is errOutputExists unless overwrite.
func writeBase64(b64, outputPath string, overwrite bool) (int, error) {
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return 0, fmt.Errorf("base64 decode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return 0, fmt.Errorf("mkdir: %w", err)
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if overwrite {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(outputPath, flags, 0644)
	if err != nil {
		if os.IsExist(err) {
			return 0, fmt.Errorf("%w: %s", errOutputExists, outputPath)
		}
		return 0, err
	}
	defer f.Close()
	n, err := f.Write(data)
	return n, err
}

func resolveOutputPath(outputPath, workDir string) (string, error) {
	// An absolute path is fine inside the working directory; on Windows it must also be on the
	// same drive, or filepath.Rel could let it escape the check.
	var resolved string
	if filepath.IsAbs(outputPath) {
		resolved = filepath.Clean(outputPath)
		if !strings.EqualFold(filepath.VolumeName(resolved), filepath.VolumeName(workDir)) {
			return "", fmt.Errorf("outputPath must be inside the working directory: %s", workDir)
		}
	} else {
		resolved = filepath.Join(workDir, outputPath)
	}
	rel, err := filepath.Rel(workDir, resolved)
	if err != nil {
		return "", fmt.Errorf("outputPath must be inside the working directory: %s", workDir)
	}

	// Convert to forward slashes before prefix check so Windows paths like
	// "C:\.." don't bypass the ".." detection.
	if strings.HasPrefix(filepath.ToSlash(rel), "..") {
		return "", fmt.Errorf("outputPath must be inside the working directory: %s", workDir)
	}

	return resolved, nil
}

func inferFormat(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "PNG"
	case ".svg":
		return "SVG"
	case ".jpg", ".jpeg":
		return "JPG"
	case ".pdf":
		return "PDF"
	}
	return ""
}

func parseSaveItem(raw interface{}) (saveItem, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return saveItem{}, err
	}
	var item saveItem
	if err := json.Unmarshal(b, &item); err != nil {
		return saveItem{}, err
	}
	return item, nil
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
