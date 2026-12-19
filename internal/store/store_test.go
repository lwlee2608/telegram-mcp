package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

func allowAll(int64) bool { return true }

func msg(chat, id int64, text string) telegram.Update {
	return telegram.Update{Message: &telegram.Message{MessageID: id, Date: id, Chat: telegram.Chat{ID: chat, Type: "supergroup"}, Text: text}}
}

func privateMsg(from, id int64, text string) telegram.Update {
	u := msg(from, id, text)
	u.Message.Chat = telegram.Chat{ID: from, Type: "private", Title: "chat title"}
	u.Message.From = &telegram.User{ID: from, FirstName: "U"}
	u.Message.Caption = "extra"
	return u
}

func TestStoreDMConnectsSkipDamagedEntries(t *testing.T) {
	s := Store{Dir: t.TempDir(), Bot: "news_bot"}
	if err := os.WriteFile(filepath.Join(s.Dir, "messages.json"), []byte(`{"chats":{},"dm_connects":[{"update_id":1},{"update_id":2,"message":{"message_id":1,"chat":{"id":5,"type":"private"},"text":"/connect 1111"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Add([]telegram.Update{privateMsg(7, 1, "/connect 2222")}, allowAll); err != nil {
		t.Fatal(err)
	}
	if connects, _ := s.Connects(); len(connects) != 1 || connects[0].Message.From.ID != 7 {
		t.Fatalf("connects = %+v", connects)
	}
}

func TestStoreDMConnectsLimited(t *testing.T) {
	s := Store{Dir: t.TempDir(), Bot: "news_bot"}
	batch := []telegram.Update{msg(-1, 1, "/connect 424242"), privateMsg(7, 1, "/connect abcd"), privateMsg(7, 2, "/connect 12"), privateMsg(7, 3, "/connect 1111"), privateMsg(7, 4, "/connect 2222")}
	for i := int64(100); i < 130; i++ {
		batch = append(batch, privateMsg(i, 1, "/connect 9999"))
	}
	if err := s.Add(batch, func(int64) bool { return false }); err != nil {
		t.Fatal(err)
	}
	connects, _ := s.Connects()
	if len(connects) != 1+keepDMs || connects[0].Message.Chat.ID != -1 {
		t.Fatalf("connects = %d, first %+v", len(connects), connects[0].Message)
	}

	if err := s.Add([]telegram.Update{privateMsg(7, 3, "/connect 1111"), privateMsg(7, 4, "/connect 2222")}, func(int64) bool { return false }); err != nil {
		t.Fatal(err)
	}
	connects, _ = s.Connects()
	var mine []string
	for _, u := range connects[1:] {
		if u.Message.From.ID == 7 {
			mine = append(mine, u.Message.Text)
		}
	}
	if fmt.Sprint(mine) != "[/connect 2222]" {
		t.Fatalf("kept from one sender = %v", mine)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir, "messages.json"))
	for _, leak := range []string{"chat title", "extra"} {
		if strings.Contains(string(data), leak) {
			t.Fatalf("kept %q: %s", leak, data)
		}
	}
}

func texts(t *testing.T, s Store, chats ...int64) []string {
	t.Helper()
	msgs, err := s.Messages(chats, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		out = append(out, m.Text)
	}
	return out
}

func TestStoreKeepsLast500PerChat(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	var batch []telegram.Update
	for i := int64(1); i <= 510; i++ {
		batch = append(batch, msg(-1, i, fmt.Sprint(i)))
	}
	batch = append(batch, msg(-2, 1, "other"))
	if err := s.Add(batch, allowAll); err != nil {
		t.Fatal(err)
	}
	got := texts(t, s, -1)
	if len(got) != 500 || got[0] != "11" || got[499] != "510" {
		t.Fatalf("kept %d: first %s last %s", len(got), got[0], got[len(got)-1])
	}
	if got := texts(t, s, -2); len(got) != 1 {
		t.Fatalf("other chat = %v", got)
	}
}

func TestStoreDedupesAndAppliesEdits(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	edit := msg(-1, 1, "fixed")
	edit.EditedMessage, edit.Message = edit.Message, nil
	for _, b := range [][]telegram.Update{{msg(-1, 1, "typo"), msg(-1, 2, "b")}, {msg(-1, 1, "typo")}, {edit}} {
		if err := s.Add(b, allowAll); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprint(texts(t, s, -1)); got != "[fixed b]" {
		t.Fatalf("got %s", got)
	}
}

func TestStoreKeepsNewestChannelEditAndAuthorship(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	post := telegram.Message{Chat: telegram.Chat{ID: -1, Type: "channel"}, MessageID: 7, Date: 100, Text: "initial"}
	update := func(date int64, text string) {
		u := post
		u.EditDate, u.Text = date, text
		if err := s.Add([]telegram.Update{{EditedChannelPost: &u}}, allowAll); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		m, ok, err := s.Message(-1, 7)
		if err != nil || !ok || m.Text != want || m.SentBy != 123 {
			t.Fatalf("want %q from bot 123, got %+v, %v", want, m, err)
		}
	}
	update(110, "first edit")
	if err := s.AddSent(post, 123); err != nil {
		t.Fatal(err)
	}
	check("first edit")
	post.EditDate, post.Text = 130, "bot edit"
	if err := s.AddSent(post, 123); err != nil {
		t.Fatal(err)
	}
	update(120, "delayed edit")
	check("bot edit")
	update(140, "latest edit")
	check("latest edit")
}

func TestStoreSkipsChatsNotAllowedButKeepsConnectsIncludingDM(t *testing.T) {
	s := Store{Dir: t.TempDir(), Bot: "news_bot"}
	dm, other := privateMsg(5, 3, "/connect 424242"), privateMsg(6, 4, "hi bot")
	err := s.Add([]telegram.Update{msg(-1, 1, "secret"), msg(-1, 2, "/connect@NEWS_bot 424242"), msg(-3, 1, "/connect@other_bot 424242"), msg(-3, 2, "/connect 424242 now"), dm, other, msg(-2, 1, "ok")}, func(id int64) bool { return id == -2 })
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(texts(t, s, -1, -2, 5, 6)); got != "[ok]" {
		t.Fatalf("got %s", got)
	}
	connects, _ := s.Connects()
	if len(connects) != 2 || connects[0].Message.Chat.ID != -1 || connects[1].Message.Chat.ID != 5 {
		t.Fatalf("connects = %+v", connects)
	}
	if err := s.ClearConnects(true); err != nil {
		t.Fatal(err)
	}
	if connects, _ := s.Connects(); len(connects) != 1 || connects[0].Message.Chat.ID != -1 {
		t.Fatalf("after clearing DMs = %+v", connects)
	}
	if err := s.Add([]telegram.Update{dm}, allowAll); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearConnects(false); err != nil {
		t.Fatal(err)
	}
	if connects, _ := s.Connects(); len(connects) != 1 || connects[0].Message.Chat.ID != 5 {
		t.Fatalf("after clearing chats = %+v", connects)
	}
}

func TestStoreNonTextPlaceholders(t *testing.T) {
	var updates []telegram.Update
	raw := `[
		{"update_id":1,"message":{"message_id":1,"date":1,"chat":{"id":-1},"photo":[{}],"caption":"sunset"}},
		{"update_id":2,"message":{"message_id":2,"date":2,"chat":{"id":-1},"animation":{},"document":{}}},
		{"update_id":3,"message":{"message_id":3,"date":3,"chat":{"id":-1},"new_chat_members":[{}]}},
		{"update_id":4,"channel_post":{"message_id":4,"date":4,"chat":{"id":-1},"sender_chat":{"id":-1,"title":"News"},"video_note":{}}},
		{"update_id":5,"message":{"message_id":5,"date":5,"chat":{"id":-1},"story":{}}},
		{"update_id":6,"message":{"message_id":6,"date":6,"chat":{"id":-1},"paid_media":{},"caption":"pay"}},
		{"update_id":7,"message":{"message_id":7,"date":7,"chat":{"id":-1},"pinned_message":{}}}
	]`
	if err := json.Unmarshal([]byte(raw), &updates); err != nil {
		t.Fatal(err)
	}
	s := Store{Dir: t.TempDir()}
	if err := s.Add(updates, allowAll); err != nil {
		t.Fatal(err)
	}
	msgs, _ := s.Messages([]int64{-1}, 10)
	var got []string
	for _, m := range msgs {
		got = append(got, m.From+": "+m.Text)
	}
	if fmt.Sprintf("%q", got) != `[": [photo] sunset" ": [animation]" "News: [video note]" ": [story]" ": [paid media] pay"]` {
		t.Fatalf("got %q", got)
	}
}

func TestStoreDamagedFileNamesIt(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	path := filepath.Join(s.Dir, fileName)
	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Messages([]int64{-1}, 10); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("err = %v", err)
	}
}

func TestStoreConcurrentAddsKeepEveryMessage(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := (Store{Dir: s.Dir}).Add([]telegram.Update{msg(-1, int64(i+1), fmt.Sprint(i))}, allowAll); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := texts(t, s, -1); len(got) != 20 {
		t.Fatalf("kept %d of 20", len(got))
	}
}

func TestStoreMigrateKeepsHistoryWhenIDsClash(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	var old []telegram.Update
	for i := int64(1); i <= 500; i++ {
		old = append(old, msg(-5, i, fmt.Sprint(i)))
	}
	if err := s.Add(old, allowAll); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{AllowedChats: []config.Chat{{ID: -5, Title: "G", Type: "group"}}}
	notice := telegram.Update{Message: &telegram.Message{MessageID: 501, Date: 600, Chat: telegram.Chat{ID: -5, Type: "group"}, MigrateTo: -1005}}
	next := msg(-1005, 1, "new")
	next.Message.Date = 700

	if err := s.AddBatch([]telegram.Update{notice, next}, cfg, nil); err != nil {
		t.Fatal(err)
	}
	if got := texts(t, s, -1005); len(got) != 500 || got[0] != "2" || got[499] != "new" {
		t.Fatalf("kept %d: %v", len(got), got[len(got)-2:])
	}
	if got := texts(t, s, -5); len(got) != 0 {
		t.Fatalf("old chat kept %d", len(got))
	}
	if saved, _ := config.Load(s.Dir); !saved.Allowed(-1005) || saved.Allowed(-5) {
		t.Fatalf("saved = %+v", saved)
	}
}
