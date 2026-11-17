# Xiaomi MiMo 全模型协议插件

七个现行模型、五个独立Provider，覆盖Chat、Responses、Anthropic、ASR和TTS/音色克隆/音色设计。使用官方 https://api.xiaomimimo.com 与Bearer鉴权，不调用虚构音频端点。

- 完整字段、嵌套union、返回、SSE与宿主限制：[接口合同](docs/interface.md)。
- 调用方JSON Schema：[options.schema.json](docs/options.schema.json)。
- 七模型示例与反例：[examples.json](docs/examples.json)，运行 `bun validate.mjs` 验证。
- 运行 `bun source.mjs` 重建manifest/README/接口/schema/示例，再运行 `powershell -ExecutionPolicy Bypass -File ./package.ps1` 生成同级yingce-plugin。安装包只执行manifest DSL，不运行这些生成脚本。
- 运行 `powershell -ExecutionPolicy Bypass -File ./verify-package.ps1`，通过Go临时overlay调用真实ParsePluginPackage和LoadInstalledProviders，不修改backend源码。

交付使用同级 xiaomi-mimo-all-models.zip：先解压，再逐个导入五个独立.yingce-plugin，外层ZIP不能直接导入。每个独立包根ID等于其Provider ID，完整docs/schema共享；不要同时安装组合包和单包，以免Provider ID重复。组合包在源码目录combined/xiaomi-mimo.yingce-plugin中保留供开发使用，避免被顶层官方包扫描发现；旧宿主注册表按缩进后长度检查时可能无法安装组合包。

namespace/provider ID/frontend selected ID保持一致。完整native body可透传；统一输入冲突与已知不支持字段在BuildCreate拒绝，Agent原生字段由调用方与上游校验。TTS当前只运行非流JSON音频，stream:true明确失败；PCM原始字节可保存但不承诺浏览器直接播放。没有使用真实Key、请求收费模型或安装生产。
