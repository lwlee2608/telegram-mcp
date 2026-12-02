package setup

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

type Options struct {
	ConfigDir string
	BaseURL   string
	Out       io.Writer
	ReadToken func() (string, error)
}

func Run(ctx context.Context, opts Options) error {
	store := secret.Store{Dir: opts.ConfigDir}

	token, err := opts.ReadToken()
	if err != nil {
		return err
	}
	fresh := token != ""
	if !fresh {
		if token, err = store.Load(); err != nil {
			return err
		}
		if token == "" {
			return errors.New("no token given and none stored")
		}
	}
	if !secret.Valid(token) {
		return errors.New("that is not a bot token (expected 123456:ABC...); copy it again from @BotFather")
	}

	client := telegram.NewClient(token, opts.BaseURL)
	bot, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(opts.Out, "✓ Token valid: @%s\n", bot.Username)

	if fresh {
		location, err := store.Save(token)
		if err != nil {
			return err
		}
		fmt.Fprintf(opts.Out, "✓ Token saved to %s\n", location)
	}

	updates, err := client.GetUpdates(ctx)
	if err != nil {
		return err
	}

	cfg, err := config.Load(opts.ConfigDir)
	if err != nil {
		return err
	}
	for _, chat := range cfg.Add(Channels(updates)...) {
		fmt.Fprintf(opts.Out, "✓ Allowed chat added: %s\n", chat)
	}
	if err := config.Save(opts.ConfigDir, cfg); err != nil {
		return err
	}

	if len(cfg.AllowedChats) == 0 {
		return fmt.Errorf("no channel found; add @%s as channel admin, post any message in the channel, then run setup again", bot.Username)
	}
	fmt.Fprintf(opts.Out, "✓ Allowed chats: %d (%s)\n", len(cfg.AllowedChats), opts.ConfigDir)
	return nil
}

func Channels(updates []telegram.Update) []config.Chat {
	var order []int64
	active := map[int64]*config.Chat{}

	for _, u := range updates {
		var chat telegram.Chat
		in := true
		switch {
		case u.ChannelPost != nil:
			chat = u.ChannelPost.Chat
		case u.MyChatMember != nil:
			chat = u.MyChatMember.Chat
			in = u.MyChatMember.NewChatMember.Status == "administrator"
		default:
			continue
		}
		if chat.Type != "channel" {
			continue
		}
		if _, seen := active[chat.ID]; !seen {
			order = append(order, chat.ID)
		}
		active[chat.ID] = nil
		if in {
			active[chat.ID] = &config.Chat{ID: chat.ID, Title: chat.Title, Username: chat.Username}
		}
	}

	var chats []config.Chat
	for _, id := range order {
		if c := active[id]; c != nil {
			chats = append(chats, *c)
		}
	}
	return chats
}
