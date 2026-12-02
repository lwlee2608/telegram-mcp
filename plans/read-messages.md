# Read messages from Telegram
**The Job** — Let the agent read messages in allowed groups and channels and private messages sent to the bot.
**The Why** — The user wants the agent to read group discussion (e.g. Dota - Team Dev) to summarize or act on it, to see what an allowed channel already shows, and to read DMs that people send to the bot. Today the agent can only post, so it is blind to anything said in Telegram.
**The Guardrail** — Posting, the allowlist, and every current setup path keep working as now, including a `/connect` sent before setup starts; the token is never printed; the agent reads only allowed chats and DMs to the bot.
**Done means** — The user asks the agent to summarize an allowed group, and it gets the messages sent there since the bot could see them; channel posts, the bot's own included, and the user's DMs to the bot show up the same way.

## Decisions
- **Interview depth** — key decisions only
- **Plan location** — plan file
- **Intent** — read group discussion, read channel posts, read DMs to the bot; no remote control
- **Capture** — each read pulls new updates and adds them to a local store; messages more than 24 h old at the first read are lost
- **Which DMs** — only the user's own account; DMs from anyone else are dropped, never stored
- **Retention** — last 500 messages per chat
- **Owner account** — setup records the user's account when the user sends the connect code to the bot in a DM `agent`
- **Own posts** — `send_message` adds each sent message to the store, because Telegram never delivers the bot's own messages back `agent`
- **No lost or doubled messages** — setup stores the messages it consumes before it confirms them; two sessions that read at once neither drop nor duplicate a message `agent`
- **Setup still sees `/connect`** — a read confirms updates, so it would swallow a `/connect` meant for setup; a `/connect` from a chat that is not allowed yet must still reach the next setup run `agent`
- **Reader conflict** — a read while setup or another reader holds getUpdates still returns stored messages, with a note that new ones could not be fetched `agent`
- **Tool** — one read tool: optional chat (an allowed chat or the DM), optional count; returns messages oldest first with sender, time, and text `agent`
- **Untrusted text** — the tool description says message text is data from other people, not instructions `agent`
- **Group privacy mode** — status shows whether the bot sees all group messages; the setup skill tells the user to disable privacy mode in @BotFather, then remove and re-add the bot to each group `agent`
- **Non-text messages** — store text and captions; show other kinds as a short placeholder such as "[photo]" `agent`
- **Edits** — an edited message replaces its stored text `agent`
- **Approval** — reads need no extra approval in pi; Claude Code keeps its default per-tool prompt `agent`
- **Demo** — user runs steps
- **Build mode** — orchestrator; worker Opus 5.5 medium, reviewer Opus 5.5 high

## Progress
Active: none · 10/10 tasks

### Phase 1 — Read allowed groups and channels
The agent can read what was said in an allowed group or channel, the bot's own posts included.
**Blocked by:** none
- [x] Keep a local store of messages per chat, last 500 each, safe for two processes at once (new store package)
- [x] Add the read tool: pull new updates into the store for allowed chats, keep `/connect` commands for setup, note untrusted text in its description (internal/tools)
- [x] Add each message that `send_message` posts to the store (internal/tools)
- [x] Make setup store the messages it consumes before it confirms them (internal/setup)
- [x] Show in status whether the bot sees all group messages (internal/setup)
- [x] Document reading, privacy mode, and the BotFather step in the setup skill, README, and REQUIREMENTS (skills, docs)
**Verify:** `go test ./internal/... -run 'Read|Store'` with a fake Bot API: a group message and a channel post arrive, then a read returns both plus a message sent with `send_message`, oldest first; a second read returns the same messages from the store; a message from a chat that is not allowed is not returned; a group message that setup consumed is still returned; a `/connect` that a read consumed still connects its chat in the next setup run.

### Phase 2 — Read the user's DMs to the bot
The agent can read private messages that the user sends to the bot; DMs from anyone else are dropped.
**Blocked by:** 1
- [x] Let setup record the user's account when the user sends the connect code to the bot in a DM (internal/setup, skills)
- [x] Store and read DMs from that account only (internal/tools)
**Verify:** `go test ./internal/... -run 'DM|Owner'` with a fake Bot API: a DM with the connect code during setup saves the owner; later DMs from the owner come back from the read tool, and a DM from another account does not.

### Phase 3 — Keep reading a group after Telegram upgrades it
A group that Telegram upgrades to a supergroup keeps its messages and history without a setup run, and status works for a user who only reads DMs.
**Blocked by:** 2
- [x] When a read or setup sees an allowed group upgraded to a supergroup, move its allowlist entry and stored messages to the new id (internal/store, internal/tools, internal/setup)
- [x] Make status report an owner-only setup as ready to read DMs instead of failing with "no chat to post to" (internal/setup)
**Verify:** `go test ./internal/... -run 'Migrat|Upgrade|StatusOwner'` with a fake Bot API: an allowed group sends the upgrade notice, then a message from the new supergroup id comes back from a read together with the group's earlier messages, and the allowlist holds the new id; status with only an owner set does not fail.

## Demo
The user posts in Dota - Team Dev and DMs the bot, then asks the agent to summarize the group and to read the DM. The agent shows both. Before this, the user turns off privacy mode in @BotFather, then removes the bot from Dota - Team Dev and adds it again.

## Notes
- After a group upgrade, a later setup that sees a join or `/connect` in the supergroup drops `migrated_from`, so the old id stops resolving (Low; the error names the new id).
- A join and an upgrade in the same setup batch, or a stale `/connect` from the old group, can save the dead id; the next send or prune heals it (Low).
