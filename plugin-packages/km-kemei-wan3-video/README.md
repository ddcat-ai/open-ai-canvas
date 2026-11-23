# 可美 Wan 3.0 Video

独立声明式视频协议插件，版本 `1.0.3`，插件 ID `km-kemei-wan3-video`。一个安装包提供两个请求协议，均使用渠道配置的可美上游模型 ID。

| Provider ID | 用途 | 提交 | 查询 | 取消 |
| --- | --- | --- | --- | --- |
| `km-kemei-wan3-video` | 可美 OpenAI 扁平全参接口，默认推荐 | `POST /v1/video/generations` | `GET /v1/video/generations/{task_id}` | `DELETE /v1/video/generations/{task_id}` |
| `km-kemei-wan3-video-native` | DashScope 原生 `input` / `parameters` 高级透传 | `POST /api/v1/services/aigc/video-generation/video-synthesis` | `GET /api/v1/tasks/{task_id}` | 未声明：可美没有公开确认该原生取消路由 |

## 安装

1. 在「后台 → 插件中心」上传 `km-kemei-wan3-video.yingce-plugin` 并启用。
2. 渠道 Base URL 填 `https://ai.kemeitv.cn`，不要附加 `/v1`。所有操作使用 `originPath: true`。
3. 密钥填可美平台 Token，能力选「视频」，模型 ID 填渠道实际提供的上游型号，例如 `wan3.0-video`，请求协议选上表对应 Provider。
4. 原生协议创建请求自动添加 `X-DashScope-Async: enable`；两个协议都只通过 `Authorization: Bearer <apiKey>` 鉴权，不把密钥放进 URL 或 JSON。

普通生成界面提供宿主 canonical 字段，完整厂商选项通过 `providerOptions.<所选 Provider ID>` JSON 提供：兼容接口用 `providerOptions.km-kemei-wan3-video`，原生接口用 `providerOptions.km-kemei-wan3-video-native`。命名空间必须和所选协议一致。插件不新增完整高级参数编辑 UI，也不自动更改模型计价与输入能力配置。

## 字段与媒体

兼容接口覆盖 `model`、`prompt`、`negative_prompt`、`images` / `image_urls`、`videos`、`audios`、`files`、`links`、`resolution` / `size`、`ratio`、`duration`、`generate_audio`、`watermark`、`web_search`、`seed`。`false` 与种子 `0` 保留。`negative_prompt` 是可美通用视频兼容层字段，Wan3 原生未声明，不保证模型生效；`web_search` 虽转发，但可美明确说明万相忽略它。

媒体支持纯 URL 或 `{ "url": "...", "role": "..." }`，`role` 可写为 `type`；七种角色为 `first_frame`、`last_frame`、`reference_image`、`reference_video`、`reference_audio`、`file`、`link`。canonical 的 `reference` 按媒体类别转换。无角色图片保持网关数量推断：1 张首帧、2 张首尾、3 张以上参考图。视频传递完整文件 URL，不抽取关键帧。

两个协议都禁止首尾帧与参考素材混用。兼容协议按可美文档禁止音频作为唯一参考，允许文件与网页同时参考，且不擅自添加未公开的计数和时长上限；原生协议按官方文档允许音频单独参考，文件与网页二选一，并执行官方角色计数、输出参数范围。这些原生组合经过可美转发的实际支持情况仍需真实渠道验收。

canonical 媒体与高级参数媒体不能同时提供；重复标量必须与 canonical 一致。原生 raw 对象不被合并或重写，因此 `parameters` 必须显式保留已设置的 canonical 输出参数和 `audio` / `watermark`。这是避免宿主报价配置和实际请求不一致的门禁。完整映射、默认值差异、示例与校验边界见 [接口说明](docs/interface.md)。

## 构建与验证边界

在仓库根目录执行：

```powershell
bun plugin-packages/km-kemei-wan3-video/source.mjs
bun plugin-packages/embed-documentation.mjs km-kemei-wan3-video
bun plugin-packages/km-kemei-wan3-video/verify-options.mjs
powershell -NoProfile -ExecutionPolicy Bypass -File plugin-packages/km-kemei-wan3-video/package.ps1
```

`source.mjs` 只生成本包的声明式 `manifest.json`；实际运行不加载 JavaScript，不使用 `host:` 适配器。`docs/options.schema.json` 是随包提供的调用方 JSON Schema，宿主不会自动执行它。DSL 校验覆盖可表达的语义，类型、完整 Base64、真实 URL 可访问性及素材元数据限制仍由调用方、宿主和上游验证。

1.0.1 修复兼容接口将小写分辨率发送给上游而触发 InvalidParameter 的问题：`resolution` 和 `size` 去除首尾空白并统一大写，只接受 `1080P`、`720P`、`480P`，重复值按相同规则比较；未设置时保持省略，不补默认分辨率。

异步任务 ID 不代表创建幂等，插件没有声明 `idempotentCreate`，不得因媒体保存失败重复创建。输出 `resultEphemeral: true` 交给同一任务保存，响应中的可代理 `content_url` 优先。取消操作只转发上游 DELETE，不承诺已停止生成或退款，不把空响应视作退款凭证。

## 协议依据

- [可美万相视频公开正文](https://ai.kemeitv.cn/api/v1/plugins/docs-api/public/docs/14?lang=zh)：OpenAI 扁平字段、角色、数量推断、场景与原生路由。
- [可美视频接口公开正文](https://ai.kemeitv.cn/api/v1/plugins/docs-api/public/docs/19?lang=zh)：通用参数、异步查询、DELETE 取消。
- [可美 DashScope 原生正文](https://ai.kemeitv.cn/api/v1/plugins/docs-api/public/docs/26?lang=zh)：原生路由与 input/parameters 透传。
- [可美鉴权公开正文](https://ai.kemeitv.cn/api/v1/plugins/docs-api/public/docs/2?lang=zh)、[用户文档入口](https://ai.kemeitv.cn/docs/quickstart/doc0002)：Base URL 与 Bearer 鉴权。
- [阿里云 Wan 3.0 视频 API](https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference)：原生 `input.media`、七个 `parameters` 字段、角色计数与媒体规格。

可美协议优先决定兼容层行为；官方文档决定原生结构。公开资料不是已通过真实渠道验证的保证。
