# Xindu Responses 接口字段

## 协议身份

- 插件 ID：`xindu-responses`。
- Provider ID：`xindu`。
- 能力：`text`。
- 默认 Base URL：`https://xindu.xyz/v1`。
- 鉴权驱动：`bearer`。
- 创建：`POST /responses`。
- Agent：`POST /responses`。
- 生命周期：同步响应。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 上游模型 ID。 |
| `messages` | message[] | 是 | `provider message container` | 包含历史消息和当前用户输入。 |
| `instructions` | string | 否 | `system/instructions` | 系统指令。 |
| `temperature` | number | 否 | `temperature` | 采样温度。 |
| `top_p` | number | 否 | `top_p` | 核采样参数。 |
| `max_tokens` | integer | 否 | `max_tokens/max_output_tokens` | 最大输出 token。 |
| `tools` | array | 否 | `tools/toolConfig` | 工具定义。 |
| `tool_choice` | object|string | 否 | `tool_choice` | 工具选择策略。 |
| `response_format` | object | 否 | `response_format/text` | 结构化输出配置。 |
| `stream` | boolean | 否 | `stream` | 流式开关；后台任务当前以最终响应归一。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/responses"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.input` | `{"$map":{"from":{"$filter":{"from":{"$ref":"request.messages"},"as":"message","where":{"$ne":[{"$ref":"message.role"},"system"]}}},"as":"message","in":{"$merge":[{"$ref":"message"},{"content":{"$if":{"condition":{"$ref":"message.content.0.type"},"then":{"$map":{"from":{"$ref":"message.content"},"as":"part","in":{"$switch":{"cases":[{"when":{"$eq":[{"$ref":"part.type"},"text"]},"then":{"type":"input_text","text":{"$ref":"part.text"}}},{"when":{"$eq":[{"$ref":"part.type"},"image_url"]},"then":{"type":"input_image","image_url":{"$ref":"part.image_url.url"}}}],"default":{"$ref":"part"}}}}},"else":{"$ref":"message.content"}}}}]}}}` |
| `create.body.instructions` | `{"$omitEmpty":{"$ref":"request.instructions"}}` |
| `create.body.temperature` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.temperature"}}` |
| `create.body.top_p` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.top_p"}}` |
| `create.body.max_output_tokens` | `{"$omitEmpty":{"$coalesce":[{"$ref":"request.extra.max_output_tokens"},{"$ref":"request.providerOptions.xindu.max_output_tokens"}]}}` |
| `create.body.tools` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.tools"}}` |
| `create.body.tool_choice` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.tool_choice"}}` |
| `create.body.text` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.text"}}` |
| `create.body.reasoning` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.reasoning"}}` |
| `create.body.previous_response_id` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.previous_response_id"}}` |
| `create.body.store` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.store"}}` |
| `create.body.metadata` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.metadata"}}` |
| `create.body.stream` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.stream"}}` |
| `create.body.truncation` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.truncation"}}` |
| `create.body.user` | `{"$omitEmpty":{"$ref":"request.providerOptions.xindu.user"}}` |
| `agent.method` | `"POST"` |
| `agent.path` | `"/responses"` |
| `agent.contentType` | `"application/json"` |
| `agent.body` | `{"$merge":[{"$ref":"request.extra.agent.responses"},{"model":{"$ref":"request.model"}}]}` |

## Provider 扩展键

- `providerOptions.xindu.max_output_tokens`
- `providerOptions.xindu.metadata`
- `providerOptions.xindu.previous_response_id`
- `providerOptions.xindu.reasoning`
- `providerOptions.xindu.store`
- `providerOptions.xindu.stream`
- `providerOptions.xindu.temperature`
- `providerOptions.xindu.text`
- `providerOptions.xindu.tool_choice`
- `providerOptions.xindu.tools`
- `providerOptions.xindu.top_p`
- `providerOptions.xindu.truncation`
- `providerOptions.xindu.user`

流式传输由当前任务控制。非流式任务会忽略已保存的 `stream: true`。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.status` | `"succeeded"` |
| `response.textPaths[0]` | `"output_text"` |
| `response.reasoningPaths[0]` | `"reasoning.summary.0.text"` |
| `response.usage` | `{"$ref":"response.usage"}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.errorPaths[1]` | `"error.message"` |
| `response.messagePaths[0]` | `"error.message"` |
| `agentResponse.textPaths[0]` | `"output_text"` |
| `agentResponse.reasoningPaths[0]` | `"reasoning.summary.0.text"` |
| `agentResponse.toolCallsPath` | `"output"` |
| `agentResponse.toolCallIdPaths[0]` | `"call_id"` |
| `agentResponse.toolCallIdPaths[1]` | `"id"` |
| `agentResponse.toolCallNamePaths[0]` | `"name"` |
| `agentResponse.toolCallArgumentsPaths[0]` | `"arguments"` |

## 响应与错误

文本创作和 Agent 优先读取 `output_text`。标准 Responses 返回 `output` 数组时，影策按顺序拼接消息中的正文，单独解析工具调用。错误信息取自 `error.message`。

## 兼容边界

影策使用渠道密钥请求 `GET /v1/models`。可用模型因密钥而异。此插件只调用 `POST /v1/responses`，选择模型时请确认它支持该接口。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "xindu-responses",
  "name": "Xindu Responses",
  "version": "2.0.0",
  "author": "Xindu",
  "description": "Xindu Responses 声明式请求协议插件。",
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>",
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
        "id": "xindu",
        "label": "Xindu",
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
        "baseUrl": "https://xindu.xyz/v1",
        "requiresPublicMediaUrls": false,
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
            "description": "上游模型 ID。"
          },
          {
            "name": "messages",
            "type": "message[]",
            "required": true,
            "mapping": "provider message container",
            "description": "包含历史消息和当前用户输入。"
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
            "mapping": "max_tokens/max_output_tokens",
            "description": "最大输出 token。"
          },
          {
            "name": "tools",
            "type": "array",
            "required": false,
            "mapping": "tools/toolConfig",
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
            "mapping": "response_format/text",
            "description": "结构化输出配置。"
          },
          {
            "name": "stream",
            "type": "boolean",
            "required": false,
            "mapping": "stream",
            "description": "流式开关；后台任务当前以最终响应归一。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/responses",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "input": {
              "$map": {
                "from": {
                  "$filter": {
                    "from": {
                      "$ref": "request.messages"
                    },
                    "as": "message",
                    "where": {
                      "$ne": [
                        {
                          "$ref": "message.role"
                        },
                        "system"
                      ]
                    }
                  }
                },
                "as": "message",
                "in": {
                  "$merge": [
                    {
                      "$ref": "message"
                    },
                    {
                      "content": {
                        "$if": {
                          "condition": {
                            "$ref": "message.content.0.type"
                          },
                          "then": {
                            "$map": {
                              "from": {
                                "$ref": "message.content"
                              },
                              "as": "part",
                              "in": {
                                "$switch": {
                                  "cases": [
                                    {
                                      "when": {
                                        "$eq": [
                                          {
                                            "$ref": "part.type"
                                          },
                                          "text"
                                        ]
                                      },
                                      "then": {
                                        "type": "input_text",
                                        "text": {
                                          "$ref": "part.text"
                                        }
                                      }
                                    },
                                    {
                                      "when": {
                                        "$eq": [
                                          {
                                            "$ref": "part.type"
                                          },
                                          "image_url"
                                        ]
                                      },
                                      "then": {
                                        "type": "input_image",
                                        "image_url": {
                                          "$ref": "part.image_url.url"
                                        }
                                      }
                                    }
                                  ],
                                  "default": {
                                    "$ref": "part"
                                  }
                                }
                              }
                            }
                          },
                          "else": {
                            "$ref": "message.content"
                          }
                        }
                      }
                    }
                  ]
                }
              }
            },
            "instructions": {
              "$omitEmpty": {
                "$ref": "request.instructions"
              }
            },
            "temperature": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.temperature"
              }
            },
            "top_p": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.top_p"
              }
            },
            "max_output_tokens": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.extra.max_output_tokens"
                  },
                  {
                    "$ref": "request.providerOptions.xindu.max_output_tokens"
                  }
                ]
              }
            },
            "tools": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.tools"
              }
            },
            "tool_choice": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.tool_choice"
              }
            },
            "text": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.text"
              }
            },
            "reasoning": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.reasoning"
              }
            },
            "previous_response_id": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.previous_response_id"
              }
            },
            "store": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.store"
              }
            },
            "metadata": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.metadata"
              }
            },
            "stream": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.stream"
              }
            },
            "truncation": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.truncation"
              }
            },
            "user": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.xindu.user"
              }
            }
          }
        },
        "agent": {
          "method": "POST",
          "path": "/responses",
          "contentType": "application/json",
          "body": {
            "$merge": [
              {
                "$ref": "request.extra.agent.responses"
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
            "output_text"
          ],
          "reasoningPaths": [
            "reasoning.summary.0.text"
          ],
          "usage": {
            "$ref": "response.usage"
          },
          "errorPaths": [
            "error.code",
            "error.message"
          ],
          "messagePaths": [
            "error.message"
          ]
        },
        "agentResponse": {
          "textPaths": [
            "output_text"
          ],
          "reasoningPaths": [
            "reasoning.summary.0.text"
          ],
          "toolCallsPath": "output",
          "toolCallIdPaths": [
            "call_id",
            "id"
          ],
          "toolCallNamePaths": [
            "name"
          ],
          "toolCallArgumentsPaths": [
            "arguments"
          ]
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
