# 影策 · 文档权威层级与 AI 索引

本索引用于**防止不同 AI 模型与协作者在接手时因文档杂乱而失真**。查阅时严格按 **Tier 0 → Tier 1 → Tier 2 → Tier 3** 优先级采信，低层级文档绝不能覆盖高层级事实。

---

## Tier 0：终极真相（代码与自动化守卫）

- 实际代码与配置（`backend/`、`web/`、`yingce-agent/`、`docker-compose*.yml`）
- 后端分层静态守卫：`backend/internal/architecture_test.go`（`TestArchitectureLayering`）
- 推送前统一验证脚本：`scripts/verify-before-push.mjs`

---

## Tier 1：唯一权威规范（SSOT，接手必读）

| 文档 | 职责 |
| --- | --- |
| [AGENTS.md](../AGENTS.md) | AI 协作总纲、红线、部署边界与工作流入口 |
| [系统架构与分层规范](content/docs/backend/architecture.mdx) | 全栈拓扑、前后端分层铁律、核心横切契约与演进边界 |
| [工程与代码规范](content/docs/backend/coding-standards.mdx) | Go / TypeScript / SQL / 安全 / 测试规范、术语表与 AI 反模式清单 |
| [UI 设计系统规范](ui-design-system.md) | 视觉原则、三层 Token、动效与空态交互合同 |

---

## Tier 2：现行专题与事实文档（按需查阅）

### 后端与基础设施
- [本地开发](content/docs/backend/local-development.mdx)：宿主机启动、Compose 公网地址、SMTP 日志与本地转写
- [Agent 本地开发](AGENT_LOCAL_DEVELOPMENT.md)：Pi Agent 嵌入模式与独立 `yingce-agent` 联调
- [HTTP API 合同](content/docs/backend/http-api.mdx)：接口清单、信封格式、错误码与 SSE 约定
- [后端数据库](content/docs/backend/backend-database.mdx)：数据表结构、字段约束与迁移链
- [代码功能地图](content/docs/backend/code-map.mdx)：按业务模块快速定位前后端入口
- [协议插件与声明式适配](content/docs/backend/protocol-plugins.mdx) · [请求协议](content/docs/backend/request-protocols.mdx) · [官方视频协议](content/docs/backend/official-video-protocols.mdx)
- [渠道、模板与批量配置](content/docs/backend/channel-configuration.mdx) · [视频 Token 计费](content/docs/backend/video-token-billing.mdx) · [图片用量计费](content/docs/backend/image-usage-billing.mdx)
- [画布数据结构](content/docs/backend/canvas-data-structure.mdx) · [画布操作同步](content/docs/backend/canvas-operations-sync.mdx) · [任务稳定性](content/docs/backend/task-runtime-stability.mdx)
- [Agent MCP](content/docs/backend/agent-mcp.mdx) · [Agent Prompt 策略](content/docs/backend/agent-prompt-policy.mdx) · [画布 Agent 外观](content/docs/backend/canvas-agent-appearance.mdx)
- [电商 Agent 与知识库](content/docs/backend/ecommerce-agent.mdx) · [微信登录](content/docs/backend/wechat-login.mdx) · [技能策展](content/docs/backend/skill-curation.mdx)
- [AI 审美批改画布插件](content/docs/plugins/ai-art-critique.mdx) · [插件系统](content/docs/plugins/plugin-system.mdx) · [支付插件运行时](content/docs/plugins/payment-plugin-runtime.mdx)

### 部署、总览与进度
- [Docker 部署](content/docs/overview/docker.mdx)：默认服务器官方 Release + `docker-compose.deploy.yml` + Host Updater 方案
- [在线更新与安全回退](content/docs/backend/system-update.mdx)：受管部署条件、备份、迁移与回退
- [功能清单](content/docs/overview/features.mdx) · [工作台](content/docs/overview/workbench.mdx) · [快速开始](content/docs/overview/quick-start.mdx) · [本地连接与 CLI / Agent 接入](content/docs/overview/bridge-cli.mdx)
- [待办](content/docs/progress/todo.mdx) · [待测试](content/docs/progress/pending-test.mdx)（长日志按需检索，不整篇载入上下文）

---

## Tier 3：专项设计沉淀与架构决策（`docs/design/`、`docs/adr/`、`docs/plans/`）

> 以下文档记录特定子系统的设计合同或演进计划；引用前须核对当前代码实现，不得覆盖 Tier 0/1/2。

### 专项设计合同（`docs/design/`）
- [管理后台 UI 与布局规范](design/admin-ui-design-standard.md) · [管理后台 PC 视觉回归基线](design/admin-ui-visual-regression-baseline.md)
- [团队空间、积分划拨与素材共享](design/team-workspace-design.md)
- [资源访问与 OSS/CDN 分发架构重构](design/resource-delivery-architecture.md)
- [画布批量生成一致性治理](design/canvas-consistency-repair.mdx) · [画布节点可读性](design/canvas-node-visual-contrast.mdx) · [画布浮动控件](design/canvas-floating-controls.mdx)
- [站点及外观与皮肤主题设计合同](design/site-appearance-and-skins.mdx) · [UI 皮肤库架构设计](design/ui-skin-library.mdx) · [工作区外壳设计沉淀](design/workspace-shell-design.mdx)
- [用户诊断包设计](design/user-diagnostic-bundle.mdx) · [yingce-bridge 多设备本地执行架构](design/yingce-bridge-architecture.md)

### 现行架构决策（`docs/adr/`）与自研组件计划（`docs/plans/`）
- [ADR-0008：自研 UI 组件层与 AntD 替换](adr/0008-ui-component-layer-antd-replacement.md)（实施计划见 [ui-kit-rollout-plan.mdx](plans/ui-kit-rollout-plan.mdx)，组件规范见 [ui-design-system.mdx](plans/ui-design-system.mdx)）
- [ADR-0009：媒体产出模型与选用模型分开记录](adr/0009-produced-model-separate-from-selection.md)
- [ADR-0055：图片参数合同](adr/0055-image-parameter-contract.md)
