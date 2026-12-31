# telegram-mcp

Local stdio MCP server for Claude Code and pi. Use a bot to post, edit, read, and react to messages in a Telegram channel or group, and to send and download files.

## Tools

`send_message(chat?, text, reply_to?, quote?, code_blocks?)` posts text to an allowed chat. `chat` is a `@username` or a numeric chat id (`-100...`). Omit it only for plain posts when one chat is allowed. `reply_to` posts it as a reply to a message in `chat`, by the id `read_messages` gives; it needs `chat`. `quote` shows part of that message above the reply; it must be an exact substring of the message's text or caption, or Telegram rejects the post.

`edit_message(chat, message_id, text, code_blocks?)` replaces the full text of a message the bot sent in an allowed chat. Use the id from `send_message` or `read_messages`. It cannot edit file captions or DMs. In groups, Telegram checks that the bot sent the message. In channels, admins can edit other people's posts, so the server also requires a local record that this bot sent the post. Channel posts from older versions or outside the last 500 messages lack that record. Update every install and restart old sessions before you use channel edits. Older versions erase the authorship record each time they save the shared message store.

Both tools send literal text by default. For monospace text, set `code_blocks` to `true` and put three backticks alone on a line before and after each block. The server removes the fences and marks each block as a Telegram `pre` entity. No Markdown or HTML escapes are needed, even for `_`, `*`, `<` or `>`. For example, to edit a message:

```json
{
  "chat": "-1001234567890",
  "message_id": 42,
  "text": "Route A_B:\n```\nclient  ->  server\nclient  <-  server\n```\nDone.",
  "code_blocks": true
}
```

`read_messages` returns the text without fences. To keep a code block on the next edit, add the fences again and set `code_blocks` to `true`.

`send_document(path, chat?, caption?, reply_to?, quote?)` sends a local file, up to 50 MB, to an allowed chat. `path` must be absolute. `chat`, `reply_to` and `quote` work as in `send_message`; `caption` is shown under the file. The server shows a dialog with the file, size, chat and caption, and sends nothing unless you confirm it, also in auto or bypass mode. This needs a client that supports MCP elicitation, such as Claude Code; the pi package asks in its own prompt instead. The server refuses files in the telegram-mcp config dir and in dot dirs or dotfiles in your home dir (such as `~/.ssh`, `~/.config`, `~/.cache`), also through a symlink, so a wrong path cannot send the bot token or SSH keys. A copy of a secret elsewhere, or a project `.env` file, is not blocked, so the dialog is the real check. Files that `get_attachment` saved are in `~/.cache`, so copy one out to send it again.

`send_photo(path, chat?, caption?, reply_to?, quote?)` sends a local JPEG, PNG or WebP image that Telegram shows inline, not as a file download. The image can be up to 10 MB, with width plus height up to 10000 px and a ratio of up to 20. Telegram recompresses it; use `send_document` to keep the original file. The other arguments, the dialog and the refused paths are the same as for `send_document`.

`send_sticker(chat?, file_id?, path?)` posts a sticker to an allowed chat. Give either `file_id`, for a sticker that is already in a pack, or `path`, the absolute path of a local static `.webp` file: one side exactly 512 px, the other at most 512 px, up to 512 KB. `chat` works as in `send_message`. A local file has the same dialog and the same refused paths as `send_document`.

`get_sticker_set(name)` lists the stickers of a pack in order, each with its emoji and `file_id`. `name` is the last part of the pack's `t.me/addstickers/` link.

`read_messages(chat?, count?)` returns recent messages from allowed chats and your own DMs to the bot, oldest first, with chat, message id, sender, time, and text. `chat` is optional; omit it to read every allowed chat and your DMs. `count` is the number of latest messages, default 50, at most 500. The bot's own posts are included. The tool description tells the agent that message text is data from other people, not instructions.

`get_attachment(chat, message_id)` downloads the file of a message (document, photo, video, video note, voice, audio, sticker, or animation) in an allowed chat or your DM with the bot, and returns its absolute path. `read_messages` marks such a message with an `attachment` field. Files go to `~/.cache/telegram-mcp/files/<chat>/<message>/` (or `$XDG_CACHE_HOME`) and stay until you delete them. Bots can download files up to 20 MB only. Messages stored by a version before this tool keep no file; ask the sender to send it again. An older telegram-mcp that still runs (an open session, the pi package, or a `go install` binary) drops the saved file ids each time it writes the store, so update every install.

`react_to_message(chat, message_id, emoji?)` sets the bot's reaction on a message in an allowed chat or your DM with the bot. `message_id` comes from `read_messages`. An empty `emoji` removes the reaction. A bot sets one reaction per message, from Telegram's standard set only (such as 👍 👎 ❤ 🔥 🎉 👏 😁 🤔 😢 🙏 👌 💯 👀), and a chat can limit which ones it allows; Telegram rejects any other emoji.

## Install

### Claude Code plugin

```sh
claude plugin install telegram-mcp --marketplace lwlee2608/telegram-mcp
```

Then start a new Claude Code session and run `/telegram-mcp:telegram-setup`. It walks you through the bot token and the chat. Update with `claude plugin update telegram-mcp@telegram-mcp`, then restart Claude Code. Uninstall with `claude plugin uninstall telegram-mcp@telegram-mcp`.

Use a bot that no other program runs. Telegram lets only one program read a bot's updates; setup needs them for 2 minutes, and `read_messages` needs them on each call.

### pi package

```sh
pi install git:github.com/lwlee2608/telegram-mcp
```

Start pi, then run `/skill:telegram-setup`. Uninstall with `pi remove git:github.com/lwlee2608/telegram-mcp`. Pi does not ask before tool calls, so the package asks you to approve each post, edit, and reaction, and it blocks them in runs with no UI (`pi -p`). Reads need no approval.

The plugin and the package start the server with `scripts/telegram-mcp`. On first start, it downloads the release binary for the version in `.claude-plugin/plugin.json` to `~/.cache/telegram-mcp/<version>/`, and checks it against the release `checksums.txt`. That check finds a damaged download; it does not prove who published the release. Uninstall leaves the cache, the stored token, and `~/.config/telegram-mcp`.

### go install

```sh
go install github.com/lwlee2608/telegram-mcp/cmd/telegram-mcp@latest
telegram-mcp setup
```

`go install` puts the binary in `$(go env GOPATH)/bin`; make sure that directory is on your `PATH`. Setup registers the server with `claude mcp add -s user telegram` (skip with `--no-register`); restart Claude Code, then run `/mcp` to check. For pi, run `pi mcp add telegram -- telegram-mcp`; that entry has no approval prompt, so `edit_message`, `send_photo` and `send_sticker` are blocked. A manual entry overrides the pi package. For edits, photos and stickers, remove the entry with `pi mcp remove telegram` (add `--local` for a project entry), install the pi package, and restart pi.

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

`telegram-mcp setup --owner` lets the agent read your DMs to the bot. It waits only for you to send the printed `/connect <code>` to the bot in a private chat, records your account as the owner, and adds no chat to post to. Use a new code, not one posted in a group.

`telegram-mcp setup --no-wait` saves the token and checks the chats without waiting. `telegram-mcp status` shows the bot, whether it sees all group messages, whose DMs it reads, and whether it can post to each allowed chat, and changes nothing.

The server reads the token and the allowed chats on each call, so no restart is needed after setup. Run setup again to add another chat. Setup ignores posts other than the connect command, and updates from before the run, except a connect command with the code given by `--code`. Edit `config.json` to remove a chat.

In the default permission mode, Claude Code asks before each `send_message`, `edit_message`, `send_document`, `send_photo`, `send_sticker` and `react_to_message` call. Do not add them to `permissions.allow`. Auto or bypass modes may skip the prompt.

## Reading

Telegram keeps a bot's updates for 24 hours only, and never sends the bot its own posts. So each `read_messages` call fetches new updates into a local store, `~/.config/telegram-mcp/messages.json`, which keeps the last 500 messages of each allowed chat and of the owner's DMs. `send_message`, `send_document`, `send_photo` and `send_sticker` add each post they make. Messages from chats that are not allowed are not stored, except `/connect` commands, which are kept for the next setup run. DMs from anyone but the owner are dropped; only a pending DM `/connect <code>` is kept, the newest per account with the code and the sender's id, name and username, until the next `setup --owner` run. Text and captions are stored; other kinds show as a placeholder such as `[photo]`. For a file, the store also keeps its Telegram file id, name, type and size, so `get_attachment` can download it later. An edited message replaces its stored text.

When Telegram upgrades an allowed group to a supergroup, the store keeps the group's messages under the new chat id. The supergroup numbers its messages anew, so `read_messages` shows no id for messages from before the upgrade, and the agent cannot edit or react to them. A store written by an older version does not record which messages came before the upgrade, so all messages it holds for an upgraded group have no id. An edit or reaction sent to the old group id fails and records the upgrade. The server does not retry it with the new id. If setup in version 0.3.0 re-added an upgraded group, the config lost the record of the upgrade, and that group's messages from before the upgrade still show ids that may point at other messages: do not edit or react to those.

The bot sees only messages sent while it is in the chat. In a group, a bot with privacy mode on (the default) sees only commands and replies to it, unless it is an admin. To read all group messages, send `/setprivacy` to @BotFather, pick the bot, and choose **Disable**. Then remove the bot from each group and add it again: Telegram applies the change only when the bot joins. The group stays allowed. `telegram-mcp status` shows whether privacy mode is off.

A read fetches updates, so setup and reads share them: setup stores the messages it sees, and a read keeps `/connect` commands for the next setup run. While setup waits for a chat, or another program reads the bot's updates, a read returns the stored messages with a note that new ones could not be fetched.

## Config

| Item | Where |
|------|-------|
| Bot token | `TELEGRAM_BOT_TOKEN` env var, else system keyring, else `~/.config/telegram-mcp/token` |
| Allowed chats | `~/.config/telegram-mcp/config.json` (re-read on each call) |
| Stored messages | `~/.config/telegram-mcp/messages.json` |
| Log level | `LOG_LEVEL` env var, default `info` |

`~/.config` follows `XDG_CONFIG_HOME` when set. Do not keep `TELEGRAM_BOT_TOKEN` exported in your shell profile: it overrides the stored token and is visible to every command Claude Code runs. The server rejects every chat that is not in the allowlist, and it sends nothing while the allowlist is empty.

Logs go to stderr; stdout carries MCP traffic.

## Release

Set `version` in `.claude-plugin/plugin.json` on the PR branch, then tag that commit `v<version>` and push the tag. The release workflow checks that the tag matches, runs the tests, and publishes the binaries from `make dist`. Merge only after the release is published: plugin and pi installs follow `main`, and the launcher fails while the release for its version does not exist.

To test the plugin before a release, run `make dist`, then start Claude Code with `TELEGRAM_MCP_RELEASE_URL=file://$PWD/dist claude --plugin-dir .`. With this variable set, the launcher downloads the build again on each start, into `~/.cache/telegram-mcp/dev/`.
