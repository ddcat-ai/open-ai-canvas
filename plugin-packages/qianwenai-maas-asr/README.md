# 千问 AI 平台语音识别

为 `qwen-audio-3.1-asr-flash` 提供千问 AI 平台原生 HTTP 转写协议。输入一段不超过 5 分钟的音频，输出文字。智能剪辑另读取原生分句时间戳。

在系统渠道的「音频」能力下选择本协议。使用千问 AI 平台的渠道地址及凭证，上游模型填写 `qwen-audio-3.1-asr-flash`。插件不创建渠道、不启用模型，也不设置积分价格。

v2.0.0 沿用 `qianwenai-maas-asr` 标识。若已安装 v1.0.0，请导入新包或使用已包含新包的后端，在渠道模型中将能力改为「音频」并绑定 v2.0.0。旧发行版保留历史配置。

[接入说明](docs/interface.md) · [官方模型说明](https://platform.qianwenai.com/docs/models/qwen-audio-3-1-asr-flash) · [官方 HTTP API](https://platform.qianwenai.com/docs/api-reference/speech-recognition/qwen-audio-asr/http-api)
