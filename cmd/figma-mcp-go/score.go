package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/vkhanhqui/figma-mcp-go/internal"
)

const scoreUsage = `Usage: figma-mcp-go score (--node <id> | [--page <page>] --name <frame> | --page <page>) --ref <picture> [--out <dir>]

Scores a screen built in Figma against its reference picture, as the score_layout tool does, and
prints the report as JSON. Talks to the plugin through the server already running on port %d (or
becomes that server and waits for the plugin to connect).

`

// runScore is the score subcommand; it returns the process exit code.
func runScore(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("score", flag.ContinueOnError)
	fs.SetOutput(stderr)
	nodeID := fs.String("node", "", "root frame of the screen, e.g. 92:4788")
	page := fs.String("page", "", "page name: without --name, its largest top-level frame other than Components is scored")
	frameName := fs.String("name", "", "frame on the page by name (with --page, or on the current page); errors out if several match")
	ref := fs.String("ref", "", "the reference picture (PNG/JPG)")
	out := fs.String("out", "", "folder to save score.json and result.png (the root rendered at the reference's width; a Retina reference counts at 1×)")
	wait := fs.Duration("wait", 30*time.Second, "how long to wait for the plugin to connect")
	fs.Usage = func() {
		fmt.Fprintf(stderr, scoreUsage, port)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 2
	}
	hasNode := *nodeID != ""
	hasPageOrName := *page != "" || *frameName != ""
	if *ref == "" || hasNode == hasPageOrName {
		fs.Usage()
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	node := internal.NewNode(port, version)
	election := internal.NewElection(port, node)
	if err := election.Start(ctx); err != nil {
		fmt.Fprintf(stderr, "election: %v\n", err)
		return 1
	}
	defer func() {
		election.Stop()
		node.Stop()
	}()
	if err := node.WaitReady(ctx, *wait); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	id := *nodeID
	if id == "" {
		var err error
		if *frameName != "" {
			id, err = internal.FrameOfPage(ctx, node, *page, *frameName)
		} else {
			id, err = internal.RootOfPage(ctx, node, *page)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	report, png, err := internal.ScoreLayout(ctx, node, id, *ref)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *out != "" {
		if err := os.MkdirAll(*out, 0755); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		for name, data := range map[string][]byte{"score.json": report, "result.png": png} {
			if err := os.WriteFile(filepath.Join(*out, name), data, 0644); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
		}
	}
	fmt.Fprintln(stdout, string(report))
	return 0
}
