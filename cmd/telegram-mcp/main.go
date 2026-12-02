package main

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/telegram"
	"github.com/lwlee2608/telegram-mcp/internal/tools"
)

var AppVersion = "dev"

func main() {
	initLogger(os.Getenv("LOG_LEVEL"))
	slog.Info("telegram-mcp", "version", AppVersion)

	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" {
		slog.Error("TELEGRAM_BOT_TOKEN is required")
		os.Exit(1)
	}

	client := telegram.NewClient(token, telegram.DefaultBaseURL)
	server := tools.NewServer(client, AppVersion)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
