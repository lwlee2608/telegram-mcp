package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const pollSec = 10

type Options struct {
	ConfigDir string
	BaseURL   string
	Out       io.Writer
	Clipboard func() string
	Prompt    func() (string, error)
	Open      func(url string)
	Wait      time.Duration
	Group     bool
}

func Run(ctx context.Context, opts Options) error {
	store := secret.Store{Dir: opts.ConfigDir}
	current, err := store.Load()
	if err != nil {
		return err
	}
	stored, err := store.LoadStored()
	if err != nil {
		return err
	}

	token, err := readToken(opts, current)
	if err != nil {
		return err
	}

	client := telegram.NewClient(token, opts.BaseURL)
	bot, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(opts.Out, "✓ Token valid: @%s\n", bot.Username)

	if token != stored {
		location, err := store.Save(token)
		if err != nil {
			return err
		}
		fmt.Fprintf(opts.Out, "✓ Token saved to %s\n", location)
	}

	cfg, err := config.Load(opts.ConfigDir)
	if err != nil {
		return err
	}
	added, err := findChats(ctx, client, bot, &cfg, opts)
	if apiErr, ok := errors.AsType[*telegram.APIError](err); ok && apiErr.Code == 409 {
		return fmt.Errorf("another program is reading @%s's updates (Telegram allows only one), so setup cannot see the bot join; stop that program during setup, or create a separate bot for telegram-mcp", bot.Username)
	}
	if err != nil {
		return err
	}
	for _, chat := range added {
		fmt.Fprintf(opts.Out, "✓ Allowed chat added: %s\n", chat)
	}
	if err := config.Save(opts.ConfigDir, cfg); err != nil {
		return err
	}

	if len(cfg.AllowedChats) == 0 {
		return fmt.Errorf("no channel or group found; run setup again and add @%[1]s with the link (if @%[1]s is already in the chat, remove it there first)", bot.Username)
	}
	fmt.Fprintf(opts.Out, "✓ Allowed chats: %d (%s)\n", len(cfg.AllowedChats), opts.ConfigDir)
	return nil
}

func readToken(opts Options, stored string) (string, error) {
	token := ""
	if opts.Clipboard != nil {
		if text := strings.TrimSpace(opts.Clipboard()); secret.Valid(text) {
			token = text
			if token != stored {
				fmt.Fprintln(opts.Out, "✓ Token read from clipboard")
			}
		}
	}
	if token == "" {
		token = stored
	}
	if token == "" && opts.Prompt != nil {
		text, err := opts.Prompt()
		if err != nil {
			return "", err
		}
		token = strings.TrimSpace(text)
	}
	if token == "" {
		return "", errors.New("no bot token; copy it from @BotFather, then run setup again")
	}
	if !secret.Valid(token) {
		return "", errors.New("that is not a bot token (expected 123456:ABC...); copy it again from @BotFather")
	}
	return token, nil
}

func findChats(ctx context.Context, client *telegram.Client, bot telegram.User, cfg *config.Config, opts Options) ([]config.Chat, error) {
	offset, err := skipBacklog(ctx, client)
	if err != nil {
		return nil, err
	}

	kind, link := "channel", fmt.Sprintf("https://t.me/%s?startchannel&admin=post_messages", bot.Username)
	if opts.Group {
		kind, link = "group", fmt.Sprintf("https://t.me/%s?startgroup", bot.Username)
	}
	fmt.Fprintf(opts.Out, "→ Add @%s to your %s: %s\n", bot.Username, kind, link)
	fmt.Fprintf(opts.Out, "  If @%s is already in the %s, remove it there first.\n", bot.Username, kind)
	if opts.Group {
		fmt.Fprintf(opts.Out, "  Or, in the group, use Add members and search @%s.\n", bot.Username)
	}
	fmt.Fprintf(opts.Out, "  Waiting up to %s...\n", opts.Wait)
	if opts.Open != nil {
		opts.Open(link)
	}

	waitCtx, cancel := context.WithTimeout(ctx, opts.Wait)
	defer cancel()
	var updates []telegram.Update
	var found []config.Chat
	for len(found) == 0 {
		batch, err := client.GetUpdates(waitCtx, offset, pollSec)
		if waitCtx.Err() != nil {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			continue
		}
		updates = append(updates, batch...)
		offset = batch[len(batch)-1].UpdateID + 1
		found = Chats(updates)
	}
	if len(found) == 0 {
		return nil, nil
	}
	_, _ = client.GetUpdates(ctx, offset, 0)

	added := cfg.Add(found...)
	for _, chat := range found {
		if !slices.ContainsFunc(added, func(a config.Chat) bool { return a.ID == chat.ID }) {
			fmt.Fprintf(opts.Out, "✓ Chat already allowed: %s\n", chat)
		}
	}
	return added, nil
}

func skipBacklog(ctx context.Context, client *telegram.Client) (int64, error) {
	var offset int64
	for {
		batch, err := client.GetUpdates(ctx, offset, 0)
		if err != nil || len(batch) == 0 {
			return offset, err
		}
		offset = batch[len(batch)-1].UpdateID + 1
	}
}

func joined(chat telegram.Chat, status string) bool {
	switch chat.Type {
	case "channel":
		return status == "administrator"
	case "group", "supergroup":
		return status == "member" || status == "administrator"
	}
	return false
}

func Chats(updates []telegram.Update) []config.Chat {
	var order []int64
	active := map[int64]*config.Chat{}

	for _, u := range updates {
		if u.MyChatMember == nil || u.MyChatMember.Chat.Type == "private" {
			continue
		}
		chat := u.MyChatMember.Chat
		if _, seen := active[chat.ID]; !seen {
			order = append(order, chat.ID)
		}
		active[chat.ID] = nil
		if joined(chat, u.MyChatMember.NewChatMember.Status) {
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
