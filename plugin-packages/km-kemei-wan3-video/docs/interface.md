# 可美 Wan 3.0 Video 完整接口契约

## 身份、鉴权与请求路径

插件 `km-kemei-wan3-video` 版本 `1.0.3`，能力 `video`。默认 Base URL `https://ai.kemeitv.cn`（无 `/v1`）。配置只有必填 secret `apiKey`，由宿主注入 `Authorization: Bearer <apiKey>`。请求体及 URL 不包含 Token。权限为 `generation.run`、`media.read`；支持系统渠道、自定义渠道、画布、创作与 Agent 任务入口，Agent 作用域不代表支持聊天工具调用。

| Profile / Provider | 创建 | 轮询 | 取消 |
| --- | --- | --- | --- |
| OpenAI：`km-kemei-wan3-video` | `POST /v1/video/generations` | `GET /v1/video/generations/{task_id}` | `DELETE /v1/video/generations/{task_id}` |
| 原生：`km-kemei-wan3-video-native` | `POST /api/v1/services/aigc/video-generation/video-synthesis`，加 `X-DashScope-Async: enable` | `GET /api/v1/tasks/{task_id}` | 不声明：可美未确认原生取消路径 |

全部路径设置 `originPath: true`，JSON 请求使用 `application/json`。可美也公开兼容查询别名 `/v1/tasks/{task_id}`，本插件固定采用表内路径。原生七字段与原生默认值仅用于原生 profile，不推断为扁平接口的额外能力。

## canonical 映射与冲突规则

| canonical 字段 | 类型 | OpenAI 上游 | 原生上游 | 规则 |
| --- | --- | --- | --- | --- |
| `model` | string | `model` | `model` | 传渠道配置的上游模型 ID，例如 `wan3.0-video`；高级同名值须一致 |
| `prompt` | string | `prompt` | `input.prompt` | 兼容必填；原生 prompt 或 media 至少其一 |
| `images` | media[] | `images` | `input.media[].{type,url}` | URL/Data URI，按 order 排序；reference 映射 reference_image |
| `videos` | media[] | `videos` | 同上 | 完整视频 URL，reference 映射 reference_video |
| `audios` | media[] | `audios` | 同上 | 音频 URL，reference 映射 reference_audio |
| `inputs` 中 `kind=file/link` | media[] | `files` / `links` | 同上 | 全文档/公开网页 URL |
| `output.duration` / `duration` | integer | `duration` | `parameters.duration` | output 优先；legacy 的 0 表示宿主未设置，options 中的 0 仍保留交上游验证 |
| `output.resolution` / `resolution` | string | `resolution` | `parameters.resolution` | output 优先；兼容去首尾空白并转大写，原生 canonical 转大写 |
| `output.aspectRatio` / `aspectRatio` | string | `ratio` | `parameters.ratio` | output 优先 |
| `output.generateAudio` / `generateAudio` | boolean | `generate_audio` | `parameters.audio` | 宿主只提供 bool、无 presence；任一 true 则 true，否则 false，显式发送 |
| `output.watermark` / `watermark` | boolean | `watermark` | `parameters.watermark` | 同上 |
| `providerOptions` | object | `km-kemei-wan3-video` 内扁平扩展 | `km-kemei-wan3-video-native` 内 `input` / `parameters` | 命名空间等于所选 Provider ID，与宿主任务调用方一致 |

1. canonical 媒体与任何高级媒体同时非空即拒绝，跨类别也不混用。高级媒体只能完整选用一个来源，不会静默取代当前画布素材。`inputs` 与分类数组的常规投影由宿主处理。
2. 非空 canonical 标量与同名高级标量冲突即拒绝；兼容分辨率别名比较忽略大小写及首尾空白；原生比较忽略大小写。canonical 已提供时仍作为请求值。`images` / `image_urls` 同时非空拒绝，`resolution` / `size` 同时提供则须一致。
3. 宿主布尔值未传即 false，无法区分“未传”和“明确关闭”。因此高级 `generate_audio:true` / `watermark:true` 必须同时把 canonical `generateAudio` / `watermark` 设为 true。`false`、`seed:0` 不会被空值过滤。
4. 原生 `input`、`parameters` 是完整 raw 对象，原样透传，不和 canonical 合并。存在 raw `input` 时，若 canonical prompt 非空，raw 必须显式包含相同 prompt；raw input 不能与 canonical 媒体同时出现。
5. 存在 raw `parameters` 时，必须显式包含与 canonical 相等的 `audio`、`watermark`，并镜像已设置的 canonical `duration`、`ratio`、`resolution`。缺项也拒绝，避免上游默认值改变宿主报价对应输出。raw input/parameters 不能是空对象。
6. 未设置 raw 原生对象时，由 canonical 生成 `input.prompt/media` 与 `parameters.resolution/ratio/duration/audio/watermark`。因此原生声音默认是宿主 false，而官方原生默认 audio=true；本插件明确发送 false。`prompt_extend`、`seed` 未指定则留给官方默认值。canonical 生成默认原生媒体时，图片角色使用兼容层的 1 首帧、2 首尾、3+ 参考推断规则。

## OpenAI 全部高级选项

所有以下字段位置均为 `providerOptions.km-kemei-wan3-video.<字段>`。除 model/prompt 有 canonical 时作为一致性镜像之外，字段将按表直接构造扁平 JSON；不读取其他命名空间，不把选项对象整体覆盖进请求体。

| 选项 | 类型 | 实际上游字段 | 含义与校验 |
| --- | --- | --- | --- |
| `model` | string | `model` | 兼容别名，须与已配置的上游模型 ID 一致 |
| `prompt` | string | `prompt` | 非空描述，canonical 非空时须一致 |
| `negative_prompt` | string | `negative_prompt` | 可美通用视频兼容字段；Wan3 原生未声明，不保证模型生效 |
| `images` | array | `images` | 图片 URL 或 {url,role/type}，无角色保留网关数量推断 |
| `image_urls` | array | `image_urls` | images 等效别名，二选一 |
| `videos` | array | `videos` | 完整参考视频 URL 或 {url,role/type} |
| `audios` | array | `audios` | 音频参考，至少一张 reference_image 或一段 reference_video |
| `files` | array | `files` | 文件 URL；允许与 links 同传，也允许 files-only |
| `links` | array | `links` | 公开网页 URL；允许 links-only |
| `resolution` | string | `resolution` | 1080P / 720P / 480P；去首尾空白并转大写，canonical 优先；未设置保持省略 |
| `size` | string | `size` | resolution 别名，同样去首尾空白并转大写、校验三档枚举；重复值须一致 |
| `ratio` | string | `ratio` | 宽高比如 16:9/9:16/1:1，canonical 优先 |
| `duration` | integer | `duration` | 秒数，可美文档默认 5；不套用未在兼容文档声明的 native 限额 |
| `generate_audio` | boolean | `generate_audio` | 生成背景音/配音，须与 canonical 一致 |
| `watermark` | boolean | `watermark` | 水印，须与 canonical 一致 |
| `web_search` | boolean | `web_search` | 接受并转发，可美明确万相忽略；不是联网能力承诺 |
| `seed` | integer | `seed` | 随机种子；0 保留；兼容文档未给范围，不猜测 |

媒体字符串格式为 `"https://..."`，对象格式为 `{ "url":"https://...", "role":"reference_image" }` 或 `{ "url":"https://...", "type":"reference_image" }`。同一对象同时有 role/type 时必须一致。兼容层图片接受 HTTP(S) URL 与 Base64 Data URI，视频、音频、文件、网页必须为可访问 URL；视频请求体提交完整 URL，不抽帧、不把音轨拆成另一收费任务。

| 角色 | 默认来源 | 规则 |
| --- | --- | --- |
| `first_frame` | 无角色 images 的第 1 张（共 1 或 2 张） | 首尾场景 |
| `last_frame` | 无角色 images 的第 2 张（共 2 张） | 首尾场景 |
| `reference_image` | 无角色 images 共 3 张以上；canonical reference | 参考场景；少图参考需要显式声明角色 |
| `reference_video` | videos；canonical video reference | 参考场景 |
| `reference_audio` | audios；canonical audio reference | 主 profile 不能作为唯一参考；必须有参考图/视频 |
| `file` | files | 参考场景；文件单独场景允许 |
| `link` | links | 参考场景；网页单独场景允许 |

首尾帧与所有 reference_*、file、link 互斥。只有 files、只有 links 或 files+links 均符合可美示例契约；存在 audios 时仍需参考图/视频。兼容分辨率仅接受 1080P、720P、480P，大小写及首尾空白由插件统一处理；未设置 resolution/size 时不补默认值。主 profile 没有添加原生计数、时长或比例限制。`input` / `parameters` 不在兼容 profile 透传，设置时会拒绝并提示切换原生 Provider。

## 原生全部高级选项

原生命名空间 `providerOptions.km-kemei-wan3-video-native` 只接受 `input`、`parameters` 对象。没有原生 negative_prompt、web_search、generate_audio 扁平字段；声音使用 `parameters.audio`，提示词扩写仅用 `parameters.prompt_extend`。原生 profile 拒绝扁平选项，避免悄悄丢字段。

`input = { "prompt": "...", "media": [{ "type": "reference_image", "url": "https://..." }] }`。原生对象不接受纯字符串媒体或 role 别名，使用官方 `type/url`。`input.prompt` 官方最多 20000 字，超出服务端自动截断，插件不截断。prompt/media 至少一项；原生允许 audio-only，和可美兼容文档限制不同。

| parameters 字段 | 类型 | 官方默认 | 官方取值 / 插件语义门禁 |
| --- | --- | --- | --- |
| `resolution` | string | 1080P | 1080P / 720P / 480P；raw 使用官方大写值 |
| `ratio` | string | adaptive | adaptive / 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16 |
| `duration` | integer | 5 | -1 智能，或 2–30；有参考视频时，输入视频总时长 + 输出时长 ≤30 秒，素材时长校验交上游 |
| `audio` | boolean | true | 插件 canonical 默认 false；raw 必须显式匹配 canonical |
| `seed` | integer | 不指定或 -1 随机 | -1 或 0–2147483647，0 保留 |
| `prompt_extend` | boolean | true | file/link 参考必须 true；未传沿用官方 true |
| `watermark` | boolean | false | raw 必须显式匹配 canonical |

原生角色计数：first_frame≤1、last_frame≤1、reference_image≤10、reference_video≤5、reference_audio≤5、file≤1、link≤1。首尾场景与全部参考角色互斥；file 与 link 二选一，可与 reference_* 混合。以上规则由 manifest DSL 在创建前执行。总参考视频时长≤15 秒、总参考音频时长≤15 秒、输出与输入视频总时长≤30 秒需要实际媒体元数据，插件不发起探测或假装已校验。

原生图片格式 JPEG/JPG、PNG（无透明）、BMP、WEBP，每边 240–8000、长宽比例≤8:1、≤20MB；视频 MP4/MOV，每段1–15秒，总≤15秒，≥16fps，每边240–4096，≤100MB；音频 WAV/MP3，每段1–15秒，总≤15秒，≤15MB。文件支持 docx/doc/xlsx/xls/pptx/ppt/pdf/txt/key/pages/numbers/md，≤100MB，官方指定的 PDF/Word/幻灯片类≤50页。此处记录官方原生规格，不挪作兼容接口未声明的限制。宿主输入能力声明只列已确认 MIME 与传输类别，不声明猜测数值上限；视频保留原文件与音轨。

原生图片支持 HTTP(S)、官方临时 `oss://` 及 `data:image/...;base64,...`；视频、音频、文件支持 HTTP(S) 或官方临时 OSS URL，不声明 Base64；link 必须公开 HTTP(S) 免登录网页。临时 OSS 地址需满足百炼官方上传流程，可美转发是否能访问由真实渠道决定。普通宿主媒体解析仍可能只接受可公开 URL，高级 raw input 保留官方格式。

未知 input/parameters 高级字段原样透传并由上游验证；不保证这些扩展会被网关/模型接受。完整 Schema 用 additionalProperties=true 描述这个原生透传边界。没有把未知 native 字段映射到扁平接口。

## 完整请求示例

以下是宿主 GenerationRequest JSON，`capability`、canonical 计费字段与高级镜像一致；不是直接发给厂商的请求体。示例 URL 请替换为真实可访问资源，不在示例中放 Token。

### 兼容接口：所有已知字段（images 别名单独展示）

选择 `km-kemei-wan3-video`。高级媒体独占来源，因此 canonical images/videos/audios 为空。文件和网页与参考图片/视频同处参考场景，符合可美自己的 files+links 示例。

```json
{
  "capability": "video",
  "model": "wan3.0-video",
  "prompt": "根据产品参考生成平稳跟拍的讲解视频",
  "duration": 5,
  "resolution": "1080P",
  "aspectRatio": "16:9",
  "generateAudio": false,
  "watermark": false,
  "providerOptions": {
    "km-kemei-wan3-video": {
      "model": "wan3.0-video",
      "prompt": "根据产品参考生成平稳跟拍的讲解视频",
      "negative_prompt": "画面抖动",
      "images": [{ "url": "https://example.com/product.png", "role": "reference_image" }],
      "videos": [{ "url": "https://example.com/motion.mp4", "type": "reference_video" }],
      "audios": ["https://example.com/voice.mp3"],
      "files": ["https://example.com/brief.pdf"],
      "links": ["https://example.com/product"],
      "resolution": "1080P",
      "size": "1080p",
      "ratio": "16:9",
      "duration": 5,
      "generate_audio": false,
      "watermark": false,
      "web_search": false,
      "seed": 0
    }
  }
}
```

该 options 对象符合随包 Schema 的 flat 分支；没有同时提供互斥的 images/image_urls。需要别名时，用下面内容替换整个 `images` 字段，其余不变：

```json
"image_urls": [{ "url": "https://example.com/product.png", "type": "reference_image" }]
```

首尾示例把 images 换成两张无角色 URL，并移除 videos/audios/files/links：`"images":["https://example.com/first.png","https://example.com/last.png"]`。只有一张参考图时务必显式 role=reference_image，防止被网关推断成首帧。

### 原生接口：input 与七个 parameters 原样透传

选择 `km-kemei-wan3-video-native`。高级 input 使用 reference_image + reference_video + reference_audio + file；不同时放 link，避免原生二选一冲突。audio/watermark 即使 false 也显式写入，镜像 canonical 是为了防止上游官方 audio=true 默认值替换宿主输出配置。

```json
{
  "capability": "video",
  "model": "wan3.0-video",
  "prompt": "根据产品参考生成平稳跟拍的讲解视频",
  "duration": 5,
  "resolution": "1080P",
  "aspectRatio": "16:9",
  "generateAudio": false,
  "watermark": false,
  "providerOptions": {
    "km-kemei-wan3-video-native": {
      "input": {
        "prompt": "根据产品参考生成平稳跟拍的讲解视频",
        "media": [
          { "type": "reference_image", "url": "https://example.com/product.png" },
          { "type": "reference_video", "url": "https://example.com/motion.mp4" },
          { "type": "reference_audio", "url": "https://example.com/voice.mp3" },
          { "type": "file", "url": "https://example.com/brief.pdf" }
        ]
      },
      "parameters": {
        "resolution": "1080P",
        "ratio": "16:9",
        "duration": 5,
        "audio": false,
        "seed": 0,
        "prompt_extend": true,
        "watermark": false
      }
    }
  }
}
```

该 options 对象符合随包 Schema 的 native 分支。如需声音，把 canonical generateAudio 与 parameters.audio 同时改为 true。原生音频-only 可以只保留 reference_audio；兼容接口同样组合会被拒绝。

## Schema 与校验边界

包内 `docs/options.schema.json` 是 JSON Schema Draft 7，描述上述命名空间对象，包含 flat/native 分支、完整类型、别名互斥、媒体字符串/对象形状和原生七字段范围。它不是请求里的额外字段。完整模式定义随包提供，下面的 manifest 合同包含实际执行的全部 DSL 校验。

宿主当前 Provider/Parameter 类型没有运行 JSON Schema 的入口，DSL 也没有 JSON 类型检查、正则、动态对象键遍历和远程媒体探测。本包不改宿主引擎，不宣称宿主自动运行 Schema。运行时门禁包括模型/能力、非空提示词、媒体来源与标量冲突、角色及 URL scheme、首尾/参考互斥、兼容音频要求、原生计数/枚举/数值范围；类型及未知键（尤其原生高级透传字段）、完整 URL 语法、Base64 合法性、实际媒体编码/MIME、像素/大小/页数/时长/是否免登录仍需调用方、宿主或上游验证。URL scheme 检查不等于已确认可访问。布尔值/整数类型请调用方先按 Schema 校验，DSL 数值比较不能替代 JSON 类型检查。

高级媒体只放在 providerOptions 时，不会自动进入普通界面的素材列表、模型配额预检或时长探测；调用方需要同步素材预算与计价配置，不能把 raw 透传当成计费或素材安全限制的绕过通道。普通界面并不因此拥有每个原生字段的编辑控件。

## 异步结果、失败和保存

- Task ID 依次读取 `id`、`task_id`、`output.task_id`，轮询缺省保留当前 taskId。
- 状态读取 `status` 或 `output.task_status`，接受兼容 pending/completed/failed 以及原生 PENDING/RUNNING/SUCCEEDED/FAILED/CANCELED；UNKNOWN 映射失败。HTTP 200 的 failed 不转换成成功。
- `error.code`、`error.message`、顶层 `code`、`output.code` 都保留失败；错误消息从 error.message/message/fail_reason/output.message 读取。错误响应带 URL 也不会清除失败状态。
- 视频地址先选 `content_url` / `contentUrl`（含 data/output 常见位置），其次 `data[]` 每项的 content_url/contentUrl/url，再取 `output.video_url` 或 `video_url`，避免媒体代理可用时改取不可达 CDN。
- `resultEphemeral: true` 标记输出交同一个任务保存；输出地址临时有效（官方原生通常 24 小时），下载失败应恢复保存同任务媒体，不重新创建收费模型任务。
- 任务 ID 不等于幂等令牌；文档没有创建幂等承诺，因此不声明 `idempotentCreate`，不实现收费请求自动重试。
- OpenAI 取消仅声明 DELETE 请求。取消是否受理、任务是否已经出片及是否退款由可美返回与账务规则决定；插件没有把 204/空体转换成已退款状态。原生未声明取消；不能把阿里自己的 POST cancel 路径未经确认迁移到可美。

## 版本与安装包

`source.mjs` 生成声明式 manifest，再执行仓库 `embed-documentation.mjs km-kemei-wan3-video`，使 README、本文和完整 manifest 契约内嵌在安装包中。安装包包含 manifest 源合同、完整文档和 Schema，可以独立审查；源目录另有生成器 source.mjs，安装时不执行它，也没有外部运行时脚本依赖。

1.0.2 允许两个入口使用渠道配置的上游模型 ID，取消固定模型名校验。系统渠道仍由后台渠道模型或选中价格档决定上游模型 ID。

1.0.1 修复兼容创建请求的分辨率格式：`resolution`、`size` 实际发送值统一去首尾空白并转大写，避免小写 `720p` 等值被上游以 HTTP 200 failed / InvalidParameter 拒绝。三档枚举在创建前校验，重复值规范化后比较；未提供分辨率仍由上游决定默认值。

协议依据可美公开 WAN/通用视频/DashScope/鉴权正文及阿里官方 Wan3 API。原生组合的可用性、模型权限、时延、计费与真实效果由所用渠道决定。

<!-- YINGCE_MANIFEST_CONTRACT_START -->
## Manifest 完整接口定义

以下 JSON 与插件包内实际 `manifest.json` 逐字段一致，覆盖插件身份、权限、配置、鉴权、参数、校验、创建、Agent、查询、取消、结果下载、响应和 Agent 响应映射。`documentation` 字段的值就是当前完整文档；为避免文档在自身内部无限递归，JSON 中仅用等义占位文本表示正文。

```json
{
  "apiVersion": "yingce.plugin/v2",
  "id": "km-kemei-wan3-video",
  "name": "可美 Wan 3.0 Video",
  "version": "1.0.3",
  "author": "影策",
  "description": "可美万相视频全参协议：OpenAI 扁平字段与 DashScope 原生 input/parameters 双 Provider。",
  "permissions": [
    "generation.run",
    "media.read"
  ],
  "configuration": {
    "fields": [
      {
        "name": "apiKey",
        "type": "secret",
        "label": "可美平台 Token",
        "required": true
      }
    ]
  },
  "contributes": {
    "providers": [
      {
        "capabilities": [
          "video"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "baseUrl": "https://ai.kemeitv.cn",
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "mapping": "model",
            "description": "渠道配置的上游模型 ID，例如 wan3.0-video；与高级参数重复时必须一致。",
            "required": true
          },
          {
            "name": "prompt",
            "type": "string",
            "mapping": "prompt / input.prompt",
            "description": "视频描述；原生可使用纯媒体输入。"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "images / input.media",
            "description": "图片 URL 或 Base64 Data URI；canonical reference 转 reference_image。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "mapping": "videos / input.media",
            "description": "完整参考视频可访问 URL；不会抽帧替代。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "mapping": "audios / input.media",
            "description": "参考音频可访问 URL，需参考图片或视频。"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "duration / parameters.duration",
            "description": "秒数；优先 canonical output.duration。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "mapping": "ratio / parameters.ratio",
            "description": "宽高比；优先 canonical output.aspectRatio。"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "resolution / parameters.resolution",
            "description": "分辨率；兼容接口去首尾空白并转大写，原生 canonical 转大写。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "mapping": "generate_audio / parameters.audio",
            "description": "生成声音；显式 false 保留。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "mapping": "watermark / parameters.watermark",
            "description": "水印；显式 false 保留。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "mapping": "km-kemei-wan3-video",
            "description": "高级字段仅从本插件命名空间读取；完整清单见 docs/options.schema.json。"
          },
          {
            "name": "options.model",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.model",
            "description": "兼容别名；需与 canonical model 一致。"
          },
          {
            "name": "options.prompt",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.prompt",
            "description": "兼容别名；需与 canonical prompt 一致。"
          },
          {
            "name": "options.negative_prompt",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.negative_prompt",
            "description": "可美通用兼容层透传；Wan3 原生未声明，不保证模型生效。"
          },
          {
            "name": "options.images",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.images",
            "description": "图片纯 URL 或 {url,role|type}；与 canonical 媒体不能同时提供。"
          },
          {
            "name": "options.image_urls",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.image_urls",
            "description": "images 的等效别名，二选一。"
          },
          {
            "name": "options.videos",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.videos",
            "description": "完整参考视频 URL 或 {url,role|type}。"
          },
          {
            "name": "options.audios",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.audios",
            "description": "参考音频 URL 或 {url,role|type}，需参考图/视频。"
          },
          {
            "name": "options.files",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.files",
            "description": "参考文件 URL 或 {url,role|type}；兼容层可与 links 同传。"
          },
          {
            "name": "options.links",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.links",
            "description": "公开网页 URL 或 {url,role|type}。"
          },
          {
            "name": "options.resolution",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.resolution",
            "description": "1080P / 720P / 480P；去首尾空白并转大写，与 canonical 值一致，未设置不补默认。"
          },
          {
            "name": "options.size",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.size",
            "description": "分辨率别名；去首尾空白并转大写，与 resolution 一致。"
          },
          {
            "name": "options.ratio",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.ratio",
            "description": "宽高比；与 canonical 值一致。"
          },
          {
            "name": "options.duration",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.duration",
            "description": "秒数；与 canonical 值一致。"
          },
          {
            "name": "options.generate_audio",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.generate_audio",
            "description": "与 canonical generateAudio 一致，false 保留。"
          },
          {
            "name": "options.watermark",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.watermark",
            "description": "与 canonical watermark 一致，false 保留。"
          },
          {
            "name": "options.web_search",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.web_search",
            "description": "可美通用兼容层透传，但万相明确忽略。"
          },
          {
            "name": "options.seed",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video.seed",
            "description": "随机种子，0 原样保留。"
          }
        ],
        "inputMedia": {
          "image": {
            "transports": [
              "url",
              "data-uri"
            ],
            "mimeTypes": [
              "image/jpeg",
              "image/png",
              "image/bmp",
              "image/webp"
            ]
          },
          "video": {
            "transports": [
              "url"
            ],
            "mimeTypes": [
              "video/mp4",
              "video/quicktime"
            ],
            "includesAudio": true
          },
          "audio": {
            "transports": [
              "url"
            ],
            "mimeTypes": [
              "audio/wav",
              "audio/mpeg"
            ]
          }
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.id"
              },
              {
                "$ref": "response.task_id"
              },
              {
                "$ref": "response.output.task_id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$if": {
              "condition": {
                "$eq": [
                  {
                    "$lower": {
                      "$coalesce": [
                        {
                          "$ref": "response.status"
                        },
                        {
                          "$ref": "response.output.task_status"
                        }
                      ]
                    }
                  },
                  "unknown"
                ]
              },
              "then": "failed",
              "else": {
                "$coalesce": [
                  {
                    "$ref": "response.status"
                  },
                  {
                    "$ref": "response.output.task_status"
                  },
                  "pending"
                ]
              }
            }
          },
          "videos": {
            "$coalesce": [
              {
                "$ref": "response.content_url"
              },
              {
                "$ref": "response.contentUrl"
              },
              {
                "$ref": "response.data.content_url"
              },
              {
                "$ref": "response.data.contentUrl"
              },
              {
                "$ref": "response.output.content_url"
              },
              {
                "$map": {
                  "from": {
                    "$ref": "response.data"
                  },
                  "as": "m",
                  "in": {
                    "$coalesce": [
                      {
                        "$ref": "m.content_url"
                      },
                      {
                        "$ref": "m.contentUrl"
                      },
                      {
                        "$ref": "m.url"
                      }
                    ]
                  }
                }
              },
              {
                "$ref": "response.output.video_url"
              },
              {
                "$ref": "response.video_url"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "error.message",
            "code",
            "output.code"
          ],
          "messagePaths": [
            "error.message",
            "message",
            "fail_reason",
            "output.message"
          ],
          "resultEphemeral": true,
          "usage": {
            "$ref": "response.usage"
          }
        },
        "id": "km-kemei-wan3-video",
        "label": "可美 Wan 3.0 Video（OpenAI）",
        "validations": [
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.capability"
                },
                "video"
              ]
            },
            "message": "请选择视频生成能力。"
          },
          {
            "assert": {
              "$ne": [
                {
                  "$omitEmpty": {
                    "$trim": {
                      "$coalesce": [
                        {
                          "$ref": "request.model"
                        },
                        {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.model"
                        }
                      ]
                    }
                  }
                },
                null
              ]
            },
            "message": "请选择或配置非空的上游模型 ID。"
          },
          {
            "assert": {
              "$ne": [
                {
                  "$omitEmpty": {
                    "$coalesce": [
                      {
                        "$ref": "request.prompt"
                      },
                      {
                        "$ref": "request.providerOptions.km-kemei-wan3-video.prompt"
                      }
                    ]
                  }
                },
                null
              ]
            },
            "message": "OpenAI 兼容接口需要非空 prompt。"
          },
          {
            "assert": {
              "$not": {
                "$and": [
                  {
                    "$gt": [
                      {
                        "$len": {
                          "$concatArrays": [
                            {
                              "$sortByOrder": {
                                "$ref": "request.images"
                              }
                            },
                            {
                              "$sortByOrder": {
                                "$ref": "request.videos"
                              }
                            },
                            {
                              "$sortByOrder": {
                                "$ref": "request.audios"
                              }
                            },
                            {
                              "$sortByOrder": {
                                "$filter": {
                                  "from": {
                                    "$ref": "request.inputs"
                                  },
                                  "as": "m",
                                  "where": {
                                    "$eq": [
                                      {
                                        "$ref": "m.kind"
                                      },
                                      "file"
                                    ]
                                  }
                                }
                              }
                            },
                            {
                              "$sortByOrder": {
                                "$filter": {
                                  "from": {
                                    "$ref": "request.inputs"
                                  },
                                  "as": "m",
                                  "where": {
                                    "$eq": [
                                      {
                                        "$ref": "m.kind"
                                      },
                                      "link"
                                    ]
                                  }
                                }
                              }
                            }
                          ]
                        }
                      },
                      0
                    ]
                  },
                  {
                    "$gt": [
                      {
                        "$len": {
                          "$concatArrays": [
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.videos"
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.audios"
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.files"
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.links"
                            }
                          ]
                        }
                      },
                      0
                    ]
                  }
                ]
              }
            },
            "message": "canonical 媒体与 providerOptions 媒体不能同时提供；请使用一个来源，避免静默覆盖和预算不一致。"
          },
          {
            "assert": {
              "$not": {
                "$and": [
                  {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                        }
                      },
                      null
                    ]
                  },
                  {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                        }
                      },
                      null
                    ]
                  }
                ]
              }
            },
            "message": "images 和 image_urls 是别名，请只提供一个。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.km-kemei-wan3-video.input"
                },
                null
              ]
            },
            "message": "input 原生结构请使用 km-kemei-wan3-video-native。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$ref": "request.providerOptions.km-kemei-wan3-video.parameters"
                },
                null
              ]
            },
            "message": "parameters 原生结构请使用 km-kemei-wan3-video-native。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.model"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.model"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-wan3-video.model"
                    },
                    {
                      "$ref": "request.model"
                    }
                  ]
                }
              ]
            },
            "message": "model 与 canonical 字段冲突；请同步 canonical 输出配置。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.prompt"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.prompt"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-wan3-video.prompt"
                    },
                    {
                      "$ref": "request.prompt"
                    }
                  ]
                }
              ]
            },
            "message": "prompt 与 canonical 字段冲突；请同步 canonical 输出配置。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.duration"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$coalesce": [
                            {
                              "$ref": "request.output.duration"
                            },
                            {
                              "$omitEmpty": {
                                "$if": {
                                  "condition": {
                                    "$ne": [
                                      {
                                        "$ref": "request.duration"
                                      },
                                      0
                                    ]
                                  },
                                  "then": {
                                    "$ref": "request.duration"
                                  },
                                  "else": null
                                }
                              }
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-wan3-video.duration"
                    },
                    {
                      "$coalesce": [
                        {
                          "$ref": "request.output.duration"
                        },
                        {
                          "$omitEmpty": {
                            "$if": {
                              "condition": {
                                "$ne": [
                                  {
                                    "$ref": "request.duration"
                                  },
                                  0
                                ]
                              },
                              "then": {
                                "$ref": "request.duration"
                              },
                              "else": null
                            }
                          }
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "duration 与 canonical 字段冲突；请同步 canonical 输出配置。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.ratio"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$coalesce": [
                            {
                              "$ref": "request.output.aspectRatio"
                            },
                            {
                              "$ref": "request.aspectRatio"
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-wan3-video.ratio"
                    },
                    {
                      "$coalesce": [
                        {
                          "$ref": "request.output.aspectRatio"
                        },
                        {
                          "$ref": "request.aspectRatio"
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "ratio 与 canonical 字段冲突；请同步 canonical 输出配置。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.generate_audio"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$or": [
                            {
                              "$eq": [
                                {
                                  "$ref": "request.output.generateAudio"
                                },
                                true
                              ]
                            },
                            {
                              "$eq": [
                                {
                                  "$ref": "request.generateAudio"
                                },
                                true
                              ]
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-wan3-video.generate_audio"
                    },
                    {
                      "$or": [
                        {
                          "$eq": [
                            {
                              "$ref": "request.output.generateAudio"
                            },
                            true
                          ]
                        },
                        {
                          "$eq": [
                            {
                              "$ref": "request.generateAudio"
                            },
                            true
                          ]
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "generate_audio 与 canonical 字段冲突；请同步 canonical 输出配置。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.watermark"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$or": [
                            {
                              "$eq": [
                                {
                                  "$ref": "request.output.watermark"
                                },
                                true
                              ]
                            },
                            {
                              "$eq": [
                                {
                                  "$ref": "request.watermark"
                                },
                                true
                              ]
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.providerOptions.km-kemei-wan3-video.watermark"
                    },
                    {
                      "$or": [
                        {
                          "$eq": [
                            {
                              "$ref": "request.output.watermark"
                            },
                            true
                          ]
                        },
                        {
                          "$eq": [
                            {
                              "$ref": "request.watermark"
                            },
                            true
                          ]
                        }
                      ]
                    }
                  ]
                }
              ]
            },
            "message": "watermark 与 canonical 字段冲突；请同步 canonical 输出配置。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$coalesce": [
                            {
                              "$ref": "request.output.resolution"
                            },
                            {
                              "$ref": "request.resolution"
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$upper": {
                        "$trim": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                        }
                      }
                    },
                    {
                      "$upper": {
                        "$trim": {
                          "$coalesce": [
                            {
                              "$ref": "request.output.resolution"
                            },
                            {
                              "$ref": "request.resolution"
                            }
                          ]
                        }
                      }
                    }
                  ]
                }
              ]
            },
            "message": "resolution 与 canonical 分辨率冲突。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.size"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$coalesce": [
                            {
                              "$coalesce": [
                                {
                                  "$ref": "request.output.resolution"
                                },
                                {
                                  "$ref": "request.resolution"
                                }
                              ]
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$eq": [
                    {
                      "$upper": {
                        "$trim": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.size"
                        }
                      }
                    },
                    {
                      "$upper": {
                        "$trim": {
                          "$coalesce": [
                            {
                              "$coalesce": [
                                {
                                  "$ref": "request.output.resolution"
                                },
                                {
                                  "$ref": "request.resolution"
                                }
                              ]
                            },
                            {
                              "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                            }
                          ]
                        }
                      }
                    }
                  ]
                }
              ]
            },
            "message": "size 与 resolution 分辨率冲突。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$coalesce": [
                            {
                              "$ref": "request.output.resolution"
                            },
                            {
                              "$ref": "request.resolution"
                            }
                          ]
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$in": [
                    {
                      "$upper": {
                        "$trim": {
                          "$coalesce": [
                            {
                              "$ref": "request.output.resolution"
                            },
                            {
                              "$ref": "request.resolution"
                            }
                          ]
                        }
                      }
                    },
                    [
                      "1080P",
                      "720P",
                      "480P"
                    ]
                  ]
                }
              ]
            },
            "message": "resolution / size 仅支持 1080P、720P、480P；允许大小写及首尾空白。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$in": [
                    {
                      "$upper": {
                        "$trim": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                        }
                      }
                    },
                    [
                      "1080P",
                      "720P",
                      "480P"
                    ]
                  ]
                }
              ]
            },
            "message": "resolution / size 仅支持 1080P、720P、480P；允许大小写及首尾空白。"
          },
          {
            "assert": {
              "$or": [
                {
                  "$not": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.size"
                        }
                      },
                      null
                    ]
                  }
                },
                {
                  "$in": [
                    {
                      "$upper": {
                        "$trim": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.size"
                        }
                      }
                    },
                    [
                      "1080P",
                      "720P",
                      "480P"
                    ]
                  ]
                }
              ]
            },
            "message": "resolution / size 仅支持 1080P、720P、480P；允许大小写及首尾空白。"
          },
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$concatArrays": [
                          {
                            "$map": {
                              "from": {
                                "$coalesce": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                                      },
                                      {
                                        "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                                      }
                                    ]
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$sortByOrder": {
                                          "$ref": "request.images"
                                        }
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$ref": "m.value"
                                        },
                                        "role": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.role"
                                                },
                                                "reference"
                                              ]
                                            },
                                            "then": "reference_image",
                                            "else": {
                                              "$omitEmpty": {
                                                "$ref": "m.role"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "as": "m",
                              "in": {
                                "url": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.url"
                                    },
                                    {
                                      "$ref": "m"
                                    }
                                  ]
                                },
                                "type": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.role"
                                    },
                                    {
                                      "$ref": "m.type"
                                    },
                                    {
                                      "$if": {
                                        "condition": {
                                          "$eq": [
                                            {
                                              "$len": {
                                                "$coalesce": [
                                                  {
                                                    "$coalesce": [
                                                      {
                                                        "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                                                      },
                                                      {
                                                        "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                                                      }
                                                    ]
                                                  },
                                                  {
                                                    "$map": {
                                                      "from": {
                                                        "$sortByOrder": {
                                                          "$ref": "request.images"
                                                        }
                                                      },
                                                      "as": "m",
                                                      "in": {
                                                        "url": {
                                                          "$ref": "m.value"
                                                        },
                                                        "role": {
                                                          "$if": {
                                                            "condition": {
                                                              "$eq": [
                                                                {
                                                                  "$ref": "m.role"
                                                                },
                                                                "reference"
                                                              ]
                                                            },
                                                            "then": "reference_image",
                                                            "else": {
                                                              "$omitEmpty": {
                                                                "$ref": "m.role"
                                                              }
                                                            }
                                                          }
                                                        }
                                                      }
                                                    }
                                                  }
                                                ]
                                              }
                                            },
                                            1
                                          ]
                                        },
                                        "then": "first_frame",
                                        "else": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$len": {
                                                    "$coalesce": [
                                                      {
                                                        "$coalesce": [
                                                          {
                                                            "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                                                          },
                                                          {
                                                            "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                                                          }
                                                        ]
                                                      },
                                                      {
                                                        "$map": {
                                                          "from": {
                                                            "$sortByOrder": {
                                                              "$ref": "request.images"
                                                            }
                                                          },
                                                          "as": "m",
                                                          "in": {
                                                            "url": {
                                                              "$ref": "m.value"
                                                            },
                                                            "role": {
                                                              "$if": {
                                                                "condition": {
                                                                  "$eq": [
                                                                    {
                                                                      "$ref": "m.role"
                                                                    },
                                                                    "reference"
                                                                  ]
                                                                },
                                                                "then": "reference_image",
                                                                "else": {
                                                                  "$omitEmpty": {
                                                                    "$ref": "m.role"
                                                                  }
                                                                }
                                                              }
                                                            }
                                                          }
                                                        }
                                                      }
                                                    ]
                                                  }
                                                },
                                                2
                                              ]
                                            },
                                            "then": {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$ref": "mIndex"
                                                    },
                                                    0
                                                  ]
                                                },
                                                "then": "first_frame",
                                                "else": "last_frame"
                                              }
                                            },
                                            "else": "reference_image"
                                          }
                                        }
                                      }
                                    }
                                  ]
                                }
                              }
                            }
                          },
                          {
                            "$map": {
                              "from": {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video.videos"
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$sortByOrder": {
                                          "$ref": "request.videos"
                                        }
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$ref": "m.value"
                                        },
                                        "role": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.role"
                                                },
                                                "reference"
                                              ]
                                            },
                                            "then": "reference_video",
                                            "else": {
                                              "$omitEmpty": {
                                                "$ref": "m.role"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "as": "m",
                              "in": {
                                "url": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.url"
                                    },
                                    {
                                      "$ref": "m"
                                    }
                                  ]
                                },
                                "type": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.role"
                                    },
                                    {
                                      "$ref": "m.type"
                                    },
                                    "reference_video"
                                  ]
                                }
                              }
                            }
                          },
                          {
                            "$map": {
                              "from": {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video.audios"
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$sortByOrder": {
                                          "$ref": "request.audios"
                                        }
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$ref": "m.value"
                                        },
                                        "role": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.role"
                                                },
                                                "reference"
                                              ]
                                            },
                                            "then": "reference_audio",
                                            "else": {
                                              "$omitEmpty": {
                                                "$ref": "m.role"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "as": "m",
                              "in": {
                                "url": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.url"
                                    },
                                    {
                                      "$ref": "m"
                                    }
                                  ]
                                },
                                "type": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.role"
                                    },
                                    {
                                      "$ref": "m.type"
                                    },
                                    "reference_audio"
                                  ]
                                }
                              }
                            }
                          },
                          {
                            "$map": {
                              "from": {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video.files"
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$sortByOrder": {
                                          "$filter": {
                                            "from": {
                                              "$ref": "request.inputs"
                                            },
                                            "as": "m",
                                            "where": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.kind"
                                                },
                                                "file"
                                              ]
                                            }
                                          }
                                        }
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$ref": "m.value"
                                        },
                                        "role": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.role"
                                                },
                                                "reference"
                                              ]
                                            },
                                            "then": "file",
                                            "else": {
                                              "$omitEmpty": {
                                                "$ref": "m.role"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "as": "m",
                              "in": {
                                "url": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.url"
                                    },
                                    {
                                      "$ref": "m"
                                    }
                                  ]
                                },
                                "type": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.role"
                                    },
                                    {
                                      "$ref": "m.type"
                                    },
                                    "file"
                                  ]
                                }
                              }
                            }
                          },
                          {
                            "$map": {
                              "from": {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video.links"
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$sortByOrder": {
                                          "$filter": {
                                            "from": {
                                              "$ref": "request.inputs"
                                            },
                                            "as": "m",
                                            "where": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.kind"
                                                },
                                                "link"
                                              ]
                                            }
                                          }
                                        }
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$ref": "m.value"
                                        },
                                        "role": {
                                          "$if": {
                                            "condition": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.role"
                                                },
                                                "reference"
                                              ]
                                            },
                                            "then": "link",
                                            "else": {
                                              "$omitEmpty": {
                                                "$ref": "m.role"
                                              }
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                ]
                              },
                              "as": "m",
                              "in": {
                                "url": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.url"
                                    },
                                    {
                                      "$ref": "m"
                                    }
                                  ]
                                },
                                "type": {
                                  "$coalesce": [
                                    {
                                      "$ref": "m.role"
                                    },
                                    {
                                      "$ref": "m.type"
                                    },
                                    "link"
                                  ]
                                }
                              }
                            }
                          }
                        ]
                      }
                    }
                  ],
                  "as": "v",
                  "in": {
                    "$and": [
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$not": {
                                    "$in": [
                                      {
                                        "$ref": "m.type"
                                      },
                                      [
                                        "first_frame",
                                        "last_frame",
                                        "reference_image",
                                        "reference_video",
                                        "reference_audio",
                                        "file",
                                        "link"
                                      ]
                                    ]
                                  }
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$not": {
                          "$and": [
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "first_frame",
                                            "last_frame"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            },
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "reference_image",
                                            "reference_video",
                                            "reference_audio",
                                            "file",
                                            "link"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            }
                          ]
                        }
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "reference_audio"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            }
                          },
                          {
                            "$gt": [
                              {
                                "$len": {
                                  "$filter": {
                                    "from": {
                                      "$ref": "v.media"
                                    },
                                    "as": "m",
                                    "where": {
                                      "$in": [
                                        {
                                          "$ref": "m.type"
                                        },
                                        [
                                          "reference_image",
                                          "reference_video"
                                        ]
                                      ]
                                    }
                                  }
                                }
                              },
                              0
                            ]
                          }
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$not": {
                                    "$in": [
                                      {
                                        "$first": {
                                          "$split": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            ":"
                                          ]
                                        }
                                      },
                                      [
                                        "http",
                                        "https",
                                        "data"
                                      ]
                                    ]
                                  }
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$and": [
                                    {
                                      "$not": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "first_frame",
                                            "last_frame",
                                            "reference_image"
                                          ]
                                        ]
                                      }
                                    },
                                    {
                                      "$not": {
                                        "$in": [
                                          {
                                            "$first": {
                                              "$split": [
                                                {
                                                  "$ref": "m.url"
                                                },
                                                ":"
                                              ]
                                            }
                                          },
                                          [
                                            "http",
                                            "https"
                                          ]
                                        ]
                                      }
                                    }
                                  ]
                                }
                              }
                            }
                          },
                          0
                        ]
                      }
                    ]
                  }
                }
              }
            },
            "message": "媒体角色/URL 无效、首尾帧与参考场景混用，或音频参考缺少参考图/视频；请检查完整媒体契约。"
          },
          {
            "assert": {
              "$eq": [
                {
                  "$len": {
                    "$filter": {
                      "from": {
                        "$concatArrays": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                          },
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                          },
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.videos"
                          },
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.audios"
                          },
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.files"
                          },
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.links"
                          }
                        ]
                      },
                      "as": "m",
                      "where": {
                        "$and": [
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "m.role"
                                }
                              },
                              null
                            ]
                          },
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "m.type"
                                }
                              },
                              null
                            ]
                          },
                          {
                            "$ne": [
                              {
                                "$ref": "m.role"
                              },
                              {
                                "$ref": "m.type"
                              }
                            ]
                          }
                        ]
                      }
                    }
                  }
                },
                0
              ]
            },
            "message": "同一媒体的 role 与 type 必须一致。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/v1/video/generations",
          "originPath": true,
          "contentType": "application/json",
          "body": {
            "model": {
              "$coalesce": [
                {
                  "$ref": "request.model"
                },
                {
                  "$ref": "request.providerOptions.km-kemei-wan3-video.model"
                }
              ]
            },
            "prompt": {
              "$coalesce": [
                {
                  "$ref": "request.prompt"
                },
                {
                  "$ref": "request.providerOptions.km-kemei-wan3-video.prompt"
                }
              ]
            },
            "negative_prompt": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-wan3-video.negative_prompt"
              }
            },
            "images": {
              "$omitEmpty": {
                "$if": {
                  "condition": {
                    "$ne": [
                      {
                        "$omitEmpty": {
                          "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                        }
                      },
                      null
                    ]
                  },
                  "then": null,
                  "else": {
                    "$coalesce": [
                      {
                        "$coalesce": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.images"
                          },
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
                          }
                        ]
                      },
                      {
                        "$map": {
                          "from": {
                            "$sortByOrder": {
                              "$ref": "request.images"
                            }
                          },
                          "as": "m",
                          "in": {
                            "url": {
                              "$ref": "m.value"
                            },
                            "role": {
                              "$if": {
                                "condition": {
                                  "$eq": [
                                    {
                                      "$ref": "m.role"
                                    },
                                    "reference"
                                  ]
                                },
                                "then": "reference_image",
                                "else": {
                                  "$omitEmpty": {
                                    "$ref": "m.role"
                                  }
                                }
                              }
                            }
                          }
                        }
                      }
                    ]
                  }
                }
              }
            },
            "image_urls": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-wan3-video.image_urls"
              }
            },
            "videos": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.videos"
                  },
                  {
                    "$map": {
                      "from": {
                        "$sortByOrder": {
                          "$ref": "request.videos"
                        }
                      },
                      "as": "m",
                      "in": {
                        "url": {
                          "$ref": "m.value"
                        },
                        "role": {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "m.role"
                                },
                                "reference"
                              ]
                            },
                            "then": "reference_video",
                            "else": {
                              "$omitEmpty": {
                                "$ref": "m.role"
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                ]
              }
            },
            "audios": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.audios"
                  },
                  {
                    "$map": {
                      "from": {
                        "$sortByOrder": {
                          "$ref": "request.audios"
                        }
                      },
                      "as": "m",
                      "in": {
                        "url": {
                          "$ref": "m.value"
                        },
                        "role": {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "m.role"
                                },
                                "reference"
                              ]
                            },
                            "then": "reference_audio",
                            "else": {
                              "$omitEmpty": {
                                "$ref": "m.role"
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                ]
              }
            },
            "files": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.files"
                  },
                  {
                    "$map": {
                      "from": {
                        "$sortByOrder": {
                          "$filter": {
                            "from": {
                              "$ref": "request.inputs"
                            },
                            "as": "m",
                            "where": {
                              "$eq": [
                                {
                                  "$ref": "m.kind"
                                },
                                "file"
                              ]
                            }
                          }
                        }
                      },
                      "as": "m",
                      "in": {
                        "url": {
                          "$ref": "m.value"
                        },
                        "role": {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "m.role"
                                },
                                "reference"
                              ]
                            },
                            "then": "file",
                            "else": {
                              "$omitEmpty": {
                                "$ref": "m.role"
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                ]
              }
            },
            "links": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.links"
                  },
                  {
                    "$map": {
                      "from": {
                        "$sortByOrder": {
                          "$filter": {
                            "from": {
                              "$ref": "request.inputs"
                            },
                            "as": "m",
                            "where": {
                              "$eq": [
                                {
                                  "$ref": "m.kind"
                                },
                                "link"
                              ]
                            }
                          }
                        }
                      },
                      "as": "m",
                      "in": {
                        "url": {
                          "$ref": "m.value"
                        },
                        "role": {
                          "$if": {
                            "condition": {
                              "$eq": [
                                {
                                  "$ref": "m.role"
                                },
                                "reference"
                              ]
                            },
                            "then": "link",
                            "else": {
                              "$omitEmpty": {
                                "$ref": "m.role"
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                ]
              }
            },
            "resolution": {
              "$omitEmpty": {
                "$upper": {
                  "$trim": {
                    "$coalesce": [
                      {
                        "$coalesce": [
                          {
                            "$ref": "request.output.resolution"
                          },
                          {
                            "$ref": "request.resolution"
                          }
                        ]
                      },
                      {
                        "$ref": "request.providerOptions.km-kemei-wan3-video.resolution"
                      }
                    ]
                  }
                }
              }
            },
            "size": {
              "$omitEmpty": {
                "$upper": {
                  "$trim": {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.size"
                  }
                }
              }
            },
            "ratio": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$coalesce": [
                      {
                        "$ref": "request.output.aspectRatio"
                      },
                      {
                        "$ref": "request.aspectRatio"
                      }
                    ]
                  },
                  {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.ratio"
                  }
                ]
              }
            },
            "duration": {
              "$omitEmpty": {
                "$coalesce": [
                  {
                    "$coalesce": [
                      {
                        "$ref": "request.output.duration"
                      },
                      {
                        "$omitEmpty": {
                          "$if": {
                            "condition": {
                              "$ne": [
                                {
                                  "$ref": "request.duration"
                                },
                                0
                              ]
                            },
                            "then": {
                              "$ref": "request.duration"
                            },
                            "else": null
                          }
                        }
                      }
                    ]
                  },
                  {
                    "$ref": "request.providerOptions.km-kemei-wan3-video.duration"
                  }
                ]
              }
            },
            "generate_audio": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.output.generateAudio"
                    },
                    true
                  ]
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.generateAudio"
                    },
                    true
                  ]
                }
              ]
            },
            "watermark": {
              "$or": [
                {
                  "$eq": [
                    {
                      "$ref": "request.output.watermark"
                    },
                    true
                  ]
                },
                {
                  "$eq": [
                    {
                      "$ref": "request.watermark"
                    },
                    true
                  ]
                }
              ]
            },
            "web_search": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-wan3-video.web_search"
              }
            },
            "seed": {
              "$omitEmpty": {
                "$ref": "request.providerOptions.km-kemei-wan3-video.seed"
              }
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/v1/video/generations/{{taskId}}",
          "originPath": true
        },
        "cancel": {
          "method": "DELETE",
          "path": "/v1/video/generations/{{taskId}}",
          "originPath": true
        }
      },
      {
        "capabilities": [
          "video"
        ],
        "scopes": [
          "admin.system-channel",
          "user.custom-channel",
          "canvas",
          "creation",
          "agent"
        ],
        "baseUrl": "https://ai.kemeitv.cn",
        "requiresPublicMediaUrls": false,
        "auth": {
          "type": "bearer",
          "field": "apiKey"
        },
        "parameters": [
          {
            "name": "model",
            "type": "string",
            "mapping": "model",
            "description": "渠道配置的上游模型 ID，例如 wan3.0-video；与高级参数重复时必须一致。",
            "required": true
          },
          {
            "name": "prompt",
            "type": "string",
            "mapping": "prompt / input.prompt",
            "description": "视频描述；原生可使用纯媒体输入。"
          },
          {
            "name": "images",
            "type": "media[]",
            "mapping": "images / input.media",
            "description": "图片 URL 或 Base64 Data URI；canonical reference 转 reference_image。"
          },
          {
            "name": "videos",
            "type": "media[]",
            "mapping": "videos / input.media",
            "description": "完整参考视频可访问 URL；不会抽帧替代。"
          },
          {
            "name": "audios",
            "type": "media[]",
            "mapping": "audios / input.media",
            "description": "参考音频可访问 URL，需参考图片或视频。"
          },
          {
            "name": "duration",
            "type": "integer",
            "mapping": "duration / parameters.duration",
            "description": "秒数；优先 canonical output.duration。"
          },
          {
            "name": "aspectRatio",
            "type": "string",
            "mapping": "ratio / parameters.ratio",
            "description": "宽高比；优先 canonical output.aspectRatio。"
          },
          {
            "name": "resolution",
            "type": "string",
            "mapping": "resolution / parameters.resolution",
            "description": "分辨率；兼容接口去首尾空白并转大写，原生 canonical 转大写。"
          },
          {
            "name": "generateAudio",
            "type": "boolean",
            "mapping": "generate_audio / parameters.audio",
            "description": "生成声音；显式 false 保留。"
          },
          {
            "name": "watermark",
            "type": "boolean",
            "mapping": "watermark / parameters.watermark",
            "description": "水印；显式 false 保留。"
          },
          {
            "name": "providerOptions",
            "type": "object",
            "mapping": "km-kemei-wan3-video-native",
            "description": "高级字段仅从本插件命名空间读取；完整清单见 docs/options.schema.json。"
          },
          {
            "name": "options.input",
            "type": "object",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.input",
            "description": "完整原生 input 原样透传；不可与 canonical 媒体同时提供。"
          },
          {
            "name": "options.input.prompt",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.input.prompt",
            "description": "原生提示词；与非空 canonical prompt 一致。"
          },
          {
            "name": "options.input.media",
            "type": "array",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.input.media",
            "description": "原生 [{type,url}]；七类 role。"
          },
          {
            "name": "options.parameters",
            "type": "object",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters",
            "description": "完整对象原样透传；须显式 audio/watermark 匹配 canonical。"
          },
          {
            "name": "options.parameters.resolution",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.resolution",
            "description": "1080P / 720P / 480P；镜像已设 canonical resolution。"
          },
          {
            "name": "options.parameters.ratio",
            "type": "string",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.ratio",
            "description": "adaptive / 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16；镜像 canonical aspectRatio。"
          },
          {
            "name": "options.parameters.duration",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.duration",
            "description": "-1 或 2–30；镜像已设 canonical duration。"
          },
          {
            "name": "options.parameters.audio",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.audio",
            "description": "原生声音开关，匹配 canonical generateAudio。"
          },
          {
            "name": "options.parameters.seed",
            "type": "integer",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.seed",
            "description": "-1 或 0–2147483647。"
          },
          {
            "name": "options.parameters.prompt_extend",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.prompt_extend",
            "description": "官方默认 true；file/link 必须 true。"
          },
          {
            "name": "options.parameters.watermark",
            "type": "boolean",
            "required": false,
            "mapping": "providerOptions.km-kemei-wan3-video-native.parameters.watermark",
            "description": "原生水印开关，匹配 canonical watermark。"
          }
        ],
        "inputMedia": {
          "image": {
            "transports": [
              "url",
              "data-uri"
            ],
            "mimeTypes": [
              "image/jpeg",
              "image/png",
              "image/bmp",
              "image/webp"
            ]
          },
          "video": {
            "transports": [
              "url"
            ],
            "mimeTypes": [
              "video/mp4",
              "video/quicktime"
            ],
            "includesAudio": true
          },
          "audio": {
            "transports": [
              "url"
            ],
            "mimeTypes": [
              "audio/wav",
              "audio/mpeg"
            ]
          }
        },
        "response": {
          "taskId": {
            "$coalesce": [
              {
                "$ref": "response.id"
              },
              {
                "$ref": "response.task_id"
              },
              {
                "$ref": "response.output.task_id"
              },
              {
                "$ref": "taskId"
              }
            ]
          },
          "status": {
            "$if": {
              "condition": {
                "$eq": [
                  {
                    "$lower": {
                      "$coalesce": [
                        {
                          "$ref": "response.status"
                        },
                        {
                          "$ref": "response.output.task_status"
                        }
                      ]
                    }
                  },
                  "unknown"
                ]
              },
              "then": "failed",
              "else": {
                "$coalesce": [
                  {
                    "$ref": "response.status"
                  },
                  {
                    "$ref": "response.output.task_status"
                  },
                  "pending"
                ]
              }
            }
          },
          "videos": {
            "$coalesce": [
              {
                "$ref": "response.content_url"
              },
              {
                "$ref": "response.contentUrl"
              },
              {
                "$ref": "response.data.content_url"
              },
              {
                "$ref": "response.data.contentUrl"
              },
              {
                "$ref": "response.output.content_url"
              },
              {
                "$map": {
                  "from": {
                    "$ref": "response.data"
                  },
                  "as": "m",
                  "in": {
                    "$coalesce": [
                      {
                        "$ref": "m.content_url"
                      },
                      {
                        "$ref": "m.contentUrl"
                      },
                      {
                        "$ref": "m.url"
                      }
                    ]
                  }
                }
              },
              {
                "$ref": "response.output.video_url"
              },
              {
                "$ref": "response.video_url"
              }
            ]
          },
          "errorPaths": [
            "error.code",
            "error.message",
            "code",
            "output.code"
          ],
          "messagePaths": [
            "error.message",
            "message",
            "fail_reason",
            "output.message"
          ],
          "resultEphemeral": true,
          "usage": {
            "$ref": "response.usage"
          }
        },
        "id": "km-kemei-wan3-video-native",
        "label": "可美 Wan 3.0 Video（DashScope 原生）",
        "validations": [
          {
            "assert": {
              "$first": {
                "$map": {
                  "from": [
                    {
                      "media": {
                        "$coalesce": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.input.media"
                          },
                          {
                            "$if": {
                              "condition": {
                                "$ne": [
                                  {
                                    "$omitEmpty": {
                                      "$ref": "request.providerOptions.km-kemei-wan3-video-native.input"
                                    }
                                  },
                                  null
                                ]
                              },
                              "then": [],
                              "else": {
                                "$concatArrays": [
                                  {
                                    "$map": {
                                      "from": {
                                        "$coalesce": [
                                          {
                                            "$coalesce": [
                                              {
                                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                              },
                                              {
                                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                              }
                                            ]
                                          },
                                          {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$ref": "request.images"
                                                }
                                              },
                                              "as": "m",
                                              "in": {
                                                "url": {
                                                  "$ref": "m.value"
                                                },
                                                "role": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.role"
                                                        },
                                                        "reference"
                                                      ]
                                                    },
                                                    "then": "reference_image",
                                                    "else": {
                                                      "$omitEmpty": {
                                                        "$ref": "m.role"
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            {
                                              "$ref": "m"
                                            }
                                          ]
                                        },
                                        "type": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.role"
                                            },
                                            {
                                              "$ref": "m.type"
                                            },
                                            {
                                              "$if": {
                                                "condition": {
                                                  "$eq": [
                                                    {
                                                      "$len": {
                                                        "$coalesce": [
                                                          {
                                                            "$coalesce": [
                                                              {
                                                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                                              },
                                                              {
                                                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                                              }
                                                            ]
                                                          },
                                                          {
                                                            "$map": {
                                                              "from": {
                                                                "$sortByOrder": {
                                                                  "$ref": "request.images"
                                                                }
                                                              },
                                                              "as": "m",
                                                              "in": {
                                                                "url": {
                                                                  "$ref": "m.value"
                                                                },
                                                                "role": {
                                                                  "$if": {
                                                                    "condition": {
                                                                      "$eq": [
                                                                        {
                                                                          "$ref": "m.role"
                                                                        },
                                                                        "reference"
                                                                      ]
                                                                    },
                                                                    "then": "reference_image",
                                                                    "else": {
                                                                      "$omitEmpty": {
                                                                        "$ref": "m.role"
                                                                      }
                                                                    }
                                                                  }
                                                                }
                                                              }
                                                            }
                                                          }
                                                        ]
                                                      }
                                                    },
                                                    1
                                                  ]
                                                },
                                                "then": "first_frame",
                                                "else": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$len": {
                                                            "$coalesce": [
                                                              {
                                                                "$coalesce": [
                                                                  {
                                                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                                                  },
                                                                  {
                                                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                                                  }
                                                                ]
                                                              },
                                                              {
                                                                "$map": {
                                                                  "from": {
                                                                    "$sortByOrder": {
                                                                      "$ref": "request.images"
                                                                    }
                                                                  },
                                                                  "as": "m",
                                                                  "in": {
                                                                    "url": {
                                                                      "$ref": "m.value"
                                                                    },
                                                                    "role": {
                                                                      "$if": {
                                                                        "condition": {
                                                                          "$eq": [
                                                                            {
                                                                              "$ref": "m.role"
                                                                            },
                                                                            "reference"
                                                                          ]
                                                                        },
                                                                        "then": "reference_image",
                                                                        "else": {
                                                                          "$omitEmpty": {
                                                                            "$ref": "m.role"
                                                                          }
                                                                        }
                                                                      }
                                                                    }
                                                                  }
                                                                }
                                                              }
                                                            ]
                                                          }
                                                        },
                                                        2
                                                      ]
                                                    },
                                                    "then": {
                                                      "$if": {
                                                        "condition": {
                                                          "$eq": [
                                                            {
                                                              "$ref": "mIndex"
                                                            },
                                                            0
                                                          ]
                                                        },
                                                        "then": "first_frame",
                                                        "else": "last_frame"
                                                      }
                                                    },
                                                    "else": "reference_image"
                                                  }
                                                }
                                              }
                                            }
                                          ]
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$coalesce": [
                                          {
                                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.videos"
                                          },
                                          {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$ref": "request.videos"
                                                }
                                              },
                                              "as": "m",
                                              "in": {
                                                "url": {
                                                  "$ref": "m.value"
                                                },
                                                "role": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.role"
                                                        },
                                                        "reference"
                                                      ]
                                                    },
                                                    "then": "reference_video",
                                                    "else": {
                                                      "$omitEmpty": {
                                                        "$ref": "m.role"
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            {
                                              "$ref": "m"
                                            }
                                          ]
                                        },
                                        "type": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.role"
                                            },
                                            {
                                              "$ref": "m.type"
                                            },
                                            "reference_video"
                                          ]
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$coalesce": [
                                          {
                                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.audios"
                                          },
                                          {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$ref": "request.audios"
                                                }
                                              },
                                              "as": "m",
                                              "in": {
                                                "url": {
                                                  "$ref": "m.value"
                                                },
                                                "role": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.role"
                                                        },
                                                        "reference"
                                                      ]
                                                    },
                                                    "then": "reference_audio",
                                                    "else": {
                                                      "$omitEmpty": {
                                                        "$ref": "m.role"
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            {
                                              "$ref": "m"
                                            }
                                          ]
                                        },
                                        "type": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.role"
                                            },
                                            {
                                              "$ref": "m.type"
                                            },
                                            "reference_audio"
                                          ]
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$coalesce": [
                                          {
                                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.files"
                                          },
                                          {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$filter": {
                                                    "from": {
                                                      "$ref": "request.inputs"
                                                    },
                                                    "as": "m",
                                                    "where": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.kind"
                                                        },
                                                        "file"
                                                      ]
                                                    }
                                                  }
                                                }
                                              },
                                              "as": "m",
                                              "in": {
                                                "url": {
                                                  "$ref": "m.value"
                                                },
                                                "role": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.role"
                                                        },
                                                        "reference"
                                                      ]
                                                    },
                                                    "then": "file",
                                                    "else": {
                                                      "$omitEmpty": {
                                                        "$ref": "m.role"
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            {
                                              "$ref": "m"
                                            }
                                          ]
                                        },
                                        "type": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.role"
                                            },
                                            {
                                              "$ref": "m.type"
                                            },
                                            "file"
                                          ]
                                        }
                                      }
                                    }
                                  },
                                  {
                                    "$map": {
                                      "from": {
                                        "$coalesce": [
                                          {
                                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.links"
                                          },
                                          {
                                            "$map": {
                                              "from": {
                                                "$sortByOrder": {
                                                  "$filter": {
                                                    "from": {
                                                      "$ref": "request.inputs"
                                                    },
                                                    "as": "m",
                                                    "where": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.kind"
                                                        },
                                                        "link"
                                                      ]
                                                    }
                                                  }
                                                }
                                              },
                                              "as": "m",
                                              "in": {
                                                "url": {
                                                  "$ref": "m.value"
                                                },
                                                "role": {
                                                  "$if": {
                                                    "condition": {
                                                      "$eq": [
                                                        {
                                                          "$ref": "m.role"
                                                        },
                                                        "reference"
                                                      ]
                                                    },
                                                    "then": "link",
                                                    "else": {
                                                      "$omitEmpty": {
                                                        "$ref": "m.role"
                                                      }
                                                    }
                                                  }
                                                }
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      "as": "m",
                                      "in": {
                                        "url": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            {
                                              "$ref": "m"
                                            }
                                          ]
                                        },
                                        "type": {
                                          "$coalesce": [
                                            {
                                              "$ref": "m.role"
                                            },
                                            {
                                              "$ref": "m.type"
                                            },
                                            "link"
                                          ]
                                        }
                                      }
                                    }
                                  }
                                ]
                              }
                            }
                          }
                        ]
                      }
                    }
                  ],
                  "as": "v",
                  "in": {
                    "$and": [
                      {
                        "$eq": [
                          {
                            "$ref": "request.capability"
                          },
                          "video"
                        ]
                      },
                      {
                        "$ne": [
                          {
                            "$omitEmpty": {
                              "$trim": {
                                "$ref": "request.model"
                              }
                            }
                          },
                          null
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.input"
                              },
                              null
                            ]
                          },
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.input"
                                }
                              },
                              null
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                              },
                              null
                            ]
                          },
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                                }
                              },
                              null
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$coalesce": [
                                    {
                                      "$ref": "request.providerOptions.km-kemei-wan3-video-native.input.prompt"
                                    },
                                    {
                                      "$ref": "request.prompt"
                                    }
                                  ]
                                }
                              },
                              null
                            ]
                          },
                          {
                            "$gt": [
                              {
                                "$len": {
                                  "$ref": "v.media"
                                }
                              },
                              0
                            ]
                          }
                        ]
                      },
                      {
                        "$not": {
                          "$and": [
                            {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.input"
                                  }
                                },
                                null
                              ]
                            },
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$concatArrays": [
                                      {
                                        "$sortByOrder": {
                                          "$ref": "request.images"
                                        }
                                      },
                                      {
                                        "$sortByOrder": {
                                          "$ref": "request.videos"
                                        }
                                      },
                                      {
                                        "$sortByOrder": {
                                          "$ref": "request.audios"
                                        }
                                      },
                                      {
                                        "$sortByOrder": {
                                          "$filter": {
                                            "from": {
                                              "$ref": "request.inputs"
                                            },
                                            "as": "m",
                                            "where": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.kind"
                                                },
                                                "file"
                                              ]
                                            }
                                          }
                                        }
                                      },
                                      {
                                        "$sortByOrder": {
                                          "$filter": {
                                            "from": {
                                              "$ref": "request.inputs"
                                            },
                                            "as": "m",
                                            "where": {
                                              "$eq": [
                                                {
                                                  "$ref": "m.kind"
                                                },
                                                "link"
                                              ]
                                            }
                                          }
                                        }
                                      }
                                    ]
                                  }
                                },
                                0
                              ]
                            }
                          ]
                        }
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$concatArrays": [
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                },
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                },
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.videos"
                                },
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.audios"
                                },
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.files"
                                },
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.links"
                                }
                              ]
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.model"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.prompt"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.negative_prompt"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.resolution"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.size"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.ratio"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.duration"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.generate_audio"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.watermark"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.web_search"
                          },
                          null
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.providerOptions.km-kemei-wan3-video-native.seed"
                          },
                          null
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.input.prompt"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.prompt"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.input.prompt"
                              },
                              {
                                "$ref": "request.prompt"
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.input"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.prompt"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.input.prompt"
                              },
                              {
                                "$ref": "request.prompt"
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.duration"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.duration"
                                      },
                                      {
                                        "$omitEmpty": {
                                          "$if": {
                                            "condition": {
                                              "$ne": [
                                                {
                                                  "$ref": "request.duration"
                                                },
                                                0
                                              ]
                                            },
                                            "then": {
                                              "$ref": "request.duration"
                                            },
                                            "else": null
                                          }
                                        }
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.duration"
                              },
                              {
                                "$coalesce": [
                                  {
                                    "$ref": "request.output.duration"
                                  },
                                  {
                                    "$omitEmpty": {
                                      "$if": {
                                        "condition": {
                                          "$ne": [
                                            {
                                              "$ref": "request.duration"
                                            },
                                            0
                                          ]
                                        },
                                        "then": {
                                          "$ref": "request.duration"
                                        },
                                        "else": null
                                      }
                                    }
                                  }
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.ratio"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.aspectRatio"
                                      },
                                      {
                                        "$ref": "request.aspectRatio"
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.ratio"
                              },
                              {
                                "$coalesce": [
                                  {
                                    "$ref": "request.output.aspectRatio"
                                  },
                                  {
                                    "$ref": "request.aspectRatio"
                                  }
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.resolution"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.resolution"
                                      },
                                      {
                                        "$ref": "request.resolution"
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$upper": {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.resolution"
                                }
                              },
                              {
                                "$upper": {
                                  "$coalesce": [
                                    {
                                      "$ref": "request.output.resolution"
                                    },
                                    {
                                      "$ref": "request.resolution"
                                    }
                                  ]
                                }
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.audio"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$or": [
                                      {
                                        "$eq": [
                                          {
                                            "$ref": "request.output.generateAudio"
                                          },
                                          true
                                        ]
                                      },
                                      {
                                        "$eq": [
                                          {
                                            "$ref": "request.generateAudio"
                                          },
                                          true
                                        ]
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.audio"
                              },
                              {
                                "$or": [
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.output.generateAudio"
                                      },
                                      true
                                    ]
                                  },
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.generateAudio"
                                      },
                                      true
                                    ]
                                  }
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.watermark"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$or": [
                                      {
                                        "$eq": [
                                          {
                                            "$ref": "request.output.watermark"
                                          },
                                          true
                                        ]
                                      },
                                      {
                                        "$eq": [
                                          {
                                            "$ref": "request.watermark"
                                          },
                                          true
                                        ]
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.watermark"
                              },
                              {
                                "$or": [
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.output.watermark"
                                      },
                                      true
                                    ]
                                  },
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.watermark"
                                      },
                                      true
                                    ]
                                  }
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$not": {
                                    "$in": [
                                      {
                                        "$ref": "m.type"
                                      },
                                      [
                                        "first_frame",
                                        "last_frame",
                                        "reference_image",
                                        "reference_video",
                                        "reference_audio",
                                        "file",
                                        "link"
                                      ]
                                    ]
                                  }
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$not": {
                          "$and": [
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "first_frame",
                                            "last_frame"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            },
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "reference_image",
                                            "reference_video",
                                            "reference_audio",
                                            "file",
                                            "link"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            }
                          ]
                        }
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$not": {
                                    "$in": [
                                      {
                                        "$first": {
                                          "$split": [
                                            {
                                              "$ref": "m.url"
                                            },
                                            ":"
                                          ]
                                        }
                                      },
                                      [
                                        "http",
                                        "https",
                                        "oss",
                                        "data"
                                      ]
                                    ]
                                  }
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$and": [
                                    {
                                      "$not": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "first_frame",
                                            "last_frame",
                                            "reference_image"
                                          ]
                                        ]
                                      }
                                    },
                                    {
                                      "$not": {
                                        "$in": [
                                          {
                                            "$first": {
                                              "$split": [
                                                {
                                                  "$ref": "m.url"
                                                },
                                                ":"
                                              ]
                                            }
                                          },
                                          [
                                            "http",
                                            "https",
                                            "oss"
                                          ]
                                        ]
                                      }
                                    }
                                  ]
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$and": [
                                    {
                                      "$eq": [
                                        {
                                          "$ref": "m.type"
                                        },
                                        "link"
                                      ]
                                    },
                                    {
                                      "$not": {
                                        "$in": [
                                          {
                                            "$first": {
                                              "$split": [
                                                {
                                                  "$ref": "m.url"
                                                },
                                                ":"
                                              ]
                                            }
                                          },
                                          [
                                            "http",
                                            "https"
                                          ]
                                        ]
                                      }
                                    }
                                  ]
                                }
                              }
                            }
                          },
                          0
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.duration"
                                      },
                                      {
                                        "$omitEmpty": {
                                          "$if": {
                                            "condition": {
                                              "$ne": [
                                                {
                                                  "$ref": "request.duration"
                                                },
                                                0
                                              ]
                                            },
                                            "then": {
                                              "$ref": "request.duration"
                                            },
                                            "else": null
                                          }
                                        }
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.duration"
                                }
                              },
                              null
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.aspectRatio"
                                      },
                                      {
                                        "$ref": "request.aspectRatio"
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.ratio"
                                }
                              },
                              null
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.resolution"
                                      },
                                      {
                                        "$ref": "request.resolution"
                                      }
                                    ]
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$ne": [
                              {
                                "$omitEmpty": {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.resolution"
                                }
                              },
                              null
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.audio"
                              },
                              {
                                "$or": [
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.output.generateAudio"
                                      },
                                      true
                                    ]
                                  },
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.generateAudio"
                                      },
                                      true
                                    ]
                                  }
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$ne": [
                                {
                                  "$omitEmpty": {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                                  }
                                },
                                null
                              ]
                            }
                          },
                          {
                            "$eq": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.watermark"
                              },
                              {
                                "$or": [
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.output.watermark"
                                      },
                                      true
                                    ]
                                  },
                                  {
                                    "$eq": [
                                      {
                                        "$ref": "request.watermark"
                                      },
                                      true
                                    ]
                                  }
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "first_frame"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          1
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "last_frame"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          1
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "reference_image"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          10
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "reference_video"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          5
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "reference_audio"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          5
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "file"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          1
                        ]
                      },
                      {
                        "$lte": [
                          {
                            "$len": {
                              "$filter": {
                                "from": {
                                  "$ref": "v.media"
                                },
                                "as": "m",
                                "where": {
                                  "$in": [
                                    {
                                      "$ref": "m.type"
                                    },
                                    [
                                      "link"
                                    ]
                                  ]
                                }
                              }
                            }
                          },
                          1
                        ]
                      },
                      {
                        "$not": {
                          "$and": [
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "file"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            },
                            {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "link"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            }
                          ]
                        }
                      },
                      {
                        "$or": [
                          {
                            "$not": {
                              "$gt": [
                                {
                                  "$len": {
                                    "$filter": {
                                      "from": {
                                        "$ref": "v.media"
                                      },
                                      "as": "m",
                                      "where": {
                                        "$in": [
                                          {
                                            "$ref": "m.type"
                                          },
                                          [
                                            "file",
                                            "link"
                                          ]
                                        ]
                                      }
                                    }
                                  }
                                },
                                0
                              ]
                            }
                          },
                          {
                            "$ne": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.prompt_extend"
                              },
                              false
                            ]
                          }
                        ]
                      },
                      {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.resolution"
                              },
                              {
                                "$upper": {
                                  "$coalesce": [
                                    {
                                      "$ref": "request.output.resolution"
                                    },
                                    {
                                      "$ref": "request.resolution"
                                    }
                                  ]
                                }
                              },
                              "1080P"
                            ]
                          },
                          [
                            "1080P",
                            "720P",
                            "480P"
                          ]
                        ]
                      },
                      {
                        "$in": [
                          {
                            "$coalesce": [
                              {
                                "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.ratio"
                              },
                              {
                                "$coalesce": [
                                  {
                                    "$ref": "request.output.aspectRatio"
                                  },
                                  {
                                    "$ref": "request.aspectRatio"
                                  }
                                ]
                              },
                              "adaptive"
                            ]
                          },
                          [
                            "adaptive",
                            "21:9",
                            "16:9",
                            "4:3",
                            "1:1",
                            "3:4",
                            "9:16"
                          ]
                        ]
                      },
                      {
                        "$or": [
                          {
                            "$eq": [
                              {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.duration"
                                  },
                                  {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.output.duration"
                                      },
                                      {
                                        "$omitEmpty": {
                                          "$if": {
                                            "condition": {
                                              "$ne": [
                                                {
                                                  "$ref": "request.duration"
                                                },
                                                0
                                              ]
                                            },
                                            "then": {
                                              "$ref": "request.duration"
                                            },
                                            "else": null
                                          }
                                        }
                                      }
                                    ]
                                  },
                                  5
                                ]
                              },
                              -1
                            ]
                          },
                          {
                            "$and": [
                              {
                                "$gte": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.duration"
                                      },
                                      {
                                        "$coalesce": [
                                          {
                                            "$ref": "request.output.duration"
                                          },
                                          {
                                            "$omitEmpty": {
                                              "$if": {
                                                "condition": {
                                                  "$ne": [
                                                    {
                                                      "$ref": "request.duration"
                                                    },
                                                    0
                                                  ]
                                                },
                                                "then": {
                                                  "$ref": "request.duration"
                                                },
                                                "else": null
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      5
                                    ]
                                  },
                                  2
                                ]
                              },
                              {
                                "$lte": [
                                  {
                                    "$coalesce": [
                                      {
                                        "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.duration"
                                      },
                                      {
                                        "$coalesce": [
                                          {
                                            "$ref": "request.output.duration"
                                          },
                                          {
                                            "$omitEmpty": {
                                              "$if": {
                                                "condition": {
                                                  "$ne": [
                                                    {
                                                      "$ref": "request.duration"
                                                    },
                                                    0
                                                  ]
                                                },
                                                "then": {
                                                  "$ref": "request.duration"
                                                },
                                                "else": null
                                              }
                                            }
                                          }
                                        ]
                                      },
                                      5
                                    ]
                                  },
                                  30
                                ]
                              }
                            ]
                          }
                        ]
                      },
                      {
                        "$and": [
                          {
                            "$gte": [
                              {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.seed"
                                  },
                                  -1
                                ]
                              },
                              -1
                            ]
                          },
                          {
                            "$lte": [
                              {
                                "$coalesce": [
                                  {
                                    "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters.seed"
                                  },
                                  -1
                                ]
                              },
                              2147483647
                            ]
                          }
                        ]
                      }
                    ]
                  }
                }
              }
            },
            "message": "原生参数无效或与 canonical 配置冲突；请检查模型、input 媒体角色/URL、首尾与参考互斥、file/link 二选一、数量限制，以及 parameters 的取值和 canonical 一致性。"
          }
        ],
        "create": {
          "method": "POST",
          "path": "/api/v1/services/aigc/video-generation/video-synthesis",
          "originPath": true,
          "contentType": "application/json",
          "headers": {
            "X-DashScope-Async": "enable"
          },
          "body": {
            "model": {
              "$ref": "request.model"
            },
            "input": {
              "$coalesce": [
                {
                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.input"
                },
                {
                  "prompt": {
                    "$omitEmpty": {
                      "$ref": "request.prompt"
                    }
                  },
                  "media": {
                    "$omitEmpty": {
                      "$concatArrays": [
                        {
                          "$map": {
                            "from": {
                              "$coalesce": [
                                {
                                  "$coalesce": [
                                    {
                                      "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                    },
                                    {
                                      "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                    }
                                  ]
                                },
                                {
                                  "$map": {
                                    "from": {
                                      "$sortByOrder": {
                                        "$ref": "request.images"
                                      }
                                    },
                                    "as": "m",
                                    "in": {
                                      "url": {
                                        "$ref": "m.value"
                                      },
                                      "role": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "m.role"
                                              },
                                              "reference"
                                            ]
                                          },
                                          "then": "reference_image",
                                          "else": {
                                            "$omitEmpty": {
                                              "$ref": "m.role"
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              ]
                            },
                            "as": "m",
                            "in": {
                              "url": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.url"
                                  },
                                  {
                                    "$ref": "m"
                                  }
                                ]
                              },
                              "type": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.role"
                                  },
                                  {
                                    "$ref": "m.type"
                                  },
                                  {
                                    "$if": {
                                      "condition": {
                                        "$eq": [
                                          {
                                            "$len": {
                                              "$coalesce": [
                                                {
                                                  "$coalesce": [
                                                    {
                                                      "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                                    },
                                                    {
                                                      "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                                    }
                                                  ]
                                                },
                                                {
                                                  "$map": {
                                                    "from": {
                                                      "$sortByOrder": {
                                                        "$ref": "request.images"
                                                      }
                                                    },
                                                    "as": "m",
                                                    "in": {
                                                      "url": {
                                                        "$ref": "m.value"
                                                      },
                                                      "role": {
                                                        "$if": {
                                                          "condition": {
                                                            "$eq": [
                                                              {
                                                                "$ref": "m.role"
                                                              },
                                                              "reference"
                                                            ]
                                                          },
                                                          "then": "reference_image",
                                                          "else": {
                                                            "$omitEmpty": {
                                                              "$ref": "m.role"
                                                            }
                                                          }
                                                        }
                                                      }
                                                    }
                                                  }
                                                }
                                              ]
                                            }
                                          },
                                          1
                                        ]
                                      },
                                      "then": "first_frame",
                                      "else": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$len": {
                                                  "$coalesce": [
                                                    {
                                                      "$coalesce": [
                                                        {
                                                          "$ref": "request.providerOptions.km-kemei-wan3-video-native.images"
                                                        },
                                                        {
                                                          "$ref": "request.providerOptions.km-kemei-wan3-video-native.image_urls"
                                                        }
                                                      ]
                                                    },
                                                    {
                                                      "$map": {
                                                        "from": {
                                                          "$sortByOrder": {
                                                            "$ref": "request.images"
                                                          }
                                                        },
                                                        "as": "m",
                                                        "in": {
                                                          "url": {
                                                            "$ref": "m.value"
                                                          },
                                                          "role": {
                                                            "$if": {
                                                              "condition": {
                                                                "$eq": [
                                                                  {
                                                                    "$ref": "m.role"
                                                                  },
                                                                  "reference"
                                                                ]
                                                              },
                                                              "then": "reference_image",
                                                              "else": {
                                                                "$omitEmpty": {
                                                                  "$ref": "m.role"
                                                                }
                                                              }
                                                            }
                                                          }
                                                        }
                                                      }
                                                    }
                                                  ]
                                                }
                                              },
                                              2
                                            ]
                                          },
                                          "then": {
                                            "$if": {
                                              "condition": {
                                                "$eq": [
                                                  {
                                                    "$ref": "mIndex"
                                                  },
                                                  0
                                                ]
                                              },
                                              "then": "first_frame",
                                              "else": "last_frame"
                                            }
                                          },
                                          "else": "reference_image"
                                        }
                                      }
                                    }
                                  }
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$map": {
                            "from": {
                              "$coalesce": [
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.videos"
                                },
                                {
                                  "$map": {
                                    "from": {
                                      "$sortByOrder": {
                                        "$ref": "request.videos"
                                      }
                                    },
                                    "as": "m",
                                    "in": {
                                      "url": {
                                        "$ref": "m.value"
                                      },
                                      "role": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "m.role"
                                              },
                                              "reference"
                                            ]
                                          },
                                          "then": "reference_video",
                                          "else": {
                                            "$omitEmpty": {
                                              "$ref": "m.role"
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              ]
                            },
                            "as": "m",
                            "in": {
                              "url": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.url"
                                  },
                                  {
                                    "$ref": "m"
                                  }
                                ]
                              },
                              "type": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.role"
                                  },
                                  {
                                    "$ref": "m.type"
                                  },
                                  "reference_video"
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$map": {
                            "from": {
                              "$coalesce": [
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.audios"
                                },
                                {
                                  "$map": {
                                    "from": {
                                      "$sortByOrder": {
                                        "$ref": "request.audios"
                                      }
                                    },
                                    "as": "m",
                                    "in": {
                                      "url": {
                                        "$ref": "m.value"
                                      },
                                      "role": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "m.role"
                                              },
                                              "reference"
                                            ]
                                          },
                                          "then": "reference_audio",
                                          "else": {
                                            "$omitEmpty": {
                                              "$ref": "m.role"
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              ]
                            },
                            "as": "m",
                            "in": {
                              "url": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.url"
                                  },
                                  {
                                    "$ref": "m"
                                  }
                                ]
                              },
                              "type": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.role"
                                  },
                                  {
                                    "$ref": "m.type"
                                  },
                                  "reference_audio"
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$map": {
                            "from": {
                              "$coalesce": [
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.files"
                                },
                                {
                                  "$map": {
                                    "from": {
                                      "$sortByOrder": {
                                        "$filter": {
                                          "from": {
                                            "$ref": "request.inputs"
                                          },
                                          "as": "m",
                                          "where": {
                                            "$eq": [
                                              {
                                                "$ref": "m.kind"
                                              },
                                              "file"
                                            ]
                                          }
                                        }
                                      }
                                    },
                                    "as": "m",
                                    "in": {
                                      "url": {
                                        "$ref": "m.value"
                                      },
                                      "role": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "m.role"
                                              },
                                              "reference"
                                            ]
                                          },
                                          "then": "file",
                                          "else": {
                                            "$omitEmpty": {
                                              "$ref": "m.role"
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              ]
                            },
                            "as": "m",
                            "in": {
                              "url": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.url"
                                  },
                                  {
                                    "$ref": "m"
                                  }
                                ]
                              },
                              "type": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.role"
                                  },
                                  {
                                    "$ref": "m.type"
                                  },
                                  "file"
                                ]
                              }
                            }
                          }
                        },
                        {
                          "$map": {
                            "from": {
                              "$coalesce": [
                                {
                                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.links"
                                },
                                {
                                  "$map": {
                                    "from": {
                                      "$sortByOrder": {
                                        "$filter": {
                                          "from": {
                                            "$ref": "request.inputs"
                                          },
                                          "as": "m",
                                          "where": {
                                            "$eq": [
                                              {
                                                "$ref": "m.kind"
                                              },
                                              "link"
                                            ]
                                          }
                                        }
                                      }
                                    },
                                    "as": "m",
                                    "in": {
                                      "url": {
                                        "$ref": "m.value"
                                      },
                                      "role": {
                                        "$if": {
                                          "condition": {
                                            "$eq": [
                                              {
                                                "$ref": "m.role"
                                              },
                                              "reference"
                                            ]
                                          },
                                          "then": "link",
                                          "else": {
                                            "$omitEmpty": {
                                              "$ref": "m.role"
                                            }
                                          }
                                        }
                                      }
                                    }
                                  }
                                }
                              ]
                            },
                            "as": "m",
                            "in": {
                              "url": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.url"
                                  },
                                  {
                                    "$ref": "m"
                                  }
                                ]
                              },
                              "type": {
                                "$coalesce": [
                                  {
                                    "$ref": "m.role"
                                  },
                                  {
                                    "$ref": "m.type"
                                  },
                                  "link"
                                ]
                              }
                            }
                          }
                        }
                      ]
                    }
                  }
                }
              ]
            },
            "parameters": {
              "$coalesce": [
                {
                  "$ref": "request.providerOptions.km-kemei-wan3-video-native.parameters"
                },
                {
                  "resolution": {
                    "$omitEmpty": {
                      "$upper": {
                        "$coalesce": [
                          {
                            "$ref": "request.output.resolution"
                          },
                          {
                            "$ref": "request.resolution"
                          }
                        ]
                      }
                    }
                  },
                  "ratio": {
                    "$omitEmpty": {
                      "$coalesce": [
                        {
                          "$ref": "request.output.aspectRatio"
                        },
                        {
                          "$ref": "request.aspectRatio"
                        }
                      ]
                    }
                  },
                  "duration": {
                    "$omitEmpty": {
                      "$coalesce": [
                        {
                          "$ref": "request.output.duration"
                        },
                        {
                          "$omitEmpty": {
                            "$if": {
                              "condition": {
                                "$ne": [
                                  {
                                    "$ref": "request.duration"
                                  },
                                  0
                                ]
                              },
                              "then": {
                                "$ref": "request.duration"
                              },
                              "else": null
                            }
                          }
                        }
                      ]
                    }
                  },
                  "audio": {
                    "$or": [
                      {
                        "$eq": [
                          {
                            "$ref": "request.output.generateAudio"
                          },
                          true
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.generateAudio"
                          },
                          true
                        ]
                      }
                    ]
                  },
                  "watermark": {
                    "$or": [
                      {
                        "$eq": [
                          {
                            "$ref": "request.output.watermark"
                          },
                          true
                        ]
                      },
                      {
                        "$eq": [
                          {
                            "$ref": "request.watermark"
                          },
                          true
                        ]
                      }
                    ]
                  }
                }
              ]
            }
          }
        },
        "poll": {
          "method": "GET",
          "path": "/api/v1/tasks/{{taskId}}",
          "originPath": true
        }
      }
    ]
  },
  "documentation": "<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"
}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
