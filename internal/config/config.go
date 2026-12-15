package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const fileName = "config.json"

type Chat struct {
	ID       int64  `json:"id"`
	Title    string `json:"title,omitempty"`
	Username string `json:"username,omitempty"`
	Type     string `json:"type,omitempty"`
	// A basic group has no @username, so the agent may still use its old id.
	MigratedFrom int64 `json:"migrated_from,omitempty"`
}

func (c Chat) String() string {
	if c.Username != "" {
		return fmt.Sprintf("@%s (%s)", c.Username, c.Title)
	}
	return fmt.Sprintf("%d (%s)", c.ID, c.Title)
}

type Config struct {
	AllowedChats []Chat `json:"allowed_chats"`
	Owner        *Chat  `json:"owner,omitempty"`
}

func Dir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "telegram-mcp"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "telegram-mcp"), nil
}

func CacheDir() (string, error) {
	if dir := os.Getenv("XDG_CACHE_HOME"); dir != "" {
		return filepath.Join(dir, "telegram-mcp"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "telegram-mcp"), nil
}

func Load(dir string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return cfg, json.Unmarshal(data, &cfg)
}

func Save(dir string, cfg Config) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, fileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, fileName))
}

func (c *Config) Add(chats ...Chat) (added []Chat) {
	for _, chat := range chats {
		i := c.index(chat.ID)
		if i < 0 {
			c.AllowedChats = append(c.AllowedChats, chat)
			added = append(added, chat)
			continue
		}
		chat.MigratedFrom = cmp.Or(chat.MigratedFrom, c.AllowedChats[i].MigratedFrom)
		c.AllowedChats[i] = chat
	}
	return added
}

func (c *Config) Remove(id int64) {
	if i := c.index(id); i >= 0 {
		c.AllowedChats = append(c.AllowedChats[:i], c.AllowedChats[i+1:]...)
	}
}

func (c *Config) Migrate(from, to int64) bool {
	i := c.index(from)
	if i < 0 || to == 0 || to == from || c.AllowedChats[i].Type == "channel" || c.AllowedChats[i].Type == "supergroup" {
		return false
	}
	chat := c.AllowedChats[i]
	chat.ID, chat.Type, chat.MigratedFrom = to, "supergroup", from
	c.Remove(from)
	c.Add(chat)
	return true
}

func (c Config) Allowed(id int64) bool {
	return c.index(id) >= 0
}

func (c Config) Readable() Config {
	chats := slices.Clone(c.AllowedChats)
	if c.Owner != nil {
		chats = append(chats, *c.Owner)
	}
	return Config{AllowedChats: chats}
}

func (c Config) index(id int64) int {
	for i, chat := range c.AllowedChats {
		if chat.ID == id {
			return i
		}
	}
	return -1
}

func (c Config) Resolve(chat string) (Chat, error) {
	if len(c.AllowedChats) == 0 {
		return Chat{}, errors.New("no allowed chats; run `telegram-mcp setup`")
	}

	if chat == "" {
		if len(c.AllowedChats) == 1 {
			return c.AllowedChats[0], nil
		}
		return Chat{}, fmt.Errorf("chat is required; allowed: %s", c.list())
	}

	for _, allowed := range c.AllowedChats {
		if chat == strconv.FormatInt(allowed.ID, 10) ||
			(allowed.MigratedFrom != 0 && chat == strconv.FormatInt(allowed.MigratedFrom, 10)) ||
			(allowed.Username != "" && strings.EqualFold(strings.TrimPrefix(chat, "@"), allowed.Username)) {
			return allowed, nil
		}
	}
	return Chat{}, fmt.Errorf("chat %q is not allowed; allowed: %s", chat, c.list())
}

func (c Config) list() string {
	names := make([]string, len(c.AllowedChats))
	for i, chat := range c.AllowedChats {
		names[i] = chat.String()
	}
	return strings.Join(names, ", ")
}
