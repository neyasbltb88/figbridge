package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

var execLogger = log.New(os.Stderr, "[use_figma] ", 0)

const (
	execDefaultTimeout = 120 * time.Second
	// Same request limit as Figma's own use_figma.
	maxExecRequestBytes = 100 * 1024
	// Bounds on what one call may send back to the model.
	maxExecResultBytes = maxToolResultBytes
	maxExecImageBytes  = 8 * 1024 * 1024
)

const useFigmaDescription = `Run JavaScript against the Figma Plugin API in the file open in Figma — the same contract as Figma's own use_figma, so scripts written for Figma's figma-use skill run unchanged.

Contract:
- Plain JS with top-level await and return; it is wrapped in an async function. No IIFE, no figma.closePlugin(), no figma.showUI / figma.ui (the plugin window carries the server connection).
- await every async call. Under dynamic page loading use the *Async APIs (getNodeByIdAsync, getMainComponentAsync, getLocalPaintStylesAsync, setCurrentPageAsync…).
- return a JSON-serializable value and include the ids of everything you created or changed; nodes in the result become {id, name, type}. console.log output comes back as "console".
- Colors are 0–1 ({r, g, b}); node.set and $fig also take hex strings. Load fonts before editing text with the raw API.
- Each call is independent: pass ids between calls as string literals. The script runs on the page the user is on (not reset to the first page); switch with await figma.setCurrentPageAsync(page). One call is one undo step.

Extensions over the public Plugin API (as in Figma's runtime): figma.createAutoLayout(direction?, props?); node.set(props) — layoutMode first, width/height via resize; node.query(selector) / node.matches(selector) with CSS-like selectors (TYPE, [attr=v], [a.b.*=v], *= ^= $=, > + ~, :not/:is/:nth-child, #id) returning a QueryResult (first, last, map, filter, values, set, query, for…of); node.tree({maxDepth, maxChildren, fields}); await node.screenshot({scale, contentsOnly}) and figma.io.write(name, data) — images come back in this response; node.placeholder; page.findPlacement({width, height}); and the $fig plan builder ($fig.autoLayout/frame/text/rectangle/component/instance/variants/svg…, $fig.query/get/set, styles, variables) that loads fonts, orders properties and builds everything at the end of the script or on await $fig.done(), returning {created, updated, deleted}.

Differences from Figma's own: only ids of nodes, styles and variables in this file — no library keys; images in the file can be imported with import_image.

On error the result carries safeToRetryWithoutCanvasRead: true — nothing was changed, fix the script and run it again; false — the script may have changed the document before failing, read the canvas before retrying.`

// useFigmaSkillsHint ends the use_figma description only when the server serves the skills.
const useFigmaSkillsHint = ` Before the first call that changes the file, read the figma-plugin-api skill (resource skill://figma-plugin-api/SKILL.md): the $fig builder, ordering rules and common mistakes. For layouts, the typed tools (create_tree) come first — see the figma-layout skill; changing an existing screen follows the figma-edit skill.`

// RegisterOptions tunes which tools RegisterTools exposes.
type RegisterOptions struct {
	// NoExec leaves use_figma out (the --no-exec flag / FIGMA_MCP_NO_EXEC=1).
	NoExec bool
	// WithSkills means the skills are served; tool descriptions may then point at them.
	WithSkills bool
	// Tools is the tool profile: ToolsCore (also "") or ToolsAll (the --tools flag /
	// FIGMA_MCP_TOOLS).
	Tools string
}

func useFigmaDescriptionFor(withSkills bool) string {
	if withSkills {
		return useFigmaDescription + useFigmaSkillsHint
	}
	return useFigmaDescription
}

func registerExecTools(s *server.MCPServer, node *Node, withSkills bool) {
	s.AddTool(mcp.NewTool("use_figma",
		mcp.WithDescription(useFigmaDescriptionFor(withSkills)),
		mcp.WithString("code",
			mcp.Required(),
			mcp.Description("JavaScript to run: top-level await and return allowed"),
		),
		mcp.WithString("description",
			mcp.Description("One line on what the script does (logged)"),
		),
		mcp.WithString("skillNames",
			mcp.Description("Comma-separated names of the skills consulted (logged only)"),
		),
		mcp.WithString("fileKey",
			mcp.Description("Ignored: the script runs in the file open in Figma"),
		),
		mcp.WithString("sessionId",
			mcp.Description("Ignored"),
		),
		mcp.WithNumber("timeoutMs",
			mcp.Description("Timeout in milliseconds (default 120000, max 600000)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return executeUseFigma(ctx, node, req.GetArguments())
	})
}

func executeUseFigma(ctx context.Context, node *Node, args map[string]interface{}) (*mcp.CallToolResult, error) {
	if raw, err := json.Marshal(args); err == nil && len(raw) > maxExecRequestBytes {
		return mcp.NewToolResultError(fmt.Sprintf(
			"use_figma request is %d KiB, over the 100 KiB limit: split the work into several calls, and never inline base64 images (use import_image)",
			len(raw)/1024)), nil
	}
	code, _ := args["code"].(string)
	if strings.TrimSpace(code) == "" {
		return mcp.NewToolResultError("code is required"), nil
	}
	if skills, _ := args["skillNames"].(string); skills != "" {
		execLogger.Printf("skills: %s", skills)
	}
	if desc, _ := args["description"].(string); desc != "" {
		execLogger.Printf("description: %s", desc)
	}
	timeout := execDefaultTimeout
	if ms, ok := args["timeoutMs"].(float64); ok && ms > 0 {
		timeout = min(time.Duration(ms)*time.Millisecond, MaxRequestTimeout)
	}

	resp, err := node.SendWithTimeout(ctx, "use_figma", nil, map[string]interface{}{"code": code}, timeout)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if resp.Error != "" {
		return mcp.NewToolResultError(resp.Error), nil
	}
	var out execOutput
	b, err := json.Marshal(resp.Data)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("unexpected plugin response: %v", err)), nil
	}
	return renderExecOutput(out), nil
}

// execOutput is what the plugin's exec runtime returns.
type execOutput struct {
	OK       bool            `json:"ok"`
	Result   json.RawMessage `json:"result,omitempty"`
	Error    string          `json:"error,omitempty"`
	Safe     *bool           `json:"safeToRetryWithoutCanvasRead,omitempty"`
	Files    []execFile      `json:"files"`
	Logs     []string        `json:"logs"`
	Warnings []string        `json:"warnings"`
}

type execFile struct {
	Name     string `json:"name"`
	MIMEType string `json:"mimeType"`
	Base64   string `json:"base64,omitempty"`
	Text     string `json:"text,omitempty"`
}

func renderExecOutput(out execOutput) *mcp.CallToolResult {
	var content []mcp.Content
	if out.OK {
		result := "null"
		if len(out.Result) > 0 {
			result = string(out.Result)
		}
		if len(result) > maxExecResultBytes {
			return mcp.NewToolResultError(fmt.Sprintf(
				"The script ran (its changes are applied), but its return value is %d KiB, over the %d KiB limit. "+
					"Return a narrower selection: ids and names, fewer fields, fewer nodes.",
				len(result)/1024, maxExecResultBytes/1024))
		}
		content = append(content, mcp.NewTextContent(result))
	} else {
		errBody := map[string]interface{}{"error": out.Error}
		if out.Safe != nil {
			errBody["safeToRetryWithoutCanvasRead"] = *out.Safe
		}
		b, _ := json.Marshal(errBody)
		content = append(content, mcp.NewTextContent(string(b)))
	}
	if len(out.Warnings) > 0 {
		content = append(content, mcp.NewTextContent("Warnings:\n- "+strings.Join(out.Warnings, "\n- ")))
	}
	if len(out.Logs) > 0 {
		content = append(content, mcp.NewTextContent("console:\n"+strings.Join(out.Logs, "\n")))
	}
	content = append(content, renderFiles(out.Files)...)
	return &mcp.CallToolResult{Content: content, IsError: !out.OK}
}

// renderFiles turns figma.io.write / screenshot() output into MCP content: images inline with a
// caption, text as text, anything else as an embedded resource.
func renderFiles(files []execFile) []mcp.Content {
	var content []mcp.Content
	budget := maxExecImageBytes
	var skipped []string
	for _, f := range files {
		switch {
		case f.Text != "" || (f.Base64 == "" && strings.HasPrefix(f.MIMEType, "text/")):
			content = append(content, mcp.NewTextContent(fmt.Sprintf("%s:\n%s", f.Name, f.Text)))
		case len(f.Base64) > budget:
			skipped = append(skipped, f.Name)
		case strings.HasPrefix(f.MIMEType, "image/") && f.MIMEType != "image/svg+xml":
			budget -= len(f.Base64)
			content = append(content, mcp.NewTextContent(f.Name), mcp.NewImageContent(f.Base64, f.MIMEType))
		default:
			budget -= len(f.Base64)
			content = append(content, mcp.NewEmbeddedResource(mcp.BlobResourceContents{
				URI:      "figma-io:///" + f.Name,
				MIMEType: f.MIMEType,
				Blob:     f.Base64,
			}))
		}
	}
	if len(skipped) > 0 {
		content = append(content, mcp.NewTextContent(fmt.Sprintf(
			"Not included (over the %d MiB image budget of one call): %s. Take fewer or smaller screenshots.",
			maxExecImageBytes/(1024*1024), strings.Join(skipped, ", "))))
	}
	return content
}
