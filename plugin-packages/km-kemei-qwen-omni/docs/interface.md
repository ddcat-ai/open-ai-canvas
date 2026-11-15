# Qwen3.8 Omni 多模态理解接口

## 身份与传输

- 插件 / Provider ID：`km-kemei-qwen-omni`。
- 能力：`text`，理解图片、视频、声音后输出文字；并非 image/video/audio 生成协议。
- 推荐 Base URL：`https://ai.kemeitv.cn/v1`。
- 创建：`POST /v1/chat/completions`，`originPath: true`，避免 Base URL 的 `/v1` 被重复拼接。
- 鉴权：`Authorization: Bearer <平台 Token>`，宿主注入，请勿放入 JSON 或 URL。
- 默认 `stream: false`，`modalities: ["text"]`，`reasoning_effort: "none"`。视频理解默认关闭深度思考，管理员可通过模型思考合同或协议选项显式更改。
- 流式时 `stream: true`、`stream_options.include_usage: true`，宿主解析标准 Chat SSE、文本 / 思考增量及 usage。没有异步轮询和任务取消端点；取消依赖请求上下文。

## 输入映射

| 统一输入 | 发送的内容块 |
| --- | --- |
| 文字 | `{"type":"text","text":"..."}` |
| 图片 | `{"type":"image_url","image_url":{"url":"https://... 或 data:image/png;base64,..."}}` |
| 完整视频 | `{"type":"video_url","video_url":{"url":"https://... 或 data:video/mp4;base64,..."}}` |
| 完整音频 | `{"type":"input_audio","input_audio":{"data":"https://... 或 data:audio/wav;base64,...","format":"wav"}}` |

支持顶层 `images/videos/audios/inputs` 和历史 `messages` 中的内容块。保持消息顺序、媒体顺序和正文；没有媒体的消息使用字符串。媒体只允许出现在 user 消息；无效 Base64、空引用、未知内容块、非 HTTP(S) URL 会在发送前拒绝。插件自身不抓取远程媒体，资源授权、出站检查和内联转换继续由宿主负责。

图片保留原始 `detail` 等 `image_url` 子属性；视频保留原始 `video_url` 子属性。发送完整文件且保留视频自带音轨，不添加未经文档证实的 `enable_audio` 参数。

音频优先使用 MIME 得到格式，其次使用 `providerOptions.km-kemei-qwen-omni.audio_format`，最后使用 URL 扩展名推断，移除查询和片段后判断。无 MIME、无扩展名且未配置格式时拒绝发送。常见格式包括 wav/mp3/flac/aac/ogg/opus/mp4/amr/3gp/3gpp/webm，实际可用值仍取决于平台通道。历史 OpenAI `input_audio` 原始 Base64（wav/mp3）会转换成完整 Data URI。为兼容官方 DashScope 契约，发送的 `input_audio.data` 使用完整 Data URI 或 HTTP URL，不发送裸 Base64。该模型的视频文件会理解画面和原音轨。

## 请求示例：图片、音频、视频混合输入

```json
{
  "model": "qwen3.8-omni-flash",
  "messages": [
    {"role": "system", "content": "请用中文准确描述素材，只返回 JSON。"},
    {
      "role": "user",
      "content": [
        {"type": "text", "text": "结合产品图、配音和视频，总结卖点与镜头内容。"},
        {"type": "image_url", "image_url": {"url": "https://media.example/product.jpg"}},
        {"type": "input_audio", "input_audio": {"data": "https://media.example/voice.wav", "format": "wav"}},
        {"type": "video_url", "video_url": {"url": "https://media.example/reference.mp4"}}
      ]
    }
  ],
  "modalities": ["text"],
  "reasoning_effort": "none",
  "stream": false
}
```

## 扩展参数

选项位于 `providerOptions.km-kemei-qwen-omni`：

- `stream`、`temperature`、`top_p`、`max_tokens`。
- `reasoning_effort`：`none/minimal/low/medium/high/xhigh/max`，默认 `none`；Qwen 官方把 minimal 视为 low，把 high/max 视为 xhigh。
- `response_format`、`tools`、`tool_choice`、`parallel_tool_calls`。
- `stop`、`seed`、`frequency_penalty`、`presence_penalty`、`use_multichannel`（空间音频），仅在平台支持时使用。
- `audio_format`：帮助没有 MIME 或扩展名的远程音频声明格式。

不能设置音频输出 `audio`、非 text 的 `modalities`，也不能设置 `thinking_budget`；该协议统一用 `reasoning_effort`。模型能力的思考配置如已启用，以宿主选择的档位为准。平台对扩展参数的支持需实际验收；拒绝时请检查渠道文档，不应通过自动重发来猜测收费请求参数。

Agent 请求保留完整 tools、tool result 消息、stream 及工具调用 ID，补齐模型、默认 text modalities 和默认 none 思考。工具调用返回按 Chat Completions 标准读取 `tool_calls`。

## 响应与用量

- 同步文字：`choices[0].message.content`；兼容 `choices[0].text`。
- 思考内容：`choices[0].message.reasoning_content`，与最终答案分开。
- 用量：保留原始 `usage`，包含可能出现的 `prompt_tokens`、`completion_tokens`、`total_tokens` 及嵌套 token details；不假定 audio/video 明细始终存在。
- 上游业务错误：`error.code` / `error.message` 均识别为失败，避免只有 message 的错误体被当成功。
- HTTP 错误、Token 注入、超时、费用及日志继续使用宿主实现。

## 大小和能力边界

官方 Qwen3.8 文档给出 URL 方式图片最多 2048 张、Base64 图片最多 250 张，视频最多 64 个，视频最长 2 小时，音频最长 3 小时。混合输入的合计数量和时长未明确；不能把这些数字视为可美渠道或影策的允许上限。官方视频 Base64 编码串要求小于 10MB，宿主的实际请求 / 内联限制可能更严格。大视频应按已授权资源的可访问 URL 发送；商品视频的预处理能力不等于平台允许更大 Base64 请求。

安装时不擅自打开原模型的引用上限、计费或功能开关。建议先用单张图、短音频与短视频验证，再按实际通道能力配置数量和大小。普通文字模型能力目前能声明图片和视频上限，音频输入由协议校验和媒体路径处理，不新增一个伪造的 TTS 能力。

本插件需要支持 `inputMedia` 媒体输入合同的宿主。原生视频支持按所选协议的明确合同判断，新增协议 ID 无需修改宿主白名单。

## 可执行媒体输入合同

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 `url` 与 `data-uri`。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。 视频包含音轨理解，`maxEncodedBytes: 9999999` 按每项完整 Data URI 长度执行（官方要求小于 10 MB）；每次最多 64 段、每段最多 7200 秒。图片保守统一最多 250 张，音频每段最多 10800 秒；原文件大小仍由宿主预算限制。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "km-kemei-qwen-omni",
  "name": "可美 Qwen3.8 Omni Flash",
  "version": "1.1.0",
  "author": "影策",
  "description": "可美 OpenAI 兼容网关的 Qwen3.8 Omni 多模态理解协议：图片、完整视频及音频输入，文字与思考结果输出。",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "可美平台 Token",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "km-kemei-qwen-omni",
        "label": "可美 Qwen3.8 Omni Flash",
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
        "baseUrl": "https://ai.kemeitv.cn/v1",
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
            "description": "模型 ID，使用渠道实际开放的 qwen3.8-omni-flash。"
          },
          {
            "name": "messages",
            "type": "message[]",
            "required": false,
            "mapping": "messages",
            "description": "历史消息与多模态内容块。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "messages[].content[].image_url",
            "description": "图片 HTTP(S) URL 或 Base64 Data URI。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "messages[].content[].video_url",
            "description": "完整视频与原有音轨；不会抽帧替代视频。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "messages[].content[].input_audio",
            "description": "完整音频 URL 或 Base64 Data URI，并附格式。"
          },
          {
            "name": "stream",
            "type": "boolean",
            "required": false,
            "mapping": "stream",
            "description": "支持同步和 SSE 流式，流式请求统计 usage。"
          },
          {
            "name": "reasoning_effort",
            "type": "string",
            "required": false,
            "mapping": "reasoning_effort",
            "description": "默认 none；可配置其他官方支持档位。"
          },
          {
            "name": "audio_format",
            "type": "string",
            "required": false,
            "mapping": "input_audio.format",
            "description": "无扩展名且无 MIME 的音频 URL 使用此参数。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "km-kemei-qwen-omni",
            "description": "仅在插件命名空间内读取扩展字段。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.capability"
                },
                "text"
              ]
            },
            "message": "Qwen Omni 协议用于多模态理解并返回文本，请选择文字能力。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.textInput.invalidCount"
                },
                0
              ]
            },
            "message": "参考媒体为空、Base64 无效或包含不支持的内容块。"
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
            "message": "仅支持文字、图片、音频和视频输入。"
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
                        "$and": [
                          {
                            "$not": {
                              "$eq": [
                                {
                                  "$ref": "message.role"
                                },
                                "user"
                              ]
                            }
                          },
                          {
                            "$gt": [
                              {
                                "$len": {
                                  "$filter": {
                                    "from": {
                                      "$ref": "message.parts"
                                    },
                                    "as": "part",
                                    "where": {
                                      "$not": {
                                        "$eq": [
                                          {
                                            "$ref": "part.type"
                                          },
                                          "text"
                                        ]
                                      }
                                    }
                                  }
                                }
                              },
                              0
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
            "message": "图片、音频和视频只能放在用户消息中。"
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
                            "$ref": "request.textInput.parts"
                          },
                          "as": "part",
                          "where": {
                            "$and": [
                              {
                                "$not": {
                                  "$eq": [
                                    {
                                      "$ref": "part.type"
                                    },
                                    "text"
                                  ]
                                }
                              },
                              {
                                "$eq": [
                                  {
                                    "$ref": "part.isInline"
                                  },
                                  false
                                ]
                              }
                            ]
                          }
                        }
                      },
                      "as": "part",
                      "where": {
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
                              "https",
                              "http"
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
            "message": "参考媒体仅支持 HTTP(S) 地址或有效的 Base64 Data URI。"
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
                            "$ref": "request.textInput.parts"
                          },
                          "as": "part",
                          "where": {
                            "$eq": [
                              {
                                "$ref": "part.type"
                              },
                              "audio"
                            ]
                          }
                        }
                      },
                      "as": "part",
                      "where": {
                        "$not": {
                          "$in": [
                            {
                              "$coalesce": [
                                {
                                  "$ref": "part.format"
                                },
                                {
                                  "$ref": "request.providerOptions.km-kemei-qwen-omni.audio_format"
                                },
                                {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$last": {
                                            "$split": [
                                              {
                                                "$first": {
                                                  "$split": [
                                                    {
                                                      "$first": {
                                                        "$split": [
                                                          {
                                                            "$lower": {
                                                              "$ref": "part.value"
                                                            }
                                                          },
                                                          "?"
                                                        ]
                                                      }
                                                    },
                                                    "#"
                                                  ]
                                                }
                                              },
                                              "."
                                            ]
                                          }
                                        },
                                        "wave"
                                      ]
                                    },
                                    "then": "wav",
                                    "else": {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$last": {
                                                "$split": [
                                                  {
                                                    "$first": {
                                                      "$split": [
                                                        {
                                                          "$first": {
                                                            "$split": [
                                                              {
                                                                "$lower": {
                                                                  "$ref": "part.value"
                                                                }
                                                              },
                                                              "?"
                                                            ]
                                                          }
                                                        },
                                                        "#"
                                                      ]
                                                    }
                                                  },
                                                  "."
                                                ]
                                              }
                                            },
                                            "mpeg"
                                          ]
                                        },
                                        "then": "mp3",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$last": {
                                                    "$split": [
                                                      {
                                                        "$first": {
                                                          "$split": [
                                                            {
                                                              "$first": {
                                                                "$split": [
                                                                  {
                                                                    "$lower": {
                                                                      "$ref": "part.value"
                                                                    }
                                                                  },
                                                                  "?"
                                                                ]
                                                              }
                                                            },
                                                            "#"
                                                          ]
                                                        }
                                                      },
                                                      "."
                                                    ]
                                                  }
                                                },
                                                "m4a"
                                              ]
                                            },
                                            "then": "mp4",
                                            "else": {
                                              "$last": {
                                                "$split": [
                                                  {
                                                    "$first": {
                                                      "$split": [
                                                        {
                                                          "$first": {
                                                            "$split": [
                                                              {
                                                                "$lower": {
                                                                  "$ref": "part.value"
                                                                }
                                                              },
                                                              "?"
                                                            ]
                                                          }
                                                        },
                                                        "#"
                                                      ]
                                                    }
                                                  },
                                                  "."
                                                ]
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              ]
                            },
                            [
                              "wav",
                              "mp3",
                              "flac",
                              "aac",
                              "ogg",
                              "opus",
                              "mp4",
                              "amr",
                              "3gp",
                              "3gpp",
                              "webm"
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
            "message": "音频需要可识别的格式：请填写 MIME 类型，使用带扩展名的链接，或配置 audio_format。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.km-kemei-qwen-omni.reasoning_effort"
                    },
                    "none"
                  ]
                },
                [
                  "none",
                  "minimal",
                  "low",
                  "medium",
                  "high",
                  "xhigh",
                  "max"
                ]
              ]
            },
            "message": "reasoning_effort 仅支持 none、minimal、low、medium、high、xhigh、max。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.km-kemei-qwen-omni.audio"
                },
                null
              ]
            },
            "message": "qwen3.8-omni-flash 仅输出文本，不支持 audio 语音输出参数。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.km-kemei-qwen-omni.thinking_budget"
                },
                null
              ]
            },
            "message": "该协议使用 reasoning_effort，请勿同时设置 thinking_budget。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-qwen-omni.modalities"
                    },
                    null
                  ]
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-qwen-omni.modalities"
                    },
                    [
                      "text"
                    ]
                  ]
                }
              ]
            },
            "message": "qwen3.8-omni-flash 的 modalities 仅支持 [text]。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/chat/completions",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "messages": {
              "$map": {
                "from": {
                  "$ref": "request.textMessages"
                },
                "as": "message",
                "in": {
                  "role": {
                    "$ref": "message.role"
                  },
                  "content": {
                    "$if": {
                      "condition": {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "message.parts"
                                },
                                "as": "part",
                                "where": {
                                  "$not": {
                                    "$eq": [
                                      {
                                        "$ref": "part.type"
                                      },
                                      "text"
                                    ]
                                  }
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      "then": {
                        "$ref": "message.text"
                      },
                      "else": {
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
                                "type": "text",
                                "text": {
                                  "$ref": "part.text"
                                }
                              },
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "part.type"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": {
                                    "type": "image_url",
                                    "image_url": {
                                      "$merge": [
                                        {
                                          "$ref": "part.raw.image_url"
                                        },
                                        {
                                          "url": {
                                            "$ref": "part.value"
                                          }
                                        }
                                      ]
                                    }
                                  },
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "part.type"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": {
                                        "type": "video_url",
                                        "video_url": {
                                          "$merge": [
                                            {
                                              "$ref": "part.raw.video_url"
                                            },
                                            {
                                              "url": {
                                                "$ref": "part.value"
                                              }
                                            }
                                          ]
                                        }
                                      },
                                      "else": {
                                        "type": "input_audio",
                                        "input_audio": {
                                          "data": {
                                            "$ref": "part.value"
                                          },
                                          "format": {
                                            "$coalesce": [
                                              {
                                                "$ref": "part.format"
                                              },
                                              {
                                                "$ref": "request.providerOptions.km-kemei-qwen-omni.audio_format"
                                              },
                                              {
                                                "$if": {
                                                  "condition": {
                                                    "$eq": [
                                                      {
                                                        "$last": {
                                                          "$split": [
                                                            {
                                                              "$first": {
                                                                "$split": [
                                                                  {
                                                                    "$first": {
                                                                      "$split": [
                                                                        {
                                                                          "$lower": {
                                                                            "$ref": "part.value"
                                                                          }
                                                                        },
                                                                        "?"
                                                                      ]
                                                                    }
                                                                  },
                                                                  "#"
                                                                ]
                                                              }
                                                            },
                                                            "."
                                                          ]
                                                        }
                                                      },
                                                      "wave"
                                                    ]
                                                  },
                                                  "then": "wav",
                                                  "else": {
                                                    "$if": {
                                                      "condition": {
                                                        "$eq": [
                                                          {
                                                            "$last": {
                                                              "$split": [
                                                                {
                                                                  "$first": {
                                                                    "$split": [
                                                                      {
                                                                        "$first": {
                                                                          "$split": [
                                                                            {
                                                                              "$lower": {
                                                                                "$ref": "part.value"
                                                                              }
                                                                            },
                                                                            "?"
                                                                          ]
                                                                        }
                                                                      },
                                                                      "#"
                                                                    ]
                                                                  }
                                                                },
                                                                "."
                                                              ]
                                                            }
                                                          },
                                                          "mpeg"
                                                        ]
                                                      },
                                                      "then": "mp3",
                                                      "else": {
                                                        "$if": {
                                                          "condition": {
                                                            "$eq": [
                                                              {
                                                                "$last": {
                                                                  "$split": [
                                                                    {
                                                                      "$first": {
                                                                        "$split": [
                                                                          {
                                                                            "$first": {
                                                                              "$split": [
                                                                                {
                                                                                  "$lower": {
                                                                                    "$ref": "part.value"
                                                                                  }
                                                                                },
                                                                                "?"
                                                                              ]
                                                                            }
                                                                          },
                                                                          "#"
                                                                        ]
                                                                      }
                                                                    },
                                                                    "."
                                                                  ]
                                                                }
                                                              },
                                                              "m4a"
                                                            ]
                                                          },
                                                          "then": "mp4",
                                                          "else": {
                                                            "$last": {
                                                              "$split": [
                                                                {
                                                                  "$first": {
                                                                    "$split": [
                                                                      {
                                                                        "$first": {
                                                                          "$split": [
                                                                            {
                                                                              "$lower": {
                                                                                "$ref": "part.value"
                                                                              }
                                                                            },
                                                                            "?"
                                                                          ]
                                                                        }
                                                                      },
                                                                      "#"
                                                                    ]
                                                                  }
                                                                },
                                                                "."
                                                              ]
                                                            }
                                                          }
                                                        }
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            ]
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
                    }
                  }
                }
              }
            },
            "modalities": [
              "text"
            ],
            "reasoning_effort": {
              "$coalesce": [
                {
                  "$ref": "request.providerOptions.km-kemei-qwen-omni.reasoning_effort"
                },
                "none"
              ]
            },
            "stream": {
              "$if": {
                "condition": {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-qwen-omni.stream"
                    },
                    true
                  ]
                },
                "then": true,
                "else": false
              }
            },
            "temperature": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.temperature"
              }
            },
            "top_p": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.top_p"
              }
            },
            "tools": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.tools"
              }
            },
            "tool_choice": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.tool_choice"
              }
            },
            "parallel_tool_calls": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.parallel_tool_calls"
              }
            },
            "response_format": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.response_format"
              }
            },
            "stop": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.stop"
              }
            },
            "seed": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.seed"
              }
            },
            "frequency_penalty": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.frequency_penalty"
              }
            },
            "presence_penalty": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.presence_penalty"
              }
            },
            "use_multichannel": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-qwen-omni.use_multichannel"
              }
            },
            "max_tokens": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.extra.max_tokens"
                  },
                  {
                    "$ref": "request.providerOptions.km-kemei-qwen-omni.max_tokens"
                  }
                ]
              }
            },
            "stream_options": {
              "$if": {
                "condition": {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-qwen-omni.stream"
                    },
                    true
                  ]
                },
                "then": {
                  "include_usage": true
                },
                "else": null
              }
            }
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
            "error.code",
            "error.message"
          ],
          "messagePaths": [
            "error.message"
          ]
        },
        "agent": {
          "method": "POST",
          "path": "/v1/chat/completions",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "$merge": [
              {
                "$ref": "request.extra.agent.chatCompletion"
              },
              {
                "model": {
                  "$ref": "request.model"
                },
                "modalities": [
                  "text"
                ],
                "reasoning_effort": {
                  "$coalesce": [
                    {
                      "$ref": "request.extra.agent.chatCompletion.reasoning_effort"
                    },
                    "none"
                  ]
                }
              }
            ]
          }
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
            "maxCount": 64,
            "maxEncodedBytes": 9999999,
            "maxDurationSeconds": 7200,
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
            ],
            "maxCount": 250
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
              "audio/webm",
              "audio/opus",
              "audio/amr",
              "audio/3gpp"
            ],
            "maxDurationSeconds": 10800
          }
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
