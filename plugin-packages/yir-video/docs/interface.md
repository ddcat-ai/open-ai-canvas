# Yir Video 接口

宿主以 Bearer 鉴权向 `/v1/videos/generations` 发送一次 JSON 请求，Idempotency-Key 来自宿主。可选参数只传已填写的值。按宿主间隔轮询 `GET /v1/jobs/{id}`，queued、running 和 delivering 都不是终态。失败时展示错误信息，成功时从 result.files 读取临时链接，按宿主下载限制及时转存。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "yir-video",
  "name": "Yir Video",
  "version": "2.0.0",
  "author": "Yir",
  "description": "通过 Yir 网关从文本生成视频。",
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
        "label": "Yir Gateway API Key",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "id": "yir-video",
        "label": "Yir Video",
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
        "baseUrl": "https://gateway.yir.ai",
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
            "description": "Yir 模型 ID"
          },
          {
            "name": "prompt",
            "type": "string",
            "required": true,
            "mapping": "input.prompt",
            "description": "文本提示词"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "required": false,
            "mapping": "parameters.aspect_ratio",
            "description": "宽高比"
          },
          {
            "name": "resolution",
            "type": "string",
            "required": false,
            "mapping": "parameters.resolution",
            "description": "分辨率"
          },
          {
            "name": "duration",
            "type": "integer",
            "required": false,
            "mapping": "parameters.duration",
            "description": "视频时长（秒）"
          }
        ],
        "validations": [
          {
            "assert": {
              "$gt": [
                {
                  "$len": {
                    "$trim": {
                      "$ref": "request.extra.idempotencyKey"
                    }
                  }
                },
                0
              ]
            },
            "message": "缺少宿主幂等键，请通过生成任务提交。"
          },
          {
            "assert": {
              "$and": [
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
                      "$len": {
                        "$ref": "request.inputs"
                      }
                    },
                    0
                  ]
                }
              ]
            },
            "message": "Yir 插件仅支持文本输入，请移除参考素材。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/videos/generations",
          "headers": {
            "User-Agent": "open-ai-canvas/2.0.0",
            "Idempotency-Key": {
              "$ref": "request.extra.idempotencyKey"
            }
          },
          "contentType": "application/json",
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "input": {
              "type": "text",
              "prompt": {
                "$ref": "request.prompt"
              }
            },
            "parameters": {
              "aspect_ratio": {
                "$omitEmpty": {
                  "$ref": "request.aspectRatio"
                }
              },
              "resolution": {
                "$omitEmpty": {
                  "$ref": "request.resolution"
                }
              },
              "duration": {
                "$omitEmpty": {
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
                    "else": null
                  }
                }
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/jobs/{{taskId}}",
          "headers": {
            "User-Agent": "open-ai-canvas/2.0.0"
          }
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.id"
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
            "$coalesce": [
              {
                "$ref": "response.error.message"
              },
              {
                "$ref": "response.error.code"
              }
            ]
          },
          "videos": {
            "$ref": "response.result.files"
          },
          "resultEphemeral": true
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
