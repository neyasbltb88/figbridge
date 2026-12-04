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
	"github.com/vkhanhqui/figma-mcp-go/internal/psdconv"
)

const psdToTreeUsage = `Usage: figma-mcp-go psd-to-tree <file.psd> [flags]

Converts a Photoshop (.psd / .psb) file into a create_tree tree using the installed Chrome
or Edge (headless; FIGMA_MCP_BROWSER points at another browser) and writes <file>.figma/
beside it: tree.json (pass it as treePath), summary.json, reference.png (the PSD composite,
when saved with Maximize Compatibility), and images/ + icons/.

--key prints one node of the tree.json already written, without parsing again.

`

// runPSDToTree is the psd-to-tree subcommand; it returns the process exit code.
func runPSDToTree(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("psd-to-tree", flag.ContinueOnError)
	fs.SetOutput(stderr)
	scale := fs.Float64("scale", 0, "coordinate and size multiplier (default 72 / dpi)")
	hidden := fs.Bool("hidden", true, "include hidden layers with visible: false")
	artboards := fs.String("artboards", "", "artboards to convert, by 1-based number or part of the name, comma-separated")
	depth := fs.Int("depth", 3, "depth of the outline printed")
	key := fs.String("key", "", "print the node with this key from the tree.json already written, and stop")
	out := fs.String("out", "", "output folder (default: <file>.figma beside the file)")
	timeout := fs.Duration("timeout", 5*time.Minute, "time limit for the whole run")
	fs.Usage = func() {
		fmt.Fprint(stderr, psdToTreeUsage)
		fs.PrintDefaults()
	}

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
	if *scale < 0 || *depth <= 0 {
		fs.Usage()
		return 2
	}

	if *key != "" {
		dir := psdconv.OutDir(file, *out)
		data, err := os.ReadFile(filepath.Join(dir, "tree.json"))
		if err != nil {
			fmt.Fprintf(stderr, "%v (run psd-to-tree without --key first)\n", err)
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
	s, err := psdconv.ConvertFile(ctx, psdconv.RunOptions{
		File:      file,
		Out:       *out,
		Scale:     *scale,
		Hidden:    *hidden,
		Artboards: splitList(*artboards),
		Depth:     *depth,
		Timeout:   *timeout,
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	s.Text(stdout)
	if s.Tree != "" {
		keys := `"` + s.Root.Key + `"`
		fmt.Fprintf(stdout, "\nnext: install the fonts marked NOT in Figma (then restart Figma), build with create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: figma-mcp-go psd-to-tree %q --key <key>\n",
			s.Tree, keys, file)
	}
	return 0
}
