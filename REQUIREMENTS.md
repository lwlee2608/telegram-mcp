# Requirements

## Goal

A self-built MCP server that lets Claude Code send Telegram messages to a channel on the user's behalf.

## Must

- Run as a local stdio MCP server, registered with `claude mcp add`.
- Tool `send_message(chat, text)`: post text to a channel. `chat` is optional when only one chat is allowed.
- Claude Code asks the user to approve each send (default MCP permission behavior; do not auto-allow).
- Never commit credentials. Never print the token.
- Account: Telegram bot, added as channel admin. Posts show the channel name.
- Language: Go, with the official MCP Go SDK and direct Bot API HTTPS calls.
- Install with `go install`. Support macOS and Linux.
- `telegram-mcp setup`: as few user steps as possible. Read the token (clipboard, stored, or hidden prompt), store it in the system keyring (file fallback), open the Telegram "add bot to channel" link and wait for the user to pick a channel, save it to the allowlist, register with Claude Code (user scope).
- Token lookup: env var, then keyring, then file.
- The server only posts to allowed chats, and posts nothing while the allowlist is empty.

## Open

- More tools: edit/delete message, send photo/file, read recent messages.
- Claude Code plugin that owns the MCP registration (setup already has `--no-register`).

## Later (separate project)

- "Clone" bot: an AI that replies in the user's style. It drafts replies for the user to approve, and does not auto-send.
