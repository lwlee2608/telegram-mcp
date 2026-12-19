package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const (
	fileName     = "messages.json"
	version      = 1
	keepPerChat  = 500
	keepConnects = 100
	keepDMs      = 10
)

var ErrBusy = errors.New("another telegram-mcp process is reading the bot's updates")

type Message struct {
	ChatID   int64          `json:"-"`
	ID       int64          `json:"id"`
	Date     int64          `json:"date"`
	EditDate int64          `json:"edit_date,omitempty"`
	From     string         `json:"from,omitempty"`
	SentBy   int64          `json:"sent_by,omitempty"`
	Text     string         `json:"text"`
	File     *telegram.File `json:"file,omitempty"`
	// Sent in a group before its upgrade; the supergroup reuses its id.
	Old bool `json:"old,omitempty"`
}

type data struct {
	Version    int                 `json:"version,omitempty"`
	Chats      map[int64][]Message `json:"chats"`
	Connects   []telegram.Update   `json:"connects,omitempty"`
	DMConnects []telegram.Update   `json:"dm_connects,omitempty"`
}

type Store struct {
	Dir string
	Bot string
}

// LockPoll guards getUpdates: Telegram allows one poller per bot, and updates
// must be stored before the next getUpdates confirms them.
func (s Store) LockPoll(ctx context.Context) (unlock func(), err error) {
	f, err := s.lockFile("poll.lock")
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ErrBusy
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Pull stores each batch of pending updates before the next getUpdates call
// confirms it. The caller holds LockPoll and loaded cfg under it.
func (s Store) Pull(ctx context.Context, client *telegram.Client, cfg *config.Config) (offset int64, err error) {
	for {
		batch, err := client.GetUpdates(ctx, offset, 0)
		if err != nil || len(batch) == 0 {
			return offset, err
		}
		if err := s.AddBatch(batch, cfg, nil); err != nil {
			return offset, err
		}
		offset = batch[len(batch)-1].UpdateID + 1
	}
}

// AddBatch stores a getUpdates batch from the chats cfg can read, and from
// those also allows. When an allowed group was upgraded to a supergroup, it
// moves the group in cfg and its messages to the new id, then saves cfg.
// Messages move first, so a batch that is fetched again repairs a failed save.
// The caller holds LockPoll and loaded cfg under it.
func (s Store) AddBatch(batch []telegram.Update, cfg *config.Config, also func(int64) bool) error {
	moves := map[int64]int64{}
	for _, u := range batch {
		if from, to := u.Migration(); cfg.Migrate(from, to) {
			moves[from] = to
		}
	}
	allowed := func(id int64) bool {
		_, moved := moves[id]
		return moved || cfg.Readable().Allowed(id) || also != nil && also(id)
	}
	err := s.update(func(d *data) {
		s.add(d, batch, allowed)
		for from, to := range moves {
			d.move(from, to)
		}
	})
	if err != nil || len(moves) == 0 {
		return err
	}
	return config.Save(s.Dir, *cfg)
}

func (s Store) MoveChat(from, to int64) error {
	return s.update(func(d *data) { d.move(from, to) })
}

// Channel posts show the channel as sender, not the bot that posted them.
func (s Store) AddSent(m telegram.Message, botID int64) error {
	return s.update(func(d *data) {
		d.put(m.Chat.ID, Message{ID: m.MessageID, Date: m.Date, EditDate: m.EditDate, From: m.Sender(), Text: m.Text, SentBy: botID})
	})
}

// Add stores messages from allowed chats and keeps /connect commands for setup.
func (s Store) Add(updates []telegram.Update, allowed func(int64) bool) error {
	return s.update(func(d *data) { s.add(d, updates, allowed) })
}

func (s Store) add(d *data, updates []telegram.Update, allowed func(int64) bool) {
	for _, u := range updates {
		m := u.Post()
		if m == nil {
			continue
		}
		if code, ok := telegram.ConnectCode(m.Text, s.Bot); ok && (u.Message != nil || u.ChannelPost != nil) {
			if m.Chat.Type != "private" {
				d.Connects = last(append(d.Connects, u), keepConnects)
			} else if m.From != nil && telegram.ValidCode(code) {
				d.addDMConnect(u.UpdateID, m, code)
			}
		}
		if text := m.Content(); text != "" && allowed(m.Chat.ID) {
			d.put(m.Chat.ID, Message{ID: m.MessageID, Date: m.Date, EditDate: m.EditDate, From: m.Sender(), Text: text, File: m.File})
		}
	}
}

// A DM /connect comes from anyone who knows the bot, so keep only what setup
// needs, one per sender, apart from group and channel connects.
func (d *data) addDMConnect(updateID int64, m *telegram.Message, code string) {
	from := telegram.User{ID: m.From.ID, Username: m.From.Username, FirstName: m.From.FirstName, LastName: m.From.LastName}
	d.DMConnects = slices.DeleteFunc(d.DMConnects, func(u telegram.Update) bool {
		return u.Message == nil || u.Message.From == nil || u.Message.From.ID == from.ID
	})
	d.DMConnects = last(append(d.DMConnects, telegram.Update{UpdateID: updateID, Message: &telegram.Message{
		MessageID: m.MessageID, Chat: telegram.Chat{ID: m.Chat.ID, Type: m.Chat.Type}, From: &from, Text: "/connect " + code,
	}}), keepDMs)
}

func (s Store) Connects() ([]telegram.Update, error) {
	d, err := s.load()
	return append(d.Connects, d.DMConnects...), err
}

func (s Store) DeleteChat(id int64) error {
	return s.update(func(d *data) { delete(d.Chats, id) })
}

func (s Store) ClearConnects(dm bool) error {
	return s.update(func(d *data) {
		if dm {
			d.DMConnects = nil
		} else {
			d.Connects = nil
		}
	})
}

func (s Store) Messages(chats []int64, count int) ([]Message, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	var all []Message
	for _, id := range chats {
		for _, m := range d.Chats[id] {
			m.ChatID = id
			all = append(all, m)
		}
	}
	slices.SortFunc(all, func(a, b Message) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.ChatID, b.ChatID), cmp.Compare(a.ID, b.ID))
	})
	return last(all, count), nil
}

func (s Store) Message(chat, id int64) (Message, bool, error) {
	d, err := s.load()
	if err != nil {
		return Message{}, false, err
	}
	for _, m := range d.Chats[chat] {
		if m.ID == id && !m.Old {
			m.ChatID = chat
			return m, true, nil
		}
	}
	return Message{}, false, nil
}

// OldOnly reports whether id in chat names only messages from before the
// group's upgrade, so the supergroup's message with that id is another one.
func (s Store) OldOnly(chat, id int64) (bool, error) {
	d, err := s.load()
	if err != nil {
		return false, err
	}
	old := false
	for _, m := range d.Chats[chat] {
		if m.ID == id {
			if !m.Old {
				return false, nil
			}
			old = true
		}
	}
	return old, nil
}

// A group upgraded to a supergroup keeps its old messages under the new id,
// and the supergroup numbers its messages anew, so an id alone is not unique.
// An edit keeps the date the message was sent.
func (d *data) put(chat int64, m Message) {
	msgs := d.Chats[chat]
	if i := slices.IndexFunc(msgs, func(x Message) bool { return x.ID == m.ID && x.Date == m.Date }); i >= 0 {
		// Updates and API responses can arrive out of order. Keep proof of
		// authorship even when the original send arrives after an edit.
		if m.EditDate < msgs[i].EditDate {
			msgs[i].SentBy = cmp.Or(msgs[i].SentBy, m.SentBy)
			return
		}
		m.SentBy = cmp.Or(m.SentBy, msgs[i].SentBy)
		msgs[i] = m
	} else {
		msgs = append(msgs, m)
		slices.SortFunc(msgs, func(a, b Message) int { return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.ID, b.ID)) })
	}
	d.Chats[chat] = last(msgs, keepPerChat)
}

func (d *data) move(from, to int64) {
	for _, m := range d.Chats[from] {
		m.Old = true
		d.put(to, m)
	}
	delete(d.Chats, from)
}

func (s Store) update(fn func(*data)) error {
	f, err := s.lockFile("messages.lock")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	d, err := s.load()
	if err != nil {
		return err
	}
	fn(&d)
	return s.save(d)
}

func (s Store) lockFile(name string) (*os.File, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(s.Dir, name), os.O_CREATE|os.O_RDWR, 0o600)
}

func (s Store) load() (data, error) {
	d := data{Chats: map[int64][]Message{}}
	path := filepath.Join(s.Dir, fileName)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		d.Version = version
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("%s: %w", path, err)
	}
	if d.Chats == nil {
		d.Chats = map[int64][]Message{}
	}
	return d, s.upgrade(&d)
}

// A store from before version 1 does not mark messages from before a group's
// upgrade, so mark every message stored in an upgraded group.
func (s Store) upgrade(d *data) error {
	if d.Version >= version {
		return nil
	}
	cfg, err := config.Load(s.Dir)
	if err != nil {
		return err
	}
	for _, c := range cfg.AllowedChats {
		if c.MigratedFrom != 0 {
			for i := range d.Chats[c.ID] {
				d.Chats[c.ID][i].Old = true
			}
		}
	}
	d.Version = version
	return nil
}

func (s Store) save(d data) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Dir, fileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.Dir, fileName))
}

func last[T any](s []T, n int) []T {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
