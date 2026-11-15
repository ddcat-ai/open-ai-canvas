# WagaAI GLM Chat 接口字段

## 协议身份

- 插件 ID：`wagaga-glm-chat`。
- Provider ID：`wagaga-glm-chat`。
- 能力：`text`。
- 默认 Base URL：`https://api.lk888.ai`。
- 鉴权驱动：`bearer`。
- 创建：`POST /v1/chat/completions`。
- Agent：`POST /v1/chat/completions`。
- 生命周期：同步响应；`stream: true` 时由宿主按 OpenAI SSE 解析。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | WagaAI API Key。 |

## 模型

| 模型 ID | 说明 |
| --- | --- |
| `glm-5.3-flash` | 推荐；GLM-5.3 Flash，支持文本、图像与视频输入。 |
| `glm-5.3` | 同协议模型。 |
| `glm-5.3-flashx` | 同协议模型。 |

渠道配置时把模型 ID 填为 `glm-5.3-flash`；本协议不会改写模型名。

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 上游模型 ID。 |
| `messages` | message[] | 是 | `messages` | 包含历史消息、当前输入以及 `image_url` / `video_url` 多模态内容。 |
| `instructions` | string | 否 | `system/instructions` | 系统指令，会并入 messages 的 system 消息。 |
| `temperature` | number | 否 | `temperature` | 采样温度。 |
| `top_p` | number | 否 | `top_p` | 核采样参数。 |
| `max_tokens` | integer | 否 | `max_tokens` | 最大输出 token。 |
| `tools` | array | 否 | `tools` | 工具定义。 |
| `tool_choice` | object|string | 否 | `tool_choice` | 工具选择策略。 |
| `response_format` | object | 否 | `response_format` | 结构化输出配置。 |
| `stream` | boolean | 否 | `stream` | 流式开关；后台任务当前以最终响应归一。 |

## 上游请求模板逐字段清单

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/v1/chat/completions"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.messages` | `{"$ref":"request.messages"}` |
| `create.body.temperature` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-glm-chat.temperature"}}` |
| `create.body.top_p` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-glm-chat.top_p"}}` |
| `create.body.max_tokens` | `{"$omitEmpty":{"$coalesce":[{"$ref":"request.extra.max_tokens"},{"$ref":"request.providerOptions.wagaga-glm-chat.max_tokens"}]}}` |
| `create.body.tools` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-glm-chat.tools"}}` |
| `create.body.tool_choice` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-glm-chat.tool_choice"}}` |
| `create.body.response_format` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-glm-chat.response_format"}}` |
| `create.body.stream` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-glm-chat.stream"}}` |
| `agent.method` | `"POST"` |
| `agent.path` | `"/v1/chat/completions"` |
| `agent.contentType` | `"application/json"` |
| `agent.body` | `{"$merge":[{"$ref":"request.extra.agent.chatCompletion"},{"model":{"$ref":"request.model"}}]}` |

## Provider 扩展键

- `providerOptions.wagaga-glm-chat.max_tokens`
- `providerOptions.wagaga-glm-chat.response_format`
- `providerOptions.wagaga-glm-chat.stream`
- `providerOptions.wagaga-glm-chat.temperature`
- `providerOptions.wagaga-glm-chat.tool_choice`
- `providerOptions.wagaga-glm-chat.tools`
- `providerOptions.wagaga-glm-chat.top_p`

## 响应映射

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.status` | `"succeeded"` |
| `response.textPaths[0]` | `"choices.0.message.content"` |
| `response.textPaths[1]` | `"choices.0.text"` |
| `response.reasoningPaths[0]` | `"choices.0.message.reasoning_content"` |
| `response.usage` | `{"$ref":"response.usage"}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.messagePaths[0]` | `"error.message"` |
| `agentResponse.textPaths[0]` | `"choices.0.message.content"` |
| `agentResponse.textPaths[1]` | `"choices.0.text"` |
| `agentResponse.reasoningPaths[0]` | `"choices.0.message.reasoning_content"` |
| `agentResponse.toolCallsPath` | `"choices.0.message.tool_calls"` |
| `agentResponse.toolCallIdPaths[0]` | `"id"` |
| `agentResponse.toolCallNamePaths[0]` | `"function.name"` |
| `agentResponse.toolCallArgumentsPaths[0]` | `"function.arguments"` |

## 响应与流式

响应为 OpenAI Chat Completions 结构：`choices[0].message.content` 为文本，`choices[0].message.reasoning_content` 为推理内容，`usage` 为 token 用量。

`stream: true` 时上游返回 `text/event-stream`，每个事件为 `data: {...}`，以 `data: [DONE]` 结束。宿主负责把流式增量聚合为最终响应，并自动请求 `stream_options.include_usage=true`。

WagaAI 会在响应头返回 `X-Task-Id`，并可通过 `GET /v1/skills/task-status?task_id=...` 查询最终费用；该状态查询不是聊天生成的必需步骤，宿主以响应中的 `usage` 计费。

## 数据边界

本包只实现 WagaAI 的 OpenAI Chat Completions profile。供应商专属字段通过 `providerOptions` 透传；未支持的 OpenAI 字段由模型 capability profile 校验，不在协议层伪造。协议开启 `requiresPublicMediaUrls`，图片通过 `image_url`、视频通过 `video_url` 统一发送上游可访问的公网 URL；上游图片虽接受 Base64，但本包不采用，视频不内联 Base64。

## 可执行媒体输入合同

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 仅 `url`（公网 HTTP(S)）。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "wagaga-glm-chat",
  "name": "WagaAI GLM Chat",
  "version": "1.0.1",
  "author": "WagaAI / 影策",
  "description": "WagaAI OpenAI Chat Completions 协议适配，支持 GLM-5.3-Flash 文本、图像与视频输入、流式与工具调用。",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "API Key",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "wagaga-glm-chat",
        "label": "WagaAI GLM Chat",
        "capabilities": [
          "text"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "baseUrl": "https://api.lk888.ai",
        "requiresPublicMediaUrls": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "上游模型 ID，GLM-5.3-Flash 使用 glm-5.3-flash。"
          },
          {
            "name": "messages",
            "type": "message[]",
            "required": true,
            "mapping": "provider message container",
            "description": "包含历史消息、当前输入和 image_url 多模态内容。"
          },
          {
            "name": "instructions",
            "type": "string",
            "required": false,
            "mapping": "system/instructions",
            "description": "系统指令。"
          },
          {
            "name": "temperature",
            "type": "number",
            "required": false,
            "mapping": "temperature",
            "description": "采样温度。"
          },
          {
            "name": "top_p",
            "type": "number",
            "required": false,
            "mapping": "top_p",
            "description": "核采样参数。"
          },
          {
            "name": "max_tokens",
            "type": "integer",
            "required": false,
            "mapping": "max_tokens",
            "description": "最大输出 token。"
          },
          {
            "name": "tools",
            "type": "array",
            "required": false,
            "mapping": "tools",
            "description": "工具定义。"
          },
          {
            "name": "tool_choice",
            "type": "object|string",
            "required": false,
            "mapping": "tool_choice",
            "description": "工具选择策略。"
          },
          {
            "name": "response_format",
            "type": "object",
            "required": false,
            "mapping": "response_format",
            "description": "结构化输出配置。"
          },
          {
            "name": "stream",
            "type": "boolean",
            "required": false,
            "mapping": "stream",
            "description": "流式开关；后台任务以最终响应归一。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/chat/completions",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "messages": {
              "$ref": "request.messages"
            },
            "temperature": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-glm-chat.temperature"
              }
            },
            "top_p": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-glm-chat.top_p"
              }
            },
            "max_tokens": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.extra.max_tokens"
                  },
                  {
                    "$ref": "request.providerOptions.wagaga-glm-chat.max_tokens"
                  }
                ]
              }
            },
            "tools": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-glm-chat.tools"
              }
            },
            "tool_choice": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-glm-chat.tool_choice"
              }
            },
            "response_format": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-glm-chat.response_format"
              }
            },
            "stream": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-glm-chat.stream"
              }
            }
          }
        },
        "agent": {
          "method": "POST",
          "path": "/v1/chat/completions",
          "contentType": "application/json",
          "body": {
            "$merge": [
              {
                "$ref": "request.extra.agent.chatCompletion"
              },
              {
                "model": {
                  "$ref": "request.model"
                }
              }
            ]
          }
        },
        "response": {
          "status": "succeeded",
          "textPaths": [
            "choices.0.message.content",
            "choices.0.text"
          ],
          "reasoningPaths": [
            "choices.0.message.reasoning_content"
          ],
          "usage": {
            "$ref": "response.usage"
          },
          "errorPaths": [
            "error.code"
          ],
          "messagePaths": [
            "error.message"
          ]
        },
        "agentResponse": {
          "textPaths": [
            "choices.0.message.content",
            "choices.0.text"
          ],
          "reasoningPaths": [
            "choices.0.message.reasoning_content"
          ],
          "toolCallsPath": "choices.0.message.tool_calls",
          "toolCallIdPaths": [
            "id"
          ],
          "toolCallNamePaths": [
            "function.name"
          ],
          "toolCallArgumentsPaths": [
            "function.arguments"
          ]
        },
        "inputMedia": {
          "video": {
            "transports": [
              "url"
            ],
            "mimeTypes": [
              "video/mp4",
              "video/webm",
              "video/quicktime",
              "video/mpeg",
              "video/x-matroska",
              "video/x-msvideo",
              "video/x-flv",
              "video/3gpp"
            ],
            "includesAudio": true
          }
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
