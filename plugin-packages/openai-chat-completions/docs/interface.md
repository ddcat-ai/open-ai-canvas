# OpenAI Chat Completions 接口字段

## 协议身份

- 插件 ID：`openai-chat-completions`。
- Provider ID：`chat-completion`。
- 能力：`text`。
- 默认 Base URL：`https://api.openai.com`。
- 鉴权驱动：`bearer`。
- 创建：`POST /chat/completions`。
- Agent：`POST /chat/completions`。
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
| `create.path` | `"/chat/completions"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.messages` | `{"$map":{"from":{"$ref":"request.messages"},"as":"message","in":{"$merge":[{"$ref":"message"},{"content":{"$if":{"condition":{"$ref":"message.content.0.type"},"then":{"$map":{"from":{"$ref":"message.content"},"as":"part","in":{"$if":{"condition":{"$eq":[{"$ref":"part.type"},"audio_url"]},"then":{"type":"input_audio","input_audio":{"data":{"$dataPayload":{"$ref":"part.audio_url.url"}},"format":{"$if":{"condition":{"$eq":[{"$dataMime":{"$ref":"part.audio_url.url"}},"audio/mpeg"]},"then":"mp3","else":"wav"}}}},"else":{"$if":{"condition":{"$eq":[{"$ref":"part.type"},"input_audio"]},"then":{"$merge":[{"$ref":"part"},{"input_audio":{"$merge":[{"$ref":"part.input_audio"},{"data":{"$if":{"condition":{"$dataPayload":{"$ref":"part.input_audio.data"}},"then":{"$dataPayload":{"$ref":"part.input_audio.data"}},"else":{"$ref":"part.input_audio.data"}}}}]}}]},"else":{"$ref":"part"}}}}}}},"else":{"$ref":"message.content"}}}}]}}}` |
| `create.body.temperature` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.temperature"}}` |
| `create.body.top_p` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.top_p"}}` |
| `create.body.max_tokens` | `{"$omitEmpty":{"$coalesce":[{"$ref":"request.extra.max_tokens"},{"$ref":"request.providerOptions.chat-completion.max_tokens"}]}}` |
| `create.body.tools` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.tools"}}` |
| `create.body.tool_choice` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.tool_choice"}}` |
| `create.body.response_format` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.response_format"}}` |
| `create.body.stream` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.stream"}}` |
| `create.body.stop` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.stop"}}` |
| `create.body.seed` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.seed"}}` |
| `create.body.frequency_penalty` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.frequency_penalty"}}` |
| `create.body.presence_penalty` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.presence_penalty"}}` |
| `create.body.logprobs` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.logprobs"}}` |
| `create.body.top_logprobs` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.top_logprobs"}}` |
| `create.body.user` | `{"$omitEmpty":{"$ref":"request.providerOptions.chat-completion.user"}}` |
| `agent.method` | `"POST"` |
| `agent.path` | `"/chat/completions"` |
| `agent.contentType` | `"application/json"` |
| `agent.body` | `{"$merge":[{"$ref":"request.extra.agent.chatCompletion"},{"model":{"$ref":"request.model"}}]}` |

## Provider 扩展键

- `providerOptions.chat-completion.frequency_penalty`
- `providerOptions.chat-completion.logprobs`
- `providerOptions.chat-completion.max_tokens`
- `providerOptions.chat-completion.presence_penalty`
- `providerOptions.chat-completion.response_format`
- `providerOptions.chat-completion.seed`
- `providerOptions.chat-completion.stop`
- `providerOptions.chat-completion.stream`
- `providerOptions.chat-completion.temperature`
- `providerOptions.chat-completion.tool_choice`
- `providerOptions.chat-completion.tools`
- `providerOptions.chat-completion.top_logprobs`
- `providerOptions.chat-completion.top_p`
- `providerOptions.chat-completion.user`

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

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

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

该包只代表上述线协议 profile；同一品牌的其他 endpoint、云区域或网关包装必须使用独立插件，不能根据模型名猜测。

## 可执行媒体输入合同

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 `url` 与 `data-uri`。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。

音频合同只声明已实现的 WAV/MP3 `data-uri`；历史 `input_audio` 与当前内联音频统一发送标准 `input_audio: {data: 原始Base64, format}`，不声明远程音频 URL。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "openai-chat-completions",
  "name": "OpenAI Chat Completions",
  "version": "2.0.1",
  "author": "OpenAI / 影策",
  "description": "OpenAI Chat Completions 独立请求协议插件。",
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
        "id": "chat-completion",
        "label": "OpenAI Chat Completions",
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
        "baseUrl": "https://api.openai.com",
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
          "path": "/chat/completions",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "messages": {
              "$map": {
                "from": {
                  "$ref": "request.messages"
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
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "part.type"
                                      },
                                      "audio_url"
                                    ]
                                  },
                                  "then": {
                                    "type": "input_audio",
                                    "input_audio": {
                                      "data": {
                                        "$dataPayload": {
                                          "$ref": "part.audio_url.url"
                                        }
                                      },
                                      "format": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$dataMime": {
                                                  "$ref": "part.audio_url.url"
                                                }
                                              },
                                              "audio/mpeg"
                                            ]
                                          },
                                          "then": "mp3",
                                          "else": "wav"
                                        }
                                      }
                                    }
                                  },
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "part.type"
                                          },
                                          "input_audio"
                                        ]
                                      },
                                      "then": {
                                        "$merge": [
                                          {
                                            "$ref": "part"
                                          },
                                          {
                                            "input_audio": {
                                              "$merge": [
                                                {
                                                  "$ref": "part.input_audio"
                                                },
                                                {
                                                  "data": {
                                                    "$if": {
                                                      "condition": {
                                                        "$dataPayload": {
                                                          "$ref": "part.input_audio.data"
                                                        }
                                                      },
                                                      "then": {
                                                        "$dataPayload": {
                                                          "$ref": "part.input_audio.data"
                                                        }
                                                      },
                                                      "else": {
                                                        "$ref": "part.input_audio.data"
                                                      }
                                                    }
                                                  }
                                                }
                                              ]
                                            }
                                          }
                                        ]
                                      },
                                      "else": {
                                        "$ref": "part"
                                      }
                                    }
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
            "temperature": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.temperature"
              }
            },
            "top_p": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.top_p"
              }
            },
            "max_tokens": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.extra.max_tokens"
                  },
                  {
                    "$ref": "request.providerOptions.chat-completion.max_tokens"
                  }
                ]
              }
            },
            "tools": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.tools"
              }
            },
            "tool_choice": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.tool_choice"
              }
            },
            "response_format": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.response_format"
              }
            },
            "stream": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.stream"
              }
            },
            "stop": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.stop"
              }
            },
            "seed": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.seed"
              }
            },
            "frequency_penalty": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.frequency_penalty"
              }
            },
            "presence_penalty": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.presence_penalty"
              }
            },
            "logprobs": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.logprobs"
              }
            },
            "top_logprobs": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.top_logprobs"
              }
            },
            "user": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.chat-completion.user"
              }
            }
          }
        },
        "agent": {
          "method": "POST",
          "path": "/chat/completions",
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
              "url",
              "data-uri"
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
          },
          "audio": {
            "transports": [
              "data-uri"
            ],
            "mimeTypes": [
              "audio/wav",
              "audio/x-wav",
              "audio/mpeg"
            ]
          }
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
