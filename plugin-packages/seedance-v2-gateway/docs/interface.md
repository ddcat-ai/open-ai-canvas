# Seedance v2 网关 接口字段

## 协议身份

- 插件 ID：`seedance-v2-gateway`。
- Provider ID：`seedance-v2-gateway`。
- 能力：`video`。
- 默认 Base URL：`由渠道配置`。
- 鉴权驱动：`bearer`。
- 创建：`POST /v2/video/generate`。
- 查询：`GET /v2/video/tasks/{{taskId}}`。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 网关账户可用的 Seedance 模型 ID。 |
| `prompt` | string | 否 | `content[type=text].text` | 视频提示词。 |
| `images` | media[] | 否 | `content[type=image_url]` | 参考图、首帧或尾帧，按顺序编号。 |
| `videos` | media[] | 否 | `content[type=video_url]` | 参考视频，按顺序编号。 |
| `audios` | media[] | 否 | `content[type=audio_url]` | 参考音频，按顺序编号。 |
| `duration` | integer | 否 | `duration` | 输出时长秒数，支持 -1 智能时长。 |
| `aspectRatio` | string | 否 | `ratio` | 画幅比例。首帧或尾帧输入时使用 adaptive。 |
| `resolution` | string | 否 | `resolution` | 输出分辨率档位。 |
| `generateAudio` | boolean | 否 | `generate_audio` | 是否同步生成音频。 |
| `watermark` | boolean | 否 | `watermark` | 是否添加水印。 |
| `seed` | integer | 否 | `providerOptions.seedance-v2-gateway.seed` | 随机种子，范围为 -1 至 2147483647。 |
| `return_last_frame` | boolean | 否 | `providerOptions.seedance-v2-gateway.return_last_frame` | 是否返回最后一帧 PNG。 |
| `draft` | boolean | 否 | `providerOptions.seedance-v2-gateway.draft` | Seedance 2.5 是否生成 480p 样片。 |
| `draft_task_id` | string | 否 | `providerOptions.seedance-v2-gateway.draft_task_id` | Seedance 2.5 样片的 metadata.id。 |
| `omni_reference_task_type` | string | 否 | `providerOptions.seedance-v2-gateway.omni_reference_task_type` | Seedance 2.5 全能参考任务类型。 |
| `output_format` | string | 否 | `providerOptions.seedance-v2-gateway.output_format` | Seedance 2.5 输出格式：mp4 或 mov。 |
| `callback_url` | string | 否 | `providerOptions.seedance-v2-gateway.callback_url` | 任务状态变化时接收回调的公网 HTTPS 地址。 |
| `execution_expires_after` | integer | 否 | `providerOptions.seedance-v2-gateway.execution_expires_after` | 未完成任务的过期秒数，范围为 3600 至 259200。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/v2/video/generate"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.content` | `{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.providerOptions.seedance-v2-gateway.draft_task_id"}}},0]},"then":[{"type":"draft_task","draft_task":{"id":{"$ref":"bindings.draftTaskId"}}}],"else":{"$concatArrays":[{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.prompt"}}},0]},"then":[{"type":"text","text":{"$ref":"request.prompt"}}],"else":[]}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.images"}},"as":"media","in":{"type":"image_url","image_url":{"url":{"$ref":"media.value"}},"role":{"$coalesce":[{"$ref":"media.role"},"reference_image"]}}}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.videos"}},"as":"media","in":{"type":"video_url","video_url":{"url":{"$ref":"media.value"}},"role":"reference_video"}}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.audios"}},"as":"media","in":{"type":"audio_url","audio_url":{"url":{"$ref":"media.value"}},"role":"reference_audio"}}}]}}}` |
| `create.body.duration` | `{"$omitEmpty":{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.providerOptions.seedance-v2-gateway.draft_task_id"}}},0]},"then":null,"else":{"$ref":"request.duration"}}}}` |
| `create.body.resolution` | `{"$omitEmpty":{"$ref":"request.resolution"}}` |
| `create.body.ratio` | `{"$omitEmpty":{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.providerOptions.seedance-v2-gateway.draft_task_id"}}},0]},"then":null,"else":{"$ref":"bindings.ratio"}}}}` |
| `create.body.generate_audio` | `{"$omitEmpty":{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.providerOptions.seedance-v2-gateway.draft_task_id"}}},0]},"then":null,"else":{"$ref":"request.generateAudio"}}}}` |
| `create.body.watermark` | `{"$omitEmpty":{"$ref":"request.watermark"}}` |
| `create.body.seed` | `{"$omitEmpty":{"$ref":"request.providerOptions.seedance-v2-gateway.seed"}}` |
| `create.body.return_last_frame` | `{"$omitEmpty":{"$ref":"request.providerOptions.seedance-v2-gateway.return_last_frame"}}` |
| `create.body.draft` | `{"$omitEmpty":{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.providerOptions.seedance-v2-gateway.draft_task_id"}}},0]},"then":null,"else":{"$ref":"request.providerOptions.seedance-v2-gateway.draft"}}}}` |
| `create.body.omni_reference_task_type` | `{"$omitEmpty":{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.providerOptions.seedance-v2-gateway.draft_task_id"}}},0]},"then":null,"else":{"$ref":"request.providerOptions.seedance-v2-gateway.omni_reference_task_type"}}}}` |
| `create.body.output_format` | `{"$omitEmpty":{"$ref":"request.providerOptions.seedance-v2-gateway.output_format"}}` |
| `create.body.callback_url` | `{"$omitEmpty":{"$ref":"request.providerOptions.seedance-v2-gateway.callback_url"}}` |
| `create.body.execution_expires_after` | `{"$omitEmpty":{"$ref":"request.providerOptions.seedance-v2-gateway.execution_expires_after"}}` |
| `poll.method` | `"GET"` |
| `poll.path` | `"/v2/video/tasks/{{taskId}}"` |
| `poll.intervalSeconds` | `5` |

## Provider 扩展键

- `providerOptions.seedance-v2-gateway.callback_url`
- `providerOptions.seedance-v2-gateway.draft`
- `providerOptions.seedance-v2-gateway.draft_task_id`
- `providerOptions.seedance-v2-gateway.execution_expires_after`
- `providerOptions.seedance-v2-gateway.omni_reference_task_type`
- `providerOptions.seedance-v2-gateway.output_format`
- `providerOptions.seedance-v2-gateway.return_last_frame`
- `providerOptions.seedance-v2-gateway.seed`

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.taskId` | `{"$ref":"response.task.id"}` |
| `response.status` | `{"$coalesce":[{"$ref":"response.task.status"},"pending"]}` |
| `response.message` | `{"$coalesce":[{"$ref":"response.task.error.message"},{"$ref":"response.task.error"},{"$ref":"response.error.message"},{"$ref":"response.message"}]}` |
| `response.videos` | `{"$coalesce":[{"$ref":"response.task.outputs"},{"$ref":"response.task.metadata.content.video_url"},{"$ref":"response.task.metadata.content.file_url"}]}` |
| `response.images` | `{"$coalesce":[{"$ref":"response.task.last_frame_url"},{"$ref":"response.task.metadata.content.last_frame_url"}]}` |
| `response.usage` | `{"$coalesce":[{"$ref":"response.task.usage"},{"$ref":"response.task.metadata.usage"}]}` |
| `response.errorPaths[0]` | `"task.error"` |
| `response.errorPaths[1]` | `"error.message"` |
| `response.errorPaths[2]` | `"error.code"` |
| `response.resultEphemeral` | `true` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

提交和轮询走 Seedance 网关 /v2 接口；素材须为上游可直接下载的公网 HTTPS 文件直链。2.0 / fast / mini 最多 9 张图、3 个视频和 3 个音频，且不接受纯音频；2.5 最多 30 张图、10 个视频和 10 个音频，并支持纯音频。首尾帧与参考素材互斥。样片及 edit/extend 等参数通过 providerOptions 配置，详细规则以网关实际支持的模型和响应为准。视频和尾帧响应为 24 小时签名地址，由宿主立即下载保存。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "seedance-v2-gateway",
  "name": "Seedance v2 网关",
  "version": "1.0.0",
  "author": "Seedance API / 影策",
  "description": "适配 Seedance 网关 /v2/video/generate 与异步任务查询接口。",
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
        "id": "seedance-v2-gateway",
        "label": "Seedance v2 网关",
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
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "content",
          "token": "@Image{n}"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "网关账户可用的 Seedance 模型 ID。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "content[type=text].text",
            "description": "视频提示词。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=image_url]",
            "description": "参考图、首帧或尾帧，按顺序编号。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=video_url]",
            "description": "参考视频，按顺序编号。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=audio_url]",
            "description": "参考音频，按顺序编号。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "duration",
            "description": "输出时长秒数，支持 -1 智能时长。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "ratio",
            "description": "画幅比例。首帧或尾帧输入时使用 adaptive。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "resolution",
            "description": "输出分辨率档位。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "generate_audio",
            "description": "是否同步生成音频。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "watermark",
            "description": "是否添加水印。"
          },
          {
            "name": "seed",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.seed",
            "description": "随机种子，范围为 -1 至 2147483647。"
          },
          {
            "name": "return_last_frame",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.return_last_frame",
            "description": "是否返回最后一帧 PNG。"
          },
          {
            "name": "draft",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.draft",
            "description": "Seedance 2.5 是否生成 480p 样片。"
          },
          {
            "name": "draft_task_id",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.draft_task_id",
            "description": "Seedance 2.5 样片的 metadata.id。"
          },
          {
            "name": "omni_reference_task_type",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.omni_reference_task_type",
            "description": "Seedance 2.5 全能参考任务类型。"
          },
          {
            "name": "output_format",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.output_format",
            "description": "Seedance 2.5 输出格式：mp4 或 mov。"
          },
          {
            "name": "callback_url",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.callback_url",
            "description": "任务状态变化时接收回调的公网 HTTPS 地址。"
          },
          {
            "name": "execution_expires_after",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.seedance-v2-gateway.execution_expires_after",
            "description": "未完成任务的过期秒数，范围为 3600 至 259200。"
          }
        ],
        "requestBindings": [
          {
            "name": "ratio",
            "value": {
              "$if": {
                "condition": {
                  "$gt": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.images"
                            }
                          },
                          "as": "media",
                          "where": {
                            "$in": [
                              {
                                "$ref": "media.role"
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
          },
          {
            "name": "draftTaskId",
            "value": {
              "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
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
            "message": "请填写 Seedance 上游模型 ID"
          },
          {
            "assert": {
              "$or": [
                {
                  "$gt": [
                    {
                      "$len": {
                        "$trim": {
                          "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                        }
                      }
                    },
                    0
                  ]
                },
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
                  "$gt": [
                    {
                      "$len": {
                        "$ref": "request.videos"
                      }
                    },
                    0
                  ]
                },
                {
                  "$gt": [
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
            "message": "请填写视频提示词或添加参考素材"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                },
                {
                  "$if": {
                    "condition": {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
                      ]
                    },
                    "then": 30,
                    "else": 9
                  }
                }
              ]
            },
            "message": "Seedance 图片数量超过当前型号限制"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.videos"
                  }
                },
                {
                  "$if": {
                    "condition": {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
                      ]
                    },
                    "then": 10,
                    "else": 3
                  }
                }
              ]
            },
            "message": "Seedance 视频数量超过当前型号限制"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.audios"
                  }
                },
                {
                  "$if": {
                    "condition": {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
                      ]
                    },
                    "then": 10,
                    "else": 3
                  }
                }
              ]
            },
            "message": "Seedance 音频数量超过当前型号限制"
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
                        {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "request.model"
                                },
                                "doubao-seedance-2-5-260628-max"
                              ]
                            },
                            "then": 30,
                            "else": 15
                          }
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 时长应为 -1 或当前型号支持的 4 秒起始范围"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$sortByOrder": {
                          "$ref": "request.images"
                        }
                      },
                      "as": "media",
                      "where": {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$ref": "media.role"
                              },
                              "reference_image"
                            ]
                          },
                          [
                            "reference_image",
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
                    "$ref": "request.images"
                  }
                }
              ]
            },
            "message": "Seedance 图片 role 仅支持参考图、首帧和尾帧"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$sortByOrder": {
                          "$ref": "request.videos"
                        }
                      },
                      "as": "media",
                      "where": {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$ref": "media.role"
                              },
                              "reference_video"
                            ]
                          },
                          [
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
            "message": "Seedance 视频 role 仅支持参考视频"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$sortByOrder": {
                          "$ref": "request.audios"
                        }
                      },
                      "as": "media",
                      "where": {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$ref": "media.role"
                              },
                              "reference_audio"
                            ]
                          },
                          [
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
            "message": "Seedance 音频 role 仅支持参考音频或参考音色"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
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
                  }
                },
                1
              ]
            },
            "message": "Seedance 最多支持一个首帧"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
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
                  }
                },
                1
              ]
            },
            "message": "Seedance 最多支持一个尾帧"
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
              "$or": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$filter": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.images"
                            }
                          },
                          "as": "media",
                          "where": {
                            "$in": [
                              {
                                "$ref": "media.role"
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
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$len": {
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
            "message": "Seedance 首尾帧不能与全能参考素材混用"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.model"
                    },
                    "doubao-seedance-2-5-260628-max"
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
                },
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
            "message": "Seedance 2.0 不支持纯音频任务"
          },
          {
            "assert": {
              "$or": [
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
                        "$filter": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.images"
                            }
                          },
                          "as": "media",
                          "where": {
                            "$publicHttpsUrl": {
                              "$ref": "media.value"
                            }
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
                }
              ]
            },
            "message": "Seedance 参考图片须使用公网 HTTPS 文件直链"
          },
          {
            "assert": {
              "$or": [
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
                        "$filter": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.videos"
                            }
                          },
                          "as": "media",
                          "where": {
                            "$publicHttpsUrl": {
                              "$ref": "media.value"
                            }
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
                }
              ]
            },
            "message": "Seedance 参考视频须使用公网 HTTPS 文件直链"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$ref": "request.audios"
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
                            "$sortByOrder": {
                              "$ref": "request.audios"
                            }
                          },
                          "as": "media",
                          "where": {
                            "$publicHttpsUrl": {
                              "$ref": "media.value"
                            }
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
                }
              ]
            },
            "message": "Seedance 参考音频须使用公网 HTTPS 文件直链"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$trim": {
                          "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                        }
                      }
                    },
                    0
                  ]
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.model"
                    },
                    "doubao-seedance-2-5-260628-max"
                  ]
                }
              ]
            },
            "message": "样片升级仅支持 Seedance 2.5"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$len": {
                        "$trim": {
                          "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                        }
                      }
                    },
                    0
                  ]
                },
                {
                  "$and": [
                    {
                      "$eq": [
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
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.duration"
                        },
                        0
                      ]
                    },
                    {
                      "$in": [
                        {
                          "$lower": {
                            "$ref": "request.resolution"
                          }
                        },
                        [
                          "1080p",
                          "4k"
                        ]
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 样片升级仅接受 metadata.id 与 1080p 或 4k 成片分辨率"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$eq": [
                      {
                        "$ref": "request.providerOptions.seedance-v2-gateway.draft"
                      },
                      true
                    ]
                  }
                },
                {
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$lower": {
                            "$ref": "request.resolution"
                          }
                        },
                        "480p"
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 2.5 样片模式必须使用 480p"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.seedance-v2-gateway.omni_reference_task_type"
                        },
                        "auto"
                      ]
                    },
                    "auto"
                  ]
                },
                {
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
                      ]
                    },
                    {
                      "$in": [
                        {
                          "$coalesce": [
                            {
                              "$ref": "request.providerOptions.seedance-v2-gateway.omni_reference_task_type"
                            },
                            "auto"
                          ]
                        },
                        [
                          "reference",
                          "edit",
                          "extend"
                        ]
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "omni_reference_task_type 仅支持 Seedance 2.5 的 auto/reference/edit/extend"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$eq": [
                      {
                        "$coalesce": [
                          {
                            "$ref": "request.providerOptions.seedance-v2-gateway.omni_reference_task_type"
                          },
                          "auto"
                        ]
                      },
                      "edit"
                    ]
                  }
                },
                {
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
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
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "bindings.ratio"
                        },
                        "adaptive"
                      ]
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "request.duration"
                        },
                        -1
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 2.5 edit 必须提供参考视频、adaptive 比例和 -1 智能时长"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$eq": [
                      {
                        "$coalesce": [
                          {
                            "$ref": "request.providerOptions.seedance-v2-gateway.omni_reference_task_type"
                          },
                          "auto"
                        ]
                      },
                      "extend"
                    ]
                  }
                },
                {
                  "$and": [
                    {
                      "$eq": [
                        {
                          "$ref": "request.model"
                        },
                        "doubao-seedance-2-5-260628-max"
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
                    },
                    {
                      "$eq": [
                        {
                          "$ref": "bindings.ratio"
                        },
                        "adaptive"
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
                                {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "request.model"
                                        },
                                        "doubao-seedance-2-5-260628-max"
                                      ]
                                    },
                                    "then": 30,
                                    "else": 15
                                  }
                                }
                              ]
                            }
                          ]
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedance 2.5 extend 必须提供参考视频和 adaptive 比例"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v2/video/generate",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "content": {
              "$if": {
                "condition": {
                  "$gt": [
                    {
                      "$len": {
                        "$trim": {
                          "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                        }
                      }
                    },
                    0
                  ]
                },
                "then": [
                  {
                    "type": "draft_task",
                    "draft_task": {
                      "id": {
                        "$ref": "bindings.draftTaskId"
                      }
                    }
                  }
                ],
                "else": {
                  "$concatArrays": [
                    {
                      "$if": {
                        "condition": {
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
                              "$ref": "media.value"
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
                              "$ref": "media.value"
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
                              "$ref": "media.value"
                            }
                          },
                          "role": "reference_audio"
                        }
                      }
                    }
                  ]
                }
              }
            },
            "duration": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$trim": {
                            "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                          }
                        }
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
            "resolution": {
              "$omitEmpty": {
                "$ref": "request.resolution"
              }
            },
            "ratio": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$trim": {
                            "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                          }
                        }
                      },
                      0
                    ]
                  },
                  "then": null,
                  "else": {
                    "$ref": "bindings.ratio"
                  }
                }
              }
            },
            "generate_audio": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$trim": {
                            "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                          }
                        }
                      },
                      0
                    ]
                  },
                  "then": null,
                  "else": {
                    "$ref": "request.generateAudio"
                  }
                }
              }
            },
            "watermark": {
              "$omitEmpty": {
                "$ref": "request.watermark"
              }
            },
            "seed": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.seedance-v2-gateway.seed"
              }
            },
            "return_last_frame": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.seedance-v2-gateway.return_last_frame"
              }
            },
            "draft": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$trim": {
                            "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                          }
                        }
                      },
                      0
                    ]
                  },
                  "then": null,
                  "else": {
                    "$ref": "request.providerOptions.seedance-v2-gateway.draft"
                  }
                }
              }
            },
            "omni_reference_task_type": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$gt": [
                      {
                        "$len": {
                          "$trim": {
                            "$ref": "request.providerOptions.seedance-v2-gateway.draft_task_id"
                          }
                        }
                      },
                      0
                    ]
                  },
                  "then": null,
                  "else": {
                    "$ref": "request.providerOptions.seedance-v2-gateway.omni_reference_task_type"
                  }
                }
              }
            },
            "output_format": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.seedance-v2-gateway.output_format"
              }
            },
            "callback_url": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.seedance-v2-gateway.callback_url"
              }
            },
            "execution_expires_after": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.seedance-v2-gateway.execution_expires_after"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v2/video/tasks/{{taskId}}",
          "intervalSeconds": 5
        },
        "response": {
          "taskId": {
            "$ref": "response.task.id"
          },
          "status": {
            "$coalesce": [
              {
                "$ref": "response.task.status"
              },
              "pending"
            ]
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.task.error.message"
              },
              {
                "$ref": "response.task.error"
              },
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
                "$ref": "response.task.outputs"
              },
              {
                "$ref": "response.task.metadata.content.video_url"
              },
              {
                "$ref": "response.task.metadata.content.file_url"
              }
            ]
          },
          "images": {
            "$coalesce": [
              {
                "$ref": "response.task.last_frame_url"
              },
              {
                "$ref": "response.task.metadata.content.last_frame_url"
              }
            ]
          },
          "usage": {
            "$coalesce": [
              {
                "$ref": "response.task.usage"
              },
              {
                "$ref": "response.task.metadata.usage"
              }
            ]
          },
          "errorPaths": [
            "task.error",
            "error.message",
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
