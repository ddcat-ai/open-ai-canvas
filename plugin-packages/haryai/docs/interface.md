# HaryAI 接口字段

插件 ID：`haryai`。模型列表：`GET /v1/models`。Seedance 和 Kling 用方舟格式，HappyWan 和 Wan 3.0 用阿里云百炼（DashScope）的格式。

## HaryAI 视频（Seedance）

- Provider ID：`haryai-video`（影策里显示为「HaryAI 视频（Seedance）」）。
- 能力：`video`。
- 默认 Base URL：`https://api.haryai.com`。
- 鉴权：`Authorization: Bearer <HaryAI API Key>`。
- 创建：`POST /api/v3/contents/generations/tasks`。
- 查询：`GET /api/v3/contents/generations/tasks/{{taskId}}`。

请求和响应与火山方舟 Seedance 2.5 官方插件（`volcengine-ark-seedance-25`）相同，区别只有两处：参考素材不要求公网 URL，以及没有取消任务。下面的字段表沿用该插件；厂商扩展键的命名空间是 `haryai-video`。

### 统一字段映射

短剧只带上一段尾帧时使用首帧模式和 `adaptive` 画幅。同时带人物或场景图时使用全模态参考，上一段尾帧是第一张普通参考图。

| 统一字段 | 类型 | 必填 | 官方字段 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | Seedance 2.5 模型 ID 或 Endpoint ID。 |
| `prompt` | string | 否 | `content[type=text].text` | 视频提示词；可与图片、视频或音频单独组合。 |
| `images` | media[] | 否 | `content[type=image_url]` | 保留 `first_frame`、`last_frame`、`reference_image` 等 role。 |
| `videos` | media[] | 否 | `content[type=video_url]` | 统一映射为 `reference_video`。 |
| `audios` | media[] | 否 | `content[type=audio_url]` | 统一映射为 `reference_audio`，Seedance 2.5 支持单独传入。 |
| `aspectRatio` | string | 否 | `ratio` | 默认 `adaptive`。 |
| `resolution` | string | 否 | `resolution` | 默认 `720p`，支持 480p/720p/1080p。 |
| `duration` | integer | 否 | `duration` | 默认 `-1`，由模型选择时长；显式时长为 4–30 秒。 |
| `generateAudio` | boolean | 否 | `generate_audio` | 是否生成有声视频。 |
| `watermark` | boolean | 否 | `watermark` | 是否添加 AI 生成水印。 |

### Seedance 2.5 扩展参数

以下字段位于 `providerOptions.haryai-video` 命名空间：

| 字段 | 类型 | 官方字段 | 说明 |
| --- | --- | --- | --- |
| `omni_reference_task_type` | string | `omni_reference_task_type` | `auto`、`reference`、`edit` 或 `extend`。 |
| `output_format` | string | `output_format` | `mp4` 或 `mov`。 |
| `return_last_frame` | boolean | `return_last_frame` | 是否返回生成视频尾帧。 |
| `draft` | boolean | `draft` | 是否生成 480p 样片。 |
| `priority` | integer | `priority` | 任务优先级。 |
| `execution_expires_after` | integer | `execution_expires_after` | 任务过期秒数。 |
| `safety_identifier` | string | `safety_identifier` | 终端用户标识哈希。 |

不提供 `body` / `extra_body` 任意覆盖；传入这两个参数或 Seedance 2.5 不支持的 `seed`、`camera_fixed`、`frames`、`service_tier` 时拒绝请求。

### 请求映射

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `POST` |
| `create.path` | `/api/v3/contents/generations/tasks` |
| `create.contentType` | `application/json` |
| `create.body.model` | `request.model` |
| `create.body.content` | 文本（若非空）+ 按顺序排列的图片、视频、音频内容块 |
| `create.body.ratio` | 显式 edit/extend 固定为 `adaptive`；其他任务使用 `request.aspectRatio`，缺省为 `adaptive` |
| `create.body.resolution` | `request.resolution`，缺省为 `720p` |
| `create.body.duration` | 显式 edit 固定为 `-1`；其他任务 `request.duration > 0` 时使用请求值，否则为 `-1` |
| `create.body.generate_audio` | `request.generateAudio` |
| `create.body.watermark` | `request.watermark` |
| `create.body.*` | 由 `providerOptions.haryai-video` 透传的扩展字段 |
| `poll.path` | `/api/v3/contents/generations/tasks/{{taskId}}` |
| `cancel.path` | `/api/v3/contents/generations/tasks/{{taskId}}` |

### 输入约束

- 最多 30 张参考图片、10 个参考视频、10 个参考音频。
- 参考视频和音频的公网地址或 `asset://` 素材 ID由宿主提供；插件不上传素材，也不把本地路径放进请求。
- 首帧和尾帧最多各一张，尾帧必须同时提供首帧。首尾帧不得与普通参考图、视频或音频混用；首尾帧请求显式填写非 `adaptive` 比例时拒绝请求。
- 显式 `omni_reference_task_type=edit/extend` 必须有参考视频，插件将比例固定为 `adaptive`；`edit` 同时将输出时长固定为 `-1`，覆盖宿主传入的比例/时长。`auto` 的任务类型由模型判定，上游仍可能因实际任务不符合参数限制而报错。
- `draft=true` 必须同时选择 `resolution=480p`。视频和音频各自总时长均不得超过 30 秒；媒体格式、大小、实际时长及模型判定由上游继续校验。
- 插件允许纯音频请求，因为 Seedance 2.5 官方支持该组合；Seedance 2.0 应继续使用 `volcengine-ark-seedance` 旧版插件。

### 响应映射

创建和查询响应均支持以下字段：

| 统一结果 | 上游路径 |
| --- | --- |
| `taskId` | `id`、`task_id` 或 `data.id` |
| `status` | `status` 或 `data.status` |
| `message` | `error.message`、`error`、`message` 或 `fail_reason` |
| `videos` | `content.video_url`、`content.file_url`、`video_url`、`output.video_url`、`data.video_url` 或 `url` |
| `images` | `content.last_frame_url` 或 `last_frame_url` |
| `usage` | `usage` |

`content.video_url`、`content.last_frame_url` 等地址标记为临时媒体，由宿主下载并持久化。`queued`、`running`、`succeeded`、`failed`、`expired`、`cancelled` 按统一状态规范解析；`error.code` 非零时任务强制判定失败。

### 官方资料

- [创建视频生成任务](https://ark.volcengine.com/region:cn-beijing/docs/create-video-generation-task-api)
- [查询视频生成任务](https://ark.volcengine.com/region:cn-beijing/docs/get-video-generation-task-api)
- [取消或删除视频生成任务](https://ark.volcengine.com/region:cn-beijing/docs/cancel-or-delete-video-generation-tasks-api)
- [Seedance 2.5 使用说明](https://ark.volcengine.com/region:cn-beijing/docs/seedance-2-5)

## HaryAI 视频（HappyWan）

- Provider ID：`haryai-happywan`（影策里显示为「HaryAI 视频（HappyWan）」）。
- 能力：`video`。
- 默认 Base URL：`https://api.haryai.com`。
- 鉴权：`Authorization: Bearer <HaryAI API Key>`。
- 创建：`POST /api/v1/services/aigc/video-generation/video-synthesis`。
- 查询：`GET /api/v1/tasks/{{taskId}}`。

请求和响应沿用阿里云百炼 HappyWan 官方插件（`dashscope-happywan-video`），区别如下：

- 参考素材不要求公网 URL，影策本地的素材随请求内嵌发送。
- 模型名只有 `happywan`、`happywan-unlock`。
- 提示词必填，带参考素材时也一样。
- 没有指定 `reference_task_type` 时，按影策的视频编辑模式选择：视频续写是 `extend`；局部修改、元素替换、运镜调整和风格迁移是 `edit`；其他是 `auto`。`edit` 和 `extend` 的画幅固定为 `adaptive`，`edit` 的时长固定为 `-1`（跟随输入视频）。

### 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | HaryAI 的视频模型名，以渠道拉取的模型列表为准。 |
| `prompt` | string | 否 | `input.prompt` | 视频提示词，最多 25000 字符；带参考素材时也需要。 |
| `images` | media[] | 否 | `input.media[].type=first_frame/last_frame/reference_image` | 首帧、尾帧或参考图片，显式 role 决定类型。 |
| `videos` | media[] | 否 | `input.media[].type=reference_video` | 参考视频。 |
| `audios` | media[] | 否 | `input.media[].type=reference_audio` | 参考音频。 |
| `duration` | integer | 否 | `parameters.duration` | 输出时长秒数；不传使用智能时长 -1，传值时范围 2～45。 |
| `aspectRatio` | string | 否 | `parameters.ratio` | 画幅比例，默认 adaptive。 |
| `resolution` | string | 否 | `parameters.resolution` | 分辨率档位，默认 1080P。 |
| `generateAudio` | boolean | 否 | `parameters.audio` | 是否生成输出声轨；参考音频是输入素材，与开关无关。 |
| `watermark` | boolean | 否 | `parameters.watermark` | 水印开关，默认关闭。 |
| `providerOptions` | object | 否 | `provider-specific fields` | 插件命名空间内的厂商扩展字段。 |

### 扩展参数

以下字段位于 `providerOptions.haryai-happywan` 命名空间：`reference_task_type`（`auto`、`reference`、`edit` 或 `extend`）、`audio`、`return_last_frame`、`output_format`（`mp4` 或 `mov`）。

## HaryAI 视频（Wan）

- Provider ID：`haryai-wan`（影策里显示为「HaryAI 视频（Wan）」）。
- 能力：`video`。
- 默认 Base URL：`https://api.haryai.com`。
- 鉴权：`Authorization: Bearer <HaryAI API Key>`。
- 创建：`POST /api/v1/services/aigc/video-generation/video-synthesis`。
- 查询：`GET /api/v1/tasks/{{taskId}}`。

请求和响应与上面的 HappyWan 相同，区别如下：

- 模型名只有 `wan3.0-video`。
- 时长 2 到 30 秒，或 `-1`。参考图片最多 10 张，参考视频和参考音频各最多 5 段、15 秒。
- 没有 `reference_task_type`、`return_last_frame` 和 `output_format`。视频续写和视频编辑必须有参考视频，怎么改、怎么接着拍写在提示词里。
- 扩展参数位于 `providerOptions.haryai-wan` 命名空间：`audio`、`seed`（整数）、`prompt_extend`（布尔值）。

## HaryAI 视频（Kling）

- Provider ID：`haryai-kling-preview`（影策里显示为「HaryAI 视频（Kling）」）。
- 能力：`video`。
- 默认 Base URL：`https://api.haryai.com`。
- 鉴权：`Authorization: Bearer <HaryAI API Key>`。
- 创建：`POST /api/v3/contents/generations/tasks`。
- 查询：`GET /api/v3/contents/generations/tasks/{{taskId}}`。

模型名为 kling-4.5-preview-cn、kling-4.5-preview。提供提示词，可加首帧和尾帧。生成 480P 或 1080P 视频，时长 3 到 45 秒，两版都生成声音。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "haryai",
  "name": "HaryAI",
  "version": "1.3.1",
  "author": "HaryAI",
  "description": "通过 HaryAI 网关生成 Seedance、HappyWan、Wan 和 Kling 视频。参考素材以内嵌数据发送，不需要影策服务器能被公网访问。同一渠道里的对话和图片模型使用影策自带的 OpenAI 协议。",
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
        "id": "haryai-video",
        "videoReferences": {
          "layout": "content",
          "token": "参考图{n}",
          "dramaTailFrame": "reference-image"
        },
        "label": "HaryAI 视频（Seedance）",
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
        "baseUrl": "https://api.haryai.com",
        "detachedPolling": true,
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
            "description": "HaryAI 的视频模型名，以渠道拉取的模型列表为准。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "content[type=text].text",
            "description": "视频提示词，纯音频或纯素材任务可以省略。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=image_url]",
            "description": "最多 30 张，保留 first_frame、last_frame、reference_image role。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=video_url]",
            "description": "最多 10 个，role 固定为 reference_video。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=audio_url]",
            "description": "最多 10 个，role 固定为 reference_audio；Seedance 2.5 支持单独传入。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "输出画幅，缺省使用 adaptive。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "输出分辨率，缺省使用 720p。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "duration",
            "description": "输出秒数；缺省发送 -1 由模型选择。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "generate_audio",
            "description": "是否生成有声视频。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "watermark",
            "description": "是否添加 AI 生成水印。"
          },
          {
            "name": "omni_reference_task_type",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.haryai-video.omni_reference_task_type",
            "description": "全模态任务类型：auto、reference、edit 或 extend。"
          },
          {
            "name": "output_format",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.haryai-video.output_format",
            "description": "Seedance 2.5 输出格式：mp4 或 mov。"
          },
          {
            "name": "return_last_frame",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.haryai-video.return_last_frame",
            "description": "是否返回生成视频尾帧。"
          },
          {
            "name": "draft",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.haryai-video.draft",
            "description": "是否生成 480p 样片。"
          },
          {
            "name": "priority",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.haryai-video.priority",
            "description": "同一 Endpoint 内的任务优先级。"
          },
          {
            "name": "execution_expires_after",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.haryai-video.execution_expires_after",
            "description": "任务过期阈值，单位秒。"
          },
          {
            "name": "safety_identifier",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.haryai-video.safety_identifier",
            "description": "终端用户标识哈希。"
          }
        ],
        "requestBindings": [
          {
            "name": "ratio",
            "value": {
              "$if": {
                "condition": {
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
                      "$eq": [
                        {
                          "$len": {
                            "$ref": "request.images"
                          }
                        },
                        1
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.images.0.id"
                        },
                        "first-frame"
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.images.0.role"
                        },
                        "first_frame"
                      ]
                    }
                  ]
                },
                "then": "adaptive",
                "else": {
                  "$coalesce": [
                    {
                      "$ref": "request.aspectRatio"
                    },
                    "adaptive"
                  ]
                }
              }
            }
          }
        ],
        "validations": [
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                },
                30
              ]
            },
            "message": "Seedance 最多支持 30 张参考图片"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.videos"
                  }
                },
                10
              ]
            },
            "message": "Seedance 最多支持 10 个参考视频"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.audios"
                  }
                },
                10
              ]
            },
            "message": "Seedance 最多支持 10 个参考音频"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                    },
                    "edit"
                  ]
                },
                {
                  "$or": [
                    {
                      "$eq": [
                        {
                          "$ref": "request.duration"
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.duration"
                        },
                        -1
                      ]
                    },
                    {
                      "$and": [
                        {
                          "$gte": [
                            {
                              "$ref": "request.duration"
                            },
                            4
                          ]
                        },
                        {
                          "$lte": [
                            {
                              "$ref": "request.duration"
                            },
                            30
                          ]
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 时长应为 -1 或 4-30 秒"
          },
          {
            "assert": {
              "$lte": [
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
                            "$coalesce": [
                              {
                                "$ref": "media.role"
                              },
                              "reference_image"
                            ]
                          },
                          "first_frame"
                        ]
                      }
                    }
                  }
                },
                1
              ]
            },
            "message": "Seedance 最多一个首帧"
          },
          {
            "assert": {
              "$lte": [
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
                            "$coalesce": [
                              {
                                "$ref": "media.role"
                              },
                              "reference_image"
                            ]
                          },
                          "last_frame"
                        ]
                      }
                    }
                  }
                },
                1
              ]
            },
            "message": "Seedance 最多一个尾帧"
          },
          {
            "assert": {
              "$or": [
                {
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
                                "$coalesce": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  "reference_image"
                                ]
                              },
                              "last_frame"
                            ]
                          }
                        }
                      }
                    },
                    0
                  ]
                },
                {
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
                                "$coalesce": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  "reference_image"
                                ]
                              },
                              "first_frame"
                            ]
                          }
                        }
                      }
                    },
                    1
                  ]
                }
              ]
            },
            "message": "Seedance 尾帧必须同时提供首帧"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$add": [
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
                                "$coalesce": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  "reference_image"
                                ]
                              },
                              "first_frame"
                            ]
                          }
                        }
                      }
                    },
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
                                "$coalesce": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  "reference_image"
                                ]
                              },
                              "last_frame"
                            ]
                          }
                        }
                      }
                    },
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
                                "$coalesce": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  "reference_image"
                                ]
                              },
                              "reference_image"
                            ]
                          }
                        }
                      }
                    }
                  ]
                },
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                }
              ]
            },
            "message": "Seedance 图片 role 仅支持 first_frame、last_frame、reference_image"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$gt": [
                      {
                        "$add": [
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
                                      "$coalesce": [
                                        {
                                          "$ref": "media.role"
                                        },
                                        "reference_image"
                                      ]
                                    },
                                    "first_frame"
                                  ]
                                }
                              }
                            }
                          },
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
                                      "$coalesce": [
                                        {
                                          "$ref": "media.role"
                                        },
                                        "reference_image"
                                      ]
                                    },
                                    "last_frame"
                                  ]
                                }
                              }
                            }
                          }
                        ]
                      },
                      0
                    ]
                  }
                },
                {
                  "$and": [
                    {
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
                                    "$coalesce": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      "reference_image"
                                    ]
                                  },
                                  "reference_image"
                                ]
                              }
                            }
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
                    },
                    {
                      "$eq": [
                        {
                          "$len": {
                            "$ref": "request.audios"
                          }
                        },
                        0
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 首尾帧不能与全模态参考混用"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$gt": [
                      {
                        "$add": [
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
                                      "$coalesce": [
                                        {
                                          "$ref": "media.role"
                                        },
                                        "reference_image"
                                      ]
                                    },
                                    "first_frame"
                                  ]
                                }
                              }
                            }
                          },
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
                                      "$coalesce": [
                                        {
                                          "$ref": "media.role"
                                        },
                                        "reference_image"
                                      ]
                                    },
                                    "last_frame"
                                  ]
                                }
                              }
                            }
                          }
                        ]
                      },
                      0
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "bindings.ratio"
                    },
                    "adaptive"
                  ]
                }
              ]
            },
            "message": "Seedance 首尾帧仅支持 adaptive 比例"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$or": [
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                          },
                          "edit"
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                          },
                          "extend"
                        ]
                      }
                    ]
                  }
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
            "message": "Seedance edit/extend 必须提供参考视频"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                    },
                    "auto"
                  ]
                },
                [
                  "auto",
                  "reference",
                  "edit",
                  "extend"
                ]
              ]
            },
            "message": "Seedance 任务类型必须为 auto/reference/edit/extend"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.haryai-video.body"
                },
                null
              ]
            },
            "message": "Seedance 不支持扩展参数 body"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.haryai-video.seed"
                },
                null
              ]
            },
            "message": "Seedance 不支持扩展参数 seed"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.haryai-video.extra_body"
                },
                null
              ]
            },
            "message": "Seedance 不支持扩展参数 extra_body"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.haryai-video.service_tier"
                },
                null
              ]
            },
            "message": "Seedance 不支持扩展参数 service_tier"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.haryai-video.frames"
                },
                null
              ]
            },
            "message": "Seedance 不支持扩展参数 frames"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.haryai-video.camera_fixed"
                },
                null
              ]
            },
            "message": "Seedance 不支持扩展参数 camera_fixed"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v3/contents/generations/tasks",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "content": {
              "$concatArrays": [
                {
                  "$if": {
                    "condition": {
                      "$gt": [
                        {
                          "$len": {
                            "$ref": "request.prompt"
                          }
                        },
                        0
                      ]
                    },
                    "then": [
                      {
                        "type": "text",
                        "text": {
                          "$ref": "request.prompt"
                        }
                      }
                    ],
                    "else": []
                  }
                },
                {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "media",
                    "in": {
                      "type": "image_url",
                      "image_url": {
                        "url": {
                          "$coalesce": [
                            {
                              "$ref": "media.dataUrl"
                            },
                            {
                              "$ref": "media.value"
                            }
                          ]
                        }
                      },
                      "role": {
                        "$coalesce": [
                          {
                            "$ref": "media.role"
                          },
                          "reference_image"
                        ]
                      }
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
                    "as": "media",
                    "in": {
                      "type": "video_url",
                      "video_url": {
                        "url": {
                          "$coalesce": [
                            {
                              "$ref": "media.dataUrl"
                            },
                            {
                              "$ref": "media.value"
                            }
                          ]
                        }
                      },
                      "role": "reference_video"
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
                    "as": "media",
                    "in": {
                      "type": "audio_url",
                      "audio_url": {
                        "url": {
                          "$coalesce": [
                            {
                              "$ref": "media.dataUrl"
                            },
                            {
                              "$ref": "media.value"
                            }
                          ]
                        }
                      },
                      "role": "reference_audio"
                    }
                  }
                }
              ]
            },
            "ratio": {
              "$if": {
                "condition": {
                  "$or": [
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                        },
                        "edit"
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                        },
                        "extend"
                      ]
                    }
                  ]
                },
                "then": "adaptive",
                "else": {
                  "$ref": "bindings.ratio"
                }
              }
            },
            "resolution": {
              "$coalesce": [
                {
                  "$ref": "request.resolution"
                },
                "720p"
              ]
            },
            "duration": {
              "$if": {
                "condition": {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
                    },
                    "edit"
                  ]
                },
                "then": -1,
                "else": {
                  "$if": {
                    "condition": {
                      "$gt": [
                        {
                          "$ref": "request.duration"
                        },
                        0
                      ]
                    },
                    "then": {
                      "$ref": "request.duration"
                    },
                    "else": -1
                  }
                }
              }
            },
            "generate_audio": {
              "$ref": "request.generateAudio"
            },
            "watermark": {
              "$ref": "request.watermark"
            },
            "omni_reference_task_type": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.omni_reference_task_type"
              }
            },
            "output_format": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.output_format"
              }
            },
            "return_last_frame": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.return_last_frame"
              }
            },
            "draft": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.draft"
              }
            },
            "priority": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.priority"
              }
            },
            "execution_expires_after": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.execution_expires_after"
              }
            },
            "safety_identifier": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.haryai-video.safety_identifier"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/api/v3/contents/generations/tasks/{{taskId}}"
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
                "$ref": "response.content.video_url"
              },
              {
                "$ref": "response.content.file_url"
              },
              {
                "$ref": "response.video_url"
              },
              {
                "$ref": "response.output.video_url"
              },
              {
                "$ref": "response.data.video_url"
              },
              {
                "$ref": "response.url"
              }
            ]
          },
          "images": {
            "$coalesce": [
              {
                "$ref": "response.content.last_frame_url"
              },
              {
                "$ref": "response.last_frame_url"
              }
            ]
          },
          "usage": {
            "$ref": "response.usage"
          },
          "errorPaths": [
            "error.code"
          ],
          "resultEphemeral": true
        }
      },
      {
        "id": "haryai-happywan",
        "label": "HaryAI 视频（HappyWan）",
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
        "baseUrl": "https://api.haryai.com",
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "input-media",
          "token": "参考图{n}",
          "dramaTailFrame": "reference-image"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "HaryAI 的视频模型名，以渠道拉取的模型列表为准。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "input.prompt",
            "description": "视频提示词，最多 25000 字符；带参考素材时也需要。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "input.media[].type=first_frame/last_frame/reference_image",
            "description": "首帧、尾帧或参考图片，显式 role 决定类型。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "input.media[].type=reference_video",
            "description": "参考视频。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "input.media[].type=reference_audio",
            "description": "参考音频。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "parameters.duration",
            "description": "输出时长秒数；不传使用智能时长 -1，传值时范围 2～45。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "parameters.ratio",
            "description": "画幅比例，默认 adaptive。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "parameters.resolution",
            "description": "分辨率档位，默认 1080P。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "parameters.audio",
            "description": "是否生成输出声轨；参考音频是输入素材，与开关无关。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "parameters.watermark",
            "description": "水印开关，默认关闭。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "provider-specific fields",
            "description": "插件命名空间内的厂商扩展字段。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$in": [
                {
                  "$trim": {
                    "$ref": "request.model"
                  }
                },
                [
                  "happywan",
                  "happywan-unlock"
                ]
              ]
            },
            "message": "HappyWan · 模型名应为 happywan、happywan-unlock"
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
            "message": "HappyWan · 需要提示词，带参考素材时也需要"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$trim": {
                      "$ref": "request.prompt"
                    }
                  }
                },
                25000
              ]
            },
            "message": "HappyWan · 提示词不能超过 25000 字符"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$trim": {
                      "$ref": "request.resolution"
                    }
                  }
                },
                [
                  "",
                  "480p",
                  "720p",
                  "1080p"
                ]
              ]
            },
            "message": "HappyWan · resolution 仅支持 480P、720P、1080P"
          },
          {
            "assert": {
              "$in": [
                {
                  "$trim": {
                    "$ref": "request.aspectRatio"
                  }
                },
                [
                  "",
                  "adaptive",
                  "21:9",
                  "16:9",
                  "4:3",
                  "1:1",
                  "3:4",
                  "9:16"
                ]
              ]
            },
            "message": "HappyWan · 不支持该画幅比例"
          },
          {
            "assert": {
              "$or": [
                {
                  "$in": [
                    {
                      "$ref": "request.duration"
                    },
                    [
                      0,
                      -1
                    ]
                  ]
                },
                {
                  "$and": [
                    {
                      "$gte": [
                        {
                          "$ref": "request.duration"
                        },
                        2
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
                }
              ]
            },
            "message": "HappyWan · 输出时长须为 2～45 秒，或使用智能时长 -1"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "first_frame"
                        ]
                      }
                    }
                  }
                },
                1
              ]
            },
            "message": "HappyWan · 最多一个首帧"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "last_frame"
                        ]
                      }
                    }
                  }
                },
                1
              ]
            },
            "message": "HappyWan · 最多一个尾帧"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$in": [
                              {
                                "$coalesce": [
                                  {
                                    "$if": {
                                      "condition": {
                                        "$in": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          [
                                            "subject_reference",
                                            "style_reference"
                                          ]
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              "reference_voice"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.role"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "image"
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "video"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "audio"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.kind"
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
                {
                  "$eq": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$in": [
                              {
                                "$coalesce": [
                                  {
                                    "$if": {
                                      "condition": {
                                        "$in": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          [
                                            "subject_reference",
                                            "style_reference"
                                          ]
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              "reference_voice"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.role"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "image"
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "video"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "audio"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.kind"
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
                                "first_frame",
                                "last_frame"
                              ]
                            ]
                          }
                        }
                      }
                    },
                    {
                      "$len": {
                        "$ref": "request.inputs"
                      }
                    }
                  ]
                }
              ]
            },
            "message": "HappyWan · 首帧、尾帧不能与参考图片、参考视频或参考音频混用"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "reference_image"
                        ]
                      }
                    }
                  }
                },
                50
              ]
            },
            "message": "HappyWan · 参考图片上限为 50 张"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "reference_video"
                        ]
                      }
                    }
                  }
                },
                10
              ]
            },
            "message": "HappyWan · 参考视频上限为 10 段"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "reference_audio"
                        ]
                      }
                    }
                  }
                },
                10
              ]
            },
            "message": "HappyWan · 参考音频上限为 10 段"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$ref": "request.inputs"
                  }
                },
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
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
                            "first_frame",
                            "last_frame",
                            "reference_image",
                            "reference_video",
                            "reference_audio"
                          ]
                        ]
                      }
                    }
                  }
                }
              ]
            },
            "message": "HappyWan · 存在不支持的输入角色"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "image"
                            ]
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$coalesce": [
                                    {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "media.role"
                                            },
                                            [
                                              "subject_reference",
                                              "style_reference"
                                            ]
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.role"
                                                },
                                                "reference_voice"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$ref": "media.role"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "media.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.kind"
                                                },
                                                "video"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "media.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": {
                                                  "$ref": "media.kind"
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
                                  "first_frame",
                                  "last_frame",
                                  "reference_image"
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
            "message": "HappyWan · image 素材与所选角色不匹配"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "video"
                            ]
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$coalesce": [
                                    {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "media.role"
                                            },
                                            [
                                              "subject_reference",
                                              "style_reference"
                                            ]
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.role"
                                                },
                                                "reference_voice"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$ref": "media.role"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "media.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.kind"
                                                },
                                                "video"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "media.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": {
                                                  "$ref": "media.kind"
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
                                  "reference_video"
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
            "message": "HappyWan · video 素材与所选角色不匹配"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "audio"
                            ]
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$coalesce": [
                                    {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "media.role"
                                            },
                                            [
                                              "subject_reference",
                                              "style_reference"
                                            ]
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.role"
                                                },
                                                "reference_voice"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$ref": "media.role"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "media.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.kind"
                                                },
                                                "video"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "media.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": {
                                                  "$ref": "media.kind"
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
                                  "reference_audio"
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
            "message": "HappyWan · audio 素材与所选角色不匹配"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                        },
                        {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "request.operation"
                                },
                                "extend"
                              ]
                            },
                            "then": "extend",
                            "else": {
                              "$if": {
                                "condition": {
                                  "$in": [
                                    {
                                      "$ref": "request.operation"
                                    },
                                    [
                                      "inpaint",
                                      "replace_element",
                                      "camera_motion",
                                      "style_transfer"
                                    ]
                                  ]
                                },
                                "then": "edit",
                                "else": ""
                              }
                            }
                          }
                        }
                      ]
                    }
                  }
                },
                [
                  "",
                  "auto",
                  "reference",
                  "edit",
                  "extend"
                ]
              ]
            },
            "message": "HappyWan · reference_task_type 仅支持 auto、reference、edit 或 extend"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$lower": {
                        "$trim": {
                          "$coalesce": [
                            {
                              "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                            },
                            {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "request.operation"
                                    },
                                    "extend"
                                  ]
                                },
                                "then": "extend",
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "request.operation"
                                        },
                                        [
                                          "inpaint",
                                          "replace_element",
                                          "camera_motion",
                                          "style_transfer"
                                        ]
                                      ]
                                    },
                                    "then": "edit",
                                    "else": ""
                                  }
                                }
                              }
                            }
                          ]
                        }
                      }
                    },
                    "reference"
                  ]
                },
                {
                  "$gt": [
                    {
                      "$add": [
                        {
                          "$len": {
                            "$filter": {
                              "from": {
                                "$ref": "request.inputs"
                              },
                              "as": "media",
                              "where": {
                                "$eq": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$if": {
                                          "condition": {
                                            "$in": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              [
                                                "subject_reference",
                                                "style_reference"
                                              ]
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.role"
                                                  },
                                                  "reference_voice"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.role"
                                              }
                                            }
                                          }
                                        }
                                      },
                                      {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "image"
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "video"
                                                ]
                                              },
                                              "then": "reference_video",
                                              "else": {
                                                "$if": {
                                                  "condition": {
                                                    "$eq": [
                                                      {
                                                        "$ref": "media.kind"
                                                      },
                                                      "audio"
                                                    ]
                                                  },
                                                  "then": "reference_audio",
                                                  "else": {
                                                    "$ref": "media.kind"
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        }
                                      }
                                    ]
                                  },
                                  "reference_image"
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$len": {
                            "$filter": {
                              "from": {
                                "$ref": "request.inputs"
                              },
                              "as": "media",
                              "where": {
                                "$eq": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$if": {
                                          "condition": {
                                            "$in": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              [
                                                "subject_reference",
                                                "style_reference"
                                              ]
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.role"
                                                  },
                                                  "reference_voice"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.role"
                                              }
                                            }
                                          }
                                        }
                                      },
                                      {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "image"
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "video"
                                                ]
                                              },
                                              "then": "reference_video",
                                              "else": {
                                                "$if": {
                                                  "condition": {
                                                    "$eq": [
                                                      {
                                                        "$ref": "media.kind"
                                                      },
                                                      "audio"
                                                    ]
                                                  },
                                                  "then": "reference_audio",
                                                  "else": {
                                                    "$ref": "media.kind"
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        }
                                      }
                                    ]
                                  },
                                  "reference_video"
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$len": {
                            "$filter": {
                              "from": {
                                "$ref": "request.inputs"
                              },
                              "as": "media",
                              "where": {
                                "$eq": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$if": {
                                          "condition": {
                                            "$in": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              [
                                                "subject_reference",
                                                "style_reference"
                                              ]
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.role"
                                                  },
                                                  "reference_voice"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.role"
                                              }
                                            }
                                          }
                                        }
                                      },
                                      {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "image"
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "video"
                                                ]
                                              },
                                              "then": "reference_video",
                                              "else": {
                                                "$if": {
                                                  "condition": {
                                                    "$eq": [
                                                      {
                                                        "$ref": "media.kind"
                                                      },
                                                      "audio"
                                                    ]
                                                  },
                                                  "then": "reference_audio",
                                                  "else": {
                                                    "$ref": "media.kind"
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        }
                                      }
                                    ]
                                  },
                                  "reference_audio"
                                ]
                              }
                            }
                          }
                        }
                      ]
                    },
                    0
                  ]
                }
              ]
            },
            "message": "HappyWan · 参考生视频任务需要至少一项参考素材"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$lower": {
                        "$trim": {
                          "$coalesce": [
                            {
                              "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                            },
                            {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "request.operation"
                                    },
                                    "extend"
                                  ]
                                },
                                "then": "extend",
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "request.operation"
                                        },
                                        [
                                          "inpaint",
                                          "replace_element",
                                          "camera_motion",
                                          "style_transfer"
                                        ]
                                      ]
                                    },
                                    "then": "edit",
                                    "else": ""
                                  }
                                }
                              }
                            }
                          ]
                        }
                      }
                    },
                    "edit"
                  ]
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$eq": [
                              {
                                "$coalesce": [
                                  {
                                    "$if": {
                                      "condition": {
                                        "$in": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          [
                                            "subject_reference",
                                            "style_reference"
                                          ]
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              "reference_voice"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.role"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "image"
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "video"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "audio"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.kind"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "reference_video"
                            ]
                          }
                        }
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "HappyWan · 编辑任务必须包含参考视频"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$lower": {
                        "$trim": {
                          "$coalesce": [
                            {
                              "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                            },
                            {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "request.operation"
                                    },
                                    "extend"
                                  ]
                                },
                                "then": "extend",
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "request.operation"
                                        },
                                        [
                                          "inpaint",
                                          "replace_element",
                                          "camera_motion",
                                          "style_transfer"
                                        ]
                                      ]
                                    },
                                    "then": "edit",
                                    "else": ""
                                  }
                                }
                              }
                            }
                          ]
                        }
                      }
                    },
                    "extend"
                  ]
                },
                {
                  "$and": [
                    {
                      "$gt": [
                        {
                          "$len": {
                            "$ref": "request.inputs"
                          }
                        },
                        0
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$len": {
                            "$filter": {
                              "from": {
                                "$ref": "request.inputs"
                              },
                              "as": "media",
                              "where": {
                                "$eq": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$if": {
                                          "condition": {
                                            "$in": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              [
                                                "subject_reference",
                                                "style_reference"
                                              ]
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.role"
                                                  },
                                                  "reference_voice"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.role"
                                              }
                                            }
                                          }
                                        }
                                      },
                                      {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "image"
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "video"
                                                ]
                                              },
                                              "then": "reference_video",
                                              "else": {
                                                "$if": {
                                                  "condition": {
                                                    "$eq": [
                                                      {
                                                        "$ref": "media.kind"
                                                      },
                                                      "audio"
                                                    ]
                                                  },
                                                  "then": "reference_audio",
                                                  "else": {
                                                    "$ref": "media.kind"
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        }
                                      }
                                    ]
                                  },
                                  "reference_video"
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$len": {
                            "$ref": "request.inputs"
                          }
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "HappyWan · 延长任务只接受参考视频"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.haryai-happywan.output_format"
                        },
                        ""
                      ]
                    }
                  }
                },
                [
                  "",
                  "mp4",
                  "mov"
                ]
              ]
            },
            "message": "HappyWan · output_format 仅支持 mp4 或 mov"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v1/services/aigc/video-generation/video-synthesis",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "input": {
              "prompt": {
                "$omitEmpty": {
                  "$ref": "request.prompt"
                }
              },
              "media": {
                "$omitEmpty": {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.inputs"
                      }
                    },
                    "as": "media",
                    "in": {
                      "type": {
                        "$coalesce": [
                          {
                            "$if": {
                              "condition": {
                                "$in": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  [
                                    "subject_reference",
                                    "style_reference"
                                  ]
                                ]
                              },
                              "then": "reference_image",
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      "reference_voice"
                                    ]
                                  },
                                  "then": "reference_audio",
                                  "else": {
                                    "$ref": "media.role"
                                  }
                                }
                              }
                            }
                          },
                          {
                            "$if": {
                              "condition": {
                                "$eq": [
                                  {
                                    "$ref": "media.kind"
                                  },
                                  "image"
                                ]
                              },
                              "then": "reference_image",
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "video"
                                    ]
                                  },
                                  "then": "reference_video",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "audio"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.kind"
                                      }
                                    }
                                  }
                                }
                              }
                            }
                          }
                        ]
                      },
                      "url": {
                        "$coalesce": [
                          {
                            "$ref": "media.dataUrl"
                          },
                          {
                            "$ref": "media.value"
                          }
                        ]
                      }
                    }
                  }
                }
              }
            },
            "parameters": {
              "reference_task_type": {
                "$omitEmpty": {
                  "$lower": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                        },
                        {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "request.operation"
                                },
                                "extend"
                              ]
                            },
                            "then": "extend",
                            "else": {
                              "$if": {
                                "condition": {
                                  "$in": [
                                    {
                                      "$ref": "request.operation"
                                    },
                                    [
                                      "inpaint",
                                      "replace_element",
                                      "camera_motion",
                                      "style_transfer"
                                    ]
                                  ]
                                },
                                "then": "edit",
                                "else": ""
                              }
                            }
                          }
                        }
                      ]
                    }
                  }
                }
              },
              "resolution": {
                "$omitEmpty": {
                  "$upper": {
                    "$ref": "request.resolution"
                  }
                }
              },
              "ratio": {
                "$omitEmpty": {
                  "$if": {
                    "condition": {
                      "$in": [
                        {
                          "$lower": {
                            "$trim": {
                              "$coalesce": [
                                {
                                  "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                                },
                                {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "request.operation"
                                        },
                                        "extend"
                                      ]
                                    },
                                    "then": "extend",
                                    "else": {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "request.operation"
                                            },
                                            [
                                              "inpaint",
                                              "replace_element",
                                              "camera_motion",
                                              "style_transfer"
                                            ]
                                          ]
                                        },
                                        "then": "edit",
                                        "else": ""
                                      }
                                    }
                                  }
                                }
                              ]
                            }
                          }
                        },
                        [
                          "edit",
                          "extend"
                        ]
                      ]
                    },
                    "then": "adaptive",
                    "else": {
                      "$trim": {
                        "$ref": "request.aspectRatio"
                      }
                    }
                  }
                }
              },
              "duration": {
                "$omitEmpty": {
                  "$if": {
                    "condition": {
                      "$eq": [
                        {
                          "$lower": {
                            "$trim": {
                              "$coalesce": [
                                {
                                  "$ref": "request.providerOptions.haryai-happywan.reference_task_type"
                                },
                                {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "request.operation"
                                        },
                                        "extend"
                                      ]
                                    },
                                    "then": "extend",
                                    "else": {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "request.operation"
                                            },
                                            [
                                              "inpaint",
                                              "replace_element",
                                              "camera_motion",
                                              "style_transfer"
                                            ]
                                          ]
                                        },
                                        "then": "edit",
                                        "else": ""
                                      }
                                    }
                                  }
                                }
                              ]
                            }
                          }
                        },
                        "edit"
                      ]
                    },
                    "then": -1,
                    "else": {
                      "$if": {
                        "condition": {
                          "$eq": [
                            {
                              "$ref": "request.duration"
                            },
                            0
                          ]
                        },
                        "then": null,
                        "else": {
                          "$ref": "request.duration"
                        }
                      }
                    }
                  }
                }
              },
              "audio": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.haryai-happywan.audio"
                  },
                  {
                    "$ref": "request.generateAudio"
                  }
                ]
              },
              "return_last_frame": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.haryai-happywan.return_last_frame"
                }
              },
              "output_format": {
                "$omitEmpty": {
                  "$lower": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.haryai-happywan.output_format"
                        },
                        ""
                      ]
                    }
                  }
                }
              },
              "watermark": {
                "$ref": "request.watermark"
              }
            }
          },
          "headers": {
            "X-DashScope-Async": "enable"
          },
          "originPath": true
        },
        "poll": {
          "method": "GET",
          "path": "/api/v1/tasks/{{taskId}}",
          "intervalSeconds": 15,
          "originPath": true
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.output.task_id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$if": {
              "condition": {
                "$eq": [
                  {
                    "$lower": {
                      "$ref": "response.output.task_status"
                    }
                  },
                  "unknown"
                ]
              },
              "then": "failed",
              "else": {
                "$ref": "response.output.task_status"
              }
            }
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.message"
              },
              {
                "$ref": "response.output.message"
              },
              {
                "$if": {
                  "condition": {
                    "$eq": [
                      {
                        "$lower": {
                          "$ref": "response.output.task_status"
                        }
                      },
                      "unknown"
                    ]
                  },
                  "then": "HappyWan 任务不存在或已超过 24 小时查询有效期",
                  "else": null
                }
              }
            ]
          },
          "videos": {
            "$ref": "response.output.video_url"
          },
          "errorPaths": [
            "code",
            "output.code"
          ],
          "resultEphemeral": true,
          "usage": {
            "$ref": "response.usage"
          },
          "messagePaths": [
            "message",
            "output.message"
          ]
        }
      },
      {
        "id": "haryai-wan",
        "label": "HaryAI 视频（Wan）",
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
        "baseUrl": "https://api.haryai.com",
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "input-media",
          "token": "参考图{n}",
          "dramaTailFrame": "reference-image"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "HaryAI 的视频模型名，以渠道拉取的模型列表为准。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "input.prompt",
            "description": "视频提示词，最多 25000 字符；带参考素材时也需要。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "input.media[].type=first_frame/last_frame/reference_image",
            "description": "首帧、尾帧或参考图片，显式 role 决定类型。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "input.media[].type=reference_video",
            "description": "参考视频。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "input.media[].type=reference_audio",
            "description": "参考音频。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "parameters.duration",
            "description": "输出时长秒数；不传使用智能时长 -1，传值时范围 2～30。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "parameters.ratio",
            "description": "画幅比例，默认 adaptive。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "parameters.resolution",
            "description": "分辨率档位，默认 1080P。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "parameters.audio",
            "description": "是否生成输出声轨；参考音频是输入素材，与开关无关。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "parameters.watermark",
            "description": "水印开关，默认关闭。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "provider-specific fields",
            "description": "插件命名空间内的厂商扩展字段。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$in": [
                {
                  "$trim": {
                    "$ref": "request.model"
                  }
                },
                [
                  "wan3.0-video"
                ]
              ]
            },
            "message": "Wan 3.0 · 模型名应为 wan3.0-video"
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
            "message": "Wan 3.0 · 需要提示词，带参考素材时也需要"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$trim": {
                      "$ref": "request.prompt"
                    }
                  }
                },
                25000
              ]
            },
            "message": "Wan 3.0 · 提示词不能超过 25000 字符"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$trim": {
                      "$ref": "request.resolution"
                    }
                  }
                },
                [
                  "",
                  "480p",
                  "720p",
                  "1080p"
                ]
              ]
            },
            "message": "Wan 3.0 · resolution 仅支持 480P、720P、1080P"
          },
          {
            "assert": {
              "$in": [
                {
                  "$trim": {
                    "$ref": "request.aspectRatio"
                  }
                },
                [
                  "",
                  "adaptive",
                  "21:9",
                  "16:9",
                  "4:3",
                  "1:1",
                  "3:4",
                  "9:16"
                ]
              ]
            },
            "message": "Wan 3.0 · 不支持该画幅比例"
          },
          {
            "assert": {
              "$or": [
                {
                  "$in": [
                    {
                      "$ref": "request.duration"
                    },
                    [
                      0,
                      -1
                    ]
                  ]
                },
                {
                  "$and": [
                    {
                      "$gte": [
                        {
                          "$ref": "request.duration"
                        },
                        2
                      ]
                    },
                    {
                      "$lte": [
                        {
                          "$ref": "request.duration"
                        },
                        30
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Wan 3.0 · 输出时长须为 2～30 秒，或使用智能时长 -1"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "first_frame"
                        ]
                      }
                    }
                  }
                },
                1
              ]
            },
            "message": "Wan 3.0 · 最多一个首帧"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "last_frame"
                        ]
                      }
                    }
                  }
                },
                1
              ]
            },
            "message": "Wan 3.0 · 最多一个尾帧"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$in": [
                              {
                                "$coalesce": [
                                  {
                                    "$if": {
                                      "condition": {
                                        "$in": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          [
                                            "subject_reference",
                                            "style_reference"
                                          ]
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              "reference_voice"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.role"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "image"
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "video"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "audio"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.kind"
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
                {
                  "$eq": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$in": [
                              {
                                "$coalesce": [
                                  {
                                    "$if": {
                                      "condition": {
                                        "$in": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          [
                                            "subject_reference",
                                            "style_reference"
                                          ]
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              "reference_voice"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.role"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "image"
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "video"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "audio"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.kind"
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
                                "first_frame",
                                "last_frame"
                              ]
                            ]
                          }
                        }
                      }
                    },
                    {
                      "$len": {
                        "$ref": "request.inputs"
                      }
                    }
                  ]
                }
              ]
            },
            "message": "Wan 3.0 · 首帧、尾帧不能与参考图片、参考视频或参考音频混用"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "reference_image"
                        ]
                      }
                    }
                  }
                },
                10
              ]
            },
            "message": "Wan 3.0 · 参考图片上限为 10 张"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "reference_video"
                        ]
                      }
                    }
                  }
                },
                5
              ]
            },
            "message": "Wan 3.0 · 参考视频上限为 5 段"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$eq": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              }
                            ]
                          },
                          "reference_audio"
                        ]
                      }
                    }
                  }
                },
                5
              ]
            },
            "message": "Wan 3.0 · 参考音频上限为 5 段"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$ref": "request.inputs"
                  }
                },
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      [
                                        "subject_reference",
                                        "style_reference"
                                      ]
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          "reference_voice"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.role"
                                      }
                                    }
                                  }
                                }
                              },
                              {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "image"
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "video"
                                        ]
                                      },
                                      "then": "reference_video",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "audio"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.kind"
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
                            "first_frame",
                            "last_frame",
                            "reference_image",
                            "reference_video",
                            "reference_audio"
                          ]
                        ]
                      }
                    }
                  }
                }
              ]
            },
            "message": "Wan 3.0 · 存在不支持的输入角色"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "image"
                            ]
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$coalesce": [
                                    {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "media.role"
                                            },
                                            [
                                              "subject_reference",
                                              "style_reference"
                                            ]
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.role"
                                                },
                                                "reference_voice"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$ref": "media.role"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "media.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.kind"
                                                },
                                                "video"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "media.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": {
                                                  "$ref": "media.kind"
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
                                  "first_frame",
                                  "last_frame",
                                  "reference_image"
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
            "message": "Wan 3.0 · image 素材与所选角色不匹配"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "video"
                            ]
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$coalesce": [
                                    {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "media.role"
                                            },
                                            [
                                              "subject_reference",
                                              "style_reference"
                                            ]
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.role"
                                                },
                                                "reference_voice"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$ref": "media.role"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "media.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.kind"
                                                },
                                                "video"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "media.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": {
                                                  "$ref": "media.kind"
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
                                  "reference_video"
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
            "message": "Wan 3.0 · video 素材与所选角色不匹配"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$ref": "request.inputs"
                      },
                      "as": "media",
                      "where": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "audio"
                            ]
                          },
                          {
                            "$not": {
                              "$in": [
                                {
                                  "$coalesce": [
                                    {
                                      "$if": {
                                        "condition": {
                                          "$in": [
                                            {
                                              "$ref": "media.role"
                                            },
                                            [
                                              "subject_reference",
                                              "style_reference"
                                            ]
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.role"
                                                },
                                                "reference_voice"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$ref": "media.role"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "media.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": "reference_image",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "media.kind"
                                                },
                                                "video"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "media.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": {
                                                  "$ref": "media.kind"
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
                                  "reference_audio"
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
            "message": "Wan 3.0 · audio 素材与所选角色不匹配"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$in": [
                      {
                        "$ref": "request.operation"
                      },
                      [
                        "extend",
                        "inpaint",
                        "replace_element",
                        "camera_motion",
                        "style_transfer"
                      ]
                    ]
                  }
                },
                {
                  "$gt": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$eq": [
                              {
                                "$coalesce": [
                                  {
                                    "$if": {
                                      "condition": {
                                        "$in": [
                                          {
                                            "$ref": "media.role"
                                          },
                                          [
                                            "subject_reference",
                                            "style_reference"
                                          ]
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.role"
                                              },
                                              "reference_voice"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$ref": "media.role"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "image"
                                        ]
                                      },
                                      "then": "reference_image",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "media.kind"
                                              },
                                              "video"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "media.kind"
                                                  },
                                                  "audio"
                                                ]
                                              },
                                              "then": "reference_audio",
                                              "else": {
                                                "$ref": "media.kind"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "reference_video"
                            ]
                          }
                        }
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "Wan 3.0 · 视频续写和视频编辑必须包含参考视频"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v1/services/aigc/video-generation/video-synthesis",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "input": {
              "prompt": {
                "$omitEmpty": {
                  "$ref": "request.prompt"
                }
              },
              "media": {
                "$omitEmpty": {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.inputs"
                      }
                    },
                    "as": "media",
                    "in": {
                      "type": {
                        "$coalesce": [
                          {
                            "$if": {
                              "condition": {
                                "$in": [
                                  {
                                    "$ref": "media.role"
                                  },
                                  [
                                    "subject_reference",
                                    "style_reference"
                                  ]
                                ]
                              },
                              "then": "reference_image",
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.role"
                                      },
                                      "reference_voice"
                                    ]
                                  },
                                  "then": "reference_audio",
                                  "else": {
                                    "$ref": "media.role"
                                  }
                                }
                              }
                            }
                          },
                          {
                            "$if": {
                              "condition": {
                                "$eq": [
                                  {
                                    "$ref": "media.kind"
                                  },
                                  "image"
                                ]
                              },
                              "then": "reference_image",
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "media.kind"
                                      },
                                      "video"
                                    ]
                                  },
                                  "then": "reference_video",
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "media.kind"
                                          },
                                          "audio"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": {
                                        "$ref": "media.kind"
                                      }
                                    }
                                  }
                                }
                              }
                            }
                          }
                        ]
                      },
                      "url": {
                        "$coalesce": [
                          {
                            "$ref": "media.dataUrl"
                          },
                          {
                            "$ref": "media.value"
                          }
                        ]
                      }
                    }
                  }
                }
              }
            },
            "parameters": {
              "resolution": {
                "$omitEmpty": {
                  "$upper": {
                    "$ref": "request.resolution"
                  }
                }
              },
              "ratio": {
                "$omitEmpty": {
                  "$trim": {
                    "$ref": "request.aspectRatio"
                  }
                }
              },
              "duration": {
                "$omitEmpty": {
                  "$if": {
                    "condition": {
                      "$eq": [
                        {
                          "$ref": "request.duration"
                        },
                        0
                      ]
                    },
                    "then": null,
                    "else": {
                      "$ref": "request.duration"
                    }
                  }
                }
              },
              "audio": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.haryai-wan.audio"
                  },
                  {
                    "$ref": "request.generateAudio"
                  }
                ]
              },
              "watermark": {
                "$ref": "request.watermark"
              },
              "seed": {
                "$ref": "request.providerOptions.haryai-wan.seed"
              },
              "prompt_extend": {
                "$ref": "request.providerOptions.haryai-wan.prompt_extend"
              }
            }
          },
          "headers": {
            "X-DashScope-Async": "enable"
          },
          "originPath": true
        },
        "poll": {
          "method": "GET",
          "path": "/api/v1/tasks/{{taskId}}",
          "intervalSeconds": 15,
          "originPath": true
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.output.task_id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$if": {
              "condition": {
                "$eq": [
                  {
                    "$lower": {
                      "$ref": "response.output.task_status"
                    }
                  },
                  "unknown"
                ]
              },
              "then": "failed",
              "else": {
                "$ref": "response.output.task_status"
              }
            }
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.message"
              },
              {
                "$ref": "response.output.message"
              },
              {
                "$if": {
                  "condition": {
                    "$eq": [
                      {
                        "$lower": {
                          "$ref": "response.output.task_status"
                        }
                      },
                      "unknown"
                    ]
                  },
                  "then": "HappyWan 任务不存在或已超过 24 小时查询有效期",
                  "else": null
                }
              }
            ]
          },
          "videos": {
            "$ref": "response.output.video_url"
          },
          "errorPaths": [
            "code",
            "output.code"
          ],
          "resultEphemeral": true,
          "usage": {
            "$ref": "response.usage"
          },
          "messagePaths": [
            "message",
            "output.message"
          ]
        }
      },
      {
        "id": "haryai-kling-preview",
        "label": "HaryAI 视频（Kling）",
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
        "videoReferences": {
          "layout": "content",
          "token": "参考图{n}",
          "models": {
            "kling-4.5-preview-cn": 2,
            "kling-4.5-preview": 2
          }
        },
        "baseUrl": "https://api.haryai.com",
        "detachedPolling": true,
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
            "description": "HaryAI 的视频模型名，以渠道拉取的模型列表为准。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "content[type=text].text",
            "description": "视频提示词，纯音频或纯素材任务可以省略。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=image_url]",
            "description": "首帧，可再提供尾帧。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "输出画幅，缺省使用 adaptive。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "480p、1080p"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "duration",
            "description": "3 到 45 秒。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "watermark",
            "description": "是否添加 AI 生成水印。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$in": [
                {
                  "$ref": "request.model"
                },
                [
                  "kling-4.5-preview-cn",
                  "kling-4.5-preview"
                ]
              ]
            },
            "message": "Kling 模型名应为 kling-4.5-preview-cn、kling-4.5-preview。"
          },
          {
            "assert": {
              "$and": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "request.videos"
                      }
                    },
                    0
                  ]
                },
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "request.audios"
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "Kling 的参考素材是首帧和尾帧图片。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                },
                2
              ]
            },
            "message": "Kling 最多两张图：首帧和尾帧。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v3/contents/generations/tasks",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "content": {
              "$concatArrays": [
                {
                  "$if": {
                    "condition": {
                      "$gt": [
                        {
                          "$len": {
                            "$ref": "request.prompt"
                          }
                        },
                        0
                      ]
                    },
                    "then": [
                      {
                        "type": "text",
                        "text": {
                          "$ref": "request.prompt"
                        }
                      }
                    ],
                    "else": []
                  }
                },
                {
                  "$map": {
                    "from": {
                      "$sortByOrder": {
                        "$ref": "request.images"
                      }
                    },
                    "as": "media",
                    "in": {
                      "type": "image_url",
                      "image_url": {
                        "url": {
                          "$coalesce": [
                            {
                              "$ref": "media.dataUrl"
                            },
                            {
                              "$ref": "media.value"
                            }
                          ]
                        }
                      },
                      "role": {
                        "$if": {
                          "condition": {
                            "$in": [
                              {
                                "$ref": "media.role"
                              },
                              [
                                "first_frame",
                                "last_frame"
                              ]
                            ]
                          },
                          "then": {
                            "$ref": "media.role"
                          },
                          "else": {
                            "$if": {
                              "condition": {
                                "$eq": [
                                  {
                                    "$ref": "mediaIndex"
                                  },
                                  0
                                ]
                              },
                              "then": "first_frame",
                              "else": "last_frame"
                            }
                          }
                        }
                      }
                    }
                  }
                }
              ]
            },
            "ratio": {
              "$ref": "request.aspectRatio"
            },
            "resolution": {
              "$coalesce": [
                {
                  "$ref": "request.resolution"
                },
                "1080p"
              ]
            },
            "duration": {
              "$if": {
                "condition": {
                  "$gt": [
                    {
                      "$ref": "request.duration"
                    },
                    0
                  ]
                },
                "then": {
                  "$ref": "request.duration"
                },
                "else": -1
              }
            },
            "watermark": {
              "$ref": "request.watermark"
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/api/v3/contents/generations/tasks/{{taskId}}"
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
                "$ref": "response.content.video_url"
              },
              {
                "$ref": "response.content.file_url"
              },
              {
                "$ref": "response.video_url"
              },
              {
                "$ref": "response.output.video_url"
              },
              {
                "$ref": "response.data.video_url"
              },
              {
                "$ref": "response.url"
              }
            ]
          },
          "images": {
            "$coalesce": [
              {
                "$ref": "response.content.last_frame_url"
              },
              {
                "$ref": "response.last_frame_url"
              }
            ]
          },
          "usage": {
            "$ref": "response.usage"
          },
          "errorPaths": [
            "error.code"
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
