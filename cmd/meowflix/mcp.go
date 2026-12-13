package main

import (
	"context"
	"flag"
	"io"
	"os"

	"github.com/EasyTidy/MeowFlix/internal/agentclient"
	"github.com/EasyTidy/MeowFlix/internal/mcp"
)

// runMCP serves MCP over stdio for a local client. It never starts a daemon;
// daemon-not-running surfaces as an isError tool result, not a process exit.
func runMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "meowflix.yaml", "config file used to find the running daemon")
	if err := fs.Parse(args); err != nil {
		return 5
	}
	client, err := agentclient.New(*configPath)
	if err != nil {
		// Still serve the protocol; tools/call will report the error so the
		// client can initialize and show a useful message.
		client = agentclient.NewOffline(err)
	}
	core := mcp.NewCore(client)
	if err := mcp.ServeStdio(context.Background(), os.Stdin, os.Stdout, os.Stderr, core); err != nil {
		return 5
	}
	return 0
}
