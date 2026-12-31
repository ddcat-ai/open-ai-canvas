# {{NAME}}

## 接口

AutoDL.Art 将 ComfyUI 工作流包装为异步任务接口。创建任务使用 `POST /api/v1/comfyui/comfyui_workflow/{workflow_id}`，宿主运行时模板为 `/api/v1/comfyui/comfyui_workflow/{model}`；查询结果使用 `GET /api/v1/comfyui/comfyui_workflow/result/{task_id}`，宿主运行时模板为 `/api/v1/comfyui/comfyui_workflow/result/{task_id}`。`workflow_id` 由模型字段传入，不能把它写死在渠道地址中。创建接口只返回任务标识，宿主负责按照统一任务生命周期轮询。

## 模型

AutoDL 的模型选择对应 ComfyUI 工作流 ID。不同工作流可以声明不同参数，插件清单中的工作流贡献负责描述参数、默认值和画布能力。当前内置示例使用 `minimax_h3_lightx2v_no_pic`，表示 MiniMax H3 文生视频工作流；另已内置 `minimax_h3_z0901` 文生视频、`minimax_h3_z0902` 六图生视频与 `minimax_h3_z0903` 六图三音频生视频。未在清单中声明的工作流 ID 原样透传：清单 `*` 工作流提供默认分辨率预设（480p竖、768p竖、960p竖、480p横、768p横、960p横，默认 768p竖），创建请求按通用映射把全部图片编号为 `ref_image_N`、音频编号为 `ref_audio_N`，上线新工作流无需更新插件。

## 参数

短剧制作按工作流声明核对参考图。ZM U30、U24、U08、Z0902、Z0903 与官方 INT8 极速版（`minimax_h3_adl_int8`、`minimax_h3_adl_int8_1080p`）将 `ref_image_0` 起的连续图片字段对应到提示词里的 `@图片1` 起的编号。U30 与 `minimax_h3_adl_int8` 支持最多 9 张参考图片和 3 段音频，`minimax_h3_adl_int8_1080p` 支持最多 7 张参考图片和 3 段音频，图片与音频分别编号。工作流没有声明编号规则时，短剧预演提示具体工作流。

请求体为 JSON。常用字段包括 `prompt`、`duration` 和 `resolution`；实际工作流可以扩展自己的参数 schema。工作流声明的分辨率选项属于供应商枚举，画布必须保留其完整值，例如 `768p竖`、`768p横`，插件仅在发送前统一转换为小写，不在宿主中增加 AutoDL 专用归一化。状态返回值位于 `data.status`，任务 ID 位于 `data.task_id`，成功结果位于 `data.results`。结果数组中的地址是短期 URL，成功后必须立即由宿主下载到宿主资源存储，不能把临时地址直接写入画布长期数据。

## 鉴权

使用 AutoDL 令牌作为 `Authorization` 请求头。令牌应配置在渠道密钥存储中，只由后端出站请求读取，不进入插件 Manifest、浏览器 URL、日志或持久任务正文。Token 分组应选择 AutoDL 的 ComfyUI 分组。

## 状态与结果

`QUEUED` 映射为排队，`RUNNING` 映射为处理中，`SUCCESS` 映射为成功，`FAILED` 映射为失败。成功但没有 `data.results` 时，宿主应返回真实错误而不是生成空节点。视频结果由宿主读取 MIME、下载并保存，用户界面只消费已保存资源。

## 官方

- [AutoDL ComfyUI API](https://autodl.art/docs/comfyui_api/)
- [AutoDL Token 管理](https://autodl.art/large-model/tokens)

{{CONTRACT}}
