# 喵呜 API 接口字段

本插件包（`miaowu`）为纯声明式 `.yingce-plugin` 插件，不依赖宿主内置适配器，提供两个独立 Provider：`miaowu-images`（异步图片）与 `miaowu-videos`（异步视频）。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | 喵呜 API Key，运行时通过 `Authorization: Bearer <apiKey>` 注入请求头，不写入 URL 或日志。 |

---

## 1. 喵呜图片（`miaowu-images`）

### 协议身份

- 插件 ID：`miaowu`
- Provider ID：`miaowu-images`
- 能力：`image`
- 默认 Base URL：`https://api.miaowuai.store`
- 鉴权驱动：`bearer`（`apiKey`）
- 创建：`POST /v1/images`（`application/json`）
- 轮询：`GET /v1/images/{{taskId}}`
- 兜底结果下载：`GET /v1/images/{{taskId}}/content`
- 公网素材要求：`requiresPublicMediaUrls: true`

### 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 喵呜图片模型 ID（如 `GPT Image 2.6 Flare`、`nano-banana-3`、`midjourney-mj-v8.2`、`seedream_5.5`）。 |
| `prompt` | string | 是 | `prompt` | 图片生成或编辑提示词，去空白后不能为空。 |
| `aspectRatio` | string | 否 | `ratio` | 输出画面比例（如 `16:9`、`9:16`、`1:1`、`4:3`、`3:4`、`21:9`）；为空时省略。 |
| `resolution` | string | 否 | `resolution` | 输出分辨率档位（如 `1080p`、`2K`）；为空时省略。 |
| `images` | media[] | 否 | `image_urls` | 公网 HTTPS 参考图 URL 数组，按 `order` 排序；拒绝 `mask` 角色，协议上限 15 张（单模型上限以渠道模型配置为准）。 |

### 响应与错误映射

- 任务 ID：依次读取 `response.id`、`response.task_id`、`response.data.id` 或当前 `taskId`。
- 状态：依次读取 `response.status`、`response.state`、`response.data.status`，缺省视为 `pending`。
- 图片结果：提取 `response.url` / `response.image_url` / `response.output.url`，并标记 `resultEphemeral: true` 触发宿主立即转存；若完成态未返回 URL，则回退请求 `GET /v1/images/{{taskId}}/content` 拉取。
- 错误信息：提取 `response.error.message` / `response.error` / `response.message` / `response.fail_reason`，并将 `error.code`、`error.message` 标为错误路径，保持失败语义。

---

## 2. 喵呜视频（`miaowu-videos`）

### 协议身份

- 插件 ID：`miaowu`
- Provider ID：`miaowu-videos`
- 能力：`video`
- 默认 Base URL：`https://api.miaowuai.store`
- 鉴权驱动：`bearer`（`apiKey`）
- 创建：`POST /v1/videos`（`application/json`）
- 轮询：`GET /v1/videos/{{taskId}}`
- 兜底结果下载：`GET /v1/videos/{{taskId}}/content`
- 公网素材要求：`requiresPublicMediaUrls: true`
- 参考图引用布局：`videoReferences: { "layout": "images", "token": "参考图{n}" }`

### 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 喵呜视频模型 ID（如 `seedance-2.6-deal`、`seedance-2.6-flash-deal`、`seedance-2.5-slow`、`seedance-2.0-mini`、`happywan-gz`）。 |
| `prompt` | string | 是 | `prompt` | 视频生成提示词，去空白后不能为空。 |
| `duration` | integer | 否 | `seconds` | 视频时长秒数，缺省时省略；协议通用校验范围为 2–45 秒，单模型范围需在渠道模型能力配置中限制。 |
| `aspectRatio` | string | 否 | `ratio` | 输出画面比例（如 `16:9`、`9:16`、`1:1`、`4:3`、`3:4`、`21:9`）；为空时省略。 |
| `resolution` | string | 否 | `resolution` | 输出分辨率档位（如 `480p`、`720p`、`1080p`、`4K`）；为空时省略。 |
| `images` | media[] | 否 | `image_urls` | 公网 HTTPS 参考图 URL 数组，按 `order` 排序；拒绝 `mask` 角色，协议上限 50 张。 |
| `videos` | media[] | 否 | `video_urls` | 公网 HTTPS 参考视频 URL 数组，按 `order` 排序，协议上限 10 段。 |
| `audios` | media[] | 否 | `audio_urls` | 公网 HTTPS 参考音频 URL 数组，按 `order` 排序，协议上限 10 段。 |

### 响应与错误映射

- 任务 ID：依次读取 `response.id`、`response.task_id`、`response.data.id` 或当前 `taskId`。
- 状态：依次读取 `response.status`、`response.state`、`response.data.status`，缺省视为 `pending`。
- 视频结果：提取 `response.url` / `response.video_url` / `response.output.url`，并标记 `resultEphemeral: true` 触发宿主立即转存；若完成态未返回 URL，则回退请求 `GET /v1/videos/{{taskId}}/content` 拉取。
- 错误信息：提取 `response.error.message` / `response.error` / `response.message` / `response.fail_reason`，并将 `error.code`、`error.message` 标为错误路径，保持失败语义。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "miaowu",
  "name": "喵呜 API",
  "version": "1.0.0",
  "author": "社区贡献",
  "description": "喵呜 API（api.miaowuai.store）异步图片（/v1/images）与异步视频（/v1/videos）声明式请求协议插件。",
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
        "id": "miaowu-images",
        "label": "喵呜图片 /v1/images",
        "capabilities": [
          "image"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "baseUrl": "https://api.miaowuai.store",
        "requiresPublicMediaUrls": true,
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
            "description": "喵呜图片模型 ID（例如 GPT Image 2.6 Flare、nano-banana-3、midjourney-mj-v8.2、seedream_5.5 等）。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "图片生成或编辑提示词。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "画面比例（如 16:9、9:16、1:1、4:3、3:4、21:9）；留空时省略。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "输出分辨率档位（如 1080p、2K）；留空时省略。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "image_urls",
            "description": "公网 HTTPS 参考图 URL 列表（按 order 排序，最多 15 张，拒绝 mask 角色）；具体模型上限需在渠道模型能力配置中约束。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$gt": [
                {
                  "$len": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.prompt"
                        },
                        ""
                      ]
                    }
                  }
                },
                0
              ]
            },
            "message": "提示词不能为空。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$coalesce": [
                          {
                            "$ref": "request.images"
                          },
                          []
                        ]
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$ref": "media.role"
                          },
                          "mask"
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "喵呜图片协议不支持蒙版输入。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$coalesce": [
                      {
                        "$ref": "request.images"
                      },
                      []
                    ]
                  }
                },
                15
              ]
            },
            "message": "喵呜图片模型最多支持 15 张参考图。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/images",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "prompt": {
              "$ref": "request.prompt"
            },
            "ratio": {
              "$omitEmpty": {
                "$ref": "request.aspectRatio"
              }
            },
            "resolution": {
              "$omitEmpty": {
                "$ref": "request.resolution"
              }
            },
            "image_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.images"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/images/{{taskId}}"
        },
        "result": {
          "method": "GET",
          "path": "/v1/images/{{taskId}}/content"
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
                "$ref": "response.data.id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$coalesce": [
              {
                "$ref": "response.status"
              },
              {
                "$ref": "response.state"
              },
              {
                "$ref": "response.data.status"
              },
              "pending"
            ]
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.error"
              },
              {
                "$ref": "response.message"
              },
              {
                "$ref": "response.fail_reason"
              }
            ]
          },
          "images": {
            "$coalesce": [
              {
                "$ref": "response.url"
              },
              {
                "$ref": "response.image_url"
              },
              {
                "$ref": "response.output.url"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "error.message"
          ],
          "resultEphemeral": true
        }
      },
      {
        "id": "miaowu-videos",
        "label": "喵呜视频 /v1/videos",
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
        "baseUrl": "https://api.miaowuai.store",
        "requiresPublicMediaUrls": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "images",
          "token": "参考图{n}"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "喵呜视频模型 ID（例如 seedance-2.6-deal、seedance-2.6-flash-deal、seedance-2.5-slow、seedance-2.0-mini、happywan-gz 等）。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频生成提示词。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "seconds",
            "description": "视频时长秒数（协议通用范围 2–45 秒；缺省时省略，各模型精确区间需在渠道模型能力配置中约束）。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "画面比例（如 16:9、9:16、1:1、4:3、3:4、21:9）；留空时省略。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "输出分辨率档位（如 480p、720p、1080p、4K）；留空时省略。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "image_urls",
            "description": "公网 HTTPS 参考图 URL 列表（按 order 排序，协议上限 50 张，拒绝 mask 角色）。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "video_urls",
            "description": "公网 HTTPS 参考视频 URL 列表（按 order 排序，协议上限 10 段）。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "audio_urls",
            "description": "公网 HTTPS 参考音频 URL 列表（按 order 排序，协议上限 10 段）。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$gt": [
                {
                  "$len": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.prompt"
                        },
                        ""
                      ]
                    }
                  }
                },
                0
              ]
            },
            "message": "提示词不能为空。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$coalesce": [
                          {
                            "$ref": "request.images"
                          },
                          []
                        ]
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$ref": "media.role"
                          },
                          "mask"
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "喵呜视频协议不支持蒙版输入。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$coalesce": [
                        {
                          "$ref": "request.duration"
                        },
                        0
                      ]
                    },
                    0
                  ]
                },
                {
                  "$gte": [
                    {
                      "$ref": "request.duration"
                    },
                    2
                  ]
                }
              ]
            },
            "message": "喵呜视频时长不能少于 2 秒。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$coalesce": [
                        {
                          "$ref": "request.duration"
                        },
                        0
                      ]
                    },
                    0
                  ]
                },
                {
                  "$lte": [
                    {
                      "$ref": "request.duration"
                    },
                    45
                  ]
                }
              ]
            },
            "message": "喵呜视频时长不能超过 45 秒。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$coalesce": [
                      {
                        "$ref": "request.images"
                      },
                      []
                    ]
                  }
                },
                50
              ]
            },
            "message": "喵呜视频协议最多支持 50 张参考图。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$coalesce": [
                      {
                        "$ref": "request.videos"
                      },
                      []
                    ]
                  }
                },
                10
              ]
            },
            "message": "喵呜视频协议最多支持 10 段参考视频。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$coalesce": [
                      {
                        "$ref": "request.audios"
                      },
                      []
                    ]
                  }
                },
                10
              ]
            },
            "message": "喵呜视频协议最多支持 10 段参考音频。"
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
              "$omitEmpty": {
                "$ref": "request.duration"
              }
            },
            "ratio": {
              "$omitEmpty": {
                "$ref": "request.aspectRatio"
              }
            },
            "resolution": {
              "$omitEmpty": {
                "$ref": "request.resolution"
              }
            },
            "image_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.images"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            },
            "video_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.videos"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            },
            "audio_urls": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.audios"
                    }
                  },
                  "as": "media",
                  "in": {
                    "$ref": "media.value"
                  }
                }
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/videos/{{taskId}}"
        },
        "result": {
          "method": "GET",
          "path": "/v1/videos/{{taskId}}/content"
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
                "$ref": "response.data.id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$coalesce": [
              {
                "$ref": "response.status"
              },
              {
                "$ref": "response.state"
              },
              {
                "$ref": "response.data.status"
              },
              "pending"
            ]
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.error"
              },
              {
                "$ref": "response.message"
              },
              {
                "$ref": "response.fail_reason"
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
              },
              {
                "$ref": "response.output.url"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "error.message"
          ],
          "resultEphemeral": true
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
