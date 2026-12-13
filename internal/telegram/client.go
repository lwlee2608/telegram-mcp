package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.telegram.org"

type Client struct {
	token   string
	baseURL string
	http    *http.Client
}

func NewClient(token, baseURL string) *Client {
	return &Client{
		token:   token,
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: 15 * time.Second,
			// A redirect would send the token-bearing URL in the Referer header.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type Chat struct {
	ID          int64            `json:"id"`
	Type        string           `json:"type"`
	Title       string           `json:"title"`
	Username    string           `json:"username"`
	Permissions *ChatPermissions `json:"permissions"`
}

type ChatPermissions struct {
	CanSendMessages bool `json:"can_send_messages"`
}

type User struct {
	ID                      int64  `json:"id"`
	Username                string `json:"username"`
	FirstName               string `json:"first_name"`
	LastName                string `json:"last_name"`
	CanReadAllGroupMessages bool   `json:"can_read_all_group_messages"`
}

func (u User) Name() string {
	if name := strings.TrimSpace(u.FirstName + " " + u.LastName); name != "" {
		return name
	}
	return "@" + u.Username
}

type ChatMember struct {
	Status          string `json:"status"`
	CanPostMessages bool   `json:"can_post_messages"`
	CanSendMessages bool   `json:"can_send_messages"`
}

type ChatMemberUpdated struct {
	Chat          Chat       `json:"chat"`
	NewChatMember ChatMember `json:"new_chat_member"`
}

type Update struct {
	UpdateID          int64              `json:"update_id"`
	MyChatMember      *ChatMemberUpdated `json:"my_chat_member,omitempty"`
	Message           *Message           `json:"message,omitempty"`
	ChannelPost       *Message           `json:"channel_post,omitempty"`
	EditedMessage     *Message           `json:"edited_message,omitempty"`
	EditedChannelPost *Message           `json:"edited_channel_post,omitempty"`
}

func (u Update) Post() *Message {
	for _, m := range []*Message{u.Message, u.ChannelPost, u.EditedMessage, u.EditedChannelPost} {
		if m != nil {
			return m
		}
	}
	return nil
}

func ConnectCode(text, bot string) (code string, ok bool) {
	f := strings.Fields(text)
	if len(f) == 2 && (f[0] == "/connect" || strings.EqualFold(f[0], "/connect@"+bot)) {
		return f[1], true
	}
	return "", false
}

func ValidCode(code string) bool {
	if len(code) < 4 || len(code) > 10 {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

type Message struct {
	MessageID       int64  `json:"message_id"`
	Date            int64  `json:"date,omitempty"`
	Chat            Chat   `json:"chat"`
	From            *User  `json:"from,omitempty"`
	SenderChat      *Chat  `json:"sender_chat,omitempty"`
	AuthorSignature string `json:"author_signature,omitempty"`
	Text            string `json:"text,omitempty"`
	Caption         string `json:"caption,omitempty"`
	Kind            string `json:"kind,omitempty"`
	MigrateTo       int64  `json:"migrate_to_chat_id,omitempty"`
	MigrateFrom     int64  `json:"migrate_from_chat_id,omitempty"`
}

// Telegram gives a group upgraded to a supergroup a new id, and tells both
// sides: the old group gets migrate_to, the new supergroup migrate_from.
func (u Update) Migration() (from, to int64) {
	switch m := u.Message; {
	case m == nil:
	case m.MigrateTo != 0 && m.Chat.Type == "group":
		return m.Chat.ID, m.MigrateTo
	case m.MigrateFrom != 0 && m.Chat.Type == "supergroup":
		return m.MigrateFrom, m.Chat.ID
	}
	return 0, 0
}

// Ordered so that a message with several of these keys gets the specific one:
// an animation also has "document", a venue also has "location".
var kinds = []string{"paid_media", "animation", "photo", "video", "video_note", "voice", "audio", "sticker", "document", "story", "game", "invoice", "giveaway", "giveaway_winners", "checklist", "poll", "venue", "location", "contact", "dice"}

func (m *Message) UnmarshalJSON(data []byte) error {
	type plain Message
	if err := json.Unmarshal(data, (*plain)(m)); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	for _, k := range kinds {
		if _, ok := keys[k]; ok {
			m.Kind = k
			break
		}
	}
	return nil
}

func (m Message) Sender() string {
	switch {
	case m.AuthorSignature != "":
		return m.AuthorSignature
	case m.SenderChat != nil:
		return m.SenderChat.Title
	case m.From != nil:
		return m.From.Name()
	}
	return ""
}

func (m Message) Content() string {
	text := m.Text + m.Caption
	if m.Kind == "" {
		return text
	}
	return strings.TrimSpace("[" + strings.ReplaceAll(m.Kind, "_", " ") + "] " + text)
}

type response[T any] struct {
	OK          bool   `json:"ok"`
	Result      T      `json:"result"`
	Description string `json:"description"`
	ErrorCode   int    `json:"error_code"`
	Parameters  struct {
		MigrateToChatID int64 `json:"migrate_to_chat_id"`
	} `json:"parameters"`
}

type APIError struct {
	Method      string
	Code        int
	Description string
	MigrateTo   int64
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
}

type ReplyParameters struct {
	MessageID int64  `json:"message_id"`
	Quote     string `json:"quote,omitempty"`
}

func (c *Client) SendMessage(ctx context.Context, chat, text string, reply *ReplyParameters) (Message, error) {
	params := struct {
		ChatID string           `json:"chat_id"`
		Text   string           `json:"text"`
		Reply  *ReplyParameters `json:"reply_parameters,omitempty"`
	}{chat, text, reply}
	var msg Message
	err := c.call(ctx, "sendMessage", params, &msg)
	return msg, err
}

type Reaction struct {
	Type  string `json:"type"`
	Emoji string `json:"emoji"`
}

func (c *Client) SetMessageReaction(ctx context.Context, chatID, messageID int64, emoji string) error {
	params := struct {
		ChatID    int64      `json:"chat_id"`
		MessageID int64      `json:"message_id"`
		Reaction  []Reaction `json:"reaction"`
	}{chatID, messageID, []Reaction{}}
	if emoji != "" {
		params.Reaction = append(params.Reaction, Reaction{Type: "emoji", Emoji: emoji})
	}
	var ok bool
	return c.call(ctx, "setMessageReaction", params, &ok)
}

func (c *Client) GetMe(ctx context.Context) (User, error) {
	var user User
	err := c.call(ctx, "getMe", struct{}{}, &user)
	return user, err
}

func (c *Client) GetChat(ctx context.Context, chatID int64) (Chat, error) {
	var chat Chat
	err := c.call(ctx, "getChat", map[string]int64{"chat_id": chatID}, &chat)
	return chat, err
}

func (c *Client) GetChatMember(ctx context.Context, chatID, userID int64) (ChatMember, error) {
	var member ChatMember
	err := c.call(ctx, "getChatMember", map[string]int64{"chat_id": chatID, "user_id": userID}, &member)
	return member, err
}

// An offset confirms (drops) all earlier updates. Do not send allowed_updates:
// Telegram keeps it as the bot's setting for later calls.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeoutSec int) ([]Update, error) {
	params := struct {
		Offset  int64 `json:"offset,omitempty"`
		Timeout int   `json:"timeout,omitempty"`
	}{offset, timeoutSec}
	var updates []Update
	err := c.call(ctx, "getUpdates", params, &updates)
	return updates, err
}

func (c *Client) call(ctx context.Context, method string, params any, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/bot"+c.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return c.redact(err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return c.redact(err)
	}
	defer resp.Body.Close()

	out := response[json.RawMessage]{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("telegram %s: unexpected response (HTTP %d)", method, resp.StatusCode)
	}
	if !out.OK {
		return &APIError{Method: method, Code: out.ErrorCode, Description: out.Description, MigrateTo: out.Parameters.MigrateToChatID}
	}
	return json.Unmarshal(out.Result, result)
}

func (c *Client) redact(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.token, "<token>"))
}
