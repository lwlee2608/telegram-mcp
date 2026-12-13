package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testToken = "123456:SECRET-token"

func TestSendMessage(t *testing.T) {
	var gotPath string
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42,"chat":{"id":-100123,"title":"News"}}}`))
	}))
	defer srv.Close()

	msg, err := NewClient(testToken, srv.URL).SendMessage(context.Background(), "@news", "hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/bot"+testToken+"/sendMessage" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["chat_id"] != "@news" || gotBody["text"] != "hello" {
		t.Errorf("body = %v", gotBody)
	}
	if msg.MessageID != 42 || msg.Chat.ID != -100123 {
		t.Errorf("msg = %+v", msg)
	}
}

func TestSendMessageReply(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":43,"chat":{"id":-100123}}}`))
	}))
	defer srv.Close()

	client := NewClient(testToken, srv.URL)
	if _, err := client.SendMessage(context.Background(), "-100123", "yes", &ReplyParameters{MessageID: 7, Quote: "live in uat?"}); err != nil {
		t.Fatal(err)
	}
	if want := `{"chat_id":"-100123","text":"yes","reply_parameters":{"message_id":7,"quote":"live in uat?"}}`; gotBody != want {
		t.Errorf("body = %s", gotBody)
	}
	if _, err := client.SendMessage(context.Background(), "-100123", "yes", nil); err != nil {
		t.Fatal(err)
	}
	if want := `{"chat_id":"-100123","text":"yes"}`; gotBody != want {
		t.Errorf("body = %s", gotBody)
	}
}

func TestSendMessageAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`))
	}))
	defer srv.Close()

	_, err := NewClient(testToken, srv.URL).SendMessage(context.Background(), "@nope", "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestSendMessageRedactsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close()

	for _, token := range []string{testToken, testToken + " ", testToken + "\n"} {
		_, err := NewClient(token, srv.URL).SendMessage(context.Background(), "@news", "hi", nil)
		if err == nil {
			t.Fatal("expected error")
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("token leaked: %v", err)
		}
	}
}

func TestSendMessageRefusesRedirect(t *testing.T) {
	var referer string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		referer = r.Referer()
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1,"chat":{"id":1}}}`))
	}))
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer srv.Close()

	_, err := NewClient(testToken, srv.URL).SendMessage(context.Background(), "@news", "hi", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(referer, "SECRET") || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("token leaked: referer=%q err=%v", referer, err)
	}
}
