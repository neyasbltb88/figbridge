package internal

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

// html_to_tree converts an HTML file into a create_tree tree on the server, with no plugin
// call (like inspect_image): the model gets the summary, never the HTML or the tree. The one
// bridge call is the list of Figma's fonts, to mark which of the page's fonts are missing.

const htmlToTreeDescription = `Convert an HTML file into a Figma-ready tree — the way to lay out a page, screen or slide deck that exists as HTML. Pass the user's file as is — never read, unpack or rebuild it, nor read the tree: this renders the file in the installed browser (headless), its scripts and iframes included (a page packed into scripts unpacks itself), and writes <file>.figma/ beside it — tree.json (a create_tree tree), summary.json, reference.png (the browser's screenshot of the page — the reference picture), icons/, images/ and fonts/ (a TTF per web font style). The answer is the summary: the outline of the tree with node keys, warnings, the fonts with their status in Figma, the components built from repeated blocks (masters in a Components frame, copies as instances with their property values) and the repeats left as plain copies, with the reason.

With the plugin connected the tool also places the references on the current page itself, locked and left of the layout (create_page first): one Reference the size of reference.png, or — for a board of slides — one "Reference / <frame>" per frame, each with its own screenshot in frames/. A repeated call replaces the reference it placed before (marked as such), so copies do not pile up; a layer of yours with the same name is left alone; placeReference: false turns the placement off. Without the plugin the summary prints the import_image calls to run instead.

Next: 1) install the fonts the summary marks "NOT in Figma" (or agree on substitutes with the user); 2) create_tree with treePath = the tree.json path from the summary and keys = the screen key (and the Components key) — the summary names them; 3) lint_layout on the screen frame, then score_layout with referencePath = reference.png (a board: score_layout of each frame against its own frames/NN.png); fix details with update_node by the ids of the keys. The HTML and tree.json stay on disk — a node in full comes from this tool with key.

A page made of iframes (a board of slides) becomes one frame per slide; frames picks some of them.

Only HTML you trust — your own or generated pages, not a page from an unknown source: the browser runs its scripts with access to the local files (file://) and to the network.`

func registerHTMLTools(s *server.MCPServer, node *Node) {
	s.AddTool(mcp.NewTool("html_to_tree",
		mcp.WithDescription(htmlToTreeDescription),
		mcp.WithString("filePath", mcp.Description("The HTML file on disk (absolute, or relative to the working directory); alias: path")),
		mcp.WithString("path", mcp.Description("Alias for filePath")),
		mcp.WithNumber("width", mcp.Description("Viewport width in px, the width the page is laid out at (default 1440; a 1920×1080 slide needs 1920)")),
		mcp.WithNumber("height", mcp.Description("Viewport height in px, what 100vh is (default 900)")),
		mcp.WithArray("frames", mcp.Description("A board of slides: convert only these, by 1-based number or part of the title"), mcp.WithStringItems()),
		mcp.WithNumber("depth", mcp.Description("Depth of the outline in the summary (default 3)")),
		mcp.WithBoolean("components", mcp.Description("Turn repeated blocks into components and instances (default true; pass false for plain frames without a Components frame)")),
		mcp.WithArray("excludeComponents", mcp.Description("Copy keys whose repeat groups stay plain copies instead of becoming components (the summary lists the groups)"), mcp.WithStringItems()),
		mcp.WithBoolean("assetsOnly", mcp.Description("Write only the resources (fonts, icons, images) and the summary, not tree.json")),
		mcp.WithBoolean("placeReference", mcp.Description("Place the references (Reference, or Reference / <frame> for a board) on the current page, locked and left of the layout (default true; needs the plugin)")),
		mcp.WithString("key", mcp.Description("Print the node with this key from the tree.json of an earlier run, without rendering again")),
		mcp.WithReadOnlyHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return htmlToTree(ctx, node, req.GetArguments())
	})
}

func htmlToTree(ctx context.Context, node *Node, args map[string]interface{}) (*mcp.CallToolResult, error) {
	if msg := ValidateHTMLToTree(args); msg != "" {
		return mcp.NewToolResultError(msg), nil
	}
	file, _ := args["filePath"].(string)

	// key: one node of the tree an earlier run wrote.
	if key, _ := args["key"].(string); key != "" {
		data, err := os.ReadFile(filepath.Join(htmlconv.OutDir(file, ""), "tree.json"))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("%v (call html_to_tree without key first)", err)), nil
		}
		sub, err := htmlconv.Subtree(data, key)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(string(sub)), nil
	}

	o := htmlconv.RunOptions{File: file, AvailableFonts: availableFonts(ctx, node)}
	if v, ok := args["width"].(float64); ok {
		o.Width = int(v)
	}
	if v, ok := args["height"].(float64); ok {
		o.Height = int(v)
	}
	if v, ok := args["depth"].(float64); ok {
		o.Depth = int(v)
	}
	if raw, ok := args["frames"].([]interface{}); ok {
		o.Frames = toStringSlice(raw)
	}
	if v, ok := args["components"].(bool); ok && !v {
		o.NoComponents = true
	}
	if raw, ok := args["excludeComponents"].([]interface{}); ok {
		o.ExcludeComponents = toStringSlice(raw)
	}
	o.AssetsOnly, _ = args["assetsOnly"].(bool)

	s, err := htmlconv.ConvertFile(ctx, o)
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
	if !o.AssetsOnly {
		refs := referencePlacements(s, file)
		if len(refs) > 0 {
			if placeRef && o.AvailableFonts != nil { // the plugin answered the fonts call → it is connected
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
	}
	if s.Tree != "" {
		keys := `"` + s.Root.Key + `"`
		if s.Screen != "" {
			keys = `"` + s.Screen + `", "` + s.ComponentsKey + `"`
		}
		if allPlaced {
			fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_tree {\"treePath\": %q, \"keys\": [%s]} (the references are on the page already); one node in full: html_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
				s.Tree, keys, file)
		} else {
			fmt.Fprintf(&out, "\nnext: install the fonts marked NOT in Figma (then restart Figma), create_page, create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: html_to_tree {\"filePath\": %q, \"key\": \"<key>\"}\n",
				s.Tree, keys, file)
		}
	}
	return mcp.NewToolResultText(out.String()), nil
}

// referencePlacement is one reference picture to put on the page.
type referencePlacement struct {
	Name string
	File string
	X    float64
	Y    float64
	W    float64
	H    float64
}

// referencePlacements lists the references of a conversion: one Reference the size of the
// page's screenshot, or — for a board — one "Reference / <frame>" per frame, stacked with the
// board's own 160px step so each sits across from its future frame.
func referencePlacements(s *htmlconv.Summary, file string) []referencePlacement {
	abs, err := filepath.Abs(file)
	if err != nil {
		abs = file
	}
	if len(s.FrameRefs) > 0 {
		var out []referencePlacement
		y := 0.0
		for _, fr := range s.FrameRefs {
			if fr.File != "" && fr.W > 0 && fr.H > 0 {
				out = append(out, referencePlacement{
					Name: "Reference / " + fr.Title,
					File: filepath.Join(htmlconv.OutDir(abs, ""), filepath.FromSlash(fr.File)),
					X:    -(fr.W + 100), Y: y, W: fr.W, H: fr.H,
				})
			}
			y += fr.H + 160
		}
		return out
	}
	if s.Reference == "" || s.ReferenceW <= 0 || s.ReferenceH <= 0 {
		return nil
	}
	w, h := float64(s.ReferenceW), float64(s.ReferenceH)
	return []referencePlacement{{Name: "Reference", File: s.Reference, X: -(w + 100), Y: 0, W: w, H: h}}
}

// placedReference is a reference after placeReferences: the node id it landed as, or the
// error that kept it off the page.
type placedReference struct {
	referencePlacement
	ID  string
	Err string
}

// placeReferences imports the references through the plugin (the same import_image RPC the
// tool uses), each with the id it landed as or its error.
func placeReferences(ctx context.Context, node *Node, refs []referencePlacement) []placedReference {
	var out []placedReference
	for _, r := range refs {
		p := placedReference{referencePlacement: r}
		args := map[string]interface{}{
			"filePath": r.File, "name": r.Name, "x": r.X, "y": r.Y,
			"width": r.W, "height": r.H, "locked": true, "replace": true,
		}
		if _, err := prepareImportImage(args); err != nil {
			p.Err = err.Error()
		} else if resp, err := node.Send(ctx, "import_image", nil, args); err != nil {
			p.Err = err.Error()
		} else if resp.Error != "" {
			p.Err = resp.Error
		} else if data, ok := resp.Data.(map[string]interface{}); ok {
			p.ID, _ = data["id"].(string)
		}
		out = append(out, p)
	}
	return out
}

// writePlacements prints what placeReferences did: the references on the page with their ids,
// then each one that failed with its error and the import_image call to place it. True when
// every reference is on the page.
func writePlacements(w io.Writer, placed []placedReference) bool {
	var ok []string
	var failed []placedReference
	for _, p := range placed {
		if p.Err == "" {
			ok = append(ok, fmt.Sprintf("%s (%s)", p.Name, p.ID))
		} else {
			failed = append(failed, p)
		}
	}
	if len(ok) > 0 {
		fmt.Fprintf(w, "\nreferences placed on the current page, locked, left of the layout: %s\n", strings.Join(ok, "; "))
	}
	if len(failed) > 0 {
		fmt.Fprintf(w, "\nreferences NOT placed — place them yourself:\n")
		for _, p := range failed {
			fmt.Fprintf(w, "  %s: %s\n", p.Name, p.Err)
			writeImportCalls(w, []referencePlacement{p.referencePlacement})
		}
	}
	return len(failed) == 0
}

// writeImportCalls prints the import_image call that places each reference.
func writeImportCalls(w io.Writer, refs []referencePlacement) {
	for _, r := range refs {
		fmt.Fprintf(w, "  import_image {\"filePath\": %q, \"name\": %q, \"x\": %s, \"y\": %s, \"width\": %s, \"height\": %s, \"locked\": true, \"replace\": true}\n",
			r.File, r.Name, num(r.X), num(r.Y), num(r.W), num(r.H))
	}
}

// num prints a coordinate without a trailing ".0".
func num(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// availableFonts asks the plugin (through the bridge) which of the fonts Figma can use;
// nil when the plugin is not connected — the summary then says "Figma not checked".
func availableFonts(ctx context.Context, node *Node) map[string]bool {
	if node == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := node.Send(ctx, "get_available_fonts", nil, nil)
	if err != nil || resp.Error != "" {
		return nil
	}
	data, ok := resp.Data.(map[string]interface{})
	if !ok {
		return nil
	}
	list, ok := data["fonts"].([]interface{})
	if !ok {
		return nil
	}
	set := map[string]bool{}
	for _, f := range list {
		m, ok := f.(map[string]interface{})
		if !ok {
			continue
		}
		family, _ := m["family"].(string)
		style, _ := m["style"].(string)
		if family != "" {
			set[htmlconv.FontKey(family, style)] = true
		}
	}
	return set
}
