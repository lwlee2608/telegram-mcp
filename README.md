# telegram-mcp

Local stdio MCP server that lets Claude Code post to a Telegram channel through a bot.

## Tool

`send_message(chat, text)` posts plain text. `chat` is `@channelusername` or a numeric chat id (`-100...`).

## Setup

1. Create a bot with [@BotFather](https://t.me/BotFather) and copy the token.
2. Add the bot to the channel as an admin with "Post messages".
3. Build: `make build`
4. Export `TELEGRAM_BOT_TOKEN` in the shell that starts Claude Code. The server inherits it, so the token is not saved in any Claude config.
5. Register with Claude Code:

```sh
claude mcp add telegram -- "$PWD/bin/telegram-mcp"
```

Do not pass the token with `-e`: it saves a plaintext copy in `~/.claude.json` (or in the committed `.mcp.json` with `-s project`).

In the default permission mode, Claude Code asks before each `send_message` call. Do not add it to `permissions.allow`. Auto or bypass modes may skip the prompt.

## Env

| Var | Required | Default |
|-----|----------|---------|
| `TELEGRAM_BOT_TOKEN` | yes | |
| `LOG_LEVEL` | no | `info` |

Logs go to stderr; stdout carries MCP traffic.
