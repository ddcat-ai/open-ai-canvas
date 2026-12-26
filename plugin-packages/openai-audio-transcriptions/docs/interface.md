# OpenAI Audio Transcriptions 接口字段

## 协议身份

- 插件 ID：`openai-audio-transcriptions`。
- Provider ID：`openai-audio-transcriptions`。
- 能力：`audio`（语音转文字 STT 模型，由平台语音输入接口 `/api/audio/transcriptions` 自动调用，不进入前台 TTS 音频生成下拉列表）。
- 默认 Base URL：`https://api.openai.com`。
- 鉴权驱动：`bearer`。
- 创建：`POST /v1/audio/transcriptions`（`originPath: true`，`Content-Type: multipart/form-data`）。
- 生命周期：同步响应。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 响应与错误

- 插件从同步 JSON 响应中提取顶层 `text` 与 `usage` 字段，默认请求 `response_format=json`（也兼容 `verbose_json`）。
- 上游 HTTP 错误或 `error.code` / `error.type` / `error.message` 均保持失败语义，不包装为成功。

## 兼容边界

- 服务端语音输入接口会在容器存在 `ffmpeg` 时，自动将浏览器录制的 `.webm` / `.mp4` 等音频转码为单声道 16kHz `.ogg`（Opus）后再转发上游；若环境未安装 `ffmpeg`，则直接透传原始音频字节。
- 该插件未声明 `agent` 作用域，不作为对话 Agent 模型使用。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "openai-audio-transcriptions",
  "name": "OpenAI Audio Transcriptions",
  "version": "1.0.0",
  "author": "OpenAI / 影策",
  "description": "OpenAI Audio Transcriptions 独立语音转文字协议插件（POST /v1/audio/transcriptions），兼容 OpenAI Whisper 与标准 OpenAI 兼容网关。",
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
        "id": "openai-audio-transcriptions",
        "label": "OpenAI Audio Transcriptions（语音转文字）",
        "capabilities": [
          "audio"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation"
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
            "description": "语音转文字模型 ID（例如 whisper-1、gpt-4o-transcribe 或兼容网关提供的 STT 模型）。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "file",
            "description": "待转写的音频素材（优先取第 1 个音频；推荐单声道 .ogg/.opus，兼容 .mp3/.wav/.m4a/.webm/.flac/.aac）。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "file",
            "description": "未提供音频时自动回退取第 1 个视频素材（如 .mp4）作为上传文件。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "prompt",
            "description": "可选上下文或专有名词提示词，用于提升术语识别准确率；留空不发送。"
          },
          {
            "name": "language",
            "type": "string",
            "required": false,
            "mapping": "language",
            "description": "可选 ISO-639-1 语种代码（如 zh、en、ja）；省略时由模型自动检测。"
          },
          {
            "name": "response_format",
            "type": "string",
            "required": false,
            "mapping": "response_format",
            "description": "响应格式，默认 json（兼容 json 与 verbose_json）。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$gt": [
                {
                  "$len": {
                    "$trim": {
                      "$ref": "request.model"
                    }
                  }
                },
                0
              ]
            },
            "message": "请选择语音转文字模型"
          },
          {
            "assert": {
              "$or": [
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "request.audios"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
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
            "message": "请至少提供一个音频或视频素材"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/audio/transcriptions",
          "originPath": true,
          "contentType": "multipart/form-data",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "response_format": {
              "$coalesce": [
                {
                  "$ref": "request.providerOptions.openai-audio-transcriptions.response_format"
                },
                "json"
              ]
            },
            "language": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.openai-audio-transcriptions.language"
                  },
                  {
                    "$ref": "request.extra.audioLanguage"
                  }
                ]
              }
            },
            "prompt": {
              "$omitEmpty": {
                "$trim": {
                  "$ref": "request.prompt"
                }
              }
            }
          },
          "files": [
            {
              "name": "file",
              "source": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$ref": "request.audios"
                        }
                      },
                      0
                    ]
                  },
                  "then": {
                    "$first": {
                      "$ref": "request.audios"
                    }
                  },
                  "else": {
                    "$first": {
                      "$ref": "request.videos"
                    }
                  }
                }
              },
              "filename": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$ref": "request.audios"
                        }
                      },
                      0
                    ]
                  },
                  "then": {
                    "$coalesce": [
                      {
                        "$ref": "request.audios.0.name"
                      },
                      {
                        "$switch": {
                          "cases": [
                            {
                              "when": {
                                "$in": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  [
                                    "audio/mpeg",
                                    "audio/mp3"
                                  ]
                                ]
                              },
                              "then": "audio.mp3"
                            },
                            {
                              "when": {
                                "$in": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  [
                                    "audio/wav",
                                    "audio/x-wav",
                                    "audio/wave"
                                  ]
                                ]
                              },
                              "then": "audio.wav"
                            },
                            {
                              "when": {
                                "$in": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  [
                                    "audio/mp4",
                                    "audio/m4a",
                                    "audio/x-m4a"
                                  ]
                                ]
                              },
                              "then": "audio.m4a"
                            },
                            {
                              "when": {
                                "$eq": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  "audio/webm"
                                ]
                              },
                              "then": "audio.webm"
                            },
                            {
                              "when": {
                                "$in": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  [
                                    "audio/flac",
                                    "audio/x-flac"
                                  ]
                                ]
                              },
                              "then": "audio.flac"
                            },
                            {
                              "when": {
                                "$eq": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  "audio/aac"
                                ]
                              },
                              "then": "audio.aac"
                            },
                            {
                              "when": {
                                "$eq": [
                                  {
                                    "$lower": {
                                      "$ref": "request.audios.0.mimeType"
                                    }
                                  },
                                  "audio/opus"
                                ]
                              },
                              "then": "audio.opus"
                            }
                          ],
                          "default": "audio.ogg"
                        }
                      }
                    ]
                  },
                  "else": {
                    "$coalesce": [
                      {
                        "$ref": "request.videos.0.name"
                      },
                      "video.mp4"
                    ]
                  }
                }
              },
              "mimeType": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$ref": "request.audios"
                        }
                      },
                      0
                    ]
                  },
                  "then": {
                    "$ref": "request.audios.0.mimeType"
                  },
                  "else": {
                    "$ref": "request.videos.0.mimeType"
                  }
                }
              }
            }
          ]
        },
        "response": {
          "status": "succeeded",
          "textPaths": [
            "text"
          ],
          "usage": {
            "$ref": "response.usage"
          },
          "errorPaths": [
            "error.code",
            "error.type"
          ],
          "messagePaths": [
            "error.message",
            "message"
          ]
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
