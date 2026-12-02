package tools

import (
	"context"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

type SendMessageInput struct {
	Chat string `json:"chat,omitempty" jsonschema:"target chat: @channelusername or numeric chat id; omit when only one chat is allowed"`
	Text string `json:"text" jsonschema:"plain text to post, max 4096 characters"`
}

type SendMessageOutput struct {
	MessageID int64  `json:"message_id"`
	ChatID    int64  `json:"chat_id"`
	Chat      string `json:"chat"`
}

func NewServer(client *telegram.Client, configDir, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "telegram-mcp", Version: version}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "send_message",
		Description: "Post a plain text message to a Telegram channel as the bot. Only chats allowed by `telegram-mcp setup` are accepted.",
		Annotations: &mcp.ToolAnnotations{Title: "Send Telegram message"},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SendMessageInput) (*mcp.CallToolResult, SendMessageOutput, error) {
		cfg, err := config.Load(configDir)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		chat, err := cfg.Resolve(in.Chat)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		msg, err := client.SendMessage(ctx, strconv.FormatInt(chat.ID, 10), in.Text)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		return nil, SendMessageOutput{MessageID: msg.MessageID, ChatID: msg.Chat.ID, Chat: chat.String()}, nil
	})

	return server
}
