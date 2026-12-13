# 画布双模式迁移实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 落实 `docs/design/canvas-transfer-design.md`，提供轻量／完整包及新建／合并导入。

**Architecture:** `canvastransfer` 负责包合同、依赖与身份重写，组合根注入资源访问、容量和画布提交。账号 Resource 与平台文件对象解耦；全部导入通过服务端事务与持久化幂等会话完成。

**Tech Stack:** Go、GORM、Gin、React、TypeScript、Bun、现有 ZIP／上传／画布 operations。

工作区已是外部管理的 detached linked worktree；保留开始实施前的导出反馈修复，不推送或部署。

实施进展：五部分代码已写入当前工作区，前端类型检查、lint 和 11 项专项通过；Go 快照、仓库、数据库、资源与 app 迁移生命周期专项通过。下方勾选作为整体验收门槛保留，真实浏览器跨账号／跨实例、大视频与 PostgreSQL 并发尚未覆盖，不能据专项通过将完整验收勾完。

## Task 1：文件对象与删除保护

文件：`backend/internal/model/models_project.go`、新增 `models_canvas_transfer.go`／`repository/resource_object.go`、资源访问／删除／容量／迁移及相邻测试。

- [ ] 先写跨账号引用、最后一个引用回收、旧资源映射和容量去重的失败测试。
- [ ] 为平台托管 Resource 绑定稳定 ObjectID；读文件依据对象原存储身份，用户身份仍验证逻辑资源。
- [ ] 事务保护对象领取与删除；导出包保留引用进入实际物理删除校验。
- [ ] 用 `go test ./internal/repository ./internal/database` 及资源专项验证后审查。

## Task 2：快照和包合同

文件：新增 `backend/internal/canvastransfer/{types,snapshot,rewrite,archive}.go` 及专项测试。

- [ ] 编写含同资产多节点、历史版本、角色依赖、时间线及重名身份的测试。
- [ ] 定义 format、schemaVersion、mode、内部领取票据和 portable 清单。
- [ ] 遍历显式依赖闭包，冻结实际引用版本，拒绝不可转交或遗漏的依赖。
- [ ] 实现路径／大小／摘要校验和按字段重写 ID，清除任务、密钥和源账号绑定。
- [ ] `go test ./internal/canvastransfer` 验证。

## Task 3：服务端导出与导入会话

文件：新增 `backend/internal/app/canvas_transfer*.go`、`repository/canvas_transfer.go`、`handler/canvas_transfer.go`、`service/aliases_canvas_transfer.go`；数据库迁移及权限／容量专项。

- [ ] 测试无凭证、错实例、过期、关闭、幂等、并发目标变化与提交取消竞争。
- [ ] 注册 `/canvas-transfers/exports`、`/canvas-transfers/imports` 及状态／文件／提交／取消接口。
- [ ] 实例身份使用数据库持久化随机标识，票据使用加密随机值且仅存摘要。
- [ ] 轻量仅复用平台文件；portable 文件进入当前用户的暂存会话，验证全部依赖后原子发布。
- [ ] 提交同时建立接收方资产、版本、资源和画布，合并通过画布 operations 校验 revision／租约。
- [ ] 服务端重试返回同一映射，关闭包与提交在事务内裁决，失败不降级为本地成功。
- [ ] 运行跨账号／跨实例与权限专项并审查。

## Task 4：前端统一入口

文件：新增 `web/src/services/api/canvas-transfer.ts`、画布迁移弹窗／hook；修改三处导出入口、画布列表和真实编辑器导入入口。

- [ ] 类型与 `http` 合同先行，前端不直接给别人资源 ID 赋权。
- [ ] 模式选择、文件预检、目标选择、进度、取消及恢复均连真实 API。
- [ ] 替换原来大段浏览器写库导入，保留旧 ZIP 识别并进入新服务端流程。
- [ ] 合并成功刷新画布且不覆盖未提交编辑；一次导入对应一次撤销组。
- [ ] Bun 专项与 `bun run typecheck`，可用时真实页面验收。

## Task 5：整合审查与文档

- [ ] 按设计第 11 节逐条检查证据，不把未验证功能记为已完成。
- [ ] 更新数据库、HTTP API、资源存储、代码地图、功能清单和待测试文档。
- [ ] 只格式化改动文件，检查密钥／临时调试内容和最终 diff。
- [ ] 运行最终专项与需要的集成测试，记录尚未覆盖的真实部署路径。

该计划持续记录实际进展；阶段完成不等于整项完成。代码提交按可审查单元组织，不执行推送或部署。
