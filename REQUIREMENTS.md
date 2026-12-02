# Requirements

## Goal

A self-built MCP server that lets Claude Code and pi send Telegram messages to a channel or group on the user's behalf.

## Must

- Run as a local stdio MCP server, registered with `claude mcp add`.
- Tool `send_message(chat, text)`: post text to a channel. `chat` is optional when only one chat is allowed.
- Claude Code asks the user to approve each send (default MCP permission behavior; do not auto-allow).
- Never commit credentials. Never print the token.
- Account: Telegram bot, added as channel admin. Posts show the channel name.
- Language: Go, with the official MCP Go SDK and direct Bot API HTTPS calls.
- Install as a Claude Code plugin, a pi package, or with `go install`. Support macOS and Linux. The plugin and package download release binaries and check the checksum.
- Pi does not ask before tool calls, so the pi package asks the user to approve each send, and blocks sends when there is no UI.
- `telegram-mcp setup`: as few user steps as possible. Read the token (clipboard, stored, or hidden prompt), store it in the system keyring (file fallback), check each allowed chat and remove chats the bot left, then wait for the user to add the bot to a channel (link) or a group (Add members), or to send a one-time `/connect` code in a chat the bot is already in. Register with Claude Code (user scope) unless run by the plugin.
- `telegram-mcp status`: show the bot and whether it can post to each allowed chat, without changes.
- Token lookup: env var, then keyring, then file.
- The server only posts to allowed chats, and posts nothing while the allowlist is empty.

## Open

- More tools: edit/delete message, send photo/file, read recent messages.

## Later (separate project)

- "Clone" bot: an AI that replies in the user's style. It drafts replies for the user to approve, and does not auto-send.
