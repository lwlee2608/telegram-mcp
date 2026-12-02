# Requirements

## Goal

A self-built MCP server that lets Claude Code send Telegram messages to a channel on the user's behalf.

## Must

- Run as a local stdio MCP server, registered with `claude mcp add`.
- Tool `send_message(chat, text)`: post text to a channel.
- Claude Code asks the user to approve each send (default MCP permission behavior; do not auto-allow).
- Read credentials from env vars only. Never commit them.

## Proposed (not decided)

- Account: Telegram bot, added as channel admin. Posts show the channel name.
- Language: Go, with the official MCP Go SDK and direct Bot API HTTPS calls.

## Open

- More tools: edit/delete message, send photo/file, read recent messages.

## Later (separate project)

- "Clone" bot: an AI that replies in the user's style. It drafts replies for the user to approve, and does not auto-send.
