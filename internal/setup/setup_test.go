package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/store"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const (
	token      = "123456:AAH-abcdefghijklmnopqrstuvwxyz_0123"
	otherToken = "654321:AAH-zyxwvutsrqponmlkjihgfedcba_9876"
)

var other = telegram.Update{}

func post(id int64, typ, text string) telegram.Update {
	msg := &telegram.Message{Chat: telegram.Chat{ID: id, Type: typ, Title: "T"}, Text: text}
	if typ == "channel" {
		return telegram.Update{ChannelPost: msg}
	}
	return telegram.Update{Message: msg}
}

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
		{"connect in group", []telegram.Update{post(-1, "supergroup", "/connect@news_bot 424242")}, []int64{-1}},
		{"connect in channel", []telegram.Update{post(-1, "channel", "/connect 424242")}, []int64{-1}},
		{"connect, bot name any case", []telegram.Update{post(-1, "group", "/connect@NEWS_BOT 424242")}, []int64{-1}},
		{"connect, wrong code", []telegram.Update{post(-1, "group", "/connect@news_bot 111111")}, nil},
		{"connect, other bot", []telegram.Update{post(-1, "group", "/connect@other_bot 424242")}, nil},
		{"connect, extra words", []telegram.Update{post(-1, "group", "/connect@news_bot 424242 now")}, nil},
		{"connect in private chat ignored", []telegram.Update{post(1, "private", "/connect 424242")}, nil},
		{"plain post ignored", []telegram.Update{post(-1, "channel", "hello")}, nil},
		{"connect after bot left", []telegram.Update{memberIn(-1, "group", "left"), post(-1, "group", "/connect 424242")}, []int64{-1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Chats(tc.updates, "news_bot", "424242")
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
	members  map[int64]telegram.ChatMember
	failing  map[int64]bool
	types    map[int64]string
	muted    map[int64]bool
	migrated map[int64]int64
	bad      map[int64]string
	methods  []string
	readAll  bool
}

func newFakeAPI(t *testing.T, queue, onWait []telegram.Update) *fakeAPI {
	f := &fakeAPI{members: map[int64]telegram.ChatMember{}, failing: map[int64]bool{}, types: map[int64]string{}, muted: map[int64]bool{}, migrated: map[int64]int64{}, bad: map[int64]string{}}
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
	parts := strings.Split(r.URL.Path, "/")
	f.tokens = append(f.tokens, parts[1])
	f.methods = append(f.methods, parts[2])

	var p struct {
		Offset, Timeout int64
		ChatID          int64 `json:"chat_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)

	switch parts[2] {
	case "getMe":
		if parts[1] == "bot"+otherToken {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":2,"username":"old_bot"}}`))
			return
		}
		fmt.Fprintf(w, `{"ok":true,"result":{"id":1,"username":"news_bot","can_read_all_group_messages":%t}}`, f.readAll)
		return
	case "getChat":
		typ, ok := f.types[p.ChatID]
		if _, member := f.members[p.ChatID]; !ok && member {
			typ, ok = "supergroup", true
		}
		if !ok {
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`))
			return
		}
		chat := telegram.Chat{ID: p.ChatID, Type: typ, Permissions: &telegram.ChatPermissions{CanSendMessages: !f.muted[p.ChatID]}}
		data, _ := json.Marshal(chat)
		_, _ = w.Write([]byte(`{"ok":true,"result":` + string(data) + `}`))
		return
	case "getChatMember":
		m, ok := f.members[p.ChatID]
		switch {
		case f.migrated[p.ChatID] != 0:
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":` + fmt.Sprint(f.migrated[p.ChatID]) + `}}`))
		case f.bad[p.ChatID] != "":
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"` + f.bad[p.ChatID] + `"}`))
		case f.failing[p.ChatID]:
			w.WriteHeader(http.StatusBadGateway)
		case !ok:
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`))
		default:
			data, _ := json.Marshal(m)
			_, _ = w.Write([]byte(`{"ok":true,"result":` + string(data) + `}`))
		}
		return
	}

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

func (f *fakeAPI) called(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.methods {
		if m == method {
			return true
		}
	}
	return false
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

func TestRunStoresGroupMessagesDuringWait(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{post(-5, "supergroup", "said during the wait"), post(-9, "supergroup", "not allowed"), memberIn(-6, "supergroup", "member")})
	api.members[-5] = telegram.ChatMember{Status: "member"}
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -5, Title: "G", Type: "supergroup"}}})

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	msgs, err := store.Store{Dir: r.opts.ConfigDir}.Messages([]int64{-5, -9}, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Text != "said during the wait" {
		t.Fatalf("stored = %+v, %v", msgs, err)
	}
}

func TestRunStoresMessageArrivingWithTheJoin(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{memberIn(-6, "supergroup", "member"), post(-6, "supergroup", "hello bot")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Group = true

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	msgs, err := store.Store{Dir: r.opts.ConfigDir}.Messages([]int64{-6}, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Text != "hello bot" {
		t.Fatalf("stored = %+v, %v", msgs, err)
	}
}

func TestRunKeepsChatAddedWhileWaitingForLockAndStoresItsMessages(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{post(-9, "supergroup", "sent to the other run's chat")}, []telegram.Update{memberIn(-6, "supergroup", "member")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Group = true
	st := store.Store{Dir: r.opts.ConfigDir}
	unlock, err := st.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error)
	go func() { done <- Run(context.Background(), r.opts) }()
	time.Sleep(200 * time.Millisecond)
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -9, Title: "Other", Type: "supergroup"}}})
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	var ids []int64
	for _, c := range r.allowed() {
		ids = append(ids, c.ID)
	}
	if fmt.Sprint(ids) != "[-9 -6]" {
		t.Fatalf("allowed = %v", ids)
	}
	if msgs, _ := st.Messages([]int64{-9}, 10); len(msgs) != 1 {
		t.Fatalf("stored = %+v", msgs)
	}
}

func TestRunGroupDoesNotOpenChannelLink(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{memberIn(-5, "supergroup", "member")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Group = true

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if len(r.opened) != 0 || strings.Contains(r.out.String(), "startchannel") {
		t.Fatalf("opened=%v out=%s", r.opened, r.out.String())
	}
	if a := r.allowed(); len(a) != 1 || a[0].ID != -5 {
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
	if err == nil || !strings.Contains(err.Error(), "@news_bot") || !strings.Contains(err.Error(), "/connect") {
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
	api.members[-9] = telegram.ChatMember{Status: "administrator", CanPostMessages: true}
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
	api := newFakeAPI(t, nil, []telegram.Update{post(-1001, "channel", "hello"), post(-1002, "group", "/connect@news_bot 000000")})
	r := newRun(t, api, token)
	r.opts.Code = "424242"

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
	api.members[-1001] = telegram.ChatMember{Status: "administrator", CanPostMessages: true}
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

func TestRunConnectCode(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{post(-7, "supergroup", "/connect@news_bot 424242")})
	api.members[-7] = telegram.ChatMember{Status: "member"}
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second

	r.opts.Code = "424242"
	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "/connect@news_bot 424242") {
		t.Fatalf("code not printed: %s", r.out.String())
	}
	if a := r.allowed(); len(a) != 1 || a[0].ID != -7 || a[0].Type != "supergroup" {
		t.Fatalf("allowed = %+v", a)
	}
}

func TestRunGivenCodeFoundInBacklog(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{member(-1, "administrator"), post(-3, "group", "/connect@news_bot 111111"), post(-7, "group", "/connect@news_bot 424242")}, nil)
	api.members[-7] = telegram.ChatMember{Status: "member"}
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Code = "424242"

	start := time.Now()
	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if a := r.allowed(); len(a) != 1 || a[0].ID != -7 {
		t.Fatalf("allowed = %+v", a)
	}
	if time.Since(start) > time.Second || len(r.opened) != 0 {
		t.Fatalf("waited although the code was in the backlog")
	}
}

func dm(from int64, name, text string) telegram.Update {
	u := post(from, "private", text)
	u.Message.From = &telegram.User{ID: from, FirstName: name, Username: strings.ToLower(name)}
	return u
}

func TestRunOwnerDM(t *testing.T) {
	api := newFakeAPI(t, nil, []telegram.Update{dm(43, "Eve", "/connect 111111"), dm(43, "Eve", "hi bot"), dm(42, "Jason", "/connect 424242"), dm(42, "Jason", "hello")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Code = "424242"
	r.opts.Owner = true

	start := time.Now()
	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("kept waiting after the owner DM")
	}
	cfg, _ := config.Load(r.opts.ConfigDir)
	if cfg.Owner == nil || cfg.Owner.ID != 42 || cfg.Owner.String() != "@jason (Jason)" || len(cfg.AllowedChats) != 0 {
		t.Fatalf("config = %+v", cfg)
	}
	if len(r.opened) != 0 || strings.Contains(r.out.String(), "startchannel") {
		t.Fatalf("owner run offered a chat link:\n%s", r.out.String())
	}
	for _, want := range []string{"/connect 424242", "Owner recorded: @jason (Jason)"} {
		if !strings.Contains(r.out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, r.out.String())
		}
	}
	st := store.Store{Dir: r.opts.ConfigDir}
	if msgs, _ := st.Messages([]int64{42}, 1); len(msgs) != 1 || msgs[0].Text != "hello" {
		t.Fatalf("owner DM = %+v", msgs)
	}
	if msgs, _ := st.Messages([]int64{43}, 10); len(msgs) != 0 {
		t.Fatalf("stored = %+v", msgs)
	}

	opts := StatusOptions{ConfigDir: r.opts.ConfigDir, BaseURL: api.srv.URL, Out: &bytes.Buffer{}}
	_ = Status(context.Background(), opts)
	if !strings.Contains(opts.Out.(*bytes.Buffer).String(), "Reads DMs from: @jason (Jason)") {
		t.Fatalf("status:\n%s", opts.Out)
	}
}

func TestRunOwnerDMFromTwoAccountsRecordsNone(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{dm(42, "Jason", "/connect 424242"), dm(66, "Mallory", "/connect 424242")}, nil)
	r := newRun(t, api, token)
	r.opts.Code = "424242"
	r.opts.Owner = true
	old := config.Chat{ID: 41, Title: "Old", Type: "private"}
	_ = config.Save(r.opts.ConfigDir, config.Config{Owner: &old})

	err := Run(context.Background(), r.opts)
	if err == nil || !strings.Contains(err.Error(), "no owner recorded") || !strings.Contains(err.Error(), "new code") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(r.out.String(), "more than one account: @jason (Jason), @mallory (Mallory)") {
		t.Fatalf("output:\n%s", r.out.String())
	}
	if cfg, _ := config.Load(r.opts.ConfigDir); cfg.Owner == nil || *cfg.Owner != old {
		t.Fatalf("owner = %+v", cfg.Owner)
	}
}

func TestRunOwnerCodePostedInChatRecordsNone(t *testing.T) {
	for _, tc := range []struct {
		name          string
		queue, onWait []telegram.Update
	}{
		{"backlog", []telegram.Update{post(-7, "group", "/connect@news_bot 424242"), dm(66, "Mallory", "/connect 424242")}, nil},
		{"wait", nil, []telegram.Update{post(-1001, "channel", "/connect 424242"), dm(66, "Mallory", "/connect 424242")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := newFakeAPI(t, tc.queue, tc.onWait)
			r := newRun(t, api, token)
			r.opts.Wait = 5 * time.Second
			r.opts.Code = "424242"
			r.opts.Owner = true

			err := Run(context.Background(), r.opts)
			if err == nil || !strings.Contains(err.Error(), "posted in a group or channel") || !strings.Contains(err.Error(), "new code") {
				t.Fatalf("err = %v", err)
			}
			if cfg, _ := config.Load(r.opts.ConfigDir); cfg.Owner != nil {
				t.Fatalf("owner = %+v", cfg.Owner)
			}
			if msgs, _ := (store.Store{Dir: r.opts.ConfigDir}).Messages([]int64{66}, 10); len(msgs) != 0 {
				t.Fatalf("stored = %+v", msgs)
			}
		})
	}
}

func TestRunOwnerChanged(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{dm(42, "Jason", "/connect 424242"), dm(42, "Jason", "/connect 424242")}, nil)
	r := newRun(t, api, token)
	r.opts.Code = "424242"
	r.opts.Owner = true
	_ = config.Save(r.opts.ConfigDir, config.Config{Owner: &config.Chat{ID: 41, Title: "Old", Type: "private"}})
	st := store.Store{Dir: r.opts.ConfigDir}
	if err := st.Add([]telegram.Update{dm(41, "Old", "old secret"), post(-5, "supergroup", "group talk")}, func(int64) bool { return true }); err != nil {
		t.Fatal(err)
	}

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "Owner changed from 41 (Old) to @jason (Jason)") {
		t.Fatalf("output:\n%s", r.out.String())
	}
	if cfg, _ := config.Load(r.opts.ConfigDir); cfg.Owner == nil || cfg.Owner.ID != 42 {
		t.Fatalf("owner = %+v", cfg.Owner)
	}
	if msgs, _ := st.Messages([]int64{41}, 10); len(msgs) != 0 {
		t.Fatalf("old owner's DMs kept: %+v", msgs)
	}
	if msgs, _ := st.Messages([]int64{-5}, 10); len(msgs) != 1 {
		t.Fatalf("group messages = %+v", msgs)
	}
}

func TestRunWithoutOwnerFlagIgnoresDMs(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{dm(42, "Jason", "/connect 424242")}, []telegram.Update{memberIn(-6, "supergroup", "member")})
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Code = "424242"

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load(r.opts.ConfigDir)
	if cfg.Owner != nil || len(cfg.AllowedChats) != 1 || cfg.AllowedChats[0].ID != -6 {
		t.Fatalf("config = %+v", cfg)
	}
	if connects, _ := (store.Store{Dir: r.opts.ConfigDir}).Connects(); len(connects) != 1 || connects[0].Message.Chat.ID != 42 {
		t.Fatalf("pending DM connect not kept: %+v", connects)
	}
}

func TestRunOwnerIgnoresChats(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{post(-7, "group", "/connect@news_bot 111111")}, []telegram.Update{memberIn(-6, "supergroup", "member")})
	r := newRun(t, api, token)
	r.opts.Code = "424242"
	r.opts.Owner = true

	err := Run(context.Background(), r.opts)
	if err == nil || !strings.Contains(err.Error(), "no DM with the code arrived") {
		t.Fatalf("err = %v", err)
	}
	if cfg, _ := config.Load(r.opts.ConfigDir); cfg.Owner != nil || len(cfg.AllowedChats) != 0 {
		t.Fatalf("config = %+v", cfg)
	}
	if connects, _ := (store.Store{Dir: r.opts.ConfigDir}).Connects(); len(connects) != 1 || connects[0].Message.Chat.ID != -7 {
		t.Fatalf("pending group connect not kept: %+v", connects)
	}
}

func TestRunRandomCodeIgnoresBacklog(t *testing.T) {
	api := newFakeAPI(t, []telegram.Update{post(-7, "group", "/connect@news_bot 424242")}, nil)
	r := newRun(t, api, token)

	if err := Run(context.Background(), r.opts); err == nil {
		t.Fatal("expected timeout error")
	}
	if a := r.allowed(); len(a) != 0 {
		t.Fatalf("allowed = %+v", a)
	}
}

func TestRunPrunesChatsTheBotLeft(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.members[-1] = telegram.ChatMember{Status: "administrator", CanPostMessages: true}
	api.members[-3] = telegram.ChatMember{Status: "left"}
	api.members[-5] = telegram.ChatMember{Status: "member"}
	api.types[-5] = "channel"
	api.failing[-4] = true
	api.members[-6] = telegram.ChatMember{Status: "member"}
	api.types[-6] = "supergroup"
	api.members[-8] = telegram.ChatMember{Status: "member"}
	api.muted[-8] = true
	r := newRun(t, api, token)
	r.opts.NoWait = true
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{
		{ID: -1, Title: "Ok", Type: "channel"},
		{ID: -2, Title: "Unknown chat"},
		{ID: -3, Title: "Left", Type: "group"},
		{ID: -4, Title: "Network", Type: "channel"},
		{ID: -5, Title: "Demoted"},
		{ID: -6, Title: "Legacy group"},
		{ID: -8, Title: "Muted", Type: "supergroup"},
	}})

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, c := range r.allowed() {
		ids = append(ids, c.ID)
	}
	if fmt.Sprint(ids) != "[-1 -4 -5 -6 -8]" {
		t.Fatalf("allowed = %v\n%s", ids, r.out.String())
	}
	for _, want := range []string{"Removed: -2 (Unknown chat)", "Removed: -3 (Left)", "Could not check: -4 (Network)", "Cannot post: -5 (Demoted)", "Can post: -6 (Legacy group)", "Cannot post: -8 (Muted): members may not send"} {
		if !strings.Contains(r.out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, r.out.String())
		}
	}
	if api.called("getUpdates") || len(r.opened) != 0 {
		t.Fatal("--no-wait waited for a chat")
	}
	if a := r.allowed(); a[3].Type != "supergroup" {
		t.Fatalf("legacy type not saved: %+v", a[3])
	}
}

func TestRunSavesPruneBeforeWaitFails(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.conflict = true
	r := newRun(t, api, token)
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -2, Title: "Gone"}}})

	if err := Run(context.Background(), r.opts); err == nil {
		t.Fatal("expected conflict error")
	}
	if a := r.allowed(); len(a) != 0 {
		t.Fatalf("allowed = %+v", a)
	}
}

func TestRunNoWaitWithoutChats(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	r := newRun(t, api, token)
	r.opts.NoWait = true

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "No allowed chats yet") {
		t.Fatalf("output: %s", r.out.String())
	}
}

func TestRunReportsBotChange(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	r := newRun(t, api, token)
	r.opts.NoWait = true
	if _, err := (secret.Store{Dir: r.opts.ConfigDir}).Save(otherToken); err != nil {
		t.Fatal(err)
	}

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "Bot changed from @old_bot to @news_bot") {
		t.Fatalf("output: %s", r.out.String())
	}
}

func TestStatus(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.members[-1] = telegram.ChatMember{Status: "member"}
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	dir := t.TempDir()
	opts := StatusOptions{ConfigDir: dir, BaseURL: api.srv.URL, Out: &bytes.Buffer{}}

	if err := Status(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "no bot token") {
		t.Fatalf("err = %v", err)
	}
	_, _ = (secret.Store{Dir: dir}).Save(token)
	_ = config.Save(dir, config.Config{AllowedChats: []config.Chat{{ID: -1, Title: "G", Type: "group"}, {ID: -2, Title: "Gone"}}})

	out := &bytes.Buffer{}
	opts.Out = out
	if err := Status(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Bot: @news_bot (token in system keyring)", "privacy mode on", "/setprivacy", "Can post: -1 (G)", "Cannot post: -2 (Gone)", "Ready."} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}
	if cfg, _ := config.Load(dir); len(cfg.AllowedChats) != 2 {
		t.Fatal("status changed the config")
	}
	if api.called("getUpdates") {
		t.Fatal("status read updates")
	}

	api.mu.Lock()
	api.readAll = true
	api.mu.Unlock()
	out.Reset()
	if err := Status(context.Background(), opts); err != nil || !strings.Contains(out.String(), "Sees all group messages") {
		t.Fatalf("err = %v, out:\n%s", err, out.String())
	}
}

func TestRunCheckEdgeCases(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.migrated[-10] = -1000010
	api.members[-1000010] = telegram.ChatMember{Status: "member"}
	api.bad[-11] = "Bad Request: something else"
	r := newRun(t, api, token)
	r.opts.NoWait = true
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{
		{ID: -10, Title: "Basic", Type: "group"},
		{ID: -11, Title: "Odd", Type: "group"},
	}})

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	a := r.allowed()
	if len(a) != 2 || a[0].ID != -11 || a[1].ID != -1000010 || a[1].Type != "supergroup" {
		t.Fatalf("allowed = %+v\n%s", a, r.out.String())
	}
	for _, want := range []string{"new id -1000010 saved", "Can post: -1000010 (Basic)", "Could not check: -11 (Odd)"} {
		if !strings.Contains(r.out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, r.out.String())
		}
	}
}

func basicGroup(t *testing.T, r *run) store.Store {
	t.Helper()
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -10, Title: "Basic", Username: "basic", Type: "group"}}})
	st := store.Store{Dir: r.opts.ConfigDir}
	old := post(-10, "group", "before the upgrade")
	old.Message.MessageID, old.Message.Date = 7, 1
	if err := st.Add([]telegram.Update{old}, func(int64) bool { return true }); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRunUpgradeInPruneKeepsHistory(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.migrated[-10] = -1000010
	api.members[-1000010] = telegram.ChatMember{Status: "member"}
	r := newRun(t, api, token)
	r.opts.NoWait = true
	st := basicGroup(t, r)

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	if a := r.allowed(); len(a) != 1 || a[0] != (config.Chat{ID: -1000010, Title: "Basic", Username: "basic", Type: "supergroup"}) {
		t.Fatalf("allowed = %+v", a)
	}
	if msgs, _ := st.Messages([]int64{-1000010}, 10); len(msgs) != 1 || msgs[0].Text != "before the upgrade" {
		t.Fatalf("stored = %+v", msgs)
	}
}

func TestRunUpgradeInPruneBusyChangesNothing(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.migrated[-10] = -1000010
	api.members[-1000010] = telegram.ChatMember{Status: "member"}
	r := newRun(t, api, token)
	r.opts.NoWait = true
	st := basicGroup(t, r)
	unlock, err := st.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := Run(ctx, r.opts); !errors.Is(err, store.ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(r.out.String(), "new id") {
		t.Fatalf("output:\n%s", r.out.String())
	}
	if a := r.allowed(); len(a) != 1 || a[0].ID != -10 {
		t.Fatalf("allowed = %+v", a)
	}
	if msgs, _ := st.Messages([]int64{-10}, 10); len(msgs) != 1 {
		t.Fatalf("history moved: %+v", msgs)
	}
}

func TestRunUpgradeInPruneKeepsConfigSavedByRead(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	api.migrated[-10] = -1000010
	api.members[-1000010] = telegram.ChatMember{Status: "member"}
	api.members[-3] = telegram.ChatMember{Status: "left"}
	r := newRun(t, api, token)
	r.opts.NoWait = true
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -10, Title: "Basic", Type: "group"}, {ID: -3, Title: "Left", Type: "group"}}})
	unlock, err := store.Store{Dir: r.opts.ConfigDir}.LockPoll(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error)
	go func() { done <- Run(context.Background(), r.opts) }()
	time.Sleep(200 * time.Millisecond)
	_ = config.Save(r.opts.ConfigDir, config.Config{AllowedChats: []config.Chat{{ID: -1000010, Title: "Basic", Type: "supergroup"}, {ID: -3, Title: "Left", Type: "group"}, {ID: -9, Title: "Read", Type: "supergroup"}}})
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, c := range r.allowed() {
		ids = append(ids, c.ID)
	}
	if fmt.Sprint(ids) != "[-1000010 -9]" {
		t.Fatalf("allowed = %v\n%s", ids, r.out.String())
	}
}

func TestRunMigrationDuringWaitKeepsGroup(t *testing.T) {
	wait := []telegram.Update{post(-1000010, "supergroup", "after the upgrade"), post(-10, "group", ""), post(-1000010, "supergroup", ""), memberIn(-6, "supergroup", "member")}
	wait[0].Message.MessageID, wait[0].Message.Date = 2, 2
	wait[1].Message.MigrateTo, wait[2].Message.MigrateFrom = -1000010, -10
	api := newFakeAPI(t, nil, wait)
	api.members[-10] = telegram.ChatMember{Status: "member"}
	r := newRun(t, api, token)
	r.opts.Wait = 5 * time.Second
	r.opts.Group = true
	st := basicGroup(t, r)

	if err := Run(context.Background(), r.opts); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, c := range r.allowed() {
		ids = append(ids, c.ID)
	}
	if fmt.Sprint(ids) != "[-1000010 -6]" {
		t.Fatalf("allowed = %v\n%s", ids, r.out.String())
	}
	msgs, _ := st.Messages([]int64{-1000010}, 10)
	if len(msgs) != 2 || msgs[0].Text != "before the upgrade" || msgs[1].Text != "after the upgrade" {
		t.Fatalf("stored = %+v", msgs)
	}
}

func TestStatusOwnerOnly(t *testing.T) {
	api := newFakeAPI(t, nil, nil)
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	dir := t.TempDir()
	_, _ = (secret.Store{Dir: dir}).Save(token)
	out := &bytes.Buffer{}
	opts := StatusOptions{ConfigDir: dir, BaseURL: api.srv.URL, Out: out}

	if err := Status(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "no chat to post to") {
		t.Fatalf("no owner: err = %v", err)
	}
	_ = config.Save(dir, config.Config{Owner: &config.Chat{ID: 42, Title: "Jason", Username: "jason", Type: "private"}})
	out.Reset()
	if err := Status(context.Background(), opts); err != nil {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Ready to read DMs from @jason (Jason); no chat to post to yet") {
		t.Fatalf("status:\n%s", out.String())
	}
}
