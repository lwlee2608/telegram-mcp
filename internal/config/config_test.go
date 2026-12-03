package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var (
	news = Chat{ID: -1001, Title: "News", Username: "News"}
	priv = Chat{ID: -1002, Title: "Private"}
)

func TestResolve(t *testing.T) {
	one := Config{AllowedChats: []Chat{news}}
	two := Config{AllowedChats: []Chat{news, priv}}

	cases := []struct {
		name string
		cfg  Config
		chat string
		want int64
		err  string
	}{
		{"empty allowlist", Config{}, "@news", 0, "no allowed chats"},
		{"omitted, one allowed", one, "", news.ID, ""},
		{"omitted, two allowed", two, "", 0, "chat is required"},
		{"username any case", two, "@NEWS", news.ID, ""},
		{"username without @", two, "news", news.ID, ""},
		{"numeric id", two, "-1002", priv.ID, ""},
		{"not allowed", two, "@other", 0, "not allowed"},
		{"chat without username not matched by empty", two, "@", 0, "not allowed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.cfg.Resolve(tc.chat)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || got.ID != tc.want {
				t.Fatalf("got %+v, %v; want id %d", got, err, tc.want)
			}
		})
	}
}

func TestAdd(t *testing.T) {
	cfg := Config{AllowedChats: []Chat{news}}
	renamed := Chat{ID: news.ID, Title: "News 2"}

	added := cfg.Add(renamed, priv)
	if len(added) != 1 || added[0].ID != priv.ID {
		t.Fatalf("added = %+v", added)
	}
	if len(cfg.AllowedChats) != 2 || cfg.AllowedChats[0].Title != "News 2" {
		t.Fatalf("chats = %+v", cfg.AllowedChats)
	}

	cfg = Config{AllowedChats: []Chat{{ID: -1005, Type: "supergroup", MigratedFrom: -5}}}
	cfg.Add(Chat{ID: -1005, Title: "Dota", Type: "supergroup"})
	if cfg.AllowedChats[0].MigratedFrom != -5 || cfg.AllowedChats[0].Title != "Dota" {
		t.Fatalf("chats = %+v", cfg.AllowedChats)
	}
}

func TestSaveLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "telegram-mcp")

	cfg, err := Load(dir)
	if err != nil || len(cfg.AllowedChats) != 0 {
		t.Fatalf("missing file: %+v, %v", cfg, err)
	}

	if err := Save(dir, Config{AllowedChats: []Chat{news}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, fileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v", info, err)
	}
	cfg, err = Load(dir)
	if err != nil || len(cfg.AllowedChats) != 1 || cfg.AllowedChats[0] != news {
		t.Fatalf("loaded %+v, %v", cfg, err)
	}
}
