# telegram-mcp

Local stdio MCP server that lets Claude Code post to a Telegram channel through a bot.

## Tool

`send_message(chat, text)` posts plain text. `chat` is `@channelusername` or a numeric chat id (`-100...`).

## Setup

1. Create a bot with [@BotFather](https://t.me/BotFather) and copy the token.
2. Add the bot to the channel as an admin with "Post messages".
3. Build: `make build`
4. Register with Claude Code (local scope, stored in `~/.claude.json`, not in the repo):

```sh
export TELEGRAM_BOT_TOKEN=...   # or set it in your shell profile
claude mcp add telegram -e TELEGRAM_BOT_TOKEN="$TELEGRAM_BOT_TOKEN" -- "$PWD/bin/telegram-mcp"
```

Do not use `-s project`: it writes the token to `.mcp.json`, which is committed.

In the default permission mode, Claude Code asks before each `send_message` call. Do not add it to `permissions.allow`. Auto or bypass modes may skip the prompt.

## Env

| Var | Required | Default |
|-----|----------|---------|
| `TELEGRAM_BOT_TOKEN` | yes | |
| `LOG_LEVEL` | no | `info` |

Logs go to stderr; stdout carries MCP traffic.
