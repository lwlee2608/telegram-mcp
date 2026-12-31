package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zalando/go-keyring"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/setup"
	"github.com/lwlee2608/telegram-mcp/internal/store"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

type fakeBot struct {
	mu       sync.Mutex
	srv      *httptest.Server
	queue    []telegram.Update
	nextID   int64
	clock    int64
	batch    int
	polling  bool
	conflict bool
	migrated map[int64]int64
	reacts   []string
	replies  []string
	raw      map[int64]json.RawMessage
	files    map[string][]byte
	getFiles int
	sent     []string
}

func newFakeBot(t *testing.T) *fakeBot {
	f := &fakeBot{batch: 100, clock: 1_700_000_000, migrated: map[int64]int64{}, raw: map[int64]json.RawMessage{}, files: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeBot) tick() int64 {
	f.clock += 60
	return f.clock
}

func (f *fakeBot) post(chat int64, typ, from, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	m := &telegram.Message{MessageID: f.nextID, Date: f.tick(), Chat: telegram.Chat{ID: chat, Type: typ, Title: "T"}, Text: text}
	u := telegram.Update{UpdateID: f.nextID}
	if typ == "channel" {
		m.SenderChat = &telegram.Chat{ID: chat, Title: from}
		u.ChannelPost = m
	} else {
		m.From = &telegram.User{ID: 100, FirstName: from}
		if typ == "private" {
			m.From.ID, m.Chat.Title = chat, ""
		}
		u.Message = m
	}
	f.queue = append(f.queue, u)
}

func (f *fakeBot) setConflict(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.conflict = on
}

func (f *fakeBot) pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queue)
}

func (f *fakeBot) handle(w http.ResponseWriter, r *http.Request) {
	if path, ok := strings.CutPrefix(r.URL.Path, "/file/bot"+token+"/"); ok {
		f.mu.Lock()
		data, ok := f.files[path]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
		return
	}
	if filepath.Base(r.URL.Path) == "sendDocument" {
		f.sendFile(w, r, "document")
		return
	}
	if filepath.Base(r.URL.Path) == "sendPhoto" {
		f.sendFile(w, r, "photo")
		return
	}
	if filepath.Base(r.URL.Path) == "sendSticker" {
		f.sendSticker(w, r)
		return
	}
	var p struct {
		Offset    int64
		Timeout   int
		ChatID    json.RawMessage `json:"chat_id"`
		Text      string
		MessageID int64 `json:"message_id"`
		Reaction  json.RawMessage
		Reply     json.RawMessage `json:"reply_parameters"`
		FileID    string          `json:"file_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	chat, _ := strconv.ParseInt(strings.Trim(string(p.ChatID), `"`), 10, 64)
	reply := func(result any) {
		data, _ := json.Marshal(result)
		_, _ = w.Write([]byte(`{"ok":true,"result":` + string(data) + `}`))
	}

	f.mu.Lock()
	switch filepath.Base(r.URL.Path) {
	case "getMe":
		f.mu.Unlock()
		reply(telegram.User{ID: 1, Username: "news_bot", FirstName: "News Bot"})
	case "getChat":
		f.mu.Unlock()
		reply(telegram.Chat{ID: chat, Type: "supergroup"})
	case "getChatMember":
		f.mu.Unlock()
		reply(telegram.ChatMember{Status: "administrator", CanPostMessages: true})
	case "sendMessage":
		f.replies = append(f.replies, string(p.Reply))
		if to := f.migrated[chat]; to != 0 {
			f.mu.Unlock()
			fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":%d}}`, to)
			return
		}
		f.nextID++
		m := telegram.Message{MessageID: f.nextID, Date: f.tick(), Chat: telegram.Chat{ID: chat, Type: "supergroup"}, From: &telegram.User{ID: 1, FirstName: "News Bot"}, Text: p.Text}
		f.mu.Unlock()
		reply(m)
	case "setMessageReaction":
		f.reacts = append(f.reacts, fmt.Sprintf("%d %d %s", chat, p.MessageID, p.Reaction))
		if to := f.migrated[chat]; to != 0 {
			f.mu.Unlock()
			fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":%d}}`, to)
			return
		}
		f.mu.Unlock()
		reply(true)
	case "getStickerSet":
		f.mu.Unlock()
		reply(map[string]any{"name": "Rei", "stickers": []any{map[string]any{"file_id": "CAAC-1_x", "emoji": "🎄", "width": 512}}})
	case "getFile":
		f.getFiles++
		size := len(f.files[p.FileID])
		f.mu.Unlock()
		reply(telegram.File{ID: p.FileID, Path: p.FileID, Size: int64(size)})
	case "getUpdates":
		if f.polling || f.conflict {
			f.mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":false,"error_code":409,"description":"Conflict: terminated by other getUpdates request"}`))
			return
		}
		f.polling = true
		var kept []telegram.Update
		for _, u := range f.queue {
			if u.UpdateID >= p.Offset {
				kept = append(kept, u)
			}
		}
		f.queue = kept
		batch := kept[:min(len(kept), f.batch)]
		f.mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		f.mu.Lock()
		f.polling = false
		out := make([]any, len(batch))
		for i, u := range batch {
			out[i] = u
			if raw, ok := f.raw[u.UpdateID]; ok {
				out[i] = raw
			}
		}
		f.mu.Unlock()
		reply(out)
	default:
		f.mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
	}
}

func setupDir(t *testing.T, chats ...config.Chat) string {
	t.Helper()
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	dir := t.TempDir()
	if _, err := (secret.Store{Dir: dir}).Save(token); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(dir, config.Config{AllowedChats: chats}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func read(t *testing.T, call func(string, map[string]any) *mcp.CallToolResult, args map[string]any) ReadMessagesOutput {
	t.Helper()
	res := call("read_messages", args)
	if res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	var out ReadMessagesOutput
	data, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func lines(out ReadMessagesOutput) string {
	var b []string
	for _, m := range out.Messages {
		b = append(b, m.From+": "+m.Text)
	}
	return strings.Join(b, " | ")
}

var (
	group   = config.Chat{ID: -2, Title: "Team", Type: "supergroup"}
	channel = config.Chat{ID: -1001, Title: "News", Username: "news", Type: "channel"}
)

func TestReadMessagesFromAllowedChats(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group, channel)
	api.post(-2, "supergroup", "Ann", "hello team")
	api.post(-9, "supergroup", "Eve", "not allowed")
	api.post(-1001, "channel", "News", "breaking")
	call := connect(t, dir, api.srv.URL)

	out := read(t, call, nil)
	if got := lines(out); got != "Ann: hello team | News: breaking" || out.Note != "" {
		t.Fatalf("got %q note %q", got, out.Note)
	}
	if out.Messages[0].Chat != "-2 (Team)" || out.Messages[1].Chat != "@news (News)" {
		t.Fatalf("chats = %+v", out.Messages)
	}
	if _, err := time.Parse(time.RFC3339, out.Messages[0].Time); err != nil {
		t.Fatal(err)
	}
	if api.pending() != 0 {
		t.Fatal("updates not confirmed")
	}
	if again := read(t, call, nil); lines(again) != lines(out) {
		t.Fatalf("second read = %q", lines(again))
	}
	if got := lines(read(t, call, map[string]any{"chat": "@news"})); got != "News: breaking" {
		t.Fatalf("one chat = %q", got)
	}
	if got := lines(read(t, call, map[string]any{"count": 1})); got != "News: breaking" {
		t.Fatalf("count 1 = %q", got)
	}
	if res := call("read_messages", map[string]any{"chat": "-9"}); !res.IsError {
		t.Fatal("read a chat that is not allowed")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "messages.json"))
	if strings.Contains(string(data), "not allowed") {
		t.Fatal("stored a message from a chat that is not allowed")
	}
}

func TestReadIncludesSentMessages(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group, channel)
	api.post(-2, "supergroup", "Ann", "hello team")
	api.post(-1001, "channel", "News", "breaking")
	call := connect(t, dir, api.srv.URL)

	unlock, err := store.Store{Dir: dir}.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res := call("send_message", map[string]any{"chat": "-2", "text": "hi from the bot"}); res.IsError {
		t.Fatalf("send: %q", text(res))
	}
	unlock()

	want := "Ann: hello team | News: breaking | News Bot: hi from the bot"
	for range 2 {
		if got := lines(read(t, call, nil)); got != want {
			t.Fatalf("got %q", got)
		}
	}
}

func TestReadWhileUpdatesAreBusyReturnsStored(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	api.post(-2, "supergroup", "Ann", "first")
	call := connect(t, dir, api.srv.URL)
	read(t, call, nil)
	api.post(-2, "supergroup", "Ann", "second")

	api.setConflict(true)
	out := read(t, call, nil)
	if lines(out) != "Ann: first" || !strings.Contains(out.Note, "could not be fetched") {
		t.Fatalf("got %q note %q", lines(out), out.Note)
	}
	api.setConflict(false)

	unlock, err := store.Store{Dir: dir}.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out = read(t, call, nil)
	if lines(out) != "Ann: first" || !strings.Contains(out.Note, "setup or another program") {
		t.Fatalf("got %q note %q", lines(out), out.Note)
	}
	unlock()
	if got := lines(read(t, call, nil)); got != "Ann: first | Ann: second" {
		t.Fatalf("after unlock = %q", got)
	}
}

func runSetup(t *testing.T, dir, baseURL, code string) error {
	t.Helper()
	return setup.Run(context.Background(), setup.Options{ConfigDir: dir, BaseURL: baseURL, Out: io.Discard, Wait: 300 * time.Millisecond, Group: true, Code: code})
}

func runOwnerSetup(t *testing.T, dir, baseURL, code string) error {
	t.Helper()
	return setup.Run(context.Background(), setup.Options{ConfigDir: dir, BaseURL: baseURL, Out: io.Discard, Wait: 300 * time.Millisecond, Owner: true, Code: code})
}

func TestReadReturnsGroupMessageSetupConsumed(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	api.post(-2, "supergroup", "Ann", "said during setup")
	api.post(-7, "supergroup", "Ann", "/connect@news_bot 424242")

	if err := runSetup(t, dir, api.srv.URL, "424242"); err != nil {
		t.Fatal(err)
	}
	if api.pending() != 0 {
		t.Fatal("setup left updates unconfirmed")
	}
	if got := lines(read(t, connect(t, dir, api.srv.URL), map[string]any{"chat": "-2"})); got != "Ann: said during setup" {
		t.Fatalf("got %q", got)
	}
}

func TestReadKeepsConnectForNextSetup(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	api.post(-7, "supergroup", "Ann", "/connect@news_bot 424242")

	if got := lines(read(t, connect(t, dir, api.srv.URL), nil)); got != "" || api.pending() != 0 {
		t.Fatalf("got %q, pending %d", got, api.pending())
	}
	if err := runSetup(t, dir, api.srv.URL, "424242"); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := config.Load(dir); !cfg.Allowed(-7) {
		t.Fatalf("allowed = %+v", cfg.AllowedChats)
	}
	if connects, _ := (store.Store{Dir: dir}).Connects(); len(connects) != 0 {
		t.Fatalf("setup left %d connects", len(connects))
	}
}

func TestReadConcurrentReadersNeitherDropNorDuplicate(t *testing.T) {
	api := newFakeBot(t)
	api.batch = 2
	dir := setupDir(t, group)
	var want []string
	for i := range 20 {
		api.post(-2, "supergroup", "Ann", fmt.Sprint(i))
		want = append(want, "Ann: "+fmt.Sprint(i))
	}

	var wg sync.WaitGroup
	for range 2 {
		call := connect(t, dir, api.srv.URL)
		wg.Go(func() {
			res := call("read_messages", nil)
			if res.IsError || strings.Contains(text(res), "could not be fetched") {
				t.Errorf("read: %s", text(res))
			}
		})
	}
	wg.Wait()
	if got := lines(read(t, connect(t, dir, api.srv.URL), map[string]any{"count": 100})); got != strings.Join(want, " | ") {
		t.Fatalf("got %q", got)
	}
}

func checkOwnerDMs(t *testing.T, api *fakeBot, dir string) {
	t.Helper()
	cfg, _ := config.Load(dir)
	if cfg.Owner == nil || cfg.Owner.ID != 42 {
		t.Fatalf("owner = %+v", cfg.Owner)
	}
	api.post(42, "private", "Jason", "hi bot")
	api.post(43, "private", "Eve", "hi from eve")
	api.post(-2, "supergroup", "Ann", "hello team")
	call := connect(t, dir, api.srv.URL)

	out := read(t, call, nil)
	if got := lines(out); got != "Jason: hi bot | Ann: hello team" {
		t.Fatalf("got %q", got)
	}
	if out.Messages[0].Chat != "42 (Jason)" {
		t.Fatalf("chat = %q", out.Messages[0].Chat)
	}
	if got := lines(read(t, call, map[string]any{"chat": "42"})); got != "Jason: hi bot" {
		t.Fatalf("DM = %q", got)
	}
	if res := call("read_messages", map[string]any{"chat": "43"}); !res.IsError {
		t.Fatal("read a DM from another account")
	}
	if res := call("send_message", map[string]any{"chat": "42", "text": "x"}); !res.IsError {
		t.Fatal("posted to the owner's DM")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "messages.json"))
	if strings.Contains(string(data), "hi from eve") {
		t.Fatal("stored a DM from another account")
	}
}

func TestReadOwnerDMs(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	api.post(42, "private", "Jason", "/connect 424242")
	if err := runOwnerSetup(t, dir, api.srv.URL, "424242"); err != nil {
		t.Fatal(err)
	}
	checkOwnerDMs(t, api, dir)
}

func TestReadOwnerDMConnectConsumedByRead(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	api.post(42, "private", "Jason", "/connect 424242")
	api.post(43, "private", "Eve", "/connect 111111")

	if got := lines(read(t, connect(t, dir, api.srv.URL), nil)); got != "" || api.pending() != 0 {
		t.Fatalf("got %q, pending %d", got, api.pending())
	}
	if err := runOwnerSetup(t, dir, api.srv.URL, "424242"); err != nil {
		t.Fatal(err)
	}
	checkOwnerDMs(t, api, dir)
}

func (f *fakeBot) migrate(from, to int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range []*telegram.Message{
		{Chat: telegram.Chat{ID: from, Type: "group", Title: "T"}, MigrateTo: to},
		{Chat: telegram.Chat{ID: to, Type: "supergroup", Title: "T"}, MigrateFrom: from},
	} {
		f.nextID++
		m.MessageID, m.Date = f.nextID, f.tick()
		f.queue = append(f.queue, telegram.Update{UpdateID: f.nextID, Message: m})
	}
}

func TestReadMigratedGroupKeepsHistory(t *testing.T) {
	for _, batch := range []int{100, 1} {
		t.Run(fmt.Sprint("batch ", batch), func(t *testing.T) {
			api := newFakeBot(t)
			api.batch = batch
			dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
			call := connect(t, dir, api.srv.URL)
			api.post(-5, "group", "Ann", "before")
			read(t, call, map[string]any{"chat": "-5"})

			want := "Ann: before | Bob: first in supergroup | Ann: after"
			if batch > 1 {
				api.post(-1005, "supergroup", "Bob", "first in supergroup")
				api.migrate(-5, -1005)
			} else {
				api.migrate(-5, -1005)
				api.post(-1005, "supergroup", "Bob", "first in supergroup")
			}
			api.post(-1005, "supergroup", "Ann", "after")
			out := read(t, call, map[string]any{"chat": "-5"})
			if got := lines(out); got != want || out.Note != "" {
				t.Fatalf("got %q note %q", got, out.Note)
			}
			if out.Messages[0].Chat != "-1005 (Dota)" {
				t.Fatalf("chat = %q", out.Messages[0].Chat)
			}
			cfg, _ := config.Load(dir)
			if len(cfg.AllowedChats) != 1 || cfg.AllowedChats[0] != (config.Chat{ID: -1005, Title: "Dota", Type: "supergroup", MigratedFrom: -5}) {
				t.Fatalf("allowed = %+v", cfg.AllowedChats)
			}

			api.post(-1005, "supergroup", "Ann", "later")
			if got := lines(read(t, call, map[string]any{"chat": "-1005"})); got != want+" | Ann: later" {
				t.Fatalf("later = %q", got)
			}
			for _, chat := range []string{"-1005", "-5", ""} {
				if res := call("send_message", map[string]any{"chat": chat, "text": "hi"}); res.IsError {
					t.Fatalf("send to %q: %s", chat, text(res))
				}
			}
		})
	}
}

func TestSendMessageToUpgradedGroupMigratesAndRetries(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"}, channel)
	call := connect(t, dir, api.srv.URL)
	api.post(-5, "group", "Ann", "before")
	read(t, call, nil)
	api.mu.Lock()
	api.migrated[-5] = -1005
	api.mu.Unlock()

	res := call("send_message", map[string]any{"chat": "-5", "text": "hi"})
	if res.IsError {
		t.Fatalf("send: %s", text(res))
	}
	if out, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(out), `"chat_id":-1005`) {
		t.Fatalf("out = %s", out)
	}
	if cfg, _ := config.Load(dir); !cfg.Allowed(-1005) || cfg.Allowed(-5) || !cfg.Allowed(-1001) {
		t.Fatalf("allowed = %+v", cfg.AllowedChats)
	}
	if got := lines(read(t, call, map[string]any{"chat": "-5"})); got != "Ann: before | News Bot: hi" {
		t.Fatalf("got %q", got)
	}
	if res := call("send_message", map[string]any{"chat": "-5", "text": "again"}); res.IsError {
		t.Fatalf("send again: %s", text(res))
	}

	api.mu.Lock()
	api.migrated[-1001] = -1002
	api.mu.Unlock()
	if res := call("send_message", map[string]any{"chat": "@news", "text": "x"}); !res.IsError {
		t.Fatal("migrated a channel")
	}
	if cfg, _ := config.Load(dir); !cfg.Allowed(-1001) || cfg.Allowed(-1002) {
		t.Fatalf("allowed = %+v", cfg.AllowedChats)
	}
}

func TestSendMessageMigrationWhileSetupWaitsSaysRetry(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	api.migrated[-5] = -1005
	unlock, err := store.Store{Dir: dir}.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	res := connect(t, dir, api.srv.URL)("send_message", map[string]any{"chat": "-5", "text": "hi"})
	if !res.IsError || !strings.Contains(text(res), "was upgraded to a supergroup with id -1005") || !strings.Contains(text(res), "retry after") {
		t.Fatalf("result = %v %q", res.IsError, text(res))
	}
}

func TestReadMigrationFromChatNotAllowedChangesNothing(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	before, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	api.migrate(-7, -1007)
	api.post(-1007, "supergroup", "Eve", "not allowed")
	api.migrate(-2, -1002)
	api.post(-2, "supergroup", "Ann", "hello team")

	if got := lines(read(t, connect(t, dir, api.srv.URL), nil)); got != "Ann: hello team" {
		t.Fatalf("got %q", got)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "config.json")); string(after) != string(before) {
		t.Fatalf("config changed:\n%s", after)
	}
	if msgs, _ := (store.Store{Dir: dir}).Messages([]int64{-7, -1007}, 10); len(msgs) != 0 {
		t.Fatalf("stored = %+v", msgs)
	}
}
