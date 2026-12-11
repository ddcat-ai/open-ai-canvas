# ComfyUI · 图片高清

在每个 ComfyUI 系统渠道中绑定一个「ComfyUI · 图片高清」模型，并选择新版协议。画布的「渠道与模型」决定算力服务器，「模型选择」决定高清算法。插件将源图片上传到所选服务器，按算法构建同一个工作流模板中的对应分支，轮询并保存结果。

| 模型选择 | 所需权重 |
| --- | --- |
| SeedVR2 · 图片超分 | `seedvr2_3b_int8_convrot.safetensors`、`seedvr2_ema_vae_fp16.safetensors` |
| Real-ESRGAN · 通用超分 | `RealESRGAN_x4plus.pth` |
| UltraSharp · 清晰增强 | `4x-UltraSharp.pth` |
| Real-ESRGAN · 动漫超分 | `RealESRGAN_x4plus_anime_6B.pth` |

支持 2× 和 4×，沿用参考工作流的倍率设置。SeedVR2 将倍率传给模型前的缩放节点。其余三种工作流走原生 4× 模型，再按源图尺寸与所选倍率进行 Lanczos 缩放。
