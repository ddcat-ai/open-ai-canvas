# 闹闹API 接口字段

## 协议身份

- 插件 ID：`naonao`。
- Provider ID：`naonao`。
- 能力：`video`。
- 默认 Base URL：`由渠道配置`。
- 鉴权驱动：`bearer`。
- 创建：`POST /v1/videos`。
- 查询：`GET /v1/videos/{{taskId}}`。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 模型广场列出的上游模型 ID。 |
| `prompt` | string | 是 | `content[].text` | 视频提示词。可用 [@图1] 和 [@音频1] 点名对应类型中的第一个素材。 |
| `images` | media[] | 否 | `content[].image_url` | 参考图片，按顺序提交，最多 10 张。 |
| `videos` | media[] | 否 | `content[].video_url` | 参考视频，按顺序提交，最多 5 段。 |
| `audios` | media[] | 否 | `content[].audio_url` | 参考音频，按顺序提交，最多 5 条。 |
| `duration` | integer | 否 | `seconds` | 成片时长（秒）。 |
| `aspectRatio` | string | 否 | `ratio` | 成片画幅。 |
| `resolution` | string | 否 | `resolution` | 成片分辨率。 |
| `generateAudio` | boolean | 否 | `generate_audio` | 控制成片是否出声。 |
| `watermark` | boolean | 否 | `watermark` | 控制成片水印，按上游模型支持情况生效。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/v1/videos"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.content` | `{"$concatArrays":[[{"type":"text","text":{"$ref":"request.prompt"}}],{"$map":{"from":{"$sortByOrder":{"$ref":"request.images"}},"as":"item","in":{"type":"image_url","image_url":{"url":{"$ref":"item.value"}},"role":"reference_image"}}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.videos"}},"as":"item","in":{"type":"video_url","video_url":{"url":{"$ref":"item.value"}}}}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.audios"}},"as":"item","in":{"type":"audio_url","audio_url":{"url":{"$ref":"item.value"}}}}}]}` |
| `create.body.ratio` | `{"$omitEmpty":{"$ref":"request.output.aspectRatio"}}` |
| `create.body.seconds` | `{"$if":{"condition":{"$gt":[{"$ref":"request.output.duration"},0]},"then":{"$ref":"request.output.duration"},"else":null}}` |
| `create.body.resolution` | `{"$omitEmpty":{"$ref":"request.output.resolution"}}` |
| `create.body.generate_audio` | `{"$coalesce":[{"$ref":"request.output.generateAudio"},false]}` |
| `create.body.watermark` | `{"$coalesce":[{"$ref":"request.output.watermark"},false]}` |
| `poll.method` | `"GET"` |
| `poll.path` | `"/v1/videos/{{taskId}}"` |
| `poll.intervalSeconds` | `5` |

## Provider 扩展键

- 无额外扩展键。

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.taskId` | `{"$coalesce":[{"$ref":"response.id"},{"$ref":"response.task_id"},{"$ref":"taskId"}]}` |
| `response.status` | `{"$ref":"response.status"}` |
| `response.message` | `{"$coalesce":[{"$ref":"response.error.message"},{"$ref":"response.message"}]}` |
| `response.videos` | `{"$coalesce":[{"$ref":"response.url"},{"$ref":"response.video_url"}]}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.resultEphemeral` | `true` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

上游模型 ID 按渠道配置原样发送。按账号开放的规格设置生成参数和报价，在「输入素材」配置各类型的上限。每份素材最大 32 MB，可选公网 URL 或 Data URI。素材编号分别按类型计算。普通参考图以 `image_url` 块提交。轮询完成后用响应的 `url` 或 `video_url` 保存作品。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "naonao",
  "name": "闹闹API",
  "version": "1.0.0",
  "author": "闹闹API / 影策",
  "description": "通过豆包格式视频接口提交参考图片、音频和视频，轮询并保存成片。",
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
        "id": "naonao",
        "label": "闹闹API",
        "capabilities": [
          "video"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "content",
          "token": "[@图{n}]",
          "dramaTailFrame": "reference-image"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "模型广场列出的上游模型 ID。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "content[].text",
            "description": "视频提示词。可用 [@图1] 和 [@音频1] 点名对应类型中的第一个素材。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "content[].image_url",
            "description": "参考图片，按顺序提交，最多 10 张。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "content[].video_url",
            "description": "参考视频，按顺序提交，最多 5 段。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "content[].audio_url",
            "description": "参考音频，按顺序提交，最多 5 条。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "seconds",
            "description": "成片时长（秒）。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "成片画幅。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "成片分辨率。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "generate_audio",
            "description": "控制成片是否出声。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "watermark",
            "description": "控制成片水印，按上游模型支持情况生效。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.images"
                      },
                      "as": "item",
                      "where": {
                        "$in": [
                          {
                            "$ref": "item.role"
                          },
                          [
                            "first_frame",
                            "last_frame"
                          ]
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "请使用全能参考模式添加图片。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                },
                10
              ]
            },
            "message": "参考图最多 10 张。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.audios"
                  }
                },
                5
              ]
            },
            "message": "参考音频最多 5 条。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.videos"
                  }
                },
                5
              ]
            },
            "message": "参考视频最多 5 段。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/videos",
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
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "item",
                    "in": {
                      "type": "image_url",
                      "image_url": {
                        "url": {
                          "$ref": "item.value"
                        }
                      },
                      "role": "reference_image"
                    }
                  }
                },
                {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.videos"
                      }
                    },
                    "as": "item",
                    "in": {
                      "type": "video_url",
                      "video_url": {
                        "url": {
                          "$ref": "item.value"
                        }
                      }
                    }
                  }
                },
                {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.audios"
                      }
                    },
                    "as": "item",
                    "in": {
                      "type": "audio_url",
                      "audio_url": {
                        "url": {
                          "$ref": "item.value"
                        }
                      }
                    }
                  }
                }
              ]
            },
            "ratio": {
              "$omitEmpty": {
                "$ref": "request.output.aspectRatio"
              }
            },
            "seconds": {
              "$if": {
                "condition": {
                  "$gt": [
                    {
                      "$ref": "request.output.duration"
                    },
                    0
                  ]
                },
                "then": {
                  "$ref": "request.output.duration"
                },
                "else": null
              }
            },
            "resolution": {
              "$omitEmpty": {
                "$ref": "request.output.resolution"
              }
            },
            "generate_audio": {
              "$coalesce": [
                {
                  "$ref": "request.output.generateAudio"
                },
                false
              ]
            },
            "watermark": {
              "$coalesce": [
                {
                  "$ref": "request.output.watermark"
                },
                false
              ]
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/videos/{{taskId}}",
          "intervalSeconds": 5
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.id"
              },
              {
                "$ref": "response.task_id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$ref": "response.status"
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.message"
              }
            ]
          },
          "videos": {
            "$coalesce": [
              {
                "$ref": "response.url"
              },
              {
                "$ref": "response.video_url"
              }
            ]
          },
          "errorPaths": [
            "error.code"
          ],
          "resultEphemeral": true
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
