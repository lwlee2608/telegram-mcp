package secret

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	EnvVar   = "TELEGRAM_BOT_TOKEN"
	service  = "telegram-mcp"
	account  = "bot-token"
	fileName = "token"
)

var tokenPattern = regexp.MustCompile(`^[0-9]{5,}:[A-Za-z0-9_-]{30,}$`)

func Valid(token string) bool {
	return tokenPattern.MatchString(token)
}

type Store struct {
	Dir string
}

func (s Store) Load() (string, error) {
	if token := strings.TrimSpace(os.Getenv(EnvVar)); token != "" {
		return token, nil
	}
	return s.LoadStored()
}

func (s Store) LoadStored() (string, error) {
	if token, err := keyring.Get(service, account); err == nil {
		return token, nil
	}
	data, err := os.ReadFile(s.file())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

func (s Store) Source() string {
	if strings.TrimSpace(os.Getenv(EnvVar)) != "" {
		return EnvVar + " env var"
	}
	if _, err := keyring.Get(service, account); err == nil {
		return "system keyring"
	}
	if _, err := os.Stat(s.file()); err == nil {
		return s.file()
	}
	return ""
}

func (s Store) Save(token string) (location string, err error) {
	if err := keyring.Set(service, account, token); err == nil {
		_ = os.Remove(s.file())
		return "system keyring", nil
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(s.file(), []byte(token+"\n"), 0o600); err != nil {
		return "", err
	}
	return s.file() + " (no system keyring found)", nil
}

func (s Store) file() string {
	return filepath.Join(s.Dir, fileName)
}
