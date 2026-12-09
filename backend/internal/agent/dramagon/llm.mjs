// OpenAI 兼容 chat completions 客户端：dramagon 真实执行环的模型流量入口。
//
// 设计边界：
//   - 非流式（stream:false）最简可靠；整段 content 由 runtime.mjs 作为一次
//     message_delta 发出（事件合同见 contract.go 的 EventKind）。
//   - 配置经环境变量由 Go 侧注入（YINGCE_LLM_BASE_URL / API_KEY / MODEL），
//     本文件不读环境变量、不落盘、不打日志。
//   - 安全红线：apiKey 只进 Authorization 头；任何错误消息只带状态码与响应体
//     摘要，绝不含 apiKey（llm.test.mjs 有专门断言）。
//   - 桥回调（/model /tool /event）不是本客户端的路径：优先直连端点，桥回调
//     作为 fallback 不实现（留后续票）。

const DEFAULT_TIMEOUT_MS = 120_000;
const ERROR_BODY_SUMMARY_LIMIT = 500;

// stripTrailingSlash 归一化 base URL：newapi 等端点常带 /v1 后缀，调用方给什么
// 用什么，只去掉尾斜杠避免拼出 //chat/completions。
function stripTrailingSlash(baseUrl) {
  return baseUrl.endsWith("/") ? baseUrl.slice(0, -1) : baseUrl;
}

async function readBodySummary(response) {
  try {
    const text = await response.text();
    return text.length > ERROR_BODY_SUMMARY_LIMIT ? `${text.slice(0, ERROR_BODY_SUMMARY_LIMIT)}...` : text;
  } catch {
    return "(response body unreadable)";
  }
}

// callChatCompletions 发一次非流式 chat completions。
//
// 返回 { content, usage }：content 取 choices[0].message.content（非字符串视
// 为响应形状违约并抛错），usage 原样透传上游的 usage 对象（缺失时为 null）。
// 非 2xx、网络失败、超时都抛 Error；错误消息不含 apiKey。
export async function callChatCompletions({
  baseUrl,
  apiKey,
  model,
  prompt,
  systemPrompt,
  signal,
  timeoutMs,
}) {
  if (typeof baseUrl !== "string" || baseUrl.trim() === "") {
    throw new Error("LLM request requires a non-empty baseUrl");
  }
  if (typeof apiKey !== "string" || apiKey.trim() === "") {
    throw new Error("LLM request requires a non-empty apiKey");
  }
  if (typeof model !== "string" || model.trim() === "") {
    throw new Error("LLM request requires a non-empty model");
  }

  const limit = typeof timeoutMs === "number" && timeoutMs > 0 ? timeoutMs : DEFAULT_TIMEOUT_MS;
  // AbortController 同时承载外部 signal 与超时：任一触发都中止请求，
  // timedOut 区分超时与外部取消，给调用方可读的错误消息。
  const controller = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, limit);
  const abortExternal = () => controller.abort();
  if (signal) {
    if (signal.aborted) controller.abort();
    else signal.addEventListener("abort", abortExternal, { once: true });
  }

  const url = `${stripTrailingSlash(baseUrl)}/chat/completions`;
  try {
    const response = await fetch(url, {
      method: "POST",
      headers: {
        "Authorization": `Bearer ${apiKey}`,
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        model,
        messages: [
          { role: "system", content: systemPrompt ?? "" },
          { role: "user", content: prompt ?? "" },
        ],
        stream: false,
      }),
      signal: controller.signal,
    });
    if (!response.ok) {
      throw new Error(`LLM request failed with HTTP ${response.status}: ${await readBodySummary(response)}`);
    }
    const payload = await response.json();
    const content = payload?.choices?.[0]?.message?.content;
    if (typeof content !== "string") {
      throw new Error("LLM response is missing a string choices[0].message.content");
    }
    return { content, usage: payload.usage ?? null };
  } catch (error) {
    if (controller.signal.aborted) {
      if (timedOut) {
        throw new Error(`LLM request timed out after ${limit}ms`);
      }
      throw signal?.reason instanceof Error ? signal.reason : new Error("LLM request was aborted");
    }
    throw error;
  } finally {
    clearTimeout(timer);
    if (signal) signal.removeEventListener("abort", abortExternal);
  }
}
