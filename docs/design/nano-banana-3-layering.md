# Nano Banana 3 画布分层设计

首期优先交付「分层生成」。用户在图片节点写提示词，一次生成同画幅的 PNG 图层组。「拆分已有图」使用同一套结果交互，接收一张已经完成的图片。后台按渠道模型分别开通两项能力，画布在现有无边框提示词面板中显示当前模型可用的方式。

## 上游能力

| 能力 | 公开示例与协议 | 影策接入 |
| --- | --- | --- |
| **直接生成 PNG 图层** | Google AI 的京都海报示例只传文本，一次调用 `gemini-nano-banana-3` 生成 4 张同尺寸、保留元素坐标的 PNG。首张是不透明背景，其余是按堆叠顺序返回的透明前景。图层数量和逐层内容写入提示词。 [Google AI 直出示例](https://dev.to/googleai/nano-banana-is-back-with-everything-you-asked-for-and-even-more-3d6l) | 主流程「分层生成」。先以示例的四层规格试跑，更多层数和参考图上限根据对应渠道的真实回包开放。 |
| **拆分已有图** | Google 公开文档描述一张输入图拆成 3～6 张全幅 PNG。第 0 层由模型补画被遮挡区域。fal 的专用端点收一张图，用 `num_layers` 指定数量，或用有序 `layers` 指定每层内容。 [Google 拆层文档](https://ai.google.dev/gemini-api/docs/image-generation#layer-decomposition) · [fal 拆层接口](https://fal.ai/models/google/nano-banana-3/layer-decomposition/llms.txt) | 「拆分已有图」。已有成图节点预选本图，从空节点进入时选一张源图。 |
| **直接生成分层 SVG** | Google Interactions 提供 `generation_config.image_config.task = "svg_layering"`，返回 SVG 源文件与 PNG 预览。SVG 可能包含可编辑文字和分组。 [Google 分层 SVG 文档](https://ai.google.dev/gemini-api/docs/image-generation#layered-svg-generation) | 独立能力。后续先交付原文件和预览，再按样本确定元素树编辑范围。 |

HyCanvas 的图层列表可作为结果交互参考。最前面的层排在列表顶部，画布与列表选择联动，行内操作显隐、重命名和排序。影策把这些操作放在当前节点的图层浮层。 [HyCanvas 图层面板](https://github.com/hyscaler/HyCanvas/blob/e3852a72f6c51c387b0d41377e8952084834af8c/frontend/src/components/editor/LayerPanel.tsx) · [层级与撤销](https://github.com/hyscaler/HyCanvas/blob/e3852a72f6c51c387b0d41377e8952084834af8c/packages/editor/src/layers.ts)

## 后台开通与请求

1. **渠道模型开关。** 在模型编辑器的「能力与参数」中为支持对应操作的协议展示「分层生成」「拆分已有图」两个开关，默认关闭。启用时可配置该线路已验证的层数、默认层数和分辨率，积分规则在「积分定价」维护。一个前台模型可绑定 Google 直出线路和 fal 拆图线路，以操作分别路由。 [渠道模型编辑器](../../web/src/pages/admin/components/channel-model-editor.tsx)
2. **当前模型决定入口。** 在 `ImageCapabilityConfig` 分别声明可选的 `layeredGeneration` 和 `layerDecomposition`。前台消费现有 `capabilityProfiles`，选择当前用户可用且可报价的线路，按单条线路校验完整规格。不同线路上的层数、画幅和分辨率不能拼成一条可提交的规格。选中其他模型或关闭开关后，面板显示该模型当前可用的方式。 [模型能力声明](../../backend/internal/app/model_capability.go) · [路线能力匹配](../../backend/internal/app/model_router_capability.go)
3. **报价与任务创建共用规格解析。** 复用 `ModelRequestIntent.Operation`，分层操作要求候选线路显式声明支持。现有空 `Operations` 表示通用匹配，因此需要为这两种操作加显式匹配。服务端校验模型访问权限、线路开关、素材归属和规格。任务创建绑定实际线路及计价快照，关闭开关后仍按原绑定处理已受理任务。 [任务创建](../../backend/internal/app/task_creation.go) · [协议绑定](../../backend/internal/app/task_protocol_binding.go)

图片任务沿用 `type = canvas_image`。两个新操作共用可选的分层规格 `input.layering = { layerCount, layerDescriptions? }`，引用和画幅沿用现有任务字段。提交时描述去除首尾空白。未指定时让模型按提示词选层，传入时要求从背景到前景逐层填写，条数与层数一致。普通生图按自身参数组包，服务端只允许分层操作携带 `input.layering`。Seedream 的独立协议参数仍由它自己的适配器消费。 [前端任务入口](../../web/src/services/api/generation-task.ts) · [动态图片参数合同](../../backend/internal/protocol/image_parameters.go)

| 方式 | 任务操作 | 输入 | 输出规格与计费 |
| --- | --- | --- | --- |
| 分层生成 | `layered_generation` | 非空创作提示词。线路支持时可选参考图，画幅由用户选。 | 一次创建得到一组。按实际输入张数、目标分辨率和计划图层数报价，图层数含背景。 |
| 拆分已有图 | `layer_decomposition` | 恰好一张源图，补充提示词可空，画幅跟随源图。 | 同样一次创建一组，报价计一张输入和计划图层数。 |

首期沿用按张和分辨率计费。分层规格把「生成份数」固定为一组，报价和创建都在 `imageBillingReservation` 里按操作读取已校验的 `layerCount`，用实际输出层数和尺寸核对结算。合成预览由影策生成，计费张数取原始输出层。产物校验失败时走现有任务失败结算，上游用量单独记录。 [模型报价](../../backend/internal/app/logical_model_quote.go) · [图片预留与用量](../../backend/internal/app/image_billing.go)

## 画布交互

**添加或选中图片节点 → 选 Nano Banana 3 → 底栏选「分层生成」 → 写提示词 → 点击「分层生成」。** 进入支持分层的模型时保留普通生成作为默认方式。当前线路启用了两项能力时，方式菜单依次列「普通生成」「分层生成」「拆分已有图」。没有分层能力的模型继续使用自己的参数栏。

| 区域 | 分层生成 | 拆分已有图 |
| --- | --- | --- |
| 顶部与引用 | 沿用「图片」、引用数、字号和放大入口。线路确认支持参考图后，复用加号和 `@` 引用菜单。空图片节点可直接用文字生成。 | 显示一张源图缩略图，与当前比例一起展示。点缩略图可更换。 |
| 正文 | 提示「描述你要生成的画面」。人物、景物、构图和文字都可照常写。 | 提示「补充拆分要求（可选）」，选好源图后可留空。 |
| 指定图层 | 正文下方一个默认收起的「指定图层」。展开后从背景到最前景填写，当前行用浅底提示。点击「改为自动」清空说明。 | 结构相同。背景行用于填写如何补全被遮挡的区域。 |
| 底栏 | 模型 · 方式 · 层数 · 画幅 · 分辨率 · 积分 · **分层生成**。层数包含背景，四层作为首期设计默认。 | 模型 · 方式 · 层数 · 分辨率 · 积分 · **拆分**。画幅在源图旁展示。 |

面板沿用一张柔和底色与圆角的外壳。内部用留白、字重和透明底触发器组织内容，主按钮用现有实底样式。背景处理和思考等级由协议固定。只有一种规格可用时显示摘要，有多种时点击摘要切换。窄面板的规格行可换行，展开区在面板内滚动，输入聚焦时保留键盘焦点轮廓。放大编辑复用同一套草稿。 [现有提示词面板](../../web/src/components/canvas/canvas-node-prompt-panel.tsx) · [影策设计规范](../ui-design-system.md#3-交互与可访问性)

分层草稿在节点内按模型和方式保存。换规格或来源后刷新报价，报价就绪再提交。当前方式因后台配置变为不可用时，面板提示并切回普通生成，重新计算报价。空节点生成时原地填入结果，再生成或拆分已有图时在旁边创建结果组并保留来源连接。等待期显示「分层生成中」或「拆分中」，组装期显示「正在整理图层」。刷新后接回原任务，缺层时显示实际收到的层数。

## 从上游到图层组

### 渠道适配

- **Google 直出。** 用 `v1beta` Interactions 适配 `gemini-nano-banana-3`。把原始创作提示词和分层要求合并，明确层数、从底到顶的顺序、同画幅及原坐标、不透明背景和透明前景。设置 `response_format` 的画幅、分辨率和 `mime_type: "image/png"`，背景省略或使用 `auto`，思考档位为 `high`。按顺序遍历 `steps`，仅取 `model_output` 步骤中的图片内容。现有 Gemini 插件使用 `generateContent`，接入前用计划上线的实际线路确认 Interactions 请求和回包。多层由同一次上游调用返回，任务执行只创建一次上游生成。 [Google AI 直出示例](https://dev.to/googleai/nano-banana-is-back-with-everything-you-asked-for-and-even-more-3d6l) · [现有 Gemini 请求模板](../../plugin-packages/google-gemini-image/manifest.json#L165)
- **已有图片拆分。** 首个可选线路使用 fal 队列，解析当前项目素材并提交 fal 可访问的 `image_url`。自动方式发送 `num_layers`，指定方式发送有序 `layers`。按回执 `request_id` 轮询并依次读取结果 `layers`。Google 直连接入拆分时用相同的 Interactions 输出读取，输入为源图和拆分指令。复用画布已有的图层组，Nano Banana 的这条路线直接创建拆分任务。 [fal 队列规范](https://fal.ai/api/openapi/queue/openapi.json?endpoint_id=google/nano-banana-3/layer-decomposition) · [Google 拆层示例](https://ai.google.dev/gemini-api/docs/image-generation#layer-decomposition) · [已有图层规划工具](../../web/src/pages/canvas/use-canvas-media-tools.ts#L1227)

先验证四层 2K，再按实测开放 1K/2K。上游 HTTP 客户端默认 5 分钟，常规响应上限 64 MiB。试跑记录生成时长、整份 Base64 响应字节数和实际图片尺寸。画布现有上限为单层 16,777,216 像素、整组 67,108,864 像素。高分辨率多层会增加解码与合成内存，4K/8K 档位等各比例的实测结果再开放。 [HTTP 响应边界](../../backend/internal/app/provider_http_client.go#L275) · [图层像素上限](../../web/src/lib/canvas/canvas-image-layers.ts)

### 校验、保存与回填

1. **一次校验整组。** 按上游顺序读取真实 PNG，要求实际张数与选定层数一致，所有图层宽高一致，第 0 层不透明，其余层有可见内容和透明像素。用实际 Alpha 范围判断透明度。数量、尺寸或 Alpha 不符时，显示明确的产物异常并保留上游回执。
2. **整组就绪再交付。** 项目资源管线逐层保存 PNG 原文件。任务结果写入画幅及从底到顶排列的 `imageLayerGroup.layers`。每层记录 `outputIndex`、角色和初始名称，索引绑定结果图片的 `assetId`。指定描述可用作短名称，自动模式用「背景」「前景 1」等。组描述和逐层引用随媒体检查点保存，恢复完成时生成同一份结果结构。 [任务结果入库](../../backend/internal/app/provider_protocol_result.go) · [媒体检查点](../../backend/internal/app/task_media_recovery.go)
3. **按原画幅合成。** 新协议的图层按实际尺寸创建，初始组内像素位置都是 `(0, 0)`。原生回填按结果组描述建立子节点，复用现有按序合成路径。每层用完整画幅和原始 Alpha 叠放，合成图单独保存。 [画布结果同步](../../web/src/lib/canvas/canvas-generation-task-sync.ts#L493) · [合成实现](../../web/src/services/canvas-image-layer-compositor.ts)
4. **刷新后恢复同一组。** 子节点由任务 ID 与输出序号确定。首次回填后，画布文档负责保存显隐、顺序、偏移和名称，后续回放以已有画布状态为准。取得上游产物后的恢复从原回执或暂存文件继续下载、入库，用户主动「重新生成」才新建任务。 [媒体入库恢复](../../backend/internal/app/task_media_recovery.go) · [画布图层组状态](../../web/src/pages/canvas/use-canvas-image-layer-groups.ts)

## 用户看到的图层

自动模式让模型按创作提示词填满指定层数。第 0 层是完整背景，其余层按遮挡关系排列，主体、道具、文字可各占一层，位于同一深度的元素也可合在一层。需要单独控制的元素可以在「指定图层」中写清楚。

以「午后的猫」海报为例。用户指定「客厅背景」「猫」「蓝色毛线球」「午后标题」。输出为同画幅的四张图。从底到顶叠加背景、猫、毛线球、标题，关掉标题即可得到无字画面。标题层保存为带透明通道的像素图，位置和尺寸由它在完整画幅内的像素决定。

- **默认展示合成图。** 点右上角「4 图层」打开浮层。列表顶部是标题，底部是客厅背景。每行显示缩略图、名称和眼睛，选中用浅底提示。铅笔可单击改名，前景可拖拽或用键盘调整顺序，背景固定在底层且可隐藏。显隐、重排、改名分别支持撤销。 [现有图层控件](../../web/src/components/canvas/canvas-image-layer-controls.tsx)
- **需要连线时展开。** 点「展开到画布」显示同组的单层图片节点，可单独连接给下游节点。画布上卡片的排布和组内像素位置分别保存。透明棋盘格用于预览，下载的单层 PNG 保留全幅和 Alpha。合成 PNG 导出当前可见堆叠。「另存前景素材」复用透明边界裁切。 [图层节点渲染](../../web/src/pages/canvas/use-canvas-render-model.ts) · [图层素材提取](../../web/src/pages/canvas/use-canvas-image-layer-materials.ts)

## 实施与验收

| 顺序 | 交付和通过条件 |
| --- | --- |
| 1. 直出试跑 | 用目标渠道跑 Google 四层 2K 纯文本示例，保存去敏回包与各层样本。确认一次调用、多张 PNG、真实 Alpha、传输体积和耗时。用叠图核对标题、半透明物体和前景遮挡，再扩展到横竖比例和备选层数。每个开放的参考图组合也使用实际请求验证。 |
| 2. 主链路 | 接通后台开关、报价与路由、图片提示词面板、原生结果回填。覆盖其他模型、仅开通一个操作、配置关闭、混合渠道、伪造规格、刷新与重复回填、异常回包、显隐重排及单层和合成导出。用真实画布验证明暗主题、窄面板和放大模式。 |
| 3. 拆分已有图 | 验证 fal 的 3、4、6 层回包、对象存储源图可达与原始比例。复用图层组和报价逻辑。用遮挡、细节和文字场景对照源图，检查补画区域及主体位置。 |
| 4. 分层 SVG | 独立声明能力和报价。先交付 SVG 下载与 PNG 预览，保存原始文件。根据样本验证元素树、文字、`viewBox`、`defs` 与变换后，再确定哪些元素能在画布中编辑。 |

当前依据是 Google 公开示例与协议文档、fal 接口、HyCanvas 源码及影策调用链。目标渠道的真实回包、报价和产品页面交互待实施验收。
