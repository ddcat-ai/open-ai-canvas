# Youkou 阿里云 Wan 3.0 接口字段

## 协议身份

- 插件 ID：`youkou-wan3-video`
- Provider ID：`youkou-wan3-video`
- 能力：`video`
- Base URL：`https://api.youkou.cc/v1`
- 鉴权：`Authorization: Bearer <apiKey>`
- 创建：`POST /videos`
- 查询：`GET /tasks/{task_id}`
- 内容：`GET /tasks/{task_id}/content`
- 上传：`POST /media/uploads`

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | Youkou API Key，由宿主加密保存 |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游字段 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 固定 `阿里云 Wan 3.0` |
| `prompt` | string | 是 | `prompt` | 视频提示词 |
| `images` | media[] | 否 | `input_images[].media_id` | 最多 10 张，先上传 |
| `videos` | media[] | 否 | `input_videos[].media_id` | 最多 5 条，先上传 |
| `audios` | media[] | 否 | `input_audios[].media_id` | 最多 5 条，先上传 |
| `duration` | integer | 否 | `seconds` | 2–30 秒 |
| `resolution` | string | 否 | `resolution` | `480P` / `720P` / `1080P` |
| `aspectRatio` | string | 否 | `aspect_ratio` | `adaptive` / `16:9` / `4:3` / `1:1` / `3:4` / `9:16` |

`size` 不发送：插件使用已公布的 `resolution` 和 `aspect_ratio` 扩展字段。

## 素材上传

插件对每个输入图片、视频、音频先调用一次：

```text
POST /media/uploads
Content-Type: multipart/form-data
file=<当前素材>
```

只有返回的顶层 `media_id` 才会写入创建请求。上传响应缺少 `media_id` 时不会继续创建任务。

## 创建

请求体只发送：

```json
{
  "model": "阿里云 Wan 3.0",
  "prompt": "...",
  "input_images": [{"media_id": "med_..."}],
  "seconds": 10,
  "resolution": "1080P",
  "aspect_ratio": "adaptive"
}
```

没有的素材数组、时长或规格会省略，不补默认值。请求带 `Idempotency-Key`，由宿主任务幂等键传入；创建返回 HTTP 202 时保存原任务 ID，不把 202 当作最终视频。

## 响应与结果

轮询：

```text
GET /tasks/{task_id}
```

状态映射：

- `queued` / `in_progress`：继续轮询；
- `completed`：读取 `GET /tasks/{task_id}/content` 下载视频；
- `failed`：保留原任务编号，不自动重新创建。

内容接口返回二进制视频；宿主负责持久化。平台合同没有公布取消接口，插件不声明取消。

## 限制

- 平台上传限制：图片 20MB、视频 256MB、音频 100MB，具体模型更严格时以模型合同为准；
- 参考视频/音频时长上限 15 秒；
- 参考图片最大边 8000；
- 不支持 `frame_rate`、`video_reference_frame_mode`、`generation_options`；
- 不支持外部 URL、路径或 Base64 作为参考素材；
- 价格未知时不得当作免费，必须从 `GET /pricing` 或后台价格档确认。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "youkou-wan3-video",
  "name": "Youkou 阿里云 Wan 3.0 视频",
  "version": "1.0.1",
  "author": "Youkou API / 影策",
  "description": "Youkou API 的阿里云 Wan 3.0 视频生成协议：上传参考素材后创建异步视频任务，轮询原任务并读取 content。",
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
        "label": "Youkou API Key",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "youkou-wan3-video",
        "label": "Youkou 阿里云 Wan 3.0",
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
        "baseUrl": "https://api.youkou.cc/v1",
        "requiresPublicMediaUrls": false,
        "idempotentCreate": true,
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
            "description": "固定使用目录原始 id：阿里云 Wan 3.0。不能替换成展示名或 public_model_id。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频提示词。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "input_images[].media_id",
            "description": "参考图片，最多 10 张；插件先上传到 /v1/media/uploads，再以 media_id 引用。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "input_videos[].media_id",
            "description": "参考视频，最多 5 条；插件先上传到 /v1/media/uploads，再以 media_id 引用。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "input_audios[].media_id",
            "description": "参考音频，最多 5 条；插件先上传到 /v1/media/uploads，再以 media_id 引用。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "seconds",
            "description": "视频时长，单位秒；未设置时省略，使用上游默认值。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "values": [
              "480P",
              "720P",
              "1080P"
            ],
            "mapping": "resolution",
            "description": "输出分辨率；未设置时省略，使用上游默认值。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "values": [
              "adaptive",
              "16:9",
              "4:3",
              "1:1",
              "3:4",
              "9:16"
            ],
            "mapping": "aspect_ratio",
            "description": "画面比例；未设置时省略，使用上游默认值。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.model"
                },
                "阿里云 Wan 3.0"
              ]
            },
            "message": "本插件只支持目录原始 id：阿里云 Wan 3.0"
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
            "message": "阿里云 Wan 3.0 最多支持 10 张参考图片"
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
            "message": "阿里云 Wan 3.0 最多支持 5 条参考视频"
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
            "message": "阿里云 Wan 3.0 最多支持 5 条参考音频"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$add": [
                    {
                      "$len": {
                        "$ref": "request.images"
                      }
                    },
                    {
                      "$len": {
                        "$ref": "request.videos"
                      }
                    },
                    {
                      "$len": {
                        "$ref": "request.audios"
                      }
                    }
                  ]
                },
                20
              ]
            },
            "message": "图片、视频、音频混合总数不能超过 20"
          },
          {
            "assert": {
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
            "message": "视频时长必须在 2 到 30 秒之间，或留空"
          }
        ],
        "upload": {
          "method": "POST",
          "path": "/media/uploads",
          "contentType": "multipart/form-data",
          "files": [
            {
              "name": "file",
              "source": {
                "$ref": "media"
              },
              "filename": {
                "$ref": "media.name"
              },
              "mimeType": {
                "$ref": "media.mimeType"
              }
            }
          ],
          "id": {
            "$ref": "response.media_id"
          },
          "kinds": [
            "image",
            "video",
            "audio"
          ]
        },
        "create": {
          "method": "POST",
          "path": "/videos",
          "contentType": "application/json",
          "headers": {
            "Idempotency-Key": {
              "$omitEmpty": {
                "$ref": "request.extra.idempotencyKey"
              }
            }
          },
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "prompt": {
              "$ref": "request.prompt"
            },
            "input_images": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.images"
                    }
                  },
                  "as": "media",
                  "in": {
                    "media_id": {
                      "$ref": "media.uploadId"
                    }
                  }
                }
              }
            },
            "input_videos": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.videos"
                    }
                  },
                  "as": "media",
                  "in": {
                    "media_id": {
                      "$ref": "media.uploadId"
                    }
                  }
                }
              }
            },
            "input_audios": {
              "$omitEmpty": {
                "$map": {
                  "from": {
                    "$sortByOrder": {
                      "$ref": "request.audios"
                    }
                  },
                  "as": "media",
                  "in": {
                    "media_id": {
                      "$ref": "media.uploadId"
                    }
                  }
                }
              }
            },
            "seconds": {
              "$omitEmpty": {
                "$ref": "request.duration"
              }
            },
            "resolution": {
              "$omitEmpty": {
                "$upper": {
                  "$ref": "request.resolution"
                }
              }
            },
            "aspect_ratio": {
              "$omitEmpty": {
                "$ref": "request.aspectRatio"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/tasks/{{taskId}}",
          "contentType": "application/json"
        },
        "result": {
          "method": "GET",
          "path": "/tasks/{{taskId}}/content"
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.id"
              },
              {
                "$ref": "response.task_id"
              }
            ]
          },
          "status": {
            "$coalesce": [
              {
                "$ref": "response.status"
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
                "$ref": "response.error"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "code"
          ],
          "resultKind": "video"
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
