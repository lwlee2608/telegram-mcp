---
name: telegram-setup
description: Set up telegram-mcp - save the Telegram bot token and allow a channel to post to. Use when the user asks to set up or configure Telegram posting, or when send_message fails with "no bot token" or "no allowed chats".
---

# Telegram setup

The launcher is `../../scripts/telegram-mcp`, relative to this skill directory. Use its absolute path.

1. Before you run anything, tell the user:
   - Create a bot with @BotFather (`/newbot`) if they do not have one, and copy its token to the clipboard. Setup reads the token from the clipboard. Never ask the user to paste the token into the chat, and never print it.
   - Setup opens a Telegram link. In it, pick the channel and add the bot as admin, within 2 minutes. If the bot is already in that channel, remove it there first.

   Wait until the user says the token is copied. If a token is already saved, setup uses it, so the user can skip the copy.
2. Run `<launcher> setup --no-register`. Give the command at least 3 minutes: set the tool timeout to 180000 ms when the tool has one. `--no-register` is required: the plugin or package already registers the server.
3. Report the result in one or two lines:
   - An "Allowed chat added" or "Channel already allowed" line: name that channel.
   - No such line (also when the command succeeds because older channels are allowed): no new channel was added. Show the user the `https://t.me/` link from the output, and run the command again when the user is ready.
   - "copy it from @BotFather" or "not a bot token": ask the user to copy the token again, then run again.
4. No restart is needed: the server reads the token and the allowed channels on each call. Offer to post a test message with `send_message`.
