# OpenAI Audio Transcriptions

该目录是独立官方协议插件源码，用于接入 OpenAI 标准语音转文字接口（`POST /v1/audio/transcriptions`，`multipart/form-data`），兼容 OpenAI Whisper、`gpt-4o-transcribe` 及各类 OpenAI 兼容网关。

## 使用方法

1. 在管理端「渠道管理」中选择或新增 OpenAI 兼容渠道并配置 `apiKey`。
2. 添加**音频模型**（例如 `whisper-1` 或 `gpt-4o-transcribe`），模型能力选择 **音频**，调用协议选择 **OpenAI Audio Transcriptions（语音转文字）**，在「积分定价」中按需配置价格（设为 `0` 表示免费开放；设为按次或按秒单价则自动按该价格扣减用户积分）并启用模型与渠道。
3. 启用后，创作端与 Agent 助手输入栏的麦克风按钮将自动切换为服务端语音转文字（`POST /api/audio/transcriptions`）；未配置或停用该类模型时，前端保持回退到浏览器自带的 Web Speech API。

完整接口见 [docs/interface.md](docs/interface.md)。
