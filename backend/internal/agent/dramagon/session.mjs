// Dramagon 会话快照：把 Go 侧落库的 sessionJSONL 解析回运行时消息，并把本轮新增的
// 消息按同一形状写回 JSONL。
//
// 会话是审批恢复与续轮的唯一依据：没有它，恢复的 run 只会拿到原始提示词重新开始，
// 挂起的工具调用与历史都接不上（见 cloud_agent_pi_coordinator.go 的 runCloudAgentPiSession：
// 只有 sessionJSONL 非空时才用恢复提示词）。
//
// 条目形状由 Go 侧三处读者钉死，改这里必须同时改它们：
//   - cloudAgentPiTurnSettled：只看 type == "message" 的条目；最后一条必须是
//     role == "assistant" 且 stopReason == "stop" 且 content 里没有 toolCall 块，
//     否则判定「本轮已完整结束」并直接收尾
//   - cloudAgentInheritablePiSession：把所有 type == "message" 的 message 收集成运行时
//     消息，过 canonicalFromRuntimeMessages + validateRuntimeMessagesForModel；
//     形状不合格的会话整轮不沿用
//   - handlePiSessionSnapshot：只认 sessionJSONL 这个字符串本身
//
// 因此每行是一个 JSON 对象 {type:"message", message:{...}}，message 就是本文件发给
// /model 的那条运行时消息（外加 assistant 的 stopReason）。解析必须响亮：坏行会让
// 恢复后的历史缺一块，静默跳过等于让模型在半截历史上重新开工。

import { mkdir, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";

const SESSION_ENTRY_TYPE = "message";

// SessionError 标记会话快照本身不可用（坏行、形状违约）。它不是桥失败：
// 快照来自服务端落库，坏了就是运行时无法续跑，按 runtime_error 收场。
export class SessionError extends Error {}

function messageOf(error) {
  return error instanceof Error ? error.message : String(error);
}

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function partsOf(content) {
  return Array.isArray(content) ? content : [];
}

// contentParts 只接受对象块；字符串正文按单块 text 处理，便于统一估算与校验。
function contentParts(content) {
  if (typeof content === "string") return [{ type: "text", text: content }];
  return partsOf(content);
}

// normalizeContent 校验正文形状：字符串原样保留，块数组逐块必须是对象。
function normalizeContent(content, line) {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) {
    throw new SessionError(`Agent session entry ${line} has a message without string or block content`);
  }
  for (const part of content) {
    if (!isPlainObject(part) || typeof part.type !== "string") {
      throw new SessionError(`Agent session entry ${line} has a malformed content block`);
    }
  }
  return content;
}

// normalizeAssistant 校验助手消息：工具调用块必须带 id、名字与对象参数，
// 否则 Go 侧 canonical 转换会直接判整轮不可用。
function normalizeAssistant(message, line) {
  const content = normalizeContent(message.content, line);
  if (!Array.isArray(content)) {
    throw new SessionError(`Agent session entry ${line} has an assistant message without content blocks`);
  }
  for (const part of content) {
    if (part.type !== "toolCall") continue;
    const id = typeof part.id === "string" ? part.id.trim() : "";
    const name = typeof part.name === "string" ? part.name.trim() : "";
    if (id === "" || name === "") {
      throw new SessionError(`Agent session entry ${line} has a tool call without an id or name`);
    }
    if (!isPlainObject(part.arguments)) {
      throw new SessionError(`Agent session entry ${line} has a tool call with non-object arguments`);
    }
  }
  const normalized = { role: "assistant", content };
  if (typeof message.stopReason === "string" && message.stopReason !== "") {
    normalized.stopReason = message.stopReason;
  }
  return normalized;
}

// runtimeMessage 把一条会话消息校验并归一成运行时消息：只保留 /model 认的字段，
// 丢掉快照里的无关元数据，避免它被再次写回并逐轮膨胀。
function runtimeMessage(message, line) {
  if (!isPlainObject(message)) {
    throw new SessionError(`Agent session entry ${line} has no message object`);
  }
  const role = typeof message.role === "string" ? message.role : "";
  switch (role) {
    case "assistant":
      return normalizeAssistant(message, line);
    case "toolResult": {
      const callId = typeof message.toolCallId === "string" ? message.toolCallId.trim() : "";
      if (callId === "") {
        throw new SessionError(`Agent session entry ${line} has a tool result without a call id`);
      }
      return { role: "toolResult", toolCallId: callId, content: normalizeContent(message.content, line) };
    }
    case "compactionSummary": {
      const summary = typeof message.summary === "string" ? message.summary.trim() : "";
      if (summary === "") {
        throw new SessionError(`Agent session entry ${line} has an empty compaction summary`);
      }
      return { role: "compactionSummary", summary };
    }
    case "user":
    case "system":
      return { role, content: normalizeContent(message.content, line) };
    default:
      throw new SessionError(`Agent session entry ${line} has an unsupported message role ${JSON.stringify(role)}`);
  }
}

// parseSessionJSONL 把落库的会话快照解析回运行时消息。
//
// 空串或缺失表示新会话（返回空数组）。非 message 类型的条目（历史遗留的元数据行）
// 不参与对话历史，直接跳过；坏行一律抛 SessionError——静默跳过会让恢复后的模型
// 在半截历史上重新开工，比失败更难查。
export function parseSessionJSONL(jsonl) {
  if (typeof jsonl !== "string" || jsonl.trim() === "") return [];
  const messages = [];
  const lines = jsonl.split("\n");
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index].trim();
    if (line === "") continue;
    let entry;
    try {
      entry = JSON.parse(line);
    } catch (error) {
      throw new SessionError(`Agent session entry ${index + 1} is not valid JSON: ${messageOf(error)}`);
    }
    if (!isPlainObject(entry)) {
      throw new SessionError(`Agent session entry ${index + 1} is not a JSON object`);
    }
    if (entry.type !== SESSION_ENTRY_TYPE) continue;
    messages.push(runtimeMessage(entry.message, index + 1));
  }
  return messages;
}

// stopReasonOf 决定助手消息的结束原因：带工具调用是 toolUse，否则是 stop。
// cloudAgentPiTurnSettled 靠它判断「本轮是否已在会话里完整结束」。
function stopReasonOf(message) {
  if (typeof message.stopReason === "string" && message.stopReason !== "") return message.stopReason;
  const hasCall = contentParts(message.content).some((part) => part.type === "toolCall");
  return hasCall ? "toolUse" : "stop";
}

// sessionMessage 把一条运行时消息转成会话条目的 message 字段。
function sessionMessage(message) {
  if (message.role === "assistant") {
    const entry = { role: "assistant", content: message.content, stopReason: stopReasonOf(message) };
    return entry;
  }
  if (message.role === "toolResult") {
    return { role: "toolResult", toolCallId: message.toolCallId, content: message.content };
  }
  if (message.role === "compactionSummary") {
    return { role: "compactionSummary", summary: message.summary };
  }
  return { role: message.role, content: message.content };
}

// serializeSessionJSONL 把运行时消息写成 Go 侧认的 JSONL（每行一个 JSON 对象）。
export function serializeSessionJSONL(messages) {
  const lines = [];
  for (const message of messages) {
    lines.push(JSON.stringify({ type: SESSION_ENTRY_TYPE, message: sessionMessage(message) }));
  }
  return lines.length === 0 ? "" : `${lines.join("\n")}\n`;
}

// sessionEntries 返回会话条目数（settled 事件里的 entries）。
export function sessionEntries(messages) {
  return Array.isArray(messages) ? messages.length : 0;
}

// writeSessionFile 把当前会话写进父进程给的本轮私有目录，供 settled 事件报告真实
// 会话文件。权威通道仍是投给桥的 session_snapshot 事件：写文件失败只让 settled 的
// sessionFile 为空（诊断字段），绝不能让已经跑完的一轮因此失败。
export async function writeSessionFile(runDir, jsonl) {
  if (typeof runDir !== "string" || runDir.trim() === "") return "";
  const path = join(runDir, "sessions", "session.jsonl");
  try {
    await mkdir(dirname(path), { recursive: true, mode: 0o700 });
    await writeFile(path, jsonl, { mode: 0o600 });
    return path;
  } catch {
    return "";
  }
}
