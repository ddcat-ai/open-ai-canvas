# MILI 接口字段

## 协议身份

- 插件 ID：`video-order-v1`。
- Provider ID：`video-order-v1`。
- 能力：`video`。
- 默认 Base URL：`由渠道配置`。
- 鉴权驱动：`bearer`。
- 创建：`POST /v1/videos`。
- 查回执：`GET /v1/video-receipts`。
- 查询：`GET /v1/videos/{{taskId}}`。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 渠道模型中配置的上游型号，保留大小写。 |
| `prompt` | string | 是 | `prompt` | 视频提示词，最多 10,000 个字符。 |
| `duration` | integer | 否 | `seconds` | 4–15 整秒，默认 5 秒。 |
| `aspectRatio` | string | 否 | `ratio` | 16:9、9:16、4:3、3:4、1:1，默认 16:9。 |
| `resolution` | string | 否 | `resolution` | 480p 或 720p，默认 480p。 |
| `images` | media[] | 否 | `images` | 最多 9 张普通参考图，使用免登录的公网 HTTP(S) 文件直链。 |
| `videos` | media[] | 否 | `videos` | 最多 3 段参考视频，使用免登录的公网 HTTP(S) 文件直链。 |
| `audios` | media[] | 否 | `audios` | 最多 3 段参考音频，使用免登录的公网 HTTP(S) 文件直链。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/v1/videos"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.prompt` | `{"$ref":"request.prompt"}` |
| `create.body.seconds` | `{"$ref":"bindings.seconds"}` |
| `create.body.ratio` | `{"$ref":"bindings.ratio"}` |
| `create.body.resolution` | `{"$ref":"bindings.resolution"}` |
| `create.body.images` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.images"}},"as":"item","in":{"$ref":"item.url"}}}}` |
| `create.body.videos` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.videos"}},"as":"item","in":{"$ref":"item.url"}}}}` |
| `create.body.audios` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.audios"}},"as":"item","in":{"$ref":"item.url"}}}}` |
| `create.headers.Idempotency-Key` | `{"$ref":"request.extra.idempotencyKey"}` |
| `receipt.method` | `"GET"` |
| `receipt.path` | `"/v1/video-receipts"` |
| `receipt.headers.Idempotency-Key` | `{"$ref":"request.extra.idempotencyKey"}` |
| `receipt.taskId` | `{"$ref":"response.id"}` |
| `receipt.state` | `{"$if":{"condition":{"$in":[{"$ref":"response.receipt_state"},["admitted","done"]]},"then":"accepted","else":{"$ref":"response.receipt_state"}}}` |
| `receipt.pendingConflictCode` | `"idempotency_in_progress"` |
| `receipt.retryAfterNotFound` | `true` |
| `poll.method` | `"GET"` |
| `poll.path` | `"/v1/videos/{{taskId}}"` |
| `result.method` | `"GET"` |
| `result.path` | `"/v1/videos/{{taskId}}/content"` |
| `result.headers.Accept` | `"video/mp4"` |

## Provider 扩展键

- 无额外扩展键。

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.taskId` | `{"$ref":"response.id"}` |
| `response.status` | `{"$ref":"response.status"}` |
| `response.message` | `{"$ref":"response.error.message"}` |
| `response.errorPaths[0]` | `"error.message"` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

素材按类型和顺序进入对应数组，每个文件只提交一次。提示词可以用 `@图片1`、`@视频1`、`@音频1` 引用每类第一个素材。单独的音频也可作为参考。素材直链支持 HTTP 或 HTTPS，须允许从公网免登录读取。请在渠道中按规格配置每条视频的报价。

首次提交前保存该订单唯一的 `Idempotency-Key`。未收到任务编号时，用原 API Key 和订单键查询 `GET /v1/video-receipts`。`receipt_state` 为 `admitted` 或 `done` 时，取 `id` 继续查原任务。`processing` 时继续查询同一回执，`rejected` 表示订单未受理。回执首次返回 `404` 时稍后再查一次，仍未找到时，使用原键和完全相同的请求参数重新提交。

取得 `id` 后，用同一 API Key 查询原任务。`queued`、`in_progress` 表示仍在处理，轮询超时后可继续查询。`failed` 时查看 `error.message` 并保留任务编号。`completed` 后从原 `/content` 入口下载。遇到 `503` 或上游仍在保存成片时，遵守 `Retry-After` 再访问原下载入口。签名地址过期时也从此入口重新获取。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "video-order-v1",
  "name": "MILI",
  "version": "1.0.1",
  "author": "社区 / 影策",
  "description": "按订单提交视频生成请求，查询回执、跟踪任务并下载成片。",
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
        "id": "video-order-v1",
        "label": "MILI",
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
        "requiresPublicMediaUrls": true,
        "idempotentCreate": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "images",
          "token": "@图片{n}",
          "dramaTailFrame": "reference-image"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "渠道模型中配置的上游型号，保留大小写。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频提示词，最多 10,000 个字符。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "seconds",
            "description": "4–15 整秒，默认 5 秒。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "16:9、9:16、4:3、3:4、1:1，默认 16:9。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "480p 或 720p，默认 480p。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "images",
            "description": "最多 9 张普通参考图，使用免登录的公网 HTTP(S) 文件直链。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "videos",
            "description": "最多 3 段参考视频，使用免登录的公网 HTTP(S) 文件直链。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "audios",
            "description": "最多 3 段参考音频，使用免登录的公网 HTTP(S) 文件直链。"
          }
        ],
        "requestBindings": [
          {
            "name": "media",
            "value": {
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
          },
          {
            "name": "seconds",
            "value": {
              "$coalesce": [
                {
                  "$ref": "request.output.duration"
                },
                5
              ]
            }
          },
          {
            "name": "ratio",
            "value": {
              "$coalesce": [
                {
                  "$ref": "request.output.aspectRatio"
                },
                "16:9"
              ]
            }
          },
          {
            "name": "resolution",
            "value": {
              "$coalesce": [
                {
                  "$ref": "request.output.resolution"
                },
                "480p"
              ]
            }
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
              "$and": [
                {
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
                {
                  "$lte": [
                    {
                      "$len": {
                        "$ref": "request.prompt"
                      }
                    },
                    10000
                  ]
                }
              ]
            },
            "message": "视频提示词须为 1–10000 个字符"
          },
          {
            "assert": {
              "$gt": [
                {
                  "$len": {
                    "$trim": {
                      "$ref": "request.extra.idempotencyKey"
                    }
                  }
                },
                0
              ]
            },
            "message": "缺少已保存的订单幂等键"
          },
          {
            "assert": {
              "$and": [
                {
                  "$gte": [
                    {
                      "$ref": "bindings.seconds"
                    },
                    4
                  ]
                },
                {
                  "$lte": [
                    {
                      "$ref": "bindings.seconds"
                    },
                    15
                  ]
                }
              ]
            },
            "message": "视频时长须为 4–15 整秒"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "bindings.ratio"
                },
                [
                  "16:9",
                  "9:16",
                  "4:3",
                  "3:4",
                  "1:1"
                ]
              ]
            },
            "message": "画幅须为 16:9、9:16、4:3、3:4 或 1:1"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "bindings.resolution"
                },
                [
                  "480p",
                  "720p"
                ]
              ]
            },
            "message": "分辨率须为 480p 或 720p"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "request.operation"
                },
                [
                  "",
                  "text_to_video",
                  "reference_to_video",
                  "audio_to_video"
                ]
              ]
            },
            "message": "请选择文生视频或普通素材参考模式，首尾帧模式不可用"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                },
                9
              ]
            },
            "message": "最多可添加 9 张参考图"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.videos"
                  }
                },
                3
              ]
            },
            "message": "最多可添加 3 段参考视频"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.audios"
                  }
                },
                3
              ]
            },
            "message": "最多可添加 3 段参考音频"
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
            "message": "请使用普通参考图，移除首帧、尾帧等专用角色"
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
            "message": "请使用普通参考视频"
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
            "message": "请使用普通参考音频"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "bindings.media"
                      },
                      "as": "item",
                      "where": {
                        "$publicMediaUrl": {
                          "$ref": "item.url"
                        }
                      }
                    }
                  }
                },
                {
                  "$len": {
                    "$ref": "bindings.media"
                  }
                }
              ]
            },
            "message": "参考素材须使用免登录的公网 HTTP(S) 文件直链"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "bindings.media"
                      },
                      "as": "item",
                      "where": {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "bindings.media"
                                },
                                "as": "other",
                                "where": {
                                  "$eq": [
                                    {
                                      "$ref": "other.url"
                                    },
                                    {
                                      "$ref": "item.url"
                                    }
                                  ]
                                }
                              }
                            }
                          },
                          1
                        ]
                      }
                    }
                  }
                },
                {
                  "$len": {
                    "$ref": "bindings.media"
                  }
                }
              ]
            },
            "message": "同一素材只可提交一次，请移除重复的参考直链"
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
            "seconds": {
              "$ref": "bindings.seconds"
            },
            "ratio": {
              "$ref": "bindings.ratio"
            },
            "resolution": {
              "$ref": "bindings.resolution"
            },
            "images": {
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
            "videos": {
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
            "audios": {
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
          },
          "headers": {
            "Idempotency-Key": {
              "$ref": "request.extra.idempotencyKey"
            }
          }
        },
        "receipt": {
          "method": "GET",
          "path": "/v1/video-receipts",
          "headers": {
            "Idempotency-Key": {
              "$ref": "request.extra.idempotencyKey"
            }
          },
          "taskId": {
            "$ref": "response.id"
          },
          "state": {
            "$if": {
              "condition": {
                "$in": [
                  {
                    "$ref": "response.receipt_state"
                  },
                  [
                    "admitted",
                    "done"
                  ]
                ]
              },
              "then": "accepted",
              "else": {
                "$ref": "response.receipt_state"
              }
            }
          },
          "pendingConflictCode": "idempotency_in_progress",
          "retryAfterNotFound": true
        },
        "poll": {
          "method": "GET",
          "path": "/v1/videos/{{taskId}}"
        },
        "result": {
          "method": "GET",
          "path": "/v1/videos/{{taskId}}/content",
          "headers": {
            "Accept": "video/mp4"
          }
        },
        "response": {
          "taskId": {
            "$ref": "response.id"
          },
          "status": {
            "$ref": "response.status"
          },
          "message": {
            "$ref": "response.error.message"
          },
          "errorPaths": [
            "error.message"
          ]
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
