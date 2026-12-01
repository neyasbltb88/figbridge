package internal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strconv"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/vkhanhqui/figma-mcp-go/internal/compare"
)

// score_layout puts one number on a layout: structure (lint_layout) and similarity to the
// reference picture (internal/compare), with the differences to fix and the nodes they are in.

const scoreLayoutDescription = `Score a built screen against its reference picture — a file (referencePath) or the reference placed on the canvas (referenceNodeId): one number 0–100 and the list of what to fix. Read-only.

total = structure + 0.3 × similarity:
- structure (0–70): lint_layout's score (rubric part A, max 66) × 70 / 66;
- similarity (0–100): the average of B1 presence (the reference's sections and elements are there, nothing extra), B2 geometry (root size within ±2 %, sections and elements within ±8 px of their places), B3 colour and type (section backgrounds, line heights ≈ font sizes, baseline pitch, ink colours), B4 visual (SSIM inside each pair of sections, aligned so one moved block does not spoil everything below).

The root is rendered at the reference's width (scale = reference width ÷ root width); a reference exactly 2× or 3× wider than the root counts as a Retina picture of a root that size and is scaled down to 1× (regions and sizes in findings are then in the root's units, half or a third of the picture's pixels). A font substitute (Inter or Arimo for Arial) is not a fault while line heights and pitch agree.

findings — differences above the rubric's thresholds, the costliest first: code, part, nodeId/nodeName (the deepest node covering the place; for something missing, the node where it should be), region [x, y, width, height] in reference pixels, expected, actual, why, fix, cost (points of similarity). structuralFindings and lintFindings come from lint_layout.

Fix findings, not pixels: change what a finding names (a missing element, a gap, a font size, a colour) and score again; do not nudge layers to chase the number.`

// sender is the part of Node score_layout needs; tests pass prepared plugin answers.
type sender interface {
	Send(ctx context.Context, tool string, nodeIDs []string, params map[string]interface{}) (BridgeResponse, error)
}

type lintAnswer struct {
	NodeID string `json:"nodeId"`
	Name   string `json:"name"`
	Score  struct {
		Total float64            `json:"total"`
		Max   float64            `json:"max"`
		Parts map[string]float64 `json:"parts"`
	} `json:"score"`
	StructuralFindings int               `json:"structuralFindings"`
	Findings           []json.RawMessage `json:"findings"`
	Boxes              []compare.Box     `json:"boxes"`
}

type scoreReport struct {
	Score struct {
		Total      float64            `json:"total"`
		Structure  float64            `json:"structure"`
		Similarity float64            `json:"similarity"`
		Parts      map[string]float64 `json:"parts"`
		Note       string             `json:"note"`
	} `json:"score"`
	Root               map[string]interface{} `json:"root"`
	Reference          map[string]interface{} `json:"reference"`
	StructuralFindings int                    `json:"structuralFindings"`
	Findings           []compare.Finding      `json:"findings"`
	FindingsOmitted    int                    `json:"findingsOmitted,omitempty"`
	LintFindings       []json.RawMessage      `json:"lintFindings"`
	Stats              compare.Stats          `json:"stats"`
}

// scoreLayout runs lint_layout with boxes, renders the root at the reference's width and compares.
// It returns the report and the rendered PNG.
func scoreLayout(ctx context.Context, node sender, args map[string]interface{}) (*scoreReport, []byte, error) {
	normalizeIDs(nil, args)
	if msg := ValidateRPC("score_layout", nil, args); msg != "" {
		return nil, nil, fmt.Errorf("%s", msg)
	}
	nodeID := args["nodeId"].(string)
	refPath, _ := args["referencePath"].(string)
	refNode, _ := args["referenceNodeId"].(string)
	maxFindings := 30
	if m, ok := args["maxFindings"].(float64); ok {
		maxFindings = int(m)
	}
	var ref image.Image
	refInfo := map[string]interface{}{}
	if refPath != "" {
		refBytes, err := readAsset(refPath)
		if err != nil {
			return nil, nil, fmt.Errorf("referencePath: %v", err)
		}
		if ref, _, err = image.Decode(bytes.NewReader(refBytes)); err != nil {
			return nil, nil, fmt.Errorf("%s: not a PNG/JPG image: %v", refPath, err)
		}
		refInfo["path"] = refPath
	} else {
		// The reference placed on the canvas, at its own size.
		_, img, err := render(ctx, node, refNode, 1)
		if err != nil {
			return nil, nil, fmt.Errorf("referenceNodeId: %v", err)
		}
		ref = img
		refInfo["nodeId"] = refNode
	}
	refInfo["width"], refInfo["height"] = ref.Bounds().Dx(), ref.Bounds().Dy()

	lintParams := map[string]interface{}{"nodeId": nodeID, "maxFindings": float64(maxFindings), "withBoxes": true}
	if v, ok := args["components"].(bool); ok {
		lintParams["components"] = v
	}
	resp, err := node.Send(ctx, "lint_layout", nil, lintParams)
	if err == nil && resp.Error != "" {
		err = fmt.Errorf("%s", resp.Error)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("lint_layout: %v", err)
	}
	var lint lintAnswer
	if b, err := json.Marshal(resp.Data); err != nil || json.Unmarshal(b, &lint) != nil {
		return nil, nil, fmt.Errorf("lint_layout: unexpected answer")
	}
	if len(lint.Boxes) == 0 || lint.Boxes[0].Width <= 0 {
		return nil, nil, fmt.Errorf("lint_layout returned no boxes — the Figma plugin is older than this server: rebuild and restart it")
	}
	root := lint.Boxes[0]
	scale := float64(ref.Bounds().Dx()) / compare.Density(ref.Bounds().Dx(), root.Width) / root.Width

	png, res, err := render(ctx, node, nodeID, scale)
	if err != nil {
		return nil, nil, err
	}

	cmp, err := compare.Compare(compare.Input{Reference: ref, Result: res, RootWidth: root.Width, RootHeight: root.Height, Boxes: lint.Boxes, MaxFindings: maxFindings})
	if err != nil {
		return nil, nil, err
	}

	r := &scoreReport{StructuralFindings: lint.StructuralFindings, Findings: cmp.Findings, FindingsOmitted: cmp.Omitted, LintFindings: lint.Findings, Stats: cmp.Stats}
	if r.LintFindings == nil {
		r.LintFindings = []json.RawMessage{}
	}
	maxA := lint.Score.Max
	if maxA <= 0 {
		maxA = 66
	}
	r.Score.Structure = round1(70 * lint.Score.Total / maxA)
	r.Score.Similarity = cmp.Similarity
	r.Score.Total = round1(r.Score.Structure + 0.3*cmp.Similarity)
	r.Score.Parts = map[string]float64{"A": lint.Score.Total, "B1": cmp.Parts.B1, "B2": cmp.Parts.B2, "B3": cmp.Parts.B3, "B4": cmp.Parts.B4}
	r.Score.Note = fmt.Sprintf("total = 70 × A ÷ %.0f + 30 × similarity ÷ 100; A — lint_layout (rubric part A without A10), similarity — the average of B1–B4", maxA)
	r.Root = map[string]interface{}{"nodeId": lint.NodeID, "name": lint.Name, "width": root.Width, "height": root.Height, "renderScale": round1(scale*1000) / 1000}
	r.Reference = refInfo
	return r, png, nil
}

// render exports a node as PNG at scale through get_screenshot.
func render(ctx context.Context, node sender, id string, scale float64) ([]byte, image.Image, error) {
	resp, err := node.Send(ctx, "get_screenshot", []string{id}, map[string]interface{}{"format": "PNG", "scale": scale})
	if err == nil && resp.Error != "" {
		err = fmt.Errorf("%s", resp.Error)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get_screenshot: %v", err)
	}
	shot, err := extractScreenshotExport(resp.Data)
	if err != nil {
		return nil, nil, fmt.Errorf("get_screenshot: %v", err)
	}
	png, err := base64.StdEncoding.DecodeString(shot.Base64)
	if err != nil {
		return nil, nil, fmt.Errorf("get_screenshot: %v", err)
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return nil, nil, fmt.Errorf("get_screenshot: %v", err)
	}
	return png, img, nil
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func registerScoreTools(s *server.MCPServer, node *Node) {
	s.AddTool(mcp.NewTool("score_layout",
		mcp.WithDescription(scoreLayoutDescription),
		mcp.WithString("nodeId", mcp.Required(), mcp.Description("Root frame of the built screen")),
		mcp.WithString("referencePath", mcp.Description("The reference picture (PNG/JPG on disk; absolute, or relative to the server's working directory). This or referenceNodeId")),
		mcp.WithString("referenceNodeId", mcp.Description("The reference placed on the canvas (an image node or a frame), rendered at its own size. This or referencePath")),
		mcp.WithNumber("maxFindings", mcp.Description("Most findings to return, of the comparison and of lint_layout each (default 30); the costliest first")),
		mcp.WithBoolean("components", mcp.Description("Check componentization rules A6/A7 in lint_layout (default true; pass false when the layout was built without components)")),
		mcp.WithReadOnlyHintAnnotation(true),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		r, _, err := scoreLayout(ctx, node, req.GetArguments())
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		b, _ := json.Marshal(r)
		return mcp.NewToolResultText(string(b)), nil
	})
}

// ScoreLayout is score_layout for the command line (figma-mcp-go score): the report as JSON and the
// root rendered at the reference's width as PNG.
func ScoreLayout(ctx context.Context, node *Node, nodeID, referencePath string) ([]byte, []byte, error) {
	r, png, err := scoreLayout(ctx, node, map[string]interface{}{"nodeId": nodeID, "referencePath": referencePath})
	if err != nil {
		return nil, nil, err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	return b, png, err
}

// resolvePage finds a page by name, or — when page is empty — returns Figma's current page.
func resolvePage(ctx context.Context, node sender, page string) (string, string, error) {
	if page == "" {
		resp, err := node.Send(ctx, "get_metadata", nil, map[string]interface{}{})
		if err == nil && resp.Error != "" {
			err = fmt.Errorf("%s", resp.Error)
		}
		if err != nil {
			return "", "", fmt.Errorf("get_metadata: %v", err)
		}
		m, _ := resp.Data.(map[string]interface{})
		id, _ := m["currentPageId"].(string)
		name, _ := m["currentPageName"].(string)
		if id == "" {
			return "", "", fmt.Errorf("get_metadata returned no currentPageId")
		}
		return id, name, nil
	}
	resp, err := node.Send(ctx, "get_pages", nil, map[string]interface{}{})
	if err == nil && resp.Error != "" {
		err = fmt.Errorf("%s", resp.Error)
	}
	if err != nil {
		return "", "", fmt.Errorf("get_pages: %v", err)
	}
	var pages struct {
		Pages []struct{ ID, Name string } `json:"pages"`
	}
	b, _ := json.Marshal(resp.Data)
	json.Unmarshal(b, &pages)
	pageID := ""
	var names []string
	for _, p := range pages.Pages {
		names = append(names, p.Name)
		if p.Name == page {
			pageID = p.ID
		}
	}
	if pageID == "" {
		return "", "", fmt.Errorf("no page named %q; the pages: %q", page, names)
	}
	return pageID, page, nil
}

// RootOfPage finds the screen to score on a page by its name: the largest top-level frame other
// than "Components".
func RootOfPage(ctx context.Context, node sender, page string) (string, error) {
	pageID, _, err := resolvePage(ctx, node, page)
	if err != nil {
		return "", err
	}
	resp, err := node.Send(ctx, "get_metadata", nil, map[string]interface{}{"nodeId": pageID, "depth": float64(1)})
	if err == nil && resp.Error != "" {
		err = fmt.Errorf("%s", resp.Error)
	}
	if err != nil {
		return "", fmt.Errorf("get_metadata: %v", err)
	}
	m, _ := resp.Data.(map[string]interface{})
	doc, _ := m["xml"].(string)
	dec := xml.NewDecoder(strings.NewReader(doc))
	depth := 0
	best, bestArea := "", 0.0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth != 2 || t.Name.Local != "frame" {
				continue
			}
			attr := map[string]string{}
			for _, a := range t.Attr {
				attr[a.Name.Local] = a.Value
			}
			w, _ := strconv.ParseFloat(attr["width"], 64)
			h, _ := strconv.ParseFloat(attr["height"], 64)
			if attr["name"] != "Components" && attr["hidden"] != "true" && w*h > bestArea {
				best, bestArea = attr["id"], w*h
			}
		case xml.EndElement:
			depth--
		}
	}
	if best == "" {
		return "", fmt.Errorf("page %q has no top-level frame besides Components", page)
	}
	return best, nil
}

type xmlElem struct {
	tag      string
	id       string
	name     string
	width    string
	height   string
	hidden   bool
	children []*xmlElem
}

func parseMetadataXML(doc string) *xmlElem {
	dec := xml.NewDecoder(strings.NewReader(doc))
	var stack []*xmlElem
	var root *xmlElem
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			el := &xmlElem{tag: t.Name.Local}
			for _, a := range t.Attr {
				switch a.Name.Local {
				case "id":
					el.id = a.Value
				case "name":
					el.name = a.Value
				case "width":
					el.width = a.Value
				case "height":
					el.height = a.Value
				case "hidden":
					el.hidden = a.Value == "true"
				}
			}
			if len(stack) == 0 {
				root = el
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, el)
			}
			stack = append(stack, el)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return root
}

// isComponentsWrapper reports whether el is html_to_tree's [screen, Components] layout wrapper.
func isComponentsWrapper(el *xmlElem) bool {
	if el.tag != "frame" {
		return false
	}
	for _, c := range el.children {
		if c.tag == "frame" && c.name == "Components" {
			return true
		}
	}
	return false
}

func collectFramesByName(parent *xmlElem, want string, out *[]*xmlElem) {
	for _, c := range parent.children {
		if c.hidden || c.name == "Components" {
			continue
		}
		if c.tag == "section" {
			collectFramesByName(c, want, out)
			continue
		}
		if c.tag != "frame" {
			continue
		}
		if isComponentsWrapper(c) {
			collectFramesByName(c, want, out)
			continue
		}
		if c.name == want {
			*out = append(*out, c)
			continue
		}
		collectFramesByName(c, want, out)
	}
}

func listCandidateFrames(parent *xmlElem, depth int, out *[]string) {
	if depth > 3 {
		return
	}
	for _, c := range parent.children {
		if c.hidden || c.name == "Components" {
			continue
		}
		if c.tag == "section" || isComponentsWrapper(c) {
			listCandidateFrames(c, depth+1, out)
			continue
		}
		if c.tag == "frame" {
			*out = append(*out, c.name)
			listCandidateFrames(c, depth+1, out)
		}
	}
}

// FrameOfPage finds a frame by name on the named page (or Figma's current page when page is empty).
// Multiple matching sibling frames fail with their ids and sizes so the caller can pass --node.
func FrameOfPage(ctx context.Context, node sender, page, name string) (string, error) {
	pageID, pageLabel, err := resolvePage(ctx, node, page)
	if err != nil {
		return "", err
	}
	resp, err := node.Send(ctx, "get_metadata", nil, map[string]interface{}{"nodeId": pageID, "depth": float64(4)})
	if err == nil && resp.Error != "" {
		err = fmt.Errorf("%s", resp.Error)
	}
	if err != nil {
		return "", fmt.Errorf("get_metadata: %v", err)
	}
	m, _ := resp.Data.(map[string]interface{})
	doc, _ := m["xml"].(string)
	root := parseMetadataXML(doc)
	if root == nil {
		return "", fmt.Errorf("page %q returned empty metadata", pageLabel)
	}
	var matches []*xmlElem
	collectFramesByName(root, name, &matches)
	if len(matches) == 0 {
		var names []string
		listCandidateFrames(root, 1, &names)
		return "", fmt.Errorf("page %q has no frame named %q; frames: %q", pageLabel, name, names)
	}
	if len(matches) > 1 {
		items := make([]string, len(matches))
		for i, f := range matches {
			if f.width != "" && f.height != "" {
				items[i] = fmt.Sprintf("%s (%sx%s)", f.id, f.width, f.height)
			} else {
				items[i] = f.id
			}
		}
		return "", fmt.Errorf("page %q has %d frames named %q: %s (pass --node <id>)", pageLabel, len(matches), name, strings.Join(items, ", "))
	}
	return matches[0].id, nil
}
