package tools

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zalando/go-keyring"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
)

const token = "123456:AAH-abcdefghijklmnopqrstuvwxyz_0123"

func connect(t *testing.T, dir, baseURL string) func(tool string, args map[string]any) *mcp.CallToolResult {
	return connectWith(t, dir, baseURL, nil, "")
}

func connectWith(t *testing.T, dir, baseURL string, opts *mcp.ClientOptions, version string) func(tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	return connectClient(t, dir, baseURL, opts, version, "test")
}

func connectClient(t *testing.T, dir, baseURL string, opts *mcp.ClientOptions, version, name string) func(string, map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := NewServer(dir, baseURL, "test").Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: name}, opts).Connect(ctx, ct, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return func(tool string, args map[string]any) *mcp.CallToolResult {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Error(err)
			return &mcp.CallToolResult{IsError: true}
		}
		return res
	}
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestSendMessageWithoutToken(t *testing.T) {
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")

	res := connect(t, t.TempDir(), "http://127.0.0.1:1")("send_message", map[string]any{"text": "hi"})
	if !res.IsError || !strings.Contains(text(res), "no bot token") {
		t.Fatalf("result = %v %q", res.IsError, text(res))
	}
}

func TestSendMessageLoadsTokenPerCall(t *testing.T) {
	keyring.MockInit()
	t.Setenv(secret.EnvVar, "")
	dir := t.TempDir()
	if err := config.Save(dir, config.Config{AllowedChats: []config.Chat{{ID: -1001, Title: "News"}}}); err != nil {
		t.Fatal(err)
	}

	var path, body string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":7,"chat":{"id":-1001}}}`)
	}))
	defer api.Close()

	call := connect(t, dir, api.URL)
	if res := call("send_message", map[string]any{"text": "hi"}); !res.IsError {
		t.Fatal("sent without a token")
	}
	if _, err := (secret.Store{Dir: dir}).Save(token); err != nil {
		t.Fatal(err)
	}
	res := call("send_message", map[string]any{"text": "hi"})
	if res.IsError {
		t.Fatalf("error: %q", text(res))
	}
	if path != "/bot"+token+"/sendMessage" || !strings.Contains(body, `"chat_id":"-1001"`) {
		t.Fatalf("request = %s %s", path, body)
	}
}
