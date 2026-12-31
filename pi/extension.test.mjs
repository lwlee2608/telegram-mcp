import assert from "node:assert/strict";
import { realpathSync } from "node:fs";
import test from "node:test";
import { fileURLToPath } from "node:url";
import register from "./extension.ts";

test("edits require approval of the chat, message id and replacement text", async () => {
	let hook;
	register({
		registerMcpServer(name, config) {
			assert.equal(config.env.TELEGRAM_MCP_CLIENT_CONFIRMS_EDITS, "1");
		},
		on(name, fn) { if (name === "tool_call") hook = fn; },
	});
	const input = { chat: "-2", message_id: 7, text: "```\na  b\n```", code_blocks: true };
	const event = { toolName: "mcp__telegram__edit_message", input };
	const prompts = [];
	let approved = false;
	const ctx = { hasUI: true, ui: { confirm(...args) { prompts.push(args); return approved; } } };
	assert.equal((await hook(event, { hasUI: false })).block, true);
	assert.equal((await hook({ ...event, input: { ...input, chat: "" } }, ctx)).block, true);
	assert.equal((await hook(event, ctx)).block, true);
	approved = true;
	assert.equal(await hook(event, ctx), undefined);
	const title = "Replace Telegram message 7 in -2 (code blocks)?";
	assert.deepEqual(prompts, Array(2).fill([title, input.text + "\n\n" + title]));
});

test("approval previews escape controls without changing the message", async () => {
	let hook;
	register({ registerMcpServer() {}, on(name, fn) { if (name === "tool_call") hook = fn; } });
	const diagram = "A\n".repeat(30);
	const text = diagram + "\x1b[8mB\rC\u202e";
	for (const tool of ["edit_message", "send_message"]) {
		const input = { chat: "-2", text };
		if (tool === "edit_message") input.message_id = 7;
		let preview;
		const ctx = { hasUI: true, ui: { confirm(title, body) { preview = body; return true; } } };
		await hook({ toolName: "mcp__telegram__" + tool, input }, ctx);
		const target = tool === "edit_message" ? "Replace Telegram message 7 in -2?" : "Post to Telegram -2?";
		assert.equal(preview, diagram + "\\u001b[8mB\\u000dC\\u202e\n\n" + target);
		assert.equal(input.text, text);
	}
});

test("stickers require approval of the chat and the sticker", async () => {
	let hook;
	register({
		registerMcpServer(name, config) {
			assert.equal(config.env.TELEGRAM_MCP_CLIENT_CONFIRMS_STICKERS, "1");
		},
		on(name, fn) { if (name === "tool_call") hook = fn; },
	});
	const event = { toolName: "mcp__telegram__send_sticker", input: { chat: "-2", file_id: "CAAC" } };
	assert.equal((await hook(event, { hasUI: false })).block, true);
	let title;
	const ctx = { hasUI: true, ui: { confirm(t) { title = t; return true; } } };
	assert.equal(await hook(event, ctx), undefined);
	assert.equal(title, "Send sticker CAAC to Telegram -2?");
	const path = realpathSync(fileURLToPath(import.meta.url));
	assert.equal(await hook({ ...event, input: { chat: "-2", path } }, ctx), undefined);
	assert.ok(title.startsWith(`Send sticker ${path} (`));
});

test("photos require approval of the chat, the file and the caption", async () => {
	let hook;
	register({
		registerMcpServer(name, config) {
			assert.equal(config.env.TELEGRAM_MCP_CLIENT_CONFIRMS_PHOTOS, "1");
		},
		on(name, fn) { if (name === "tool_call") hook = fn; },
	});
	const path = realpathSync(fileURLToPath(import.meta.url));
	const event = { toolName: "mcp__telegram__send_photo", input: { chat: "-2", path, caption: "Q3" } };
	assert.equal((await hook(event, { hasUI: false })).block, true);
	let prompt;
	const ctx = { hasUI: true, ui: { confirm(...args) { prompt = args; return true; } } };
	assert.equal(await hook(event, ctx), undefined);
	assert.ok(prompt[0].startsWith(`Send photo ${path} (`));
	assert.equal(prompt[1], "Q3\n\n" + prompt[0]);
});
