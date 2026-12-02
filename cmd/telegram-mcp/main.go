package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
	"github.com/lwlee2608/telegram-mcp/internal/tools"
)

var AppVersion = "dev"

const usage = `Usage:
  telegram-mcp                         run the MCP server on stdio
  telegram-mcp setup [--no-wait] [--code 123456] [--wait 2m] [--no-register]
  telegram-mcp status                  show the bot, whether it sees all group messages, and whether it can post to each allowed chat
`

func main() {
	initLogger(os.Getenv("LOG_LEVEL"))

	switch {
	case len(os.Args) == 1:
		serve()
	case os.Args[1] == "setup":
		runSetup(os.Args[2:])
	case os.Args[1] == "status" && len(os.Args) == 2:
		runStatus()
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

	server := tools.NewServer(dir, telegram.DefaultBaseURL, AppVersion)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
