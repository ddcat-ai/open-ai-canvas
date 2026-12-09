# 火山方舟音频生成 接口字段

## 协议身份

- 插件 ID：`volcengine-ark-audio`。
- Provider ID：`volcengine-ark-audio`。
- 能力：`audio`。
- 默认 Base URL：`https://ark.cn-beijing.volces.com`。
- 鉴权驱动：`bearer`。
- 创建：`POST /api/v3/contents/generations`。
- 生命周期：同步响应。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 音频模型 ID。 |
| `prompt` | string | 是 | `input` | 待合成文本。 |
| `providerOptions` | object | 否 | `provider-specific fields` | 插件命名空间内的厂商扩展字段。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/api/v3/contents/generations"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.content` | `{"$concatArrays":[[{"type":"text","text":{"$ref":"request.prompt"}}],{"$map":{"from":{"$ref":"request.audios"},"as":"media","in":{"type":"audio_url","audio_url":{"url":{"$ref":"media.value"}},"role":"reference_audio"}}}]}` |
| `create.body.output_format` | `{"$if":{"condition":{"$eq":[{"$ref":"request.extra.audioFormat"},"mp3"]},"then":"mp3","else":{"$if":{"condition":{"$eq":[{"$ref":"request.extra.audioFormat"},"pcm"]},"then":"pcm","else":{"$if":{"condition":{"$or":[{"$eq":[{"$ref":"request.extra.audioFormat"},"opus"]},{"$eq":[{"$ref":"request.extra.audioFormat"},"ogg_opus"]}]},"then":"ogg_opus","else":"wav"}}}}}}` |
| `create.body.audio_config` | `{"$omitEmpty":{"speech_rate":{"$if":{"condition":{"$and":[{"$ref":"request.extra.audioSpeed"},{"$ne":[{"$toFloat":{"$ref":"request.extra.audioSpeed"}},0]}]},"then":{"$add":[{"$multiply":[{"$toFloat":{"$ref":"request.extra.audioSpeed"}},100]},-100]},"else":null}}}}` |

## Provider 扩展键

- 无额外扩展键。

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.errorPaths[0]` | `"error.code"` |
| `response.messagePaths[0]` | `"error.message"` |
| `response.status` | `"succeeded"` |
| `response.resultKind` | `"audio"` |
| `response.resultEphemeral` | `true` |
| `response.audios` | `{"$coalesce":[{"$ref":"response.content.audios.0.url"}]}` |
| `response.usage` | `{"$ref":"response.usage"}` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

同步 POST /api/v3/contents/generations。content 第一项为 text；连接参考音频时追加 audio_url 内容块并标记 role=reference_audio，URL 和 data URL 都放在 audio_url.url。输出从 content.audios[0].url 读取，链接 24 小时有效；usage.final_duration_ms 只用于排查，不替代宿主实测时长。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "volcengine-ark-audio",
  "name": "火山方舟音频生成",
  "version": "1.0.0",
  "author": "Volcengine / 影策",
  "description": "火山方舟 Seed-Audio 1.5 同步音频生成接口，使用 Ark API Key。",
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
        "id": "volcengine-ark-audio",
        "label": "火山方舟音频生成",
        "capabilities": [
          "audio"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "baseUrl": "https://ark.cn-beijing.volces.com",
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
            "description": "音频模型 ID。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "input",
            "description": "待合成文本。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "provider-specific fields",
            "description": "插件命名空间内的厂商扩展字段。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v3/contents/generations",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "content": {
              "$concatArrays": [
                [
                  {
                    "type": "text",
                    "text": {
                      "$ref": "request.prompt"
                    }
                  }
                ],
                {
                  "$map": {
                    "from": {
                      "$ref": "request.audios"
                    },
                    "as": "media",
                    "in": {
                      "type": "audio_url",
                      "audio_url": {
                        "url": {
                          "$ref": "media.value"
                        }
                      },
                      "role": "reference_audio"
                    }
                  }
                }
              ]
            },
            "output_format": {
              "$if": {
                "condition": {
                  "$eq": [
                    {
                      "$ref": "request.extra.audioFormat"
                    },
                    "mp3"
                  ]
                },
                "then": "mp3",
                "else": {
                  "$if": {
                    "condition": {
                      "$eq": [
                        {
                          "$ref": "request.extra.audioFormat"
                        },
                        "pcm"
                      ]
                    },
                    "then": "pcm",
                    "else": {
                      "$if": {
                        "condition": {
                          "$or": [
                            {
                              "$eq": [
                                {
                                  "$ref": "request.extra.audioFormat"
                                },
                                "opus"
                              ]
                            },
                            {
                              "$eq": [
                                {
                                  "$ref": "request.extra.audioFormat"
                                },
                                "ogg_opus"
                              ]
                            }
                          ]
                        },
                        "then": "ogg_opus",
                        "else": "wav"
                      }
                    }
                  }
                }
              }
            },
            "audio_config": {
              "$omitEmpty": {
                "speech_rate": {
                  "$if": {
                    "condition": {
                      "$and": [
                        {
                          "$ref": "request.extra.audioSpeed"
                        },
                        {
                          "$ne": [
                            {
                              "$toFloat": {
                                "$ref": "request.extra.audioSpeed"
                              }
                            },
                            0
                          ]
                        }
                      ]
                    },
                    "then": {
                      "$add": [
                        {
                          "$multiply": [
                            {
                              "$toFloat": {
                                "$ref": "request.extra.audioSpeed"
                              }
                            },
                            100
                          ]
                        },
                        -100
                      ]
                    },
                    "else": null
                  }
                }
              }
            }
          }
        },
        "response": {
          "errorPaths": [
            "error.code"
          ],
          "messagePaths": [
            "error.message"
          ],
          "status": "succeeded",
          "resultKind": "audio",
          "resultEphemeral": true,
          "audios": {
            "$coalesce": [
              {
                "$ref": "response.content.audios.0.url"
              }
            ]
          },
          "usage": {
            "$ref": "response.usage"
          }
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
