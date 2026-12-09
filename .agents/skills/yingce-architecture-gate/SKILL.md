---
name: yingce-architecture-gate
description: >-
  影策架构门禁的联动纪律:新建/删除 internal 一级包、改共享 DTO 字段类型、消除门禁豁免时,
  必须同步哪些文件,否则门禁从绿转红或编译失败。
  触发词:架构门禁、baseline.json、domains 段、allowance、stale_baseline、新建包、删包、DTO 字段类型。
---

# 影策架构门禁联动纪律

门禁在 `backend/internal/agent/architecture/`（`ast.go` 判据 + `baseline.json` 登记 + `baseline_test.go` 断言）。
它有**三条会咬人的联动**：漏了任何一条，门禁或编译会红，而红的原因不在你改的文件里。

## 三条铁律

### 1. 新建 / 删除 `backend/internal/` 的一级包 → 必须同步 `baseline.json` 的 `domains` 段

`CheckDomainRegistry` 要求每个 `internal` 顶层目录被至少一条 `domains` 条目认领
（`package` 等于 `internal/<dir>` 或以其 `internal/<dir>/` 开头），且该目录**直接含 `.go` 文件**。

- **新建包** → 在 `domains` 追加一条（`{"domain","package","kind","evidence"}`），否则报
  `domains:uncovered:<dir>`。
- **删除包** → 从 `domains` 删掉对应条目，否则报 `domains:<pkg>`（包目录不存在）。
- **纯容器目录**（自身无 `.go`，如 `internal/agent`、`internal/integrations`）→ `package` 要写
  **子包**（`internal/agent/runtime`），前缀匹配会认领顶层目录。
- `_` / `.` 开头的目录（如 `internal/_detached`）→ 门禁已跳过，**不要**登记。
- **人读副本** `.planning/domain-registry.md` 要同步（它被 `.git/info/exclude` 排除，不入库，
  但会漂移——本会话实测它滞后于 `baseline.json` 两次）。

**判据**：`python -c "import json;d=json.load(open('backend/internal/agent/architecture/baseline.json',encoding='utf-8'));print(len(d['domains']),len(d['allowances']))"`

### 2. 消除门禁豁免 → 必须同步删 `baseline.json` 的 `allowances` 对应行

门禁有**棘轮语义**（`Check()`）：
- 豁免的 ID 本次没匹配到任何 finding → 报 `Rule: stale_baseline`（`remove resolved baseline allowance`）
- `Value < Max` → 报 `stale_baseline`（`lower the existing baseline to the improved value`）

所以**只改代码不删豁免行 = 门禁从绿转红**。消除 `untyped_protocol_map` 时：
1. 改字段类型（`map[string]any` → `json.RawMessage` 或 typed DTO）
2. 跑门禁看还剩几条 `stale_baseline`
3. 从 `allowances` 删掉已消除的
4. **传递性豁免会自动消失**（如 `signature:Run` 因字段类型化而不再暴露 untyped map）——也要删
5. **允许的根治手段**：`json.RawMessage` 满足判据（`containsUntypedMap` 对非 MapType 返回 false）；
   值是 Go 侧构造的 map/slice 时，在构造点 `json.Marshal` 后落 RawMessage，
   序列化结果与直接 marshal map **逐字节相同**（实测验证过）

### 2.5 删域的波及面是双向的（本会话实测漏了前端）

删一个域 = **三处一起扫**，只扫后端会留孤儿：
1. 后端包（`git rm -r internal/<pkg>`）
2. 后端路由（`handler/` 注册 + `api.go` 分组函数）
3. **前端路由与 API 调用**（`web/src/router.tsx` 的注册、`services/api/<域>.ts` 的调用）
   ——本会话删 pose/inspiration 后端后，`router.tsx` 仍注册 `/admin/pose-library`，
   前端 12 个调用指向已删端点，默认档位下打开即 404（独立验收抓出的 BLOCKER）。

删完后判据：`rg "<域关键词>" backend/ web/src/` 归零或只剩有意保留（`_detached` 记录、
档位 key、无关字符串字面量）。

### 2.6 装配点的默认值必须对照档位需求

为测试兼容做的「惰性默认注册全部域钩子」会让档位关闭的域钩子体仍执行——
测试兼容的代价是「档位关闭 = 不装配」被违反。判据：`rg "ModuleEnabled" <装配文件>`，
装配点（钩子注册、Worker 启动、路由注册、播种）必须逐个过档位判断；
缺省回退值必须与档位语义对齐（缺省 = full 档位行为，**不是**绕过档位的后门）。

### 3. 改共享 DTO 的字段类型 → 扫全部构造点（生产代码 + 各包测试）

`agentruntime.ProcessRequest` 被多包构造。改它的字段类型后，编译错误会散落在别处：
- `backend/internal/agent/runtime/{runtime_test.go,directories_test.go}`
- `backend/internal/app/cloud_agent_run_config_wiring_test.go`
- `backend/internal/agent/yingceagent/client_test.go` ← **最容易漏**（跨包）

**判据**：`go build ./...` 只查生产代码，**必须再跑 `go vet ./internal/...`**（含测试文件）
或 `go test -count=1 ./... ` 的编译阶段。

## 判据速查

| 症状 | 根因 | 修法 |
|---|---|---|
| `domains:uncovered:<dir>` | 新建了一级包没登记 | `domains` 追加条目 |
| `domains:<pkg>`（包不存在） | 删了包没删登记 | `domains` 删条目 |
| `stale_baseline: remove resolved baseline allowance` | 豁免已消除但行还在 | `allowances` 删行 |
| 某包测试 `build failed` 但生产代码绿 | 共享 DTO 字段类型变了 | 扫全部构造点（含跨包测试） |
| `file_lines` / `function_lines` / `complexity` 超限 | 单文件 >600 行 / 函数 >120 行 / 圈复杂度 >20 | 按职责拆文件（本会话 `supervisor.go` 671 行拆出 `termination.go`） |

## 硬约束

- **不许改** `ast.go` 的判据本身来「让门禁过」——除非是修正判据的**语义错误**
  （本会话唯一一次：跳过 `_`/`.` 开头目录，因为 Go toolchain 规范上就忽略它们、
  永远不可能是包目录；改后用反例验证门禁仍能抓未登记的正常目录）。
- 门禁改动必须配**反例验证**：造一个真实违规（未登记的正常目录），确认门禁仍报。
- `baseline.json` 的 `version` 必须是 1，`allowances` 的 `max` ≥ 1、`reason` 非空、ID 不重复。

## 与其它技能的边界

- `pyramid-orchestration`（全局）：派活结构与批量验证——门禁是它的「末波门禁」之一。
- 本技能是**项目专属**（含仓库路径与门禁 specifics），按全局规则放项目内 `.agents/skills/` 随仓库走。
