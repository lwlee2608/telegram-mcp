# telegram-mcp

Local stdio MCP server that lets Claude Code post to a Telegram channel through a bot.

## Tool

`send_message(chat?, text)` posts plain text to an allowed chat. `chat` is `@channelusername` or a numeric chat id (`-100...`). Omit it when only one chat is allowed.

## Setup

1. In Telegram, create a bot with [@BotFather](https://t.me/BotFather) and copy the token.
2. In a terminal, or inside Claude Code with `!`:

```sh
go install github.com/lwlee2608/telegram-mcp/cmd/telegram-mcp@latest
telegram-mcp setup
```

`go install` puts the binary in `$(go env GOPATH)/bin`; make sure that directory is on your `PATH`.

Setup:

- reads the token from the clipboard (or the stored token, or a hidden prompt in a terminal), checks it with Telegram, and never prints it;
- saves the token to the system keyring (macOS Keychain, Linux Secret Service), or to `~/.config/telegram-mcp/token` (mode 0600) when no keyring is available;
- opens a Telegram link that adds the bot to a channel with only the "Post messages" right, and waits up to 2 minutes (`--wait`) for you to pick the channel. On a host with no browser, open the printed link yourself;
- adds the channel to `~/.config/telegram-mcp/config.json`;
- registers the server with `claude mcp add -s user telegram` (skip with `--no-register`).

Restart Claude Code, then run `/mcp` to check. Run `telegram-mcp setup` again to add another channel.

Setup allows only a channel the bot is made admin of while setup waits; updates from before the run and channel posts are ignored. If the bot is already in the channel, remove it there first, then add it again with the link. Check the "Allowed chat added" lines, and edit `config.json` to remove a chat.

In the default permission mode, Claude Code asks before each `send_message` call. Do not add it to `permissions.allow`. Auto or bypass modes may skip the prompt.

## Config

| Item | Where |
|------|-------|
| Bot token | `TELEGRAM_BOT_TOKEN` env var, else system keyring, else `~/.config/telegram-mcp/token` |
| Allowed chats | `~/.config/telegram-mcp/config.json` (re-read on each send) |
| Log level | `LOG_LEVEL` env var, default `info` |

`~/.config` follows `XDG_CONFIG_HOME` when set. Do not keep `TELEGRAM_BOT_TOKEN` exported in your shell profile: it overrides the stored token and is visible to every command Claude Code runs. The server rejects every chat that is not in the allowlist, and it sends nothing while the allowlist is empty.

Logs go to stderr; stdout carries MCP traffic.
