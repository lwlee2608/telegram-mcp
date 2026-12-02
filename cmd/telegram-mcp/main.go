package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
	"github.com/lwlee2608/telegram-mcp/internal/tools"
)

var AppVersion = "dev"

const usage = `Usage:
  telegram-mcp                         run the MCP server on stdio
  telegram-mcp setup [--clipboard] [--no-register]
`

func main() {
	initLogger(os.Getenv("LOG_LEVEL"))

	switch {
	case len(os.Args) == 1:
		serve()
	case os.Args[1] == "setup":
		runSetup(os.Args[2:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func serve() {
	slog.Info("telegram-mcp", "version", AppVersion)

	dir, err := config.Dir()
	if err != nil {
		slog.Error("config dir", "error", err)
		os.Exit(1)
	}

	token, err := secret.Store{Dir: dir}.Load()
	if err != nil || token == "" {
		slog.Error("no bot token; run `telegram-mcp setup` or set "+secret.EnvVar, "error", err)
		os.Exit(1)
	}

	client := telegram.NewClient(token, telegram.DefaultBaseURL)
	server := tools.NewServer(client, dir, AppVersion)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
