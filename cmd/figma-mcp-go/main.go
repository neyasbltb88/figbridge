package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mark3labs/mcp-go/server"

	"github.com/vkhanhqui/figma-mcp-go/internal"
)

// version is injected at build time:
// go build -ldflags "-X main.version=1.0.0" ./cmd/figma-mcp-go
var version = "dev"

var logger = log.New(os.Stderr, "", 0)

const port = 1994

// execDisabledByEnv reports whether FIGMA_MCP_NO_EXEC asks to turn use_figma off.
func execDisabledByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("FIGMA_MCP_NO_EXEC"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func main() {
	noExec := flag.Bool("no-exec", false, "do not expose use_figma (running JavaScript in the Figma plugin); also FIGMA_MCP_NO_EXEC=1")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	node := internal.NewNode(port)
	election := internal.NewElection(port, node)

	if err := election.Start(ctx); err != nil {
		logger.Fatalf("election start: %v", err)
	}

	logger.Printf("Starting figma-mcp-go %s (role: %s)", version, node.RoleName())

	s := server.NewMCPServer("figma-mcp-go", version)
	opts := internal.RegisterOptions{NoExec: *noExec || execDisabledByEnv()}
	if opts.NoExec {
		logger.Printf("use_figma disabled (--no-exec / FIGMA_MCP_NO_EXEC)")
	}
	internal.RegisterTools(s, node, opts)
	internal.RegisterPrompts(s)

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
