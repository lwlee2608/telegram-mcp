package tools

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lwlee2608/telegram-mcp/internal/config"
)

func (f *fakeBot) sendSticker(w http.ResponseWriter, r *http.Request) {
	var p struct {
		ChatID  string `json:"chat_id"`
		Sticker string
	}
	if file, header, err := r.FormFile("sticker"); err == nil {
		data, _ := io.ReadAll(file)
		p.ChatID, p.Sticker = r.FormValue("chat_id"), fmt.Sprintf("%s:%d", header.Filename, len(data))
	} else {
		_ = json.NewDecoder(r.Body).Decode(&p)
	}
	chat, _ := strconv.ParseInt(p.ChatID, 10, 64)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, p.ChatID+" "+p.Sticker)
	if to := f.migrated[chat]; to != 0 {
		fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":%d}}`, to)
		return
	}
	f.nextID++
	fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d,"date":%d,"chat":{"id":%d,"type":"supergroup"},"from":{"id":1,"first_name":"News Bot"},"sticker":{"file_id":"sent"}}}`, f.nextID, f.tick(), chat)
}

func webpData(width, height, size int) string {
	b := make([]byte, size)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(size-8))
	copy(b[8:], "WEBPVP8L")
	binary.LittleEndian.PutUint32(b[16:], uint32(size-20))
	b[20] = 0x2f
	binary.LittleEndian.PutUint32(b[21:], uint32(width-1)|uint32(height-1)<<14)
	copy(b[25:], "\x88\x88\x08") // five one-symbol Huffman codes: a single-color image
	return string(b)
}

func animatedWebp(width, height int) string {
	b := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x02\x00\x00\x00")
	b = append(b, byte(width-1), byte((width-1)>>8), 0, byte(height-1), byte((height-1)>>8), 0)
	b = append(b, "ANIM\x06\x00\x00\x00\x00\x00\x00\x00\x00\x00ANMF\x10\x00\x00\x00"...)
	b = append(b, make([]byte, 16)...)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	return string(b)
}

func TestSendStickerFromPack(t *testing.T) {
	api := newFakeBot(t)
	call := connect(t, setupDir(t, group), api.srv.URL)
	res := call("get_sticker_set", map[string]any{"name": "Rei"})
	if want := `{"stickers":[{"emoji":"🎄","file_id":"CAAC-1_x"}]}`; res.IsError || text(res) != want {
		t.Fatalf("got %q", text(res))
	}
	res = call("send_sticker", map[string]any{"chat": "-2", "file_id": "CAAC-1_x"})
	if res.IsError || !strings.Contains(text(res), `"message_id":1`) {
		t.Fatalf("got %q", text(res))
	}
	if sent := api.sentDocs(); fmt.Sprint(sent) != "[-2 CAAC-1_x]" {
		t.Fatalf("sent %q", sent)
	}
	if got := lines(read(t, call, nil)); got != "News Bot: [sticker]" {
		t.Fatalf("got %q", got)
	}
}

func TestSendStickerFileToMigratedGroup(t *testing.T) {
	api := newFakeBot(t)
	dir := setupDir(t, config.Chat{ID: -5, Title: "Dota", Type: "group"})
	api.migrated[-5] = -1005
	file := writeFile(t, filepath.Join(t.TempDir(), "rei.webp"), webpData(512, 300, 100))
	var asked []string
	call := connectWith(t, dir, api.srv.URL, answer("accept", &asked), "")
	if res := call("send_sticker", map[string]any{"path": file}); res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	if sent := api.sentDocs(); fmt.Sprint(sent) != "[-5 rei.webp:100 -1005 rei.webp:100]" {
		t.Fatalf("sent %q", sent)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "Send sticker ") || !strings.Contains(asked[0], "rei.webp (0.1 KB) to Telegram -5 (Dota)?") {
		t.Fatalf("asked %q", asked)
	}
}

func TestSendStickerRefused(t *testing.T) {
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
		{map[string]any{}, "either file_id or path"},
		{map[string]any{"file_id": "a", "path": ok}, "either file_id or path"},
		{map[string]any{"file_id": "https://example.com/a.webp"}, "not a Telegram file id"},
		{map[string]any{"chat": "-9", "file_id": "a"}, "not allowed"},
		{map[string]any{"path": file("a.png", "\x89PNG")}, "not a valid static .webp"},
		{map[string]any{"path": file("animated.webp", animatedWebp(512, 512))}, "not a valid static .webp"},
		{map[string]any{"path": file("cut.webp", webpData(512, 512, 100)[:26])}, "not a valid static .webp"},
		{map[string]any{"path": file("small.webp", webpData(300, 300, 100))}, "300x300 px"},
		{map[string]any{"path": file("wide.webp", webpData(600, 512, 100))}, "600x512 px"},
		{map[string]any{"path": file("big.webp", webpData(512, 512, 512<<10+1))}, "up to 512 KB"},
		{map[string]any{"path": filepath.Join(dir, "config.json")}, "may hold secrets"},
	} {
		if res := accepts("send_sticker", c.args); !res.IsError || !strings.Contains(text(res), c.want) {
			t.Errorf("%v: %v %q, want %q", c.args, res.IsError, text(res), c.want)
		}
	}
	if len(asked) != 0 {
		t.Errorf("asked %q", asked)
	}
	declines := connectWith(t, dir, api.srv.URL, answer("decline", &asked), "")
	if res := declines("send_sticker", map[string]any{"path": ok}); !res.IsError || !strings.Contains(text(res), "did not confirm") {
		t.Errorf("declined: %q", text(res))
	}
	pi := connectClient(t, dir, api.srv.URL, nil, "", "pi")
	if res := pi("send_sticker", map[string]any{"file_id": "a"}); !res.IsError || !strings.Contains(text(res), "pi package") {
		t.Errorf("old pi hook: %q", text(res))
	}
	if sent := api.sentDocs(); len(sent) != 0 {
		t.Fatalf("sent %q", sent)
	}
	t.Setenv(ClientConfirmsStickersEnv, "1")
	if res := pi("send_sticker", map[string]any{"file_id": "a"}); res.IsError {
		t.Errorf("new pi hook: %q", text(res))
	}
}
