# DashScope HappyWan Video 接口字段

## 协议身份

- 插件 ID：`dashscope-happywan-video`。
- Provider ID：`dashscope-happywan-video`。
- 能力：`video`。
- 默认 Base URL：``。
- 鉴权驱动：`bearer`。
- 创建：`POST /api/v1/services/aigc/video-generation/video-synthesis`。
- 查询：`GET /api/v1/tasks/{{taskId}}`。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | 上游模型 ID，支持 happywan、happywan-prime 或 happywan-prime-us。 |
| `prompt` | string | 否 | `input.prompt` | 视频提示词，最多 25000 字符；与素材至少提供一项。 |
| `images` | media[] | 否 | `input.media[].type=first_frame/last_frame/reference_image` | 首帧、尾帧或参考图片，显式 role 决定类型。 |
| `videos` | media[] | 否 | `input.media[].type=reference_video` | 参考视频。 |
| `audios` | media[] | 否 | `input.media[].type=reference_audio` | 参考音频。 |
| `duration` | integer | 否 | `parameters.duration` | 输出时长秒数；不传使用智能时长 -1，传值时范围 2～45。 |
| `aspectRatio` | string | 否 | `parameters.ratio` | 画幅比例，默认 adaptive。 |
| `resolution` | string | 否 | `parameters.resolution` | 分辨率档位，默认 1080P。 |
| `generateAudio` | boolean | 否 | `parameters.audio` | 是否生成输出声轨；参考音频是输入素材，与开关无关。 |
| `watermark` | boolean | 否 | `parameters.watermark` | 水印开关，默认关闭。 |
| `providerOptions` | object | 否 | `provider-specific fields` | 插件命名空间内的厂商扩展字段。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/api/v1/services/aigc/video-generation/video-synthesis"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.input.prompt` | `{"$omitEmpty":{"$ref":"request.prompt"}}` |
| `create.body.input.media` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.inputs"}},"as":"media","in":{"type":{"$coalesce":[{"$if":{"condition":{"$in":[{"$ref":"media.role"},["subject_reference","style_reference"]]},"then":"reference_image","else":{"$if":{"condition":{"$eq":[{"$ref":"media.role"},"reference_voice"]},"then":"reference_audio","else":{"$ref":"media.role"}}}}},{"$if":{"condition":{"$eq":[{"$ref":"media.kind"},"image"]},"then":"reference_image","else":{"$if":{"condition":{"$eq":[{"$ref":"media.kind"},"video"]},"then":"reference_video","else":{"$if":{"condition":{"$eq":[{"$ref":"media.kind"},"audio"]},"then":"reference_audio","else":{"$ref":"media.kind"}}}}}}}]},"url":{"$ref":"media.value"}}}}}` |
| `create.body.parameters.reference_task_type` | `{"$omitEmpty":{"$lower":{"$trim":{"$coalesce":[{"$ref":"request.providerOptions.dashscope-happywan-video.reference_task_type"},""]}}}}` |
| `create.body.parameters.resolution` | `{"$omitEmpty":{"$upper":{"$ref":"request.resolution"}}}` |
| `create.body.parameters.ratio` | `{"$omitEmpty":{"$trim":{"$ref":"request.aspectRatio"}}}` |
| `create.body.parameters.duration` | `{"$omitEmpty":{"$if":{"condition":{"$eq":[{"$ref":"request.duration"},0]},"then":null,"else":{"$ref":"request.duration"}}}}` |
| `create.body.parameters.audio` | `{"$coalesce":[{"$ref":"request.providerOptions.dashscope-happywan-video.audio"},{"$ref":"request.generateAudio"}]}` |
| `create.body.parameters.return_last_frame` | `{"$omitEmpty":{"$ref":"request.providerOptions.dashscope-happywan-video.return_last_frame"}}` |
| `create.body.parameters.output_format` | `{"$omitEmpty":{"$lower":{"$trim":{"$coalesce":[{"$ref":"request.providerOptions.dashscope-happywan-video.output_format"},""]}}}}` |
| `create.body.parameters.watermark` | `{"$ref":"request.watermark"}` |
| `create.headers.X-DashScope-Async` | `"enable"` |
| `create.originPath` | `true` |
| `poll.method` | `"GET"` |
| `poll.path` | `"/api/v1/tasks/{{taskId}}"` |
| `poll.intervalSeconds` | `15` |
| `poll.originPath` | `true` |

## Provider 扩展键

- `providerOptions.dashscope-happywan-video.audio`
- `providerOptions.dashscope-happywan-video.output_format`
- `providerOptions.dashscope-happywan-video.reference_task_type`
- `providerOptions.dashscope-happywan-video.return_last_frame`

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.taskId` | `{"$coalesce":[{"$ref":"response.output.task_id"},{"$ref":"taskId"}]}` |
| `response.status` | `{"$if":{"condition":{"$eq":[{"$lower":{"$ref":"response.output.task_status"}},"unknown"]},"then":"failed","else":{"$ref":"response.output.task_status"}}}` |
| `response.message` | `{"$coalesce":[{"$ref":"response.error.message"},{"$ref":"response.message"},{"$ref":"response.output.message"},{"$if":{"condition":{"$eq":[{"$lower":{"$ref":"response.output.task_status"}},"unknown"]},"then":"HappyWan 任务不存在或已超过 24 小时查询有效期","else":null}}]}` |
| `response.videos` | `{"$ref":"response.output.video_url"}` |
| `response.errorPaths[0]` | `"code"` |
| `response.errorPaths[1]` | `"output.code"` |
| `response.resultEphemeral` | `true` |
| `response.usage` | `{"$ref":"response.usage"}` |
| `response.messagePaths[0]` | `"message"` |
| `response.messagePaths[1]` | `"output.message"` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

渠道 Base URL 必须填写已开通地域的业务空间专属 Endpoint，例如 `https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com`；模型、Endpoint 和 API Key 必须同地域，公共 dashscope.aliyuncs.com 不可用。

首帧、尾帧各最多 1 张，且与参考图片/视频/音频互斥；参考图片最多 50 张，参考视频和音频各最多 10 段、各自总时长不超过 45 秒。提示词最多 25000 字符，超出由上游截断。

`providerOptions.dashscope-happywan-video.reference_task_type` 可显式选择 auto/reference/edit/extend。编辑必须包含参考视频、ratio=adaptive、duration=-1；延长只接受参考视频且 ratio=adaptive；文生视频和图生视频保持 auto。`return_last_frame` 只在上游返回 `output.last_frame_url` 时产生额外静帧，不改变视频结果。

任务状态 UNKNOWN 终止为失败并提示 24 小时查询有效期；结果 URL 同样只有 24 小时，宿主持久化临时媒体。usage 保留输出时长、输入视频时长、fps、SR 和 ratio，不直接改写本地计费规则。

官方接口：[HappyWan 视频生成 API](https://help.aliyun.com/zh/model-studio/happywan-video-generation-api-reference)。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "dashscope-happywan-video",
  "name": "DashScope HappyWan Video",
  "version": "1.0.0",
  "author": "Alibaba Cloud / 影策",
  "description": "通过阿里云百炼 HappyWan 全能参考视频接口生成视频。渠道 Base URL 必须是模型所在地域的业务空间专属 Endpoint。",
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
        "id": "dashscope-happywan-video",
        "label": "DashScope HappyWan Video",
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
        "baseUrl": "",
        "requiresPublicMediaUrls": true,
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
            "description": "上游模型 ID，支持 happywan、happywan-prime 或 happywan-prime-us。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "input.prompt",
            "description": "视频提示词，最多 25000 字符；与素材至少提供一项。"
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
                  "happywan-prime",
                  "happywan-prime-us"
                ]
              ]
            },
            "message": "HappyWan · 仅支持 happywan、happywan-prime 或 happywan-prime-us"
          },
          {
            "assert": {
              "$or": [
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
                        "$ref": "request.inputs"
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "HappyWan · 需要提示词或输入素材"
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
              "$lte": [
                {
                  "$sum": {
                    "$map": {
                      "from": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "video"
                            ]
                          }
                        }
                      },
                      "as": "media",
                      "in": {
                        "$ref": "media.metadata.durationMs"
                      }
                    }
                  }
                },
                45000
              ]
            },
            "message": "HappyWan · 参考视频总时长不能超过 45 秒"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$sum": {
                    "$map": {
                      "from": {
                        "$filter": {
                          "from": {
                            "$ref": "request.inputs"
                          },
                          "as": "media",
                          "where": {
                            "$eq": [
                              {
                                "$ref": "media.kind"
                              },
                              "audio"
                            ]
                          }
                        }
                      },
                      "as": "media",
                      "in": {
                        "$ref": "media.metadata.durationMs"
                      }
                    }
                  }
                },
                45000
              ]
            },
            "message": "HappyWan · 参考音频总时长不能超过 45 秒"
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
                          "$ref": "request.providerOptions.dashscope-happywan-video.reference_task_type"
                        },
                        ""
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
                              "$ref": "request.providerOptions.dashscope-happywan-video.reference_task_type"
                            },
                            ""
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
                              "$ref": "request.providerOptions.dashscope-happywan-video.reference_task_type"
                            },
                            ""
                          ]
                        }
                      }
                    },
                    "edit"
                  ]
                },
                {
                  "$and": [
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
                    },
                    {
                      "$in": [
                        {
                          "$trim": {
                            "$ref": "request.aspectRatio"
                          }
                        },
                        [
                          "",
                          "adaptive"
                        ]
                      ]
                    },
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
                    }
                  ]
                }
              ]
            },
            "message": "HappyWan · 编辑任务必须包含参考视频，ratio 必须为 adaptive，duration 必须为 -1"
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
                              "$ref": "request.providerOptions.dashscope-happywan-video.reference_task_type"
                            },
                            ""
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
                    },
                    {
                      "$in": [
                        {
                          "$trim": {
                            "$ref": "request.aspectRatio"
                          }
                        },
                        [
                          "",
                          "adaptive"
                        ]
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "HappyWan · 延长任务只接受参考视频，ratio 必须为 adaptive"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.dashscope-happywan-video.output_format"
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
                        "$ref": "media.value"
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
                          "$ref": "request.providerOptions.dashscope-happywan-video.reference_task_type"
                        },
                        ""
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
                    "$ref": "request.providerOptions.dashscope-happywan-video.audio"
                  },
                  {
                    "$ref": "request.generateAudio"
                  }
                ]
              },
              "return_last_frame": {
                "$omitEmpty": {
                  "$ref": "request.providerOptions.dashscope-happywan-video.return_last_frame"
                }
              },
              "output_format": {
                "$omitEmpty": {
                  "$lower": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.providerOptions.dashscope-happywan-video.output_format"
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
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
