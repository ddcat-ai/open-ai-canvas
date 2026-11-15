# A6api

A6api 模型网关协议插件。统一入口 `https://api.a6api.com`，OpenAI 兼容（`Authorization: Bearer <api_key>`）。

## Providers

| Provider | 能力 | 端点 |
|---|---|---|
| a6api-chat | text | POST /chat/completions |
| a6api-image | image | POST /images/generations、POST /images/edits |

## 配置

在渠道中填写 API Key（A6api 控制台创建，形如 `sk-xxxxxxxx`），baseUrl 使用 `https://api.a6api.com`。

## 说明

- 模型名以 A6api 模型市场当前列表为准。
- 图像编辑（带参考图）走 `/images/edits` multipart 请求。
- 错误体为 OpenAI 风格，携带 `request_id`。

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 `url` 与 `data-uri`。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。

音频合同只声明已实现的 WAV/MP3 `data-uri`；历史 `input_audio` 与当前内联音频统一发送标准 `input_audio: {data: 原始Base64, format}`，不声明远程音频 URL。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。
