# telegram-mcp

Local stdio MCP server that lets Claude Code or pi post to a Telegram channel or group through a bot.

## Tool

`send_message(chat?, text)` posts plain text to an allowed chat. `chat` is a `@username` or a numeric chat id (`-100...`). Omit it when only one chat is allowed.

## Install

First create a bot with [@BotFather](https://t.me/BotFather) in Telegram and copy its token.

### Claude Code plugin

```sh
claude plugin marketplace add lwlee2608/telegram-mcp
claude plugin install telegram-mcp@telegram-mcp
```

Restart Claude Code, then run `/telegram-mcp:telegram-setup`. Uninstall with `claude plugin uninstall telegram-mcp@telegram-mcp`.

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

Setup:

- reads the token from the clipboard (or the stored token, or a hidden prompt in a terminal), checks it with Telegram, and never prints it;
- saves the token to the system keyring (macOS Keychain, Linux Secret Service), or to `~/.config/telegram-mcp/token` (mode 0600) when no keyring is available;
- opens a Telegram link that adds the bot to a channel with only the "Post messages" right, or with `--group` to a group as a plain member, and waits up to 2 minutes (`--wait`) for you to pick the chat. On a host with no browser, open the printed link yourself;
- adds the chat to `~/.config/telegram-mcp/config.json`.

The server reads the token and the allowed chats on each call, so no restart is needed after setup. Run setup again to add another channel or group. In a channel, posts show under the channel name; in a group, they show as the bot.

Setup allows only a channel the bot is made admin of, or a group the bot joins, while setup waits; updates from before the run and posts are ignored. If the bot is already in the chat, remove it there first, then add it again with the link. Check the "Allowed chat added" lines, and edit `config.json` to remove a chat.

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
