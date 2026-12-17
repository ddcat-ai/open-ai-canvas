// llm.mjs 的验收：node --test，mock OpenAI 端点在同进程内起（node:http，
// 随机端口），t.after 收尾，不留孤儿监听、不起后台任务。
//
// 断言面（照票面）：请求头/体形状、成功解析 content、非 200 抛错含状态码、
// 超时行为（mock 延迟 + 短超时）、apiKey 不出现在错误消息里。
// 安全红线在测试里用假 key 验证；真实 key 不进本文件。

import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";

import { callChatCompletions } from "./llm.mjs";

const FAKE_KEY = "sk-fake-test-key-not-real";

// startMockServer 在 127.0.0.1 随机端口起一个 mock 端点；handler 照 node:http
// 的 (req, res) 签名。返回 { url }，测试结束时由 t.after 关闭。
async function startMockServer(t, handler) {
  const server = createServer(handler);
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  t.after(() => new Promise((done) => server.close(done)));
  const { address, port } = server.address();
  return { url: `http://${address}:${port}` };
}

// refusedUrl 起一个服务器拿到空闲端口后立刻关闭，返回一个确定拒绝连接的地址。
async function refusedUrl() {
  const probe = createServer();
  await new Promise((resolve) => probe.listen(0, "127.0.0.1", resolve));
  const { address, port } = probe.address();
  await new Promise((done) => probe.close(done));
  return `http://${address}:${port}`;
}

// readRequestBody 收集整个请求体并解析成 JSON。
function readRequestBody(request) {
  return new Promise((resolve, reject) => {
    let raw = "";
    request.setEncoding("utf8");
    request.on("data", (chunk) => {
      raw += chunk;
    });
    request.on("end", () => {
      try {
        resolve(JSON.parse(raw));
      } catch (error) {
        reject(error);
      }
    });
    request.on("error", reject);
  });
}

test("请求头与请求体形状：Bearer key、Content-Type、system/user 消息、非流式", async (t) => {
  let seen = null;
  const { url } = await startMockServer(t, async (request, response) => {
    seen = {
      method: request.method,
      url: request.url,
      authorization: request.headers.authorization,
      contentType: request.headers["content-type"],
      body: await readRequestBody(request),
    };
    response.setHeader("Content-Type", "application/json");
    response.end(JSON.stringify({
      choices: [{ message: { role: "assistant", content: "pong" } }],
      usage: { prompt_tokens: 3, completion_tokens: 5 },
    }));
  });

  // baseUrl 带尾斜杠也要归一化成 /chat/completions，不拼出双斜杠。
  const result = await callChatCompletions({
    baseUrl: `${url}/`,
    apiKey: FAKE_KEY,
    model: "test-model",
    prompt: "hi",
    systemPrompt: "be brief",
  });

  assert.equal(seen.method, "POST");
  assert.equal(seen.url, "/chat/completions");
  assert.equal(seen.authorization, `Bearer ${FAKE_KEY}`);
  assert.equal(seen.contentType, "application/json");
  assert.deepEqual(seen.body, {
    model: "test-model",
    messages: [
      { role: "system", content: "be brief" },
      { role: "user", content: "hi" },
    ],
    stream: false,
  });
  assert.deepEqual(result, { content: "pong", usage: { prompt_tokens: 3, completion_tokens: 5 } });
});

test("成功路径解析 content；usage 缺失时为 null", async (t) => {
  const { url } = await startMockServer(t, (request, response) => {
    response.setHeader("Content-Type", "application/json");
    response.end(JSON.stringify({ choices: [{ message: { role: "assistant", content: "你好，我是影策 Agent。" } }] }));
  });

  const result = await callChatCompletions({
    baseUrl: url,
    apiKey: FAKE_KEY,
    model: "test-model",
    prompt: "介绍你自己",
  });

  assert.equal(result.content, "你好，我是影策 Agent。");
  assert.equal(result.usage, null);
});

test("非 200 抛错：含状态码与响应体摘要", async (t) => {
  const { url } = await startMockServer(t, (request, response) => {
    response.statusCode = 401;
    response.setHeader("Content-Type", "application/json");
    response.end(JSON.stringify({ error: { message: "invalid api key" } }));
  });

  await assert.rejects(
    callChatCompletions({ baseUrl: url, apiKey: FAKE_KEY, model: "test-model", prompt: "hi" }),
    (error) => error.message.includes("401") && error.message.includes("invalid api key"),
  );
});

test("超时行为：mock 延迟 + 短超时，报错含超时时长", async (t) => {
  const { url } = await startMockServer(t, (request, response) => {
    // 响应延迟 400ms 才结束；客户端 50ms 就该放弃。
    setTimeout(() => {
      response.end(JSON.stringify({ choices: [{ message: { role: "assistant", content: "too late" } }] }));
    }, 400);
  });

  await assert.rejects(
    callChatCompletions({ baseUrl: url, apiKey: FAKE_KEY, model: "test-model", prompt: "hi", timeoutMs: 50 }),
    (error) => error.message.includes("timed out after 50ms"),
  );
});

test("连接失败（端口拒绝）抛错，错误消息不含 apiKey", async (t) => {
  const url = await refusedUrl();

  await assert.rejects(
    callChatCompletions({ baseUrl: url, apiKey: FAKE_KEY, model: "test-model", prompt: "hi" }),
    (error) => !error.message.includes(FAKE_KEY),
  );
});

test("apiKey 不出现在任何非 200 错误消息里（401 / 500 两种状态码）", async (t) => {
  for (const status of [401, 500]) {
    const { url } = await startMockServer(t, (request, response) => {
      response.statusCode = status;
      response.end(`upstream said no (${status})`);
    });

    await assert.rejects(
      callChatCompletions({ baseUrl: url, apiKey: FAKE_KEY, model: "test-model", prompt: "hi" }),
      (error) => {
        assert.equal(error.message.includes(FAKE_KEY), false, `message: ${error.message}`);
        assert.ok(error.message.includes(String(status)), `message: ${error.message}`);
        return true;
      },
    );
  }
});

test("响应缺 choices[0].message.content 时抛形状错误", async (t) => {
  const { url } = await startMockServer(t, (request, response) => {
    response.setHeader("Content-Type", "application/json");
    response.end(JSON.stringify({ choices: [] }));
  });

  await assert.rejects(
    callChatCompletions({ baseUrl: url, apiKey: FAKE_KEY, model: "test-model", prompt: "hi" }),
    (error) => error.message.includes("choices[0].message.content"),
  );
});
