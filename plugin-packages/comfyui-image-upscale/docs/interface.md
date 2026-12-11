# 接口字段

协议使用 ComfyUI 原生接口与 `image` 处理能力，并声明 `imageOperation: "upscale"`。`POST /upload/image` 上传一张源图，`POST /prompt` 提交工作流，`GET /history/{prompt_id}` 读取状态与输出节点，`GET /view` 下载结果。

插件接受图片扩展参数 `upscaleModel` 和 `scale`。`upscaleModel` 取插件声明的四个模型名称，省略时使用 SeedVR2。`scale` 可取 `2` 或 `4`。参考图尺寸由宿主读取。通用、动漫和 UltraSharp 共享同一组节点并按模型选择加载权重，用源图宽高计算目标尺寸。SeedVR2 将倍率传入超分前的缩放节点。工作流使用所选渠道地址，ComfyUI 原生接口使用无 Key 鉴权配置。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "comfyui-image-upscale",
  "name": "ComfyUI · 图片高清",
  "version": "4.0.0",
  "author": "影策",
  "description": "通过 ComfyUI 工作流执行 SeedVR2、Real-ESRGAN 或 UltraSharp 图片高清。",
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "runtime": {
    "backend": "declarative"
  },
  "contributes": {
    "providers": [
      {
        "id": "comfyui-image-upscale",
        "label": "ComfyUI · 图片高清",
        "kind": "processing",
        "imageOperation": "upscale",
        "capabilities": [
          "image"
        ],
        "scopes": [
          "admin.system-channel",
          "canvas"
        ],
        "auth": {
          "type": "none"
        },
        "detachedPolling": true,
        "imageParameters": [
          {
            "name": "upscaleModel",
            "label": "模型选择",
            "type": "string",
            "values": [
              "SeedVR2 · 图片超分",
              "Real-ESRGAN · 通用超分",
              "UltraSharp · 清晰增强",
              "Real-ESRGAN · 动漫超分"
            ],
            "default": "SeedVR2 · 图片超分",
            "binding": "providerOptions.comfyui-image-upscale.upscaleModel"
          },
          {
            "name": "scale",
            "label": "放大倍数",
            "type": "integer",
            "values": [
              2,
              4
            ],
            "default": 2,
            "binding": "providerOptions.comfyui-image-upscale.scale"
          }
        ],
        "upload": {
          "method": "POST",
          "path": "/upload/image",
          "originPath": true,
          "contentType": "multipart/form-data",
          "kinds": [
            "image"
          ],
          "body": {
            "type": "input"
          },
          "files": [
            {
              "name": "image",
              "source": {
                "$ref": "media.value"
              },
              "filename": {
                "$concat": [
                  "yingce-hd-",
                  {
                    "$ref": "request.extra.idempotencyKey"
                  },
                  ".png"
                ]
              }
            }
          ],
          "id": {
            "$ref": "response.name"
          }
        },
        "requestBindings": [
          {
            "name": "upscaleModel",
            "value": {
              "$coalesce": [
                {
                  "$ref": "request.providerOptions.comfyui-image-upscale.upscaleModel"
                },
                "SeedVR2 · 图片超分"
              ]
            }
          },
          {
            "name": "scale",
            "value": {
              "$ref": "request.providerOptions.comfyui-image-upscale.scale"
            }
          },
          {
            "name": "seedvr2",
            "value": {
              "$eq": [
                {
                  "$ref": "bindings.upscaleModel"
                },
                "SeedVR2 · 图片超分"
              ]
            }
          },
          {
            "name": "upscaleWeight",
            "value": {
              "$switch": {
                "cases": [
                  {
                    "when": {
                      "$eq": [
                        {
                          "$ref": "bindings.upscaleModel"
                        },
                        "Real-ESRGAN · 通用超分"
                      ]
                    },
                    "then": "RealESRGAN_x4plus.pth"
                  },
                  {
                    "when": {
                      "$eq": [
                        {
                          "$ref": "bindings.upscaleModel"
                        },
                        "UltraSharp · 清晰增强"
                      ]
                    },
                    "then": "4x-UltraSharp.pth"
                  },
                  {
                    "when": {
                      "$eq": [
                        {
                          "$ref": "bindings.upscaleModel"
                        },
                        "Real-ESRGAN · 动漫超分"
                      ]
                    },
                    "then": "RealESRGAN_x4plus_anime_6B.pth"
                  }
                ]
              }
            }
          }
        ],
        "validations": [
          {
            "assert": {
              "$or": [
                {
                  "$ref": "bindings.seedvr2"
                },
                {
                  "$ref": "bindings.upscaleWeight"
                }
              ]
            },
            "message": "当前 ComfyUI 图片高清模型不受支持"
          },
          {
            "assert": {
              "$in": [
                {
                  "$ref": "bindings.scale"
                },
                [
                  2,
                  4
                ]
              ]
            },
            "message": "ComfyUI 图片高清支持 2× 或 4×"
          },
          {
            "assert": {
              "$ref": "request.images.0.uploadId"
            },
            "message": "ComfyUI 没有返回上传图片的文件名"
          },
          {
            "assert": {
              "$or": [
                {
                  "$ref": "bindings.seedvr2"
                },
                {
                  "$and": [
                    {
                      "$gt": [
                        {
                          "$ref": "request.images.0.metadata.width"
                        },
                        0
                      ]
                    },
                    {
                      "$gt": [
                        {
                          "$ref": "request.images.0.metadata.height"
                        },
                        0
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "无法读取源图片尺寸"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/prompt",
          "originPath": true,
          "body": {
            "client_id": {
              "$ref": "request.extra.idempotencyKey"
            },
            "prompt": {
              "$merge": [
                {
                  "1": {
                    "class_type": "LoadImage",
                    "inputs": {
                      "image": {
                        "$ref": "request.images.0.uploadId"
                      }
                    }
                  }
                },
                {
                  "$if": {
                    "condition": {
                      "$ref": "bindings.seedvr2"
                    },
                    "then": {
                      "2": {
                        "class_type": "JoinImageWithAlpha",
                        "inputs": {
                          "image": [
                            "1",
                            0
                          ],
                          "alpha": [
                            "1",
                            1
                          ]
                        }
                      },
                      "3": {
                        "class_type": "ResizeImageMaskNode",
                        "inputs": {
                          "input": [
                            "2",
                            0
                          ],
                          "resize_type": "scale by multiplier",
                          "scale_method": "lanczos",
                          "resize_type.multiplier": {
                            "$ref": "bindings.scale"
                          }
                        }
                      },
                      "4": {
                        "class_type": "SeedVR2Preprocess",
                        "inputs": {
                          "resized_images": [
                            "3",
                            0
                          ]
                        }
                      },
                      "5": {
                        "class_type": "UNETLoader",
                        "inputs": {
                          "unet_name": "seedvr2_3b_int8_convrot.safetensors",
                          "weight_dtype": "default"
                        }
                      },
                      "6": {
                        "class_type": "VAELoader",
                        "inputs": {
                          "vae_name": "seedvr2_ema_vae_fp16.safetensors"
                        }
                      },
                      "7": {
                        "class_type": "VAEEncodeTiled",
                        "inputs": {
                          "vae": [
                            "6",
                            0
                          ],
                          "pixels": [
                            "4",
                            0
                          ],
                          "overlap": 128,
                          "tile_size": 512,
                          "temporal_size": 4096,
                          "temporal_overlap": 8
                        }
                      },
                      "8": {
                        "class_type": "SeedVR2Conditioning",
                        "inputs": {
                          "model": [
                            "5",
                            0
                          ],
                          "vae_conditioning": [
                            "7",
                            0
                          ]
                        }
                      },
                      "9": {
                        "class_type": "KSampler",
                        "inputs": {
                          "cfg": 1,
                          "seed": 755111314014880,
                          "model": [
                            "5",
                            0
                          ],
                          "steps": 1,
                          "denoise": 1,
                          "negative": [
                            "8",
                            1
                          ],
                          "positive": [
                            "8",
                            0
                          ],
                          "scheduler": "simple",
                          "latent_image": [
                            "7",
                            0
                          ],
                          "sampler_name": "euler"
                        }
                      },
                      "10": {
                        "class_type": "VAEDecodeTiled",
                        "inputs": {
                          "vae": [
                            "6",
                            0
                          ],
                          "overlap": 128,
                          "samples": [
                            "9",
                            0
                          ],
                          "tile_size": 512,
                          "temporal_size": 4096,
                          "temporal_overlap": 8
                        }
                      },
                      "11": {
                        "class_type": "SeedVR2PostProcessing",
                        "inputs": {
                          "images": [
                            "10",
                            0
                          ],
                          "color_correction_method": "lab",
                          "original_resized_images": [
                            "3",
                            0
                          ]
                        }
                      },
                      "12": {
                        "class_type": "SaveImage",
                        "inputs": {
                          "images": [
                            "11",
                            0
                          ],
                          "filename_prefix": "Yingce/ImageUpscale/SeedVR2"
                        }
                      }
                    },
                    "else": {
                      "2": {
                        "class_type": "UpscaleModelLoader",
                        "inputs": {
                          "model_name": {
                            "$ref": "bindings.upscaleWeight"
                          }
                        }
                      },
                      "3": {
                        "class_type": "ImageUpscaleWithModel",
                        "inputs": {
                          "image": [
                            "1",
                            0
                          ],
                          "upscale_model": [
                            "2",
                            0
                          ]
                        }
                      },
                      "4": {
                        "class_type": "ImageScale",
                        "inputs": {
                          "image": [
                            "3",
                            0
                          ],
                          "crop": "disabled",
                          "upscale_method": "lanczos",
                          "width": {
                            "$multiply": [
                              {
                                "$ref": "request.images.0.metadata.width"
                              },
                              {
                                "$ref": "bindings.scale"
                              }
                            ]
                          },
                          "height": {
                            "$multiply": [
                              {
                                "$ref": "request.images.0.metadata.height"
                              },
                              {
                                "$ref": "bindings.scale"
                              }
                            ]
                          }
                        }
                      },
                      "12": {
                        "class_type": "SaveImage",
                        "inputs": {
                          "images": [
                            "4",
                            0
                          ],
                          "filename_prefix": "Yingce/ImageUpscale/Model"
                        }
                      }
                    }
                  }
                }
              ]
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/history/{{taskId}}",
          "originPath": true
        },
        "response": {
          "taskIdPaths": [
            "prompt_id"
          ],
          "errorPaths": [
            "error"
          ],
          "status": {
            "$switch": {
              "cases": [
                {
                  "when": {
                    "$eq": [
                      {
                        "$get": [
                          {
                            "$ref": "response"
                          },
                          {
                            "$ref": "taskId"
                          },
                          "status",
                          "status_str"
                        ]
                      },
                      "success"
                    ]
                  },
                  "then": "succeeded"
                },
                {
                  "when": {
                    "$eq": [
                      {
                        "$get": [
                          {
                            "$ref": "response"
                          },
                          {
                            "$ref": "taskId"
                          },
                          "status",
                          "status_str"
                        ]
                      },
                      "error"
                    ]
                  },
                  "then": "failed"
                },
                {
                  "when": {
                    "$eq": [
                      {
                        "$get": [
                          {
                            "$ref": "response"
                          },
                          {
                            "$ref": "taskId"
                          },
                          "status",
                          "status_str"
                        ]
                      },
                      "interrupted"
                    ]
                  },
                  "then": "cancelled"
                }
              ],
              "default": "pending"
            }
          },
          "message": {
            "$get": [
              {
                "$ref": "response"
              },
              {
                "$ref": "taskId"
              },
              "status",
              "status_str"
            ]
          },
          "images": {
            "$map": {
              "from": {
                "$get": [
                  {
                    "$ref": "response"
                  },
                  {
                    "$ref": "taskId"
                  },
                  "outputs",
                  "12",
                  "images"
                ]
              },
              "as": "image",
              "in": {
                "url": {
                  "$concat": [
                    "/view?filename=",
                    {
                      "$queryEscape": {
                        "$ref": "image.filename"
                      }
                    },
                    "&subfolder=",
                    {
                      "$queryEscape": {
                        "$ref": "image.subfolder"
                      }
                    },
                    "&type=output"
                  ]
                }
              }
            }
          },
          "resultEphemeral": true
        }
      }
    ]
  }
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
