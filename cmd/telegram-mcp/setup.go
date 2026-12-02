package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	wait := flags.Duration("wait", 2*time.Minute, "how long to wait for the bot to be added to a chat")
	noWait := flags.Bool("no-wait", false, "save the token and check allowed chats, without waiting for a new chat")
	group := flags.Bool("group", false, "do not open or print the channel link, for adding a group")
	owner := flags.Bool("owner", false, "wait only for your DM to the bot with the connect code, and let the agent read your DMs to the bot")
	code := flags.String("code", "", "connect code (digits) for a chat the bot is already in; random when empty")
	_ = flags.Parse(args)
	if msg := flagError(*code, *owner, *noWait, *group); msg != "" {
		fmt.Fprintln(os.Stderr, "✗", msg)
		os.Exit(2)
	}

	if err := doSetup(*noRegister, setup.Options{Wait: *wait, NoWait: *noWait, Group: *group, Owner: *owner, Code: *code}); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
	if *noRegister {
		fmt.Println("Done.")
		return
	}
	fmt.Println("Done. Restart Claude Code, then run /mcp to check.")
}

func flagError(code string, owner, noWait, group bool) string {
	switch {
	case code != "" && !telegram.ValidCode(code):
		return "--code must be 4 to 10 digits"
	case owner && (noWait || group):
		return "--owner waits only for your DM, so it cannot be used with --no-wait or --group"
	case owner && code != "" && len(code) < 6:
		return "--code must be at least 6 digits with --owner"
	}
	return ""
}

func runStatus() {
	dir, err := config.Dir()
	if err == nil {
		err = setup.Status(context.Background(), setup.StatusOptions{ConfigDir: dir, BaseURL: telegram.DefaultBaseURL, Out: os.Stdout})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func doSetup(noRegister bool, opts setup.Options) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}

	opts.ConfigDir = dir
	opts.BaseURL = telegram.DefaultBaseURL
	opts.Out = os.Stdout
	opts.Clipboard = readClipboard
	opts.Open = openURL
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

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.Contains(exe, string(filepath.Separator)+"go-build") || strings.HasPrefix(exe, os.TempDir()) {
		fmt.Println("! Not registered: this is a temporary `go run` binary; run setup from an installed binary")
		return nil
	}

	if out, err := exec.Command(claude, "mcp", "get", serverName).Output(); err == nil {
		reg := parseRegistration(string(out))
		if reg.userScope && sameBinary(reg.command, exe) {
			fmt.Printf("✓ Already registered with Claude Code as %q\n", serverName)
			return nil
		}
		fmt.Printf("! %q is already registered with another command or scope (command: %s)\n", serverName, reg.command)
		fmt.Printf("  To replace it, run: %s, then run telegram-mcp setup again\n", reg.remove)
		return nil
	}

	if out, err := exec.Command(claude, "mcp", "add", "-s", "user", serverName, "--", exe).CombinedOutput(); err != nil {
		return fmt.Errorf("claude mcp add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	fmt.Printf("✓ Registered with Claude Code as %q (user scope)\n", serverName)
	return nil
}

type registration struct {
	command   string
	userScope bool
	remove    string
}

func parseRegistration(out string) registration {
	reg := registration{remove: "claude mcp remove " + serverName}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Command:"):
			reg.command = strings.TrimSpace(strings.TrimPrefix(line, "Command:"))
		case strings.HasPrefix(line, "Scope:"):
			reg.userScope = strings.Contains(line, "User config")
		case strings.Contains(line, "claude mcp remove"):
			reg.remove = line[strings.Index(line, "claude mcp remove"):]
		}
	}
	return reg
}

func sameBinary(command, exe string) bool {
	path, err := exec.LookPath(command)
	if err != nil {
		return false
	}
	a, errA := filepath.EvalSymlinks(path)
	b, errB := filepath.EvalSymlinks(exe)
	return errA == nil && errB == nil && a == b
}
