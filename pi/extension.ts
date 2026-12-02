import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const tool = "mcp__telegram__send_message";

type Chat = { id: number; title?: string; username?: string };

function onlyAllowedChat(): Chat | undefined {
	const dir = process.env.XDG_CONFIG_HOME || join(homedir(), ".config");
	try {
		const chats: Chat[] = JSON.parse(readFileSync(join(dir, "telegram-mcp", "config.json"), "utf8")).allowed_chats ?? [];
		return chats.length === 1 ? chats[0] : undefined;
	} catch {
		return undefined;
	}
}

export default function (pi: ExtensionAPI) {
	pi.registerMcpServer("telegram", {
		command: fileURLToPath(new URL("../scripts/telegram-mcp", import.meta.url)),
		description: "Post and read messages in the user's Telegram channel or group",
	});

	// Pi runs tools without approval; posting is public, so ask for each send.
	pi.on("tool_call", async (event, ctx) => {
		if (event.toolName !== tool) return;
		const input = event.input as { chat?: string; text?: string };
		let target = input.chat ?? "";
		if (!target) {
			const chat = onlyAllowedChat();
			if (chat) {
				input.chat = String(chat.id);
				target = chat.username ? `@${chat.username}` : `${chat.title ?? ""} (${chat.id})`.trim();
			}
		}
		const ok = ctx.hasUI && (await ctx.ui.confirm(`Post to Telegram ${target}`.trim() + "?", input.text ?? ""));
		if (!ok) return { block: true, reason: "The user did not approve this Telegram post." };
	});
}
