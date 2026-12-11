// 上下文压缩的验收：越线才压、切点不劈开工具调用、摘要请求形状照 Go 侧契约。
//
// 反例（各自会让哪条断言失败）：
//   - 没越线就压 → 用例 2 失败（把还没满的上下文摘掉，模型看不到原始指令）。
//   - 切点落在工具调用与结果之间 → 用例 4 失败（服务端历史校验判「调用缺少结果」）。
//   - 摘要请求带 tools 或缺摘要系统提示 → 用例 5 失败（Go 侧直接拒绝压缩请求）。
//   - 只剩一条摘要还压 → 用例 6 失败（摘要把摘要再摘一遍，永远降不下来）。
//   - 把上游超窗标记当成普通失败 → 用例 7 失败（Go 侧不重发超大输入，运行时必须先压缩）。

import test from "node:test";
import assert from "node:assert/strict";

import {
  COMPACTION_SUMMARY_SYSTEM_PROMPT_PREFIX,
  compactionPolicy,
  compactionRequestMessages,
  estimateMessagesTokens,
  estimateTokens,
  foldMessages,
  isContextOverflowError,
  messageTokens,
  planCompaction,
  splitMessages,
} from "./compaction.mjs";

function user(text) {
  return { role: "user", content: text };
}

function assistantCall(id, text = "先读画布。") {
  return { role: "assistant", content: [{ type: "text", text }, { type: "toolCall", id, name: "canvas_get_state", arguments: {} }] };
}

function toolResult(id, content) {
  return { role: "toolResult", toolCallId: id, content };
}

// request 造一份带压缩策略的请求：窗口 4096、reserve 2048 → 触发线 2048 token。
function request(overrides = {}) {
  return {
    model: { id: "glm-5", contextWindow: 4096 },
    compaction: { enabled: true, reserveTokens: 2048, keepRecentTokens: 1024 },
    ...overrides,
  };
}

// filler 造一段足够大的正文（中文 3 字节/字，4 字节一个 token 的估算下约 1/4 token/字节）。
function filler(chars) {
  return "画".repeat(chars);
}

test("估算按 UTF-8 字节数：中文与英文落在同一量级，消息带固定框架开销", () => {
  assert.equal(estimateTokens(""), 0);
  assert.equal(estimateTokens("abcd"), 1);
  assert.equal(estimateTokens("abcde"), 2);
  assert.equal(estimateTokens("画"), 1);
  assert.ok(messageTokens(user("abcd")) > estimateTokens("abcd"));
  assert.equal(estimateMessagesTokens([user("abcd"), user("abcd")]), 2 * messageTokens(user("abcd")));
  // 工具调用的名字与参数、思考内容都计入：漏算会让压缩线被低估。
  const call = assistantCall("call-1");
  assert.ok(messageTokens(call) > messageTokens({ role: "assistant", content: [{ type: "text", text: "先读画布。" }] }));
});

test("越线才压：没到触发线返回 null，越线给出折叠计划", () => {
  const small = [user("先读画布"), assistantCall("call-1"), toolResult("call-1", "{}")];
  assert.equal(planCompaction(small, request()), null);

  const big = [...small, user(filler(9000))];
  const plan = planCompaction(big, request());
  assert.ok(plan, "越线必须给出压缩计划");
  assert.equal(plan.policy.threshold, 2048);
  assert.equal(plan.policy.keepRecentTokens, 1024);
  assert.ok(plan.tokensBefore >= plan.policy.threshold);
  assert.ok(plan.older.length > 0);
});

test("策略缺失或不自洽时绝不猜触发线：压缩保持关闭", () => {
  const big = [user(filler(9000))];
  assert.equal(compactionPolicy({}).enabled, false);
  assert.equal(compactionPolicy(request({ compaction: { enabled: false, reserveTokens: 2048, keepRecentTokens: 1024 } })).enabled, false);
  assert.equal(compactionPolicy(request({ compaction: { enabled: true, reserveTokens: 0, keepRecentTokens: 1024 } })).enabled, false);
  assert.equal(compactionPolicy(request({ compaction: { enabled: true, reserveTokens: 4096, keepRecentTokens: 1024 } })).enabled, false);
  assert.equal(compactionPolicy(request({ model: { id: "glm-5" } })).enabled, false);
  assert.equal(planCompaction(big, {}), null);
});

test("切点不劈开工具调用：保留窗口从尾部累加，切点吸附到干净边界", () => {
  const messages = [
    user("先读画布"),
    assistantCall("call-1"),
    toolResult("call-1", '{"nodes":[]}'),
    assistantCall("call-2"),
    toolResult("call-2", '{"nodes":[{"id":"n1"}]}'),
    user("再看看分镜"),
  ];
  // 保留预算很小：尾巴装不下整段，按 token 会切在 call-1 与它的结果之间。
  const { older, recent } = splitMessages(messages, 20);
  assert.ok(older.length > 0, "必须真的折叠掉一部分");
  // 干净边界保证：older 里声明的调用都在 older 里得到结果，recent 里没有孤儿结果。
  const openInOlder = new Set();
  for (const message of older) {
    if (message.role === "assistant") for (const part of message.content) if (part.type === "toolCall") openInOlder.add(part.id);
    if (message.role === "toolResult") openInOlder.delete(message.toolCallId);
  }
  assert.equal(openInOlder.size, 0, "折叠掉的部分不能留下未配对的工具调用");
  const olderCalls = new Set(older.filter((m) => m.role === "assistant").flatMap((m) => m.content.filter((p) => p.type === "toolCall").map((p) => p.id)));
  for (const message of recent) {
    if (message.role === "toolResult") assert.ok(!olderCalls.has(message.toolCallId), "结果不能挂在被折叠掉的调用上");
  }
});

test("连最后一条都装不下时整段折叠：尾巴为空，摘要承接全部历史", () => {
  const messages = [user(filler(4000)), user(filler(4000))];
  const { older, recent } = splitMessages(messages, 10);
  assert.equal(older.length, 2);
  assert.equal(recent.length, 0);
});

test("摘要请求形状：带摘要系统提示的 system 消息 + 待折叠老消息，调用方不得带 tools", () => {
  const older = [user("先读画布"), assistantCall("call-1"), toolResult("call-1", "{}")];
  const messages = compactionRequestMessages(older);
  assert.equal(messages.length, older.length + 1);
  assert.equal(messages[0].role, "system");
  assert.ok(messages[0].content.startsWith(COMPACTION_SUMMARY_SYSTEM_PROMPT_PREFIX), "Go 侧按这个前缀认压缩摘要请求");
  assert.deepEqual(messages.slice(1), older);
});

test("折叠结果：老消息换成一条 compactionSummary 消息，近期消息原样保留", () => {
  const recent = [user("再看看分镜")];
  const folded = foldMessages("用户要读画布，已读到 2 个节点。", recent);
  assert.deepEqual(folded, [{ role: "compactionSummary", summary: "用户要读画布，已读到 2 个节点。" }, ...recent]);
});

test("只剩一条摘要时不再压缩：摘要再摘一遍永远降不下来", () => {
  const summary = { role: "compactionSummary", summary: filler(9000) };
  assert.equal(planCompaction([summary], request()), null);
  // 摘要 + 可折叠的旧消息仍要压（摘要会被折进新的摘要里）。
  assert.ok(planCompaction([summary, user(filler(9000))], request()) !== null);
});

test("上游超窗标记被识别：Go 侧不重发超大输入，运行时必须先压缩再重试", () => {
  assert.ok(isContextOverflowError(new Error("Agent bridge /model failed with HTTP 422: Agent request exceeds the context window; compact the conversation before retrying")));
  assert.ok(isContextOverflowError(new Error("maximum context length exceeded")));
  assert.equal(isContextOverflowError(new Error("Agent bridge /model failed with HTTP 500: upstream refused")), false);
  assert.equal(isContextOverflowError(undefined), false);
});
