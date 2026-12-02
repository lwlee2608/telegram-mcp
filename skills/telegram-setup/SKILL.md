---
name: telegram-setup
description: Set up telegram-mcp - save the Telegram bot token and allow a channel or group to post to. Use when the user asks to set up or configure Telegram posting, add a channel or group, or when send_message fails with "no bot token" or "no allowed chats".
---

# Telegram setup

The launcher is `../../scripts/telegram-mcp`, relative to this skill directory. Use its absolute path.

1. Ask the user whether to add a channel or a group, unless the request already says which. In a channel, posts show under the channel name. In a group, they show as the bot.
2. Before you run anything, tell the user:
   - Create a bot with @BotFather (`/newbot`) if they do not have one, and copy its token to the clipboard. Setup reads the token from the clipboard. Never ask the user to paste the token into the chat, and never print it.
   - Setup opens a Telegram link. Within 2 minutes, pick the chat in it: for a channel, add the bot as admin; for a group, add the bot as a member, from the link or from the group's Add members screen. If the bot is already in that chat, remove it there first.

   Wait until the user says the token is copied. If a token is already saved, setup uses it, so the user can skip the copy.
3. Run `<launcher> setup --no-register`, with `--group` added for a group. Give the command at least 3 minutes: set the tool timeout to 180000 ms when the tool has one. `--no-register` is required: the plugin or package already registers the server.
4. Report the result in one or two lines:
   - An "Allowed chat added" or "Chat already allowed" line: name that chat.
   - No such line (also when the command succeeds because older chats are allowed): no new chat was added. Show the user the `https://t.me/` link from the output, and run the command again when the user is ready.
   - "copy it from @BotFather" or "not a bot token": ask the user to copy the token again, then run again.
5. No restart is needed: the server reads the token and the allowed chats on each call. Offer to post a test message with `send_message`.
