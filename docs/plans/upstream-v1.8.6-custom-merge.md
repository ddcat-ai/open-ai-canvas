# v1.8.6 二开合并记录

## 基线与范围

- 上游正式版本：`v1.8.6`，提交 `f33c39c0dfd8853f2b2c89c7dee15028ef54bb4e`。
- 合并前二开提交：`9fdf7411b87b48db11e154caf6a8a97dce41d7ce`；未发布的 MiMo、电商爆款视频及关联界面改动保存为快照 `e7f55d4c` 后参与三方合并。
- 分发版本：`1.8.6-custom.1`。`VERSION` 按源码部署脚本合同保留上游标签，实际二开身份来自 `SOURCE_RELEASE.json`。
- 原工作区保持原状，合并在独立工作树的 `merge/upstream-latest-20261117` 分支进行。此记录描述源码集成，不代表已部署生产。

## 保留及采用上游的原则

保留订阅套餐与周期额度、提前体验、充值加赠与积分过期、邀请奖励提现、协议同意、短信认证风控、存储商品、自定义品牌及积分页面；保留电商视频替换、恢复、素材时长分段、提示词隐私、万相双路协议及独立音视频预算；保留 MiMo 七模型协议与真实宿主适配、爆款视频草稿和恢复。

上游已修复的登录弹窗上下文、跨标签账号缓存隔离、画布右键菜单、缩放抓取点、Esc 浮层处理、新画布 Agent 初次保存问题采用上游实现。上游分镜编辑器替代旧内嵌组件，已覆盖旧时长输入 `suffix` 修复，不重复维护两套编辑器。

钱包采用上游订单聚合与继续付款/关单流程，同时保留二开订阅、充值加赠、自定义充值及业务流水类型。上游 Turnstile 与二开短信风控/邀请码/协议同意处理不同边界，需共同生效。上游 GIF/Seedream 响应适配与 MiMo 递归文本归一属于独立修改，均保留。

电商技能保留最小业务使用入口：`GET /api/ecommerce/skills/options` 只返回本人拥有或已安装的启用技能元数据；电商规划从已校验归属的项目读取持久化技能选择，爆款视频脚本复用相同授权解析。正文仅在服务端注入，任务详情和列表投影隐藏执行提示词。通用技能库、安装管理与原正文接口继续限制管理员。该保护不等同于保证外部模型绝不会在生成文本中复述输入。

## 数据库

本地主账本已有 1–108 的迁移身份、名称与校验和保持不变。上游本轮 101–105 按顺序映射为本地 109–113；接入上游新增的 `yingce_schema_migrations` 第二账本 1–4。健康检查需同时确认两个账本就绪。生产升级前仍需数据库备份与隔离迁移演练。

## 验证状态

### 已通过

- 最终前端 `bun run build`（包含 TypeScript 检查与 Vite 生产构建）；UI 规则 `bun run lint`。
- 后端全部包编译 `go test ./... -run '^$'`。
- 数据库与 SQLite→PostgreSQL 迁移工具测试；覆盖既有迁移身份不变、108→113 与第二账本 1–4、幂等及校验和篡改拒绝。此处不代表真实 PostgreSQL 演练。
- Protocol 全包、认证全包、画布全包、Skills 全包（5.609 秒）、Repository 全包（8.615 秒）；短信 Handler/OpenAPI 专项；Gmail 并发专项连续三次复验。认证前端专项 23 项、电商技能前端专项 14 项、钱包及支付前端专项 23 项。
- 画布分镜组件实际 harness 17 项；组件包装及模型价格专项 13 项。
- App 的 MiMo/万相/爆款视频/视频处理/提前体验/订阅筛选专项（114.257 秒），以及电商技能注入、任务详情/列表提示词隐私、钱包文案专项。
- Agent 工具 schema/golden 专项：38 个工具、45,809 字节，保持 46,000 预算及二开视频分析工具；创建任务并发计费/回滚专项。
- 源码分发、版本识别和升级脚本 Python 测试共 59 项。

### 全量结果与修复

`go test ./...` 已执行，但未全量通过。App 包有 2,063 个测试并耗尽默认 10 分钟；超时时正在执行的并发创建测试独立复验通过，不能据此认定死锁。已按本次改动补充上述专项，但未声称完成全部 App 测试。

本轮同时修正测试合同和跨平台 fixture：订阅测试传入上游新增的有效 Agent 并发额度，并按聚合账单检查金额；画布、邮箱并发与电商轮次测试关闭 SQLite 连接后再清理临时库。内置 Python 文件哈希及工具 golden 的失败来自 Windows CRLF 转换，新增精确 LF 属性并恢复与原始 blob 一致的内容，未修改预期哈希或删除断言。短信 OpenAPI 补齐现有二开接口规范。

### 未覆盖与环境限制

- 上游 Agent runtime 使用 POSIX 私有目录与所有者检查，Windows 文件模式不能表达其要求；runtime/远程 Agent 及五个 App 实际 runtime 回合测试因此失败。相关生产实现与上游一致，未放宽安全检查。该限制也影响 Windows 实际 Agent 执行，不能仅当作测试失败。
- 上游 Host Updater 的 `0640` 文件模式测试在 Windows 返回合成的 `0666` 而失败；本分发仍关闭官方 Host Updater，未修改其权限要求。
- 本机无可用 Linux/WSL/Docker 环境，因此未完成上述 Linux 补验。未进行真实 PostgreSQL/Redis 集成、浏览器完整流程、真实支付或供应商生成验收。
- 未执行付费模型调用、推送、生产安装或生产迁移；原工作区与生产保持原状。

Linux 补验须安装项目要求的 Go、Node 与 Agent runtime 依赖，并确认测试实际执行而非因缺 Node 跳过：

```bash
cd backend
TMPDIR=/tmp go test -count=1 -timeout=120s -v ./internal/agent/runtime ./internal/agent/yingceagent
TMPDIR=/tmp go test -count=1 -timeout=180s -v ./internal/app -run '^(TestCloudAgentRuntimeCompletesToolRoundTrip|TestCloudAgentRuntimeApprovalWriteRoundTrip|TestCloudAgentLiveRecallLessonsStreamingRoundTrip|TestCloudAgentLiveRetriesTransientUpstreamFailure|TestCloudAgentLiveDoesNotRetryRejectedRequest)$'
go test -count=1 ./internal/hostupdate -run '^TestSetEnvValuePreservesOtherSettings$'
```

完整 App 回归应按仓库 CI 的四片策略执行。推送前还须按仓库约定运行 `bun scripts/verify-before-push.mjs`，本次未推送。
