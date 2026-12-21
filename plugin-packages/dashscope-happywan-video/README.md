# DashScope HappyWan Video

在渠道里选择「DashScope HappyWan Video」，Base URL 填写 `https://{WorkspaceId}.{region}.maas.aliyuncs.com`，API Key、模型和地域必须一致。按账号开放情况填写上游模型 ID（`happywan`、`happywan-prime` 或 `happywan-prime-us`），再配置时长、分辨率、画幅和价格。

后端从生成的 `dashscope-happywan-video.yingce-plugin` 包加载，不依赖系统内置 `host:` 适配器。

完整接口见 [docs/interface.md](docs/interface.md)。
