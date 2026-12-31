# ModelHub 接口字段

本插件包（`modelhub`）提供两个声明式协议 Provider：`modelhub-video`（视频生成）与 `modelhub-image`（图片生成）。默认 Base URL 均为 `https://modelhub.cc`，统一使用 `Authorization: Bearer <API_KEY>` 鉴权。

- 快速开始与 API Key：[https://modelhub.cc/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin](https://modelhub.cc/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin)（English：[https://modelhub.cc/en/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin](https://modelhub.cc/en/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin)）
- 免鉴权模型目录：`GET https://modelhub.cc/v1/models`
- 免鉴权结构化定价：`GET https://modelhub.cc/api/pricing`

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | ModelHub 控制台生成的 API Key（Bearer 鉴权） |

---

## 1. ModelHub 视频（`modelhub-video`）

### 协议身份

- 插件 ID：`modelhub`。
- Provider ID：`modelhub-video`。
- 能力：`video`。
- 默认 Base URL：`https://modelhub.cc`。
- 鉴权驱动：`bearer`（`apiKey`）。
- 创建：`POST /v1/videos/generations`（`application/json`）。
- 查询：`GET /v1/videos/tasks/{{taskId}}`（轮询间隔 5 秒）。
- 公网素材要求：`requiresPublicMediaUrls: true`。

### 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | ModelHub 视频模型 ID（如 `seedance-2.6`、`seedance-2.6-flash`、`seedance-2.5`、`seedance-2.5-flash`、`seedance-2.0`、`seedance-2.0-fast`、`seedance-2.0-mini`、`happywan`、`happywan-prime`、`kling-4.5-preview`）。 |
| `prompt` | string | 是 | `prompt` | 视频提示词；全模态参考模式可用 `@image_file_1`、`@video_file_1`、`@audio_file_1` 引用素材。 |
| `images` | media[] | 否 | `image_file_1..30` | 公网 HTTPS 图片 URL。首尾帧模式将 `first_frame` 映射为 `image_file_1`、`last_frame` 映射为 `image_file_2`；全模态参考模式按 `order` 顺序编号映射。 |
| `videos` | media[] | 否 | `video_file_1..10` | 公网 HTTPS 参考视频 URL，按 `order` 顺序映射，仅在 `omni_reference` 模式可用。 |
| `audios` | media[] | 否 | `audio_file_1..10` | 公网 HTTPS 参考音频 URL，按 `order` 顺序映射，仅在 `omni_reference` 模式可用。 |
| `duration` | integer | 否 | `duration` | 视频时长（秒）；缺省时不发送，交由上游采用默认值。 |
| `aspectRatio` | string | 否 | `ratio` | 画幅比例（`21:9`、`16:9`、`4:3`、`1:1`、`3:4`、`9:16`）；传入 `adaptive` 或留空时自动省略。 |
| `resolution` | string | 否 | `resolution` | 分辨率档位，小写化后发送（如 `480p`、`720p`、`1080p`、`2k`、`4k`）。 |
| `generateAudio` | boolean | 否 | `generate_audio` | 是否生成同步音频；显式下发 `true` 或 `false`。 |
| `providerOptions` | object | 否 | `functionMode` / 扩展字段 | 支持 `providerOptions.modelhub-video.functionMode`（`omni_reference` 或 `first_last_frames`）与 `providerOptions.modelhub-video.body` 非受控扩展字段（前置合并，不能覆盖或绕过宿主校验的 `model`/`duration`/`resolution`/`ratio` 等受控字段）。 |

### 模式推断与校验边界

- `functionMode` 优先级：`providerOptions.modelhub-video.functionMode` > `kling-4.5-preview` 强制 `first_last_frames` > 仅传首尾帧角色或 `image_to_video` 且不超过 2 张图时选 `first_last_frames` > 默认 `omni_reference`。
- 首尾帧模式下不允许只传尾帧不传首帧，不允许超过 2 张图，也不允许携带参考视频或参考音频。
- 拒绝 `mask` 角色图片；图片、视频、音频数量上限分别校验为 30 / 10 / 10（单模型实际配额由 `video_model_presets.json` 与上游接口共同约束）。

### 响应与状态映射

- 任务 ID：`response.task_id` / `response.id` / `response.data.task_id` / `response.data.id` / `taskId`。
- 状态映射：
  - `completed` / `success` / `succeeded` → `succeeded`
  - `failed` / `blocked` / `error` → `failed`
  - `cancelled` / `canceled` → `cancelled`
  - `processing` / `running` / `in_progress` → `processing`
  - `queued` / `pending` / `in_queue` / `not_start` / `submitted` → `pending`
- 视频结果：仅在终态为成功时提取 `response.result.url` / `response.result.video_url` / `response.video_url` / `response.url` / `response.outputs.video_url`，并标记 `resultEphemeral: true` 供宿主立即下载持久化。
- 错误信息：提取 `response.error.message` / `response.error` / `response.message` / `response.fail_reason`，并将 `error.code`、`error.message` 标为错误路径，保持失败语义。

---

## 2. ModelHub 图片（`modelhub-image`）

### 协议身份

- 插件 ID：`modelhub`。
- Provider ID：`modelhub-image`。
- 能力：`image`。
- 默认 Base URL：`https://modelhub.cc`。
- 鉴权驱动：`bearer`（`apiKey`）。
- 创建：无参考图时 `POST /v1/images/generations`，有参考图时 `POST /v1/images/compositions`（`application/json`）。
- 生命周期：同步响应。
- 公网素材要求：`requiresPublicMediaUrls: true`。

### 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | ModelHub 图片模型 ID（如 `seedream-5.5`、`gpt-image-2.6-flare`、`gpt-image-2.6-sunburst`、`gpt-image-2.5-flare`、`gpt-image-2.5-sunburst`、`gpt-image-2`、`nano-banana-3`、`nano-banana-2`）。 |
| `prompt` | string | 是 | `prompt` | 图片提示词。 |
| `images` | media[] | 否 | `images` | 公网 HTTPS 参考图片 URL 数组（按 `order` 排序）；传入时自动走 `/v1/images/compositions`。 |
| `imageCount` | integer | 否 | `image_count` | 输出数量。 |
| `aspectRatio` | string | 否 | `ratio` | 输出画幅比例。 |
| `resolution` | string | 否 | `resolution` | 分辨率档位，小写化后发送（如 `512p`、`1k`、`1.5k`、`2k`、`3k`、`4k`、`8k`）。 |
| `quality` | string | 否 | `quality` | 画质档位（`low` / `medium` / `high` / `xhigh` / `max`）；对不接收 `quality` 的模型（`seedream-5.5`、`nano-banana-2`、`nano-banana-3`）或 `auto` 自动省略。 |
| `providerOptions` | object | 否 | 扩展字段 | 支持 `providerOptions.modelhub-image.body` 非受控扩展字段（例如 `variant`；前置合并，不能覆盖或绕过宿主校验的受控字段）。 |

### 响应与错误

- 同步响应状态固定为 `succeeded`（若返回 `error.code` 或 `error.message` 则判定失败）。
- 图片结果提取自 `response.data` / `response.images` / `response.output`（兼容 `url` 与 `b64_json`），并标记 `resultEphemeral: true`。
- 拒绝 `mask` 角色输入；HTTP 非 2xx 或错误对象保持失败语义，不包装成成功。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "modelhub",
  "name": "ModelHub",
  "version": "1.0.0",
  "author": "ModelHub",
  "description": "通过 ModelHub 原生多模态接口生成 Seedance 2.6 / 2.5 / 2.0、HappyWan、Kling 4.5 Preview 视频，以及 Seedream 5.5、GPT Image 2 / 2.5 / 2.6、Nano Banana 2 / 3 图片。",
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
        "id": "modelhub-video",
        "label": "ModelHub 视频",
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
        "baseUrl": "https://modelhub.cc",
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
            "description": "ModelHub 视频模型 ID（如 seedance-2.6、seedance-2.6-flash、seedance-2.5、seedance-2.5-flash、seedance-2.0、seedance-2.0-fast、seedance-2.0-mini、happywan、happywan-prime、kling-4.5-preview）。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频提示词；全模态参考模式可用 @image_file_1、@video_file_1、@audio_file_1 引用素材。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "image_file_1..30",
            "description": "公网 HTTPS 图片 URL。首尾帧模式将 first_frame 映射为 image_file_1、last_frame 映射为 image_file_2；全模态参考模式按顺序编号映射。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "video_file_1..10",
            "description": "公网 HTTPS 参考视频 URL，按顺序映射，仅在 omni_reference 模式可用。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "audio_file_1..10",
            "description": "公网 HTTPS 参考音频 URL，按顺序映射，仅在 omni_reference 模式可用。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "duration",
            "description": "视频时长（秒）；缺省时不发送。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "画幅比例（21:9、16:9、4:3、1:1、3:4、9:16）；传入 adaptive 或留空时自动省略。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "分辨率档位，小写化后发送（如 480p、720p、1080p、2k、4k）。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "generate_audio",
            "description": "是否生成同步音频。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "functionMode / body",
            "description": "支持 providerOptions.modelhub-video.functionMode 与 providerOptions.modelhub-video.body 扩展字段。"
          }
        ],
        "requestBindings": [
          {
            "name": "firstFrames",
            "value": {
              "$map": {
                "from": {
                  "$filter": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "media",
                    "where": {
                      "$eq": [
                        {
                          "$ref": "media.role"
                        },
                        "first_frame"
                      ]
                    }
                  }
                },
                "as": "media",
                "in": {
                  "$ref": "media.value"
                }
              }
            }
          },
          {
            "name": "lastFrames",
            "value": {
              "$map": {
                "from": {
                  "$filter": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "media",
                    "where": {
                      "$eq": [
                        {
                          "$ref": "media.role"
                        },
                        "last_frame"
                      ]
                    }
                  }
                },
                "as": "media",
                "in": {
                  "$ref": "media.value"
                }
              }
            }
          },
          {
            "name": "plainImages",
            "value": {
              "$map": {
                "from": {
                  "$filter": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "media",
                    "where": {
                      "$eq": [
                        {
                          "$ref": "media.role"
                        },
                        ""
                      ]
                    }
                  }
                },
                "as": "media",
                "in": {
                  "$ref": "media.value"
                }
              }
            }
          },
          {
            "name": "explicitRefImages",
            "value": {
              "$map": {
                "from": {
                  "$filter": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "media",
                    "where": {
                      "$not": {
                        "$in": [
                          {
                            "$ref": "media.role"
                          },
                          [
                            "first_frame",
                            "last_frame",
                            ""
                          ]
                        ]
                      }
                    }
                  }
                },
                "as": "media",
                "in": {
                  "$ref": "media.value"
                }
              }
            }
          },
          {
            "name": "sortedImages",
            "value": {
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
          {
            "name": "sortedVideos",
            "value": {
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
          {
            "name": "sortedAudios",
            "value": {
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
          },
          {
            "name": "isKlingPreview",
            "value": {
              "$eq": [
                {
                  "$lower": {
                    "$trim": {
                      "$ref": "request.model"
                    }
                  }
                },
                "kling-4.5-preview"
              ]
            }
          },
          {
            "name": "hasFrameRole",
            "value": {
              "$or": [
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.firstFrames"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.lastFrames"
                      }
                    },
                    0
                  ]
                }
              ]
            }
          },
          {
            "name": "hasExplicitOmni",
            "value": {
              "$or": [
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.explicitRefImages"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.sortedVideos"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.sortedAudios"
                      }
                    },
                    0
                  ]
                }
              ]
            }
          },
          {
            "name": "explicitFunctionMode",
            "value": {
              "$lower": {
                "$trim": {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.modelhub-video.functionMode"
                    },
                    {
                      "$ref": "request.providerOptions.modelhub-video.function_mode"
                    }
                  ]
                }
              }
            }
          },
          {
            "name": "functionMode",
            "value": {
              "$switch": {
                "cases": [
                  {
                    "when": {
                      "$gt": [
                        {
                          "$len": {
                            "$ref": "bindings.explicitFunctionMode"
                          }
                        },
                        0
                      ]
                    },
                    "then": {
                      "$ref": "bindings.explicitFunctionMode"
                    }
                  },
                  {
                    "when": {
                      "$ref": "bindings.isKlingPreview"
                    },
                    "then": "first_last_frames"
                  },
                  {
                    "when": {
                      "$and": [
                        {
                          "$ref": "bindings.hasFrameRole"
                        },
                        {
                          "$not": {
                            "$ref": "bindings.hasExplicitOmni"
                          }
                        },
                        {
                          "$eq": [
                            {
                              "$len": {
                                "$ref": "bindings.plainImages"
                              }
                            },
                            0
                          ]
                        }
                      ]
                    },
                    "then": "first_last_frames"
                  },
                  {
                    "when": {
                      "$and": [
                        {
                          "$eq": [
                            {
                              "$ref": "request.operation"
                            },
                            "image_to_video"
                          ]
                        },
                        {
                          "$not": {
                            "$ref": "bindings.hasExplicitOmni"
                          }
                        },
                        {
                          "$gt": [
                            {
                              "$len": {
                                "$ref": "bindings.sortedImages"
                              }
                            },
                            0
                          ]
                        },
                        {
                          "$lte": [
                            {
                              "$len": {
                                "$ref": "bindings.sortedImages"
                              }
                            },
                            2
                          ]
                        }
                      ]
                    },
                    "then": "first_last_frames"
                  }
                ],
                "default": "omni_reference"
              }
            }
          },
          {
            "name": "orderedImages",
            "value": {
              "$if": {
                "condition": {
                  "$eq": [
                    {
                      "$ref": "bindings.functionMode"
                    },
                    "first_last_frames"
                  ]
                },
                "then": {
                  "$concatArrays": [
                    {
                      "$ref": "bindings.firstFrames"
                    },
                    {
                      "$ref": "bindings.plainImages"
                    },
                    {
                      "$ref": "bindings.explicitRefImages"
                    },
                    {
                      "$ref": "bindings.lastFrames"
                    }
                  ]
                },
                "else": {
                  "$ref": "bindings.sortedImages"
                }
              }
            }
          },
          {
            "name": "effectiveDuration",
            "value": {
              "$coalesce": [
                {
                  "$ref": "request.output.duration"
                },
                {
                  "$ref": "request.duration"
                }
              ]
            }
          },
          {
            "name": "effectiveAspectRatio",
            "value": {
              "$lower": {
                "$trim": {
                  "$coalesce": [
                    {
                      "$ref": "request.output.aspectRatio"
                    },
                    {
                      "$ref": "request.aspectRatio"
                    }
                  ]
                }
              }
            }
          },
          {
            "name": "effectiveResolution",
            "value": {
              "$lower": {
                "$trim": {
                  "$coalesce": [
                    {
                      "$ref": "request.output.resolution"
                    },
                    {
                      "$ref": "request.resolution"
                    }
                  ]
                }
              }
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
            "message": "请填写 ModelHub 视频模型 ID"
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
            "message": "请填写 ModelHub 视频提示词"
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
            "message": "ModelHub 视频协议不支持蒙版图片输入"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "bindings.functionMode"
                },
                [
                  "omni_reference",
                  "first_last_frames"
                ]
              ]
            },
            "message": "ModelHub functionMode 仅支持 omni_reference 或 first_last_frames"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ref": "bindings.isKlingPreview"
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "bindings.functionMode"
                    },
                    "first_last_frames"
                  ]
                }
              ]
            },
            "message": "kling-4.5-preview 仅支持 first_last_frames 模式"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "bindings.functionMode"
                    },
                    "first_last_frames"
                  ]
                },
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "bindings.lastFrames"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.firstFrames"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "bindings.plainImages"
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "首尾帧模式提供尾帧时必须同时提供首帧"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "bindings.functionMode"
                    },
                    "first_last_frames"
                  ]
                },
                {
                  "$lte": [
                    {
                      "$len": {
                        "$ref": "bindings.orderedImages"
                      }
                    },
                    2
                  ]
                }
              ]
            },
            "message": "首尾帧模式最多支持 2 张图片（首帧和尾帧）"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "bindings.functionMode"
                    },
                    "first_last_frames"
                  ]
                },
                {
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$len": {
                            "$ref": "bindings.sortedVideos"
                          }
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$len": {
                            "$ref": "bindings.sortedAudios"
                          }
                        },
                        0
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "首尾帧模式不支持参考视频或参考音频，请切换到全模态参考模式"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "bindings.sortedImages"
                  }
                },
                30
              ]
            },
            "message": "ModelHub 视频协议单次最多支持 30 张参考图片"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "bindings.sortedVideos"
                  }
                },
                10
              ]
            },
            "message": "ModelHub 视频协议单次最多支持 10 段参考视频"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "bindings.sortedAudios"
                  }
                },
                10
              ]
            },
            "message": "ModelHub 视频协议单次最多支持 10 段参考音频"
          },
          {
            "assert": {
              "$and": [
                {
                  "$or": [
                    {
                      "$gt": [
                        {
                          "$ref": "bindings.effectiveDuration"
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-video.body.duration"
                        },
                        null
                      ]
                    }
                  ]
                },
                {
                  "$or": [
                    {
                      "$gt": [
                        {
                          "$len": {
                            "$ref": "bindings.effectiveResolution"
                          }
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-video.body.resolution"
                        },
                        null
                      ]
                    }
                  ]
                },
                {
                  "$or": [
                    {
                      "$not": {
                        "$in": [
                          {
                            "$ref": "bindings.effectiveAspectRatio"
                          },
                          [
                            "",
                            "adaptive"
                          ]
                        ]
                      }
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-video.body.ratio"
                        },
                        null
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "providerOptions.modelhub-video.body 不能在宿主未提供受控参数时注入 duration、resolution 或 ratio"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/videos/generations",
          "contentType": "application/json",
          "body": {
            "$merge": [
              {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.modelhub-video.body"
                  },
                  {}
                ]
              },
              {
                "model": {
                  "$trim": {
                    "$ref": "request.model"
                  }
                },
                "prompt": {
                  "$ref": "request.prompt"
                },
                "functionMode": {
                  "$ref": "bindings.functionMode"
                },
                "ratio": {
                  "$omitEmpty": {
                    "$if": {
                      "condition": {
                        "$in": [
                          {
                            "$ref": "bindings.effectiveAspectRatio"
                          },
                          [
                            "",
                            "adaptive"
                          ]
                        ]
                      },
                      "then": null,
                      "else": {
                        "$ref": "bindings.effectiveAspectRatio"
                      }
                    }
                  }
                },
                "resolution": {
                  "$omitEmpty": {
                    "$ref": "bindings.effectiveResolution"
                  }
                },
                "duration": {
                  "$omitEmpty": {
                    "$if": {
                      "condition": {
                        "$gt": [
                          {
                            "$ref": "bindings.effectiveDuration"
                          },
                          0
                        ]
                      },
                      "then": {
                        "$ref": "bindings.effectiveDuration"
                      },
                      "else": null
                    }
                  }
                },
                "generate_audio": {
                  "$coalesce": [
                    {
                      "$ref": "request.output.generateAudio"
                    },
                    {
                      "$ref": "request.generateAudio"
                    }
                  ]
                }
              },
              {
                "image_file_1": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      0
                    ]
                  }
                },
                "image_file_2": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      1
                    ]
                  }
                },
                "image_file_3": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      2
                    ]
                  }
                },
                "image_file_4": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      3
                    ]
                  }
                },
                "image_file_5": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      4
                    ]
                  }
                },
                "image_file_6": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      5
                    ]
                  }
                },
                "image_file_7": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      6
                    ]
                  }
                },
                "image_file_8": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      7
                    ]
                  }
                },
                "image_file_9": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      8
                    ]
                  }
                },
                "image_file_10": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      9
                    ]
                  }
                },
                "image_file_11": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      10
                    ]
                  }
                },
                "image_file_12": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      11
                    ]
                  }
                },
                "image_file_13": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      12
                    ]
                  }
                },
                "image_file_14": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      13
                    ]
                  }
                },
                "image_file_15": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      14
                    ]
                  }
                },
                "image_file_16": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      15
                    ]
                  }
                },
                "image_file_17": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      16
                    ]
                  }
                },
                "image_file_18": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      17
                    ]
                  }
                },
                "image_file_19": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      18
                    ]
                  }
                },
                "image_file_20": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      19
                    ]
                  }
                },
                "image_file_21": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      20
                    ]
                  }
                },
                "image_file_22": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      21
                    ]
                  }
                },
                "image_file_23": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      22
                    ]
                  }
                },
                "image_file_24": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      23
                    ]
                  }
                },
                "image_file_25": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      24
                    ]
                  }
                },
                "image_file_26": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      25
                    ]
                  }
                },
                "image_file_27": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      26
                    ]
                  }
                },
                "image_file_28": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      27
                    ]
                  }
                },
                "image_file_29": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      28
                    ]
                  }
                },
                "image_file_30": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.orderedImages"
                      },
                      29
                    ]
                  }
                }
              },
              {
                "video_file_1": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      0
                    ]
                  }
                },
                "video_file_2": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      1
                    ]
                  }
                },
                "video_file_3": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      2
                    ]
                  }
                },
                "video_file_4": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      3
                    ]
                  }
                },
                "video_file_5": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      4
                    ]
                  }
                },
                "video_file_6": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      5
                    ]
                  }
                },
                "video_file_7": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      6
                    ]
                  }
                },
                "video_file_8": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      7
                    ]
                  }
                },
                "video_file_9": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      8
                    ]
                  }
                },
                "video_file_10": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedVideos"
                      },
                      9
                    ]
                  }
                }
              },
              {
                "audio_file_1": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      0
                    ]
                  }
                },
                "audio_file_2": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      1
                    ]
                  }
                },
                "audio_file_3": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      2
                    ]
                  }
                },
                "audio_file_4": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      3
                    ]
                  }
                },
                "audio_file_5": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      4
                    ]
                  }
                },
                "audio_file_6": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      5
                    ]
                  }
                },
                "audio_file_7": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      6
                    ]
                  }
                },
                "audio_file_8": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      7
                    ]
                  }
                },
                "audio_file_9": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      8
                    ]
                  }
                },
                "audio_file_10": {
                  "$omitEmpty": {
                    "$at": [
                      {
                        "$ref": "bindings.sortedAudios"
                      },
                      9
                    ]
                  }
                }
              }
            ]
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/videos/tasks/{{taskId}}",
          "intervalSeconds": 5
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.task_id"
              },
              {
                "$ref": "response.id"
              },
              {
                "$ref": "response.data.task_id"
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
            "$switch": {
              "cases": [
                {
                  "when": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$coalesce": [
                              {
                                "$ref": "response.status"
                              },
                              {
                                "$ref": "response.data.status"
                              }
                            ]
                          }
                        }
                      },
                      [
                        "completed",
                        "success",
                        "succeeded"
                      ]
                    ]
                  },
                  "then": "succeeded"
                },
                {
                  "when": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$coalesce": [
                              {
                                "$ref": "response.status"
                              },
                              {
                                "$ref": "response.data.status"
                              }
                            ]
                          }
                        }
                      },
                      [
                        "failed",
                        "blocked",
                        "error"
                      ]
                    ]
                  },
                  "then": "failed"
                },
                {
                  "when": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$coalesce": [
                              {
                                "$ref": "response.status"
                              },
                              {
                                "$ref": "response.data.status"
                              }
                            ]
                          }
                        }
                      },
                      [
                        "cancelled",
                        "canceled"
                      ]
                    ]
                  },
                  "then": "cancelled"
                },
                {
                  "when": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$coalesce": [
                              {
                                "$ref": "response.status"
                              },
                              {
                                "$ref": "response.data.status"
                              }
                            ]
                          }
                        }
                      },
                      [
                        "processing",
                        "running",
                        "in_progress"
                      ]
                    ]
                  },
                  "then": "processing"
                },
                {
                  "when": {
                    "$in": [
                      {
                        "$lower": {
                          "$trim": {
                            "$coalesce": [
                              {
                                "$ref": "response.status"
                              },
                              {
                                "$ref": "response.data.status"
                              }
                            ]
                          }
                        }
                      },
                      [
                        "queued",
                        "pending",
                        "in_queue",
                        "not_start",
                        "submitted"
                      ]
                    ]
                  },
                  "then": "pending"
                }
              ],
              "default": {
                "$coalesce": [
                  {
                    "$ref": "response.status"
                  },
                  {
                    "$ref": "response.data.status"
                  },
                  "pending"
                ]
              }
            }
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
            "$if": {
              "condition": {
                "$in": [
                  {
                    "$lower": {
                      "$trim": {
                        "$coalesce": [
                          {
                            "$ref": "response.status"
                          },
                          {
                            "$ref": "response.data.status"
                          }
                        ]
                      }
                    }
                  },
                  [
                    "completed",
                    "success",
                    "succeeded"
                  ]
                ]
              },
              "then": {
                "$coalesce": [
                  {
                    "$ref": "response.result.url"
                  },
                  {
                    "$ref": "response.result.video_url"
                  },
                  {
                    "$ref": "response.video_url"
                  },
                  {
                    "$ref": "response.url"
                  },
                  {
                    "$ref": "response.outputs.video_url"
                  },
                  {
                    "$ref": "response.data.result.url"
                  },
                  {
                    "$ref": "response.data.video_url"
                  }
                ]
              },
              "else": null
            }
          },
          "usage": {
            "$omitEmpty": {
              "$ref": "response.usage"
            }
          },
          "errorPaths": [
            "error.code",
            "error.message"
          ],
          "resultEphemeral": true
        }
      },
      {
        "id": "modelhub-image",
        "label": "ModelHub 图片",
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
        "baseUrl": "https://modelhub.cc",
        "requiresPublicMediaUrls": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "imageParameters": [
          {
            "name": "size",
            "label": "画幅比例",
            "type": "string",
            "binding": "aspectRatio",
            "encoding": "ratio",
            "values": [
              "auto",
              "1:1",
              "16:9",
              "9:16",
              "4:3",
              "3:4",
              "3:2",
              "2:3",
              "5:4",
              "4:5",
              "21:9",
              "2:1",
              "1:2",
              "1:4",
              "4:1",
              "1:8",
              "8:1"
            ],
            "default": "1:1"
          },
          {
            "name": "imageResolution",
            "label": "分辨率",
            "type": "string",
            "binding": "resolution",
            "values": [
              "512p",
              "1k",
              "1.5k",
              "2k",
              "3k",
              "4k",
              "8k"
            ],
            "default": "1k",
            "pricing": true
          },
          {
            "name": "quality",
            "label": "画质档位",
            "type": "string",
            "binding": "quality",
            "values": [
              "low",
              "medium",
              "high",
              "xhigh",
              "max"
            ],
            "default": "medium",
            "pricing": true,
            "models": [
              "gpt-image-2",
              "gpt-image-2.5-flare",
              "gpt-image-2.5-sunburst",
              "gpt-image-2.6-flare",
              "gpt-image-2.6-sunburst"
            ]
          },
          {
            "name": "count",
            "label": "生成数量",
            "type": "integer",
            "binding": "imageCount",
            "min": 1,
            "max": 8,
            "step": 1,
            "default": 1
          }
        ],
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "ModelHub 图片模型 ID（如 seedream-5.5、gpt-image-2.6-flare、gpt-image-2.6-sunburst、gpt-image-2.5-flare、gpt-image-2.5-sunburst、gpt-image-2、nano-banana-3、nano-banana-2）。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "图片提示词。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "images",
            "description": "公网 HTTPS 参考图片 URL 数组；传入时自动路由到 /v1/images/compositions。"
          },
          {
            "name": "imageCount",
            "type": "integer",
            "required": false,
            "mapping": "image_count",
            "description": "输出图片数量。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "输出画幅比例。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "输出分辨率档位，小写化后发送。"
          },
          {
            "name": "quality",
            "type": "string",
            "required": false,
            "mapping": "quality",
            "description": "画质档位（low / medium / high / xhigh / max）；对不支持 quality 的模型或 auto 自动省略。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "body",
            "description": "支持 providerOptions.modelhub-image.body 扩展字段。"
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
            "message": "请填写 ModelHub 图片模型 ID"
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
            "message": "请填写 ModelHub 图片提示词"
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
            "message": "ModelHub 图片协议不支持蒙版输入"
          },
          {
            "assert": {
              "$and": [
                {
                  "$or": [
                    {
                      "$gt": [
                        {
                          "$len": {
                            "$trim": {
                              "$ref": "request.aspectRatio"
                            }
                          }
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-image.body.ratio"
                        },
                        null
                      ]
                    }
                  ]
                },
                {
                  "$or": [
                    {
                      "$gt": [
                        {
                          "$len": {
                            "$trim": {
                              "$ref": "request.resolution"
                            }
                          }
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-image.body.resolution"
                        },
                        null
                      ]
                    }
                  ]
                },
                {
                  "$or": [
                    {
                      "$gt": [
                        {
                          "$ref": "request.imageCount"
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-image.body.image_count"
                        },
                        null
                      ]
                    }
                  ]
                },
                {
                  "$or": [
                    {
                      "$and": [
                        {
                          "$not": {
                            "$in": [
                              {
                                "$lower": {
                                  "$trim": {
                                    "$ref": "request.model"
                                  }
                                }
                              },
                              [
                                "seedream-5.5",
                                "nano-banana-2",
                                "nano-banana-3"
                              ]
                            ]
                          }
                        },
                        {
                          "$not": {
                            "$in": [
                              {
                                "$lower": {
                                  "$trim": {
                                    "$ref": "request.quality"
                                  }
                                }
                              },
                              [
                                "",
                                "auto"
                              ]
                            ]
                          }
                        }
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.modelhub-image.body.quality"
                        },
                        null
                      ]
                    }
                  ]
                },
                {
                  "$or": [
                    {
                      "$gt": [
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
                          "$ref": "request.providerOptions.modelhub-image.body.images"
                        },
                        null
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "providerOptions.modelhub-image.body 不能在宿主未提供或省略受控参数时注入 ratio、resolution、image_count、quality 或 images"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/images/generations",
          "pathTemplate": {
            "$if": {
              "condition": {
                "$gt": [
                  {
                    "$len": {
                      "$ref": "request.images"
                    }
                  },
                  0
                ]
              },
              "then": "/v1/images/compositions",
              "else": "/v1/images/generations"
            }
          },
          "contentType": "application/json",
          "body": {
            "$merge": [
              {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.modelhub-image.body"
                  },
                  {}
                ]
              },
              {
                "model": {
                  "$trim": {
                    "$ref": "request.model"
                  }
                },
                "prompt": {
                  "$ref": "request.prompt"
                },
                "ratio": {
                  "$omitEmpty": {
                    "$trim": {
                      "$ref": "request.aspectRatio"
                    }
                  }
                },
                "resolution": {
                  "$omitEmpty": {
                    "$lower": {
                      "$trim": {
                        "$ref": "request.resolution"
                      }
                    }
                  }
                },
                "image_count": {
                  "$omitEmpty": {
                    "$if": {
                      "condition": {
                        "$gt": [
                          {
                            "$ref": "request.imageCount"
                          },
                          0
                        ]
                      },
                      "then": {
                        "$ref": "request.imageCount"
                      },
                      "else": null
                    }
                  }
                },
                "quality": {
                  "$omitEmpty": {
                    "$if": {
                      "condition": {
                        "$or": [
                          {
                            "$in": [
                              {
                                "$lower": {
                                  "$trim": {
                                    "$ref": "request.model"
                                  }
                                }
                              },
                              [
                                "seedream-5.5",
                                "nano-banana-2",
                                "nano-banana-3"
                              ]
                            ]
                          },
                          {
                            "$in": [
                              {
                                "$lower": {
                                  "$trim": {
                                    "$ref": "request.quality"
                                  }
                                }
                              },
                              [
                                "",
                                "auto"
                              ]
                            ]
                          }
                        ]
                      },
                      "then": null,
                      "else": {
                        "$lower": {
                          "$trim": {
                            "$ref": "request.quality"
                          }
                        }
                      }
                    }
                  }
                },
                "images": {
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
            ]
          }
        },
        "response": {
          "status": "succeeded",
          "images": {
            "$coalesce": [
              {
                "$ref": "response.data"
              },
              {
                "$ref": "response.images"
              },
              {
                "$ref": "response.output"
              }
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
              }
            ]
          },
          "usage": {
            "$omitEmpty": {
              "$ref": "response.usage"
            }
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
