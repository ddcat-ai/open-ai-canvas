# 可美 Qwen3.8 Omni Flash

影策可导入的独立声明式协议插件，支持文字、图片、完整视频（含原音轨）与音频输入，返回文本及可选思考内容。支持同步 JSON、SSE 流式与 Agent 工具调用。不会把完整视频静默替换成关键帧，也不会创建图片或视频生成任务。

## 安装与选择

1. 在「后台 → 插件中心」上传 `km-kemei-qwen-omni.yingce-plugin` 并启用。
2. 系统渠道 Base URL 填 `https://ai.kemeitv.cn/v1`，密钥填可美平台 Token。
3. 模型 ID 填 `qwen3.8-omni-flash`，以渠道实际开放的名称和权限为准。能力选择「文字」，请求协议选择「可美 Qwen3.8 Omni Flash」（`km-kemei-qwen-omni`）。
4. 在模型能力中按平台实际限制开启图片输入、视频识别（`maxImages > 0`、`maxVideos > 0`），并设置大小限制。插件不会自动更改已有模型能力或计价。
5. 用于商品视频时，在「分析与声音模型」选择此模型。原生视频支持由插件 `inputMedia.video` 合同决定，无需名称白名单。

该模型只输出文字；音频和视频属于输入参考，不能将渠道能力配置为视频生成或 TTS。

完整字段、示例和限制见 [接口说明](docs/interface.md)。

## 资料与验证边界

- [用户提供的可美快速入门](https://ai.kemeitv.cn/docs/quickstart/doc0002)：鉴权与接入入口。
- [可美 Chat 文档正文](https://ai.kemeitv.cn/api/v1/plugins/docs-api/public/docs/5?lang=zh)：OpenAI 兼容端点与图片、音频、视频消息块。
- [阿里云 Qwen Omni 调用指南](https://www.alibabacloud.com/help/en/model-studio/qwen-omni)：Qwen3.8 的完整音视频与混合输入、文本输出、同步和流式调用。
- [OpenAI 兼容接口参数](https://www.alibabacloud.com/help/en/model-studio/qwen-api-via-openai-chat-completions)：Qwen `input_audio.data` 接受 HTTP URL 或完整 Base64 Data URI，`format` 必填。

可美公开文档没有逐模型兼容矩阵。插件按平台通用 Chat 契约与 Qwen3.8 官方字段实现，使用模拟服务验证请求和响应，不代表已验证该平台对模型的上架权限、扩展参数、格式限额及真实效果。不自动重试收费请求，也不写入任何真实 Token。

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 `url` 与 `data-uri`。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。 视频包含音轨理解，`maxEncodedBytes: 9999999` 按每项完整 Data URI 长度执行（官方要求小于 10 MB）；每次最多 64 段、每段最多 7200 秒。图片保守统一最多 250 张，音频每段最多 10800 秒；原文件大小仍由宿主预算限制。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。
