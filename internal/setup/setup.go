package setup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/store"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const (
	pollSec  = 10
	lockWait = 30 * time.Second
)

type Options struct {
	ConfigDir string
	BaseURL   string
	Out       io.Writer
	Clipboard func() string
	Prompt    func() (string, error)
	Open      func(url string)
	Wait      time.Duration
	NoWait    bool
	Group     bool
	Owner     bool
	Code      string
}

func Run(ctx context.Context, opts Options) error {
	secrets := secret.Store{Dir: opts.ConfigDir}
	current, err := secrets.Load()
	if err != nil {
		return err
	}
	stored, err := secrets.LoadStored()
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
		if stored != "" {
			if old, err := telegram.NewClient(stored, opts.BaseURL).GetMe(ctx); err == nil && old.ID != bot.ID {
				fmt.Fprintf(opts.Out, "! Bot changed from @%s to @%s\n", old.Username, bot.Username)
			}
		}
		location, err := secrets.Save(token)
		if err != nil {
			return err
		}
		fmt.Fprintf(opts.Out, "✓ Token saved to %s\n", location)
	}

	cfg, err := config.Load(opts.ConfigDir)
	if err != nil {
		return err
	}
	st := store.Store{Dir: opts.ConfigDir, Bot: bot.Username}
	if edits := prune(ctx, client, bot, cfg, opts.Out); len(edits) > 0 {
		if cfg, err = savePruned(ctx, st, opts.ConfigDir, edits, opts.Out); err != nil {
			return err
		}
	}

	if !opts.NoWait {
		added, err := findChats(ctx, client, bot, &cfg, opts)
		if apiErr, ok := errors.AsType[*telegram.APIError](err); ok && apiErr.Code == 409 {
			return fmt.Errorf("another program is reading @%s's updates (Telegram allows only one), so setup cannot see the bot join; stop that program during setup, or create a separate bot for telegram-mcp (Telegram: %s)", bot.Username, apiErr.Description)
		}
		if err != nil {
			return err
		}
		for _, chat := range added {
			fmt.Fprintf(opts.Out, "✓ Allowed chat added: %s\n", chat)
		}
		if opts.Owner {
			return nil
		}
	}

	if len(cfg.AllowedChats) == 0 {
		if opts.NoWait {
			fmt.Fprintln(opts.Out, "! No allowed chats yet")
			return nil
		}
		return fmt.Errorf("no channel or group found; run setup again. If @%[1]s is already in the chat, send the /connect command there. If nothing arrives at all, another program may be reading @%[1]s's updates", bot.Username)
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

type edit struct {
	id   int64
	chat *config.Chat
	done string
}

func prune(ctx context.Context, client *telegram.Client, bot telegram.User, cfg config.Config, out io.Writer) []edit {
	var edits []edit
	for _, chat := range cfg.AllowedChats {
		old := chat
		state, reason := check(ctx, client, bot, &chat)
		switch state {
		case canPost:
			fmt.Fprintf(out, "✓ Can post: %s\n", chat)
		case cannotPost:
			fmt.Fprintf(out, "! Cannot post: %s: %s\n", chat, reason)
		case unknown:
			fmt.Fprintf(out, "! Could not check: %s: %s\n", chat, reason)
		}
		switch {
		case state == gone:
			edits = append(edits, edit{old.ID, nil, fmt.Sprintf("✗ Removed: %s: %s\n", chat, reason)})
		case chat.ID != old.ID:
			edits = append(edits, edit{old.ID, &chat, fmt.Sprintf("✓ Group %d was upgraded to a supergroup; new id %d saved\n", old.ID, chat.ID)})
		case chat != old:
			edits = append(edits, edit{old.ID, &chat, ""})
		}
	}
	return edits
}

// A read may have changed the config while prune checked the chats, so apply
// prune's edits to the config as it is under the poll lock.
func savePruned(ctx context.Context, st store.Store, dir string, edits []edit, out io.Writer) (config.Config, error) {
	lockCtx, cancel := context.WithTimeout(ctx, lockWait)
	unlock, err := st.LockPoll(lockCtx)
	cancel()
	if err != nil {
		return config.Config{}, err
	}
	defer unlock()
	cfg, err := config.Load(dir)
	if err != nil {
		return cfg, err
	}
	for _, e := range edits {
		if !cfg.Allowed(e.id) {
			continue
		}
		if e.chat == nil || e.chat.ID != e.id {
			cfg.Remove(e.id)
		}
		if e.chat == nil {
			continue
		}
		if e.chat.ID != e.id {
			if err := st.MoveChat(e.id, e.chat.ID); err != nil {
				return cfg, err
			}
		}
		cfg.Add(*e.chat)
	}
	if err := config.Save(dir, cfg); err != nil {
		return cfg, err
	}
	for _, e := range edits {
		fmt.Fprint(out, e.done)
	}
	return cfg, nil
}

func findChats(ctx context.Context, client *telegram.Client, bot telegram.User, cfg *config.Config, opts Options) ([]config.Chat, error) {
	code := opts.Code
	if code == "" {
		code = newCode()
	}
	st := store.Store{Dir: opts.ConfigDir, Bot: bot.Username}
	lockCtx, cancel := context.WithTimeout(ctx, lockWait)
	unlock, err := st.LockPoll(lockCtx)
	cancel()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if *cfg, err = config.Load(opts.ConfigDir); err != nil {
		return nil, err
	}

	offset, err := st.Pull(ctx, client, cfg)
	if err != nil {
		return nil, err
	}
	// A code given with --code was shown to the user before setup started, so
	// a /connect with it may already be stored (by a read or this backlog);
	// join events there may not count.
	var updates []telegram.Update
	if opts.Code != "" {
		if updates, err = st.Connects(); err != nil {
			return nil, err
		}
	}
	var found []config.Chat
	var owners []config.Chat
	leaked := false
	match := func() bool {
		if opts.Owner {
			owners, leaked = Owners(updates, bot.Username, code), postedInChat(updates, bot.Username, code)
			return len(owners) > 0 || leaked
		}
		found = Chats(updates, bot.Username, code)
		return len(found) > 0
	}
	done := match()

	if !done && opts.Owner {
		fmt.Fprintf(opts.Out, "→ Open a private chat with @%s and send: /connect %s. Waiting up to %s...\n", bot.Username, code, opts.Wait)
	} else if !done {
		link := fmt.Sprintf("https://t.me/%s?startchannel&admin=post_messages", bot.Username)
		if opts.Group {
			fmt.Fprintf(opts.Out, "→ Add @%s to a group. Waiting up to %s...\n", bot.Username, opts.Wait)
		} else {
			fmt.Fprintf(opts.Out, "→ Add @%s to a channel or a group. Waiting up to %s...\n", bot.Username, opts.Wait)
			fmt.Fprintf(opts.Out, "  Channel: pick it in the link that opens: %s\n", link)
		}
		fmt.Fprintf(opts.Out, "  Group:   in the group, use Add members and search @%s\n", bot.Username)
		fmt.Fprintf(opts.Out, "  Already in the chat? Send this there: /connect@%s %s\n", bot.Username, code)
		if opts.Open != nil && !opts.Group {
			opts.Open(link)
		}
	}

	waitCtx, cancel := context.WithTimeout(ctx, opts.Wait)
	defer cancel()
	for !done {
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
		done = match()
		also := func(id int64) bool {
			return !leaked && len(owners) == 1 && owners[0].ID == id || slices.ContainsFunc(found, func(c config.Chat) bool { return c.ID == id })
		}
		if err := st.AddBatch(batch, cfg, also); err != nil {
			return nil, err
		}
		offset = batch[len(batch)-1].UpdateID + 1
	}
	if !done {
		if err := st.ClearConnects(opts.Owner); err != nil || !opts.Owner {
			return nil, err
		}
		return nil, fmt.Errorf("no DM with the code arrived; run setup --owner again, and send /connect <code> to @%s in a private chat during the wait", bot.Username)
	}
	_, _ = client.GetUpdates(ctx, offset, 0)
	if err := st.ClearConnects(opts.Owner); err != nil {
		return nil, err
	}

	if leaked {
		return nil, errors.New("this code was posted in a group or channel, so its members know it; no owner recorded. Run setup --owner again with a new code, and send it only in your own DM to the bot")
	}
	if len(owners) > 1 {
		names := make([]string, len(owners))
		for i, o := range owners {
			names[i] = o.String()
		}
		fmt.Fprintf(opts.Out, "! The code came in DMs from more than one account: %s\n", strings.Join(names, ", "))
		return nil, errors.New("no owner recorded; run setup --owner again with a new code, and send it only in your own DM to the bot")
	}

	added := cfg.Add(found...)
	var oldOwner *config.Chat
	if len(owners) == 1 {
		if cfg.Owner != nil && cfg.Owner.ID != owners[0].ID {
			oldOwner = cfg.Owner
			fmt.Fprintf(opts.Out, "! Owner changed from %s to %s; its stored DMs are deleted\n", cfg.Owner, owners[0])
		}
		cfg.Owner = &owners[0]
	}
	if err := config.Save(opts.ConfigDir, *cfg); err != nil {
		return nil, err
	}
	if oldOwner != nil {
		if err := st.DeleteChat(oldOwner.ID); err != nil {
			return nil, err
		}
	}
	if opts.Owner {
		fmt.Fprintf(opts.Out, "✓ Owner recorded: %s; the agent can read this account's DMs to @%s\n", cfg.Owner, bot.Username)
	}
	for _, chat := range found {
		if !slices.ContainsFunc(added, func(a config.Chat) bool { return a.ID == chat.ID }) {
			fmt.Fprintf(opts.Out, "✓ Chat already allowed: %s\n", chat)
		}
		if state, reason := check(ctx, client, bot, &chat); state == cannotPost {
			fmt.Fprintf(opts.Out, "! Cannot post: %s: %s\n", chat, reason)
		}
	}
	return added, nil
}

func newCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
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

func isConnect(text, bot, code string) bool {
	got, ok := telegram.ConnectCode(text, bot)
	return ok && got == code
}

func Chats(updates []telegram.Update, bot, code string) []config.Chat {
	var order []int64
	active := map[int64]*config.Chat{}
	set := func(chat telegram.Chat, in bool) {
		if _, seen := active[chat.ID]; !seen {
			order = append(order, chat.ID)
		}
		active[chat.ID] = nil
		if in {
			active[chat.ID] = &config.Chat{ID: chat.ID, Title: chat.Title, Username: chat.Username, Type: chat.Type}
		}
	}

	for _, u := range updates {
		switch {
		case u.MyChatMember != nil && u.MyChatMember.Chat.Type != "private":
			set(u.MyChatMember.Chat, joined(u.MyChatMember.Chat, u.MyChatMember.NewChatMember.Status))
		case u.Message != nil && u.Message.Chat.Type != "private" && isConnect(u.Message.Text, bot, code):
			set(u.Message.Chat, true)
		case u.ChannelPost != nil && isConnect(u.ChannelPost.Text, bot, code):
			set(u.ChannelPost.Chat, true)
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

func postedInChat(updates []telegram.Update, bot, code string) bool {
	return slices.ContainsFunc(updates, func(u telegram.Update) bool {
		m := u.Message
		if m == nil {
			m = u.ChannelPost
		}
		return m != nil && m.Chat.Type != "private" && isConnect(m.Text, bot, code)
	})
}

func Owners(updates []telegram.Update, bot, code string) []config.Chat {
	var owners []config.Chat
	for _, u := range updates {
		m := u.Message
		if m == nil || m.Chat.Type != "private" || m.From == nil || !isConnect(m.Text, bot, code) {
			continue
		}
		if !slices.ContainsFunc(owners, func(o config.Chat) bool { return o.ID == m.Chat.ID }) {
			owners = append(owners, config.Chat{ID: m.Chat.ID, Title: m.From.Name(), Username: m.From.Username, Type: m.Chat.Type})
		}
	}
	return owners
}
