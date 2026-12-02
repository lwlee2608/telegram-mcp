package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

type chatState int

const (
	canPost chatState = iota
	cannotPost
	gone
	unknown
)

// Only 403 ("bot was kicked") or a 400 "... not found" means the bot is not in
// the chat. A group upgraded to a supergroup answers 400 with its new id.
// Anything else (network, 429, 5xx, other 400s) is not an answer.
func check(ctx context.Context, client *telegram.Client, bot telegram.User, chat *config.Chat) (chatState, string) {
	if chat.Type == "" {
		if c, err := client.GetChat(ctx, chat.ID); err == nil {
			chat.Type = c.Type
		}
	}
	m, err := client.GetChatMember(ctx, chat.ID, bot.ID)
	if apiErr, ok := errors.AsType[*telegram.APIError](err); ok {
		switch {
		case apiErr.MigrateTo != 0 && apiErr.MigrateTo != chat.ID:
			chat.ID, chat.Type, chat.MigratedFrom = apiErr.MigrateTo, "supergroup", chat.ID
			return check(ctx, client, bot, chat)
		case apiErr.Code == 403 || apiErr.Code == 400 && strings.Contains(strings.ToLower(apiErr.Description), "not found"):
			return gone, fmt.Sprintf("@%s is not in it (%s)", bot.Username, apiErr.Description)
		}
	}
	if err != nil {
		return unknown, err.Error()
	}

	channel := chat.Type == "" || chat.Type == "channel"
	switch m.Status {
	case "left", "kicked":
		return gone, fmt.Sprintf("@%s is not in it", bot.Username)
	case "administrator":
		if channel && !m.CanPostMessages {
			return cannotPost, fmt.Sprintf("@%s is admin without the \"Post messages\" right", bot.Username)
		}
		return canPost, ""
	case "member":
		if channel {
			return cannotPost, fmt.Sprintf("@%s is not an admin of the channel", bot.Username)
		}
		c, err := client.GetChat(ctx, chat.ID)
		if err != nil {
			return unknown, err.Error()
		}
		if c.Permissions != nil && !c.Permissions.CanSendMessages {
			return cannotPost, "members may not send messages in this group; make the bot an admin or allow messages"
		}
		return canPost, ""
	case "restricted":
		if m.CanSendMessages {
			return canPost, ""
		}
		return cannotPost, fmt.Sprintf("@%s may not send messages there", bot.Username)
	}
	return cannotPost, "status " + m.Status
}

type StatusOptions struct {
	ConfigDir string
	BaseURL   string
	Out       io.Writer
}

func Status(ctx context.Context, opts StatusOptions) error {
	store := secret.Store{Dir: opts.ConfigDir}
	token, err := store.Load()
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("no bot token; run setup")
	}
	client := telegram.NewClient(token, opts.BaseURL)
	bot, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(opts.Out, "✓ Bot: @%s (token in %s)\n", bot.Username, store.Source())
	if bot.CanReadAllGroupMessages {
		fmt.Fprintln(opts.Out, "✓ Sees all group messages (privacy mode off)")
	} else {
		fmt.Fprintln(opts.Out, "! Sees only commands and replies in groups where it is not an admin (privacy mode on); to read them all, send /setprivacy to @BotFather, choose Disable, then remove the bot from each group and add it again")
	}

	cfg, err := config.Load(opts.ConfigDir)
	if err != nil {
		return err
	}
	if cfg.Owner != nil {
		fmt.Fprintf(opts.Out, "✓ Reads DMs from: %s\n", cfg.Owner)
	}
	ready := 0
	for _, chat := range cfg.AllowedChats {
		old := chat.ID
		state, reason := check(ctx, client, bot, &chat)
		if chat.ID != old {
			fmt.Fprintf(opts.Out, "! Group %d was upgraded to a supergroup with id %d; setup saves the new id\n", old, chat.ID)
		}
		switch state {
		case canPost:
			ready++
			fmt.Fprintf(opts.Out, "✓ Can post: %s\n", chat)
		case gone:
			fmt.Fprintf(opts.Out, "✗ Cannot post: %s: %s; setup removes it\n", chat, reason)
		case cannotPost:
			fmt.Fprintf(opts.Out, "✗ Cannot post: %s: %s\n", chat, reason)
		case unknown:
			fmt.Fprintf(opts.Out, "! Could not check: %s: %s\n", chat, reason)
		}
	}
	if cfg.Owner != nil && len(cfg.AllowedChats) == 0 {
		fmt.Fprintf(opts.Out, "Ready to read DMs from %s; no chat to post to yet.\n", cfg.Owner)
		return nil
	}
	if ready == 0 {
		return errors.New("no chat to post to; run setup")
	}
	fmt.Fprintln(opts.Out, "Ready.")
	return nil
}
