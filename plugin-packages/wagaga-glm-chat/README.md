# WagaAI GLM Chat

该目录是 WagaAI 官方 OpenAI Chat Completions 协议适配包源码。后端从生成的 `wagaga-glm-chat.yingce-plugin` 加载，不依赖系统内置 `host:` 适配器。

- Provider ID：`wagaga-glm-chat`
- 默认 Base URL：`https://api.lk888.ai`
- 模型：`glm-5.3-flash`（也支持同端点上的 `glm-5.3`、`glm-5.3-flashx`）
- 创建：`POST /v1/chat/completions`
- 鉴权：`Authorization: Bearer <API_KEY>`
- 支持：文本对话、图像输入（`image_url`，公网 URL）、视频输入（`video_url`，公网 URL）、流式 SSE、工具调用、结构化输出

完整接口见 [docs/interface.md](docs/interface.md)。
