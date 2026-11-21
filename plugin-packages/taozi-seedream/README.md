# 桃子 Seedream 5.5

桃子（taozi.token6688.com）是 GT / OpenAI 兼容中转站。本插件按官方文档使用 `POST /api/v1/model-runtime/invoke` 做真异步图片提交，再轮询 `GET /v1/tasks/{task_id}` 取结果，避开同步出图约 5 秒后开始的保活字节、固定 200 状态码和 900 秒上限。参考图通过 `attachments` 传公网 URL；`mode` 按参考图数量自动选 text-to-image / image-edit / multi-reference，也可用 providerOptions 覆盖。

后端从生成的 `taozi-seedream.yingce-plugin` 包加载，不依赖系统内置 `host:` 适配器。

完整接口见 [docs/interface.md](docs/interface.md)。
