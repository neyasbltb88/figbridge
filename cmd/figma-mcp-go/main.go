package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/mark3labs/mcp-go/server"

	"github.com/vkhanhqui/figma-mcp-go/internal"
)

// version is injected at build time:
// go build -ldflags "-X main.version=1.0.0" ./cmd/figma-mcp-go
var version = "dev"

// buildVersion returns version; a "dev" build gets the VCS revision it was built from appended
// (dev+abc1234, dev+abc1234+dirty), so two local builds tell each other apart.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	return devVersion(version, info.Settings)
}

func devVersion(base string, settings []debug.BuildSetting) string {
	var revision string
	var dirty bool
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if revision == "" {
		return base
	}
	v := base + "+" + revision[:min(7, len(revision))]
	if dirty {
		v += "+dirty"
	}
	return v
}

var logger = log.New(os.Stderr, "", 0)

const port = 1994

// envFlag reports whether an environment variable is set to a true value.
func envFlag(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func main() {
	version = buildVersion()
	if len(os.Args) > 1 && os.Args[1] == "score" {
		os.Exit(runScore(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "html-to-tree" {
		os.Exit(runHTMLToTree(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "psd-to-tree" {
		os.Exit(runPSDToTree(os.Args[2:], os.Stdout, os.Stderr))
	}
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintf(out, "Usage: figma-mcp-go [flags]          — the MCP server (stdio)\n       figma-mcp-go score [flags]    — score a screen against its reference (figma-mcp-go score --help)\n       figma-mcp-go html-to-tree <file.html> [flags] — an HTML page as a create_tree tree (figma-mcp-go html-to-tree --help)\n       figma-mcp-go psd-to-tree <file.psd> [flags]   — a PSD/PSB file as a create_tree tree (figma-mcp-go psd-to-tree --help)\n\nFlags:\n")
		flag.PrintDefaults()
	}
	noExec := flag.Bool("no-exec", false, "do not expose use_figma (running JavaScript in the Figma plugin) to this client; other clients' server processes still may — to refuse it for all, untick Allow code execution in the plugin; also FIGMA_MCP_NO_EXEC=1")
	noSkills := flag.Bool("no-skills", false, "do not serve the skills (resources, prompts, instructions, pointers to them in tool descriptions) — for eval runs without them; also FIGMA_MCP_NO_SKILLS=1")
	toolsFlag := flag.String("tools", "", "tool profile: core (default) or all — all adds create_frame, create_rectangle, create_ellipse, create_text, set_text, set_fills, set_strokes, move_nodes, resize_nodes and rename_node, whose work create_tree and update_node do; also FIGMA_MCP_TOOLS=all")
	flag.Parse()
	withSkills := !*noSkills && !envFlag("FIGMA_MCP_NO_SKILLS")
	toolsValue := *toolsFlag
	if toolsValue == "" {
		toolsValue = os.Getenv("FIGMA_MCP_TOOLS")
	}
	tools, err := internal.ParseToolsProfile(toolsValue)
	if err != nil {
		fmt.Fprintf(os.Stderr, "figma-mcp-go: --tools / FIGMA_MCP_TOOLS: %v\n", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	node := internal.NewNode(port, version)
	election := internal.NewElection(port, node)

	if err := election.Start(ctx); err != nil {
		logger.Fatalf("election start: %v", err)
	}

	logger.Printf("Starting figma-mcp-go %s (role: %s)", version, node.RoleName())

	var serverOpts []server.ServerOption
	if withSkills {
		serverOpts = append(serverOpts, server.WithInstructions(internal.Instructions), server.WithResourceCapabilities(false, false))
	} else {
		logger.Printf("skills not served (--no-skills / FIGMA_MCP_NO_SKILLS)")
	}
	s := server.NewMCPServer("figma-mcp-go", version, serverOpts...)
	opts := internal.RegisterOptions{NoExec: *noExec || envFlag("FIGMA_MCP_NO_EXEC"), WithSkills: withSkills, Tools: tools}
	if opts.NoExec {
		logger.Printf("use_figma disabled (--no-exec / FIGMA_MCP_NO_EXEC)")
	}
	if tools == internal.ToolsAll {
		logger.Printf("tool profile: %s (--tools / FIGMA_MCP_TOOLS)", tools)
	}
	internal.RegisterTools(s, node, opts)
	if err := internal.RegisterPrompts(s, withSkills); err != nil {
		logger.Fatalf("skills: %v", err)
	}

	go func() {
		<-ctx.Done()
		logger.Printf("Shutting down...")
		election.Stop()
		node.Stop()
	}()

	if err := server.ServeStdio(s); err != nil {
		logger.Fatalf("mcp serve: %v", err)
	}
}
