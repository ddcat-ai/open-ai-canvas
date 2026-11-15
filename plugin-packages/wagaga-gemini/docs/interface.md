# WagaAI Gemini generateContent 接口字段

## 协议身份

- 插件 ID：`wagaga-gemini`。
- Provider ID：`wagaga-gemini`。
- 能力：`text`。
- 默认 Base URL：`https://api.lk888.ai`。
- 鉴权驱动：`google-api-key`。
- 创建：`POST /v1beta/models/{{model}}:generateContent`。
- Agent：`POST /v1beta/models/{{model}}:generateContent`。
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
| `create.path` | `"/v1beta/models/{{model}}:generateContent"` |
| `create.contentType` | `"application/json"` |
| `create.body.contents` | `{"$map":{"from":{"$filter":{"from":{"$ref":"request.textMessages"},"as":"message","where":{"$ne":[{"$ref":"message.role"},"system"]}}},"as":"message","in":{"role":{"$if":{"condition":{"$eq":[{"$ref":"message.role"},"assistant"]},"then":"model","else":"user"}},"parts":{"$map":{"from":{"$ref":"message.parts"},"as":"part","in":{"$if":{"condition":{"$eq":[{"$ref":"part.type"},"text"]},"then":{"text":{"$ref":"part.text"}},"else":{"$if":{"condition":{"$ref":"part.isInline"},"then":{"inlineData":{"mimeType":{"$ref":"part.mimeType"},"data":{"$ref":"part.data"}}},"else":{"fileData":{"mimeType":{"$ref":"part.mimeType"},"fileUri":{"$ref":"part.value"}}}}}}}}}}}}` |
| `create.body.systemInstruction` | `{"$omitEmpty":{"$if":{"condition":{"$ref":"request.instructions"},"then":{"parts":[{"text":{"$ref":"request.instructions"}}]},"else":{"$if":{"condition":{"$gt":[{"$len":{"$filter":{"from":{"$ref":"request.textMessages"},"as":"message","where":{"$eq":[{"$ref":"message.role"},"system"]}}}},0]},"then":{"parts":{"$map":{"from":{"$filter":{"from":{"$ref":"request.textMessages"},"as":"message","where":{"$eq":[{"$ref":"message.role"},"system"]}}},"as":"system","in":{"text":{"$ref":"system.text"}}}}},"else":null}}}}}` |
| `create.body.generationConfig.temperature` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.temperature"}}` |
| `create.body.generationConfig.topP` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.topP"}}` |
| `create.body.generationConfig.topK` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.topK"}}` |
| `create.body.generationConfig.candidateCount` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.candidateCount"}}` |
| `create.body.generationConfig.maxOutputTokens` | `{"$omitEmpty":{"$coalesce":[{"$ref":"request.extra.max_tokens"},{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.maxOutputTokens"}]}}` |
| `create.body.generationConfig.stopSequences` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.stopSequences"}}` |
| `create.body.generationConfig.presencePenalty` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.presencePenalty"}}` |
| `create.body.generationConfig.frequencyPenalty` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.frequencyPenalty"}}` |
| `create.body.generationConfig.seed` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.seed"}}` |
| `create.body.generationConfig.responseMimeType` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.responseMimeType"}}` |
| `create.body.generationConfig.responseSchema` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.responseSchema"}}` |
| `create.body.generationConfig.thinkingConfig` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.thinkingConfig"}}` |
| `create.body.generationConfig.mediaResolution` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.generationConfig.mediaResolution"}}` |
| `create.body.safetySettings` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.safetySettings"}}` |
| `create.body.tools` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.tools"}}` |
| `create.body.toolConfig` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.toolConfig"}}` |
| `create.body.cachedContent` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.cachedContent"}}` |
| `create.body.labels` | `{"$omitEmpty":{"$ref":"request.providerOptions.wagaga-gemini.labels"}}` |
| `agent.method` | `"POST"` |
| `agent.path` | `"/v1beta/models/{{model}}:generateContent"` |
| `agent.contentType` | `"application/json"` |
| `agent.body` | `{"$ref":"request.extra.agent.gemini"}` |

## Provider 扩展键

- `providerOptions.wagaga-gemini.cachedContent`
- `providerOptions.wagaga-gemini.generationConfig.candidateCount`
- `providerOptions.wagaga-gemini.generationConfig.frequencyPenalty`
- `providerOptions.wagaga-gemini.generationConfig.maxOutputTokens`
- `providerOptions.wagaga-gemini.generationConfig.mediaResolution`
- `providerOptions.wagaga-gemini.generationConfig.presencePenalty`
- `providerOptions.wagaga-gemini.generationConfig.responseMimeType`
- `providerOptions.wagaga-gemini.generationConfig.responseSchema`
- `providerOptions.wagaga-gemini.generationConfig.seed`
- `providerOptions.wagaga-gemini.generationConfig.stopSequences`
- `providerOptions.wagaga-gemini.generationConfig.temperature`
- `providerOptions.wagaga-gemini.generationConfig.thinkingConfig`
- `providerOptions.wagaga-gemini.generationConfig.topK`
- `providerOptions.wagaga-gemini.generationConfig.topP`
- `providerOptions.wagaga-gemini.labels`
- `providerOptions.wagaga-gemini.safetySettings`
- `providerOptions.wagaga-gemini.toolConfig`
- `providerOptions.wagaga-gemini.tools`

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.status` | `"succeeded"` |
| `response.text` | `{"$ref":"response.candidates.0.content.parts.0.text"}` |
| `response.usage` | `{"$ref":"response.usageMetadata"}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.messagePaths[0]` | `"error.message"` |
| `agentResponse.textPaths[0]` | `"candidates.0.content.parts.0.text"` |
| `agentResponse.toolCallsPath` | `"candidates.0.content.parts"` |
| `agentResponse.toolCallIdPaths[0]` | `"functionCall.id"` |
| `agentResponse.toolCallNamePaths[0]` | `"functionCall.name"` |
| `agentResponse.toolCallArgumentsPaths[0]` | `"functionCall.args"` |
| `agentResponse.toolCallThoughtSignaturePaths[0]` | `"thoughtSignature"` |
| `agentResponse.toolCallThoughtSignaturePaths[1]` | `"thought_signature"` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

WagaAI Gemini 原生 generateContent。支持文本、图片、视频、音频 inlineData/fileData 与完整 generationConfig、safetySettings、tools、cachedContent、labels；流式 streamGenerateContent 和 Files/cachedContents 管理接口未由声明式插件覆盖。

## 可执行媒体输入合同

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 `url` 与 `data-uri`。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。 当前素材与历史多模态内容统一映射到 `request.textMessages`，保持顺序并发送 inlineData/fileData；无效内容在发送前拒绝。

视频合同 `includesAudio: true` 表示完整视频及其音轨进入 Gemini 多模态理解；音频独立输入支持 `url` 与 `data-uri`。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "wagaga-gemini",
  "name": "WagaAI Gemini generateContent",
  "version": "2.0.1",
  "author": "WagaAI / 影策",
  "description": "WagaAI Gemini generateContent 独立请求协议插件。",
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
        "id": "wagaga-gemini",
        "label": "WagaAI Gemini generateContent",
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
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "google-api-key",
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
          "path": "/v1beta/models/{{model}}:generateContent",
          "contentType": "application/json",
          "body": {
            "contents": {
              "$map": {
                "from": {
                  "$filter": {
                    "from": {
                      "$ref": "request.textMessages"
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
                  "role": {
                    "$if": {
                      "condition": {
                        "$eq": [
                          {
                            "$ref": "message.role"
                          },
                          "assistant"
                        ]
                      },
                      "then": "model",
                      "else": "user"
                    }
                  },
                  "parts": {
                    "$map": {
                      "from": {
                        "$ref": "message.parts"
                      },
                      "as": "part",
                      "in": {
                        "$if": {
                          "condition": {
                            "$eq": [
                              {
                                "$ref": "part.type"
                              },
                              "text"
                            ]
                          },
                          "then": {
                            "text": {
                              "$ref": "part.text"
                            }
                          },
                          "else": {
                            "$if": {
                              "condition": {
                                "$ref": "part.isInline"
                              },
                              "then": {
                                "inlineData": {
                                  "mimeType": {
                                    "$ref": "part.mimeType"
                                  },
                                  "data": {
                                    "$ref": "part.data"
                                  }
                                }
                              },
                              "else": {
                                "fileData": {
                                  "mimeType": {
                                    "$ref": "part.mimeType"
                                  },
                                  "fileUri": {
                                    "$ref": "part.value"
                                  }
                                }
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                }
              }
            },
            "systemInstruction": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$ref": "request.instructions"
                  },
                  "then": {
                    "parts": [
                      {
                        "text": {
                          "$ref": "request.instructions"
                        }
                      }
                    ]
                  },
                  "else": {
                    "$if": {
                      "condition": {
                        "$gt": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "request.textMessages"
                                },
                                "as": "message",
                                "where": {
                                  "$eq": [
                                    {
                                      "$ref": "message.role"
                                    },
                                    "system"
                                  ]
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      "then": {
                        "parts": {
                          "$map": {
                            "from": {
                              "$filter": {
                                "from": {
                                  "$ref": "request.textMessages"
                                },
                                "as": "message",
                                "where": {
                                  "$eq": [
                                    {
                                      "$ref": "message.role"
                                    },
                                    "system"
                                  ]
                                }
                              }
                            },
                            "as": "system",
                            "in": {
                              "text": {
                                "$ref": "system.text"
                              }
                            }
                          }
                        }
                      },
                      "else": null
                    }
                  }
                }
              }
            },
            "generationConfig": {
              "temperature": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.temperature"
                }
              },
              "topP": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.topP"
                }
              },
              "topK": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.topK"
                }
              },
              "candidateCount": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.candidateCount"
                }
              },
              "maxOutputTokens": {
                "$omitEmpty": {
                  "$coalesce": [
                    {
                      "$ref": "request.extra.max_tokens"
                    },
                    {
                      "$ref": "request.providerOptions.wagaga-gemini.generationConfig.maxOutputTokens"
                    }
                  ]
                }
              },
              "stopSequences": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.stopSequences"
                }
              },
              "presencePenalty": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.presencePenalty"
                }
              },
              "frequencyPenalty": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.frequencyPenalty"
                }
              },
              "seed": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.seed"
                }
              },
              "responseMimeType": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.responseMimeType"
                }
              },
              "responseSchema": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.responseSchema"
                }
              },
              "thinkingConfig": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.thinkingConfig"
                }
              },
              "mediaResolution": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.wagaga-gemini.generationConfig.mediaResolution"
                }
              }
            },
            "safetySettings": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-gemini.safetySettings"
              }
            },
            "tools": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-gemini.tools"
              }
            },
            "toolConfig": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-gemini.toolConfig"
              }
            },
            "cachedContent": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-gemini.cachedContent"
              }
            },
            "labels": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaga-gemini.labels"
              }
            }
          }
        },
        "agent": {
          "method": "POST",
          "path": "/v1beta/models/{{model}}:generateContent",
          "contentType": "application/json",
          "body": {
            "$ref": "request.extra.agent.gemini"
          }
        },
        "response": {
          "status": "succeeded",
          "text": {
            "$ref": "response.candidates.0.content.parts.0.text"
          },
          "usage": {
            "$ref": "response.usageMetadata"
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
            "candidates.0.content.parts.0.text"
          ],
          "toolCallsPath": "candidates.0.content.parts",
          "toolCallIdPaths": [
            "functionCall.id"
          ],
          "toolCallNamePaths": [
            "functionCall.name"
          ],
          "toolCallArgumentsPaths": [
            "functionCall.args"
          ],
          "toolCallThoughtSignaturePaths": [
            "thoughtSignature",
            "thought_signature"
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
          "image": {
            "transports": [
              "url",
              "data-uri"
            ],
            "mimeTypes": [
              "image/jpeg",
              "image/png",
              "image/gif",
              "image/webp"
            ]
          },
          "audio": {
            "transports": [
              "url",
              "data-uri"
            ],
            "mimeTypes": [
              "audio/wav",
              "audio/x-wav",
              "audio/mpeg",
              "audio/ogg",
              "audio/flac",
              "audio/x-flac",
              "audio/mp4",
              "audio/aac",
              "audio/webm"
            ]
          }
        },
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.textInput.invalidCount"
                },
                0
              ]
            },
            "message": "Invalid text multimodal input; check media data and MIME type."
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.textInput.parts"
                      },
                      "as": "part",
                      "where": {
                        "$not": {
                          "$in": [
                            {
                              "$ref": "part.type"
                            },
                            [
                              "text",
                              "image",
                              "video",
                              "audio"
                            ]
                          ]
                        }
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "Unsupported media type for this native text profile."
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.textMessages"
                      },
                      "as": "message",
                      "where": {
                        "$not": {
                          "$in": [
                            {
                              "$ref": "message.role"
                            },
                            [
                              "system",
                              "user",
                              "assistant"
                            ]
                          ]
                        }
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "Unsupported message role; use the native Agent path for tool conversations."
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$filter": {
                          "from": {
                            "$ref": "request.textMessages"
                          },
                          "as": "message",
                          "where": {
                            "$eq": [
                              {
                                "$ref": "message.role"
                              },
                              "system"
                            ]
                          }
                        }
                      },
                      "as": "system",
                      "where": {
                        "$gt": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "system.parts"
                                },
                                "as": "part",
                                "where": {
                                  "$ne": [
                                    {
                                      "$ref": "part.type"
                                    },
                                    "text"
                                  ]
                                }
                              }
                            }
                          },
                          0
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "System instructions accept text only."
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.textInput.parts"
                      },
                      "as": "part",
                      "where": {
                        "$and": [
                          {
                            "$ne": [
                              {
                                "$ref": "part.type"
                              },
                              "text"
                            ]
                          },
                          {
                            "$not": {
                              "$ref": "part.isInline"
                            }
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$first": {
                                    "$split": [
                                      {
                                        "$ref": "part.value"
                                      },
                                      ":"
                                    ]
                                  }
                                },
                                [
                                  "https"
                                ]
                              ]
                            }
                          }
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "Unsupported media URI scheme for this native Gemini profile."
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.textInput.parts"
                      },
                      "as": "part",
                      "where": {
                        "$and": [
                          {
                            "$ne": [
                              {
                                "$ref": "part.type"
                              },
                              "text"
                            ]
                          },
                          {
                            "$not": {
                              "$ref": "part.mimeType"
                            }
                          }
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "Gemini media requires an explicit MIME type; provide media metadata."
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.textInput.parts"
                      },
                      "as": "part",
                      "where": {
                        "$and": [
                          {
                            "$ne": [
                              {
                                "$ref": "part.type"
                              },
                              "text"
                            ]
                          },
                          {
                            "$ne": [
                              {
                                "$first": {
                                  "$split": [
                                    {
                                      "$ref": "part.mimeType"
                                    },
                                    "/"
                                  ]
                                }
                              },
                              {
                                "$ref": "part.type"
                              }
                            ]
                          }
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "Media MIME type must match the declared image, video or audio content type."
          }
        ]
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
