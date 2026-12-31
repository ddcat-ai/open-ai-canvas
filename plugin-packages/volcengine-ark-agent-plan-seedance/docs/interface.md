# 火山方舟 Seedance Agent Plan 视频接口 接口字段

## 协议身份

- 插件 ID：`volcengine-ark-agent-plan-seedance`。
- Provider ID：`volcengine-ark-agent-plan-video`。
- 能力：`video`。
- 默认 Base URL：`https://ark.cn-beijing.volces.com`。
- 鉴权驱动：`bearer`。
- 创建：`POST /api/plan/v3/contents/generations/tasks`。
- 查询：`GET /api/plan/v3/contents/generations/tasks/{{taskId}}`。
- 取消：`DELETE /api/plan/v3/contents/generations/tasks/{{taskId}}`。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model` | Ark endpoint/model ID。 |
| `prompt` | string | 否 | `content[type=text].text` | 视频提示词；纯图生视频或纯参考素材任务可省略。 |
| `images` | media[] | 否 | `content[type=image_url]` | first_frame、last_frame、reference_image 等 role 原样映射。 |
| `videos` | media[] | 否 | `content[type=video_url]` | reference_video。 |
| `audios` | media[] | 否 | `content[type=audio_url]` | reference_audio/reference_voice。 |
| `aspectRatio` | string | 否 | `ratio` | 输出画幅，缺省使用 adaptive。 |
| `resolution` | string | 否 | `resolution` | 输出分辨率档位，缺省使用 720p。 |
| `duration` | integer | 否 | `duration` | 输出时长秒数，支持 -1 智能时长，缺省使用 5。 |
| `generateAudio` | boolean | 否 | `generate_audio` | 是否生成音频。 |
| `watermark` | boolean | 否 | `watermark` | 是否带水印。 |
| `seed` | integer | 否 | `providerOptions.volcengine-ark-agent-plan-video.seed` | 随机种子（-1 或正整数）。 |
| `camera_fixed` | boolean | 否 | `providerOptions.volcengine-ark-agent-plan-video.camera_fixed` | 是否固定机位。 |
| `frames` | integer | 否 | `providerOptions.volcengine-ark-agent-plan-video.frames` | 输出总帧数（满足 25 + 4n，传入时优先于默认时长）。 |
| `return_last_frame` | boolean | 否 | `providerOptions.volcengine-ark-agent-plan-video.return_last_frame` | 是否返回生成视频的无水印尾帧图。 |
| `web_search` | boolean | 否 | `providerOptions.volcengine-ark-agent-plan-video.web_search` | 是否启用联网搜索工具（映射为 tools=[{type:"web_search"}]）。 |
| `tools` | array | 否 | `providerOptions.volcengine-ark-agent-plan-video.tools` | 火山方舟工具列表（如 [{type:"web_search"}]）。 |
| `service_tier` | string | 否 | `providerOptions.volcengine-ark-agent-plan-video.service_tier` | 推理服务等级：default（在线实时）或 flex（离线闲时）。 |
| `execution_expires_after` | integer | 否 | `providerOptions.volcengine-ark-agent-plan-video.execution_expires_after` | 任务排队超时阈值，单位秒。 |
| `priority` | integer | 否 | `providerOptions.volcengine-ark-agent-plan-video.priority` | 同一 Endpoint 内的任务优先级。 |
| `safety_identifier` | string | 否 | `providerOptions.volcengine-ark-agent-plan-video.safety_identifier` | 终端用户安全标识哈希。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/api/plan/v3/contents/generations/tasks"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.content` | `{"$concatArrays":[{"$if":{"condition":{"$gt":[{"$len":{"$trim":{"$ref":"request.prompt"}}},0]},"then":[{"type":"text","text":{"$ref":"request.prompt"}}],"else":[]}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.images"}},"as":"media","in":{"type":"image_url","image_url":{"url":{"$ref":"media.value"}},"role":{"$coalesce":[{"$ref":"media.role"},"reference_image"]}}}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.videos"}},"as":"media","in":{"type":"video_url","video_url":{"url":{"$ref":"media.value"}},"role":{"$coalesce":[{"$ref":"media.role"},"reference_video"]}}}},{"$map":{"from":{"$sortByOrder":{"$ref":"request.audios"}},"as":"media","in":{"type":"audio_url","audio_url":{"url":{"$ref":"media.value"}},"role":{"$coalesce":[{"$ref":"media.role"},"reference_audio"]}}}}]}` |
| `create.body.ratio` | `{"$coalesce":[{"$ref":"request.aspectRatio"},"adaptive"]}` |
| `create.body.resolution` | `{"$lower":{"$coalesce":[{"$ref":"request.resolution"},"720p"]}}` |
| `create.body.duration` | `{"$omitEmpty":{"$if":{"condition":{"$or":[{"$eq":[{"$ref":"request.duration"},-1]},{"$eq":[{"$trim":{"$ref":"request.extra.videoSeconds"}},"-1"]},{"$eq":[{"$toInt":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.duration"}},-1]}]},"then":-1,"else":{"$if":{"condition":{"$gt":[{"$ref":"request.duration"},0]},"then":{"$ref":"request.duration"},"else":{"$if":{"condition":{"$gt":[{"$toInt":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.duration"}},0]},"then":{"$toInt":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.duration"}},"else":{"$if":{"condition":{"$gt":[{"$toInt":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.frames"}},0]},"then":null,"else":5}}}}}}}}}` |
| `create.body.frames` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.frames"}}` |
| `create.body.generate_audio` | `{"$ref":"request.generateAudio"}` |
| `create.body.watermark` | `{"$ref":"request.watermark"}` |
| `create.body.seed` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.seed"}}` |
| `create.body.camera_fixed` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.camera_fixed"}}` |
| `create.body.return_last_frame` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.return_last_frame"}}` |
| `create.body.tools` | `{"$omitEmpty":{"$coalesce":[{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.tools"},{"$if":{"condition":{"$eq":[{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.web_search"},true]},"then":[{"type":"web_search"}],"else":null}}]}}` |
| `create.body.service_tier` | `{"$omitEmpty":{"$lower":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.service_tier"}}}` |
| `create.body.execution_expires_after` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.execution_expires_after"}}` |
| `create.body.priority` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.priority"}}` |
| `create.body.safety_identifier` | `{"$omitEmpty":{"$ref":"request.providerOptions.volcengine-ark-agent-plan-video.safety_identifier"}}` |
| `poll.method` | `"GET"` |
| `poll.path` | `"/api/plan/v3/contents/generations/tasks/{{taskId}}"` |
| `cancel.method` | `"DELETE"` |
| `cancel.path` | `"/api/plan/v3/contents/generations/tasks/{{taskId}}"` |

## Provider 扩展键

- `providerOptions.volcengine-ark-agent-plan-video.camera_fixed`
- `providerOptions.volcengine-ark-agent-plan-video.duration`
- `providerOptions.volcengine-ark-agent-plan-video.execution_expires_after`
- `providerOptions.volcengine-ark-agent-plan-video.frames`
- `providerOptions.volcengine-ark-agent-plan-video.priority`
- `providerOptions.volcengine-ark-agent-plan-video.return_last_frame`
- `providerOptions.volcengine-ark-agent-plan-video.safety_identifier`
- `providerOptions.volcengine-ark-agent-plan-video.seed`
- `providerOptions.volcengine-ark-agent-plan-video.service_tier`
- `providerOptions.volcengine-ark-agent-plan-video.tools`
- `providerOptions.volcengine-ark-agent-plan-video.web_search`

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.taskId` | `{"$coalesce":[{"$ref":"response.id"},{"$ref":"response.task_id"},{"$ref":"response.data.id"},{"$ref":"taskId"}]}` |
| `response.status` | `{"$coalesce":[{"$ref":"response.status"},{"$ref":"response.data.status"},"pending"]}` |
| `response.message` | `{"$coalesce":[{"$ref":"response.error.message"},{"$ref":"response.message"},{"$ref":"response.fail_reason"}]}` |
| `response.videos` | `{"$coalesce":[{"$ref":"response.content.video_url"},{"$ref":"response.content.file_url"},{"$ref":"response.video_url"},{"$ref":"response.output.video_url"},{"$ref":"response.data.video_url"},{"$ref":"response.url"}]}` |
| `response.images` | `{"$coalesce":[{"$ref":"response.content.last_frame_url"},{"$ref":"response.last_frame_url"}]}` |
| `response.usage` | `{"$ref":"response.usage"}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.resultEphemeral` | `true` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

Agent Plan 专属接入：创建/查询/取消走 /api/plan/v3/contents/generations/tasks；请求体与官方 Seedance 协议一致，但必须使用 Agent Plan 专属 API Key 与 AFP 额度，不能与 /api/v3 官方 Key 混用。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "volcengine-ark-agent-plan-seedance",
  "name": "火山方舟 Seedance Agent Plan 视频接口",
  "version": "2.0.2",
  "author": "Volcengine / 影策",
  "description": "火山方舟 Agent Plan 专用 Seedance /api/plan/v3 视频生成接口，需要专用 API Key 和 AFP 额度；与普通 /api/v3 分开配置。",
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
        "id": "volcengine-ark-agent-plan-video",
        "label": "火山方舟 Seedance Agent Plan 视频接口",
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
        "baseUrl": "https://ark.cn-beijing.volces.com",
        "requiresPublicMediaUrls": true,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "videoReferences": {
          "layout": "content",
          "token": "参考图{n}"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "Ark endpoint/model ID。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": false,
            "mapping": "content[type=text].text",
            "description": "视频提示词；纯图生视频或纯参考素材任务可省略。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=image_url]",
            "description": "first_frame、last_frame、reference_image 等 role 原样映射。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=video_url]",
            "description": "reference_video。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "content[type=audio_url]",
            "description": "reference_audio/reference_voice。"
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
            "description": "输出分辨率档位，缺省使用 720p。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "duration",
            "description": "输出时长秒数，支持 -1 智能时长，缺省使用 5。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "required": false,
            "mapping": "generate_audio",
            "description": "是否生成音频。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "required": false,
            "mapping": "watermark",
            "description": "是否带水印。"
          },
          {
            "name": "seed",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.seed",
            "description": "随机种子（-1 或正整数）。"
          },
          {
            "name": "camera_fixed",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.camera_fixed",
            "description": "是否固定机位。"
          },
          {
            "name": "frames",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.frames",
            "description": "输出总帧数（满足 25 + 4n，传入时优先于默认时长）。"
          },
          {
            "name": "return_last_frame",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.return_last_frame",
            "description": "是否返回生成视频的无水印尾帧图。"
          },
          {
            "name": "web_search",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.web_search",
            "description": "是否启用联网搜索工具（映射为 tools=[{type:\"web_search\"}]）。"
          },
          {
            "name": "tools",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.tools",
            "description": "火山方舟工具列表（如 [{type:\"web_search\"}]）。"
          },
          {
            "name": "service_tier",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.service_tier",
            "description": "推理服务等级：default（在线实时）或 flex（离线闲时）。"
          },
          {
            "name": "execution_expires_after",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.execution_expires_after",
            "description": "任务排队超时阈值，单位秒。"
          },
          {
            "name": "priority",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.priority",
            "description": "同一 Endpoint 内的任务优先级。"
          },
          {
            "name": "safety_identifier",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.volcengine-ark-agent-plan-video.safety_identifier",
            "description": "终端用户安全标识哈希。"
          }
        ],
        "validations": [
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
                    0
                  ]
                }
              ]
            },
            "message": "Seedance 至少需要提供提示词或参考媒体"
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
            "message": "Seedance 最多支持 9 张参考图片"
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
            "message": "Seedance 最多支持 3 个参考视频"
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
            "message": "Seedance 最多支持 3 个参考音频"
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
                  "$gt": [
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
                        }
                      ]
                    },
                    0
                  ]
                }
              ]
            },
            "message": "Seedance 不支持纯音频或文本+音频，请同时添加参考图片或参考视频"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$coalesce": [
                      {
                        "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.service_tier"
                      },
                      "default"
                    ]
                  }
                },
                [
                  "default",
                  "flex"
                ]
              ]
            },
            "message": "Seedance service_tier 仅支持 default 或 flex"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/plan/v3/contents/generations/tasks",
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
                      "role": {
                        "$coalesce": [
                          {
                            "$ref": "media.role"
                          },
                          "reference_video"
                        ]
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
                    "as": "media",
                    "in": {
                      "type": "audio_url",
                      "audio_url": {
                        "url": {
                          "$ref": "media.value"
                        }
                      },
                      "role": {
                        "$coalesce": [
                          {
                            "$ref": "media.role"
                          },
                          "reference_audio"
                        ]
                      }
                    }
                  }
                }
              ]
            },
            "ratio": {
              "$coalesce": [
                {
                  "$ref": "request.aspectRatio"
                },
                "adaptive"
              ]
            },
            "resolution": {
              "$lower": {
                "$coalesce": [
                  {
                    "$ref": "request.resolution"
                  },
                  "720p"
                ]
              }
            },
            "duration": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$or": [
                      {
                        "$eq": [
                          {
                            "$ref": "request.duration"
                          },
                          -1
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$trim": {
                              "$ref": "request.extra.videoSeconds"
                            }
                          },
                          "-1"
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$toInt": {
                              "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.duration"
                            }
                          },
                          -1
                        ]
                      }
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
                      "else": {
                        "$if": {
                          "condition": {
                            "$gt": [
                              {
                                "$toInt": {
                                  "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.duration"
                                }
                              },
                              0
                            ]
                          },
                          "then": {
                            "$toInt": {
                              "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.duration"
                            }
                          },
                          "else": {
                            "$if": {
                              "condition": {
                                "$gt": [
                                  {
                                    "$toInt": {
                                      "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.frames"
                                    }
                                  },
                                  0
                                ]
                              },
                              "then": null,
                              "else": 5
                            }
                          }
                        }
                      }
                    }
                  }
                }
              }
            },
            "frames": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.frames"
              }
            },
            "generate_audio": {
              "$ref": "request.generateAudio"
            },
            "watermark": {
              "$ref": "request.watermark"
            },
            "seed": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.seed"
              }
            },
            "camera_fixed": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.camera_fixed"
              }
            },
            "return_last_frame": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.return_last_frame"
              }
            },
            "tools": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.tools"
                  },
                  {
                    "$if": {
                      "condition": {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.web_search"
                          },
                          true
                        ]
                      },
                      "then": [
                        {
                          "type": "web_search"
                        }
                      ],
                      "else": null
                    }
                  }
                ]
              }
            },
            "service_tier": {
              "$omitEmpty": {
                "$lower": {
                  "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.service_tier"
                }
              }
            },
            "execution_expires_after": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.execution_expires_after"
              }
            },
            "priority": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.priority"
              }
            },
            "safety_identifier": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.volcengine-ark-agent-plan-video.safety_identifier"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/api/plan/v3/contents/generations/tasks/{{taskId}}"
        },
        "cancel": {
          "method": "DELETE",
          "path": "/api/plan/v3/contents/generations/tasks/{{taskId}}"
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
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
