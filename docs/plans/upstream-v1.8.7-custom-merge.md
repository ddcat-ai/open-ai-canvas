# v1.8.7 二开合并记录

## 基线与范围

- 上游正式版本：`v1.8.7`，标签指向提交 `6e82753ea92245f303b7517bd2392540d8684b23`（含发布后测试提交 `6e82753e`）。
- 合并前二开提交：`d51c9175`（分支 `merge/upstream-latest-20261117`）；上游新增 11 个提交，从 `06905fe6` 到 `6e82753e`。
- 分发版本：`1.8.7-custom.1`。`VERSION` 按源码部署脚本合同保留上游标签 `v1.8.7`（`scripts/server-release-info.py` 强制与 `SOURCE_RELEASE.json.upstreamTag` 一致），实际二开身份为 `SOURCE_RELEASE.json.version`。
- 合并方式：`git merge --no-ff origin/main`，逐文件解决冲突，未整树采用 ours/theirs。未推送、未部署生产，原生产与工作区状态不受影响。

## 上游提交清单

| 提交 | 内容 |
| --- | --- |
| `c765cd4a` | 短剧道具参考图提示词可在作品设置里修改（#1084） |
| `e6163e9c` | 单段生成视频不再顺带确认整集（#1085） |
| `065a12dd` | 视频参考：全能参考 vs 首尾帧、短剧多图协议校验（协议 `video_references` 合同） |
| `5c0ad65d` | 团队空间：成员权限、积分结算、共享素材版本迁移（迁移 106–108） |
| `5cad0f9b` | 团队工作台：空间切换、邀请、额度明细、素材共享 |
| `8c0fc030` | 画布助手历史检索、分步工作记录、问卷回执 |
| `43f12daa` | 制作台分镜封面按需加载、渠道模型列表摘要 |
| `042d66b9` | 画布交互：长拖缩放、工具栏整合、生成节点命名、提示词面板重构 |
| `9fe5a536` | 文档：团队空间/视频参考/画布交互 |
| `f4011353` | 发布 v1.8.7（VERSION/CHANGELOG） |
| `6e82753e` | 测试隔离与回归断言校准 |

## 重叠分析与处理

| 上游改动 | 本分支既有实现 | 判定与处理 |
| --- | --- | --- |
| `042d66b9` 画布提示词面板重构（尺寸常量、`hasShelf`、`canPickReferences`、放大编辑） | `4739fd48` 等提交的紧凑编辑区常量（72/200/130）与字号联动（`fontSize` 传入估高/边界、切换字号重算） | **部分等价**：上游新版面板已包含字号偏好联动与紧凑化（160→104），同一问题按上游实现；移除本分支重复的紧凑常量与字号重算补丁，采用上游 104/280/168 与 `fontSize` 联动；保留本分支的 `hasCanvasImageContent` 图片内容识别（独立图片源判断）。相关测试边界断言同步为上游值。 |
| `042d66b9` 画布生成节点命名 | 本分支未实现同名逻辑 | 无重叠，采用上游 |
| `065a12dd` 视频参考协议（`protocol/video_references.go`、模型能力 `maxImagesFor`、manifest `videoReferences`） | `a4d93d69` 原生视频媒体能力准入（`protocol/media_input.go`、`video_input_capability.go`：传输方式/MIME/size/时长预算） | **无重叠**（不同契约层）：上游声明“图片按哪种线上字段与上限发送”，本分支声明“宿主可接受的媒体输入能力与传输预算”；两者同时保留，`BuildCreate` 同时执行视频参考上限校验与文本媒体输入校验。 |
| `065a12dd` 短剧多图协议校验/`provider_drama_references` 重写 | 本分支未改这些文件（与 v1.8.6 基线一致） | 无重叠，采用上游 |
| `e6163e9c` 单段生成不确认整集 | 本分支无等价补丁 | 无重叠，采用上游 |
| `c765cd4a` 道具参考图提示词可改 | 本分支无等价补丁（此前仅有道具参考图生成/绑定） | 无重叠，采用上游 |
| `8c0fc030` 画布助手历史检索/分步记录 | `a0478ab3`/`e0e38ee8` 窄面板工具条重排、模型选择器防挤压 | **部分等价**：上游新 composer 结构以 `.agent-composer-submit > .w-full` 与 `@container (max-width: 519px)` 实现窄面板控件收起；按上游实现归并，删除本分支重复的 620/419 容器查询与 `agent-composer-selection > .w-full` 死规则；保留本分支“窄面板隐藏上下文环、发送键收成图标”的既有视觉规则（上游未覆盖）。 |
| `43f12daa` 制作台封面按需加载 | 本分支相关页面未改 | 无重叠，采用上游 |
| `5c0ad65d`/`5cad0f9b` 团队空间/工作台 | 无团队实现；本分支有订阅/邀请/积分/钱包/顶栏定制 | 纯新增业务，但顶部导航、顶栏、钱包流水、侧栏、功能开放、`handler/api.go` 接线、`credit_accounts`/`billing_orders` 账务模型与本分支实现交叉：保留本分支订阅套餐、积分超市、邀请、钱包订单；接入上游团队账户/订单字段（`billing_account_id`、`account_id`、`uncapped_amount_microcredits`、团队锁与成员校验），`settleBillingFunds` 改为按 `billingAccountQuery` 定位账户，团队订单与个人套餐额度并存。 |
| `6e82753e` 测试隔离与断言校准 | 本分支同文件的定制契约测试 | **部分等价**（测试口径）：采用上游测试隔离设施（`teams-canvas-interaction.harness.tsx`），本分支既有画布/工作区断言保留并适配上游新结构。 |
| `f4011353` 发布 v1.8.7 | 本分支版本文件 | 采用上游 `VERSION=v1.8.7`、`CHANGELOG`，二开身份写入 `SOURCE_RELEASE.json`（`1.8.7-custom.1`）。 |

其他既有修复（画布冲突草稿恢复、同步按内容判等、上传跨账号隔离、SSE 归属 404、提示词字号、undici 7.30.2、维护页前端兜底、`web/public/images/video-guides` 四图、后台手机号列、Agent 历史额度/清理）与上游本轮改动无重叠或已由上游合并保留，逐一回归核对。

## 数据库迁移映射

本地账本 1–114 的编号、名称与校验和全部保持不变；上游 v1.8.7 新增迁移顺延为 115–117，名称与校验和沿用上游字符串：

| 本地版本 | 上游版本 | 名称 | 校验和 |
| --- | --- | --- | --- |
| 115 | 106 | `team_workspaces` | `sha256:team-workspaces-v106` |
| 116 | 107 | `company_workgroups` | `sha256:company-workgroups-v107` |
| 117 | 108 | `shared_workspace_content` | `sha256:shared-workspace-content-v108` |

`CurrentSchemaVersion` 更新为 117；官方素材扩展账本仍为 1–4。迁移测试更新：上游 `migration_team_test.go` 的公司/小组步骤改按 116 定位，`upstream_v186_migration_test.go` 状态断言改为 117，并新增 115–117 身份断言。生产升级仍需停写、备份数据库与 `.settings-key`、隔离演练后执行 `migrate-schema up` 与 `verify`，不得补造历史缺行。

## 冲突文件

合并共 31 个冲突路径，按类型：

- 后端：`database/migrations.go`、`protocol/{types,manifest,manifest_adapter}.go`、`app/{diagnostics_test,resource_delete}.go`、`handler/{api,openapi.yaml}`、`platform/feature_availability.go`、`repository/{finance_billing,wallet_history}.go`
- 前端：`canvas/{canvas-cloud-agent.css,canvas-node-prompt-panel.tsx}`、`feedback/topbar-feedback-button.tsx`、`layout/{language-menu,workspace-sidebar-nav,workspace-top-bar,workspace-wallet-history-row}.tsx`、`layout/workspace-wallet-topup.css`（本分支已删除，保留删除）、`pages/create/creation-recent-canvases.tsx`、`services/api/wallet.ts`、`styles/globals.css`、`test/canvas-prompt-preferences.test.ts`
- 文档：`docs/content/docs/backend/{backend-database,code-map,http-api}.mdx`、`docs/content/docs/overview/features.mdx`、`docs/content/docs/progress/pending-test.mdx`、`docs/index.md`
- 插件包：`plugin-packages/newapi-media-task-v1.yingce-plugin`、`newapi-media-task-v1/manifest.json`

## 插件包处理

`newapi-media-task-v1` 的“优先网关 `content_url`”二开修复原先直接改生成产物，本轮合并上游重生成后会被覆盖。处理：把该修复写回生成源 `plugin-packages/generate-catalog.mjs` 的 spec（`version 2.0.1`、`readmeIntro`、`response.videos` 增加 `content_url/contentUrl/data.content_url/data.contentUrl` 优先级），并用生成器重建该包与 `.yingce-plugin` 二进制；上游新增的 `videoReferences: input-media` 合同同时保留。其余插件包采用上游重生成结果。

## 验证状态

（由本轮实际执行结果补充，见交付说明：`go build ./...`、受影响后端包测试、前端 `bun tsc --noEmit`、受影响前端测试、`bun run lint`、`bun run build`。）

## 未覆盖与边界

- 未推送、未部署、未执行真实生产迁移；未进行真实浏览器、真实支付、真实供应商模型与外部对象存储验收。
- 团队空间功能默认关闭，需要管理员显式开启；其 PostgreSQL 迁移、并发账务与真实对象存储链路仍需在隔离环境演练。
- 上游团队迁移在事务中重建 `credit_accounts` 主键，生产升级前必须备份并演练；回滚需恢复匹配版本的数据库与 `resources` 数据卷。
