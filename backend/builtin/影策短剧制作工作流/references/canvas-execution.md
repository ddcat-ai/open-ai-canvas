# 影策画布执行

本文件只描述影策 Agent 的真实执行合同。工具参数、节点类型和字段以当前能力返回为准；技能正文不能授权未注册工具、任意 metadata、外部媒体 URL 或绕过任务/审批链路的调用。

## 真实工具

### 读取

- `canvas_get_state`：读取项目、节点、连线、快照和关联任务。
- `canvas_read_text`：读取文本、Markdown 或上传 TXT/Markdown 文件正文；支持资源 URL 文件节点的服务端授权读取和分页，不要求用户复制粘贴。
- `canvas_list_node_types`：读取可创建节点类型、连接约束和生成模式。
- `canvas_read_storyboard` 分页读取 `storyboard.rows`，返回稳定的 `rowId`、编辑镜头文本用的 `nodeSnapshotHash` 和跨节点绑定用的 `canvasSnapshotHash`。
- `canvas_read_batch_table`：读取批量创作表的真实行和配置。
- `model_list`：按模式和实际参考节点查询可用模型、能力和价格。
- `task_get`：查询当前用户任务状态。
- `skill_search`、`skill_read_file`：读取已安装技能的正文和引用文件。

### 写入

- `canvas_apply_ops`：新增合法节点、更新允许字段、建立合法引用边；一次最多 20 项，必须带最新 `snapshotHash`。
- `canvas_create_character`：用已验收、已就绪的三视图图片（可加参考音频）创建角色卡，写入角色库并放置角色卡节点；不用文本节点冒充角色卡。
- `canvas_create_storyboard` 创建有真实镜头行的 `script` 节点，行示例见 `artifact-schemas.md`。
- `canvas_edit_storyboard` 的 `append/update/remove` 使用节点快照。`bind_assets/bind_outputs` 关联真实资产或输出节点，使用画布快照。每次填入对应的 `snapshotHash`，`append` 以外的这些操作还需真实 `rowId`。
- `canvas_build_board` 按分镜搭建看板和占位节点，回执中的节点 ID 可供后续逐镜或批量生成使用。
- `canvas_edit_batch_table`：只修改批量计划，不提交生成任务。
- `canvas_arrange_nodes`：只整理坐标，不创建、删除或连线。
- 单镜 `generate_media` 准备草稿和报价，用户批准后提交任务。批量生成先对同一组节点运行 `canvas_preflight`，再通过 `generate_media_batch` 申请批次审批。
- `image_annotation_render`、`image_layer_split`：仅在当前能力和用户目标确实需要时使用。
- `plan_update`、`ask_user`：更新可见计划或询问一个必须由用户决定的问题。

## 标准执行链

1. `canvas_get_state`，确认当前项目、已有内容、快照、关联任务和当前采用版本。文本或文件节点只显示资源链接时，立即用 `canvas_read_text` 读取正文并记录范围，不把链接当作正文。
2. `canvas_list_node_types`，确认文本、分镜及媒体节点类型和字段。
3. 写入/复用输入文稿与剧情事实账本，完成剧本和镜头拆解草案。草分镜用于估算镜头、提炼资产，显式标记“草案，不可投产”。
4. 先确认共享风格基底，再建立角色、服装、场景、关键道具/武器资产台账；按 `assets.md` 生成/登记参考，回读真实资源并完成验收、确认和版本锁定。核心角色验收后用 `canvas_create_character` 建角色卡并回读引用状态（见 `character-cards.md`）。音色参考只有用户选择时才准备。
5. 检查投产门槛：必需资产均已锁定、无未解决冲突，风格基底已记录。未通过则停止于资产/草案阶段，不创建制作版分镜，不提交媒体任务。
6. 用 `canvas_create_storyboard` 写入各镜头的画面、时长及本镜需要的表演、光线、运动或对白字段。已有分镜从 `canvas_read_storyboard` 开始，按页定位目标行。
7. 用目标行 `rowId` 和真实资产节点 ID 调用 `bind_assets`。需要整板时用 `canvas_build_board`；只处理一镜时，复用该行已有的空闲图片或视频草稿。如果该行缺输出，则创建需要的空白节点，用 `bind_outputs` 把它挂到目标行。每次绑定前回读画布快照，完成后核对该行的资产与输出。
8. 只要求改词、绑资产或搭看板时，到相应步骤交付。用户要求生成时，先精读参考节点，图像检查 `outputReference.ready`，角色形象检查 `character.imageReference.ready`。按本次实际参考调用 `model_list`。
9. 单镜关键帧使用 `generate_media`，传 `mode=image`、完整 `prompt`、该行空闲图片输出的 `nodeId`、模型选择和有序的 `referenceNodeIds`。批量时将占位节点作为 `items`，带模型做 `canvas_preflight`。需要先试一条时，为 `generate_media_batch` 设置 `canary=true`。图片、视频分批，依赖关键帧的视频应等图片成功且资源就绪后再准备。媒体 `@图片N`、`@视频N`、`@音频N` 分别按实际输入顺序计数。
10. 审批回执可核对目标、输入和报价。批准提交后，用 `task_get` 核对任务并回读目标行与产物，记录画面、声音和接戏的实际验收范围。

草分镜不是视频生成授权，也不是资产门槛豁免。即使用户催促直接生成，仍要说明缺失资产会造成的跨镜/跨集一致性风险；只有用户明确要求带风险继续且该动作符合系统权限与平台规则时，才按明确范围执行，并将结果标记为未锁定资产条件下的试片，不得宣称可连续交付。

## 禁止事项

- 不调用没有出现在当前能力清单中的函数。
- 不直接写画布 JSON，不伪造节点 ID，不把文本内容当作已生成媒体。
- 不向生成接口传外部 URL、Cookie、密钥或未验证资源。
- 不用节点标题、文件名或 `generating` 状态宣称视频完成。
- 不覆盖已有任务或已有采用结果；重试必须是用户明确的新授权。
- 不把连线当作审批、分镜阶段或采用证明。
- 媒体生成使用本轮提供的单镜或批量生成工具。

## 影策后端接口边界

浏览器只通过登录态的影策后端运行 Agent：创建运行使用 `POST /api/agent/runs`，续轮使用 `POST /api/agent/runs/:id/messages`，事件使用 `GET /api/agent/runs/:id/events`，审批使用对应的 approval decision 接口。技能不直接访问模型供应商、画布数据库或第三方 API。
