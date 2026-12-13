package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/store"
)

var owner = config.Chat{ID: 42, Title: "Jason", Type: "private"}

func setupOwnerDir(t *testing.T, chats ...config.Chat) string {
	t.Helper()
	dir := setupDir(t, chats...)
	if err := config.Save(dir, config.Config{AllowedChats: chats, Owner: &owner}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (f *fakeBot) reactCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reacts)
}

func ids(out ReadMessagesOutput) string {
	var b []string
	for _, m := range out.Messages {
		b = append(b, fmt.Sprintf("%s=%d", m.Text, m.ID))
	}
	return strings.Join(b, " ")
}

func TestReactSetsAndClearsReaction(t *testing.T) {
	api := newFakeBot(t)
	dir := setupOwnerDir(t, group)
	api.post(-2, "supergroup", "Ann", "hello team")
	api.post(42, "private", "Jason", "hi bot")
	call := connect(t, dir, api.srv.URL)

	if got := ids(read(t, call, nil)); got != "hello team=1 hi bot=2" {
		t.Fatalf("ids = %q", got)
	}
	res := call("react_to_message", map[string]any{"chat": "42", "message_id": 2, "emoji": "👍"})
	if res.IsError {
		t.Fatalf("react: %s", text(res))
	}
	if out, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(out), `"chat_id":42`) {
		t.Fatalf("out = %s", out)
	}
	if res := call("react_to_message", map[string]any{"chat": "42", "message_id": 2}); res.IsError {
		t.Fatalf("clear: %s", text(res))
	}
	if res := call("react_to_message", map[string]any{"chat": "-2", "message_id": 1, "emoji": "🔥"}); res.IsError {
		t.Fatalf("react in group: %s", text(res))
	}
	want := []string{`42 2 [{"type":"emoji","emoji":"👍"}]`, `42 2 []`, `-2 1 [{"type":"emoji","emoji":"🔥"}]`}
	if got := api.reactCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %q", got)
	}
	if res := call("send_message", map[string]any{"chat": "42", "text": "x"}); !res.IsError {
		t.Fatal("posted to the owner's DM")
	}
}

func TestReactOutsideReadableChatsCallsNothing(t *testing.T) {
	api := newFakeBot(t)
	dir := setupOwnerDir(t, group)
	call := connect(t, dir, api.srv.URL)

	for _, args := range []map[string]any{
		{"chat": "-9", "message_id": 1, "emoji": "👍"},
		{"chat": "43", "message_id": 1, "emoji": "👍"},
		{"message_id": 1, "emoji": "👍"},
	} {
		if res := call("react_to_message", args); !res.IsError {
			t.Fatalf("reacted with %v", args)
		}
	}
	if got := api.reactCalls(); len(got) != 0 {
		t.Fatalf("calls = %q", got)
	}
}

func TestReactInUpgradedGroupRecordsUpgradeAndDoesNotRetry(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	call := connect(t, dir, api.srv.URL)
	api.post(-5, "group", "Ann", "before")
	read(t, call, nil)
	api.mu.Lock()
	api.migrated[-5] = -1005
	api.mu.Unlock()

	res := call("react_to_message", map[string]any{"chat": "-5", "message_id": 1, "emoji": "👍"})
	if !res.IsError || !strings.Contains(text(res), "no reaction was set") || !strings.Contains(text(res), "-1005") {
		t.Fatalf("result = %v %q", res.IsError, text(res))
	}
	if got := api.reactCalls(); len(got) != 1 {
		t.Fatalf("calls = %q", got)
	}
	if cfg, _ := config.Load(dir); !cfg.Allowed(-1005) || cfg.Allowed(-5) {
		t.Fatalf("allowed = %+v", cfg.AllowedChats)
	}

	for _, chat := range []string{"-5", "-1005"} {
		if res := call("react_to_message", map[string]any{"chat": chat, "message_id": 1, "emoji": "👍"}); !res.IsError || !strings.Contains(text(res), "read its messages again") {
			t.Fatalf("old message reacted via %s: %v %q", chat, res.IsError, text(res))
		}
	}
	if got := api.reactCalls(); len(got) != 1 {
		t.Fatalf("calls after old message = %q", got)
	}
	if res := call("react_to_message", map[string]any{"chat": "-1005", "message_id": 3, "emoji": "👍"}); res.IsError {
		t.Fatalf("react in supergroup: %s", text(res))
	}
}

func TestReadHidesIDsFromBeforeUpgrade(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	call := connect(t, dir, api.srv.URL)
	api.post(-5, "group", "Ann", "before")
	if got := ids(read(t, call, nil)); got != "before=1" {
		t.Fatalf("ids = %q", got)
	}
	api.migrate(-5, -1005)
	api.post(-1005, "supergroup", "Ann", "after")
	if got := ids(read(t, call, nil)); got != "before=0 after=4" {
		t.Fatalf("ids = %q", got)
	}
}

func TestReadHidesIDsInUpgradedGroupsOfOldStore(t *testing.T) {
	api := newFakeBot(t)
	dir := setupOwnerDir(t, config.Chat{ID: -1005, Title: "Dota", Type: "supergroup", MigratedFrom: -5}, group)
	old := `{"chats":{"-1005":[{"id":7,"date":100,"text":"old group"},{"id":2,"date":200,"text":"supergroup"}],"-2":[{"id":9,"date":300,"text":"team"}],"42":[{"id":5,"date":400,"text":"dm"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "messages.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	call := connect(t, dir, api.srv.URL)

	want := "old group=0 supergroup=0 team=9 dm=5"
	if got := ids(read(t, call, nil)); got != want {
		t.Fatalf("ids = %q", got)
	}
	api.post(-1005, "supergroup", "Ann", "new")
	if got := ids(read(t, call, nil)); got != want+" new=1" {
		t.Fatalf("ids = %q", got)
	}
}

func TestReactUpgradeWhileSetupWaitsSaysNoReaction(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	api.migrated[-5] = -1005
	unlock, err := store.Store{Dir: dir}.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	res := connect(t, dir, api.srv.URL)("react_to_message", map[string]any{"chat": "-5", "message_id": 1, "emoji": "👍"})
	if !res.IsError || !strings.Contains(text(res), "no reaction was set") || !strings.Contains(text(res), "retry after") {
		t.Fatalf("result = %v %q", res.IsError, text(res))
	}
	if got := api.reactCalls(); len(got) != 1 {
		t.Fatalf("calls = %q", got)
	}
}

func (f *fakeBot) replyCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.replies)
}

func TestSendReplyQuotesMessage(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	api.post(-2, "supergroup", "Ann", "is it live in uat?")
	call := connect(t, dir, api.srv.URL)
	read(t, call, nil)

	if res := call("send_message", map[string]any{"chat": "-2", "text": "yes", "reply_to": 1, "quote": "live in uat?"}); res.IsError {
		t.Fatalf("reply: %s", text(res))
	}
	if res := call("send_message", map[string]any{"chat": "-2", "text": "plain"}); res.IsError {
		t.Fatalf("plain: %s", text(res))
	}
	if res := call("send_message", map[string]any{"chat": "-2", "text": "x", "quote": "live"}); !res.IsError || !strings.Contains(text(res), "needs reply_to") {
		t.Fatalf("quote without reply_to: %v %q", res.IsError, text(res))
	}
	if res := call("send_message", map[string]any{"text": "x", "reply_to": 1}); !res.IsError || !strings.Contains(text(res), "needs chat") {
		t.Fatalf("reply_to without chat: %v %q", res.IsError, text(res))
	}
	for _, id := range []int{0, -1} {
		if res := call("send_message", map[string]any{"chat": "-2", "text": "x", "reply_to": id}); !res.IsError {
			t.Fatalf("posted with reply_to %d", id)
		}
	}
	want := []string{`{"message_id":1,"quote":"live in uat?"}`, ``}
	if got := api.replyCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls = %q", got)
	}
}

func TestSendReplyInUpgradedGroupPostsNothing(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	call := connect(t, dir, api.srv.URL)
	api.post(-5, "group", "Ann", "before")
	read(t, call, nil)
	api.mu.Lock()
	api.migrated[-5] = -1005
	api.mu.Unlock()

	res := call("send_message", map[string]any{"chat": "-5", "text": "hi", "reply_to": 1})
	if !res.IsError || !strings.Contains(text(res), "nothing was posted") || !strings.Contains(text(res), "-1005") {
		t.Fatalf("result = %v %q", res.IsError, text(res))
	}
	if got := api.replyCalls(); len(got) != 1 {
		t.Fatalf("calls = %q", got)
	}
	if cfg, _ := config.Load(dir); !cfg.Allowed(-1005) || cfg.Allowed(-5) {
		t.Fatalf("allowed = %+v", cfg.AllowedChats)
	}

	for _, chat := range []string{"-5", "-1005"} {
		if res := call("send_message", map[string]any{"chat": chat, "text": "hi", "reply_to": 1}); !res.IsError || !strings.Contains(text(res), "read its messages again") {
			t.Fatalf("replied to old message via %s: %v %q", chat, res.IsError, text(res))
		}
	}
	if got := api.replyCalls(); len(got) != 1 {
		t.Fatalf("calls after old message = %q", got)
	}
}
