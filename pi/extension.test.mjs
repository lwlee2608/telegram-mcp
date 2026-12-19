import assert from "node:assert/strict";
import test from "node:test";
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
	assert.deepEqual(prompts, Array(2).fill(["Replace Telegram message 7 in -2 (code blocks)?", input.text]));
});
