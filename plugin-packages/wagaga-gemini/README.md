# WagaAI Gemini generateContent

该目录是独立官方协议插件源码。后端从生成的 `wagaga-gemini.yingce-plugin` 包加载，不依赖系统内置 `host:` 适配器。

完整接口见 [docs/interface.md](docs/interface.md)。

输入媒体由 provider 的 `inputMedia` 明确声明，视频支持 `url` 与 `data-uri`。合同检查历史消息与当前素材的有效引用、传输、MIME、数量、原文件字节、完整 Data URI 长度及可得时长；未声明数值上限表示由宿主与模型能力取交集，不代表供应商无限制。无需配置原生视频协议名称白名单。 当前素材与历史多模态内容统一映射到 `request.textMessages`，保持顺序并发送 inlineData/fileData；无效内容在发送前拒绝。

视频合同 `includesAudio: true` 表示完整视频及其音轨进入 Gemini 多模态理解；音频独立输入支持 `url` 与 `data-uri`。

`includesAudio: true` 表示协议传递完整视频并保留文件内音轨；这是传输能力声明，具体模型是否理解声音及效果仍须按所选渠道验收，不保证所有供应商模型具有相同能力。
