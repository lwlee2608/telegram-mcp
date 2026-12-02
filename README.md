# telegram-mcp

Local stdio MCP server that lets Claude Code post to a Telegram channel through a bot.

## Tool

`send_message(chat?, text)` posts plain text to an allowed chat. `chat` is `@channelusername` or a numeric chat id (`-100...`). Omit it when only one chat is allowed.

## Setup

In Telegram:

1. Create a bot with [@BotFather](https://t.me/BotFather) and copy the token.
2. Add the bot to the channel as an admin with only "Post messages".
3. Post any message in the channel, so setup can find it.

Then, in a terminal or inside Claude Code with `!`:

```sh
go install github.com/lwlee2608/telegram-mcp/cmd/telegram-mcp@latest
telegram-mcp setup --clipboard
```

`go install` puts the binary in `$(go env GOPATH)/bin`; make sure that directory is on your `PATH`.

Setup:

- reads the token from the clipboard, checks it with Telegram, and never prints it. Without `--clipboard`, it reuses the stored token, or prompts with hidden input in a terminal when none is stored;
- saves the token to the system keyring (macOS Keychain, Linux Secret Service), or to `~/.config/telegram-mcp/token` (mode 0600) when no keyring is available;
- adds the channels where the bot is admin to `~/.config/telegram-mcp/config.json`;
- registers the server with `claude mcp add -s user telegram` (skip with `--no-register`).

Restart Claude Code, then run `/mcp` to check. To add another channel, post in it and run `telegram-mcp setup` again. Telegram keeps updates for 24 hours and setup reads the oldest 100, so post again if setup finds nothing.

Setup allows every channel where the bot is admin. Anyone who knows the bot's username can add it to their own channel, so check the "Allowed chat added" lines. To remove a chat, edit `config.json`.

In the default permission mode, Claude Code asks before each `send_message` call. Do not add it to `permissions.allow`. Auto or bypass modes may skip the prompt.

## Config

| Item | Where |
|------|-------|
| Bot token | `TELEGRAM_BOT_TOKEN` env var, else system keyring, else `~/.config/telegram-mcp/token` |
| Allowed chats | `~/.config/telegram-mcp/config.json` (re-read on each send) |
| Log level | `LOG_LEVEL` env var, default `info` |

`~/.config` follows `XDG_CONFIG_HOME` when set. Do not keep `TELEGRAM_BOT_TOKEN` exported in your shell profile: it overrides the stored token and is visible to every command Claude Code runs. The server rejects every chat that is not in the allowlist, and it sends nothing while the allowlist is empty.

Logs go to stderr; stdout carries MCP traffic.
