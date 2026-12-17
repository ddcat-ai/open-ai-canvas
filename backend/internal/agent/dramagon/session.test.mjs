// 会话快照的验收：落库的 JSONL 能解析回运行时消息，本轮消息能按同一形状写回。
//
// 反例（各自会让哪条断言失败）：
//   - 只认第一条 user 消息、忽略 sessionJSONL → 用例 1 的历史条数为 0。
//   - 把会话内容写进 stdout 顶层非字符串字段 → 不在本文件，但 settled 契约由
//     bridge-loop.test.mjs 守；这里守的是「快照本身是合法 JSONL」。
//   - 坏行被静默跳过 → 用例 4 失败（恢复后的模型会在半截历史上重新开工）。
//   - assistant 不写 stopReason → 用例 3 失败（Go 侧 cloudAgentPiTurnSettled 判不出收尾）。

import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { SessionError, parseSessionJSONL, serializeSessionJSONL, sessionEntries, writeSessionFile } from "./session.mjs";

const USER = { role: "user", content: "先读取当前画布状态" };
const ASSISTANT_CALL = {
  role: "assistant",
  content: [
    { type: "text", text: "我先读一下画布。" },
    { type: "toolCall", id: "call-1", name: "canvas_get_state", arguments: {} },
  ],
};
const TOOL_RESULT = { role: "toolResult", toolCallId: "call-1", content: '{"nodes":[]}' };
const ASSISTANT_STOP = { role: "assistant", content: [{ type: "text", text: "画布上有 2 个节点。" }] };

function line(message) {
  return JSON.stringify({ type: "message", message });
}

test("带 sessionJSONL 的 run 能接上历史：解析回运行时消息，提示词接在末尾", () => {
  const jsonl = [line(USER), line(ASSISTANT_CALL), line(TOOL_RESULT)].join("\n") + "\n";
  const messages = parseSessionJSONL(jsonl);

  assert.equal(messages.length, 3);
  assert.deepEqual(messages[0], USER);
  assert.deepEqual(messages[1].content, ASSISTANT_CALL.content);
  assert.deepEqual(messages[2], TOOL_RESULT);
});

test("缺失或空快照表示新会话：解析结果是空历史，不抛错", () => {
  assert.deepEqual(parseSessionJSONL(undefined), []);
  assert.deepEqual(parseSessionJSONL(""), []);
  assert.deepEqual(parseSessionJSONL("   \n\n"), []);
});

test("写回的 JSONL 每行一个 message 条目，assistant 带 stopReason", () => {
  const jsonl = serializeSessionJSONL([USER, ASSISTANT_CALL, TOOL_RESULT, ASSISTANT_STOP]);
  const lines = jsonl.trimEnd().split("\n");
  assert.equal(lines.length, 4);

  const entries = lines.map((item) => JSON.parse(item));
  assert.ok(entries.every((entry) => entry.type === "message"));
  // 带工具调用的助手消息是 toolUse，最终回答是 stop（cloudAgentPiTurnSettled 认这个）。
  assert.equal(entries[1].message.stopReason, "toolUse");
  assert.equal(entries[3].message.stopReason, "stop");
  assert.deepEqual(entries[2].message, { role: "toolResult", toolCallId: "call-1", content: '{"nodes":[]}' });
  // 写回再解析必须还原历史（含 stopReason），再写一次逐字稳定：续轮才不会丢历史。
  const reparsed = parseSessionJSONL(jsonl);
  assert.deepEqual(reparsed[0], USER);
  assert.deepEqual(reparsed[1].content, ASSISTANT_CALL.content);
  assert.equal(reparsed[1].stopReason, "toolUse");
  assert.deepEqual(reparsed[2], TOOL_RESULT);
  assert.deepEqual(reparsed[3].content, ASSISTANT_STOP.content);
  assert.equal(reparsed[3].stopReason, "stop");
  assert.equal(serializeSessionJSONL(reparsed), jsonl);
});

test("坏行必须响亮失败：不静默跳过（恢复的 run 不能在半截历史上开工）", () => {
  assert.throws(() => parseSessionJSONL(`${line(USER)}\n{不是 JSON`), SessionError);
  assert.throws(() => parseSessionJSONL(line({ role: "assistant", content: [{ type: "toolCall", name: "x", arguments: {} }] })), SessionError);
  assert.throws(() => parseSessionJSONL(line({ role: "toolResult", content: "{}" })), SessionError);
  assert.throws(() => parseSessionJSONL(line({ role: "toolResult", toolCallId: "call-1", content: 42 })), SessionError);
  assert.throws(() => parseSessionJSONL(line({ role: "wizard", content: "x" })), SessionError);
  assert.throws(() => parseSessionJSONL(JSON.stringify({ type: "message" })), SessionError);
});

test("非 message 条目不参与对话历史，但整行仍必须是合法 JSON", () => {
  const jsonl = [JSON.stringify({ type: "metadata", revision: 3 }), line(USER)].join("\n") + "\n";
  assert.deepEqual(parseSessionJSONL(jsonl), [USER]);
  assert.throws(() => parseSessionJSONL(`${JSON.stringify({ type: "metadata" })}\n[]`), SessionError);
});

test("压缩摘要消息往返保持 compactionSummary 角色（Go 侧按它认运行时投影权威）", () => {
  const summary = { role: "compactionSummary", summary: "用户要读画布；已读到 2 个节点。" };
  const messages = parseSessionJSONL(serializeSessionJSONL([summary, ASSISTANT_STOP]));
  assert.deepEqual(messages[0], summary);
  assert.deepEqual(messages[1].content, ASSISTANT_STOP.content);
  assert.throws(() => parseSessionJSONL(line({ role: "compactionSummary", summary: "  " })), SessionError);
});

test("会话文件写进父进程给的私有目录，settled 报告的路径与内容都是真的", async () => {
  const dir = await mkdtemp(join(tmpdir(), "dramagon-session-"));
  try {
    const jsonl = serializeSessionJSONL([USER, ASSISTANT_STOP]);
    const path = await writeSessionFile(dir, jsonl);
    assert.equal(path, join(dir, "sessions", "session.jsonl"));
    assert.equal(await readFile(path, "utf8"), jsonl);
    assert.equal(sessionEntries([USER, ASSISTANT_STOP]), 2);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("没有本轮目录时会话文件为空串：诊断字段缺失，不得让已经跑完的一轮失败", async () => {
  assert.equal(await writeSessionFile("", "{}"), "");
  assert.equal(await writeSessionFile(undefined, "{}"), "");
});
