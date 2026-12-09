# 已移出的叶子域
搬移日期：2026-12-05
来源路径：
- backend/internal/poselibrary
- backend/internal/inspirations
- backend/internal/app/pose_library_bridge.go
- backend/internal/app/inspiration_feed_bridge.go
- backend/internal/service/aliases_pose_library.go
- backend/internal/service/aliases_inspiration_feed.go
- backend/internal/handler/pose_library.go
- backend/internal/handler/inspiration_feed.go
回滚方式：git revert 票 01-10 的提交（包、bridge、别名、handler、路由注册同 commit 移除）

## 旧 pi 执行进程退役（2026-12-05）
来源路径：
- backend/agent-runtime/pi/（agent-runtime.mjs、package.json、package-lock.json、3 个 .test.mjs；node_modules 为未跟踪目录，已一并删除）
- backend/internal/agent/runtime/ 的 `RuntimeDir()` 与 `CANVAS_PI_RUNTIME_DIR` 探测、注册表 `pi` 键
- backend/internal/agent/dramagon/runtime.mjs 的 pi 形状 adapter（含 permissions.pause 合成审批行为）
- backend/internal/app/cloud_agent_runtime_e2e_test.go、cloud_agent_runtime_live_regressions_test.go（断言 pi 全环路的桥接模型/工具回归，随 pi 退役删除）
- 引用清理：backend/Dockerfile（pi-runtime-deps 阶段与 COPY）、.devcontainer/{devcontainer.json,setup-toolchain.sh,Dockerfile}、.github/workflows/quality.yml（pi npm ci 与 pi node --test 步骤）、docs（agent-runtime.mdx、code-map.mdx）

退役后状态：`internal/agent/runtime` 的 runtimeRegistry 只登记 dramagon（runtime.mjs），
`defaultRuntime = "dramagon"`；dramagon 宿主的 adapter 注册表只剩 dsh。治理层
`cloud_agent_pi_bridge.go` / `cloud_agent_pi_model.go` / `cloud_agent_pi_runtime.go`
（文件名带 pi 但职责是任务治理与桥契约）与远程客户端 `yingceagent/` 不在本次退役范围。
回滚方式：git revert 本次退役提交。
