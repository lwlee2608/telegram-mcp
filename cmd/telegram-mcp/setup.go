package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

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
	noRegister := flags.Bool("no-register", false, "do not register the server with Claude Code")
	wait := flags.Duration("wait", 2*time.Minute, "how long to wait for the bot to be added to a channel")
	_ = flags.Parse(args)

	if err := doSetup(*noRegister, *wait); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
	fmt.Println("Done. Restart Claude Code, then run /mcp to check.")
}

func doSetup(noRegister bool, wait time.Duration) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}

	opts := setup.Options{
		ConfigDir: dir,
		BaseURL:   telegram.DefaultBaseURL,
		Out:       os.Stdout,
		Clipboard: readClipboard,
		Open:      openURL,
		Wait:      wait,
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		opts.Prompt = promptToken
	}
	if err := setup.Run(context.Background(), opts); err != nil {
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

func readClipboard() string {
	text, _ := clipboard.ReadAll()
	return text
}

func promptToken() (string, error) {
	fmt.Print("Paste bot token: ")
	text, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	return string(text), err
}

func openURL(url string) {
	switch {
	case runtime.GOOS == "darwin":
		_ = exec.Command("open", url).Start()
	case os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "":
		_ = exec.Command("xdg-open", url).Start()
	}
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
