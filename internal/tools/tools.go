package tools

import (
	"context"
	"errors"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

type SendMessageInput struct {
	Chat string `json:"chat,omitempty" jsonschema:"target chat: @username or numeric chat id of an allowed channel or group; omit when only one chat is allowed"`
	Text string `json:"text" jsonschema:"plain text to post, max 4096 characters"`
}

type SendMessageOutput struct {
	MessageID int64  `json:"message_id"`
	ChatID    int64  `json:"chat_id"`
	Chat      string `json:"chat"`
}

func NewServer(configDir, baseURL, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "telegram-mcp", Version: version}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "send_message",
		Description: "Post a plain text message to a Telegram channel or group as the bot. Only chats allowed by `telegram-mcp setup` are accepted.",
		Annotations: &mcp.ToolAnnotations{Title: "Send Telegram message"},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SendMessageInput) (*mcp.CallToolResult, SendMessageOutput, error) {
		token, err := secret.Store{Dir: configDir}.Load()
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		if token == "" {
			return nil, SendMessageOutput{}, errors.New("no bot token; run the setup skill or `telegram-mcp setup`")
		}
		cfg, err := config.Load(configDir)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		chat, err := cfg.Resolve(in.Chat)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		msg, err := telegram.NewClient(token, baseURL).SendMessage(ctx, strconv.FormatInt(chat.ID, 10), in.Text)
		if err != nil {
			return nil, SendMessageOutput{}, err
		}
		return nil, SendMessageOutput{MessageID: msg.MessageID, ChatID: msg.Chat.ID, Chat: chat.String()}, nil
	})

	return server
}
