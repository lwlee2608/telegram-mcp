package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/config"
)

func (f *fakeBot) sendFile(w http.ResponseWriter, r *http.Request, field string) {
	file, header, err := r.FormFile(field)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	data, _ := io.ReadAll(file)
	chat, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, fmt.Sprintf("%d %s %q %q %s", chat, header.Filename, data, r.FormValue("caption"), r.FormValue("reply_parameters")))
	if to := f.migrated[chat]; to != 0 {
		fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":%d}}`, to)
		return
	}
	sent := fmt.Sprintf(`{"file_id":"documents/sent","file_name":%q,"file_size":%d}`, header.Filename, len(data))
	if field == "photo" {
		sent = `[{"file_id":"photos/sent.jpg"}]`
	}
	f.nextID++
	fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d,"date":%d,"chat":{"id":%d,"type":"supergroup"},"from":{"id":1,"first_name":"News Bot"},"caption":%q,%q:%s}}`,
		f.nextID, f.tick(), chat, r.FormValue("caption"), field, sent)
}

func (f *fakeBot) sentDocs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func answer(action string, asked *[]string) *mcp.ClientOptions {
	return &mcp.ClientOptions{ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		*asked = append(*asked, req.Params.Message)
		return &mcp.ElicitResult{Action: action}, nil
	}}
}

func writeFile(t *testing.T, path, data string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSendDocument(t *testing.T) {
	for _, version := range []string{"", "2025-11-25"} {
		t.Run("version "+version, func(t *testing.T) {
			api := newFakeBot(t)
			dir := setupDir(t, group)
			report := writeFile(t, filepath.Join(t.TempDir(), "report.pdf"), "%PDF")
			var asked []string
			call := connectWith(t, dir, api.srv.URL, answer("accept", &asked), version)
			api.post(-2, "supergroup", "Ann", "hi")
			read(t, call, nil)

			res := call("send_document", map[string]any{"chat": "-2", "path": report, "caption": "Q3", "reply_to": 1})
			if res.IsError {
				t.Fatalf("error: %q", text(res))
			}
			if want := []string{`-2 report.pdf "%PDF" "Q3" {"message_id":1}`}; fmt.Sprint(api.sentDocs()) != fmt.Sprint(want) {
				t.Fatalf("sent %q", api.sentDocs())
			}
			if len(asked) != 1 || !strings.Contains(asked[0], report+" (0.0 KB) to Telegram -2 (Team)") || !strings.Contains(asked[0], "reply to message 1") || !strings.Contains(asked[0], "Caption: Q3") {
				t.Fatalf("asked %q", asked)
			}
			if got := lines(read(t, call, nil)); got != "Ann: hi | News Bot: [document] Q3" {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestSendDocumentMigratedGroup(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	api.migrated[-5] = -1005
	report := writeFile(t, filepath.Join(t.TempDir(), "a.txt"), "hello")
	var asked []string
	call := connectWith(t, dir, api.srv.URL, answer("accept", &asked), "")
	if res := call("send_document", map[string]any{"path": report}); res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	if sent := api.sentDocs(); len(sent) != 2 || sent[1] != `-1005 a.txt "hello" "" ` {
		t.Fatalf("sent %q", sent)
	}
}

func TestSendDocumentChangedDuringDialog(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	report := writeFile(t, filepath.Join(t.TempDir(), "log.txt"), "first lines")
	call := connectWith(t, dir, api.srv.URL, &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		writeFile(t, report, "short")
		return &mcp.ElicitResult{Action: "accept"}, nil
	}}, "2025-11-25")
	res := call("send_document", map[string]any{"chat": "-2", "path": report})
	if !res.IsError || !strings.Contains(text(res), "changed while the user looked") {
		t.Fatalf("%v %q", res.IsError, text(res))
	}
	if sent := api.sentDocs(); len(sent) != 0 {
		t.Fatalf("sent %q", sent)
	}
}

func TestSendDocumentRefused(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	home := t.TempDir()
	t.Setenv("HOME", home)
	ok := writeFile(t, filepath.Join(home, "docs", "ok.txt"), "fine")
	key := writeFile(t, filepath.Join(home, ".ssh", "id_ed25519"), "secret")
	netrc := writeFile(t, filepath.Join(home, ".netrc"), "secret")
	link := filepath.Join(home, "docs", "link.txt")
	if err := os.Symlink(key, link); err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(home, ".SSH", "id_ed25519")
	empty := writeFile(t, filepath.Join(home, "docs", "empty.txt"), "")
	big := filepath.Join(home, "docs", "big.bin")
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, 50<<20+1); err != nil {
		t.Fatal(err)
	}

	var asked []string
	declines := connectWith(t, dir, api.srv.URL, answer("decline", &asked), "")
	accepts := connectWith(t, dir, api.srv.URL, answer("accept", &asked), "")
	noDialog := connect(t, dir, api.srv.URL)
	for _, c := range []struct {
		call func(string, map[string]any) *mcp.CallToolResult
		path string
		want string
	}{
		{declines, ok, "did not confirm"},
		{noDialog, ok, "needs a client that supports MCP elicitation"},
		{accepts, key, "may hold secrets"},
		{accepts, netrc, "may hold secrets"},
		{accepts, link, "may hold secrets"},
		{accepts, upper, "may hold secrets"},
		{accepts, filepath.Join(dir, "config.json"), "may hold secrets"},
		{accepts, filepath.Join(home, "docs"), "not a regular file"},
		{accepts, empty, "is empty"},
		{accepts, big, "up to 50 MB"},
		{accepts, "docs/ok.txt", "not absolute"},
	} {
		if _, err := os.Stat(c.path); c.path == upper && err != nil {
			continue
		}
		res := c.call("send_document", map[string]any{"chat": "-2", "path": c.path})
		if !res.IsError || !strings.Contains(text(res), c.want) {
			t.Errorf("%s: %v %q, want %q", c.path, res.IsError, text(res), c.want)
		}
	}
	if sent := api.sentDocs(); len(sent) != 0 {
		t.Fatalf("sent %q", sent)
	}
	if len(asked) != 1 {
		t.Fatalf("asked %q", asked)
	}

	t.Setenv(ClientConfirmsEnv, "1")
	if res := noDialog("send_document", map[string]any{"chat": "-2", "path": ok}); res.IsError {
		t.Fatalf("client confirms: %q", text(res))
	}
	if sent := api.sentDocs(); len(sent) != 1 {
		t.Fatalf("sent %q", sent)
	}
}

func TestSendDocumentStoresFile(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	t.Setenv(ClientConfirmsEnv, "1")
	report := writeFile(t, filepath.Join(t.TempDir(), "r.pdf"), "%PDF")
	call := connect(t, dir, api.srv.URL)
	res := call("send_document", map[string]any{"path": report})
	var out SendMessageOutput
	data, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(data, &out)
	if a := read(t, call, nil).Messages[0].Attachment; a == nil || a.Name != "r.pdf" || a.Size != 4 || out.MessageID != 1 {
		t.Fatalf("attachment %+v, out %+v", a, out)
	}
}
