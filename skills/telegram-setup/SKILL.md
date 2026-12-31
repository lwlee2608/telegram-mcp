---
name: telegram-setup
description: Set up telegram-mcp or check it - save the Telegram bot token, allow a channel or group to post to and read, let the agent read the user's DMs to the bot, and let the bot read all group messages. Use when the user asks to set up, configure, check, or fix Telegram posting or reading, to add a channel or group, to read the user's DMs to the bot, when read_messages misses group messages, or when send_message, edit_message, send_document, send_photo, send_sticker, read_messages, react_to_message, or get_attachment fails with "no bot token", "no allowed chats", "not allowed", or a Telegram error about the chat.
---

# Telegram setup

The launcher is `../../scripts/telegram-mcp`, relative to this skill directory. Use its absolute path. Never ask the user to paste the bot token into the chat, and never print it. Setup reads the token from the clipboard.

The user cannot see a command's output until the command ends. So get every fact the user needs before the long command starts, and tell the user each step in plain words.

1. Run `<launcher> status`. It is fast and changes nothing.
   - The user only asked to check: report the result, whatever it is, and stop. Offer setup when it is not "Ready."; run setup only after the user agrees. "Ready to read DMs from <owner>; no chat to post to yet." means reading the user's DMs works: offer to add a chat only if the user wants to post or read a group or channel.
   - It says there is no bot token, or the user wants another bot: tell the user to create a bot with @BotFather (`/newbot`) if needed and copy its token to the clipboard. Wait until the user says it is copied.
   - It says "privacy mode on" and the user wants the agent to read group messages: do "Read all group messages" below. For a group not added yet, do it before step 5, so the bot joins with privacy mode already off.
2. Run `<launcher> setup --no-register --no-wait`. It saves a new token from the clipboard, prints the bot as "Token valid: @<bot>", and checks each allowed chat. It removes a chat the bot is no longer in and prints "Removed". Report "Bot changed" and "Removed" lines to the user. If it says "another telegram-mcp process is reading", another setup run or a read holds the updates and no chat change was saved: wait until it ends, then run this step again. If the user only wanted a new token, stop here.
3. Make a connect code: run `od -An -N4 -tu4 /dev/urandom` and use the last 6 digits.
4. Ask the user whether the chat is a channel or a group, unless the user already said. Then tell the user, with the real bot username and code, that setup waits 2 minutes and accepts any one of these:
   - Channel: a Telegram link opens; pick the channel and keep the "Post messages" right. A channel posts under its own name.
   - Group: in the group, use Add members and search @<bot>. A member who is not an admin can do this when the group lets members add members. Posts show as the bot.
   - The bot is already in the chat: send `/connect@<bot> <code>` in that chat, then delete that message. This also works if sent before the wait starts.
   Tell the user to add the bot to a channel or group only after you say the wait has started: setup ignores a join from before it starts. Wait until the user is ready.
5. Say "Starting the 2-minute wait now", then in the same reply run `<launcher> setup --no-register --code <code>`, and add `--group` for a group: it stops the channel link from opening. Give it at least 3 minutes: set the tool timeout to 180000 ms when the tool has one. `--no-register` is required: the plugin or package already registers the server.
6. Report the result in one or two lines:
   - "Allowed chat added" or "Chat already allowed": name that chat.
   - "Cannot post": tell the user what to fix in Telegram (for example, give the bot the "Post messages" right).
   - No such line, or "no channel or group found": nothing arrived. If the user added the bot before the wait started, the user removes it and adds it again during the next wait, or sends the connect command. Run step 5 again with a new code.
   - "another program is reading": a second program uses the same bot. The user stops it during setup, or creates a separate bot for telegram-mcp.
   - "another telegram-mcp process is reading": another setup run, or a read in another session, holds the updates. Wait until it ends, then run step 5 again with the same code.
7. No restart is needed: the server reads the token and the allowed chats on each call. Offer to post a test message with `send_message`, to read the chat with `read_messages`, to react to a message with `react_to_message`, or to download a message's file with `get_attachment`.

## Read the user's DMs to the bot

This is its own setup run, apart from adding a chat. Do steps 1 and 2 first if the token is not saved yet.

1. Make a new connect code as in step 3. Never reuse a code that was posted in a group or channel: its members saw it.
2. Tell the user, with the real bot username and code: open a private chat with @<bot> and send `/connect <code>`. It works during the 2-minute wait, or before it starts.
3. Run `<launcher> setup --no-register --owner --code <code>`, with the same tool timeout as step 5.
4. Report the result:
   - "Owner recorded": read the account named on that line back to the user, and ask whether it is the user's own account. If it is not, someone else sent the code first: run this section again with a new code. If it is, the agent can now read that account's DMs to the bot with `read_messages`. DMs from anyone else are dropped; only a pending DM `/connect <code>` is kept, with the code and the sender's id, name and username, until the next `setup --owner` run.
   - "Owner changed": tell the user the old account no longer counts, and its stored DMs are deleted.
   - "no DM with the code arrived": run this section again with a new code.
   - "more than one account" or "posted in a group or channel": others may know the code, so no owner was recorded. Run this section again with a new code that only the user sees.

## Read all group messages

A bot with privacy mode on (the default) sees only commands and replies in a group where it is not an admin, so `read_messages` misses the rest. Channel posts are not affected.

1. Tell the user: in @BotFather, send `/setprivacy`, pick @<bot>, and choose "Disable".
2. Telegram applies this only when the bot joins a group. So for each allowed group, the user removes the bot from the group and adds it again. The group stays allowed; do not run setup while the bot is out of the group, because setup removes a chat the bot left.
3. Run `<launcher> status` and check it says "Sees all group messages".

The bot sees only messages sent while it is in the chat, never older ones.
