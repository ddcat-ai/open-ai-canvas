# WagaAI Midjourney 接口

## 依据与范围

依据用户提供的《Midjourney · 接入文档（WagaAI）》，适配唯一模型 `mj_imagine`。只实现文档列出的字段，不推测 V8.1 选择开关、sref、oref、放大或变体操作；提示词中的文字仍原样提交。

这是独立插件 `wagaai-midjourney`，不覆盖现有 Midjourney 协议；价格、渠道启用与 API Key 由管理员配置，插件不写入用户账务。

## 创建与查询

渠道根地址：`https://api.lk888.ai`。创建和查询均由宿主添加 `Authorization: Bearer <渠道 API Key>`，不把密钥放进 URL。

创建使用 `POST /v1/media/generate`，默认 JSON：

```json
{
  "model": "mj_imagine",
  "prompt": "用户的图片提示词",
  "params": {
    "aspectRatio": "1:1",
    "botType": "MID_JOURNEY",
    "n": 1,
    "quality": "1",
    "stylize": "100",
    "chaos": "0"
  }
}
```

有参考图时 `params.images` 为 1–4 个公网 HTTP / HTTPS URL，按素材 order 稳定排序；无参考图时省略。开启 `requiresPublicMediaUrls`，由宿主准备上传素材的公网地址。图片权重、蒙版、视频及音频不映射为文档之外的字段。

创建响应 `{"code":200,"data":{"task_id":123456},"msg":"任务创建成功"}` 中的数字或字符串 ID 统一转为字符串。随后使用 `GET /v1/media/status?task_id=123456` 查询同一个任务，不重复提交生成请求。

轮询间隔和超时由宿主任务调度器统一管理，插件不声明不存在的轮询配置。供应商建议每 3–5 秒查询一次。

## 参数

| 参数控件 / 通用输入 | 上游字段 | 可选值与默认 |
| --- | --- | --- |
| size / aspectRatio | params.aspectRatio | 1:1（默认）、16:9、9:16、4:3、3:4、3:2、2:3、4:5、5:4、21:9 |
| count / imageCount | params.n | 固定 1；创建一个任务，不推测单次多任务能力 |
| botType | params.botType | MID_JOURNEY（默认）、NIJI_JOURNEY |
| quality | params.quality | 字符串 0.25、0.5、1（默认）、2 |
| stylize | params.stylize | 字符串 0、50、100（默认）、250、500、750、1000 |
| chaos | params.chaos | 字符串 0（默认）、25、50、75、100 |
| raw 开关 | params.style | 默认关闭并省略 style；打开时发送 raw |

botType、stylize、chaos、raw 的绑定为 `providerOptions.wagaai-midjourney.<字段名>`；quality 使用宿主通用 quality 字段。raw 为布尔控件，转换为上游 style；没有显式 raw 时，也接受直接提供的 style 空字符串或 raw，显式 raw=false 优先关闭。数值外观的枚举依照文档示例发送为字符串，`"0"` 保留，不按空值丢弃。空提示词、错误模型、无效枚举、超过四张参考图及不支持的素材在发请求前拒绝。

`providerOptions.wagaai-midjourney.notify_url` 可显式提供可公网访问的 HTTP / HTTPS 回调地址，只出现在请求**顶层**，与 model / prompt / params 平级。默认不发送，不自动指向本站；宿主没有增加回调接收接口，仍依赖轮询完成任务。回调失败不影响轮询，插件不自行重复创建任务。

## 结果与失败

- HTTP 错误由宿主处理；创建或查询返回显式业务 `code` 且不为 200 时记为接口失败，展示供应商错误。
- `is_final` 必须严格等于布尔值 true 才按任务终态处理；字符串 `"true"` 或缺失标记均不会完成。
- 未终态的 pending / running 继续等待。即使提前出现 result_url，或 state 提前为 success / failed，也不提取图片或提前结束。
- 终态 state 为 success 且 result_url 非空时提取一张图片；终态失败或缺少结果地址明确报错。结果始终按图片处理，不根据文档示例中的文件后缀改成视频。
- 中文 status / status_group 只用于展示，不参与业务判断。失败说明从 error / msg 等字段读取。
- 不把 cost 混入宿主 Token 用量或积分计费，不主动触发退款；宿主继续管理自己的任务与额度。
- 外部结果标记为需保存，由宿主下载并持久化。插件未提供未被文档定义的取消或结果改写接口。

## 验证边界

专项回归从实际 `.yingce-plugin` 压缩包加载清单，检查请求、参数、素材和异步解析；不请求真实供应商，不消耗积分。安装后的真实生成、公网素材可达性与供应商额度仍需用自己的渠道验收。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "wagaai-midjourney",
  "name": "WagaAI Midjourney",
  "version": "1.0.0",
  "author": "影绘",
  "description": "WagaAI mj_imagine 异步图片协议，支持 MJ / Niji、最多四张参考图及严格终态轮询。",
  "enabled": true,
  "installable": true,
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
        "id": "wagaai-midjourney",
        "label": "WagaAI Midjourney",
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
        "baseUrl": "https://api.lk888.ai",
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
            "required": true,
            "values": [
              "1:1",
              "16:9",
              "9:16",
              "4:3",
              "3:4",
              "3:2",
              "2:3",
              "4:5",
              "5:4",
              "21:9"
            ],
            "default": "1:1"
          },
          {
            "name": "count",
            "label": "生成数量",
            "type": "integer",
            "binding": "imageCount",
            "min": 1,
            "max": 1,
            "step": 1,
            "default": 1
          },
          {
            "name": "botType",
            "label": "模型风格",
            "type": "string",
            "binding": "providerOptions.wagaai-midjourney.botType",
            "required": true,
            "values": [
              "MID_JOURNEY",
              "NIJI_JOURNEY"
            ],
            "default": "MID_JOURNEY"
          },
          {
            "name": "quality",
            "label": "图片质量",
            "type": "string",
            "binding": "quality",
            "values": [
              "0.25",
              "0.5",
              "1",
              "2"
            ],
            "default": "1",
            "pricing": true
          },
          {
            "name": "stylize",
            "label": "风格化",
            "type": "string",
            "binding": "providerOptions.wagaai-midjourney.stylize",
            "values": [
              "0",
              "50",
              "100",
              "250",
              "500",
              "750",
              "1000"
            ],
            "default": "100"
          },
          {
            "name": "chaos",
            "label": "混乱度",
            "type": "string",
            "binding": "providerOptions.wagaai-midjourney.chaos",
            "values": [
              "0",
              "25",
              "50",
              "75",
              "100"
            ],
            "default": "0"
          },
          {
            "name": "raw",
            "label": "原始风格（raw）",
            "type": "boolean",
            "binding": "providerOptions.wagaai-midjourney.raw",
            "default": false
          }
        ],
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model",
            "values": [
              "mj_imagine"
            ],
            "description": "精确模型 ID：mj_imagine。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "prompt",
            "description": "图片提示词，不能为空。"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "params.images",
            "description": "最多四张公网 HTTP / HTTPS 参考图，宿主负责上传并转换地址。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "mapping": "params.aspectRatio",
            "description": "文档中的十种比例，默认 1:1。"
          },
          {
            "name": "quality",
            "type": "string",
            "mapping": "params.quality",
            "description": "0.25 / 0.5 / 1 / 2，默认 1。"
          },
          {
            "name": "imageCount",
            "type": "integer",
            "mapping": "params.n=1",
            "description": "每次创建一个任务，固定 n=1。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "mapping": "providerOptions.wagaai-midjourney",
            "description": "botType / stylize / chaos / raw；直接调用可用 style=raw，raw 开关优先；可选 notify_url 仅映射至顶层。"
          }
        ],
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.model"
                },
                "mj_imagine"
              ]
            },
            "message": "WagaAI Midjourney 模型 ID 必须为 mj_imagine。"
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
            "message": "Midjourney 提示词不能为空。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "request.imageCount"
                },
                [
                  0,
                  1
                ]
              ]
            },
            "message": "WagaAI Midjourney 每次请求仅支持 n=1。"
          },
          {
            "assert": {
              "$lte": [
                {
                  "$len": {
                    "$ref": "request.images"
                  }
                },
                4
              ]
            },
            "message": "WagaAI Midjourney 最多支持四张参考图。"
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
                            "$lower": {
                              "$trim": {
                                "$ref": "media.role"
                              }
                            }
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
            "message": "WagaAI Midjourney 不支持蒙版编辑。"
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
                        "$not": {
                          "$and": [
                            {
                              "$eq": [
                                {
                                  "$len": {
                                    "$split": [
                                      {
                                        "$ref": "media.url"
                                      },
                                      "://"
                                    ]
                                  }
                                },
                                2
                              ]
                            },
                            {
                              "$in": [
                                {
                                  "$at": [
                                    {
                                      "$split": [
                                        {
                                          "$ref": "media.url"
                                        },
                                        "://"
                                      ]
                                    },
                                    0
                                  ]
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
                                            "$ref": "media.url"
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
            },
            "message": "参考图必须先上传并转换为公网 HTTP / HTTPS 地址，不能直接提交 Base64 或本地地址。"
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
            "message": "WagaAI Midjourney 仅接收文本和图片，不支持视频或音频参考。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.aspectRatio"
                    },
                    "1:1"
                  ]
                },
                [
                  "1:1",
                  "16:9",
                  "9:16",
                  "4:3",
                  "3:4",
                  "3:2",
                  "2:3",
                  "4:5",
                  "5:4",
                  "21:9"
                ]
              ]
            },
            "message": "此画幅比例不在 WagaAI Midjourney 文档的可选值中。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.wagaai-midjourney.botType"
                    },
                    "MID_JOURNEY"
                  ]
                },
                [
                  "MID_JOURNEY",
                  "NIJI_JOURNEY"
                ]
              ]
            },
            "message": "模型风格只支持 MID_JOURNEY 或 NIJI_JOURNEY。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.quality"
                    },
                    "1"
                  ]
                },
                [
                  "0.25",
                  "0.5",
                  "1",
                  "2"
                ]
              ]
            },
            "message": "图片质量只支持 0.25、0.5、1、2。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.wagaai-midjourney.stylize"
                    },
                    "100"
                  ]
                },
                [
                  "0",
                  "50",
                  "100",
                  "250",
                  "500",
                  "750",
                  "1000"
                ]
              ]
            },
            "message": "风格化只支持 0、50、100、250、500、750、1000。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.wagaai-midjourney.chaos"
                    },
                    "0"
                  ]
                },
                [
                  "0",
                  "25",
                  "50",
                  "75",
                  "100"
                ]
              ]
            },
            "message": "混乱度只支持 0、25、50、75、100。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.wagaai-midjourney.style"
                    },
                    null
                  ]
                },
                {
                  "$in": [
                    {
                      "$ref": "request.providerOptions.wagaai-midjourney.style"
                    },
                    [
                      "",
                      "raw"
                    ]
                  ]
                }
              ]
            },
            "message": "风格只支持默认空值或 raw。"
          },
          {
            "assert": {
              "$in": [
                {
                  "$coalesce": [
                    {
                      "$ref": "request.providerOptions.wagaai-midjourney.raw"
                    },
                    false
                  ]
                },
                [
                  false,
                  true
                ]
              ]
            },
            "message": "原始风格开关必须为布尔值。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/media/generate",
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "prompt": {
              "$ref": "request.prompt"
            },
            "params": {
              "aspectRatio": {
                "$coalesce": [
                  {
                    "$ref": "request.aspectRatio"
                  },
                  "1:1"
                ]
              },
              "botType": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.wagaai-midjourney.botType"
                  },
                  "MID_JOURNEY"
                ]
              },
              "n": 1,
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
                      "$ref": "media.url"
                    }
                  }
                }
              },
              "quality": {
                "$coalesce": [
                  {
                    "$ref": "request.quality"
                  },
                  "1"
                ]
              },
              "stylize": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.wagaai-midjourney.stylize"
                  },
                  "100"
                ]
              },
              "chaos": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.wagaai-midjourney.chaos"
                  },
                  "0"
                ]
              },
              "style": {
                "$if": {
                  "condition": {
                    "$eq": [
                      {
                        "$coalesce": [
                          {
                            "$ref": "request.providerOptions.wagaai-midjourney.raw"
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.wagaai-midjourney.style"
                              },
                              "raw"
                            ]
                          }
                        ]
                      },
                      true
                    ]
                  },
                  "then": "raw"
                }
              }
            },
            "notify_url": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.wagaai-midjourney.notify_url"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/media/status",
          "query": {
            "task_id": {
              "$ref": "taskId"
            }
          }
        },
        "response": {
          "taskId": {
            "$toString": {
              "$coalesce": [
                {
                  "$ref": "response.data.task_id"
                },
                {
                  "$ref": "response.task_id"
                },
                {
                  "$ref": "taskId"
                }
              ]
            }
          },
          "status": {
            "$switch": {
              "cases": [
                {
                  "when": {
                    "$and": [
                      {
                        "$ne": [
                          {
                            "$ref": "response.code"
                          },
                          null
                        ]
                      },
                      {
                        "$ne": [
                          {
                            "$toString": {
                              "$ref": "response.code"
                            }
                          },
                          "200"
                        ]
                      }
                    ]
                  },
                  "then": "failed"
                },
                {
                  "when": {
                    "$eq": [
                      {
                        "$ref": "response.is_final"
                      },
                      true
                    ]
                  },
                  "then": {
                    "$if": {
                      "condition": {
                        "$and": [
                          {
                            "$eq": [
                              {
                                "$ref": "response.state"
                              },
                              "success"
                            ]
                          },
                          {
                            "$gt": [
                              {
                                "$len": {
                                  "$trim": {
                                    "$ref": "response.result_url"
                                  }
                                }
                              },
                              0
                            ]
                          }
                        ]
                      },
                      "then": "succeeded",
                      "else": "failed"
                    }
                  }
                },
                {
                  "when": {
                    "$eq": [
                      {
                        "$len": {
                          "$toString": {
                            "$coalesce": [
                              {
                                "$ref": "response.data.task_id"
                              },
                              {
                                "$ref": "response.task_id"
                              },
                              {
                                "$ref": "taskId"
                              }
                            ]
                          }
                        }
                      },
                      0
                    ]
                  },
                  "then": "failed"
                },
                {
                  "when": {
                    "$eq": [
                      {
                        "$ref": "response.state"
                      },
                      "running"
                    ]
                  },
                  "then": "running"
                }
              ],
              "default": "pending"
            }
          },
          "message": {
            "$switch": {
              "cases": [
                {
                  "when": {
                    "$and": [
                      {
                        "$ne": [
                          {
                            "$ref": "response.code"
                          },
                          null
                        ]
                      },
                      {
                        "$ne": [
                          {
                            "$toString": {
                              "$ref": "response.code"
                            }
                          },
                          "200"
                        ]
                      }
                    ]
                  },
                  "then": {
                    "$coalesce": [
                      {
                        "$ref": "response.error.message"
                      },
                      {
                        "$ref": "response.error"
                      },
                      {
                        "$ref": "response.msg"
                      },
                      {
                        "$ref": "response.message"
                      },
                      "WagaAI 请求失败。"
                    ]
                  }
                },
                {
                  "when": {
                    "$and": [
                      {
                        "$eq": [
                          {
                            "$ref": "response.is_final"
                          },
                          true
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "response.state"
                          },
                          "success"
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$trim": {
                                "$ref": "response.result_url"
                              }
                            }
                          },
                          0
                        ]
                      }
                    ]
                  },
                  "then": "WagaAI 任务已完成，但未返回 result_url 图片地址。"
                },
                {
                  "when": {
                    "$and": [
                      {
                        "$eq": [
                          {
                            "$ref": "response.is_final"
                          },
                          true
                        ]
                      },
                      {
                        "$ne": [
                          {
                            "$ref": "response.state"
                          },
                          "success"
                        ]
                      }
                    ]
                  },
                  "then": {
                    "$coalesce": [
                      {
                        "$ref": "response.error.message"
                      },
                      {
                        "$ref": "response.error"
                      },
                      {
                        "$ref": "response.msg"
                      },
                      "WagaAI 任务生成失败或返回了无效终态。"
                    ]
                  }
                },
                {
                  "when": {
                    "$eq": [
                      {
                        "$len": {
                          "$toString": {
                            "$coalesce": [
                              {
                                "$ref": "response.data.task_id"
                              },
                              {
                                "$ref": "response.task_id"
                              },
                              {
                                "$ref": "taskId"
                              }
                            ]
                          }
                        }
                      },
                      0
                    ]
                  },
                  "then": {
                    "$coalesce": [
                      {
                        "$ref": "response.error.message"
                      },
                      {
                        "$ref": "response.error"
                      },
                      {
                        "$ref": "response.msg"
                      },
                      {
                        "$ref": "response.message"
                      },
                      "WagaAI 未返回可查询的 task_id。"
                    ]
                  }
                }
              ],
              "default": {
                "$coalesce": [
                  {
                    "$ref": "response.msg"
                  },
                  {
                    "$ref": "response.status"
                  }
                ]
              }
            }
          },
          "images": {
            "$if": {
              "condition": {
                "$and": [
                  {
                    "$eq": [
                      {
                        "$ref": "response.is_final"
                      },
                      true
                    ]
                  },
                  {
                    "$eq": [
                      {
                        "$ref": "response.state"
                      },
                      "success"
                    ]
                  },
                  {
                    "$or": [
                      {
                        "$eq": [
                          {
                            "$ref": "response.code"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$toString": {
                              "$ref": "response.code"
                            }
                          },
                          "200"
                        ]
                      }
                    ]
                  },
                  {
                    "$gt": [
                      {
                        "$len": {
                          "$trim": {
                            "$ref": "response.result_url"
                          }
                        }
                      },
                      0
                    ]
                  }
                ]
              },
              "then": [
                {
                  "url": {
                    "$trim": {
                      "$ref": "response.result_url"
                    }
                  }
                }
              ],
              "else": []
            }
          },
          "resultKind": "image",
          "resultEphemeral": true
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
