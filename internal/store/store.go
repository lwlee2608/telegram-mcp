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

	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const (
	fileName     = "messages.json"
	keepPerChat  = 500
	keepConnects = 100
)

var ErrBusy = errors.New("another telegram-mcp process is reading the bot's updates")

type Message struct {
	ChatID int64  `json:"-"`
	ID     int64  `json:"id"`
	Date   int64  `json:"date"`
	From   string `json:"from,omitempty"`
	Text   string `json:"text"`
}

type data struct {
	Chats    map[int64][]Message `json:"chats"`
	Connects []telegram.Update   `json:"connects,omitempty"`
}

type Store struct {
	Dir string
	Bot string
}

func (s Store) isConnect(text string) bool {
	_, ok := telegram.ConnectCode(text, s.Bot)
	return ok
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
// confirms it. The caller holds LockPoll.
func (s Store) Pull(ctx context.Context, client *telegram.Client, allowed func(int64) bool) (offset int64, err error) {
	for {
		batch, err := client.GetUpdates(ctx, offset, 0)
		if err != nil || len(batch) == 0 {
			return offset, err
		}
		if err := s.Add(batch, allowed); err != nil {
			return offset, err
		}
		offset = batch[len(batch)-1].UpdateID + 1
	}
}

// Add stores messages from allowed chats and keeps /connect commands for setup.
func (s Store) Add(updates []telegram.Update, allowed func(int64) bool) error {
	return s.update(func(d *data) {
		for _, u := range updates {
			m := u.Post()
			if m == nil {
				continue
			}
			if (u.Message != nil || u.ChannelPost != nil) && m.Chat.Type != "private" && s.isConnect(m.Text) {
				d.Connects = last(append(d.Connects, u), keepConnects)
			}
			if text := m.Content(); text != "" && allowed(m.Chat.ID) {
				d.put(m.Chat.ID, Message{ID: m.MessageID, Date: m.Date, From: m.Sender(), Text: text})
			}
		}
	})
}

func (s Store) Connects() ([]telegram.Update, error) {
	d, err := s.load()
	return d.Connects, err
}

func (s Store) ClearConnects() error {
	return s.update(func(d *data) { d.Connects = nil })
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

func (d *data) put(chat int64, m Message) {
	msgs := d.Chats[chat]
	if i := slices.IndexFunc(msgs, func(x Message) bool { return x.ID == m.ID }); i >= 0 {
		msgs[i] = m
	} else {
		msgs = append(msgs, m)
		slices.SortFunc(msgs, func(a, b Message) int { return cmp.Compare(a.ID, b.ID) })
	}
	d.Chats[chat] = last(msgs, keepPerChat)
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
	return d, nil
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
