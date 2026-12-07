# MAGI-2 TD 视频协议

配置项 `apiKey` 用于 Bearer 鉴权。创建、查状态和取产物均带 `Authorization: Bearer <API_KEY>` 和 `X-TD-Contract: td.video.v1`。

| 步骤 | 请求 | 响应字段 |
| --- | --- | --- |
| 创建 | `POST /v1/videos` | `id` 或 `task_id` |
| 查状态 | `GET /v1/tasks/{id}` | `status`、`error.message` |
| 取产物 | `GET /v1/tasks/{id}/artifacts` | `artifacts[].content_url`，兼容 `legacy_content_url` |

创建请求用 JSON，提交顶层 `model`、`prompt`、`duration`、`ratio`、`resolution`、`mode`。有素材时通过 `input.media` 提交 `{type,url}`，保持画布素材顺序。无需传 `parameters`。

| 模式 | 素材要求 |
| --- | --- |
| `text_to_video` | 无素材 |
| `image_to_video` | 1 张 `reference_image` |
| `first_last_frame` | 1 张 `first_frame` 和 1 张 `last_frame` |
| `multi_ref` | 至少 1 项，总数最多 20 项。参考图最多 10 张，参考视频最多 5 段，参考音频最多 5 段 |

`queued`、`processing` 或 `unknown` 时继续查询同一个任务。`succeeded` 后获取产物，`failed` 和 `cancelled` 时停止。影策下载产物时仅向渠道同源地址发送渠道凭据。

[模型文档](https://ai.tack2ai.cn/developer-docs?model=MAGI-2) · [任务与产物文档](https://ai.tack2ai.cn/developer-docs#tasks)

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "tack2ai-magi2-video",
  "name": "源点动力 MAGI-2",
  "version": "1.0.0",
  "author": "影策",
  "description": "MAGI-2 视频生成，使用源点动力 TD 公共协议。",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "源点动力 API Key",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "tack2ai-magi2-video",
        "label": "源点动力 MAGI-2（TD）",
        "vendor": "源点动力",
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
        "baseUrl": "https://ai.tack2ai.cn",
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "requiresPublicMediaUrls": true,
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "mapping": "model",
            "description": "固定为 MAGI-2。"
          },
          {
            "name": "prompt",
            "type": "string",
            "mapping": "prompt",
            "description": "必填，最长 30000 个字符。"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "duration",
            "description": "4–30 秒，默认 5 秒。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "mapping": "ratio",
            "description": "默认 16:9。可选 16:9、1:1、21:9、3:4、4:3、9:16。"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "resolution",
            "description": "默认 1080p。可选 1080p、480p、720p。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "mapping": "tack2ai-magi2-video",
            "description": "可选 mode，支持 text_to_video、image_to_video、first_last_frame、multi_ref。未设置时按输入素材推断。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.model"
                },
                "MAGI-2"
              ]
            },
            "message": "模型 ID 必须为 MAGI-2。"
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
                    30000
                  ]
                }
              ]
            },
            "message": "提示词须包含 1–30000 个字符。"
          },
          {
            "assert": {
              "$and": [
                {
                  "$gte": [
                    {
                      "$coalesce": [
                        {
                          "$omitEmpty": {
                            "$ref": "request.output.duration"
                          }
                        },
                        5
                      ]
                    },
                    4
                  ]
                },
                {
                  "$lte": [
                    {
                      "$coalesce": [
                        {
                          "$omitEmpty": {
                            "$ref": "request.output.duration"
                          }
                        },
                        5
                      ]
                    },
                    30
                  ]
                }
              ]
            },
            "message": "MAGI-2 时长须为 4–30 秒。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$omitEmpty": {
                        "$ref": "request.output.aspectRatio"
                      }
                    },
                    "16:9"
                  ]
                },
                [
                  "16:9",
                  "1:1",
                  "21:9",
                  "3:4",
                  "4:3",
                  "9:16"
                ]
              ]
            },
            "message": "MAGI-2 不支持所选宽高比。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$coalesce": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.output.resolution"
                        }
                      },
                      "1080p"
                    ]
                  }
                },
                [
                  "1080p",
                  "480p",
                  "720p"
                ]
              ]
            },
            "message": "MAGI-2 仅支持 480p、720p、1080p。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$omitEmpty": {
                        "$ref": "request.providerOptions.tack2ai-magi2-video.mode"
                      }
                    },
                    {
                      "$if": {
                        "condition": {
                          "$eq": [
                            {
                              "$len": {
                                "$map": {
                                  "from": {
                                    "$sortByOrder": {
                                      "$ref": "request.inputs"
                                    }
                                  },
                                  "as": "item",
                                  "in": {
                                    "type": {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$ref": "item.kind"
                                            },
                                            "image"
                                          ]
                                        },
                                        "then": {
                                          "$if": {
                                            "condition": {
                                              "$in": [
                                                {
                                                  "$ref": "item.role"
                                                },
                                                [
                                                  "first_frame",
                                                  "last_frame"
                                                ]
                                              ]
                                            },
                                            "then": {
                                              "$ref": "item.role"
                                            },
                                            "else": "reference_image"
                                          }
                                        },
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "item.kind"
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
                                                      "$ref": "item.kind"
                                                    },
                                                    "audio"
                                                  ]
                                                },
                                                "then": "reference_audio",
                                                "else": "unsupported"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    },
                                    "url": {
                                      "$ref": "item.url"
                                    }
                                  }
                                }
                              }
                            },
                            0
                          ]
                        },
                        "then": "text_to_video",
                        "else": {
                          "$if": {
                            "condition": {
                              "$and": [
                                {
                                  "$eq": [
                                    {
                                      "$len": {
                                        "$map": {
                                          "from": {
                                            "$sortByOrder": {
                                              "$ref": "request.inputs"
                                            }
                                          },
                                          "as": "item",
                                          "in": {
                                            "type": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "item.kind"
                                                    },
                                                    "image"
                                                  ]
                                                },
                                                "then": {
                                                  "$if": {
                                                    "condition": {
                                                      "$in": [
                                                        {
                                                          "$ref": "item.role"
                                                        },
                                                        [
                                                          "first_frame",
                                                          "last_frame"
                                                        ]
                                                      ]
                                                    },
                                                    "then": {
                                                      "$ref": "item.role"
                                                    },
                                                    "else": "reference_image"
                                                  }
                                                },
                                                "else": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "item.kind"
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
                                                              "$ref": "item.kind"
                                                            },
                                                            "audio"
                                                          ]
                                                        },
                                                        "then": "reference_audio",
                                                        "else": "unsupported"
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            },
                                            "url": {
                                              "$ref": "item.url"
                                            }
                                          }
                                        }
                                      }
                                    },
                                    1
                                  ]
                                },
                                {
                                  "$eq": [
                                    {
                                      "$len": {
                                        "$filter": {
                                          "from": {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$ref": "request.inputs"
                                                }
                                              },
                                              "as": "item",
                                              "in": {
                                                "type": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "item.kind"
                                                        },
                                                        "image"
                                                      ]
                                                    },
                                                    "then": {
                                                      "$if": {
                                                        "condition": {
                                                          "$in": [
                                                            {
                                                              "$ref": "item.role"
                                                            },
                                                            [
                                                              "first_frame",
                                                              "last_frame"
                                                            ]
                                                          ]
                                                        },
                                                        "then": {
                                                          "$ref": "item.role"
                                                        },
                                                        "else": "reference_image"
                                                      }
                                                    },
                                                    "else": {
                                                      "$if": {
                                                        "condition": {
                                                          "$eq": [
                                                            {
                                                              "$ref": "item.kind"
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
                                                                  "$ref": "item.kind"
                                                                },
                                                                "audio"
                                                              ]
                                                            },
                                                            "then": "reference_audio",
                                                            "else": "unsupported"
                                                          }
                                                        }
                                                      }
                                                    }
                                                  }
                                                },
                                                "url": {
                                                  "$ref": "item.url"
                                                }
                                              }
                                            }
                                          },
                                          "as": "item",
                                          "where": {
                                            "$in": [
                                              {
                                                "$ref": "item.type"
                                              },
                                              [
                                                "first_frame",
                                                "reference_image"
                                              ]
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
                            "then": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "request.operation"
                                    },
                                    "reference_to_video"
                                  ]
                                },
                                "then": "multi_ref",
                                "else": "image_to_video"
                              }
                            },
                            "else": {
                              "$if": {
                                "condition": {
                                  "$gt": [
                                    {
                                      "$len": {
                                        "$filter": {
                                          "from": {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$ref": "request.inputs"
                                                }
                                              },
                                              "as": "item",
                                              "in": {
                                                "type": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "item.kind"
                                                        },
                                                        "image"
                                                      ]
                                                    },
                                                    "then": {
                                                      "$if": {
                                                        "condition": {
                                                          "$in": [
                                                            {
                                                              "$ref": "item.role"
                                                            },
                                                            [
                                                              "first_frame",
                                                              "last_frame"
                                                            ]
                                                          ]
                                                        },
                                                        "then": {
                                                          "$ref": "item.role"
                                                        },
                                                        "else": "reference_image"
                                                      }
                                                    },
                                                    "else": {
                                                      "$if": {
                                                        "condition": {
                                                          "$eq": [
                                                            {
                                                              "$ref": "item.kind"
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
                                                                  "$ref": "item.kind"
                                                                },
                                                                "audio"
                                                              ]
                                                            },
                                                            "then": "reference_audio",
                                                            "else": "unsupported"
                                                          }
                                                        }
                                                      }
                                                    }
                                                  }
                                                },
                                                "url": {
                                                  "$ref": "item.url"
                                                }
                                              }
                                            }
                                          },
                                          "as": "item",
                                          "where": {
                                            "$in": [
                                              {
                                                "$ref": "item.type"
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
                                "then": "first_last_frame",
                                "else": "multi_ref"
                              }
                            }
                          }
                        }
                      }
                    }
                  ]
                },
                [
                  "text_to_video",
                  "image_to_video",
                  "first_last_frame",
                  "multi_ref"
                ]
              ]
            },
            "message": "MAGI-2 mode 无效。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$eq": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$not": {
                                "$in": [
                                  {
                                    "$ref": "item.type"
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
                      },
                      0
                    ]
                  }
                }
              }
            },
            "message": "仅支持图片、视频和音频素材。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$eq": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$not": {
                                "$and": [
                                  {
                                    "$in": [
                                      {
                                        "$lower": {
                                          "$at": [
                                            {
                                              "$split": [
                                                {
                                                  "$ref": "item.url"
                                                },
                                                "://"
                                              ]
                                            },
                                            0
                                          ]
                                        }
                                      },
                                      [
                                        "http",
                                        "https"
                                      ]
                                    ]
                                  },
                                  {
                                    "$gt": [
                                      {
                                        "$len": {
                                          "$at": [
                                            {
                                              "$split": [
                                                {
                                                  "$ref": "item.url"
                                                },
                                                "://"
                                              ]
                                            },
                                            1
                                          ]
                                        }
                                      },
                                      0
                                    ]
                                  }
                                ]
                              }
                            }
                          }
                        }
                      },
                      0
                    ]
                  }
                }
              }
            },
            "message": "素材须使用可公网访问的 HTTP(S) 文件直链。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$lte": [
                      {
                        "$len": {
                          "$ref": "values.media"
                        }
                      },
                      20
                    ]
                  }
                }
              }
            },
            "message": "素材总数最多 20 项。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$lte": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$in": [
                                {
                                  "$ref": "item.type"
                                },
                                [
                                  "first_frame"
                                ]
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
            "message": "first_frame 最多 1 项。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$lte": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$in": [
                                {
                                  "$ref": "item.type"
                                },
                                [
                                  "last_frame"
                                ]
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
            "message": "last_frame 最多 1 项。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$lte": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$in": [
                                {
                                  "$ref": "item.type"
                                },
                                [
                                  "reference_image"
                                ]
                              ]
                            }
                          }
                        }
                      },
                      10
                    ]
                  }
                }
              }
            },
            "message": "reference_image 最多 10 项。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$lte": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$in": [
                                {
                                  "$ref": "item.type"
                                },
                                [
                                  "reference_video"
                                ]
                              ]
                            }
                          }
                        }
                      },
                      5
                    ]
                  }
                }
              }
            },
            "message": "reference_video 最多 5 项。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$lte": [
                      {
                        "$len": {
                          "$filter": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "where": {
                              "$in": [
                                {
                                  "$ref": "item.type"
                                },
                                [
                                  "reference_audio"
                                ]
                              ]
                            }
                          }
                        }
                      },
                      5
                    ]
                  }
                }
              }
            },
            "message": "reference_audio 最多 5 项。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.inputs"
                            }
                          },
                          "as": "item",
                          "in": {
                            "type": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "item.kind"
                                    },
                                    "image"
                                  ]
                                },
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$in": [
                                        {
                                          "$ref": "item.role"
                                        },
                                        [
                                          "first_frame",
                                          "last_frame"
                                        ]
                                      ]
                                    },
                                    "then": {
                                      "$ref": "item.role"
                                    },
                                    "else": "reference_image"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "item.kind"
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
                                              "$ref": "item.kind"
                                            },
                                            "audio"
                                          ]
                                        },
                                        "then": "reference_audio",
                                        "else": "unsupported"
                                      }
                                    }
                                  }
                                }
                              }
                            },
                            "url": {
                              "$ref": "item.url"
                            }
                          }
                        }
                      },
                      "mode": {
                        "$coalesce": [
                          {
                            "$omitEmpty": {
                              "$ref": "request.providerOptions.tack2ai-magi2-video.mode"
                            }
                          },
                          {
                            "$if": {
                              "condition": {
                                "$eq": [
                                  {
                                    "$len": {
                                      "$map": {
                                        "from": {
                                          "$sortByOrder": {
                                            "$ref": "request.inputs"
                                          }
                                        },
                                        "as": "item",
                                        "in": {
                                          "type": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "item.kind"
                                                  },
                                                  "image"
                                                ]
                                              },
                                              "then": {
                                                "$if": {
                                                  "condition": {
                                                    "$in": [
                                                      {
                                                        "$ref": "item.role"
                                                      },
                                                      [
                                                        "first_frame",
                                                        "last_frame"
                                                      ]
                                                    ]
                                                  },
                                                  "then": {
                                                    "$ref": "item.role"
                                                  },
                                                  "else": "reference_image"
                                                }
                                              },
                                              "else": {
                                                "$if": {
                                                  "condition": {
                                                    "$eq": [
                                                      {
                                                        "$ref": "item.kind"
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
                                                            "$ref": "item.kind"
                                                          },
                                                          "audio"
                                                        ]
                                                      },
                                                      "then": "reference_audio",
                                                      "else": "unsupported"
                                                    }
                                                  }
                                                }
                                              }
                                            }
                                          },
                                          "url": {
                                            "$ref": "item.url"
                                          }
                                        }
                                      }
                                    }
                                  },
                                  0
                                ]
                              },
                              "then": "text_to_video",
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$and": [
                                      {
                                        "$eq": [
                                          {
                                            "$len": {
                                              "$map": {
                                                "from": {
                                                  "$sortByOrder": {
                                                    "$ref": "request.inputs"
                                                  }
                                                },
                                                "as": "item",
                                                "in": {
                                                  "type": {
                                                    "$if": {
                                                      "condition": {
                                                        "$eq": [
                                                          {
                                                            "$ref": "item.kind"
                                                          },
                                                          "image"
                                                        ]
                                                      },
                                                      "then": {
                                                        "$if": {
                                                          "condition": {
                                                            "$in": [
                                                              {
                                                                "$ref": "item.role"
                                                              },
                                                              [
                                                                "first_frame",
                                                                "last_frame"
                                                              ]
                                                            ]
                                                          },
                                                          "then": {
                                                            "$ref": "item.role"
                                                          },
                                                          "else": "reference_image"
                                                        }
                                                      },
                                                      "else": {
                                                        "$if": {
                                                          "condition": {
                                                            "$eq": [
                                                              {
                                                                "$ref": "item.kind"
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
                                                                    "$ref": "item.kind"
                                                                  },
                                                                  "audio"
                                                                ]
                                                              },
                                                              "then": "reference_audio",
                                                              "else": "unsupported"
                                                            }
                                                          }
                                                        }
                                                      }
                                                    }
                                                  },
                                                  "url": {
                                                    "$ref": "item.url"
                                                  }
                                                }
                                              }
                                            }
                                          },
                                          1
                                        ]
                                      },
                                      {
                                        "$eq": [
                                          {
                                            "$len": {
                                              "$filter": {
                                                "from": {
                                                  "$map": {
                                                    "from": {
                                                      "$sortByOrder": {
                                                        "$ref": "request.inputs"
                                                      }
                                                    },
                                                    "as": "item",
                                                    "in": {
                                                      "type": {
                                                        "$if": {
                                                          "condition": {
                                                            "$eq": [
                                                              {
                                                                "$ref": "item.kind"
                                                              },
                                                              "image"
                                                            ]
                                                          },
                                                          "then": {
                                                            "$if": {
                                                              "condition": {
                                                                "$in": [
                                                                  {
                                                                    "$ref": "item.role"
                                                                  },
                                                                  [
                                                                    "first_frame",
                                                                    "last_frame"
                                                                  ]
                                                                ]
                                                              },
                                                              "then": {
                                                                "$ref": "item.role"
                                                              },
                                                              "else": "reference_image"
                                                            }
                                                          },
                                                          "else": {
                                                            "$if": {
                                                              "condition": {
                                                                "$eq": [
                                                                  {
                                                                    "$ref": "item.kind"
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
                                                                        "$ref": "item.kind"
                                                                      },
                                                                      "audio"
                                                                    ]
                                                                  },
                                                                  "then": "reference_audio",
                                                                  "else": "unsupported"
                                                                }
                                                              }
                                                            }
                                                          }
                                                        }
                                                      },
                                                      "url": {
                                                        "$ref": "item.url"
                                                      }
                                                    }
                                                  }
                                                },
                                                "as": "item",
                                                "where": {
                                                  "$in": [
                                                    {
                                                      "$ref": "item.type"
                                                    },
                                                    [
                                                      "first_frame",
                                                      "reference_image"
                                                    ]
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
                                  "then": {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$ref": "request.operation"
                                          },
                                          "reference_to_video"
                                        ]
                                      },
                                      "then": "multi_ref",
                                      "else": "image_to_video"
                                    }
                                  },
                                  "else": {
                                    "$if": {
                                      "condition": {
                                        "$gt": [
                                          {
                                            "$len": {
                                              "$filter": {
                                                "from": {
                                                  "$map": {
                                                    "from": {
                                                      "$sortByOrder": {
                                                        "$ref": "request.inputs"
                                                      }
                                                    },
                                                    "as": "item",
                                                    "in": {
                                                      "type": {
                                                        "$if": {
                                                          "condition": {
                                                            "$eq": [
                                                              {
                                                                "$ref": "item.kind"
                                                              },
                                                              "image"
                                                            ]
                                                          },
                                                          "then": {
                                                            "$if": {
                                                              "condition": {
                                                                "$in": [
                                                                  {
                                                                    "$ref": "item.role"
                                                                  },
                                                                  [
                                                                    "first_frame",
                                                                    "last_frame"
                                                                  ]
                                                                ]
                                                              },
                                                              "then": {
                                                                "$ref": "item.role"
                                                              },
                                                              "else": "reference_image"
                                                            }
                                                          },
                                                          "else": {
                                                            "$if": {
                                                              "condition": {
                                                                "$eq": [
                                                                  {
                                                                    "$ref": "item.kind"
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
                                                                        "$ref": "item.kind"
                                                                      },
                                                                      "audio"
                                                                    ]
                                                                  },
                                                                  "then": "reference_audio",
                                                                  "else": "unsupported"
                                                                }
                                                              }
                                                            }
                                                          }
                                                        }
                                                      },
                                                      "url": {
                                                        "$ref": "item.url"
                                                      }
                                                    }
                                                  }
                                                },
                                                "as": "item",
                                                "where": {
                                                  "$in": [
                                                    {
                                                      "$ref": "item.type"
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
                                      "then": "first_last_frame",
                                      "else": "multi_ref"
                                    }
                                  }
                                }
                              }
                            }
                          }
                        ]
                      }
                    }
                  ],
                  "as": "values",
                  "in": {
                    "$if": {
                      "condition": {
                        "$eq": [
                          {
                            "$ref": "values.mode"
                          },
                          "first_last_frame"
                        ]
                      },
                      "then": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$len": {
                                  "$ref": "values.media"
                                }
                              },
                              2
                            ]
                          },
                          {
                            "$eq": [
                              {
                                "$len": {
                                  "$filter": {
                                    "from": {
                                      "$ref": "values.media"
                                    },
                                    "as": "item",
                                    "where": {
                                      "$in": [
                                        {
                                          "$ref": "item.type"
                                        },
                                        [
                                          "first_frame"
                                        ]
                                      ]
                                    }
                                  }
                                }
                              },
                              1
                            ]
                          },
                          {
                            "$eq": [
                              {
                                "$len": {
                                  "$filter": {
                                    "from": {
                                      "$ref": "values.media"
                                    },
                                    "as": "item",
                                    "where": {
                                      "$in": [
                                        {
                                          "$ref": "item.type"
                                        },
                                        [
                                          "last_frame"
                                        ]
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
                      "else": {
                        "$if": {
                          "condition": {
                            "$eq": [
                              {
                                "$ref": "values.mode"
                              },
                              "image_to_video"
                            ]
                          },
                          "then": {
                            "$and": [
                              {
                                "$eq": [
                                  {
                                    "$len": {
                                      "$ref": "values.media"
                                    }
                                  },
                                  1
                                ]
                              },
                              {
                                "$eq": [
                                  {
                                    "$len": {
                                      "$filter": {
                                        "from": {
                                          "$ref": "values.media"
                                        },
                                        "as": "item",
                                        "where": {
                                          "$in": [
                                            {
                                              "$ref": "item.type"
                                            },
                                            [
                                              "first_frame",
                                              "reference_image"
                                            ]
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
                          "else": {
                            "$if": {
                              "condition": {
                                "$eq": [
                                  {
                                    "$ref": "values.mode"
                                  },
                                  "multi_ref"
                                ]
                              },
                              "then": {
                                "$and": [
                                  {
                                    "$gt": [
                                      {
                                        "$len": {
                                          "$ref": "values.media"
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
                                              "$ref": "values.media"
                                            },
                                            "as": "item",
                                            "where": {
                                              "$in": [
                                                {
                                                  "$ref": "item.type"
                                                },
                                                [
                                                  "reference_image",
                                                  "reference_video",
                                                  "reference_audio"
                                                ]
                                              ]
                                            }
                                          }
                                        }
                                      },
                                      {
                                        "$len": {
                                          "$ref": "values.media"
                                        }
                                      }
                                    ]
                                  }
                                ]
                              },
                              "else": {
                                "$eq": [
                                  {
                                    "$len": {
                                      "$ref": "values.media"
                                    }
                                  },
                                  0
                                ]
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                }
              }
            },
            "message": "素材与模式不匹配。首尾帧需各一张，图生视频需一张图，多参考需至少一项参考素材，文生视频无需素材。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/videos",
          "originPath": true,
          "headers": {
            "X-TD-Contract": "td.video.v1"
          },
          "contentType": "application/json",
          "body": {
            "$first": {
              "$map": {
                "from": [
                  {
                    "media": {
                      "$map": {
                        "from": {
                          "$sortByOrder": {
                            "$ref": "request.inputs"
                          }
                        },
                        "as": "item",
                        "in": {
                          "type": {
                            "$if": {
                              "condition": {
                                "$eq": [
                                  {
                                    "$ref": "item.kind"
                                  },
                                  "image"
                                ]
                              },
                              "then": {
                                "$if": {
                                  "condition": {
                                    "$in": [
                                      {
                                        "$ref": "item.role"
                                      },
                                      [
                                        "first_frame",
                                        "last_frame"
                                      ]
                                    ]
                                  },
                                  "then": {
                                    "$ref": "item.role"
                                  },
                                  "else": "reference_image"
                                }
                              },
                              "else": {
                                "$if": {
                                  "condition": {
                                    "$eq": [
                                      {
                                        "$ref": "item.kind"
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
                                            "$ref": "item.kind"
                                          },
                                          "audio"
                                        ]
                                      },
                                      "then": "reference_audio",
                                      "else": "unsupported"
                                    }
                                  }
                                }
                              }
                            }
                          },
                          "url": {
                            "$ref": "item.url"
                          }
                        }
                      }
                    },
                    "mode": {
                      "$coalesce": [
                        {
                          "$omitEmpty": {
                            "$ref": "request.providerOptions.tack2ai-magi2-video.mode"
                          }
                        },
                        {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$len": {
                                    "$map": {
                                      "from": {
                                        "$sortByOrder": {
                                          "$ref": "request.inputs"
                                        }
                                      },
                                      "as": "item",
                                      "in": {
                                        "type": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "item.kind"
                                                },
                                                "image"
                                              ]
                                            },
                                            "then": {
                                              "$if": {
                                                "condition": {
                                                  "$in": [
                                                    {
                                                      "$ref": "item.role"
                                                    },
                                                    [
                                                      "first_frame",
                                                      "last_frame"
                                                    ]
                                                  ]
                                                },
                                                "then": {
                                                  "$ref": "item.role"
                                                },
                                                "else": "reference_image"
                                              }
                                            },
                                            "else": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "item.kind"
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
                                                          "$ref": "item.kind"
                                                        },
                                                        "audio"
                                                      ]
                                                    },
                                                    "then": "reference_audio",
                                                    "else": "unsupported"
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        },
                                        "url": {
                                          "$ref": "item.url"
                                        }
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            },
                            "then": "text_to_video",
                            "else": {
                              "$if": {
                                "condition": {
                                  "$and": [
                                    {
                                      "$eq": [
                                        {
                                          "$len": {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$ref": "request.inputs"
                                                }
                                              },
                                              "as": "item",
                                              "in": {
                                                "type": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "item.kind"
                                                        },
                                                        "image"
                                                      ]
                                                    },
                                                    "then": {
                                                      "$if": {
                                                        "condition": {
                                                          "$in": [
                                                            {
                                                              "$ref": "item.role"
                                                            },
                                                            [
                                                              "first_frame",
                                                              "last_frame"
                                                            ]
                                                          ]
                                                        },
                                                        "then": {
                                                          "$ref": "item.role"
                                                        },
                                                        "else": "reference_image"
                                                      }
                                                    },
                                                    "else": {
                                                      "$if": {
                                                        "condition": {
                                                          "$eq": [
                                                            {
                                                              "$ref": "item.kind"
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
                                                                  "$ref": "item.kind"
                                                                },
                                                                "audio"
                                                              ]
                                                            },
                                                            "then": "reference_audio",
                                                            "else": "unsupported"
                                                          }
                                                        }
                                                      }
                                                    }
                                                  }
                                                },
                                                "url": {
                                                  "$ref": "item.url"
                                                }
                                              }
                                            }
                                          }
                                        },
                                        1
                                      ]
                                    },
                                    {
                                      "$eq": [
                                        {
                                          "$len": {
                                            "$filter": {
                                              "from": {
                                                "$map": {
                                                  "from": {
                                                    "$sortByOrder": {
                                                      "$ref": "request.inputs"
                                                    }
                                                  },
                                                  "as": "item",
                                                  "in": {
                                                    "type": {
                                                      "$if": {
                                                        "condition": {
                                                          "$eq": [
                                                            {
                                                              "$ref": "item.kind"
                                                            },
                                                            "image"
                                                          ]
                                                        },
                                                        "then": {
                                                          "$if": {
                                                            "condition": {
                                                              "$in": [
                                                                {
                                                                  "$ref": "item.role"
                                                                },
                                                                [
                                                                  "first_frame",
                                                                  "last_frame"
                                                                ]
                                                              ]
                                                            },
                                                            "then": {
                                                              "$ref": "item.role"
                                                            },
                                                            "else": "reference_image"
                                                          }
                                                        },
                                                        "else": {
                                                          "$if": {
                                                            "condition": {
                                                              "$eq": [
                                                                {
                                                                  "$ref": "item.kind"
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
                                                                      "$ref": "item.kind"
                                                                    },
                                                                    "audio"
                                                                  ]
                                                                },
                                                                "then": "reference_audio",
                                                                "else": "unsupported"
                                                              }
                                                            }
                                                          }
                                                        }
                                                      }
                                                    },
                                                    "url": {
                                                      "$ref": "item.url"
                                                    }
                                                  }
                                                }
                                              },
                                              "as": "item",
                                              "where": {
                                                "$in": [
                                                  {
                                                    "$ref": "item.type"
                                                  },
                                                  [
                                                    "first_frame",
                                                    "reference_image"
                                                  ]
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
                                "then": {
                                  "$if": {
                                    "condition": {
                                      "$eq": [
                                        {
                                          "$ref": "request.operation"
                                        },
                                        "reference_to_video"
                                      ]
                                    },
                                    "then": "multi_ref",
                                    "else": "image_to_video"
                                  }
                                },
                                "else": {
                                  "$if": {
                                    "condition": {
                                      "$gt": [
                                        {
                                          "$len": {
                                            "$filter": {
                                              "from": {
                                                "$map": {
                                                  "from": {
                                                    "$sortByOrder": {
                                                      "$ref": "request.inputs"
                                                    }
                                                  },
                                                  "as": "item",
                                                  "in": {
                                                    "type": {
                                                      "$if": {
                                                        "condition": {
                                                          "$eq": [
                                                            {
                                                              "$ref": "item.kind"
                                                            },
                                                            "image"
                                                          ]
                                                        },
                                                        "then": {
                                                          "$if": {
                                                            "condition": {
                                                              "$in": [
                                                                {
                                                                  "$ref": "item.role"
                                                                },
                                                                [
                                                                  "first_frame",
                                                                  "last_frame"
                                                                ]
                                                              ]
                                                            },
                                                            "then": {
                                                              "$ref": "item.role"
                                                            },
                                                            "else": "reference_image"
                                                          }
                                                        },
                                                        "else": {
                                                          "$if": {
                                                            "condition": {
                                                              "$eq": [
                                                                {
                                                                  "$ref": "item.kind"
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
                                                                      "$ref": "item.kind"
                                                                    },
                                                                    "audio"
                                                                  ]
                                                                },
                                                                "then": "reference_audio",
                                                                "else": "unsupported"
                                                              }
                                                            }
                                                          }
                                                        }
                                                      }
                                                    },
                                                    "url": {
                                                      "$ref": "item.url"
                                                    }
                                                  }
                                                }
                                              },
                                              "as": "item",
                                              "where": {
                                                "$in": [
                                                  {
                                                    "$ref": "item.type"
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
                                    "then": "first_last_frame",
                                    "else": "multi_ref"
                                  }
                                }
                              }
                            }
                          }
                        }
                      ]
                    }
                  }
                ],
                "as": "values",
                "in": {
                  "model": {
                    "$ref": "request.model"
                  },
                  "prompt": {
                    "$ref": "request.prompt"
                  },
                  "duration": {
                    "$coalesce": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.output.duration"
                        }
                      },
                      5
                    ]
                  },
                  "ratio": {
                    "$coalesce": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.output.aspectRatio"
                        }
                      },
                      "16:9"
                    ]
                  },
                  "resolution": {
                    "$lower": {
                      "$coalesce": [
                        {
                          "$omitEmpty": {
                            "$ref": "request.output.resolution"
                          }
                        },
                        "1080p"
                      ]
                    }
                  },
                  "mode": {
                    "$ref": "values.mode"
                  },
                  "input": {
                    "$if": {
                      "condition": {
                        "$gt": [
                          {
                            "$len": {
                              "$ref": "values.media"
                            }
                          },
                          0
                        ]
                      },
                      "then": {
                        "media": {
                          "$map": {
                            "from": {
                              "$ref": "values.media"
                            },
                            "as": "item",
                            "in": {
                              "type": {
                                "$if": {
                                  "condition": {
                                    "$and": [
                                      {
                                        "$eq": [
                                          {
                                            "$len": {
                                              "$ref": "values.media"
                                            }
                                          },
                                          1
                                        ]
                                      },
                                      {
                                        "$eq": [
                                          {
                                            "$ref": "item.type"
                                          },
                                          "first_frame"
                                        ]
                                      },
                                      {
                                        "$eq": [
                                          {
                                            "$ref": "values.mode"
                                          },
                                          "image_to_video"
                                        ]
                                      }
                                    ]
                                  },
                                  "then": "reference_image",
                                  "else": {
                                    "$ref": "item.type"
                                  }
                                }
                              },
                              "url": {
                                "$ref": "item.url"
                              }
                            }
                          }
                        }
                      },
                      "else": null
                    }
                  }
                }
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/tasks/{{taskId}}",
          "originPath": true,
          "headers": {
            "X-TD-Contract": "td.video.v1"
          }
        },
        "result": {
          "method": "GET",
          "path": "/v1/tasks/{{taskId}}/artifacts",
          "originPath": true,
          "headers": {
            "X-TD-Contract": "td.video.v1"
          }
        },
        "response": {
          "taskIdPaths": [
            "id",
            "task_id"
          ],
          "statusPaths": [
            "status"
          ],
          "messagePaths": [
            "error.message",
            "message"
          ],
          "videos": {
            "$if": {
              "condition": {
                "$gt": [
                  {
                    "$len": {
                      "$filter": {
                        "from": {
                          "$map": {
                            "from": {
                              "$ref": "response.artifacts"
                            },
                            "as": "item",
                            "in": {
                              "$ref": "item.content_url"
                            }
                          }
                        },
                        "as": "item",
                        "where": {
                          "$omitEmpty": {
                            "$ref": "item"
                          }
                        }
                      }
                    }
                  },
                  0
                ]
              },
              "then": {
                "$filter": {
                  "from": {
                    "$map": {
                      "from": {
                        "$ref": "response.artifacts"
                      },
                      "as": "item",
                      "in": {
                        "$ref": "item.content_url"
                      }
                    }
                  },
                  "as": "item",
                  "where": {
                    "$omitEmpty": {
                      "$ref": "item"
                    }
                  }
                }
              },
              "else": {
                "$omitEmpty": {
                  "$ref": "response.legacy_content_url"
                }
              }
            }
          },
          "resultEphemeral": true
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
