# WagaAI GLM Chat

该目录是 WagaAI 官方 OpenAI Chat Completions 协议适配包源码。后端从生成的 `wagaga-glm-chat.yingce-plugin` 加载，不依赖系统内置 `host:` 适配器。

- Provider ID：`wagaga-glm-chat`
- 默认 Base URL：`https://api.lk888.ai`
- 模型：`glm-5.3-flash`（也支持同端点上的 `glm-5.3`、`glm-5.3-flashx`）
- 创建：`POST /v1/chat/completions`
- 鉴权：`Authorization: Bearer <API_KEY>`
- 支持：文本对话、图像输入（`image_url`，公网 URL）、视频输入（`video_url`，公网 URL）、流式 SSE、工具调用、结构化输出

完整接口见 [docs/interface.md](docs/interface.md)。

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 仅 `url`（公网 HTTP(S)）。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。
