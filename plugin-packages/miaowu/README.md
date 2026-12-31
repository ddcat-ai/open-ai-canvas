# 喵呜 API

[喵呜 API](https://api.miaowuai.store/pricing) 是独立第三方 AI 多模态 API 中转服务（与字节跳动、OpenAI、Google、Midjourney 等无官方隶属关系），聚合 Seedance 2.6 / 2.5 / 2.0 系列、HappyWan 等异步视频模型，以及 GPT Image 2 / 2.5 / 2.6、Nano Banana 2 / 3、Midjourney、Seedream 等异步图片模型。本插件通过声明式协议将影策接入喵呜 API 的异步图片接口（`POST /v1/images`）与异步视频接口（`POST /v1/videos`）。

## 为什么需要单独插件

- **异步图片协议（`miaowu-images`）**：喵呜的 `dream-image` 端点采用 OpenAI 风格异步任务流程（`POST /v1/images` 提交 → `GET /v1/images/{id}` 轮询 → 返回 `url` 或通过带 Bearer 鉴权的 `GET /v1/images/{id}/content` 拉取成图），请求体使用 `ratio`、`resolution` 与 `image_urls` 字段，通用同步 `openai-images` 协议无法直接适配。
- **JSON 全模态视频协议（`miaowu-videos`）**：喵呜的 `openai-video` 端点接受 `application/json` 请求体，通过 `seconds`、`ratio`、`resolution` 及 `image_urls` / `video_urls` / `audio_urls` 传参，支持多图、参考视频与参考音频组合输入，并在结果地址缺省时回退到 `GET /v1/videos/{id}/content`。

## 获取 API Key 与模型广场

- 模型广场与实时参数/定价：[https://api.miaowuai.store/pricing](https://api.miaowuai.store/pricing)
- 接口文档：[https://api.miaowuai.store/docs/openai-videos](https://api.miaowuai.store/docs/openai-videos)
- 控制台（创建 `Bearer` API Key）：[https://api.miaowuai.store/dashboard](https://api.miaowuai.store/dashboard)

## 接入步骤

1. 在喵呜 API 控制台创建 API Key（`Authorization: Bearer <API_KEY>`）。
2. 管理员打开影策「插件管理」，确认 `喵呜 API`（`miaowu`）插件已启用（旧版影策可通过「上传插件」安装 `miaowu.yingce-plugin`）。
3. 打开「渠道与模型」，新建渠道：
   - Base URL 填写 `https://api.miaowuai.store`
   - 填写 API Key 并保存
4. 导入或新增需要使用的模型，按能力分配协议：
   - 图片模型（`dream-image` 端点）：能力选「图片」，调用协议选「喵呜图片 `/v1/images`」（`miaowu-images`）。
   - 视频模型（`openai-video` 端点）：能力选「视频」，调用协议选「喵呜视频 `/v1/videos`」（`miaowu-videos`）。
5. **重要（逐模型参数约束）**：喵呜不同型号允许的分辨率、画幅、时长区间与参考素材上限差异较大（例如部分图片模型仅支持 `1080p` 且上限 5 或 10 张参考图；部分 Seedance 型号不支持 `video_urls` 或时长仅限 4–15 秒）。请在影策「编辑参数」中对照喵呜模型广场各卡片的 `API` 参数表准确填写每个模型的时长、分辨率、画幅与参考素材上限，避免沿用通用默认值被上游以 400 拒绝。

## 参考素材与结果存储

- 两个协议均声明 `requiresPublicMediaUrls: true`，所有参考图、参考视频和参考音频必须为公网可访问的 HTTP(S) URL。
- 上游返回的结果链接带时效性，协议已声明 `resultEphemeral: true`，宿主在任务完成后会立即下载并持久化到本地/对象存储；若轮询响应未直接给出 `url`，宿主会自动携带渠道 `Bearer` 密钥访问 `/content` 端点拉取。

## 费用边界

仅在管理员配置喵呜渠道并由用户主动发起生成任务时触发外部请求，上游费用由渠道 API Key 对应账户承担；影策站内面向用户的积分售价由管理员在渠道模型中单独配置。

完整接口见 [docs/interface.md](docs/interface.md)。
