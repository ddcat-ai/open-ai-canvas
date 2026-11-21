# 桃子 Seedream 5.5 接口字段

## 协议身份

- 插件 ID：`taozi-seedream`。
- Provider ID：`taozi-seedream`。
- 能力：`image`。
- 默认 Base URL：`https://taozi.token6688.com`。
- 鉴权驱动：`bearer`。
- 创建：`POST /api/v1/model-runtime/invoke`。
- 查询：`GET /v1/tasks/{{taskId}}`。

## 配置字段

| 字段 | 类型 | 必填 | 含义 |
| --- | --- | --- | --- |
| `apiKey` | secret | 是 | API Key |

## 统一字段映射

| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |
| --- | --- | --- | --- | --- |
| `model` | string | 是 | `model_id` | 图片模型 ID，例如 doubao-seedream-5-5。 |
| `prompt` | string | 是 | `params.prompt` | 图片提示词，最多 100000 个 Unicode 字符。 |
| `images` | media[] | 否 | `attachments` | 参考图公网 URL，最多 10 张，单张 ≤10 MB。 |
| `imageCount` | integer | 否 | `params.count` | 生成张数 1-50，默认 1。 |
| `aspectRatio` | string | 否 | `params.size` | 画幅比例：1:1 / 4:3 / 3:4 / 16:9 / 9:16 / 3:2 / 2:3 / 5:4 / 4:5 / 21:9，默认 1:1。 |
| `providerOptions` | object | 否 | `provider-specific fields` | mode 覆盖与 client_request_id。 |

## 上游请求模板逐字段清单

下表由插件请求模板生成，覆盖 body、query、headers 和 multipart 文件声明中的每个字段。

| 上游位置 | 值或转换表达式 |
| --- | --- |
| `create.method` | `"POST"` |
| `create.path` | `"/api/v1/model-runtime/invoke"` |
| `create.contentType` | `"application/json"` |
| `create.body.model_id` | `{"$ref":"request.model"}` |
| `create.body.modality` | `"image"` |
| `create.body.params.prompt` | `{"$ref":"request.prompt"}` |
| `create.body.params.size` | `{"$omitEmpty":{"$if":{"condition":{"$in":[{"$lower":{"$trim":{"$ref":"request.aspectRatio"}}},["","auto"]]},"then":null,"else":{"$ref":"request.aspectRatio"}}}}` |
| `create.body.params.count` | `{"$omitEmpty":{"$if":{"condition":{"$gt":[{"$ref":"request.imageCount"},0]},"then":{"$ref":"request.imageCount"},"else":1}}}` |
| `create.body.params.mode` | `{"$coalesce":[{"$if":{"condition":{"$eq":[{"$ref":"request.providerOptions.taozi-seedream.mode"},"auto"]},"then":null,"else":{"$ref":"request.providerOptions.taozi-seedream.mode"}}},{"$if":{"condition":{"$eq":[{"$len":{"$ref":"request.images"}},0]},"then":"text-to-image","else":{"$if":{"condition":{"$eq":[{"$len":{"$ref":"request.images"}},1]},"then":"image-edit","else":"multi-reference"}}}}]}` |
| `create.body.attachments` | `{"$omitEmpty":{"$map":{"from":{"$sortByOrder":{"$ref":"request.images"}},"as":"media","in":{"$ref":"media.value"}}}}` |
| `create.body.client_request_id` | `{"$omitEmpty":{"$ref":"request.providerOptions.taozi-seedream.client_request_id"}}` |
| `poll.method` | `"GET"` |
| `poll.path` | `"/v1/tasks/{{taskId}}"` |

## Provider 扩展键

- `providerOptions.taozi-seedream.client_request_id`
- `providerOptions.taozi-seedream.mode`

动态模型或工作流允许使用文档声明的完整 `parameters/input/extra_body` 对象；该对象是协议本身的开放 schema，不会被宿主裁剪。

## 响应映射逐字段清单

| 映射位置 | 上游路径或转换表达式 |
| --- | --- |
| `response.taskId` | `{"$coalesce":[{"$ref":"response.task_id"},{"$ref":"response.data.task_id"},{"$ref":"response.id"},{"$ref":"taskId"}]}` |
| `response.status` | `{"$coalesce":[{"$ref":"response.status"},"pending"]}` |
| `response.message` | `{"$coalesce":[{"$ref":"response.error.message"},{"$ref":"response.error_class"},{"$ref":"response.message"},{"$ref":"response.fail_reason"}]}` |
| `response.images` | `{"$coalesce":[{"$map":{"from":{"$ref":"response.data"},"as":"item","in":{"url":{"$omitEmpty":{"$ref":"item.url"}}}}},{"$ref":"response.output_url"},{"$ref":"response.result_url"},{"$ref":"response.url"}]}` |
| `response.errorPaths[0]` | `"error.code"` |
| `response.errorPaths[1]` | `"error_class"` |
| `response.messagePaths[0]` | `"error.message"` |
| `response.messagePaths[1]` | `"error_class"` |
| `response.messagePaths[2]` | `"message"` |
| `response.resultEphemeral` | `true` |

## 响应与错误

插件把上游 task/status/text/media/usage 映射为统一结果。临时媒体 URL 标记为 ephemeral，由宿主立即下载持久化。HTTP 错误、业务 code 和 error object 保持失败语义，不包装成成功。

## 兼容边界

接口来源：桃子开放 API 文档（doubao-seedream-5-5，2026-11-20 导出）。创建使用 `POST /api/v1/model-runtime/invoke`（model_id + modality=image + params），立即返回 task_id；查询使用 `GET /v1/tasks/{task_id}`，以 status=completed / failed 为终态，结果在 output_url 或 data[].url。参考图走 `attachments` 公网 URL；`params.mode` 默认按参考图数量推导，传 providerOptions.taozi-seedream.mode 可覆盖（layer-decompose 需参考图）。未使用同步 `/v1/images/generations`，因为该入口保活后状态码固定 200，失败只能从 body.error 判断。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "taozi-seedream",
  "name": "桃子 Seedream 5.5",
  "version": "1.0.0",
  "author": "桃子 / 影策",
  "description": "桃子开放 API 的 Doubao Seedream 5.5 图片生成与参考图编辑，走真异步任务提交与查询。",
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
        "id": "taozi-seedream",
        "label": "桃子 Seedream 5.5",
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
        "baseUrl": "https://taozi.token6688.com",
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
            "values": [
              "1:1",
              "4:3",
              "3:4",
              "16:9",
              "9:16",
              "3:2",
              "2:3",
              "5:4",
              "4:5",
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
            "max": 50,
            "step": 1,
            "default": 1
          },
          {
            "name": "mode",
            "label": "生成模式",
            "type": "string",
            "values": [
              "auto",
              "text-to-image",
              "image-edit",
              "multi-reference",
              "layer-decompose"
            ],
            "default": "auto",
            "binding": "providerOptions.taozi-seedream.mode"
          }
        ],
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "required": true,
            "mapping": "model_id",
            "description": "图片模型 ID，例如 doubao-seedream-5-5。"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "params.prompt",
            "description": "图片提示词，最多 100000 个 Unicode 字符。"
          },
          {
            "name": "images",
            "type": "media[]",
            "required": false,
            "mapping": "attachments",
            "description": "参考图公网 URL，最多 10 张，单张 ≤10 MB。"
          },
          {
            "name": "imageCount",
            "type": "integer",
            "required": false,
            "mapping": "params.count",
            "description": "生成张数 1-50，默认 1。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "params.size",
            "description": "画幅比例：1:1 / 4:3 / 3:4 / 16:9 / 9:16 / 3:2 / 2:3 / 5:4 / 4:5 / 21:9，默认 1:1。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "required": false,
            "mapping": "provider-specific fields",
            "description": "mode 覆盖与 client_request_id。"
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
                10
              ]
            },
            "message": "Seedream 5.5 参考图最多 10 张"
          },
          {
            "assert": {
              "$in": [
                {
                  "$lower": {
                    "$trim": {
                      "$ref": "request.aspectRatio"
                    }
                  }
                },
                [
                  "",
                  "auto",
                  "1:1",
                  "4:3",
                  "3:4",
                  "16:9",
                  "9:16",
                  "3:2",
                  "2:3",
                  "5:4",
                  "4:5",
                  "21:9"
                ]
              ]
            },
            "message": "Seedream 5.5 画幅比例须为 1:1 / 4:3 / 3:4 / 16:9 / 9:16 / 3:2 / 2:3 / 5:4 / 4:5 / 21:9"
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
                  "$ne": [
                    {
                      "$ref": "request.providerOptions.taozi-seedream.mode"
                    },
                    "text-to-image"
                  ]
                }
              ]
            },
            "message": "带参考图时不能使用 text-to-image 模式"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ne": [
                    {
                      "$ref": "request.providerOptions.taozi-seedream.mode"
                    },
                    "layer-decompose"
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
                }
              ]
            },
            "message": "layer-decompose 模式需要参考图"
          },
          {
            "assert": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.imageCount"
                    },
                    0
                  ]
                },
                {
                  "$and": [
                    {
                      "$gte": [
                        {
                          "$ref": "request.imageCount"
                        },
                        1
                      ]
                    },
                    {
                      "$lte": [
                        {
                          "$ref": "request.imageCount"
                        },
                        50
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "Seedream 5.5 生成张数须为 1-50"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v1/model-runtime/invoke",
          "contentType": "application/json",
          "body": {
            "model_id": {
              "$ref": "request.model"
            },
            "modality": "image",
            "params": {
              "prompt": {
                "$ref": "request.prompt"
              },
              "size": {
                "$omitEmpty": {
                  "$if": {
                    "condition": {
                      "$in": [
                        {
                          "$lower": {
                            "$trim": {
                              "$ref": "request.aspectRatio"
                            }
                          }
                        },
                        [
                          "",
                          "auto"
                        ]
                      ]
                    },
                    "then": null,
                    "else": {
                      "$ref": "request.aspectRatio"
                    }
                  }
                }
              },
              "count": {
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
                    "else": 1
                  }
                }
              },
              "mode": {
                "$coalesce": [
                  {
                    "$if": {
                      "condition": {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.taozi-seedream.mode"
                          },
                          "auto"
                        ]
                      },
                      "then": null,
                      "else": {
                        "$ref": "request.providerOptions.taozi-seedream.mode"
                      }
                    }
                  },
                  {
                    "$if": {
                      "condition": {
                        "$eq": [
                          {
                            "$len": {
                              "$ref": "request.images"
                            }
                          },
                          0
                        ]
                      },
                      "then": "text-to-image",
                      "else": {
                        "$if": {
                          "condition": {
                            "$eq": [
                              {
                                "$len": {
                                  "$ref": "request.images"
                                }
                              },
                              1
                            ]
                          },
                          "then": "image-edit",
                          "else": "multi-reference"
                        }
                      }
                    }
                  }
                ]
              }
            },
            "attachments": {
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
            "client_request_id": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.taozi-seedream.client_request_id"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/tasks/{{taskId}}"
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.task_id"
              },
              {
                "$ref": "response.data.task_id"
              },
              {
                "$ref": "response.id"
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
              "pending"
            ]
          },
          "message": {
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.error_class"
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
                "$map": {
                  "from": {
                    "$ref": "response.data"
                  },
                  "as": "item",
                  "in": {
                    "url": {
                      "$omitEmpty": {
                        "$ref": "item.url"
                      }
                    }
                  }
                }
              },
              {
                "$ref": "response.output_url"
              },
              {
                "$ref": "response.result_url"
              },
              {
                "$ref": "response.url"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "error_class"
          ],
          "messagePaths": [
            "error.message",
            "error_class",
            "message"
          ],
          "resultEphemeral": true
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
