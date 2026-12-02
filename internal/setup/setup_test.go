package setup

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const token = "123456:AAH-abcdefghijklmnopqrstuvwxyz_0123"

func post(id int64, typ string) telegram.Update {
	return telegram.Update{ChannelPost: &telegram.Message{Chat: telegram.Chat{ID: id, Type: typ, Title: "T"}}}
}

func member(id int64, status string) telegram.Update {
	return telegram.Update{MyChatMember: &telegram.ChatMemberUpdated{
		Chat:          telegram.Chat{ID: id, Type: "channel", Title: "T"},
		NewChatMember: telegram.ChatMember{Status: status},
	}}
}

func TestChannels(t *testing.T) {
	cases := []struct {
		name    string
		updates []telegram.Update
		want    []int64
	}{
		{"none", nil, nil},
		{"channel post", []telegram.Update{post(-1, "channel")}, []int64{-1}},
		{"bot made admin", []telegram.Update{member(-1, "administrator")}, []int64{-1}},
		{"group ignored", []telegram.Update{post(-1, "supergroup")}, nil},
		{"removed after post", []telegram.Update{post(-1, "channel"), member(-1, "left")}, nil},
		{"re-added", []telegram.Update{member(-1, "kicked"), member(-1, "administrator")}, []int64{-1}},
		{"dedup, keeps order", []telegram.Update{post(-2, "channel"), post(-1, "channel"), post(-2, "channel")}, []int64{-2, -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Channels(tc.updates)
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i].ID != tc.want[i] {
					t.Fatalf("got %+v, want %v", got, tc.want)
				}
			}
		})
	}
}

func fakeAPI(t *testing.T, updates string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"username":"news_bot"}}`))
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			_, _ = w.Write([]byte(`{"ok":true,"result":` + updates + `}`))
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun(t *testing.T) {
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	dir := t.TempDir()
	srv := fakeAPI(t, `[{"update_id":1,"channel_post":{"message_id":5,"chat":{"id":-1001,"type":"channel","title":"News","username":"news"}}}]`)
	var out bytes.Buffer

	err := Run(context.Background(), Options{ConfigDir: dir, BaseURL: srv.URL, Out: &out,
		ReadToken: func() (string, error) { return token, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), token) {
		t.Fatalf("token printed: %s", out.String())
	}
	if got, _ := (secret.Store{Dir: dir}).Load(); got != token {
		t.Fatalf("stored token = %q", got)
	}
	cfg, _ := config.Load(dir)
	if len(cfg.AllowedChats) != 1 || cfg.AllowedChats[0].Username != "news" {
		t.Fatalf("config = %+v", cfg)
	}

	out.Reset()
	err = Run(context.Background(), Options{ConfigDir: dir, BaseURL: srv.URL, Out: &out,
		ReadToken: func() (string, error) { return "", nil }})
	if err != nil {
		t.Fatalf("re-run with stored token: %v", err)
	}
	if strings.Contains(out.String(), "saved") || strings.Contains(out.String(), "added") {
		t.Fatalf("re-run output: %s", out.String())
	}
}

func TestRunRejectsNonToken(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()

	err := Run(context.Background(), Options{ConfigDir: t.TempDir(), BaseURL: srv.URL, Out: &bytes.Buffer{},
		ReadToken: func() (string, error) { return "my-secret-password", nil }})
	if err == nil || strings.Contains(err.Error(), "my-secret-password") {
		t.Fatalf("err = %v", err)
	}
	if called {
		t.Fatal("non-token sent to the network")
	}
}

func TestRunNoChannelKeepsToken(t *testing.T) {
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	dir := t.TempDir()
	srv := fakeAPI(t, `[]`)

	err := Run(context.Background(), Options{ConfigDir: dir, BaseURL: srv.URL, Out: &bytes.Buffer{},
		ReadToken: func() (string, error) { return token, nil }})
	if err == nil || !strings.Contains(err.Error(), "@news_bot") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := (secret.Store{Dir: dir}).Load(); got != token {
		t.Fatalf("token not kept: %q", got)
	}
}
