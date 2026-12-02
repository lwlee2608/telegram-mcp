import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { fileURLToPath } from "node:url";

const tool = "mcp__telegram__send_message";

export default function (pi: ExtensionAPI) {
	pi.registerMcpServer("telegram", {
		command: fileURLToPath(new URL("../scripts/telegram-mcp", import.meta.url)),
		description: "Post messages to the user's Telegram channel",
	});

	// Pi runs tools without approval; posting is public, so ask for each send.
	pi.on("tool_call", async (event, ctx) => {
		if (event.toolName !== tool) return;
		const input = event.input as { chat?: string; text?: string };
		const ok = ctx.hasUI && (await ctx.ui.confirm(`Post to Telegram ${input.chat ?? ""}`.trim() + "?", input.text ?? ""));
		if (!ok) return { block: true, reason: "The user did not approve this Telegram post." };
	});
}
