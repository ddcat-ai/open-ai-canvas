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
| `model` | string | 是 | `model` | seedance2.0-fast（db渠道） 或 seedance2.0-mini（极速特价）。 |
| `prompt` | string | 是 | `prompt` | 视频提示词。Mini 最多 10000 字。 |
| `aspectRatio` | string | 否 | `metadata.ratio` | 可选 16:9、9:16、1:1、4:3、3:4、21:9，省略时使用 16:9。 |
| `duration` | integer | 否 | `metadata.duration` | 固定 15 秒。 |
| `resolution` | string | 否 | `metadata.resolution` | 固定 720p。 |
| `images` | media[] | 否 | `metadata.referenceImages` | 最多 9 张普通参考图，按顺序编号。 |
| `videos` | media[] | 否 | `metadata.referenceVideos` | 仅 Mini，最多 3 段，合计不超过 15 秒。 |
| `audios` | media[] | 否 | `metadata.referenceAudios` | 仅 Mini，最多 3 段，须搭配参考图或参考视频。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/v1/videos"` |
| `create.contentType` | `"application/json"` |
| `create.body.model` | `{"$ref":"request.model"}` |
| `create.body.prompt` | `{"$ref":"request.prompt"}` |
| `create.body.metadata.duration` | `15` |
| `create.body.metadata.ratio` | `{"$coalesce":[{"$ref":"request.output.aspectRatio"},"16:9"]}` |
| `create.body.metadata.resolution` | `"720p"` |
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

Fast DB 支持文生与参考图生成。Mini 另支持参考视频和带视觉参考的音频。宿主校验已知的参考视频时长，只有直链且缺少时长信息时，由漫创核验实际总长。参考素材通过公网 HTTPS 文件直链发送。短剧续接时，上一段尾帧占一个普通参考图名额。宿主用创建回执中的任务号和同一渠道凭据每 5 秒查询一次，取得结果后保存视频。[漫创模型接口文档](https://api.manchuangai.com/docs/)

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "manchuang-seedance",
  "name": "漫创 Seedance",
  "version": "1.0.0",
  "author": "漫创 AI / 影策",
  "description": "漫创 Seedance 2.0 Fast（db渠道）与 Mini（极速特价）视频生成。",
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
        "videoModes": {
          "seedance2.0-fast（db渠道）": {
            "text_to_video": {
              "maxImages": 0,
              "inputRoles": [],
              "ratios": [
                "16:9",
                "9:16",
                "1:1",
                "4:3",
                "3:4",
                "21:9"
              ]
            },
            "reference_to_video": {
              "maxImages": 9,
              "inputRoles": [
                "reference_image"
              ],
              "ratios": [
                "16:9",
                "9:16",
                "1:1",
                "4:3",
                "3:4",
                "21:9"
              ]
            }
          },
          "seedance2.0-mini（极速特价）": {
            "text_to_video": {
              "maxImages": 0,
              "inputRoles": [],
              "ratios": [
                "16:9",
                "9:16",
                "1:1",
                "4:3",
                "3:4",
                "21:9"
              ]
            },
            "reference_to_video": {
              "maxImages": 9,
              "inputRoles": [
                "reference_image",
                "reference_video",
                "reference_audio"
              ],
              "ratios": [
                "16:9",
                "9:16",
                "1:1",
                "4:3",
                "3:4",
                "21:9"
              ]
            }
          }
        },
        "videoOutputs": {
          "seedance2.0-fast（db渠道）": {
            "resolutions": [
              "720p"
            ],
            "minSeconds": 15,
            "maxSeconds": 15,
            "generateAudio": false
          },
          "seedance2.0-mini（极速特价）": {
            "resolutions": [
              "720p"
            ],
            "minSeconds": 15,
            "maxSeconds": 15,
            "generateAudio": false
          }
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "description": "seedance2.0-fast（db渠道） 或 seedance2.0-mini（极速特价）。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "视频提示词。Mini 最多 10000 字。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "metadata.ratio",
            "description": "可选 16:9、9:16、1:1、4:3、3:4、21:9，省略时使用 16:9。"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "metadata.duration",
            "description": "固定 15 秒。"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "metadata.resolution",
            "description": "固定 720p。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "metadata.referenceImages",
            "description": "最多 9 张普通参考图，按顺序编号。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "required": false,
            "mapping": "metadata.referenceVideos",
            "description": "仅 Mini，最多 3 段，合计不超过 15 秒。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "required": false,
            "mapping": "metadata.referenceAudios",
            "description": "仅 Mini，最多 3 段，须搭配参考图或参考视频。"
          }
        ],
        "requestBindings": [
          {
            "name": "operation",
            "value": {
              "$if": {
                "condition": {
                  "$gt": [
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
                    },
                    0
                  ]
                },
                "then": "reference_to_video",
                "else": "text_to_video"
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
              "$or": [
                {
                  "$not": {
                    "$eq": [
                      {
                        "$ref": "request.model"
                      },
                      "seedance2.0-mini（极速特价）"
                    ]
                  }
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
            "message": "漫创 Mini 提示词最多 10000 字"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "request.operation"
                    },
                    "text_to_video"
                  ]
                },
                {
                  "$eq": [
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
                    },
                    0
                  ]
                }
              ]
            },
            "message": "携带参考素材时请选择参考生视频"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "request.operation"
                    },
                    "reference_to_video"
                  ]
                },
                {
                  "$gt": [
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
                    },
                    0
                  ]
                }
              ]
            },
            "message": "漫创参考生视频至少需要一项参考素材"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.model"
                    },
                    "seedance2.0-mini（极速特价）"
                  ]
                },
                {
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
                }
              ]
            },
            "message": "漫创 Fast DB 只接受参考图片"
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
            "message": "漫创 Seedance 只接受普通参考图，请移除首尾帧或其他图片角色"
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
            "message": "漫创 Mini 只接受普通参考视频"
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
            "message": "漫创 Mini 只接受参考音频"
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
            "message": "漫创 Mini 最多接受 3 段参考视频"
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
                            "$ref": "request.videos"
                          },
                          "as": "item",
                          "where": {
                            "$gt": [
                              {
                                "$ref": "item.metadata.durationMs"
                              },
                              0
                            ]
                          }
                        }
                      },
                      "as": "item",
                      "in": {
                        "$ref": "item.metadata.durationMs"
                      }
                    }
                  }
                },
                15000
              ]
            },
            "message": "漫创 Mini 参考视频合计时长不能超过 15 秒"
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
            "message": "漫创 Mini 最多接受 3 段参考音频"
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
            "message": "漫创 Mini 的参考音频须搭配参考图或参考视频"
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
              "duration": 15,
              "ratio": {
                "$coalesce": [
                  {
                    "$ref": "request.output.aspectRatio"
                  },
                  "16:9"
                ]
              },
              "resolution": "720p",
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
