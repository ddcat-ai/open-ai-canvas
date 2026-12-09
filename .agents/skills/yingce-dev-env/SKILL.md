---
name: yingce-dev-env
description: >-
  影策本机与容器运行的踩坑清单:Git Bash 路径转换、docs 白名单、既存启动阻塞、
  cgo 缺失的绕行方式。触发词:devcontainer、起服务、docker run 路径、docs types:check、
  电商技能 panic、迁移 111、注册不了。
---

# 影策运行环境踩坑清单

宿主机 Windows 无 C 工具链（`CGO_ENABLED=0`，sqlite 驱动为 stub）→ **后端只能在容器里跑**。
容器内工具链完整（Go 1.25.14 / Node 24.22 / Bun 1.3.13 / gcc 13.3）。

## Git Bash 调 docker 的路径转换

Git Bash 会把 `/workspaces/...` 转成 `C:/Program Files/Git/workspaces/...`，docker run 直接报 <!-- doc-hygiene:allow -->
`working directory invalid`。**容器绝对路径参数一律加 `MSYS_NO_PATHCONV=1` 前缀**： <!-- doc-hygiene:allow -->

```bash
MSYS_NO_PATHCONV=1 docker exec yingce-dev bash -lc 'cd /workspaces/open-ai-canvas && ...'
MSYS_NO_PATHCONV=1 docker run -v "$(pwd -W):/workspaces/open-ai-canvas" ...
```

宿主侧路径用 `$(pwd -W)`（转 Windows 形态）不受影响。

## 起 dev 服务（容器形态，等价于 devcontainer）

1. 构建镜像：`docker build -f .devcontainer/Dockerfile -t yingce-devcontainer:local .`
2. 起容器：挂载工作区 + 五个 named volume（web/node_modules、pi/node_modules、
   go-mod、go-build、bun 缓存）+ 端口 3000/8080 + `--user vscode`
   + `CANVAS_BACKEND_DATA_DIR=<工作区>/.local/project-workbench-debug`
3. 装依赖：`bash .devcontainer/setup-toolchain.sh`（go mod 预热 + bun install + pi 依赖）
4. 起服务：`bash .devcontainer/dev.sh start`——后端 build 到 `~/.cache/yingce-server` 起 :8080，
   前端 vite 起 :3000；后端就绪探针是 `/api/openapi.yaml`

## 既存的启动阻塞（不是你的改动引起的，但会挡住服务）

- **电商技能许可 panic**：`internal/ecommerceskills/catalog.go` 的 `loadManagedCatalog`
  对 `licenses/<repo>.txt` 做 sha256 校验，不匹配直接 panic（`电商技能许可校验失败`），
  启动链 `EnsureBuiltinEcommerceKnowledge` 阻塞，后端静默退出（exit 0 无 ERROR 日志）。
  既存失败（phase 01 之前的 HEAD 同样 panic）。排查时先看这条，别当成自己的回归。
- **迁移 111 名称不一致**：既有开发库（`.local/project-workbench-debug`，146MB）记录的
  迁移 111 是旧名 `admin_assistant`，程序期望 `redeem_batch_limits_and_capability_pools`，
  后端启动即退（仅一行 WARN）。**验收用全新数据目录**（换 `CANVAS_BACKEND_DATA_DIR`），
  不动既有库；修库走 SESSION RULES 的「账本改写」规则，不让人手工改库。

## docs 目录的三个坑

- **docs 是白名单制**：`.gitignore` 有 `docs/content/docs/backend/*` 与 `overview/*` 排除规则
  + 逐文件 `!` 例外。**新建文档会被 `git add` 静默忽略**（不报错、不进提交）。
  新文档必须同时加 `!docs/content/docs/<层级>/<文件名>` 例外。
- **docs/ 没有 package.json**：`cd docs && bun run types:check` 跑不了（`Script not found`）。
  文档校验用静态检查替代（frontmatter 完整、mermaid 围栏配对、内部链接目标存在、禁词扫描）。
- 文档禁词自查：机器特定路径（盘符/家目录）、票号（NN-MM）、需求号（REQ-N）、决策号（D-N）、
  日期——人读文档一律不写，这些属于 `.planning/` 过程工件。

## cgo 缺失的验证绕行

- 宿主机跑不了后端测试 → **容器里跑**（gcc 13.3 可用）：
  `MSYS_NO_PATHCONV=1 docker exec yingce-dev bash -lc 'cd /workspaces/open-ai-canvas/backend && go test ./...'`
- 宿主机上判断回归 → **失败集合差分**（口径见全局 pyramid-orchestration 与本技能「多票并行」节）。

## 真机点验前先钉住「用户看的是哪个实例」（2026-12-08 实测）

本机同时跑两套：`yingce-dev`（发布 3000/8080）与 `yingce-personal`（发布 3001/8081，personal 档位产物）。
浏览器访问 3001 = 打 `yingce-personal`；**改错实例 = 查一个不存在的 bug**（定位三步与本轮故事见 references 实例 9）。

- **探测发生在后端进程所在的环境**：宿主 PATH 上的 CLI，后端跑在容器里就探测不到——「未安装」是那个实例的事实，不是代码的事实。
- **同一份数据目录不要两个后端同时开**：二进制会抢同一个 SQLite 文件。

## 回归还是噪音：用同一台机器跑旧提交对拍（2026-12-08 实测）

门禁偶发红，先判「是不是我引入的」再谈修：同一台宿主、`git worktree add /tmp/yingce-prev <改动前 sha>`
+ 软链 node_modules，跑改动前那个提交。**在容器里跑对拍**（本机宿主的 `ln` 不建真链接，是复制）。
对拍只跑单个测试文件、比的是红/红，检出行尾不影响运行时——**豁免「门禁必须 LF 检出」的要求**（无需重建 LF 克隆）。
判据与完整命令见 references 实例 10；本轮疑似回归用例在**改动前**同样超时 → 宿主速度问题，不是回归。

## 容器内进程管理两坑（实测）

- **`pkill -f <串>` 会自匹配杀掉自己所在的 bash**（命令行里含该串）——用字符类规避：
  `pkill -f "[y]ingce-server"`。
- **`docker exec`（非 -d）退出会杀掉容器内的后台子进程**——即使里面用了 nohup + `&`。构建后常驻启动必须用
  `docker exec -d yingce-dev bash -c '...'` 分离执行，然后用有上限的探活循环在宿主侧等就绪。

## 其他

- `bun --cwd web run <script>` **不可用**（bun 把 script 名当文件路径，只列脚本不执行）——
  必须 `cd web && bun run <script>`。
- devcontainer 的 `dev.sh` 用 `setsid` + PID 文件管理进程（日志 `.local/logs/`、PID `.local/run/`）；
  停止用 `dev.sh stop`，不要直接 kill（会留孤儿占 8080）。

## 验收门禁在 Windows 宿主上的正确跑法（2026-12-06 实测）

宿主工作区是 `core.autocrlf=true` 的 CRLF 检出，格式化与静态检查会把**内容一致**的文件报成不合法。
**门禁必须在 LF 检出里跑**（Linux CI 同口径）：容器里做一份独立 LF 检出（node_modules 用软链复用宿主的），
再在克隆里跑**仓库根的**门禁脚本。完整命令见 `references/yingce-acceptance.md` 的「门禁在宿主上的正确跑法」实例。

两个要点（踩过才知道）：
- **跑的是仓库根那份门禁脚本，不是技能目录里的封装**——技能里的命令带本机路径（容器名、盘符），换台机器未必成立；
  干净克隆里根本没有它，指过去必然 "No such file or directory"。
- 克隆自本地仓库时 `origin/main` 可能不存在，脚本按「相对 `origin/main` 的改动」挑检查 → 补一条
  `git update-ref refs/remotes/origin/main <合并基 sha>`，否则它拿不到基准。

噪音先分类再判定（**分类法见全局 `evidence-before-claim` 技能**）。影策的四类实例——行尾噪音（LF 复跑）、
平台专属（目标平台复跑）、cgo/sqlite stub（容器里跑）、环境产物差异（换基线对拍，只能证「非本次引入」证不了「非缺陷」）
——完整实例与数值见 references/yingce-acceptance.md。

## 判据脚本自己先要能跑（2026-12-07 实测）

本机 `bun` 在 PATH 上是 **npm shim**（没有 `bun.exe`），Node 不经 shell spawn 不了它 →
`execFileSync("bun", …)` 类判据脚本在这台机器上**从未真跑通过**（报「bun run build 失败」，实为 spawn 失败）。
逐候选实探能否 spawn 的配方见 references/yingce-acceptance.md 实例 7b。
**判据脚本在本平台跑不起来 → 该平台的判据从来没成立过。** 判据还必须**区分「没跑过」与「跑过且通过」**：环境门要真判、失败要非零退出、跑完要把被测系统还原（实例 13）。

## 多票并行与全量复跑（2026-12-07 实测，四条）

- 容器里的 `/workspaces/open-ai-canvas` 是**宿主 CRLF 工作树的挂载**，不是 LF 检出——在里面跑前端全量得到的是检出噪音。权威口径 = 容器内新建的 LF 克隆（`git clone --no-hardlinks` 到 `/tmp` + 软链 `web/node_modules`）；两套基线不可混着比。
- 并行两票共用共享后端 / 开发库时，指定**唯一归属票**，另一张要活跑就另起实例（独立数据目录 + 端口 + 自造数据）。
- **迁符号前先 grep 全仓 import 点（必含 `web/test/` 与 `web/test/fixtures/`），末次编辑后再跑一次全量**——施工方只跑点名测试文件，旧 import 残留在 harness 里发现不了。细节见 references 实例 8。

## 容器与宿主之间搬二进制（2026-12-06 实测）

- `docker cp <容器>:<路径> <宿主路径>` 在本机一律失败（Windows docker CLI 与 Linux daemon 之间传不进宿主路径；错误信息里的路径与目标无关，连 `/tmp` 也一样报 `file exists`）。
  改用 **`MSYS_NO_PATHCONV=1 docker exec <容器> cat <容器内路径> > <宿主路径>`**（二进制安全，不经 Git Bash 路径改写）。
- 容器内 `/home/vscode/.cache` **不在共享挂载里** —— 第二个容器看不到第一个容器编译的产物，必须搬到工作区（如 `.local/bin/`）。

## 部署档位验收的四段流程（2026-12-06 实测）

验证「某个部署档位真的生效」要跑四段，缺一段就会漏问题：

1. **构建端**：跑仓库根的档位生成器（命令见 `references/yingce-acceptance.md` 的实例 2，真构建），再清点产物里被关域的 chunk
   ——注意「chunk 存在」不等于「被引用」，要看它**被其他 chunk 引用**几次。
2. **运维端**：起**独立容器 + 独立数据目录 + 独立端口**的该档位实例
   （可复制命令见 `references/yingce-acceptance.md` 的实例 2），
   验证被关域路由 404、核心路由 200、钩子零执行痕迹。
3. **并排比**：同一时刻用 baseline 与目标档位各开一个实例，逐项比界面。
   ——只跑目标档位看不出「没差别」；本轮就因此漏掉了「侧栏仍显示被关域入口且点进去 404」。
4. **用户亲手打开**：把目标档位的前端起起来，让用户自己点一遍——用户唯一会点的那个入口点下去会怎样，
   只有这一段能回答。前三段全绿、用户说「没什么变化」，本轮就发生过一次。
   开工前先按「真机点验前先钉住『用户看的是哪个实例』」一节确认目标实例（用户看的是哪个容器/端口）。

验证完**必须把签入的生成产物还原成基线档位**（`git checkout -- <两个生成物>`），
否则工作区脏、后续门禁按错档位跑。

**档位是代码闸，不是包体闸（2026-12-09 实测）**：8 域全关只省 1.1% → 文档与对外说明**不得**承诺「关某域可减小包体」；
档位表里零产物贡献的 key 是假开关（实测 `poselib` 关掉 0 入口 0 字节），域退役要同批清表；验收从两端
（full ↔ personal）升级为逐模块矩阵，判据 = 该域专属入口残留数 = 0。数值与跑法见 `references/deploy-profile-gates.md`。

## 判据脚本自身的坑（2026-12-06 实测）

- **前置档位校验**：验证脚本要求「签入产物必须是基线档位」，若签入的正是目标档位 → 脚本按设计拒绝运行。
  **跑之前先确认签入产物是基线档位**（否则会把「前置不满足」误读成「实现有问题」）。
  机制说明见全局 `evidence-before-claim` 的 R-6。
- **代理自环**：本项目的变量名是 `request.url` 与 `apiBase`（全局技能用 `absUrl` / `base`）——
  机理与最小复现见全局 R-7，这里不重复。
- **静态服务 SPA**：任何未命中静态文件的路径都要回 `index.html`，否则深链 404。
- **可复制配方与实例**：见 `references/yingce-acceptance.md`（部署档位四段验收、mm-gsd 门禁条款的权威入口、票外文件、图片能力默认档）。
