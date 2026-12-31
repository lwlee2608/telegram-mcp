package tools

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lwlee2608/telegram-mcp/internal/config"
)

func pngData(t *testing.T, width, height int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func jpegData(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestSendPhoto(t *testing.T) {
	api := newFakeBot(t)
	data := pngData(t, 20, 1)
	file := writeFile(t, filepath.Join(t.TempDir(), "2.png"), data)
	var asked []string
	call := connectWith(t, setupDir(t, group), api.srv.URL, answer("accept", &asked), "")
	api.post(-2, "supergroup", "Ann", "hi")
	read(t, call, nil)
	res := call("send_photo", map[string]any{"chat": "-2", "path": file, "caption": "Q3", "reply_to": 1, "quote": "hi"})
	if res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	want := fmt.Sprintf(`-2 2.png %q "Q3" {"message_id":1,"quote":"hi"}`, data)
	if sent := api.sentDocs(); len(sent) != 1 || sent[0] != want {
		t.Fatalf("sent %q", sent)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "Send photo ") || !strings.Contains(asked[0], "to Telegram -2 (Team)?\nAs a reply to message 1.\nQuote: hi\nCaption: Q3") {
		t.Fatalf("asked %q", asked)
	}
	if got := lines(read(t, call, nil)); got != "Ann: hi | News Bot: [photo] Q3" {
		t.Fatalf("got %q", got)
	}
}

func TestSendPhotoMigratedGroup(t *testing.T) {
	api := newFakeBot(t)
	api.migrated[-5] = -1005
	file := writeFile(t, filepath.Join(t.TempDir(), "a.jpg"), jpegData(t))
	var asked []string
	call := connectWith(t, setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"}), api.srv.URL, answer("accept", &asked), "")
	if res := call("send_photo", map[string]any{"path": file}); res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	if sent := api.sentDocs(); len(sent) != 2 || !strings.HasPrefix(sent[1], "-1005 a.jpg ") {
		t.Fatalf("sent %q", sent)
	}
}

func TestSendPhotoRefused(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, group)
	tmp := t.TempDir()
	file := func(name, data string) string { return writeFile(t, filepath.Join(tmp, name), data) }
	ok := file("ok.webp", webpData(512, 512, 100))
	var asked []string
	accepts := connectWith(t, dir, api.srv.URL, answer("accept", &asked), "")
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"chat": "-9", "path": ok}, "not allowed"},
		{map[string]any{"path": ok, "reply_to": 1}, "reply_to needs chat"},
		{map[string]any{"path": file("a.png", "%PDF")}, "not a valid JPEG, PNG or WebP"},
		{map[string]any{"path": file("long.png", pngData(t, 21, 1))}, "21x1 px"},
		{map[string]any{"path": file("large.png", pngData(t, 5001, 5000))}, "5001x5000 px"},
		{map[string]any{"path": file("big.png", pngData(t, 1, 1)+strings.Repeat("x", 10<<20))}, "up to 10 MB"},
		{map[string]any{"path": filepath.Join(dir, "config.json")}, "may hold secrets"},
	} {
		if res := accepts("send_photo", c.args); !res.IsError || !strings.Contains(text(res), c.want) {
			t.Errorf("%v: %v %q, want %q", c.args, res.IsError, text(res), c.want)
		}
	}
	if len(asked) != 0 {
		t.Errorf("asked %q", asked)
	}
	declines := connectWith(t, dir, api.srv.URL, answer("decline", &asked), "")
	if res := declines("send_photo", map[string]any{"path": ok}); !res.IsError || !strings.Contains(text(res), "did not confirm") {
		t.Errorf("declined: %q", text(res))
	}
	t.Setenv(ClientConfirmsEnv, "1")
	pi := connectClient(t, dir, api.srv.URL, nil, "", "pi")
	if res := pi("send_photo", map[string]any{"path": ok}); !res.IsError || !strings.Contains(text(res), "pi package") {
		t.Errorf("old pi hook: %q", text(res))
	}
	if sent := api.sentDocs(); len(sent) != 0 {
		t.Fatalf("sent %q", sent)
	}
	t.Setenv(ClientConfirmsPhotosEnv, "1")
	if res := pi("send_photo", map[string]any{"path": ok}); res.IsError {
		t.Errorf("new pi hook: %q", text(res))
	}
}
