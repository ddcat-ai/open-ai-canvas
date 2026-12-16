# 千问短音频识别

## 使用范围

系统渠道按「音频」能力配置此识别协议。请求通过 `audios` 传入单个音频 Data URI 或可公开读取的 URL。系统剪辑只发送本地提取的 16 kHz 单声道 WAV，使用 Base64 Data URI，无需公开原片。插件从音频 MIME 类型获得格式，未提供 MIME 的 URL 可在 `providerOptions.qianwenai-maas-asr.audio_format` 中指定格式。

普通请求一次返回完整文字。智能剪辑使用 `transcribe-segments` 操作请求 SSE。按实际响应类型接收事件流或一次性 JSON。自动识别不指定语种，手动指定时通过 `language_hints` 传递。语种提示和保留方言不能与说话人分离同时使用。

## 响应与用量

`output.text` 为累计文本。剪辑只使用最终句的 `begin_time` 和 `end_time`，单位为毫秒。相同 `sentence_id` 的修订覆盖前一版，若存在 `output.sentences` 则读取完整句子列表。缺失时间戳时不得用累计文字估算字幕。HTTP 或业务错误按失败处理。

上游按 `usage.input_tokens` 和 `usage.output_tokens` 计费。渠道定价须由管理员配置。部署支持该协议的剪辑后端后，方可在智能剪辑设置中选择已启用并定价的模型。导入协议包不会自动选择模型。

## 协议身份

- 插件 ID：`qianwenai-maas-asr`。
- Provider ID：`qianwenai-maas-asr`。
- 能力：`audio`。
- 默认 Base URL：`https://maas.qianwenaiapi.com`。
- 鉴权驱动：`bearer`。
- 创建：`POST /api/v1/services/aigc/multimodal-generation/generation`。
- 生命周期：同步响应。


## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | 千问 AI 平台 API Key |


## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 上游短音频识别模型 ID。 |
| `audios` | media[] | 是 | `input.messages[0].content[0].input_audio.data` | 单个音频 URL 或 Base64 Data URI，时长不超过 5 分钟。 |
| `providerOptions` | object | 否 | `parameters` | 音频格式、采样率、识别语言、方言、说话人分离和热词。 |


## 上游请求模板逐字段清单

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/api/v1/services/aigc/multimodal-generation/generation"` |
| `create.originPath` | `true` |
| `create.contentType` | `"application/json"` |
| `create.headers.X-DashScope-SSE` | `{"$if":{"condition":{"$eq":[{"$ref":"request.operation"},"transcribe-segments"]},"then":"enable","else":"disable"}}` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.input.messages[0].role` | `"user"` |
| `create.body.input.messages[0].content[0].type` | `"input_audio"` |
| `create.body.input.messages[0].content[0].input_audio.data` | `{"$ref":"request.audios.0.value"}` |
| `create.body.parameters.format` | `{"$ref":"bindings.format"}` |
| `create.body.parameters.sample_rate` | `{"$omitEmpty":{"$ref":"request.providerOptions.qianwenai-maas-asr.sample_rate"}}` |
| `create.body.parameters.language_hints` | `{"$omitEmpty":{"$ref":"request.providerOptions.qianwenai-maas-asr.language_hints"}}` |
| `create.body.parameters.speaker_diarization_enabled` | `{"$omitEmpty":{"$ref":"request.providerOptions.qianwenai-maas-asr.speaker_diarization_enabled"}}` |
| `create.body.parameters.keep_dialect` | `{"$omitEmpty":{"$ref":"request.providerOptions.qianwenai-maas-asr.keep_dialect"}}` |
| `create.body.parameters.vocabulary_id` | `{"$omitEmpty":{"$ref":"request.providerOptions.qianwenai-maas-asr.vocabulary_id"}}` |
| `create.body.parameters.vocabulary` | `{"$omitEmpty":{"$ref":"request.providerOptions.qianwenai-maas-asr.vocabulary"}}` |


## Provider 扩展键

- `providerOptions.qianwenai-maas-asr.keep_dialect`
- `providerOptions.qianwenai-maas-asr.language_hints`
- `providerOptions.qianwenai-maas-asr.sample_rate`
- `providerOptions.qianwenai-maas-asr.speaker_diarization_enabled`
- `providerOptions.qianwenai-maas-asr.vocabulary`
- `providerOptions.qianwenai-maas-asr.vocabulary_id`


## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.resultKind` | `"text"` |
| `response.status` | `"succeeded"` |
| `response.text` | `{"$coalesce":[{"$ref":"response.output.text"},{"$ref":"response.output.sentence.text"}]}` |
| `response.errorPaths[0]` | `"code"` |
| `response.errorPaths[1]` | `"error.code"` |
| `response.messagePaths[0]` | `"message"` |
| `response.messagePaths[1]` | `"error.message"` |
| `response.usage` | `{"$ref":"response.usage"}` |

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "qianwenai-maas-asr",
  "name": "千问 AI 平台 · Qwen Audio ASR",
  "version": "2.0.0",
  "author": "影策",
  "description": "qwen-audio-3.1-asr-flash 短音频转写。智能剪辑使用原生毫秒级分句时间戳。",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "千问 AI 平台 API Key",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "qianwenai-maas-asr",
        "label": "千问 AI 平台 · Qwen Audio ASR",
        "capabilities": [
          "audio"
        ],
        "scopes": [
          "admin.system-channel"
        ],
        "baseUrl": "https://maas.qianwenaiapi.com",
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "inputMedia": {
          "audio": {
            "transports": [
              "data-uri",
              "url"
            ],
            "mimeTypes": [
              "audio/wav",
              "audio/x-wav",
              "audio/mpeg",
              "audio/flac",
              "audio/x-flac",
              "audio/aac",
              "audio/ogg",
              "audio/mp4",
              "audio/opus",
              "audio/amr",
              "audio/webm"
            ],
            "maxCount": 1,
            "maxDurationSeconds": 300
          }
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "values": [
              "qwen-audio-3.1-asr-flash"
            ],
            "mapping": "model",
            "description": "上游短音频识别模型 ID。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": true,
            "mapping": "input.messages[0].content[0].input_audio.data",
            "description": "单个音频 URL 或 Base64 Data URI，时长不超过 5 分钟。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "parameters",
            "description": "音频格式、采样率、识别语言、方言、说话人分离和热词。"
          }
        ],
        "requestBindings": [
          {
            "name": "mime",
            "value": {
              "$lower": {
                "$coalesce": [
                  {
                    "$ref": "request.audios.0.mimeType"
                  },
                  {
                    "$dataMime": {
                      "$ref": "request.audios.0.value"
                    }
                  }
                ]
              }
            }
          },
          {
            "name": "format",
            "value": {
              "$switch": {
                "cases": [
                  {
                    "when": {
                      "$in": [
                        {
                          "$ref": "bindings.mime"
                        },
                        [
                          "audio/wav",
                          "audio/x-wav"
                        ]
                      ]
                    },
                    "then": "wav"
                  },
                  {
                    "when": {
                      "$in": [
                        {
                          "$ref": "bindings.mime"
                        },
                        [
                          "audio/mpeg"
                        ]
                      ]
                    },
                    "then": "mp3"
                  },
                  {
                    "when": {
                      "$in": [
                        {
                          "$ref": "bindings.mime"
                        },
                        [
                          "audio/flac",
                          "audio/x-flac"
                        ]
                      ]
                    },
                    "then": "flac"
                  },
                  {
                    "when": {
                      "$in": [
                        {
                          "$ref": "bindings.mime"
                        },
                        [
                          "audio/aac",
                          "audio/ogg",
                          "audio/mp4",
                          "audio/opus",
                          "audio/amr",
                          "audio/webm"
                        ]
                      ]
                    },
                    "then": {
                      "$at": [
                        {
                          "$split": [
                            {
                              "$ref": "bindings.mime"
                            },
                            "/"
                          ]
                        },
                        1
                      ]
                    }
                  }
                ],
                "default": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.audio_format"
                }
              }
            }
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.model"
                },
                "qwen-audio-3.1-asr-flash"
              ]
            },
            "message": "本协议仅支持 qwen-audio-3.1-asr-flash。"
          },
          {
            "assert": {
              "$and": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "request.audios"
                      }
                    },
                    1
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "request.audios.0.value"
                      }
                    },
                    0
                  ]
                },
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "request.images"
                      }
                    },
                    0
                  ]
                },
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "request.videos"
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "千问语音识别需要一段有效音频。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "bindings.format"
                },
                [
                  "wav",
                  "mp3",
                  "flac",
                  "aac",
                  "ogg",
                  "mp4",
                  "opus",
                  "amr",
                  "webm"
                ]
              ]
            },
            "message": "请提供受支持的音频格式。无 MIME 类型的音频地址需指定 audio_format。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.providerOptions.qianwenai-maas-asr.language_hints"
                  }
                },
                4
              ]
            },
            "message": "千问识别最多接收四个语种提示。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "request.providerOptions.qianwenai-maas-asr.speaker_diarization_enabled"
                    },
                    true
                  ]
                },
                {
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$len": {
                            "$ref": "request.providerOptions.qianwenai-maas-asr.language_hints"
                          }
                        },
                        0
                      ]
                    },
                    {
                      "$ne": [
                        {
                          "$ref": "request.providerOptions.qianwenai-maas-asr.keep_dialect"
                        },
                        true
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "开启说话人分离时不能同时指定语言或保留方言。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v1/services/aigc/multimodal-generation/generation",
          "originPath": true,
          "contentType": "application/json",
          "headers": {
            "X-DashScope-SSE": {
              "$if": {
                "condition": {
                  "$eq": [
                    {
                      "$ref": "request.operation"
                    },
                    "transcribe-segments"
                  ]
                },
                "then": "enable",
                "else": "disable"
              }
            }
          },
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "input": {
              "messages": [
                {
                  "role": "user",
                  "content": [
                    {
                      "type": "input_audio",
                      "input_audio": {
                        "data": {
                          "$ref": "request.audios.0.value"
                        }
                      }
                    }
                  ]
                }
              ]
            },
            "parameters": {
              "format": {
                "$ref": "bindings.format"
              },
              "sample_rate": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.sample_rate"
                }
              },
              "language_hints": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.language_hints"
                }
              },
              "speaker_diarization_enabled": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.speaker_diarization_enabled"
                }
              },
              "keep_dialect": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.keep_dialect"
                }
              },
              "vocabulary_id": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.vocabulary_id"
                }
              },
              "vocabulary": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.qianwenai-maas-asr.vocabulary"
                }
              }
            }
          }
        },
        "response": {
          "resultKind": "text",
          "status": "succeeded",
          "text": {
            "$coalesce": [
              {
                "$ref": "response.output.text"
              },
              {
                "$ref": "response.output.sentence.text"
              }
            ]
          },
          "errorPaths": [
            "code",
            "error.code"
          ],
          "messagePaths": [
            "message",
            "error.message"
          ],
          "usage": {
            "$ref": "response.usage"
          }
        },
        "kind": "processing"
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
