# telegram-mcp

Local stdio MCP server that lets Claude Code or pi post to a Telegram channel or group through a bot.

## Tool

`send_message(chat?, text)` posts plain text to an allowed chat. `chat` is a `@username` or a numeric chat id (`-100...`). Omit it when only one chat is allowed.

## Install

### Claude Code plugin

```sh
claude plugin install telegram-mcp --marketplace lwlee2608/telegram-mcp
```

Then start a new Claude Code session and run `/telegram-mcp:telegram-setup`. It walks you through the bot token and the chat. Update with `claude plugin update telegram-mcp@telegram-mcp`, then restart Claude Code. Uninstall with `claude plugin uninstall telegram-mcp@telegram-mcp`.

Use a bot that no other program runs. Telegram lets only one program read a bot's updates, and setup needs them for 2 minutes.

### pi package

```sh
pi install git:github.com/lwlee2608/telegram-mcp
```

Start pi, then run `/skill:telegram-setup`. Uninstall with `pi remove git:github.com/lwlee2608/telegram-mcp`. Pi does not ask before tool calls, so the package asks you to approve each post, and it blocks posts in runs with no UI (`pi -p`).

The plugin and the package start the server with `scripts/telegram-mcp`. On first start, it downloads the release binary for the version in `.claude-plugin/plugin.json` to `~/.cache/telegram-mcp/<version>/`, and checks it against the release `checksums.txt`. That check finds a damaged download; it does not prove who published the release. Uninstall leaves the cache, the stored token, and `~/.config/telegram-mcp`.

### go install

```sh
go install github.com/lwlee2608/telegram-mcp/cmd/telegram-mcp@latest
telegram-mcp setup
```

`go install` puts the binary in `$(go env GOPATH)/bin`; make sure that directory is on your `PATH`. Setup registers the server with `claude mcp add -s user telegram` (skip with `--no-register`); restart Claude Code, then run `/mcp` to check. For pi, run `pi mcp add telegram -- telegram-mcp`; that entry has no approval prompt.

## Setup

First create a bot with [@BotFather](https://t.me/BotFather) (`/newbot`) and copy its token. In Claude Code or pi, the setup skill runs these commands for you.

`telegram-mcp setup`:

- reads the token from the clipboard (or the stored token, or a hidden prompt in a terminal), checks it with Telegram, and never prints it;
- saves the token to the system keyring (macOS Keychain, Linux Secret Service), or to `~/.config/telegram-mcp/token` (mode 0600) when no keyring is available;
- checks each allowed chat, and removes a chat the bot is no longer in;
- waits up to 2 minutes (`--wait`) for one of these, and adds that chat to `~/.config/telegram-mcp/config.json`:
  - **Channel:** pick it in the link that opens. The bot becomes admin with only the "Post messages" right. Posts show under the channel name.
  - **Group:** in the group, use Add members and add the bot. Posts show as the bot. Add `--group` to not open the channel link.
  - **Bot already in the chat:** send the printed `/connect@<bot> <code>` command there, then delete it.

`telegram-mcp setup --no-wait` saves the token and checks the chats without waiting. `telegram-mcp status` shows the bot and whether it can post to each allowed chat, and changes nothing.

The server reads the token and the allowed chats on each call, so no restart is needed after setup. Run setup again to add another chat. Setup ignores posts other than the connect command, and updates from before the run, except a connect command with the code given by `--code`. Edit `config.json` to remove a chat.

In the default permission mode, Claude Code asks before each `send_message` call. Do not add it to `permissions.allow`. Auto or bypass modes may skip the prompt.

## Config

| Item | Where |
|------|-------|
| Bot token | `TELEGRAM_BOT_TOKEN` env var, else system keyring, else `~/.config/telegram-mcp/token` |
| Allowed chats | `~/.config/telegram-mcp/config.json` (re-read on each send) |
| Log level | `LOG_LEVEL` env var, default `info` |

`~/.config` follows `XDG_CONFIG_HOME` when set. Do not keep `TELEGRAM_BOT_TOKEN` exported in your shell profile: it overrides the stored token and is visible to every command Claude Code runs. The server rejects every chat that is not in the allowlist, and it sends nothing while the allowlist is empty.

Logs go to stderr; stdout carries MCP traffic.

## Release

Set `version` in `.claude-plugin/plugin.json` on the PR branch, then tag that commit `v<version>` and push the tag. The release workflow checks that the tag matches, runs the tests, and publishes the binaries from `make dist`. Merge only after the release is published: plugin and pi installs follow `main`, and the launcher fails while the release for its version does not exist.

To test the plugin before a release, run `make dist`, then start Claude Code with `TELEGRAM_MCP_RELEASE_URL=file://$PWD/dist claude --plugin-dir .`. With this variable set, the launcher downloads the build again on each start, into `~/.cache/telegram-mcp/dev/`.
