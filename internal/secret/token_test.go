package secret

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"
)

const token = "123456:AAH-abcdefghijklmnopqrstuvwxyz_0123"

func TestValid(t *testing.T) {
	for in, want := range map[string]bool{
		token:                  true,
		"hunter2":              false,
		"123456:short":         false,
		token + " extra":       false,
		"abc:" + token[7:]:     false,
		"https://example.com/": false,
	} {
		if Valid(in) != want {
			t.Errorf("Valid(%q) = %v", in, !want)
		}
	}
}

func TestStoreKeyring(t *testing.T) {
	keyring.MockInit()
	t.Setenv(EnvVar, "")
	s := Store{Dir: t.TempDir()}

	where, err := s.Save(token)
	if err != nil || where != "system keyring" {
		t.Fatalf("save: %q, %v", where, err)
	}
	if _, err := os.Stat(s.file()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("token file written: %v", err)
	}
	if got, _ := s.Load(); got != token {
		t.Fatalf("load = %q", got)
	}
}

func TestStoreFileFallback(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Setenv(EnvVar, "")
	s := Store{Dir: filepath.Join(t.TempDir(), "telegram-mcp")}

	if _, err := s.Save(token); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.file())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v", info, err)
	}
	if got, _ := s.Load(); got != token {
		t.Fatalf("load = %q", got)
	}
}

func TestStoreEnvWins(t *testing.T) {
	keyring.MockInit()
	t.Setenv(EnvVar, " 999999:fromenvfromenvfromenvfromenvfromenv ")
	s := Store{Dir: t.TempDir()}
	_, _ = s.Save(token)

	if got, _ := s.Load(); got != "999999:fromenvfromenvfromenvfromenvfromenv" {
		t.Fatalf("load = %q", got)
	}
}

func TestStoreEmpty(t *testing.T) {
	keyring.MockInit()
	t.Setenv(EnvVar, "")
	got, err := Store{Dir: t.TempDir()}.Load()
	if got != "" || err != nil {
		t.Fatalf("load = %q, %v", got, err)
	}
}
