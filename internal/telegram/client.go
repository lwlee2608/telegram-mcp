package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	DefaultBaseURL  = "https://api.telegram.org"
	MaxDownload     = 20 << 20
	MaxUpload       = 50 << 20
	MaxPhoto        = 10 << 20
	MaxPhotoSides   = 10000
	MaxPhotoRatio   = 20
	MaxSticker      = 512 << 10
	StickerSide     = 512
	downloadTimeout = 2 * time.Minute
	uploadTimeout   = 5 * time.Minute
)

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
	EditDate        int64  `json:"edit_date,omitempty"`
	Chat            Chat   `json:"chat"`
	From            *User  `json:"from,omitempty"`
	SenderChat      *Chat  `json:"sender_chat,omitempty"`
	AuthorSignature string `json:"author_signature,omitempty"`
	Text            string `json:"text,omitempty"`
	Caption         string `json:"caption,omitempty"`
	Kind            string `json:"kind,omitempty"`
	File            *File  `json:"-"`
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

var FileKinds = []string{"animation", "photo", "video", "video_note", "voice", "audio", "sticker", "document"}

type File struct {
	ID       string `json:"file_id"`
	Name     string `json:"file_name,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Size     int64  `json:"file_size,omitempty"`
	Path     string `json:"file_path,omitempty"`
}

func parseFile(kind string, raw json.RawMessage) *File {
	if !slices.Contains(FileKinds, kind) {
		return nil
	}
	var f File
	if kind == "photo" {
		var sizes []File
		if json.Unmarshal(raw, &sizes) != nil || len(sizes) == 0 {
			return nil
		}
		f = sizes[len(sizes)-1]
	} else if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	if f.ID == "" {
		return nil
	}
	return &f
}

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
		if raw, ok := keys[k]; ok {
			m.Kind = k
			m.File = parseFile(k, raw)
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

type MessageEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

func (c *Client) SendMessage(ctx context.Context, chat, text string, reply *ReplyParameters, entities ...MessageEntity) (Message, error) {
	params := struct {
		ChatID   string           `json:"chat_id"`
		Text     string           `json:"text"`
		Reply    *ReplyParameters `json:"reply_parameters,omitempty"`
		Entities []MessageEntity  `json:"entities,omitempty"`
	}{chat, text, reply, entities}
	var msg Message
	err := c.call(ctx, "sendMessage", params, &msg)
	return msg, err
}

func (c *Client) EditMessageText(ctx context.Context, chatID, messageID int64, text string, entities ...MessageEntity) (Message, error) {
	params := struct {
		ChatID    int64           `json:"chat_id"`
		MessageID int64           `json:"message_id"`
		Text      string          `json:"text"`
		Entities  []MessageEntity `json:"entities,omitempty"`
	}{chatID, messageID, text, entities}
	var msg Message
	err := c.call(ctx, "editMessageText", params, &msg)
	return msg, err
}

type Sticker struct {
	FileID string `json:"file_id"`
	Emoji  string `json:"emoji,omitempty"`
}

func (c *Client) GetStickerSet(ctx context.Context, name string) ([]Sticker, error) {
	var set struct {
		Stickers []Sticker `json:"stickers"`
	}
	err := c.call(ctx, "getStickerSet", map[string]string{"name": name}, &set)
	return set.Stickers, err
}

func (c *Client) SendSticker(ctx context.Context, chat, fileID string) (Message, error) {
	var msg Message
	err := c.call(ctx, "sendSticker", map[string]string{"chat_id": chat, "sticker": fileID}, &msg)
	return msg, err
}

func (c *Client) UploadSticker(ctx context.Context, chat, name string, r io.Reader) (Message, error) {
	return c.upload(ctx, "sendSticker", "sticker", chat, name, r, "", nil)
}

func (c *Client) SendDocument(ctx context.Context, chat, name string, r io.Reader, caption string, reply *ReplyParameters) (Message, error) {
	return c.upload(ctx, "sendDocument", "document", chat, name, r, caption, reply)
}

func (c *Client) SendPhoto(ctx context.Context, chat, name string, r io.Reader, caption string, reply *ReplyParameters) (Message, error) {
	return c.upload(ctx, "sendPhoto", "photo", chat, name, r, caption, reply)
}

// The body streams from r, so a retry needs a fresh reader.
func (c *Client) upload(ctx context.Context, method, field, chat, name string, r io.Reader, caption string, reply *ReplyParameters) (Message, error) {
	pr, pw := io.Pipe()
	form := multipart.NewWriter(pw)
	go func() {
		pw.CloseWithError(writeForm(form, field, chat, name, r, caption, reply))
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/bot"+c.token+"/"+method, pr)
	if err != nil {
		_ = pr.Close()
		return Message{}, c.redact(err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	client := *c.http
	client.Timeout = uploadTimeout
	var msg Message
	err = c.do(&client, req, method, &msg)
	_ = pr.Close()
	return msg, err
}

func writeForm(form *multipart.Writer, field, chat, name string, r io.Reader, caption string, reply *ReplyParameters) error {
	fields := map[string]string{"chat_id": chat, "caption": caption}
	if reply != nil {
		data, err := json.Marshal(reply)
		if err != nil {
			return err
		}
		fields["reply_parameters"] = string(data)
	}
	for k, v := range fields {
		if v == "" {
			continue
		}
		if err := form.WriteField(k, v); err != nil {
			return err
		}
	}
	part, err := form.CreateFormFile(field, name)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, r); err != nil {
		return err
	}
	return form.Close()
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

func (c *Client) GetFile(ctx context.Context, fileID string) (File, error) {
	var f File
	err := c.call(ctx, "getFile", map[string]string{"file_id": fileID}, &f)
	return f, err
}

func (c *Client) Download(ctx context.Context, path string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/file/bot"+c.token+"/"+path, nil)
	if err != nil {
		return c.redact(err)
	}
	client := *c.http
	client.Timeout = downloadTimeout
	resp, err := client.Do(req)
	if err != nil {
		return c.redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram download: HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return c.redact(err)
	}
	if n > MaxDownload {
		return errors.New("telegram download: the file is larger than 20 MB")
	}
	return nil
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
	return c.do(c.http, req, method, result)
}

func (c *Client) do(client *http.Client, req *http.Request, method string, result any) error {
	resp, err := client.Do(req)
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
