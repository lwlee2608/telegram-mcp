package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseRegistration(t *testing.T) {
	out := `telegram:
  Scope: Local config (private to you in this project)
  Status: ✔ Connected
  Type: stdio
  Command: /old/bin/telegram-mcp
  Args:

To remove this server, run: claude mcp remove telegram -s local
`
	reg := parseRegistration(out)
	if reg.command != "/old/bin/telegram-mcp" || reg.userScope || reg.remove != "claude mcp remove telegram -s local" {
		t.Fatalf("reg = %+v", reg)
	}

	reg = parseRegistration("telegram:\n  Scope: User config (available in all your projects)\n  Command: telegram-mcp\n")
	if !reg.userScope || reg.command != "telegram-mcp" || reg.remove != "claude mcp remove telegram" {
		t.Fatalf("reg = %+v", reg)
	}
}

func TestSameBinary(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "telegram-mcp")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(bin, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	for cmd, want := range map[string]bool{
		bin:                     true,
		link:                    true,
		"telegram-mcp":          true,
		"/old/bin/telegram-mcp": false,
		"":                      false,
	} {
		if got := sameBinary(cmd, bin); got != want {
			t.Errorf("sameBinary(%q) = %v", cmd, got)
		}
	}
}
