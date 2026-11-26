# 漫创 Seedance 接口字段

## 协议身份

- 插件 ID：`manchuang-seedance`。
- Provider ID：`manchuang-seedance`。
- 能力：`video`。
- 默认 Base URL：`https://api.manchuangai.com`。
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
| `model` | string | 是 | `model` | 渠道中手填的上游模型 ID，按原值发送。 |
| `prompt` | string | 是 | `prompt` | 视频提示词。 |
| `aspectRatio` | string | 否 | `metadata.ratio` | 本次生成的画幅。 |
| `duration` | integer | 否 | `metadata.duration` | 本次生成的时长（秒）。 |
| `resolution` | string | 否 | `metadata.resolution` | 本次生成的分辨率。 |
| `images` | media[] | 否 | `metadata.referenceImages` | 参考图片直链，按顺序编号。 |
| `videos` | media[] | 否 | `metadata.referenceVideos` | 参考视频直链，按顺序发送。 |
| `audios` | media[] | 否 | `metadata.referenceAudios` | 参考音频直链，按顺序发送。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/v1/videos"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.prompt` | `{"$ref":"request.prompt"}` |
| `create.body.metadata.duration` | `{"$omitEmpty":{"$ref":"request.output.duration"}}` |
| `create.body.metadata.ratio` | `{"$omitEmpty":{"$ref":"request.output.aspectRatio"}}` |
| `create.body.metadata.resolution` | `{"$omitEmpty":{"$ref":"request.output.resolution"}}` |
| `create.body.metadata.referenceImages` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.images"}},"as":"item","in":{"$ref":"item.url"}}}}` |
| `create.body.metadata.referenceVideos` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.videos"}},"as":"item","in":{"$ref":"item.url"}}}}` |
| `create.body.metadata.referenceAudios` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.audios"}},"as":"item","in":{"$ref":"item.url"}}}}` |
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
| `response.message` | `{"$ref":"response.error.message"}` |
| `response.videos` | `{"$ref":"response.metadata.url"}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.errorPaths[1]` | `"error.message"` |
| `response.resultEphemeral` | `true` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

时长、画幅和分辨率取自本次生成请求，缺省字段交给上游处理。参考素材按顺序发为公网 HTTPS 文件直链。短剧续接把上一段尾帧作为一张参考图。宿主使用创建回执中的任务号每 5 秒查询一次，取得结果后保存视频。[漫创模型接口文档](https://api.manchuangai.com/docs/)

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "manchuang-seedance",
  "name": "漫创 Seedance",
  "version": "1.1.0",
  "author": "漫创 AI / 影策",
  "description": "通过漫创视频接口生成视频。模型 ID 和输出规格由渠道管理员配置。",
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
        "id": "manchuang-seedance",
        "label": "漫创 Seedance",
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
        "baseUrl": "https://api.manchuangai.com",
        "requiresPublicMediaUrls": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "metadata-reference-images",
          "token": "参考图{n}",
          "dramaTailFrame": "reference-image"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "渠道中手填的上游模型 ID，按原值发送。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频提示词。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "metadata.ratio",
            "description": "本次生成的画幅。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "metadata.duration",
            "description": "本次生成的时长（秒）。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "metadata.resolution",
            "description": "本次生成的分辨率。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "metadata.referenceImages",
            "description": "参考图片直链，按顺序编号。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "metadata.referenceVideos",
            "description": "参考视频直链，按顺序发送。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "metadata.referenceAudios",
            "description": "参考音频直链，按顺序发送。"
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
            "message": "请填写上游模型 ID"
          },
          {
            "assert": {
              "$gt": [
                {
                  "$len": {
                    "$trim": {
                      "$ref": "request.prompt"
                    }
                  }
                },
                0
              ]
            },
            "message": "请填写漫创 Seedance 视频提示词"
          },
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
                            "",
                            "reference_image"
                          ]
                        ]
                      }
                    }
                  }
                },
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                }
              ]
            },
            "message": "漫创参考图字段只接受普通参考图，无法指定首帧或尾帧"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.videos"
                      },
                      "as": "item",
                      "where": {
                        "$in": [
                          {
                            "$ref": "item.role"
                          },
                          [
                            "",
                            "reference_video"
                          ]
                        ]
                      }
                    }
                  }
                },
                {
                  "$len": {
                    "$ref": "request.videos"
                  }
                }
              ]
            },
            "message": "请使用参考视频角色"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.audios"
                      },
                      "as": "item",
                      "where": {
                        "$in": [
                          {
                            "$ref": "item.role"
                          },
                          [
                            "",
                            "reference_audio",
                            "reference_voice"
                          ]
                        ]
                      }
                    }
                  }
                },
                {
                  "$len": {
                    "$ref": "request.audios"
                  }
                }
              ]
            },
            "message": "请使用参考音频角色"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$concatArrays": [
                          {
                            "$ref": "request.images"
                          },
                          {
                            "$ref": "request.videos"
                          },
                          {
                            "$ref": "request.audios"
                          }
                        ]
                      },
                      "as": "item",
                      "where": {
                        "$publicHttpsUrl": {
                          "$ref": "item.url"
                        }
                      }
                    }
                  }
                },
                {
                  "$len": {
                    "$concatArrays": [
                      {
                        "$ref": "request.images"
                      },
                      {
                        "$ref": "request.videos"
                      },
                      {
                        "$ref": "request.audios"
                      }
                    ]
                  }
                }
              ]
            },
            "message": "漫创参考素材须使用公网 HTTPS 文件直链"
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
            "prompt": {
              "$ref": "request.prompt"
            },
            "metadata": {
              "duration": {
                "$omitEmpty": {
                  "$ref": "request.output.duration"
                }
              },
              "ratio": {
                "$omitEmpty": {
                  "$ref": "request.output.aspectRatio"
                }
              },
              "resolution": {
                "$omitEmpty": {
                  "$ref": "request.output.resolution"
                }
              },
              "referenceImages": {
                "$omitEmpty": {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "item",
                    "in": {
                      "$ref": "item.url"
                    }
                  }
                }
              },
              "referenceVideos": {
                "$omitEmpty": {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.videos"
                      }
                    },
                    "as": "item",
                    "in": {
                      "$ref": "item.url"
                    }
                  }
                }
              },
              "referenceAudios": {
                "$omitEmpty": {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.audios"
                      }
                    },
                    "as": "item",
                    "in": {
                      "$ref": "item.url"
                    }
                  }
                }
              }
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
            "$ref": "response.error.message"
          },
          "videos": {
            "$ref": "response.metadata.url"
          },
          "errorPaths": [
            "error.code",
            "error.message"
          ],
          "resultEphemeral": true
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
