# ModelHub

[ModelHub](https://modelhub.cc/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin) 是独立第三方 AI 多模态 API 路由网关（与字节跳动、火山引擎、OpenAI、Google 无官方隶属关系），聚合 Seedance 2.6 / 2.6-flash / 2.5 / 2.5-flash / 2.0 / 2.0-fast / 2.0-mini、HappyWan、Kling 4.5 Preview 等视频模型，以及 Seedream 5.5、GPT Image 2 / 2.5 / 2.6、Nano Banana 2 / 3 等图片模型。本插件将影策的视频与图片生成接入 ModelHub 原生接口 `https://modelhub.cc`。

## 获取 API Key 与文档

- 中文快速开始与控制台（创建 API Key）：[https://modelhub.cc/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin](https://modelhub.cc/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin)
- English Quick Start & API Key：[https://modelhub.cc/en/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin](https://modelhub.cc/en/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin)
- 公开免鉴权模型目录：`GET https://modelhub.cc/v1/models`
- 公开免鉴权实时定价：`GET https://modelhub.cc/api/pricing`

## 接入步骤

1. 打开上面的快速开始页面并登录 ModelHub 控制台创建 API Key（`Bearer` 鉴权）。
2. 管理员打开影策「插件管理」，确认内置插件 `ModelHub` 处于「已开放」状态（旧版影策可通过「上传插件」安装 `modelhub.yingce-plugin`）。
3. 打开「渠道与模型」，新建渠道：
   - Base URL 填写 `https://modelhub.cc`
   - 模型目录格式保持 OpenAI `/models`（将请求 `GET https://modelhub.cc/v1/models`）
   - 填写 API Key 并保存
4. 点击「读取模型」并导入所需模型（当前在售视频模型 10 个、图片模型 8 个）。
5. 按能力批量分配协议：
   - 视频模型（`seedance-2.6`、`seedance-2.6-flash`、`seedance-2.5`、`seedance-2.5-flash`、`seedance-2.0`、`seedance-2.0-fast`、`seedance-2.0-mini`、`happywan`、`happywan-prime`、`kling-4.5-preview`）：类型选「视频」，调用协议选「ModelHub 视频」（`modelhub-video`），系统会自动套用对应型号的默认能力预设。
   - 图片模型（`seedream-5.5`、`gpt-image-2.6-flare`、`gpt-image-2.6-sunburst`、`gpt-image-2.5-flare`、`gpt-image-2.5-sunburst`、`gpt-image-2`、`nano-banana-3`、`nano-banana-2`）：类型选「图片」，调用协议选「ModelHub 图片」（`modelhub-image`）。
6. 按站内运营策略配置积分定价并启用模型与渠道。

## 参考素材说明

- 本插件通过 JSON 向 ModelHub 原生接口发送参考素材，要求参考图片、参考视频和参考音频为公网可访问的 HTTPS URL（已声明 `requiresPublicMediaUrls: true`）。
- 视频全模态参考（`omni_reference`）按顺序映射到 `image_file_1..N`、`video_file_1..N`、`audio_file_1..N`，可在提示词中使用 `@image_file_1`、`@video_file_1`、`@audio_file_1` 引用素材；首尾帧模式（`first_last_frames`）将首帧、尾帧依次映射到 `image_file_1`、`image_file_2`。
- 图片无参考图时调用 `POST /v1/images/generations`，带参考图时自动切换至 `POST /v1/images/compositions` 并传入 `images` 数组。

## 计费

ModelHub 按平台积分计费，失败或审核拦截的任务由平台自动退还预占积分；实时费率以 `GET https://modelhub.cc/api/pricing` 返回为准。影策站内对终端用户的积分售价由管理员在渠道模型中独立配置。

完整接口见 [docs/interface.md](docs/interface.md)。
