// Dramagon 上下文压缩：按 Go 侧下发的压缩策略估算历史规模，越线时把老消息折叠成
// 一条摘要消息，再继续下一步。
//
// 治理边界：压缩触发线、保留窗口与事件翻译都在 Go 侧（buildCompactionStrategy 与
// cloudAgentPiCompactionEvent），本文件只按 request.compaction 的 reserveTokens 与
// keepRecentTokens 执行折叠。压缩摘要请求走 purpose 为 compaction 且不带 tools 的
// /model——Go 侧 validateCloudAgentPiModelRequest 会拒绝带工具或缺少摘要系统提示的
// 压缩请求，所以这里的形状必须与它逐字对齐。
//
// 失败语义：压缩失败必须发 compaction_end（hasResult 为 false）并让本轮响亮失败。
// 静默继续用原历史会让上下文继续膨胀，下一步照样被上游判超窗，而用户看不到任何
// 压缩失败的事件。

// COMPACTION_SUMMARY_SYSTEM_PROMPT_PREFIX 是 Go 侧识别压缩摘要请求的标记
// （cloudAgentCompactionSummarySystemPromptPrefix）。改它必须同步改 Go。
export const COMPACTION_SUMMARY_SYSTEM_PROMPT_PREFIX = "You are a context summarization assistant.";

const COMPACTION_SUMMARY_INSTRUCTION =
  "把下面的对话压缩成一份可继续执行的摘要：保留用户目标、已完成的操作、工具回执里的关键事实" +
  "（ID、snapshotHash、状态）与尚未完成的待办；不要新增事实，不要向用户提问。";

// 每条消息的框架开销（角色标记、分隔符）。估算只用于触发压缩，不用于对外读数。
const MESSAGE_OVERHEAD_TOKENS = 4;

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function partsOf(content) {
  if (typeof content === "string") return [{ type: "text", text: content }];
  return Array.isArray(content) ? content : [];
}

// estimateTokens 按 UTF-8 字节数估算 token：约 4 字节一个 token，对英文与中文都
// 落在同一量级（中文 3 字节/字 ≈ 0.75 token/字，略低于真实值，属于保守低估）。
// 估算只决定「要不要压缩」，越线后由 Go 侧与上游判定真实占用。
export function estimateTokens(text) {
  if (typeof text !== "string" || text === "") return 0;
  return Math.ceil(Buffer.byteLength(text, "utf8") / 4);
}

// messageTokens 估算一条运行时消息的 token：正文、思考内容、工具调用的名字与参数、
// 压缩摘要都算进去，工具结果按回灌给模型的正文算。
export function messageTokens(message) {
  if (!isPlainObject(message)) return 0;
  let text = "";
  if (message.role === "compactionSummary") {
    text = typeof message.summary === "string" ? message.summary : "";
  } else if (message.role === "assistant") {
    for (const part of partsOf(message.content)) {
      if (part.type === "text" || part.type === "thinking") {
        text += typeof part.text === "string" ? part.text : typeof part.thinking === "string" ? part.thinking : "";
      } else if (part.type === "toolCall") {
        text += typeof part.name === "string" ? part.name : "";
        text += JSON.stringify(part.arguments ?? {});
      }
    }
  } else {
    for (const part of partsOf(message.content)) {
      if (part.type === "text" && typeof part.text === "string") text += part.text;
    }
    if (typeof message.content === "string") text = message.content;
  }
  return MESSAGE_OVERHEAD_TOKENS + estimateTokens(text);
}

// estimateMessagesTokens 估算整段历史的 token。
export function estimateMessagesTokens(messages) {
  if (!Array.isArray(messages)) return 0;
  let total = 0;
  for (const message of messages) total += messageTokens(message);
  return total;
}

// compactionPolicy 从请求里读出压缩策略。任一项缺失或不自洽（没开、reserveTokens
// 不是正数、reserveTokens 吃满整个窗口、窗口未知）都返回 enabled=false：
// 没有可执行的触发线时绝不猜一个，否则会在模型还远未超窗时提前压缩。
export function compactionPolicy(request) {
  const compaction = request?.compaction;
  const contextWindow = Number(request?.model?.contextWindow);
  const disabled = { enabled: false, contextWindow: 0, threshold: 0, keepRecentTokens: 0 };
  if (!isPlainObject(compaction) || compaction.enabled !== true) return disabled;
  if (!Number.isFinite(contextWindow) || contextWindow <= 0) return disabled;
  const reserveTokens = Number(compaction.reserveTokens);
  if (!Number.isFinite(reserveTokens) || reserveTokens <= 0 || reserveTokens >= contextWindow) return disabled;
  const threshold = contextWindow - reserveTokens;
  const requested = Number(compaction.keepRecentTokens);
  const keepRecentTokens = Number.isFinite(requested) && requested > 0
    ? requested
    : Math.min(20_000, Math.max(1_024, Math.floor(contextWindow * 0.2)));
  return { enabled: true, contextWindow, threshold, keepRecentTokens };
}

// cleanBoundaries 返回可以安全切开的位置：切点之前声明的工具调用都已在切点之前
// 得到结果。服务端历史校验（validateRuntimeMessagesForModel）不允许调用与结果被
// 折叠动作劈开，所以切点必须落在这里。
function cleanBoundaries(messages) {
  const boundaries = [0];
  const open = new Set();
  for (let index = 0; index < messages.length; index += 1) {
    const message = messages[index];
    if (message?.role === "assistant") {
      for (const part of partsOf(message.content)) {
        if (part.type === "toolCall" && typeof part.id === "string") open.add(part.id);
      }
    } else if (message?.role === "toolResult" && typeof message.toolCallId === "string") {
      open.delete(message.toolCallId);
    }
    if (open.size === 0) boundaries.push(index + 1);
  }
  return boundaries;
}

// splitMessages 把历史切成「折叠掉的旧消息」与「原样保留的近期消息」。
//
// 保留窗口按 keepRecentTokens 从尾部往前累加；切点再向尾部方向吸附到最近的干净
// 边界——这样保留下来的尾巴一定不超过预算，且不会把工具调用与它的结果劈开。
// 连最后一条都装不下时切点落在末尾（尾巴为空），整段历史折叠成摘要。
export function splitMessages(messages, keepRecentTokens) {
  const list = Array.isArray(messages) ? messages : [];
  const budget = Number.isFinite(keepRecentTokens) && keepRecentTokens > 0 ? keepRecentTokens : 0;
  let tail = 0;
  let start = list.length;
  for (let index = list.length - 1; index >= 0; index -= 1) {
    const tokens = messageTokens(list[index]);
    if (tail + tokens > budget) break;
    tail += tokens;
    start = index;
  }
  const boundaries = cleanBoundaries(list);
  const split = boundaries.find((boundary) => boundary >= start);
  const index = split === undefined ? list.length : split;
  return { older: list.slice(0, index), recent: list.slice(index) };
}

// planCompaction 判断这一步是否需要压缩，并给出折叠计划。
//
// 返回 null 表示这一步不压缩：策略没开、还没越线，或者没有任何可折叠的消息
// （只剩一条摘要时再压一次只会把摘要再摘一遍，永远降不下来）。
//
// force 用于上游已经判定超窗的情形（Go 侧超窗标记）：估算只是估算，上游说装不下
// 就该压，不再要求本地估算也越线。
export function planCompaction(messages, request, options = {}) {
  const policy = compactionPolicy(request);
  if (!policy.enabled) return null;
  const tokensBefore = estimateMessagesTokens(messages);
  if (options.force !== true && tokensBefore < policy.threshold) return null;
  const { older, recent } = splitMessages(messages, policy.keepRecentTokens);
  if (older.length === 0) return null;
  if (!older.some((message) => message?.role !== "compactionSummary")) return null;
  return { policy, older, recent, tokensBefore };
}

// compactionRequestMessages 组装压缩摘要请求的消息：一条带摘要系统提示的 system
// 消息，加上待折叠的老消息。Go 侧按 system 消息的这段前缀把请求认成压缩摘要请求。
export function compactionRequestMessages(older) {
  const list = Array.isArray(older) ? older : [];
  return [{ role: "system", content: `${COMPACTION_SUMMARY_SYSTEM_PROMPT_PREFIX} ${COMPACTION_SUMMARY_INSTRUCTION}` }, ...list];
}

// foldMessages 把老消息折叠成一条摘要消息，后面接原样保留的近期消息。
// compactionSummary 是 Go 侧 canonicalFromRuntimeMessages 认的角色：它会被展开成
// 带摘要标记的 user 消息，并让运行时投影在更短时仍然权威。
export function foldMessages(summary, recent) {
  const list = Array.isArray(recent) ? recent : [];
  return [{ role: "compactionSummary", summary }, ...list];
}

// isContextOverflowError 识别 Go 侧模型桥交回的超窗标记
// （runCloudAgentModelStep：上游判定超出上下文窗口时不重发同一份超大输入，
// 交回运行时先压缩再重试）。
export function isContextOverflowError(error) {
  const message = error instanceof Error ? error.message : String(error ?? "");
  return /exceeds the context window|context length exceeded|maximum context length|prompt is too long|prompt too long|input is too long|compact the conversation/i.test(message);
}
