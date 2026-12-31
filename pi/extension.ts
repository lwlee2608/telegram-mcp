import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { readFileSync, realpathSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { isAbsolute, join } from "node:path";
import { fileURLToPath } from "node:url";

const sendTool = "mcp__telegram__send_message";
const editTool = "mcp__telegram__edit_message";
const reactTool = "mcp__telegram__react_to_message";
const documentTool = "mcp__telegram__send_document";
const stickerTool = "mcp__telegram__send_sticker";
const photoTool = "mcp__telegram__send_photo";

type Chat = { id: number; title?: string; username?: string };

// Never let message text or a chat or file name control the approval dialog.
function preview(value: string, multiline = false): string {
	return value.replace(/[\p{Cc}\p{Bidi_Control}\u2028\u2029]/gu, (ch) =>
		multiline && ch === "\n" ? ch : "\\u" + ch.charCodeAt(0).toString(16).padStart(4, "0"),
	);
}

// Keep the destination next to the choices even when the preview scrolls off screen.
function approvalBody(title: string, body: string): string {
	return preview(body, true) + "\n\n" + preview(title);
}

function onlyAllowedChat(): Chat | undefined {
	const dir = process.env.XDG_CONFIG_HOME || join(homedir(), ".config");
	try {
		const chats: Chat[] = JSON.parse(readFileSync(join(dir, "telegram-mcp", "config.json"), "utf8")).allowed_chats ?? [];
		return chats.length === 1 ? chats[0] : undefined;
	} catch {
		return undefined;
	}
}

function fileVersion(path: string): string | undefined {
	const stat = statSync(path, { throwIfNoEntry: false });
	return stat && [stat.dev, stat.ino, stat.size, stat.mtimeMs].join(":");
}

export default function (pi: ExtensionAPI) {
	pi.registerMcpServer("telegram", {
		command: fileURLToPath(new URL("../scripts/telegram-mcp", import.meta.url)),
		description: "Post, edit, read, and react to messages in the user's Telegram channel or group, and send and download files",
		// Older hooks do not confirm edits, stickers or photos. Advertise each approval separately.
		env: { TELEGRAM_MCP_CLIENT_CONFIRMS: "1", TELEGRAM_MCP_CLIENT_CONFIRMS_EDITS: "1", TELEGRAM_MCP_CLIENT_CONFIRMS_STICKERS: "1", TELEGRAM_MCP_CLIENT_CONFIRMS_PHOTOS: "1" },
	});

	// Pi runs tools without approval; posts, edits, and reactions are public, so ask for each.
	pi.on("tool_call", async (event, ctx) => {
		if (event.toolName === editTool) {
			const input = event.input as { chat?: string; message_id?: number; text?: string; code_blocks?: boolean };
			if (!input.chat || !Number.isSafeInteger(input.message_id) || (input.message_id ?? 0) <= 0) {
				return { block: true, reason: "A Telegram edit needs a chat and a positive message ID." };
			}
			const title = `Replace Telegram message ${input.message_id} in ${input.chat}${input.code_blocks ? " (code blocks)" : ""}?`;
			const ok = ctx.hasUI && (await ctx.ui.confirm(preview(title), approvalBody(title, input.text ?? "")));
			if (!ok) return { block: true, reason: "The user did not approve this Telegram edit." };
			return;
		}
		if (event.toolName === reactTool) {
			const input = event.input as { chat?: string; message_id?: number; emoji?: string };
			const what = input.emoji ? `React ${input.emoji} to` : "Remove the bot's reaction from";
			const ok = ctx.hasUI && (await ctx.ui.confirm(preview(`${what} Telegram message ${input.message_id ?? ""} in ${input.chat ?? ""}?`), ""));
			if (!ok) return { block: true, reason: "The user did not approve this Telegram reaction." };
			return;
		}
		if (![sendTool, documentTool, stickerTool, photoTool].includes(event.toolName)) return;
		const input = event.input as { chat?: string; text?: string; code_blocks?: boolean; path?: string; file_id?: string; caption?: string; reply_to?: number; quote?: string };
		if (input.reply_to !== undefined && (!Number.isSafeInteger(input.reply_to) || input.reply_to <= 0)) {
			return { block: true, reason: "A Telegram reply needs a positive message ID." };
		}
		if (input.reply_to !== undefined && !input.chat) {
			return { block: true, reason: "A Telegram reply needs an explicit chat." };
		}
		let target = input.chat ?? "";
		if (!target) {
			const chat = onlyAllowedChat();
			if (chat) {
				input.chat = String(chat.id);
				target = chat.username ? `@${chat.username}` : `${chat.title ?? ""} (${chat.id})`.trim();
			}
		}
		const reply = input.reply_to ? `as a reply to message ${input.reply_to}` : "";
		const quote = input.quote ? `${input.quote.replace(/\r\n?/g, "\n").replace(/^/gm, "> ")}\n\nReply:\n` : "";
		const sticker = event.toolName === stickerTool;
		const photo = event.toolName === photoTool;
		const file = event.toolName === documentTool || photo || (sticker && !!input.path);
		let what = sticker ? `Send sticker ${input.file_id ?? ""}` : "Post";
		let approved: string | undefined;
		if (file) {
			if (!isAbsolute(input.path ?? "")) return { block: true, reason: "Sending a file to Telegram needs an absolute path." };
			try {
				// Approve and send the symlink's target, not the name the agent gave.
				input.path = realpathSync(input.path ?? "");
				approved = fileVersion(input.path);
				const size = statSync(input.path).size;
				what = `Send ${sticker ? "sticker " : photo ? "photo " : ""}${input.path} (${size < 1 << 20 ? `${(size / 1024).toFixed(1)} KB` : `${(size / (1 << 20)).toFixed(1)} MB`})`;
			} catch (err) {
				return { block: true, reason: `Cannot read ${input.path}: ${(err as Error).message}` };
			}
		}
		const title = [`${what} to Telegram`, target, reply, input.code_blocks ? "(code blocks)" : ""].filter(Boolean).join(" ") + "?";
		const ok = ctx.hasUI && (await ctx.ui.confirm(preview(title), approvalBody(title, quote + ((file ? input.caption : input.text) ?? ""))));
		if (!ok) return { block: true, reason: "The user did not approve this Telegram post." };
		if (file && (!approved || fileVersion(input.path ?? "") !== approved)) {
			return { block: true, reason: `Nothing was sent: ${input.path} changed while the user looked at the prompt; send it again.` };
		}
	});
}
