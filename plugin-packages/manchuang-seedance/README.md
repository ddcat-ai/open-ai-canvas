# 漫创 Seedance

请使用支持 `metadata-reference-images` 参考图布局和 `poll.intervalSeconds` 的影策后端。在漫创渠道的模型设置中，将 `seedance2.0-fast（db渠道）` 和 `seedance2.0-mini（极速特价）` 分别绑定到本插件并应用对应型号的能力预设。两款都生成 15 秒、720p 视频。项目画幅写入 `metadata.ratio`。

后端从生成的 `manchuang-seedance.yingce-plugin` 包加载，不依赖系统内置 `host:` 适配器。

完整接口见 [docs/interface.md](docs/interface.md)。
