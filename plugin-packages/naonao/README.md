# 闹闹API

导入后，在「渠道与模型」填写服务商当前的 API Base URL 和 Key。渠道模型选择「闹闹API」，填写上游模型 ID，按模型实际能力配置素材种类和数量。使用参考素材时，在「支持模式」启用全模态参考，画布选择「全能参考」。

后端从生成的 `naonao.yingce-plugin` 包加载，不依赖系统内置 `host:` 适配器。

完整接口见 [docs/interface.md](docs/interface.md)。
