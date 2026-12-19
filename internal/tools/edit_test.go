package tools

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/store"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

func TestSendAndEditCodeBlocks(t *testing.T) {
	const fenced = "🚀_*<>\n```\na  b\n  😀\n```\nthen\n```\nx\n```"
	const rendered = "🚀_*<>\na  b\n  😀\nthen\nx"
	entities := []telegram.MessageEntity{
		{Type: "pre", Offset: 7, Length: 9},
		{Type: "pre", Offset: 22, Length: 1},
	}
	type request struct {
		ChatID    json.RawMessage           `json:"chat_id"`
		MessageID int64                     `json:"message_id"`
		Text      string                    `json:"text"`
		Entities  []telegram.MessageEntity  `json:"entities"`
		Reply     *telegram.ReplyParameters `json:"reply_parameters"`
	}
	for _, tc := range []struct {
		name, tool, method string
		args               map[string]any
		want               request
	}{
		{"plain send", "send_message", "sendMessage",
			map[string]any{"text": fenced},
			request{ChatID: json.RawMessage(`"-2"`), Text: fenced}},
		{"plain edit", "edit_message", "editMessageText",
			map[string]any{"chat": "-2", "message_id": 7, "text": fenced},
			request{ChatID: json.RawMessage("-2"), MessageID: 7, Text: fenced}},
		{"reply with blocks", "send_message", "sendMessage",
			map[string]any{"chat": "-2", "text": fenced, "code_blocks": true, "reply_to": 3, "quote": "_*<>"},
			request{ChatID: json.RawMessage(`"-2"`), Text: rendered, Entities: entities, Reply: &telegram.ReplyParameters{MessageID: 3, Quote: "_*<>"}}},
		{"edit with blocks", "edit_message", "editMessageText",
			map[string]any{"chat": "-2", "message_id": 7, "text": fenced, "code_blocks": true},
			request{ChatID: json.RawMessage("-2"), MessageID: 7, Text: rendered, Entities: entities}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got request
				dec := json.NewDecoder(r.Body)
				dec.DisallowUnknownFields() // No parse_mode, even with code blocks.
				if err := dec.Decode(&got); err != nil || r.URL.Path != "/bot"+token+"/"+tc.method || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("request %s %+v, want %s %+v: %v", r.URL.Path, got, tc.method, tc.want, err)
				}
				msg := telegram.Message{MessageID: 7, Date: 100, Chat: telegram.Chat{ID: -2}, Text: tc.want.Text}
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": msg})
			}))
			defer api.Close()
			res := connect(t, setupDir(t, group), api.URL)(tc.tool, tc.args)
			var out SendMessageOutput
			b, _ := json.Marshal(res.StructuredContent)
			if res.IsError || json.Unmarshal(b, &out) != nil || out != (SendMessageOutput{MessageID: 7, ChatID: -2, Chat: group.String()}) {
				t.Fatalf("result: %s", text(res))
			}
		})
	}
}

func TestEditChannelRequiresThisBotAndReplacesStoredText(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, channel)
	call := connect(t, dir, api.srv.URL)
	api.post(channel.ID, "channel", "News", "another author")
	read(t, call, nil)
	if res := call("send_message", map[string]any{"text": "old"}); res.IsError {
		t.Fatal(text(res))
	}
	old, ok, err := (store.Store{Dir: dir}).Message(channel.ID, 2)
	if err != nil || !ok {
		t.Fatalf("missing sent message: %v", err)
	}
	var edits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edits.Add(1)
		var p struct {
			ChatID int64 `json:"chat_id"`
			ID     int64 `json:"message_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil || p.ChatID != channel.ID || p.ID != 2 {
			t.Errorf("edit %+v: %v", p, err)
		}
		fmt.Fprintf(w, `{"ok":true,"result":{"chat":{"id":-1001},"message_id":2,"date":%d,"text":"new"}}`, old.Date)
	}))
	defer srv.Close()
	edit := connect(t, dir, srv.URL)
	args := map[string]any{"chat": "@news", "message_id": 1, "text": "new"}
	if res := edit("edit_message", args); !res.IsError {
		t.Fatal("edited another author's post")
	}
	args["message_id"] = 2
	if res := edit("edit_message", args); res.IsError {
		t.Fatal(text(res))
	}
	if got := ids(read(t, call, nil)); got != "another author=1 new=2" {
		t.Fatalf("messages: %s", got)
	}
	t.Setenv(secret.EnvVar, "654321:other")
	if res := edit("edit_message", args); !res.IsError || edits.Load() != 1 {
		t.Fatalf("another bot: %s, calls %d", text(res), edits.Load())
	}
}

func TestPiEditNeedsApprovalHook(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"ok":true,"result":{"chat":{"id":-2},"message_id":7,"date":100,"text":"new"}}`)
	}))
	defer api.Close()
	dir := setupDir(t, group)
	args := map[string]any{"chat": "-2", "message_id": 7, "text": "new"}
	t.Setenv(ClientConfirmsEditsEnv, "")
	for _, tc := range []struct{ name, files string }{{"pi", ""}, {"pi", "1"}, {"legacy", "1"}} {
		t.Setenv(ClientConfirmsEnv, tc.files)
		res := connectClient(t, dir, api.URL, nil, "", tc.name)("edit_message", args)
		if !res.IsError || !strings.Contains(text(res), "reload pi") || calls.Load() != 0 {
			t.Fatalf("%+v: %s, calls %d", tc, text(res), calls.Load())
		}
	}
	t.Setenv(ClientConfirmsEditsEnv, "1")
	res := connectClient(t, dir, api.URL, nil, "", "pi")("edit_message", args)
	if res.IsError || calls.Load() != 1 {
		t.Fatalf("updated pi: %s, calls %d", text(res), calls.Load())
	}
}

func TestInvalidEditsCallNothing(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected call: %s", r.URL.Path) }))
	defer api.Close()
	call := connect(t, setupOwnerDir(t, group), api.URL)
	for _, args := range []map[string]any{
		{"chat": "", "message_id": 1, "text": "x"},
		{"chat": "-2", "message_id": 1, "text": ""},
		{"chat": "-9", "message_id": 1, "text": "x"},
		{"chat": "42", "message_id": 1, "text": "x"},
		{"chat": "-2", "message_id": 0, "text": "x"},
		{"chat": "-2", "message_id": -1, "text": "x"},
		{"chat": "-2", "message_id": 1, "text": "```\nfoo", "code_blocks": true},
	} {
		if res := call("edit_message", args); !res.IsError {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, bad := range []string{"```go\na()\n```\nmiddle\n```go\nb()\n```", "  ```\nx\n  ```"} {
		args := map[string]any{"text": bad, "code_blocks": true}
		if res := call("send_message", args); !res.IsError || !strings.Contains(text(res), "line 1") {
			t.Fatalf("malformed fences: %s", text(res))
		}
		args["chat"], args["message_id"] = "-2", 1
		if res := call("edit_message", args); !res.IsError || !strings.Contains(text(res), "line 1") {
			t.Fatalf("malformed fences: %s", text(res))
		}
	}
	if res := call("send_message", map[string]any{"text": "```\n```", "code_blocks": true}); !res.IsError {
		t.Fatal("accepted an empty block")
	}
}

func TestEditFailureAndMigration(t *testing.T) {
	dir := setupDir(t, config.Chat{ID: -5, Type: "group"})
	st := store.Store{Dir: dir}
	if err := st.AddSent(telegram.Message{MessageID: 1, Date: 100, Chat: telegram.Chat{ID: -5}, Text: "old"}, 123456); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"ok":false,"error_code":400,"description":"message can't be edited"}`)
			return
		}
		fmt.Fprint(w, `{"ok":false,"error_code":400,"parameters":{"migrate_to_chat_id":-1005}}`)
	}))
	defer api.Close()
	call := connect(t, dir, api.URL)
	args := map[string]any{"chat": "-5", "message_id": 1, "text": "new"}
	if res := call("edit_message", args); !res.IsError || !strings.Contains(text(res), "can't be edited") {
		t.Fatalf("result: %s", text(res))
	}
	if m, ok, err := st.Message(-5, 1); err != nil || !ok || m.Text != "old" {
		t.Fatalf("stored: %+v, %v", m, err)
	}
	if res := call("edit_message", args); !res.IsError || !strings.Contains(text(res), "nothing was edited") {
		t.Fatalf("result: %s", text(res))
	}
	for _, chat := range []string{"-5", "-1005"} {
		args["chat"] = chat
		if res := call("edit_message", args); !res.IsError || !strings.Contains(text(res), "read its messages again") {
			t.Fatalf("old id via %s: %s", chat, text(res))
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("calls: %d", calls.Load())
	}
}
