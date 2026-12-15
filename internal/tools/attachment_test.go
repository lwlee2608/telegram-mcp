package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lwlee2608/telegram-mcp/internal/store"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

func (f *fakeBot) postFile(chat int64, from, media string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.queue = append(f.queue, telegram.Update{UpdateID: f.nextID})
	f.raw[f.nextID] = json.RawMessage(fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"date":%d,"chat":{"id":%d,"type":"supergroup","title":"T"},"from":{"id":100,"first_name":%q},%s}}`,
		f.nextID, f.nextID, f.tick(), chat, from, media))
}

func (f *fakeBot) getFileCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.getFiles
}

func attachment(t *testing.T, call func(string, map[string]any) *mcp.CallToolResult, chat string, id int64) GetAttachmentOutput {
	t.Helper()
	res := call("get_attachment", map[string]any{"chat": chat, "message_id": id})
	if res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	var out GetAttachmentOutput
	data, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGetAttachmentDownloadsDocumentAndPhoto(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	api.files["documents/file_1.pdf"] = []byte("%PDF-1.4 report")
	api.files["photos/file_2.jpg"] = []byte("big photo")
	api.postFile(-2, "Ann", `"document":{"file_id":"documents/file_1.pdf","file_name":"../../evil/report.pdf","mime_type":"application/pdf","file_size":15}`)
	api.postFile(-2, "Ann", `"caption":"look","photo":[{"file_id":"photos/small.jpg","file_size":3},{"file_id":"photos/file_2.jpg","file_size":9}]`)
	call := connect(t, dir, api.srv.URL)

	out := read(t, call, nil)
	if got := lines(out); got != "Ann: [document] | Ann: [photo] look" {
		t.Fatalf("got %q", got)
	}
	if a := out.Messages[0].Attachment; a == nil || a.Name != "report.pdf" || a.Size != 15 {
		t.Fatalf("attachment = %+v", a)
	}

	doc := attachment(t, call, "-2", 1)
	want := filepath.Join(cache, "telegram-mcp", "files", "-2", "1", "report.pdf")
	if doc.Path != want || doc.Name != "report.pdf" || doc.MimeType != "application/pdf" || doc.Size != 15 {
		t.Fatalf("doc = %+v", doc)
	}
	if data, _ := os.ReadFile(want); string(data) != "%PDF-1.4 report" {
		t.Fatalf("saved %q", data)
	}

	photo := attachment(t, call, "-2", 2)
	if photo.Name != "file_2.jpg" || photo.MimeType != "image/jpeg" {
		t.Fatalf("photo = %+v", photo)
	}
	if data, _ := os.ReadFile(photo.Path); string(data) != "big photo" {
		t.Fatalf("saved %q", data)
	}
	if again := attachment(t, call, "-2", 1); again.Path != want {
		t.Fatalf("again = %+v", again)
	}
}

func TestSafeName(t *testing.T) {
	long := strings.Repeat("é", 150) + ".pdf"
	for in, want := range map[string]string{
		"../../evil/report.pdf": "report.pdf",
		`C:\x\a b.txt`:          "a b.txt",
		"$(curl x|sh).pdf":      "__curl x_sh_.pdf",
		"`id`\n\"q\".pdf":       "_id___q_.pdf",
		"..":                    "",
		".hidden":               "hidden",
		"报告.pdf":                "报告.pdf",
		"हिंदी रिपोर्ट.pdf":      "हिंदी रिपोर्ट.pdf",
		"re\u0301sume\u0301.pdf": "re\u0301sume\u0301.pdf",
		long:                     strings.Repeat("é", 98) + ".pdf",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGetAttachmentErrors(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	api.post(-2, "supergroup", "Ann", "just text")
	api.postFile(-2, "Ann", `"document":{"file_id":"documents/huge.zip","file_name":"huge.zip","file_size":20971521}`)
	api.postFile(-2, "Ann", `"document":{"file_id":"documents/gone.pdf","file_name":"gone.pdf","file_size":10}`)
	api.postFile(-9, "Eve", `"document":{"file_id":"documents/secret.pdf","file_name":"secret.pdf","file_size":10}`)
	call := connect(t, dir, api.srv.URL)
	read(t, call, nil)
	old := telegram.Message{MessageID: 50, Date: 1, Chat: telegram.Chat{ID: -2, Type: "supergroup"}, Kind: "document"}
	if err := (store.Store{Dir: dir}).Add([]telegram.Update{{Message: &old}}, func(int64) bool { return true }); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		chat string
		id   int64
		want string
	}{
		{"-2", 1, "has no file"},
		{"-2", 50, "send it again"},
		{"-2", 99, "not among the stored messages"},
		{"-9", 4, "not allowed"},
		{"", 1, "chat is required"},
	} {
		res := call("get_attachment", map[string]any{"chat": c.chat, "message_id": c.id})
		if !res.IsError || !strings.Contains(text(res), c.want) {
			t.Errorf("%s %d: %v %q, want %q", c.chat, c.id, res.IsError, text(res), c.want)
		}
	}
	res := call("get_attachment", map[string]any{"chat": "-2", "message_id": 2})
	if !res.IsError || !strings.Contains(text(res), "up to 20 MB") {
		t.Fatalf("huge: %v %q", res.IsError, text(res))
	}
	if n := api.getFileCalls(); n != 0 {
		t.Fatalf("getFile called %d times", n)
	}
	res = call("get_attachment", map[string]any{"chat": "-2", "message_id": 3})
	if !res.IsError || !strings.Contains(text(res), "HTTP 404") || strings.Contains(text(res), token) {
		t.Fatalf("gone: %v %q", res.IsError, text(res))
	}
}
