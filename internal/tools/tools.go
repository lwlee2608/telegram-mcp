package tools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

type Sender interface {
	SendMessage(ctx context.Context, chat, text string) (telegram.Message, error)
}

type SendMessageInput struct {
	Chat string `json:"chat" jsonschema:"target chat: @channelusername or numeric chat id (e.g. -1001234567890)"`
	Text string `json:"text" jsonschema:"plain text to post, max 4096 characters"`
}

type SendMessageOutput struct {
	MessageID int64 `json:"message_id"`
	ChatID    int64 `json:"chat_id"`
}

func NewServer(sender Sender, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "telegram-mcp", Version: version}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "send_message",
		Description: "Post a plain text message to a Telegram channel or chat as the bot.",
		Annotations: &mcp.ToolAnnotations{Title: "Send Telegram message"},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SendMessageInput) (*mcp.CallToolResult, SendMessageOutput, error) {
		msg, err := sender.SendMessage(ctx, in.Chat, in.Text)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		return nil, SendMessageOutput{MessageID: msg.MessageID, ChatID: msg.Chat.ID}, nil
	})

	return server
}
