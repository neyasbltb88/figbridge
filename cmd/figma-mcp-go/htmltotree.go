package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vkhanhqui/figma-mcp-go/internal/htmlconv"
)

const htmlToTreeUsage = `Usage: figma-mcp-go html-to-tree <file.html> [flags]

Renders an HTML page in the installed Chrome or Edge (headless; FIGMA_MCP_BROWSER points at
another browser) and writes <file>.figma/ beside it: tree.json for create_tree (pass it as
treePath), summary.json, reference.png (the browser's screenshot — the reference picture), and
the resources the tree refers to — icons/, images/, fonts/ (a TTF per web font style to install
before building, the page's woff/woff2 beside it). Repeated blocks become components (masters
in a Components frame, copies as instances). Prints the summary: the outline of the tree,
warnings by key, fonts and their status, the components and the repeats left as copies.
A page made of iframes (a board of slides) gives one frame per iframe.

--key prints one node of the tree.json already written, without rendering again.

`

// runHTMLToTree is the html-to-tree subcommand; it returns the process exit code.
func runHTMLToTree(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("html-to-tree", flag.ContinueOnError)
	fs.SetOutput(stderr)
	width := fs.Int("width", 1440, "viewport width in px (the width the page is laid out at)")
	height := fs.Int("height", 900, "viewport height in px (what 100vh is)")
	frames := fs.String("frames", "", "a board of slides: only these, by 1-based number or part of the title, comma-separated")
	depth := fs.Int("depth", 3, "depth of the outline printed")
	key := fs.String("key", "", "print the node with this key from the tree.json already written, and stop")
	assetsOnly := fs.Bool("assets-only", false, "write the resources (fonts, icons, images) and the summary, not tree.json")
	components := fs.Bool("components", true, "turn repeated blocks into components and instances (pass --components=false for plain frames)")
	exclude := fs.String("exclude-components", "", "repeat groups to keep as plain copies, by copy key, comma-separated (the summary lists the groups)")
	out := fs.String("out", "", "output folder (default: <file>.figma beside the file)")
	timeout := fs.Duration("timeout", 2*time.Minute, "time limit for the whole run")
	fs.Usage = func() {
		fmt.Fprint(stderr, htmlToTreeUsage)
		fs.PrintDefaults()
	}
	// The file may come before the flags or after them.
	var file string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		file, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 2
	}
	if file == "" && fs.NArg() > 0 {
		file = fs.Arg(0)
	}
	if file == "" || fs.NArg() > 1 || (file != "" && fs.NArg() == 1 && fs.Arg(0) != file) {
		fs.Usage()
		return 2
	}

	if *key != "" {
		dir := htmlconv.OutDir(file, *out)
		data, err := os.ReadFile(filepath.Join(dir, "tree.json"))
		if err != nil {
			fmt.Fprintf(stderr, "%v (run html-to-tree without --key first)\n", err)
			return 1
		}
		sub, err := htmlconv.Subtree(data, *key)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintln(stdout, string(sub))
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pick := splitList(*frames)
	s, err := htmlconv.ConvertFile(ctx, htmlconv.RunOptions{File: file, Width: *width, Height: *height, Frames: pick,
		Depth: *depth, Out: *out, AssetsOnly: *assetsOnly, NoComponents: !*components, ExcludeComponents: splitList(*exclude), Timeout: *timeout})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	s.Text(stdout)
	if s.Tree != "" {
		keys := `"` + s.Root.Key + `"`
		if s.Screen != "" {
			keys = `"` + s.Screen + `", "` + s.ComponentsKey + `"`
		}
		fmt.Fprintf(stdout, "\nnext: install the fonts marked NOT in Figma (then restart Figma), build with create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: figma-mcp-go html-to-tree %q --key <key>\n", s.Tree, keys, file)
	}
	return 0
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}
