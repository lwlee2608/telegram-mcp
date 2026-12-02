package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/atotto/clipboard"
	"golang.org/x/term"

	"github.com/lwlee2608/telegram-mcp/internal/config"
	"github.com/lwlee2608/telegram-mcp/internal/secret"
	"github.com/lwlee2608/telegram-mcp/internal/setup"
	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

const serverName = "telegram"

func runSetup(args []string) {
	flags := flag.NewFlagSet("setup", flag.ExitOnError)
	fromClipboard := flags.Bool("clipboard", false, "read the bot token from the clipboard")
	noRegister := flags.Bool("no-register", false, "do not register the server with Claude Code")
	_ = flags.Parse(args)

	if err := doSetup(*fromClipboard, *noRegister); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
	fmt.Println("Done. Restart Claude Code, then run /mcp to check.")
}

func doSetup(fromClipboard, noRegister bool) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}

	err = setup.Run(context.Background(), setup.Options{
		ConfigDir: dir,
		BaseURL:   telegram.DefaultBaseURL,
		Out:       os.Stdout,
		ReadToken: func() (string, error) { return readToken(dir, fromClipboard) },
	})
	if err != nil {
		return err
	}
	if os.Getenv(secret.EnvVar) != "" {
		fmt.Printf("! %s is set in this shell and overrides the stored token; remove the export\n", secret.EnvVar)
	}

	if noRegister {
		return nil
	}
	return register()
}

func readToken(dir string, fromClipboard bool) (string, error) {
	if fromClipboard {
		text, err := clipboard.ReadAll()
		if err != nil {
			return "", fmt.Errorf("read clipboard: %w", err)
		}
		return strings.TrimSpace(text), nil
	}

	if stored, err := (secret.Store{Dir: dir}).Load(); err == nil && stored != "" {
		return "", nil
	}

	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("no terminal for input; copy the token and run `telegram-mcp setup --clipboard`")
	}
	fmt.Print("Paste bot token: ")
	text, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	return strings.TrimSpace(string(text)), err
}

func register() error {
	claude, err := exec.LookPath("claude")
	if err != nil {
		fmt.Println("! claude CLI not found; register manually:")
		fmt.Printf("  claude mcp add -s user %s -- telegram-mcp\n", serverName)
		return nil
	}

	if exec.Command(claude, "mcp", "get", serverName).Run() == nil {
		fmt.Printf("✓ Already registered with Claude Code as %q\n", serverName)
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if out, err := exec.Command(claude, "mcp", "add", "-s", "user", serverName, "--", exe).CombinedOutput(); err != nil {
		return fmt.Errorf("claude mcp add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	fmt.Printf("✓ Registered with Claude Code as %q (user scope)\n", serverName)
	return nil
}
