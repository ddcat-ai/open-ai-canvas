# Xiaomi MiMo 完整接口合同

本包依据小米官方文档实现，仅包含七个现行模型。默认 Base URL 为 `https://api.xiaomimimo.com`，请求均为 JSON POST。认证使用官方支持的 `Authorization: Bearer <API_KEY>`；官方也支持 `api-key`，本包选 Bearer。

| Provider ID / providerOptions namespace / frontend selected ID | 路径 | 模型 |
| --- | --- | --- |
| `xiaomi-mimo-chat` | `/v1/chat/completions` | `mimo-v2.6-flash`, `mimo-v2.6-pro`, `mimo-v2.6-pro-ultraspeed` |
| `xiaomi-mimo-responses` | `/v1/responses` | `mimo-v2.6-flash`, `mimo-v2.6-pro`, `mimo-v2.6-pro-ultraspeed` |
| `xiaomi-mimo-anthropic` | `/anthropic/v1/messages` | `mimo-v2.6-flash`, `mimo-v2.6-pro`, `mimo-v2.6-pro-ultraspeed` |
| `xiaomi-mimo-asr` | `/v1/chat/completions` | `mimo-v2.5-asr` |
| `xiaomi-mimo-tts` | `/v1/chat/completions` | `mimo-v2.5-tts`, `mimo-v2.5-tts-voiceclone`, `mimo-v2.5-tts-voicedesign` |

三个文本模型上下文均为 1M，输出上限均为 131072 token（包含思考）。不列出已退役的 V2.5 文本模型。实际上下文预算同时受宿主模型配置和媒体 token 开销约束，插件不截断历史。

## 配置字段

`apiKey`：必填secret，小米官方API Key；由宿主渠道配置提供，不写入请求正文或URL。

## 调用方式、冲突与校验边界

统一请求的 `model` 必填；`prompt/messages/instructions/images/videos/audios` 可由插件转换。需要完整工具历史、思考内容、命名空间或多智能体输入时，直接填写 `providerOptions[providerId]` 原生 body 字段；可省略 model，其余原生字段、false、0、nullable 值和嵌套对象原样保留。原生 messages/input 与统一 prompt/messages/media 不可混用；两者同时存在且不同会在 BuildCreate 报错。原生 model 与统一 model 不同时报错。

统一 `extra.max_tokens` 转换到 Chat `max_completion_tokens`、Responses `max_output_tokens`、Anthropic `max_tokens`；同名 extra 字段亦支持。多个非空来源不同即报错。Chat/Responses 的原生 `max_tokens` 不在官方字段内，会明确拒绝。不要用 `extra_body` 包装，namespace 本身就是原生 body。

文本的统一 extra.temperature/top_p/stream/tools/tool_choice/thinking/reasoning/response_format 按各路由官方同名字段映射，与原生字段同时存在且不同时报错；该路由不支持的字段明确拒绝。Anthropic tool_choice须原生对象，Responses结构化输出使用原生text.format，不能传Chat response_format。完整原生字段以namespace为准。参数是否成功传递以真实BuildCreate与宿主HTTP集成回归为依据。

已知错误协议字段、枚举/数值边界、模型选择、输入冲突与 TTS 模型专属字段由 manifest validations 在 BuildCreate 执行。当前 SDK 无对象键枚举和 JSON Schema 执行入口，未知字段会保留交由官方上游校验；调用方可先用随包 options.schema.json 拒绝未知字段和错误类型。DSL 数值比较不等同类型校验，不能宣称全部未知字段或错误类型都在本地拒绝。

Agent 使用 `chatCompletion` / `responses` / `claude` 原生 body，覆盖 model 为统一 c.Model。BuildAgent 当前不运行 manifest validations；原生完整 body 透传，模型/字段/类型由调用方 schema 与官方上游校验。它不经过统一文本消息转换。宿主主调用路径runTextTask按声明路径识别已知TextWire，使用已有Chat/Responses/Anthropic解析器，完整解析多块文字、思考与function工具返回。通用SDK直接调用ParseAgent时，Manifest AgentResponse仅支持固定索引路径，不支持通配符或表达式，不应假装其能完整解析复杂返回；已知TextWire主路径不依赖这些通配符映射。Responses通用ParseCreate使用嵌套map保留全部message.content与reasoning文本块；新宿主通用SDK递归展平返回数组，旧宿主仍可导入全部独立包并经主路径使用七模型，直接通用ParseCreate的多块归一受旧SDK限制。完整原始响应不会因此改写。Responses custom/namespace/multi-agent等完整字段可传输，宿主是否能执行或保存其返回类型需独立集成。不要将传输能力解释为宿主执行全部 Responses 工具类型的能力。

## 思考、工具与结构化输出

Chat/Anthropic: `thinking:{type:'enabled'|'disabled'}`，默认开启。Responses: `reasoning.effort` = none|minimal|low|medium|high|xhigh|max|ultra；none 关闭，其余全部开启且目前强度等效，minimal 映射 low，xhigh/max/ultra 映射 high。文档默认 enabled 表示默认行为，不是合法 effort 枚举。

开启思考时 temperature/top_p 实际强制 1.0/0.95。本包对与这两个值冲突的显式配置在 BuildCreate 报错，避免静默失效；关闭思考可自定义 temperature [0,1.5]、top_p [0.01,1]。旧宿主Anthropic主调用路径会无条件删除采样参数；如需该路由关闭思考后精确采样，需更新包含MiMo三个精确模型采样修复的主程序。Chat/Responses无此旧宿主限制。tool_choice 仅 auto（Anthropic 为对象 type:auto，可带 disable_parallel_tool_use:false/true）；非 auto 官方会移除，本包在 BuildCreate 拒绝。

Chat response_format、Responses text.format 仅支持 text/json_object；没有已文档化 json_schema 合同。JSON 模式仍需在提示词要求生成 JSON。Chat 支持 function 和 web_search，web_search 使用前需开通官方联网服务插件，force_search 默认 false、max_keyword 与 limit 默认5，范围1..50。Responses 支持 function/custom/namespace；Anthropic tools 使用 name/description/type:custom/input_schema。具体字段与完整嵌套分支见下表。

思考工具多轮必须回传完整 Chat reasoning_content / Anthropic thinking blocks / Responses reasoning items；不要从历史里删除。SDK 统一 Message 仅有 role/content，完整工具历史必须使用 namespace 原生 messages/input 或 Agent 原生 body。

## 多模态

三文本模型支持图片、音频、视频。URL 单文件上限：图50MB、音100MB、视频300MB；Base64编码字符串均≤50MB。MB十进制/二进制未被官方明确，本包使用十进制保守门禁（完整DataURI前缀也计入）。图片 JPEG/PNG/GIF/WebP/BMP；音频 MP3/WAV/FLAC/M4A/OGG；视频 MP4/MOV/AVI/WMV。数量和时长由上下文预算限制，无固定数量/时长承诺。URL须公网可访问，插件不伪造上传接口。

Chat 图片 image_url.url、音频 input_audio.data、视频 video_url.url；视频 fps [0.1,10] 默认2、media_resolution default|max。Responses 图片 input_image.image_url、音频 input_audio.audio_url、视频 input_video.video_url 都是字符串，视频参数在块顶层。Anthropic image/audio/video 的 source 使用 base64(media_type,data) 或 url(url)，视频参数位于 source。原生嵌套属性不会被 canonical 转换覆盖。完整视频携带原音轨，是否能理解声音取决于具体模型服务。宿主媒体准入在任务预算、归属和传输校验后才发送请求。

## ASR

ASR没有官方输出token控制字段。宿主为文本任务自动注入的canonical extra.max_tokens/max_output_tokens/max_completion_tokens仅为内部预算，本包不拒绝，也绝不向MiMo下发；providerOptions原生同名字段仍明确拒绝。这不表示ASR支持设置输出token上限。

mimo-v2.5-asr 同样使用 /v1/chat/completions；不是 /audio/transcriptions 或 multipart。只支持一条 user 消息、一个 input_audio 块，WAV/MP3 的 Data URL 或纯 Base64。纯 Base64 必须 format:wav|mp3；Data URL 的 MIME 必须 audio/wav、audio/mpeg、audio/mp3，与 format 同时出现时必须匹配。编码后≤10MB（保守包含前缀），不能传公网 URL。asr_options.language = auto 默认|zh|en。stream boolean 默认 false；ASR 使用宿主 Chat 文本 SSE 解析，不产生音频输出。

| 字段 | 类型/条件 | 说明 |
| --- | --- | --- |
| model | string 必填 | mimo-v2.5-asr |
| messages | array 必填 | 仅一条 role:user |
| messages[].content | array 必填 | 仅一个 type:input_audio |
| messages[].content[].input_audio.data | string 必填 | Data URL / Base64，≤10MB |
| messages[].content[].input_audio.format | wav / mp3 | 纯Base64必填，需与MIME匹配 |
| asr_options.language | auto / zh / en | 默认auto |
| stream | boolean | 默认false |

返回 choices[].message.content 为识别文本；SSE 为 choices[].delta.content。保留整个 usage（含音频 token 与 seconds），ASR 官方按输入时长计费，不能把 token 限流当作 token 计费合同。

## TTS 三模型

统一 prompt 转为 assistant.content（实际朗读文本），extra.audioInstructions 优先于统一 instructions，作为 user.content（风格或音色描述）。extra.audioVoice/audioFormat 对应 audio.voice/format，和原生同字段冲突会拒绝。原生 messages 可搭配克隆参考音频，和不同的统一 prompt 或指令不能混用。宿主 extra.audioSpeed 空串、数值 1 或字符串 1 为中性默认，向上游省略。速度、方言、情绪由 user 自然语言或 assistant 文本标签控制。

| 原生字段 | 类型/默认 | 模型限制 |
| --- | --- | --- |
| model | string 必填 | mimo-v2.5-tts / -voiceclone / -voicedesign |
| messages[].role | user / assistant | user为风格或描述；assistant为朗读文本 |
| messages[].content | string 必填 | 不能传OpenAI speech input字段 |
| audio.format | wav默认 / mp3 / pcm / pcm16 | pcm等同pcm16；流式默认pcm |
| audio.voice | string | tts可省，枚举见下；clone必填样本；design禁止 |
| audio.optimize_text_preview | boolean 默认false | 仅design支持；true可省assistant文本 |
| stream | boolean 默认false | 官方支持SSE，当前宿主包明确拒绝true，见限制 |

预置模型 voice 枚举 mimo_default、冰糖、茉莉、苏打、白桦、Mia、Chloe、Milo、Dean。mimo_default 在中国集群默认冰糖，其他集群默认 Mia。仅预置模型支持唱歌，在朗读文本开头添加 (唱歌)、(sing) 或 (singing)。宿主的 OpenAI 预置音色值视为旧默认值，预置模型在无显式音色时使用 mimo_default；原生 audio.voice 必须使用当前模型支持的值。voiceclone 须传一份带 Data URL 前缀的 WAV/MP3 样本，支持原生 audio.voice、extra.audioVoice 或单个统一 audios/inputs 音频；有 URL 和 Data URL 时优先使用 Data URL。原生和统一来源存在差异时拒绝。Base64 内容上限为 10 MB，支持 audio/wav、audio/mpeg、audio/mp3。voicedesign 必须有 user 描述；optimize_text_preview=true 时会润色或自动生成实际播报文本。

非流 JSON 的 choices[].message.audio.data 是纯Base64，audio.id是音频ID；expires_at/transcript目前null，没有output_id。插件把完整音频包装 data:<MIME>;base64,...，wav=>audio/wav、mp3=>audio/mpeg、pcm/pcm16=>audio/pcm。PCM为无容器头的原始24kHz PCM16LE单声道，当前宿主未封WAV，浏览器未保证可播放；可选择wav/mp3。设计优化文本映射 final_text_preview，保留完整usage。

### 官方SSE与当前宿主限制

官方 stream=true 返回 choices[].delta.audio.data；应对每个独立Base64块解码再拼接字节，跳过空choices/nullaudio/纯usage。普通tts支持实时低延迟；clone/design目前推理结束后一次兼容SSE。指南推荐流式pcm16；clone个别示例wav与其PCM解码注释矛盾，不能承诺流式wav容器。

现有 SDK streamedJsonAudio 仅处理 Doubao data/audio/audio.data 路径，无法重组此SSE音频。本包仅运行非流 TTS，BuildCreate 对 stream:true 精准报错，不宣称已支持TTS流式。原生官方参数和下列参考示例仍完整保留，供未来宿主支持后使用：

```json
{"model":"mimo-v2.5-tts","messages":[{"role":"assistant","content":"你好。"}],"audio":{"voice":"mimo_default","format":"pcm16"},"stream":true}
```

## 官方限流与错误

限流按同账号同模型全部API Key汇总，RPM/TPM随官方套餐或活动变化；以 https://mimo.mi.com/docs/zh-CN/api/guidance/rate-limit 为准。ASR表列RPM100/TPM10K，三个TTS各RPM100/TPM10M。上游429需等待窗口，不自动重发收费任务；本包不触发任何联网模型调用。错误读取 error.code/error.type/error.message，保留官方原始usage，插件不伪造账单字段。

## 完整文本字段、返回与SSE清单

以下表从官方页面Schema全部隐藏分支原样展开。路径中带空格的大写名称是文档union分支名，不是JSON字段。必填标记是其所在分支的局部要求。请求以同名namespace原生映射；响应和SSE字段供调用方识别，宿主只归一文字/思考/function工具/音频/usage等已有能力。`docs/official-*.json`保存全部原始结构以供核对。

### chat


请求

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `messages` | array | 是 | — | 对话的消息列表。 |
| `messages.Developer message` | object | 否 | — | 开发者提供的指令，模型应遵循这些指令，而不受用户发送的消息影响。 |
| `messages.Developer message.content` | string / array | 是 | — | 开发者消息的内容。 |
| `messages.Developer message.content.Text content` | string | 否 | — | 开发者消息的内容。 |
| `messages.Developer message.content.Array of content parts` | array | 否 | — | 一个由指定类型的内容部分组成的数组。对于开发者消息，仅支持 text 类型。 |
| `messages.Developer message.content.Array of content parts.Text content part` | object | 否 | — |  |
| `messages.Developer message.content.Array of content parts.Text content part.text` | string | 是 | — | 文本内容。 |
| `messages.Developer message.content.Array of content parts.Text content part.type` | string | 是 | — | 内容部分的类型。 |
| `messages.Developer message.role` | string | 是 | — | 开发者消息的角色。 可选值：developer |
| `messages.Developer message.name` | string | 否 | — | 参与者的可选名称。为模型提供信息以区分相同角色的参与者。 |
| `messages.System message` | object | 否 | — | 开发者提供的指令，模型应遵循这些指令，而不受用户发送的消息影响。 |
| `messages.System message.content` | string / array | 是 | — | 系统消息的内容。 |
| `messages.System message.content.Text content` | string | 否 | — | 系统消息的内容。 |
| `messages.System message.content.Array of content parts` | array | 否 | — | 一个由指定类型的内容部分组成的数组。对于系统消息，仅支持 text 类型。 |
| `messages.System message.content.Array of content parts.Text content part` | object | 否 | — |  |
| `messages.System message.content.Array of content parts.Text content part.text` | string | 是 | — | 文本内容。 |
| `messages.System message.content.Array of content parts.Text content part.type` | string | 是 | — | 内容部分的类型。 |
| `messages.System message.role` | string | 是 | — | 系统消息角色。 可选值：system |
| `messages.System message.name` | string | 否 | — | 参与者的可选名称。为模型提供信息以区分相同角色的参与者。 |
| `messages.User message` | object | 否 | — | 由终端用户发送的消息，包含提示或额外的上下文信息。 |
| `messages.User message.content` | string / array | 是 | — | 用户消息的内容。 |
| `messages.User message.content.Text content` | string | 否 | — | 文本消息内容。 |
| `messages.User message.content.Array of content parts` | array | 否 | — | 一个由指定类型的内容部分组成的数组。支持的选项因用于生成响应的模型而异。可包含文本、图像、音频或视频输入。 当前 mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `messages.User message.content.Array of content parts.Text content part` | object | 否 | — |  |
| `messages.User message.content.Array of content parts.Text content part.text` | string | 是 | — | 文本内容。 |
| `messages.User message.content.Array of content parts.Text content part.type` | string | 是 | — | 内容部分的类型。 |
| `messages.User message.content.Array of content parts.Image content part` | object | 否 | — |  |
| `messages.User message.content.Array of content parts.Image content part.image_url` | object | 是 | — |  |
| `messages.User message.content.Array of content parts.Image content part.image_url.url` | string | 是 | — | 图像的 URL 或 Base64 编码的图像数据。 |
| `messages.User message.content.Array of content parts.Image content part.type` | string | 是 | — | 内容部分的类型。 可选值：image_url |
| `messages.User message.content.Array of content parts.Audio content part` | object | 否 | — |  |
| `messages.User message.content.Array of content parts.Audio content part.input_audio` | object | 是 | — |  |
| `messages.User message.content.Array of content parts.Audio content part.input_audio.data` | string | 是 | — | 音频的 URL 或 Base64 编码的音频数据。 |
| `messages.User message.content.Array of content parts.Audio content part.type` | string | 是 | — | 内容部分的类型。 可选值：input_audio |
| `messages.User message.content.Array of content parts.Video content part` | object | 否 | — |  |
| `messages.User message.content.Array of content parts.Video content part.video_url` | object | 是 | — |  |
| `messages.User message.content.Array of content parts.Video content part.video_url.url` | string | 是 | — | 视频的 URL 或 Base64 编码的视频数据。 |
| `messages.User message.content.Array of content parts.Video content part.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `messages.User message.content.Array of content parts.Video content part.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `messages.User message.content.Array of content parts.Video content part.type` | string | 是 | — | 内容部分的类型。 可选值：video_url |
| `messages.User message.role` | string | 是 | — | 用户消息的角色。 可选值：user |
| `messages.User message.name` | string | 否 | — | 参与者的可选名称。为模型提供信息以区分相同角色的参与者。 |
| `messages.Assistant message` | object | 否 | — | 模型响应用户消息发送的消息。 |
| `messages.Assistant message.role` | string | 是 | — | 助手消息的角色。 可选值：assistant |
| `messages.Assistant message.content` | string / array | 否 | — | 助手消息的内容。除非指定了 tool_calls，否则为必需。 |
| `messages.Assistant message.content.Text content` | string | 否 | — | 助手消息的内容。 |
| `messages.Assistant message.content.Array of content parts` | array | 否 | — | 一个由指定类型的内容部分组成的数组。可以是一个或多个 text 类型。 |
| `messages.Assistant message.content.Array of content parts.Text content part` | object | 否 | — |  |
| `messages.Assistant message.content.Array of content parts.Text content part.text` | string | 是 | — | 文本内容。 |
| `messages.Assistant message.content.Array of content parts.Text content part.type` | string | 是 | — | 内容部分的类型。 |
| `messages.Assistant message.name` | string | 否 | — | 参与者的可选名称。为模型提供信息以区分相同角色的参与者。 |
| `messages.Assistant message.tool_calls` | array | 否 | — | 模型生成的工具调用，如函数调用。 |
| `messages.Assistant message.tool_calls.Function tool call` | object | 否 | — | 模型创建的对函数工具的调用。 |
| `messages.Assistant message.tool_calls.Function tool call.function` | object | 是 | — | 模型调用的函数。 |
| `messages.Assistant message.tool_calls.Function tool call.function.arguments` | string | 是 | — | 调用函数时所需的参数，由模型以 JSON 格式生成。请注意，模型生成的内容并非总是有效的 JSON，还可能虚构出函数 schema 中未定义的参数。在调用函数前，请在代码中验证这些参数。 |
| `messages.Assistant message.tool_calls.Function tool call.function.name` | string | 是 | — | 要调用的函数名称。 |
| `messages.Assistant message.tool_calls.Function tool call.id` | string | 是 | — | 工具调用的 ID。 |
| `messages.Assistant message.tool_calls.Function tool call.type` | string | 是 | — | 工具类型。目前仅支持 function。 |
| `messages.Tool message` | object | 否 | — |  |
| `messages.Tool message.content` | string / array | 是 | — | 工具消息的内容。 |
| `messages.Tool message.content.Text content` | string | 否 | — | 工具消息的内容。 |
| `messages.Tool message.content.Array of content parts` | array | 否 | — | 一个由指定类型的内容部分组成的数组。工具消息支持文本、图片、音频和视频。 当前 mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `messages.Tool message.content.Array of content parts.Text content part` | object | 否 | — |  |
| `messages.Tool message.content.Array of content parts.Text content part.text` | string | 是 | — | 文本内容。 |
| `messages.Tool message.content.Array of content parts.Text content part.type` | string | 是 | — | 内容部分的类型。 |
| `messages.Tool message.content.Array of content parts.Image content part` | object | 否 | — |  |
| `messages.Tool message.content.Array of content parts.Image content part.image_url` | object | 是 | — |  |
| `messages.Tool message.content.Array of content parts.Image content part.image_url.url` | string | 是 | — | 图像的 URL 或 Base64 编码的图像数据。 |
| `messages.Tool message.content.Array of content parts.Image content part.type` | string | 是 | — | 内容部分的类型。 可选值：image_url |
| `messages.Tool message.content.Array of content parts.Audio content part` | object | 否 | — |  |
| `messages.Tool message.content.Array of content parts.Audio content part.input_audio` | object | 是 | — |  |
| `messages.Tool message.content.Array of content parts.Audio content part.input_audio.data` | string | 是 | — | 音频的 URL 或 Base64 编码的音频数据。 |
| `messages.Tool message.content.Array of content parts.Audio content part.type` | string | 是 | — | 内容部分的类型。 可选值：input_audio |
| `messages.Tool message.content.Array of content parts.Video content part` | object | 否 | — |  |
| `messages.Tool message.content.Array of content parts.Video content part.video_url` | object | 是 | — |  |
| `messages.Tool message.content.Array of content parts.Video content part.video_url.url` | string | 是 | — | 视频的 URL 或 Base64 编码的视频数据。 |
| `messages.Tool message.content.Array of content parts.Video content part.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `messages.Tool message.content.Array of content parts.Video content part.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `messages.Tool message.content.Array of content parts.Video content part.type` | string | 是 | — | 内容部分的类型。 可选值：video_url |
| `messages.Tool message.role` | string | 是 | — | 消息作者的角色。 可选值：tool |
| `messages.Tool message.tool_call_id` | string | 是 | — | 此消息响应的工具调用。 |
| `model` | string | 是 | — | 用于生成响应的模型 ID。 可选值：mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed |
| `frequency_penalty` | number / null | 否 | 0 | 取值范围在 -2.0 到 2.0 之间的数值。如果该值为正，那么新 token 会根据其在已有文本中的出现频率受到相应的惩罚，降低模型重复相同内容的可能性。 所需范围：[-2.0, 2.0] |
| `max_completion_tokens` | integer / null | 否 | — | 对话补全中可以生成的 token 数的上限，包括可见的输出 token 数和推理 token 数。 mimo-v2.6-flash 的默认值 131072mimo-v2.6-pro 的默认值 131072mimo-v2.6-pro-ultraspeed 的默认值 131072所需范围：[1, 131072] |
| `presence_penalty` | number / null | 否 | 0 | 取值范围在 -2.0 到 2.0 之间的数值。如果该值为正，那么新 token 会根据其是否已在已有文本中出现受到相应的惩罚，从而增加模型谈论新主题的可能性。 所需范围：[-2.0, 2.0] |
| `response_format` | object | 否 | — | 一个指定模型必须输出的格式的对象。 |
| `response_format.Text` | object | 否 | — | 默认响应格式。用于生成文本响应。 |
| `response_format.Text.type` | string | 是 | — | 所定义的响应格式类型。仅为 text。 |
| `response_format.JSON object` | object | 否 | — | JSON 对象响应格式。请注意，若系统消息或用户消息中未指示模型生成 JSON，模型将不会输出 JSON 格式内容。 |
| `response_format.JSON object.type` | string | 是 | — | 所定义的响应格式类型。仅为 json_object。 |
| `stop` | string / array / null | 否 | null | 最多 4 个序列，当 API 生成到这些序列时会停止继续生成 token。返回的文本中不会包含这些停止序列。 |
| `stream` | boolean / null | 否 | false | 如果设置为 true，模型的响应数据会在生成过程中通过SSE（server-sent events）的形式流式传输到客户端。 |
| `thinking` | object | 否 | — | 这个参数用于控制模型是否启用思维链。 注意：在思考模式下的多轮工具调用过程中，模型会在返回 tool_calls 字段的同时返回 reasoning_content 字段。若要继续对话，建议在后续每次请求的 messages 数组中保留所有历史 reasoning_content，以获得最佳表现。在思考模式下， mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 temperature 和 top_p 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 1.0 和 0.95。 |
| `thinking.type` | string | 是 | — | 是否启用思维链 mimo-v2.6-flash, mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 默认值为 enabled可选值：enabled，disabled |
| `temperature` | number | 否 | — | 要使用的采样温度，介于 0 和 1.5 之间。较高的值（如 0.8）会使输出更加随机，而较低的值（如 0.2）会使其更加集中和确定性。我们通常建议更改此值或 top_p，但不要同时更改。 在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 temperature 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 1.0。mimo-v2.6-flash, mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 默认值为 1.0所需范围：[0, 1.5] |
| `tool_choice` | string | 否 | — | 控制模型如何选择工具。 注意：当 tool_choice 传入非 auto 值时，后端会默认移除该字段，模型响应行为仍等同于 auto 模式（该逻辑保留调整的可能性）。可选值：auto |
| `tools` | array | 否 | — | 模型可能调用的工具列表。目前仅支持函数作为工具。 注意：在思考模式下的多轮工具调用过程中，模型会在返回 tool_calls 字段的同时返回 reasoning_content 字段。若要继续对话，建议在后续每次请求的 messages 数组中保留所有历史 reasoning_content，以获得最佳表现。 |
| `tools.Function tool` | object | 否 | — | 可用于生成响应的函数工具。 |
| `tools.Function tool.function` | object | 是 | — |  |
| `tools.Function tool.function.name` | string | 是 | — | 工具函数的名称。必须由 a-z、A-Z、0-9 组成，或包含下划线（_）和连字符（-），最大长度为64。 所需字符串长度：1 - 64 |
| `tools.Function tool.function.description` | string | 否 | — | 函数功能的描述，供模型判断何时以及如何调用该函数。 |
| `tools.Function tool.function.parameters` | object | 否 | — | 函数接受的参数，以 JSON 模式对象的形式描述。 若省略 parameters，则表示该函数的参数列表为空。 |
| `tools.Function tool.function.strict` | boolean | 否 | false | 生成函数调用时是否启用严格的模式遵循。若设为 true，模型将严格遵循 parameters 字段中定义的确切模式。当 strict 为 true 时，仅支持 JSON 模式的一个子集。 |
| `tools.Function tool.type` | string | 是 | — | 工具类型。目前仅支持 function。 |
| `tools.Web search tool` | object | 否 | — | 可用于生成响应的联网搜索工具。详情请参考 联网搜索。 注意：使用前需要开通 联网服务插件。 |
| `tools.Web search tool.user_location` | object | 否 | — | 用户地理位置，用于优化模型输出结果 |
| `tools.Web search tool.user_location.type` | string | 是 | — | approximate |
| `tools.Web search tool.user_location.country` | string | 否 | — | 国家 |
| `tools.Web search tool.user_location.region` | string | 否 | — | 省份 |
| `tools.Web search tool.user_location.city` | string | 否 | — | 城市 |
| `tools.Web search tool.user_location.district` | string | 否 | — | 区县 |
| `tools.Web search tool.user_location.longitude` | long | 否 | — | 经度 |
| `tools.Web search tool.user_location.latitude` | long | 否 | — | 维度 |
| `tools.Web search tool.type` | string | 是 | — | 工具类型。目前仅支持 web_search。 |
| `tools.Web search tool.force_search` | boolean | 否 | false | 是否启用强制搜索。true 强制搜索，false 由模型判断是否需要搜索。 |
| `tools.Web search tool.max_keyword` | integer | 否 | 5 | 限制单轮搜索中可使用的最大关键词数量。 所需范围：[1, 50] |
| `tools.Web search tool.limit` | integer | 否 | 5 | 限制单次搜索操作返回的最大结果条数。 所需范围：[1, 50] |
| `top_p` | number | 否 | 0.95 | 核采样的概率阈值，用于控制模型生成文本的多样性。top_p 值越高，生成的文本多样性越强；top_p 值越低，生成的文本确定性越高。 由于 temperature 和 top_p 均用于控制生成文本的多样性，建议仅设置其中一个参数。 在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 top_p 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 0.95。所需范围：[0.01, 1.0] |

非流返回

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `choices` | array | 否 | — | 包含生成的回复选项列表。 |
| `choices.finish_reason` | string | 否 | — | 模型停止生成 token 的原因。如果模型到达自然停止点或提供的停止序列，则为 stop；如果达到请求中指定的最大 token 数，则为 length；如果模型调用了工具，则为 tool_calls。如果内容因触发过滤策略而被拦截，则为 content_filter；如果模型检测到了复读，则为 repetition_truncation。 |
| `choices.index` | integer | 否 | — | 选项列表中对应选项的索引。 |
| `choices.message` | object | 否 | — | 模型生成的对话补全消息。 |
| `choices.message.content` | string | 否 | — | 消息的内容。 |
| `choices.message.reasoning_content` | string | 否 | — | 助手消息中最终答案之前的推理内容。 |
| `choices.message.role` | string | 否 | — | 消息作者的角色。 |
| `choices.message.tool_calls` | array | 否 | — | 函数调用启动后，模型会返回待调用的工具以及该调用所需的参数。此参数可包含一个或多个工具响应对象。 |
| `choices.message.tool_calls.Function tool call` | object | 否 | — | 模型创建的对函数工具的调用。 |
| `choices.message.tool_calls.Function tool call.function` | object | 否 | — | 模型所调用的函数。 |
| `choices.message.tool_calls.Function tool call.function.arguments` | string | 否 | — | 模型生成的用于调用函数的参数，格式为 JSON。请注意，模型生成的内容并非并非总能保证是有效的 JSON，且可能会虚构出函数模式中未定义的参数。在调用函数之前，请在代码中对这些参数进行验证。 |
| `choices.message.tool_calls.Function tool call.function.name` | string | 否 | — | 要调用的函数的名称。 |
| `choices.message.tool_calls.Function tool call.id` | string | 否 | — | 工具调用的 ID。 |
| `choices.message.tool_calls.Function tool call.type` | string | 否 | — | 工具的类型。目前仅支持 function。 |
| `choices.message.annotations` | array | 否 | — | 联网搜索后，模型会返回全部引用网址的注释。 |
| `choices.message.annotations.web_search tool call` | object | 否 | — | 模型创建的对联网搜索的调用。 |
| `choices.message.annotations.web_search tool call.logo_url` | string | 否 | — | logo网址。 |
| `choices.message.annotations.web_search tool call.publish_time` | string | 否 | — | 发布时间。 |
| `choices.message.annotations.web_search tool call.site_name` | string | 否 | — | 网站名称。 |
| `choices.message.annotations.web_search tool call.summary` | string | 否 | — | 总结。 |
| `choices.message.annotations.web_search tool call.title` | string | 否 | — | 标题。 |
| `choices.message.annotations.web_search tool call.type` | string | 否 | — | 类型。 |
| `choices.message.annotations.web_search tool call.url` | string | 否 | — | 网址。 |
| `choices.message.error_message` | string | 否 | — | 联网搜索的错误信息。 |
| `created` | integer | 否 | — | 对话补全对象创建时的 Unix 时间戳（以秒为单位）。 |
| `id` | string | 否 | — | 响应的唯一标识符。 |
| `model` | string | 否 | — | 用于生成结果的模型。 |
| `object` | string | 否 | — | 对象类型，仅为 chat.completion。 |
| `usage` | object / null | 否 | — | 该对话补全请求的用量信息。 |
| `usage.completion_tokens` | integer | 否 | — | 模型输出内容花费的 token。 |
| `usage.prompt_tokens` | integer | 否 | — | 提示词使用的 token 数量。 |
| `usage.total_tokens` | integer | 否 | — | 请求中使用的 token 总数（提示词 + 补全结果）。 |
| `usage.completion_tokens_details` | object | 否 | — | 补全中使用的 token 数量明细。 |
| `usage.completion_tokens_details.reasoning_tokens` | integer | 否 | — | 模型为推理生成的 token 数量。 |
| `usage.prompt_tokens_details` | object | 否 | — | 提示中使用的 token 数量明细。 |
| `usage.prompt_tokens_details.cached_tokens` | integer | 否 | — | 命中缓存的 token 数量。 |
| `usage.prompt_tokens_details.audio_tokens` | integer | 否 | — | 提示中存在的音频输入 token 数量。 |
| `usage.prompt_tokens_details.image_tokens` | integer | 否 | — | 提示中存在的图像输入 token 数量。 |
| `usage.prompt_tokens_details.video_tokens` | integer | 否 | — | 提示中存在的视频输入 token 数量。 |
| `usage.web_search_usage` | object | 否 | — | 联网搜索 api 的调用量明细。 |
| `usage.web_search_usage.tool_usage` | integer | 否 | — | 联网搜索 api 的调用次数。 |
| `usage.web_search_usage.page_usage` | integer | 否 | — | 联网搜索 api 返回的网页数。 |

SSE返回

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `choices` | array | 否 | — | 包含生成的回复选项列表。 |
| `choices.delta` | object | 否 | — | 流式模型响应生成的对话补全增量。 |
| `choices.delta.content` | string | 否 | — | 数据块消息的内容。 |
| `choices.delta.reasoning_content` | string | 否 | — | 助手消息中最终答案之前的推理内容。 |
| `choices.delta.role` | string | 否 | — | 消息作者的角色。 |
| `choices.delta.tool_calls` | array | 否 | — | 函数调用启动后，模型会返回待调用的工具以及该调用所需的参数。此参数可包含一个或多个工具响应对象。 |
| `choices.delta.tool_calls.index` | integer | 否 | — | 在 tool_calls 列表中被调用工具的索引，从 0 开始。 |
| `choices.delta.tool_calls.function` | object | 否 | — | 调用的函数。 |
| `choices.delta.tool_calls.function.arguments` | string | 否 | — | 模型生成的用于调用函数的参数，格式为 JSON。请注意，模型生成的内容并非并非总能保证是有效的 JSON，且可能会虚构出函数模式中未定义的参数。在调用函数之前，请在代码中对这些参数进行验证。 |
| `choices.delta.tool_calls.function.name` | string | 否 | — | 要调用的函数的名称。 |
| `choices.delta.tool_calls.id` | string | 否 | — | 工具调用的 ID。 |
| `choices.delta.tool_calls.type` | string | 否 | — | 工具的类型。目前仅支持 function。 |
| `choices.delta.annotations` | array | 否 | — | 联网搜索后，模型会返回全部引用网址的注释。 |
| `choices.delta.annotations.web_search tool call` | object | 否 | — | 模型创建的对联网搜索的调用。 |
| `choices.delta.annotations.web_search tool call.logo_url` | string | 否 | — | logo网址。 |
| `choices.delta.annotations.web_search tool call.publish_time` | string | 否 | — | 发布时间。 |
| `choices.delta.annotations.web_search tool call.site_name` | string | 否 | — | 网站名称。 |
| `choices.delta.annotations.web_search tool call.summary` | string | 否 | — | 总结。 |
| `choices.delta.annotations.web_search tool call.title` | string | 否 | — | 标题。 |
| `choices.delta.annotations.web_search tool call.type` | string | 否 | — | 类型。 |
| `choices.delta.annotations.web_search tool call.url` | string | 否 | — | 网址。 |
| `choices.delta.error_message` | string | 否 | — | 联网搜索链路的错误信息。 |
| `choices.finish_reason` | string / null | 否 | — | 模型停止生成 token 的原因。如果模型到达自然停止点或提供的停止序列，则为 stop；如果达到请求中指定的最大 token 数，则为 length；如果模型调用了工具，则为 tool_calls。如果内容因触发过滤策略而被拦截，则为 content_filter；如果模型检测到了复读，则为 repetition_truncation。 |
| `choices.index` | integer | 否 | — | 选项列表中对应选项的索引。 |
| `created` | integer | 否 | — | 对话补全对象创建时的 Unix 时间戳（以秒为单位）。每个数据块均使用相同的时间戳。 |
| `id` | string | 否 | — | 对话补全对象的唯一标识符。每个数据块均使用相同的 ID。 |
| `model` | string | 否 | — | 用于生成结果的模型。 |
| `object` | string | 否 | — | 对象类型，仅为 chat.completion.chunk。 |
| `usage` | object / null | 否 | — | 该对话补全请求的用量信息。 |
| `usage.completion_tokens` | integer | 否 | — | 模型输出内容花费的 token。 |
| `usage.prompt_tokens` | integer | 否 | — | 提示词使用的 token 数量。 |
| `usage.total_tokens` | integer | 否 | — | 请求中使用的 token 总数（提示词 + 补全结果）。 |
| `usage.completion_tokens_details` | object | 否 | — | 补全中使用的 token 数量明细。 |
| `usage.completion_tokens_details.reasoning_tokens` | integer | 否 | — | 模型为推理生成的 token 数量。 |
| `usage.prompt_tokens_details` | object | 否 | — | 提示中使用的 token 数量明细。 |
| `usage.prompt_tokens_details.cached_tokens` | integer | 否 | — | 命中缓存的 token 数量。 |
| `usage.prompt_tokens_details.audio_tokens` | integer | 否 | — | 提示中存在的音频输入 token 数量。 |
| `usage.prompt_tokens_details.image_tokens` | integer | 否 | — | 提示中存在的图像输入 token 数量。 |
| `usage.prompt_tokens_details.video_tokens` | integer | 否 | — | 提示中存在的视频输入 token 数量。 |
| `usage.web_search_usage` | object | 否 | — | 联网搜索 api 的调用量明细。 |
| `usage.web_search_usage.tool_usage` | integer | 否 | — | 联网搜索 api 的调用次数。 |
| `usage.web_search_usage.page_usage` | integer | 否 | — | 联网搜索 api 返回的网页数。 |

### responses


请求

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `input` | string / array | 是 | — | 模型接收的文本、图像、音频、视频输入，用于生成响应。 |
| `input.TextInput` | string | 否 | — | 模型的文本输入，等同于用户角色的文本输入。 |
| `input.InputItemList` | array | 否 | — | 模型的一个或多个输入项列表，可包含多种内容类型。 |
| `input.InputItemList.EasyInputMessage` | object | 否 | — | 发送给模型的消息输入，通过角色标识指令优先级层级。开发者角色或系统角色的指令，优先级高于用户角色的指令。 |
| `input.InputItemList.EasyInputMessage.content` | string / array | 是 | — | 模型接收的文本、图像、音频和视频输入，用于生成响应。 |
| `input.InputItemList.EasyInputMessage.content.TextInput` | string | 否 | — | 模型的文本输入。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList` | array | 否 | — | 模型的一个或多个输入项列表，可包含多种内容类型。 目前，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputText` | object | 否 | — | 模型的文本输入。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputText.text` | string | 是 | — | 向模型输入的文本内容。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputText.type` | string | 是 | — | 输入项的类型。 可选值：input_text |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputImage` | object | 否 | — | 模型的图像输入。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputImage.image_url` | string | 是 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputImage.type` | string | 是 | — | 输入项的类型。 可选值：input_image |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputAudio` | object | 否 | — | 模型的音频输入。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputAudio.audio_url` | string | 是 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputAudio.type` | string | 是 | — | 输入项的类型。 可选值：input_audio |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputVideo` | object | 否 | — | 模型的视频输入。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputVideo.video_url` | string | 是 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputVideo.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputVideo.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `input.InputItemList.EasyInputMessage.content.ResponseInputMessageContentList.ResponseInputVideo.type` | string | 是 | — | 输入项的类型。 可选值：input_video |
| `input.InputItemList.EasyInputMessage.role` | string | 是 | — | 消息输入的角色。 可选值：user，assistant，system，developer |
| `input.InputItemList.EasyInputMessage.type` | string | 否 | — | 消息输入的类型。 可选值：message |
| `input.InputItemList.Message` | object | 否 | — | 带有角色标识指令优先级层级的模型消息输入。 |
| `input.InputItemList.Message.content` | array | 是 | — | 模型的一个或多个输入项列表，可包含多种内容类型。 目前，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `input.InputItemList.Message.content.ResponseInputText` | object | 否 | — | 模型的文本输入。 |
| `input.InputItemList.Message.content.ResponseInputText.text` | string | 是 | — | 向模型输入的文本内容。 |
| `input.InputItemList.Message.content.ResponseInputText.type` | string | 是 | — | 输入项的类型。 可选值：input_text |
| `input.InputItemList.Message.content.ResponseInputImage` | object | 否 | — | 模型的图像输入。 |
| `input.InputItemList.Message.content.ResponseInputImage.image_url` | string | 是 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `input.InputItemList.Message.content.ResponseInputImage.type` | string | 是 | — | 输入项的类型。 可选值：input_image |
| `input.InputItemList.Message.content.ResponseInputAudio` | object | 否 | — | 模型的音频输入。 |
| `input.InputItemList.Message.content.ResponseInputAudio.audio_url` | string | 是 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `input.InputItemList.Message.content.ResponseInputAudio.type` | string | 是 | — | 输入项的类型。 可选值：input_audio |
| `input.InputItemList.Message.content.ResponseInputVideo` | object | 否 | — | 模型的视频输入。 |
| `input.InputItemList.Message.content.ResponseInputVideo.video_url` | string | 是 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `input.InputItemList.Message.content.ResponseInputVideo.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `input.InputItemList.Message.content.ResponseInputVideo.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `input.InputItemList.Message.content.ResponseInputVideo.type` | string | 是 | — | 输入项的类型。 可选值：input_video |
| `input.InputItemList.Message.role` | string | 是 | — | 消息输入的角色。 可选值：user，system，developer |
| `input.InputItemList.Message.status` | string | 否 | — | 项目状态，通过 API 返回数据时填充。 可选值：in_progress，completed |
| `input.InputItemList.Message.type` | string | 否 | — | 消息输入的类型。 可选值：message |
| `input.InputItemList.ResponseOutputMessage` | object | 否 | — | 模型返回的输出消息。 |
| `input.InputItemList.ResponseOutputMessage.id` | string | 是 | — | 输出消息的唯一标识 ID。 |
| `input.InputItemList.ResponseOutputMessage.content` | array | 是 | — | 输出消息的内容。 |
| `input.InputItemList.ResponseOutputMessage.content.ResponseOutputText` | object | 否 | — | 模型输出的文本内容。 |
| `input.InputItemList.ResponseOutputMessage.content.ResponseOutputText.text` | string | 是 | — | 模型输出的文本。 |
| `input.InputItemList.ResponseOutputMessage.content.ResponseOutputText.type` | string | 是 | — | 输出文本类型。 可选值：output_text |
| `input.InputItemList.ResponseOutputMessage.role` | string | 是 | — | 输出消息的角色。 可选值：assistant |
| `input.InputItemList.ResponseOutputMessage.status` | string | 是 | — | 消息状态，通过 API 返回输入项时填充。 可选值：in_progress，completed |
| `input.InputItemList.ResponseOutputMessage.type` | string | 是 | — | 输出消息类型。 可选值：message |
| `input.InputItemList.FunctionCall` | object | 否 | — | 用于执行函数的工具调用。 |
| `input.InputItemList.FunctionCall.arguments` | string | 是 | — | 传递给函数的参数（JSON 字符串格式）。 |
| `input.InputItemList.FunctionCall.call_id` | string | 是 | — | 模型生成的函数工具调用唯一标识。 |
| `input.InputItemList.FunctionCall.name` | string | 是 | — | 要执行的函数名称。 |
| `input.InputItemList.FunctionCall.type` | string | 是 | — | 函数工具调用类型。 可选值：function_call |
| `input.InputItemList.FunctionCall.id` | string | 否 | — | 函数工具调用的唯一标识。 |
| `input.InputItemList.FunctionCall.namespace` | string | 否 | — | 要执行的函数所属命名空间。 |
| `input.InputItemList.FunctionCall.status` | string | 否 | — | 条目状态，通过 API 返回数据时填充。 可选值：in_progress，completed |
| `input.InputItemList.FunctionCallOutput` | object | 否 | — | 函数工具调用的返回结果。 |
| `input.InputItemList.FunctionCallOutput.call_id` | string | 是 | — | 模型生成的函数工具调用唯一标识。 |
| `input.InputItemList.FunctionCallOutput.output` | string / array | 是 | — | 函数工具调用返回的文本、图片、音频或视频内容。 |
| `input.InputItemList.FunctionCallOutput.output.StringOutput` | string | 否 | — | 函数工具调用输出的 JSON 字符串。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList` | array | 否 | — | 用于函数工具调用的一系列内容输出。 目前，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputTextContent` | object | 否 | — | 模型的文本输入。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputTextContent.text` | string | 是 | — | 向模型输入的文本内容。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputTextContent.type` | string | 是 | — | 输入项的类型。 可选值：input_text |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputImageContent` | object | 否 | — | 模型的图像输入。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputImageContent.image_url` | string | 是 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputImageContent.type` | string | 是 | — | 输入项的类型。 可选值：input_image |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputAudioContent` | object | 否 | — | 模型的音频输入。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputAudioContent.audio_url` | string | 是 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputAudioContent.type` | string | 是 | — | 输入项的类型。 可选值：input_audio |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputVideoContent` | object | 否 | — | 模型的视频输入。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputVideoContent.video_url` | string | 是 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputVideoContent.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputVideoContent.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `input.InputItemList.FunctionCallOutput.output.OutputContentList.ResponseInputVideoContent.type` | string | 是 | — | 输入项的类型。 可选值：input_video |
| `input.InputItemList.FunctionCallOutput.id` | string | 否 | — | 函数工具调用输出的唯一标识，API 返回该字段时填充。 |
| `input.InputItemList.FunctionCallOutput.status` | string | 否 | — | 条目状态，API 返回该字段时填充。 可选值：in_progress，completed |
| `input.InputItemList.FunctionCallOutput.type` | string | 是 | — | 函数工具调用输出的类型。 可选值：function_call_output |
| `input.InputItemList.AgentMessage[Multi-Agent]` | object | 否 | — | 智能体间路由消息。 |
| `input.InputItemList.AgentMessage[Multi-Agent].author` | string | 是 | — | 发送方智能体标识。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content` | array | 是 | — | 智能体之间传输的明文、图像、音频、视频或加密内容。 目前，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputTextContent` | object | 否 | — | 模型的文本输入。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputTextContent.text` | string | 是 | — | 向模型输入的文本内容。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputTextContent.type` | string | 是 | — | 输入项的类型。 可选值：input_text |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputImageContent` | object | 否 | — | 模型的图像输入。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputImageContent.image_url` | string | 是 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputImageContent.type` | string | 是 | — | 输入项的类型。 可选值：input_image |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputAudioContent` | object | 否 | — | 模型的音频输入。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputAudioContent.audio_url` | string | 是 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputAudioContent.type` | string | 是 | — | 输入项的类型。 可选值：input_audio |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputVideoContent` | object | 否 | — | 模型的视频输入。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputVideoContent.video_url` | string | 是 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputVideoContent.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputVideoContent.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `input.InputItemList.AgentMessage[Multi-Agent].content.ResponseInputVideoContent.type` | string | 是 | — | 输入项的类型。 可选值：input_video |
| `input.InputItemList.AgentMessage[Multi-Agent].content.EncryptedContent` | object | 否 | — | 不透明加密内容，由 Responses API 在可信模型执行环境内解密。对于 MiMo，该内容为明文，不执行解密操作。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.EncryptedContent.encrypted_content` | string | 是 | — | 不透明的加密内容。 |
| `input.InputItemList.AgentMessage[Multi-Agent].content.EncryptedContent.type` | string | 是 | — | 输入项的类型。 可选值：encrypted_content |
| `input.InputItemList.AgentMessage[Multi-Agent].recipient` | string | 是 | — | 接收方智能体标识。 |
| `input.InputItemList.AgentMessage[Multi-Agent].type` | string | 是 | — | 项目类型。 可选值：agent_message |
| `input.InputItemList.AgentMessage[Multi-Agent].id` | string / null | 否 | — | 本条智能体消息项的唯一标识。 |
| `input.InputItemList.AgentMessage[Multi-Agent].agent` | object / null | 否 | — | 生成本条消息项的智能体。 |
| `input.InputItemList.AgentMessage[Multi-Agent].agent.agent_name` | string | 是 | — | 生成本条目智能体的标准规范名称。 |
| `input.InputItemList.AdditionalTools` | object | 否 | — |  |
| `input.InputItemList.AdditionalTools.role` | string | 是 | — | 提供附加工具的角色。 可选值：developer |
| `input.InputItemList.AdditionalTools.tools` | array | 是 | — | 本条消息项可使用的附加工具列表。 |
| `input.InputItemList.AdditionalTools.tools.Function` | object | 否 | — | 在你自己的代码中定义一个模型可以选择调用的函数。 |
| `input.InputItemList.AdditionalTools.tools.Function.name` | string | 是 | — | 工具函数的名称。必须由 a-z、A-Z、0-9 组成，或包含下划线（_）和连字符（-），最大长度为64。 所需字符串长度：1 - 64 |
| `input.InputItemList.AdditionalTools.tools.Function.parameters` | object | 是 | — | 描述函数参数的 JSON 模式对象。 |
| `input.InputItemList.AdditionalTools.tools.Function.strict` | boolean | 是 | false | 生成函数调用时是否启用严格遵循参数模式校验。 |
| `input.InputItemList.AdditionalTools.tools.Function.description` | string | 否 | — | 函数描述，供模型判断是否调用该函数。 |
| `input.InputItemList.AdditionalTools.tools.Function.type` | string | 是 | — | 工具类型。 可选值：function |
| `input.InputItemList.AdditionalTools.tools.Custom` | object | 否 | — | 采用指定格式处理输入的自定义工具。 |
| `input.InputItemList.AdditionalTools.tools.Custom.name` | string | 是 | — | 自定义工具名称，用于在工具调用中标识该工具。 |
| `input.InputItemList.AdditionalTools.tools.Custom.type` | string | 是 | — | 自定义工具类型。 可选值：custom |
| `input.InputItemList.AdditionalTools.tools.Custom.description` | string | 否 | — | 自定义工具的可选描述，用于补充上下文信息。 |
| `input.InputItemList.AdditionalTools.tools.Custom.format` | object | 否 | — | 自定义工具的输入格式，默认为无约束自由文本。 |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat` | object | 否 | — |  |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat.Text` | object | 否 | — | 无约束自由文本。 |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat.Text.type` | string | 是 | — | 无约束文本格式。 可选值：text |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat.Grammar` | object | 否 | — | 用户自定义语法。 |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat.Grammar.definition` | string | 是 | — | 语法规则定义文本。 |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat.Grammar.syntax` | string | 是 | — | 语法定义所采用的语法体系。 可选值：lark，regex |
| `input.InputItemList.AdditionalTools.tools.Custom.format.CustomToolInputFormat.Grammar.type` | string | 是 | — | 语法约束格式。 可选值：grammar |
| `input.InputItemList.AdditionalTools.tools.Namespace` | object | 否 | — | 将功能工具归在一个共享的命名空间下。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.description` | string | 是 | — | 展示给模型的命名空间描述。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.name` | string | 是 | — | 工具调用时使用的命名空间名称。 最小长度：1 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools` | array | 是 | — | 该命名空间内可用的函数工具。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Function` | object | 否 | — |  |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Function.name` | string | 是 | — | 所需字符串长度：1 - 64 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Function.type` | string | 是 | — | 可选值：function |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Function.description` | string / null | 否 | — |  |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Function.parameters` | object | 否 | — |  |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Function.strict` | boolean | 否 | — |  |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom` | object | 否 | — | 采用指定格式处理输入的自定义工具。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.name` | string | 是 | — | 自定义工具名称，用于在工具调用中标识该工具。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.type` | string | 是 | — | 自定义工具类型。 可选值：custom |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.description` | string | 否 | — | 自定义工具的可选描述，用于补充上下文信息。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format` | object | 否 | — | 自定义工具的输入格式，默认为无约束自由文本。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat` | object | 否 | — |  |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat.Text` | object | 否 | — | 无约束自由文本。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat.Text.type` | string | 是 | — | 无约束文本格式。 可选值：text |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar` | object | 否 | — | 用户自定义语法。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar.definition` | string | 是 | — | 语法规则定义文本。 |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar.syntax` | string | 是 | — | 语法定义所采用的语法体系。 可选值：lark，regex |
| `input.InputItemList.AdditionalTools.tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar.type` | string | 是 | — | 语法约束格式。 可选值：grammar |
| `input.InputItemList.AdditionalTools.tools.Namespace.type` | string | 是 | — | 工具类型。 可选值：namespace |
| `input.InputItemList.AdditionalTools.type` | string | 是 | — | 项目类型。 可选值：additional_tools |
| `input.InputItemList.AdditionalTools.id` | string / null | 否 | — | 本条附加工具项的唯一标识。 |
| `input.InputItemList.Reasoning` | object | 否 | — | 推理模型生成响应时的思维过程描述。 |
| `input.InputItemList.Reasoning.id` | string | 是 | — | 推理内容的唯一标识。 |
| `input.InputItemList.Reasoning.content` | array | 否 | — | 推理文本内容。 |
| `input.InputItemList.Reasoning.content.text` | string | 是 | — | 模型输出的推理文本。 |
| `input.InputItemList.Reasoning.content.type` | string | 是 | — | 对象类型。 可选值：reasoning_text |
| `input.InputItemList.Reasoning.type` | string | 是 | — | 对象类型。 可选值：reasoning |
| `input.InputItemList.Reasoning.status` | string | 否 | — | 条目状态，API 返回数据时填充。 可选值：in_progress，completed |
| `input.InputItemList.CustomToolCallOutput` | object | 否 | — | 自定义工具调用的代码执行输出，返回给模型。 |
| `input.InputItemList.CustomToolCallOutput.call_id` | string | 是 | — | 调用 ID，用于将该自定义工具调用输出与对应的工具调用请求关联匹配。 |
| `input.InputItemList.CustomToolCallOutput.output` | string / array | 是 | — | 业务代码生成的自定义工具调用输出，可以是字符串或输出内容列表。 |
| `input.InputItemList.CustomToolCallOutput.output.StringOutput` | string | 否 | — | 自定义工具调用的字符串形式输出。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList` | array | 否 | — | 函数工具调用的内容输出数组。 目前，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputText` | object | 否 | — | 模型的文本输入。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputText.text` | string | 是 | — | 向模型输入的文本内容。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputText.type` | string | 是 | — | 输入项的类型。 可选值：input_text |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputImage` | object | 否 | — | 模型的图像输入。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputImage.image_url` | string | 是 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputImage.type` | string | 是 | — | 输入项的类型。 可选值：input_image |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputAudio` | object | 否 | — | 模型的音频输入。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputAudio.audio_url` | string | 是 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputAudio.type` | string | 是 | — | 输入项的类型。 可选值：input_audio |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo` | object | 否 | — | 模型的视频输入。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.video_url` | string | 是 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `input.InputItemList.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.type` | string | 是 | — | 输入项的类型。 可选值：input_video |
| `input.InputItemList.CustomToolCallOutput.type` | string | 是 | — | 自定义工具调用输出的类型。 可选值：custom_tool_call_output |
| `input.InputItemList.CustomToolCallOutput.id` | string | 否 | — | 自定义工具调用输出的唯一标识。 |
| `input.InputItemList.CustomToolCall` | object | 否 | — | 模型发起的自定义工具调用。 |
| `input.InputItemList.CustomToolCall.call_id` | string | 是 | — | 标识 ID，用于将本次自定义工具调用与对应的工具调用输出进行关联。 |
| `input.InputItemList.CustomToolCall.input` | string | 是 | — | 模型生成的自定义工具调用入参。 |
| `input.InputItemList.CustomToolCall.name` | string | 是 | — | 待调用的自定义工具名称。 |
| `input.InputItemList.CustomToolCall.type` | string | 是 | — | 自定义工具调用类型。 可选值：custom_tool_call |
| `input.InputItemList.CustomToolCall.id` | string | 否 | — | 本次自定义工具调用的唯一标识。 |
| `input.InputItemList.CustomToolCall.namespace` | string | 否 | — | 待调用自定义工具的命名空间。 |
| `instructions` | string | 否 | — | 注入模型上下文的系统（或开发者）指令。 |
| `max_output_tokens` | integer | 否 | — | 响应可生成的 token 数的上限，包含可见输出 token 数和推理 token 数。 mimo-v2.6-flash 的默认值 131072mimo-v2.6-pro 的默认值 131072mimo-v2.6-pro-ultraspeed 的默认值 131072所需范围：[1, 131072] |
| `model` | string | 是 | — | 用于生成响应的模型 ID。 可选值：mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed |
| `stream` | boolean | 否 | false | 设为 true 时，模型响应将通过服务端推送事件（SSE）流式实时返回给客户端。 |
| `reasoning` | object | 否 | — | 推理模型相关配置项。 注意：在思考模式下的多轮工具调用过程中，模型会在返回工具调用字段的同时返回思考内容。若要继续对话，建议在后续每次请求的 input 数组中保留所有历史思考内容，以获得最佳表现。在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 temperature 和 top_p 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 1.0 和 0.95。 |
| `reasoning.effort` | string | 是 | — | 控制推理模型的思考投入强度。降低推理投入可加快响应速度、减少推理环节消耗的 token。 当前暂不支持自定义调节推理投入档位：参数设为 none 时关闭推理，其余合法取值均开启推理。minimal 被映射为 low。xhigh、max 和 ultra 被映射为 high。mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 默认值为 enabled可选值：none，minimal，low，medium，high，xhigh，max，ultra |
| `temperature` | number | 否 | — | 采样温度，介于 0 和 1.5 之间。较高的值（如 0.8）会让输出更随机；较低的值（如 0.2）会让输出更集中、确定性更强。通常建议仅调整该参数或 top_p 其中一项，不要同时修改。 在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 temperature 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 1.0。mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 默认值为 1.0所需范围：[0, 1.5] |
| `text` | object | 否 | — | 模型文本响应的配置项，支持纯文本或结构化 JSON 数据输出。 |
| `text.format` | object | 否 | — | 用于指定模型必须输出的格式对象。默认格式为 {&quot;type&quot;: &quot;text&quot;}，无额外配置项。 |
| `text.format.ResponseFormatText` | object | 否 | — | 默认响应格式，用于生成文本类回复。 |
| `text.format.ResponseFormatText.type` | string | 是 | — | 定义的响应格式类型。 可选值：text |
| `text.format.ResponseFormatJSONObject` | object | 否 | — | JSON 对象响应格式。 注意：若未通过系统指令或用户指令要求输出 JSON，模型不会主动生成 JSON。 |
| `text.format.ResponseFormatJSONObject.type` | string | 是 | — | 定义的响应格式类型。 可选值：json_object |
| `tool_choice` | string | 否 | — | 控制模型调用工具的方式。 注意：当 tool_choice 传入非 auto 值时，后端会默认移除该字段，模型响应行为仍等同于 auto 模式（该逻辑保留调整的可能性）。可选值：auto |
| `tools` | array | 否 | — | 模型生成响应时可调用的工具数组。可通过 tool_choice 参数指定使用的工具。 注意：在思考模式下的多轮工具调用过程中，模型会在返回工具调用字段的同时返回思考内容。若要继续对话，建议在后续每次请求的 input 数组中保留所有历史思考内容，以获得最佳表现。 |
| `tools.Function` | object | 否 | — | 在你自己的代码中定义一个模型可以选择调用的函数。 |
| `tools.Function.name` | string | 是 | — | 工具函数的名称。必须由 a-z、A-Z、0-9 组成，或包含下划线（_）和连字符（-），最大长度为64。 所需字符串长度：1 - 64 |
| `tools.Function.parameters` | object | 是 | — | 描述函数参数的 JSON 模式对象。 |
| `tools.Function.strict` | boolean | 是 | false | 生成函数调用时是否启用严格遵循参数模式校验。 |
| `tools.Function.description` | string / null | 否 | — | 函数描述，供模型判断是否调用该函数。 |
| `tools.Function.type` | string | 是 | — | 工具类型。 可选值：function |
| `tools.Custom` | object | 否 | — | 采用指定格式处理输入的自定义工具。 |
| `tools.Custom.name` | string | 是 | — | 自定义工具名称，用于在工具调用中标识该工具。 |
| `tools.Custom.type` | string | 是 | — | 自定义工具类型。 可选值：custom |
| `tools.Custom.description` | string | 否 | — | 自定义工具的可选描述，用于补充上下文信息。 |
| `tools.Custom.format` | object | 否 | — | 自定义工具的输入格式，默认为无约束自由文本。 |
| `tools.Custom.format.CustomToolInputFormat` | object | 否 | — |  |
| `tools.Custom.format.CustomToolInputFormat.Text` | object | 否 | — | 无约束自由文本。 |
| `tools.Custom.format.CustomToolInputFormat.Text.type` | string | 是 | — | 无约束文本格式。 可选值：text |
| `tools.Custom.format.CustomToolInputFormat.Grammar` | object | 否 | — | 用户自定义语法。 |
| `tools.Custom.format.CustomToolInputFormat.Grammar.definition` | string | 是 | — | 语法规则定义文本。 |
| `tools.Custom.format.CustomToolInputFormat.Grammar.syntax` | string | 是 | — | 语法定义所采用的语法体系。 可选值：lark，regex |
| `tools.Custom.format.CustomToolInputFormat.Grammar.type` | string | 是 | — | 语法约束格式。 可选值：grammar |
| `tools.Namespace` | object | 否 | — | 将功能工具归在一个共享的命名空间下。 |
| `tools.Namespace.description` | string | 是 | — | 展示给模型的命名空间描述。 最小长度：1 |
| `tools.Namespace.name` | string | 是 | — | 工具调用时使用的命名空间名称。 最小长度：1 |
| `tools.Namespace.tools` | array | 是 | — | 该命名空间内可用的函数工具。 |
| `tools.Namespace.tools.Function` | object | 否 | — |  |
| `tools.Namespace.tools.Function.name` | string | 是 | — | 所需字符串长度：1 - 64 |
| `tools.Namespace.tools.Function.type` | string | 是 | — | 可选值：function |
| `tools.Namespace.tools.Function.description` | string / null | 否 | — |  |
| `tools.Namespace.tools.Function.parameters` | object | 否 | — |  |
| `tools.Namespace.tools.Function.strict` | boolean | 否 | — |  |
| `tools.Namespace.tools.Custom` | object | 否 | — | 采用指定格式处理输入的自定义工具。 |
| `tools.Namespace.tools.Custom.name` | string | 是 | — | 自定义工具名称，用于在工具调用中标识该工具。 |
| `tools.Namespace.tools.Custom.type` | string | 是 | — | 自定义工具类型。 可选值：custom |
| `tools.Namespace.tools.Custom.description` | string | 否 | — | 自定义工具的可选描述，用于补充上下文信息。 |
| `tools.Namespace.tools.Custom.format` | object | 否 | — | 自定义工具的输入格式，默认为无约束自由文本。 |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat` | object | 否 | — |  |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat.Text` | object | 否 | — | 无约束自由文本。 |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat.Text.type` | string | 是 | — | 无约束文本格式。 可选值：text |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar` | object | 否 | — | 用户自定义语法。 |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar.definition` | string | 是 | — | 语法规则定义文本。 |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar.syntax` | string | 是 | — | 语法定义所采用的语法体系。 可选值：lark，regex |
| `tools.Namespace.tools.Custom.format.CustomToolInputFormat.Grammar.type` | string | 是 | — | 语法约束格式。 可选值：grammar |
| `tools.Namespace.type` | string | 是 | — | 工具类型。 可选值：namespace |
| `top_p` | number | 否 | 0.95 | 核采样，是温度采样的替代方案。通常建议仅调整该参数或 temperature 其中一项，不要同时修改。 在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 top_p 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 0.95。所需范围：[0.01, 1.0] |

非流返回

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `id` | string | 否 | — | 该响应的唯一标识。 |
| `created_at` | number | 否 | — | 响应创建时的 Unix 时间戳（单位：秒）。 |
| `error` | object | 否 | — | 模型生成响应失败时返回的错误对象。 |
| `error.ResponseError` | object | 否 | — |  |
| `error.ResponseError.code` | string | 否 | — | 响应错误码。 |
| `error.ResponseError.message` | string | 否 | — | 通俗易懂的错误描述信息。 |
| `incomplete_details` | object | 否 | — | 响应未完整生成的原因详情。 |
| `incomplete_details.reason` | string | 否 | — | 响应未完整生成的原因。 可选值：max_output_tokens，content_filter |
| `model` | string | 否 | — | 用于生成响应的模型 ID。 |
| `object` | string | 否 | — | 仅为 response。 |
| `output` | array | 否 | — | 模型生成的内容项数组。 输出数组内元素的长度与顺序由模型响应决定。不建议直接取数组第一项并默认其为助手消息；在支持的 SDK 中，可优先使用 output_text 属性获取内容。 |
| `output.ResponseOutputMessage` | object | 否 | — | 模型输出的消息。 |
| `output.ResponseOutputMessage.id` | string | 否 | — | 输出消息的唯一标识。 |
| `output.ResponseOutputMessage.content` | array | 否 | — | 输出消息的内容。 |
| `output.ResponseOutputMessage.content.ResponseOutputText` | object | 否 | — | 模型输出的文本内容。 |
| `output.ResponseOutputMessage.content.ResponseOutputText.text` | string | 否 | — | 模型输出的文本。 |
| `output.ResponseOutputMessage.content.ResponseOutputText.type` | string | 否 | — | 仅为 output_text。 |
| `output.ResponseOutputMessage.role` | string | 否 | — | 输出消息的角色，仅为 assistant。 |
| `output.ResponseOutputMessage.status` | string | 否 | — | 消息状态。 可选值：in_progress，completed |
| `output.ResponseOutputMessage.type` | string | 否 | — | 仅为 message。 |
| `output.FunctionCall` | object | 否 | — | 函数工具的调用指令。 |
| `output.FunctionCall.arguments` | string | 否 | — | 模型为工具调用生成的参数，格式为 JSON 字符串。 |
| `output.FunctionCall.call_id` | string | 否 | — | 用于回传工具调用结果时的标识。 |
| `output.FunctionCall.name` | string | 否 | — | 待调用的工具名称。 |
| `output.FunctionCall.id` | string | 否 | — | 该工具调用的唯一标识。 |
| `output.FunctionCall.namespace` | string | 否 | — | 待执行函数所属的命名空间。 |
| `output.FunctionCall.status` | string | 否 | — | 条目状态。 可选值：in_progress，completed |
| `output.FunctionCall.type` | string | 否 | — | 仅为 function_call。 |
| `output.FunctionCallOutput` | object | 否 | — | 函数工具调用的输出结果。 |
| `output.FunctionCallOutput.call_id` | string | 否 | — | 模型生成的函数工具调用唯一标识。 |
| `output.FunctionCallOutput.output` | string | 否 | — | 函数工具调用的输出内容，为 JSON 字符串格式。 |
| `output.FunctionCallOutput.id` | string | 否 | — | 函数工具调用输出的唯一标识。 |
| `output.FunctionCallOutput.status` | string | 否 | — | 条目状态。 可选值：in_progress，completed |
| `output.FunctionCallOutput.type` | string | 否 | — | 函数工具调用输出的类型。 仅为 function_call_output。 |
| `output.Reasoning` | object | 否 | — | 推理模型生成响应过程中使用的思维链描述。 |
| `output.Reasoning.id` | string | 否 | — | 推理内容的唯一标识。 |
| `output.Reasoning.content` | array | 否 | — | 推理文本内容。 |
| `output.Reasoning.content.text` | string | 否 | — | 模型输出的推理文本。 |
| `output.Reasoning.content.type` | string | 否 | — | 推理文本的类型。 仅为 reasoning_text。 |
| `output.Reasoning.type` | string | 否 | — | 对象类型。 仅为 reasoning。 |
| `output.Reasoning.status` | string | 否 | — | 条目状态。 可选值：in_progress，completed |
| `output.CustomToolCall` | object | 否 | — | 模型发起的自定义工具调用。 |
| `output.CustomToolCall.call_id` | string | 否 | — | 标识 ID，用于将本次自定义工具调用与对应的工具调用输出进行关联。 |
| `output.CustomToolCall.input` | string | 否 | — | 模型生成的自定义工具调用入参。 |
| `output.CustomToolCall.name` | string | 否 | — | 待调用的自定义工具名称。 |
| `output.CustomToolCall.type` | string | 否 | — | 自定义工具调用类型。 可选值：custom_tool_call |
| `output.CustomToolCall.id` | string | 否 | — | 本次自定义工具调用的唯一标识。 |
| `output.CustomToolCall.namespace` | string | 否 | — | 待调用自定义工具的命名空间。 |
| `output.CustomToolCallOutput` | object | 否 | — | 自定义工具调用的代码执行输出，返回给模型。 |
| `output.CustomToolCallOutput.id` | string | 否 | — | 自定义工具调用输出的唯一标识。 |
| `output.CustomToolCallOutput.call_id` | string | 否 | — | 调用 ID，用于将该自定义工具调用输出与对应的工具调用请求关联匹配。 |
| `output.CustomToolCallOutput.output` | string / array | 否 | — | 业务代码生成的自定义工具调用输出，可以是字符串或输出内容列表。 |
| `output.CustomToolCallOutput.output.StringOutput` | string | 否 | — | 自定义工具调用的字符串形式输出。 |
| `output.CustomToolCallOutput.output.OutputContentList` | array | 否 | — | 函数工具调用的内容输出数组。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputText` | object | 否 | — | 模型的文本输入。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputText.text` | string | 否 | — | 向模型输入的文本内容。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputText.type` | string | 否 | — | 输入项的类型。 可选值：input_text |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputImage` | object | 否 | — | 模型的图像输入。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputImage.image_url` | string | 否 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputImage.type` | string | 否 | — | 输入项的类型。 可选值：input_image |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputAudio` | object | 否 | — | 模型的音频输入。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputAudio.audio_url` | string | 否 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputAudio.type` | string | 否 | — | 输入项的类型。 可选值：input_audio |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo` | object | 否 | — | 模型的视频输入。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.video_url` | string | 否 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `output.CustomToolCallOutput.output.OutputContentList.ResponseInputVideo.type` | string | 否 | — | 输入项的类型。 可选值：input_video |
| `output.CustomToolCallOutput.type` | string | 否 | — | 自定义工具调用输出的类型。 可选值：custom_tool_call_output |
| `output_text` | string | 否 | — | 仅 SDK 提供的便捷属性，用于聚合输出数组中所有 output_text 项的文本内容（存在时返回）。 |
| `status` | string | 否 | — | 响应状态。 可选值：completed，in_progress，incomplete |
| `usage` | object | 否 | — | 本次响应的用量统计信息。 |
| `usage.ResponseUsage` | object | 否 | — |  |
| `usage.ResponseUsage.input_tokens` | integer | 否 | — | 输入 token 数量。 |
| `usage.ResponseUsage.input_tokens_details` | object | 否 | — | 输入 token 详情。 |
| `usage.ResponseUsage.input_tokens_details.cached_tokens` | integer | 否 | — | 缓存命中的输入 token 数量。 |
| `usage.ResponseUsage.output_tokens` | integer | 否 | — | 输出 token 数量。 |
| `usage.ResponseUsage.output_tokens_details` | object | 否 | — | 输出 token 详情。 |
| `usage.ResponseUsage.output_tokens_details.reasoning_tokens` | integer | 否 | — | 推理过程消耗的 token 数量。 |
| `usage.ResponseUsage.total_tokens` | integer | 否 | — | 总 token 数量。 |
| `StringOutput` | string | 否 | — | 函数工具调用的输出字符串。 |
| `OutputContentList` | array | 否 | — | 函数调用返回的文本、图片、音频或视频内容。 |
| `OutputContentList.ResponseInputText` | object | 否 | — | 模型的文本输入。 |
| `OutputContentList.ResponseInputText.text` | string | 否 | — | 向模型输入的文本内容。 |
| `OutputContentList.ResponseInputText.type` | string | 否 | — | 输入项的类型。 可选值：input_text |
| `OutputContentList.ResponseInputImage` | object | 否 | — | 模型的图像输入。 |
| `OutputContentList.ResponseInputImage.image_url` | string | 否 | — | 发送至模型的图片地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式图片。 |
| `OutputContentList.ResponseInputImage.type` | string | 否 | — | 输入项的类型。 可选值：input_image |
| `OutputContentList.ResponseInputAudioContent` | object | 否 | — | 模型的音频输入。 |
| `OutputContentList.ResponseInputAudioContent.audio_url` | string | 是 | — | 发送至模型的音频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式音频。 |
| `OutputContentList.ResponseInputAudioContent.type` | string | 是 | — | 输入项的类型。 可选值：input_audio |
| `OutputContentList.ResponseInputVideoContent` | object | 否 | — | 模型的视频输入。 |
| `OutputContentList.ResponseInputVideoContent.video_url` | string | 否 | — | 发送至模型的视频地址，可为完整可访问 URL，或 Base64 编码的 data URL 格式视频。 |
| `OutputContentList.ResponseInputVideoContent.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `OutputContentList.ResponseInputVideoContent.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default，max |
| `OutputContentList.ResponseInputVideoContent.type` | string | 否 | — | 输入项的类型。 可选值：input_video |

SSE返回

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `response` | object | 否 | — | 已创建的响应对象，其参数与非流式模式下模型创建请求返回的参数完全一致。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.created。 |

返回分支 3

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `response` | object | 否 | — | 正在生成的响应对象，参数与非流式模式下模型创建请求的返回参数完全一致。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.in_progress。 |

返回分支 4

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `response` | object | 否 | — | 已完成响应的属性，参数与非流式模式下模型创建请求的返回参数完全一致。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.completed。 |

返回分支 5

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `response` | object | 否 | — | 未完成的响应对象，其参数与非流式模式下模型创建请求返回的参数完全一致。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.incomplete。 |

返回分支 6

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `item` | object | 否 | — | 新增的输出项，其参数与非流式模式下模型创建请求返回的 output 字段参数完全一致。 |
| `output_index` | number | 否 | — | 新增输出项的索引位置。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.output_item.added。 |

返回分支 7

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `item` | object | 否 | — | 被标记为完成的输出项，参数与非流式模式下模型创建请求返回的 output 字段参数完全一致。 |
| `output_index` | number | 否 | — | 该已完成输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.output_item.done。 |

返回分支 8

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `content_index` | number | 否 | — | 新增内容片段的索引。 |
| `item_id` | string | 否 | — | 该内容片段所属输出项的 ID。 |
| `output_index` | number | 否 | — | 该内容片段所属输出项的索引。 |
| `part` | object | 否 | — | 新增的内容片段。 |
| `part.ResponseOutputText` | object | 否 | — | 模型输出的文本内容。 |
| `part.ResponseOutputText.text` | string | 否 | — | 模型输出的文本。 |
| `part.ResponseOutputText.type` | string | 否 | — | 输出文本类型，仅为 output_text。 |
| `part.ReasoningText` | object | 否 | — | 模型输出的推理文本。 |
| `part.ReasoningText.text` | string | 否 | — | 模型输出的推理文本。 |
| `part.ReasoningText.type` | string | 否 | — | 推理文本类型，仅为 reasoning_text。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.content_part.added。 |

返回分支 9

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `content_index` | number | 否 | — | 已完成内容片段的索引。 |
| `item_id` | string | 否 | — | 该内容片段所属输出项的 ID。 |
| `output_index` | number | 否 | — | 该内容片段所属输出项的索引。 |
| `part` | object | 否 | — | 已完成的内容片段。 |
| `part.ResponseOutputText` | object | 否 | — | 模型输出的文本内容。 |
| `part.ResponseOutputText.text` | string | 否 | — | 模型输出的文本。 |
| `part.ResponseOutputText.type` | string | 否 | — | 输出文本类型，仅为 output_text。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.content_part.done。 |

返回分支 10

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `content_index` | number | 否 | — | 该增量文本所属内容片段的索引。 |
| `delta` | string | 否 | — | 新增的文本增量。 |
| `item_id` | string | 否 | — | 该文本增量所属输出项的 ID。 |
| `output_index` | number | 否 | — | 该文本增量所属输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.output_text.delta。 |

返回分支 11

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `content_index` | number | 否 | — | 完成的文本内容所属内容片段的索引。 |
| `item_id` | string | 否 | — | 该文本内容所属输出项的 ID。 |
| `output_index` | number | 否 | — | 该文本内容所属输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `text` | string | 否 | — | 最终生成完整的文本内容。 |
| `type` | string | 否 | — | 事件类型，仅为 response.output_text.done。 |

返回分支 12

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `delta` | string | 否 | — | 新增的函数调用参数增量内容。 |
| `item_id` | string | 否 | — | 该参数增量所属输出项的 ID。 |
| `output_index` | number | 否 | — | 该参数增量所属输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.function_call_arguments.delta。 |

返回分支 13

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `arguments` | string | 否 | — | 完整的函数调用参数。 |
| `item_id` | string | 否 | — | 对应输出项的 ID。 |
| `name` | string | 否 | — | 被调用的函数名称。 |
| `output_index` | number | 否 | — | 输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.function_call_arguments.done。 |

返回分支 14

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `content_index` | number | 否 | — | 该增量所属推理内容片段的索引。 |
| `delta` | string | 否 | — | 新增的推理文本增量。 |
| `item_id` | string | 否 | — | 该推理文本增量对应输出项的 ID。 |
| `output_index` | number | 否 | — | 该推理文本增量对应输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型，仅为 response.reasoning_text.delta。 |

返回分支 15

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `content_index` | number | 否 | — | 推理内容片段的索引。 |
| `item_id` | string | 否 | — | 该推理文本所属输出项的 ID。 |
| `output_index` | number | 否 | — | 该推理文本所属输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `text` | string | 否 | — | 完整的已生成推理内容文本。 |
| `type` | string | 否 | — | 事件类型，仅为 response.reasoning_text.done。 |

返回分支 16

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `delta` | string | 否 | — | 自定义工具调用的增量输入数据。 |
| `item_id` | string | 否 | — | 与此事件关联的 API 条目唯一标识。 |
| `output_index` | number | 否 | — | 该增量分片所属输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型标识，仅为 response.custom_tool_call_input.delta。 |

返回分支 17

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `input` | string | 否 | — | 自定义工具调用的完整输入数据。 |
| `item_id` | string | 否 | — | 与此事件关联的 API 条目唯一标识。 |
| `output_index` | number | 否 | — | 该事件所属输出项的索引。 |
| `sequence_number` | number | 否 | — | 该事件的序列号。 |
| `type` | string | 否 | — | 事件类型标识，仅为 response.custom_tool_call_input.done。 |

### anthropic


请求

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `messages` | array | 是 | — | 输入消息列表。 每个消息必须包含 role 和 content 字段。您可以指定单个用户角色消息，或包含多个用户和助手消息。如果最后一条消息使用助手角色，响应内容将直接从该消息的内容继续，这可以用来约束模型的响应。 |
| `messages.role` | string | 是 | — | 消息的角色。 可选值：user，assistant，system |
| `messages.content` | string / array | 是 | — |  |
| `messages.content.Text content` | string | 否 | — | 消息的文本内容。 |
| `messages.content.Array of content parts` | array | 否 | — | 一个包含多个具有特定类型的内容部分的数组。例如，文本、图像、工具使用、工具结果和思考。 目前，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型支持图像、音频或视频输入。 |
| `messages.content.Array of content parts.Text` | object | 否 | — |  |
| `messages.content.Array of content parts.Text.text` | string | 是 | — | 文本块的内容。 最小值：1 |
| `messages.content.Array of content parts.Text.type` | string | 是 | — | 内容的类型。 可选值：text |
| `messages.content.Array of content parts.Image` | object | 否 | — |  |
| `messages.content.Array of content parts.Image.source` | object | 是 | — | 图像数据通过 URL 或 Base64 提供。 |
| `messages.content.Array of content parts.Image.source.Base64ImageSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Image.source.Base64ImageSource.data` | string | 是 | — | Base64 编码的图像数据。 |
| `messages.content.Array of content parts.Image.source.Base64ImageSource.media_type` | string | 是 | — | 媒体类型。 可选值：image/jpeg，image/png，image/gif，image/webp，image/bmp |
| `messages.content.Array of content parts.Image.source.Base64ImageSource.type` | string | 是 | — | 图像源类型。 可选值：base64 |
| `messages.content.Array of content parts.Image.source.URLImageSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Image.source.URLImageSource.url` | string | 是 | — | 图像的 URL。 |
| `messages.content.Array of content parts.Image.source.URLImageSource.type` | string | 是 | — | 图像源类型。 可选值：url |
| `messages.content.Array of content parts.Image.type` | string | 是 | — | 内容的类型。 可选值：image |
| `messages.content.Array of content parts.Audio` | object | 否 | — |  |
| `messages.content.Array of content parts.Audio.source` | object | 是 | — | 音频数据通过 URL 或 Base64 提供。 |
| `messages.content.Array of content parts.Audio.source.Base64AudioSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Audio.source.Base64AudioSource.data` | string | 是 | — | Base64 编码的音频数据。 |
| `messages.content.Array of content parts.Audio.source.Base64AudioSource.media_type` | string | 是 | — | 媒体类型。 可选值：audio/mpeg，audio/wav，audio/flac，audio/mp4，audio/ogg |
| `messages.content.Array of content parts.Audio.source.Base64AudioSource.type` | string | 是 | — | 音频源类型。 可选值：base64 |
| `messages.content.Array of content parts.Audio.source.URLAudioSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Audio.source.URLAudioSource.url` | string | 是 | — | 音频的 URL。 |
| `messages.content.Array of content parts.Audio.source.URLAudioSource.type` | string | 是 | — | 音频源类型。 可选值：url |
| `messages.content.Array of content parts.Audio.type` | string | 是 | — | 内容的类型。 可选值：audio |
| `messages.content.Array of content parts.Video` | object | 否 | — |  |
| `messages.content.Array of content parts.Video.source` | object | 是 | — | 视频数据通过 URL 或 Base64 提供。 |
| `messages.content.Array of content parts.Video.source.Base64VideoSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Video.source.Base64VideoSource.data` | string | 是 | — | Base64 编码的视频数据。 |
| `messages.content.Array of content parts.Video.source.Base64VideoSource.media_type` | string | 是 | — | 媒体类型。 可选值：video/mp4，video/quicktime，video/x-msvideo，video/x-ms-wmv |
| `messages.content.Array of content parts.Video.source.Base64VideoSource.type` | string | 是 | — | 视频源类型。 可选值：base64 |
| `messages.content.Array of content parts.Video.source.URLVideoSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Video.source.URLVideoSource.url` | string | 是 | — | 视频的 URL。 |
| `messages.content.Array of content parts.Video.source.URLVideoSource.type` | string | 是 | — | 视频源类型。 可选值：url |
| `messages.content.Array of content parts.Video.source.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `messages.content.Array of content parts.Video.source.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default, max |
| `messages.content.Array of content parts.Video.type` | string | 是 | — | 内容的类型。 可选值：video |
| `messages.content.Array of content parts.Tool use` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool use.id` | string | 是 | — | 工具使用的唯一标识符。 |
| `messages.content.Array of content parts.Tool use.input` | object | 是 | — | 使用工具时传入的参数对象。 |
| `messages.content.Array of content parts.Tool use.name` | string | 是 | — | 工具名称。 |
| `messages.content.Array of content parts.Tool use.type` | string | 是 | — | 内容的类型。 可选值：tool_use |
| `messages.content.Array of content parts.Tool result` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.tool_use_id` | string | 是 | — | 与本次结果对应的 tool_use 的 ID。 |
| `messages.content.Array of content parts.Tool result.content` | string / array | 否 | — | 工具执行后返回的结果。 |
| `messages.content.Array of content parts.Tool result.content.Text content` | string | 否 | — | 消息的文本内容。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts` | array | 否 | — | 一个包含多个具有特定类型的内容部分的数组。 例如文本、图片、音频及视频等内容。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Text` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Text.text` | string | 是 | — | 文本块的内容。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Text.type` | string | 是 | — | 内容的类型。 可选值：text |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source` | object | 是 | — | 图像数据通过 URL 或 Base64 提供。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.Base64ImageSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.Base64ImageSource.data` | string | 是 | — | Base64 编码的图像数据。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.Base64ImageSource.media_type` | string | 是 | — | 媒体类型。 可选值：image/jpeg，image/png，image/gif，image/webp，image/bmp |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.Base64ImageSource.type` | string | 是 | — | 图像源类型。 可选值：base64 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.URLImageSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.URLImageSource.url` | string | 是 | — | 图像的 URL。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.source.URLImageSource.type` | string | 是 | — | 图像源类型。 可选值：url |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Image.type` | string | 是 | — | 内容的类型。 可选值：image |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source` | object | 是 | — | 音频数据通过 URL 或 Base64 提供。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.Base64AudioSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.Base64AudioSource.data` | string | 是 | — | Base64 编码的音频数据。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.Base64AudioSource.media_type` | string | 是 | — | 媒体类型。 可选值：audio/mpeg，audio/wav，audio/flac，audio/mp4，audio/ogg |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.Base64AudioSource.type` | string | 是 | — | 音频源类型。 可选值：base64 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.URLAudioSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.URLAudioSource.url` | string | 是 | — | 音频的 URL。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.source.URLAudioSource.type` | string | 是 | — | 音频源类型。 可选值：url |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Audio.type` | string | 是 | — | 内容的类型。 可选值：audio |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source` | object | 是 | — | 视频数据通过 URL 或 Base64 提供。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.Base64VideoSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.Base64VideoSource.data` | string | 是 | — | Base64 编码的视频数据。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.Base64VideoSource.media_type` | string | 是 | — | 媒体类型。 可选值：video/mp4，video/quicktime，video/x-msvideo，video/x-ms-wmv |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.Base64VideoSource.type` | string | 是 | — | 视频源类型。 可选值：base64 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.URLVideoSource` | object | 否 | — |  |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.URLVideoSource.url` | string | 是 | — | 视频的 URL。 |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.URLVideoSource.type` | string | 是 | — | 视频源类型。 可选值：url |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.fps` | number | 否 | 2 | 每秒抽帧数。 所需范围：[0.1, 10.0] |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.source.media_resolution` | string | 否 | default | 分辨率档次。 可选值：default, max |
| `messages.content.Array of content parts.Tool result.content.Array of content parts.Video.type` | string | 是 | — | 内容的类型。 可选值：video |
| `messages.content.Array of content parts.Tool result.is_error` | boolean | 否 | — |  |
| `messages.content.Array of content parts.Tool result.type` | string | 是 | — | 内容的类型。 可选值：tool_result |
| `messages.content.Array of content parts.Thinking` | object | 否 | — |  |
| `messages.content.Array of content parts.Thinking.signature` | string | 否 | — | 思考块的签名。 |
| `messages.content.Array of content parts.Thinking.thinking` | string | 是 | — | 思考内容。 |
| `messages.content.Array of content parts.Thinking.type` | string | 是 | — | 内容的类型。 可选值：thinking |
| `model` | string | 是 | — | 使用的模型名称。 可选值：mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed |
| `max_tokens` | integer | 否 | — | 停止前生成的最大 token 数。 请注意，我们的模型可能在达到此最大值之前就停止。此参数仅指定要生成的绝对最大 token 数。 mimo-v2.6-flash 的默认值 131072mimo-v2.6-pro 的默认值 131072mimo-v2.6-pro-ultraspeed 的默认值 131072所需范围：[1, 131072] |
| `stop_sequences` | array | 否 | — | 使模型停止生成的自定义文本序列。 我们的模型通常会在自然完成一轮对话后停止，这将导致响应的 stop_reason 为 end_turn。 如果您希望模型在遇到自定义文本字符串时停止生成，可以使用 stop_sequences 参数。 |
| `stream` | boolean | 否 | false | 是否以流式输出方式回复。 |
| `system` | string / array | 否 | — | 系统提示词是向模型提供上下文与指令的一种方式，例如为模型指定特定目标或角色。 |
| `system.Text content` | string | 否 | — | 系统提示词的内容。 |
| `system.Array of content parts` | array | 否 | — |  |
| `system.Array of content parts.text` | string | 是 | — | 文本内容。 最小长度：1 |
| `system.Array of content parts.type` | string | 是 | — | 内容的类型。 可选值：text |
| `temperature` | number | 否 | — | 采样温度，控制模型生成文本的多样性。 temperature 越高，生成的文本更多样，反之，生成的文本更确定。 在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 temperature 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 1.0。mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 默认值为 1.0所需范围：[0, 1.5] |
| `thinking` | object | 否 | — | 启用模型扩展思维的配置。 注意：在思考模式下的多轮工具调用过程中，模型会在返回 tool_use 内容块的同时返回 thinking 内容块。若要继续对话，建议在后续每次请求的 messages 数组中保留所有历史 thinking 内容块，以获得最佳表现。在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 temperature 和 top_p 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 1.0 和 0.95。 |
| `thinking.type` | string | 是 | — | mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 默认值为 enabled可选值：enabled，disabled |
| `tool_choice` | object | 否 | — | 控制模型如何使用提供的工具。 |
| `tool_choice.type` | string | 是 | — | auto 意味着模型将自动决定是否使用工具。注意：当 type 传入非 auto 值时，后端会默认移除该字段，模型响应行为仍等同于 auto 模式（该逻辑保留调整的可能性）。可选值：auto |
| `tool_choice.disable_parallel_tool_use` | boolean | 否 | false | 是否禁用并行工具使用。 如果设置为 true： 当类型为 auto 时，模型将输出至多一个工具使用。 |
| `tools` | array | 否 | — | 模型可能会使用的工具的定义。 如果在 API 请求中包含工具，则模型可能会返回 tool_use 内容块，表示模型对这些工具的使用。您可以使用模型生成的工具输入运行这些工具，然后选择性地返回结果给模型，使用 tool_result 内容块。 注意：在思考模式下的多轮工具调用过程中，模型会在返回 tool_use 内容块的同时返回 thinking 内容块。若要继续对话，建议在后续每次请求的 messages 数组中保留所有历史 thinking 内容块，以获得最佳表现。工具定义包括： name：工具的名称。description：可选，但强烈推荐填写工具描述。input_schema：工具输入形状的 JSON 模式，模型将在 tool_use 输出内容块中生成。 |
| `tools.name` | string | 是 | — | 工具名称。 模型将通过它调用该工具，并是在 tool_use 块中使用的名称。 |
| `tools.description` | string | 否 | — | 工具的描述。 工具描述应尽可能详细。模型关于工具是什么以及如何使用的信息越多，执行表现就越好。您可以使用自然语言描述来强化工具输入 JSON 模式中的重要信息。 |
| `tools.type` | string | 否 | — | 可选值：custom |
| `tools.input_schema` | object | 是 | — | 工具输入形状的 JSON 模式，模型将在 tool_use 输出内容块中生成。 |
| `tools.input_schema.type` | string | 是 | — | input_schema 的类型，仅为 object。 可选值：object |
| `tools.input_schema.properties` | object / null | 否 | — | 工具输入的属性。 |
| `tools.input_schema.required` | array / null | 否 | — | 工具输入中必须包含的属性列表。 |
| `top_p` | number | 否 | 0.95 | 启用核采样。 在核采样机制中，我们会按概率从高到低的顺序，为生成每个后续 token 的所有候选结果计算累积概率分布，当累积概率达到 top_p 参数指定的阈值时，便会截断后续候选。请注意，你应仅调整 temperature 或 top_p 二者其一，不可同时修改。 此采样方式仅建议用于高级使用场景。通常情况下，你只需调整 temperature 参数即可满足需求。 在思考模式下，mimo-v2.6-flash，mimo-v2.6-pro，mimo-v2.6-pro-ultraspeed 模型不支持自定义 top_p 参数。即使传入该参数，实际生效值也会被模型强制采用其推荐默认值 0.95。所需范围：[0.01, 1.0] |

非流返回

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `id` | string | 否 | — | 该对话的唯一标识符。ID 的格式和长度可能会随时间而变化。 |
| `type` | string | 否 | — | 对象类型，对于 Messages 始终为 message。 |
| `role` | string | 否 | — | 生成消息的会话角色，始终为 assistant。 |
| `content` | array | 否 | — | 模型生成的内容，由多个内容块组成。每个内容块都有一个 type。 |
| `content.Text` | object | 否 | — |  |
| `content.Text.text` | string | 否 | — | 文本内容。 |
| `content.Text.type` | string | 否 | — | 内容的类型。 可选值：text |
| `content.Thinking` | object | 否 | — |  |
| `content.Thinking.signature` | string | 否 | — | 思考块的签名。 |
| `content.Thinking.thinking` | string | 否 | — | 思考内容。 |
| `content.Thinking.type` | string | 否 | — | 内容的类型。 可选值：thinking |
| `content.Tool use` | object | 否 | — |  |
| `content.Tool use.id` | string | 否 | — | 工具使用的唯一标识符。 |
| `content.Tool use.input` | object | 否 | — | 使用工具时传入的参数对象。 |
| `content.Tool use.name` | string | 否 | — | 工具名称。 |
| `content.Tool use.type` | string | 否 | — | 内容的类型。 可选值：tool_use |
| `model` | string | 否 | — | 使用的模型名称。 |
| `stop_reason` | string | 否 | — | 消息完成的原因。 其取值可能为以下之一： end_turn：模型达到自然停止点。max_tokens：超过请求的 max_tokens 或模型的最大限制。tool_use：模型调用了一个或多个工具。content_filter：内容因触发过滤策略而被拦截。repetition_truncation：模型检测到了复读。可选值：end_turn，max_tokens，tool_use，content_filter，repetition_truncation |
| `usage` | object | 否 | — | 计费和限流相关的使用量统计。 |
| `usage.input_tokens` | integer | 否 | — | 使用的输入 token 数量。 |
| `usage.output_tokens` | integer | 否 | — | 使用的输出 token 数量。 |
| `usage.cache_read_input_tokens` | integer / null | 否 | — | 从缓存读取的输入 token 数量。 |

SSE返回

| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |
| --- | --- | --- | --- | --- |
| `SSE.event` | string | 否 | — | 描述的事件类型标识的字符串。 可选值：message_start，content_block_start， content_block_delta，content_block_stop，message_delta，message_stop |
| `type` | string | 否 | — | 每个服务器发送的事件包括一个命名事件类型和关联的 JSON 数据。 可选值：message_start，content_block_start， content_block_delta，content_block_stop，message_delta，message_stop |
| `message` | object | 否 | — | 响应消息。 |
| `message.id` | string | 否 | — | 消息 ID。 |
| `message.type` | string | 否 | — | 可选值：message |
| `message.role` | string | 否 | — | 可选值：assistant |
| `message.model` | string | 否 | — | 模型名称。 |
| `message.content` | array | 否 | — | 消息中的内容块数组。 |
| `message.stop_reason` | string / null | 否 | — | 消息完成的原因。 |
| `index` | integer | 否 | — | 内容块在消息中的位置。 |
| `content_block` | object | 否 | — | 开始的内容块。 |
| `content_block.Text` | object | 否 | — |  |
| `content_block.Text.type` | string | 否 | — | 文本内容块的头部；实际文本通过后续 delta 事件到达。 可选值：text |
| `content_block.Text.text` | string | 否 | — | 开头通常为空字符串；文本通过 text_delta 类型的 content_block_delta 事件附加。 |
| `content_block.Thinking` | object | 否 | — |  |
| `content_block.Thinking.type` | string | 否 | — | 思考内容块的头部；实际思考内容通过后续 delta 事件到达。 可选值：thinking |
| `content_block.Thinking.thinking` | string | 否 | — | 开头通常为空字符串；思考内容通过类型为 thinking_delta 的 content_block_delta 事件追加。 |
| `content_block.Tool use` | object | 否 | — |  |
| `content_block.Tool use.type` | string | 否 | — | 可选值：tool_use |
| `content_block.Tool use.id` | string | 否 | — | 工具使用的唯一标识符。 |
| `content_block.Tool use.name` | string | 否 | — | 工具名称。 |
| `content_block.Tool use.input` | object | 否 | — | 使用工具时传入的参数对象。 |
| `delta` | object | 否 | — | 实际响应内容。 |
| `delta.Content block delta` | object | 否 | — | 内容块的增量数据。 |
| `delta.Content block delta.type` | string | 否 | — | 可选值：text_delta，thinking_delta，input_json_delta |
| `delta.Content block delta.text` | string | 否 | — | 增量数据的文本部分。 |
| `delta.Content block delta.thinking` | string | 否 | — | 增量数据的思考部分。 |
| `delta.Content block delta.partial_json` | string | 否 | — | JSON 片段字符串。按到达顺序连接片段以形成完整的输入 JSON，然后解析。 |
| `delta.Message delta` | object | 否 | — | 停止状态响应信息。 |
| `delta.Message delta.stop_reason` | string / null | 否 | — | 消息完成的原因。 可选值: end_turn，max_tokens，tool_use，content_filter，repetition_truncation |
| `usage` | object / null | 否 | — | 计费和限流相关的使用量统计。 |
| `usage.input_tokens` | integer | 否 | — | 使用的输入 token 数量。 |
| `usage.output_tokens` | integer | 否 | — | 使用的输出 token 数量。 |
| `usage.cache_read_input_tokens` | integer / null | 否 | — | 从缓存读取的输入 token 数量。 |

## 官方来源

- [rate-limit](https://mimo.mi.com/docs/zh-CN/api/guidance/rate-limit)
- [model-hyperparameters](https://mimo.mi.com/docs/zh-CN/api/guidance/model-hyperparameters)
- [openai-api-post](https://mimo.mi.com/docs/zh-CN/api/chat/openai-api-post)
- [responses-post](https://mimo.mi.com/docs/zh-CN/api/chat/responses-post)
- [anthropic-api-post](https://mimo.mi.com/docs/zh-CN/api/chat/anthropic-api-post)
- [Speech-Recognition-post](https://mimo.mi.com/docs/zh-CN/api/audio/Speech-Recognition-post)
- [tts-post](https://mimo.mi.com/docs/zh-CN/api/audio/tts-post)
- [speech-synthesis-v2.5](https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/audio/speech-synthesis-v2.5)
- [image-understanding](https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/multimodal-understanding/image-understanding)
- [audio-understanding](https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/multimodal-understanding/audio-understanding)
- [video-understanding](https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/multimodal-understanding/video-understanding)
- [deep-thinking](https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/deep-thinking)

<!-- YINGCE_MANIFEST_CONTRACT_START -->
```json
{"apiVersion":"yingce.plugin/v2","id":"xiaomi-mimo-tts","name":"MiMo TTS / Voice Clone / Voice Design","version":"1.0.1","author":"影策社区","description":"小米 MiMo 七个现行模型：Chat、Responses、Anthropic、ASR 与 TTS 完整官方原生参数。","permissions":["generation.run","media.read"],"configuration":{"fields":[{"name":"apiKey","type":"secret","label":"MiMo API Key","required":true}]},"contributes":{"providers":[{"id":"xiaomi-mimo-tts","label":"MiMo TTS / Voice Clone / Voice Design","capabilities":["audio"],"scopes":["admin.system-channel","user.custom-channel","canvas","creation"],"baseUrl":"https://api.xiaomimimo.com","requiresPublicMediaUrls":false,"auth":{"type":"bearer","field":"apiKey"},"parameters":[{"name":"model","type":"string","required":true,"mapping":"model","description":"官方原生 model；完整类型与模型约束见随包 options.schema.json 和接口文档。"},{"name":"messages","type":"message[]","required":true,"mapping":"messages","description":"官方原生 messages；完整类型与模型约束见随包 options.schema.json 和接口文档。"},{"name":"audio","type":"object","required":false,"mapping":"audio","description":"官方原生 audio；完整类型与模型约束见随包 options.schema.json 和接口文档。"},{"name":"stream","type":"boolean","required":false,"mapping":"stream","description":"官方原生 stream；完整类型与模型约束见随包 options.schema.json 和接口文档。"}],"validations":[{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.frequency_penalty"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: frequency_penalty is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.max_completion_tokens"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: max_completion_tokens is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.presence_penalty"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: presence_penalty is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.response_format"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: response_format is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stop"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: stop is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.thinking"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: thinking is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.temperature"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: temperature is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.tool_choice"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: tool_choice is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.tools"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: tools is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.top_p"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: top_p is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.input"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: input is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.instructions"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: instructions is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.max_output_tokens"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: max_output_tokens is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.reasoning"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: reasoning is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.text"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: text is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.max_tokens"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: max_tokens is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stop_sequences"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: stop_sequences is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.system"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: system is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.asr_options"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: asr_options is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.speed"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: speed is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.voice"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: voice is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.language"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: language is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.input_audio"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: input_audio is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.reasoning_effort"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: reasoning_effort is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream_options"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: stream_options is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.parallel_tool_calls"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: parallel_tool_calls is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.background"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: background is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.previous_response_id"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: previous_response_id is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.context_management"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: context_management is not supported by this official route."},{"assert":{"$and":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.extra_body"},null]},{"$eq":[null,null]}]},"message":"xiaomi-mimo-tts: extra_body is not supported by this official route."},{"assert":{"$or":[{"$eq":[{"$omitEmpty":{"$ref":"request.extra.audioSpeed"}},null]},{"$eq":[{"$omitEmpty":{"$ref":"request.extra.audioSpeed"}},1]},{"$eq":[{"$omitEmpty":{"$ref":"request.extra.audioSpeed"}},"1"]}]},"message":"MiMo TTS only accepts the host neutral audioSpeed=1 default; numeric speed is not sent upstream, use user style instructions."},{"assert":{"$in":[{"$ref":"request.model"},["mimo-v2.5-tts","mimo-v2.5-tts-voiceclone","mimo-v2.5-tts-voicedesign"]]},"message":"xiaomi-mimo-tts: model must be one of mimo-v2.5-tts, mimo-v2.5-tts-voiceclone, mimo-v2.5-tts-voicedesign."},{"assert":{"$or":[{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.model"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.model"},"else":{"$ref":"request.extra.model"}}},null]},{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.model"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.model"},"else":{"$ref":"request.extra.model"}}},{"$ref":"request.model"}]}]},"message":"xiaomi-mimo-tts: native model conflicts with canonical model."},{"assert":{"$eq":[{"$ref":"request.extra.frequency_penalty"},null]},"message":"xiaomi-mimo-tts: canonical extra.frequency_penalty is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.max_completion_tokens"},null]},"message":"xiaomi-mimo-tts: canonical extra.max_completion_tokens is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.presence_penalty"},null]},"message":"xiaomi-mimo-tts: canonical extra.presence_penalty is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.response_format"},null]},"message":"xiaomi-mimo-tts: canonical extra.response_format is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.stop"},null]},"message":"xiaomi-mimo-tts: canonical extra.stop is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.thinking"},null]},"message":"xiaomi-mimo-tts: canonical extra.thinking is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.temperature"},null]},"message":"xiaomi-mimo-tts: canonical extra.temperature is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.tool_choice"},null]},"message":"xiaomi-mimo-tts: canonical extra.tool_choice is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.tools"},null]},"message":"xiaomi-mimo-tts: canonical extra.tools is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.top_p"},null]},"message":"xiaomi-mimo-tts: canonical extra.top_p is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.input"},null]},"message":"xiaomi-mimo-tts: canonical extra.input is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.instructions"},null]},"message":"xiaomi-mimo-tts: canonical extra.instructions is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.max_output_tokens"},null]},"message":"xiaomi-mimo-tts: canonical extra.max_output_tokens is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.reasoning"},null]},"message":"xiaomi-mimo-tts: canonical extra.reasoning is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.text"},null]},"message":"xiaomi-mimo-tts: canonical extra.text is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.max_tokens"},null]},"message":"xiaomi-mimo-tts: canonical extra.max_tokens is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.stop_sequences"},null]},"message":"xiaomi-mimo-tts: canonical extra.stop_sequences is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.system"},null]},"message":"xiaomi-mimo-tts: canonical extra.system is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.asr_options"},null]},"message":"xiaomi-mimo-tts: canonical extra.asr_options is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.speed"},null]},"message":"xiaomi-mimo-tts: canonical extra.speed is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.voice"},null]},"message":"xiaomi-mimo-tts: canonical extra.voice is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.language"},null]},"message":"xiaomi-mimo-tts: canonical extra.language is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.input_audio"},null]},"message":"xiaomi-mimo-tts: canonical extra.input_audio is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.reasoning_effort"},null]},"message":"xiaomi-mimo-tts: canonical extra.reasoning_effort is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.stream_options"},null]},"message":"xiaomi-mimo-tts: canonical extra.stream_options is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.parallel_tool_calls"},null]},"message":"xiaomi-mimo-tts: canonical extra.parallel_tool_calls is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.background"},null]},"message":"xiaomi-mimo-tts: canonical extra.background is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.previous_response_id"},null]},"message":"xiaomi-mimo-tts: canonical extra.previous_response_id is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.context_management"},null]},"message":"xiaomi-mimo-tts: canonical extra.context_management is not supported by this route."},{"assert":{"$eq":[{"$ref":"request.extra.extra_body"},null]},"message":"xiaomi-mimo-tts: canonical extra.extra_body is not supported by this route."},{"assert":{"$or":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},null]},{"$eq":[{"$ref":"request.extra.stream"},null]},{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},{"$ref":"request.extra.stream"}]}]},"message":"xiaomi-mimo-tts: native stream conflicts with canonical extra.stream."},{"assert":{"$or":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},{"$eq":[{"$len":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}},0]},{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}]}]},"message":"MiMo TTS native messages conflict with canonical prompt or instructions."},{"assert":{"$or":[{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},{"$not":{"$or":[{"$not":{"$eq":[{"$len":{"$ref":"request.audios"}},0]}},{"$not":{"$eq":[{"$len":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}}},0]}}]}}]},"message":"Only mimo-v2.5-tts-voiceclone accepts canonical reference audio."},{"assert":{"$and":[{"$lte":[{"$len":{"$ref":"request.audios"}},1]},{"$lte":[{"$len":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}}},1]}]},"message":"MiMo voiceclone accepts one canonical reference audio."},{"assert":{"$or":[{"$eq":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},{"$eq":[{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}},null]},{"$eq":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}]}]},"message":"MiMo voiceclone canonical audio inputs refer to different samples."},{"assert":{"$and":[{"$or":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},{"$eq":[{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},null]},{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}}]}]},{"$or":[{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}}}},null]},{"$eq":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},null]},{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}}}},{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}}]}]}]},"message":"MiMo TTS audio.voice conflicts with canonical voice or reference audio."},{"assert":{"$or":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},{"$eq":[{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},null]},{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},{"$omitEmpty":{"$ref":"request.extra.audioFormat"}}]}]},"message":"MiMo TTS native audio.format conflicts with canonical extra.audioFormat."},{"assert":{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.speed"},null]},"message":"MiMo TTS does not support audio.speed; use style instructions."},{"assert":{"$or":[{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}}}},null]},{"$in":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}}}},["wav","mp3","pcm","pcm16"]]}]},"message":"MiMo TTS audio.format must be wav|mp3|pcm|pcm16."},{"assert":{"$or":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.optimize_text_preview"},null]},{"$and":[{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voicedesign"]},{"$in":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.optimize_text_preview"},[true,false]]}]}]},"message":"audio.optimize_text_preview must be boolean and is only supported by mimo-v2.5-tts-voicedesign."},{"assert":{"$or":[{"$not":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voicedesign"]}},{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},null]},"then":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},null]},"then":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},"else":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]},"then":"mimo_default","else":null}}}}}}}},null]}]},"message":"mimo-v2.5-tts-voicedesign does not support audio.voice."},{"assert":{"$or":[{"$not":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]}},{"$in":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},null]},"then":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},null]},"then":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},"else":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]},"then":"mimo_default","else":null}}}}}}}},["mimo_default","冰糖","茉莉","苏打","白桦","Mia","Chloe","Milo","Dean"]]}]},"message":"mimo-v2.5-tts audio.voice must be an official preset voice."},{"assert":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$lte":[{"$len":{"$dataPayload":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},null]},"then":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},null]},"then":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},"else":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]},"then":"mimo_default","else":null}}}}}}}}}},10000000]},"then":{"$gt":[{"$countMatches":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},null]},"then":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},null]},"then":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},"else":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]},"then":"mimo_default","else":null}}}}}}}},"^data:audio/(wav|mpeg|mp3);base64,(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{4}|[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)\\z"]},0]},"else":false}},"else":true}},"message":"mimo-v2.5-tts-voiceclone requires an audio.voice Data URL sample (WAV/MP3 Base64, <=10 MB encoded)."},{"assert":{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},{"$map":{"from":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},"as":"m","in":{"$ref":"m"}}}]},"message":"MiMo TTS messages must be an array."},{"assert":{"$eq":[{"$len":{"$filter":{"from":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},"as":"m","where":{"$not":{"$and":[{"$in":[{"$ref":"m.role"},["user","assistant"]]},{"$gt":[{"$countMatches":[{"$ref":"m.content"},"^[\\s\\p{Z}]*[^\\s\\p{Z}]"]},0]}]}}}}},0]},"message":"MiMo TTS messages must contain user/assistant roles with non-empty string content."},{"assert":{"$or":[{"$eq":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.optimize_text_preview"},true]},{"$not":{"$eq":[{"$len":{"$filter":{"from":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},"as":"m","where":{"$eq":[{"$ref":"m.role"},"assistant"]}}}},0]}}]},"message":"MiMo TTS requires assistant.content containing the text to speak, except voicedesign with optimize_text_preview=true."},{"assert":{"$or":[{"$not":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voicedesign"]}},{"$not":{"$eq":[{"$len":{"$filter":{"from":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},"as":"m","where":{"$eq":[{"$ref":"m.role"},"user"]}}}},0]}}]},"message":"mimo-v2.5-tts-voicedesign requires user.content voice description."},{"assert":{"$or":[{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]},{"$eq":[{"$len":{"$filter":{"from":{"$filter":{"from":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},"as":"m","where":{"$eq":[{"$ref":"m.role"},"assistant"]}}},"as":"m","where":{"$not":{"$not":{"$gt":[{"$countMatches":[{"$ref":"m.content"},"(?i)^[\\s\\p{Z}]*[(（\\[][\\s\\p{Z}]*(唱歌|sing|singing)[\\s\\p{Z}]*[)）\\]]"]},0]}}}}}},0]}]},"message":"Singing mode is only supported by mimo-v2.5-tts."},{"assert":{"$or":[{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},"else":{"$ref":"request.extra.stream"}}},null]},{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},"else":{"$ref":"request.extra.stream"}}},false]}]},"message":"MiMo TTS stream must be false for synchronous JSON audio."}],"create":{"method":"POST","path":"/v1/chat/completions","originPath":true,"contentType":"application/json","body":{"$merge":[{"$ref":"request.providerOptions.xiaomi-mimo-tts"},{"model":{"$ref":"request.model"},"stream":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.stream"},"else":{"$ref":"request.extra.stream"}}},"messages":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.messages"},"else":{"$concatArrays":[{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}},null]},"then":[{"role":"user","content":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioInstructions"}},"else":{"$omitEmpty":{"$ref":"request.instructions"}}}}}],"else":[]}},{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.prompt"}},null]},"then":[{"role":"assistant","content":{"$ref":"request.prompt"}}],"else":[]}}]}}},"audio":{"$merge":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio"},{"voice":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.voice"},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},null]},"then":{"$if":{"condition":{"$not":{"$in":[{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},["alloy","ash","ballad","coral","echo","fable","nova","onyx","sage","shimmer","verse","marin","cedar","auto","default"]]}},"then":{"$omitEmpty":{"$ref":"request.extra.audioVoice"}},"else":null}},"else":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},null]},"then":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts-voiceclone"]},"then":{"$if":{"condition":{"$ne":[{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},null]},"then":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"request.audios.0.dataUrl"}},"else":{"$omitEmpty":{"$ref":"request.audios.0.value"}}}},"else":{"$first":{"$map":{"from":{"$filter":{"from":{"$ref":"request.inputs"},"as":"media","where":{"$eq":[{"$ref":"media.kind"},"audio"]}}},"as":"sample","in":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"sample.dataUrl"}},null]},"then":{"$omitEmpty":{"$ref":"sample.dataUrl"}},"else":{"$omitEmpty":{"$ref":"sample.value"}}}}}}}}},"else":null}},"else":{"$if":{"condition":{"$eq":[{"$ref":"request.model"},"mimo-v2.5-tts"]},"then":"mimo_default","else":null}}}}}}}},"format":{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}}}}}]}}]}},"response":{"status":"succeeded","textPaths":["choices.0.message.final_text_preview","choices.0.message.content"],"audios":{"$map":{"from":{"$filter":{"from":{"$ref":"response.choices"},"as":"choice","where":{"$and":[{"$ne":[{"$omitEmpty":{"$ref":"choice.message.audio.data"}},null]},{"$eq":[{"$ref":"choice.message.audio.data"},{"$toString":{"$ref":"choice.message.audio.data"}}]}]}}},"as":"choice","in":{"id":{"$ref":"choice.message.audio.id"},"dataUrl":{"$concat":["data:",{"$if":{"condition":{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},"else":"wav"}}}},"mp3"]},"then":"audio/mpeg","else":{"$if":{"condition":{"$in":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},"else":"wav"}}}},["pcm","pcm16"]]},"then":"audio/pcm","else":"audio/wav"}}}},";base64,",{"$ref":"choice.message.audio.data"}]},"mimeType":{"$if":{"condition":{"$eq":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},"else":"wav"}}}},"mp3"]},"then":"audio/mpeg","else":{"$if":{"condition":{"$in":[{"$if":{"condition":{"$ne":[{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},null]},"then":{"$ref":"request.providerOptions.xiaomi-mimo-tts.audio.format"},"else":{"$if":{"condition":{"$ne":[{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},null]},"then":{"$omitEmpty":{"$ref":"request.extra.audioFormat"}},"else":"wav"}}}},["pcm","pcm16"]]},"then":"audio/pcm","else":"audio/wav"}}}}}}},"usage":{"$ref":"response.usage"},"errorPaths":["error.code","error.type"],"messagePaths":["error.message"]}}]},"documentation":"<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>"}
```
<!-- YINGCE_MANIFEST_CONTRACT_END -->
