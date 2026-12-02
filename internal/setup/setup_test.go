package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const (
	token      = "123456:AAH-abcdefghijklmnopqrstuvwxyz_0123"
	otherToken = "654321:AAH-zyxwvutsrqponmlkjihgfedcba_9876"
)

var other = telegram.Update{}

func member(id int64, status string) telegram.Update {
	return memberIn(id, "channel", status)
}

func memberIn(id int64, typ, status string) telegram.Update {
	return telegram.Update{MyChatMember: &telegram.ChatMemberUpdated{
		Chat:          telegram.Chat{ID: id, Type: typ, Title: "T"},
		NewChatMember: telegram.ChatMember{Status: status},
	}}
}

func TestChats(t *testing.T) {
	cases := []struct {
		name    string
		updates []telegram.Update
		want    []int64
	}{
		{"none", nil, nil},
		{"other update ignored (e.g. channel post)", []telegram.Update{other}, nil},
		{"bot made admin", []telegram.Update{member(-1, "administrator")}, []int64{-1}},
		{"bot joined as member only", []telegram.Update{member(-1, "member")}, nil},
		{"group member", []telegram.Update{memberIn(-1, "group", "member")}, []int64{-1}},
		{"supergroup admin", []telegram.Update{memberIn(-1, "supergroup", "administrator")}, []int64{-1}},
		{"group restricted", []telegram.Update{memberIn(-1, "supergroup", "restricted")}, nil},
		{"group left", []telegram.Update{memberIn(-1, "group", "member"), memberIn(-1, "group", "left")}, nil},
		{"private chat ignored", []telegram.Update{memberIn(1, "private", "member")}, nil},
		{"removed after add", []telegram.Update{member(-1, "administrator"), member(-1, "left")}, nil},
		{"re-added", []telegram.Update{member(-1, "kicked"), member(-1, "administrator")}, []int64{-1}},
		{"dedup, keeps order", []telegram.Update{member(-2, "administrator"), member(-1, "administrator"), member(-2, "administrator")}, []int64{-2, -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Chats(tc.updates)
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

type fakeAPI struct {
	mu       sync.Mutex
	queue    []telegram.Update
	onWait   []telegram.Update
	tokens   []string
	nextID   int64
	srv      *httptest.Server
	waitHit  bool
	conflict bool
}

func newFakeAPI(t *testing.T, queue, onWait []telegram.Update) *fakeAPI {
	f := &fakeAPI{}
	for _, u := range queue {
		f.push(&f.queue, u)
	}
	f.onWait = onWait
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) push(list *[]telegram.Update, u telegram.Update) {
	f.nextID++
	u.UpdateID = f.nextID
	*list = append(*list, u)
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = append(f.tokens, strings.Split(r.URL.Path, "/")[1])

	if strings.HasSuffix(r.URL.Path, "/getMe") {
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"username":"news_bot"}}`))
		return
	}

	var p struct{ Offset, Timeout int64 }
	_ = json.NewDecoder(r.Body).Decode(&p)
	var kept []telegram.Update
	for _, u := range f.queue {
		if u.UpdateID >= p.Offset {
			kept = append(kept, u)
		}
	}
	f.queue = kept
	if f.conflict && p.Timeout > 0 {
		_, _ = w.Write([]byte(`{"ok":false,"error_code":409,"description":"Conflict: terminated by other getUpdates request"}`))
		return
	}
	if len(f.queue) == 0 && p.Timeout > 0 {
		f.waitHit = true
		for _, u := range f.onWait {
			f.push(&f.queue, u)
		}
		f.onWait = nil
		if len(f.queue) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	data, _ := json.Marshal(f.queue)
	_, _ = w.Write([]byte(`{"ok":true,"result":` + string(data) + `}`))
}

func (f *fakeAPI) waited() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waitHit
}

func (f *fakeAPI) pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queue)
}

func (f *fakeAPI) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.tokens)
}

type run struct {
	out    bytes.Buffer
	opened []string
	opts   Options
}

func newRun(t *testing.T, api *fakeAPI, clip string) *run {
	t.Helper()
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	r := &run{}
	r.opts = Options{
		ConfigDir: t.TempDir(),
		BaseURL:   api.srv.URL,
		Out:       &r.out,
		Clipboard: func() string { return clip },
		Open:      func(url string) { r.opened = append(r.opened, url) },
		Wait:      100 * time.Millisecond,
	}
	return r
}

func (r *run) allowed() []config.Chat {
	cfg, _ := config.Load(r.opts.ConfigDir)
	return cfg.AllowedChats
}

func TestRunIgnoresBacklog(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{member(-1001, "administrator"), other}, nil)
	r := newRun(t, api, token+"\n")

	err := Run(context.Background(), r.opts)
	if err == nil || !strings.Contains(err.Error(), "no channel or group found") {
		t.Fatalf("err = %v", err)
	}
	if len(r.allowed()) != 0 || len(r.opened) != 1 {
		t.Fatalf("allowed=%+v opened=%v", r.allowed(), r.opened)
	}
	if strings.Contains(r.out.String(), token) {
		t.Fatalf("token printed: %s", r.out.String())
	}
	if got, _ := (secret.Store{Dir: r.opts.ConfigDir}).Load(); got != token {
		t.Fatalf("stored token = %q", got)
	}
}

func TestRunWaitsForBotToBeAdded(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{memberIn(-5, "supergroup", "administrator")}, []telegram.Update{other, member(-1001, "administrator")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	want := "https://t.me/news_bot?startchannel&admin=post_messages"
	if len(r.opened) != 1 || r.opened[0] != want {
		t.Fatalf("opened = %v", r.opened)
	}
	if !strings.Contains(r.out.String(), want) {
		t.Fatalf("link not printed: %s", r.out.String())
	}
	if a := r.allowed(); len(a) != 1 || a[0].ID != -1001 {
		t.Fatalf("allowed = %+v", a)
	}
	if n := api.pending(); n != 0 {
		t.Fatalf("%d updates left unconfirmed", n)
	}
}

func TestRunGroup(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{memberIn(-7, "group", "member")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Group = true

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if want := "https://t.me/news_bot?startgroup"; len(r.opened) != 1 || r.opened[0] != want {
		t.Fatalf("opened = %v", r.opened)
	}
	if a := r.allowed(); len(a) != 1 || a[0].ID != -7 {
		t.Fatalf("allowed = %+v", a)
	}
}

func TestRunOtherPollerConflict(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.conflict = true
	r := newRun(t, api, token)

	err := Run(context.Background(), r.opts)
	if err == nil || !strings.Contains(err.Error(), "another program is reading @news_bot's updates") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunTimeoutKeepsToken(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	r := newRun(t, api, token)

	err := Run(context.Background(), r.opts)
	if err == nil || !strings.Contains(err.Error(), "@news_bot") || !strings.Contains(err.Error(), "remove it there first") {
		t.Fatalf("err = %v", err)
	}
	if !api.waited() {
		t.Fatal("did not long-poll")
	}
	if got, _ := (secret.Store{Dir: r.opts.ConfigDir}).Load(); got != token {
		t.Fatalf("token not kept: %q", got)
	}
}

func TestRunTimeoutWithExistingChatSucceeds(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	r := newRun(t, api, token)
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -9, Title: "Old"}}})

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
}

func TestReadToken(t *testing.T) {
	prompt := func(s string, err error) func() (string, error) {
		return func() (string, error) { return s, err }
	}
	cases := []struct {
		name   string
		clip   string
		stored string
		prompt func() (string, error)
		want   string
		err    string
	}{
		{"clipboard token", token, "", nil, token, ""},
		{"clipboard replaces stored", otherToken, token, nil, otherToken, ""},
		{"clipboard junk, stored used", "my-password", token, nil, token, ""},
		{"clipboard junk, prompt used", "my-password", "", prompt(" "+token+" ", nil), token, ""},
		{"nothing, no terminal", "", "", nil, "", "copy it from @BotFather"},
		{"prompt junk", "", "", prompt("hunter2", nil), "", "not a bot token"},
		{"prompt error", "", "", prompt("", errors.New("eof")), "", "eof"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := Options{Out: &bytes.Buffer{}, Clipboard: func() string { return tc.clip }, Prompt: tc.prompt}
			got, err := readToken(opts, tc.stored)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) || strings.Contains(err.Error(), "hunter2") {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestRunJunkSendsNothing(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	r := newRun(t, api, "my-secret-password")

	if err := Run(context.Background(), r.opts); err == nil {
		t.Fatal("expected error")
	}
	if n := api.calls(); n != 0 {
		t.Fatalf("network calls: %d", n)
	}
}

func TestRunSavesEnvToken(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{member(-1001, "administrator")})
	r := newRun(t, api, "")
	r.opts.Wait = 5 * time.Second
	t.Setenv(secret.EnvVar, token)

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if got, _ := (secret.Store{Dir: r.opts.ConfigDir}).LoadStored(); got != token {
		t.Fatalf("env token not persisted: %q", got)
	}
}

func TestRunIgnoresPostsDuringWait(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{other})
	r := newRun(t, api, token)

	if err := Run(context.Background(), r.opts); err == nil {
		t.Fatal("expected timeout error")
	}
	if a := r.allowed(); len(a) != 0 {
		t.Fatalf("allowed = %+v", a)
	}
}

func TestRunReaddedAllowedChannelEndsWait(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{member(-1001, "administrator")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -1001, Title: "T"}}})

	start := time.Now()
	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("waited %s for an already allowed channel", time.Since(start))
	}
	if !strings.Contains(r.out.String(), "already allowed: -1001") {
		t.Fatalf("output: %s", r.out.String())
	}
}
