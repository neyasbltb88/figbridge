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

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
	"github.com/neyasbltb88/figbridge/internal/pptxconv"
)

const pptxToTreeUsage = `Usage: figbridge pptx-to-tree <file.pptx> [flags]

Converts a PowerPoint (.pptx) file into a create_tree tree and writes <file>.figma/
beside it: tree.json (pass it as treePath), summary.json, frames/NN-<slide>.png
(when PowerPoint or LibreOffice is available), images/, icons/ and fonts/.

--key prints one node of the tree.json already written, without parsing again.

`

// runPPTXToTree is the pptx-to-tree subcommand; it returns the process exit code.
func runPPTXToTree(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pptx-to-tree", flag.ContinueOnError)
	fs.SetOutput(stderr)
	scale := fs.Float64("scale", 0, "coordinate and size multiplier relative to 72 DPI (default: auto)")
	hidden := fs.Bool("hidden", true, "include hidden slides and shapes with visible: false")
	slides := fs.String("slides", "", "slides to convert, by 1-based number or part of the title, comma-separated")
	depth := fs.Int("depth", 3, "depth of the outline printed")
	key := fs.String("key", "", "print the node with this key from the tree.json already written, and stop")
	out := fs.String("out", "", "output folder (default: <file>.figma beside the file)")
	timeout := fs.Duration("timeout", 5*time.Minute, "time limit for the whole run")
	fs.Usage = func() {
		fmt.Fprint(stderr, pptxToTreeUsage)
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
		dir := pptxconv.OutDir(file, *out)
		data, err := os.ReadFile(filepath.Join(dir, "tree.json"))
		if err != nil {
			fmt.Fprintf(stderr, "%v (run pptx-to-tree without --key first)\n", err)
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
	s, err := pptxconv.ConvertFile(ctx, pptxconv.RunOptions{
		File:    file,
		Out:     *out,
		Scale:   *scale,
		Hidden:  *hidden,
		Slides:  splitList(*slides),
		Depth:   *depth,
		Timeout: *timeout,
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	s.Text(stdout)
	if s.Tree != "" {
		keys := `"` + s.Root.Key + `"`
		fmt.Fprintf(stdout, "\nnext: install the fonts marked NOT in Figma (then restart Figma), build with create_tree {\"treePath\": %q, \"keys\": [%s]}; one node in full: figbridge pptx-to-tree %q --key <key>\n",
			s.Tree, keys, file)
	}
	return 0
}
