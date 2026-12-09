# 影策验收实例（全局技能 `evidence-before-claim` 的影策落地）

全局技能给通用判据；这里是影策的具体实例、命令与已知差距。
**通用机理只在全局技能写一次**，此处只留实例与入口。

## 实例 1：部署档位验收（personal vs full）

**背景**：影策有「部署档位」机制（`deploy/profiles/*.json` → 生成器 → 后端常量表 + 前端 `define`）。
验收问题是「关掉某些模块后，用户还拿到什么？」

**实测结论（2026-12-06）**：

| 维度 | full | personal | 判定 |
| --- | --- | --- | --- |
| 管理台菜单项总数 | 41 | 39 | 可见差别仅 2 项（`requireModule` 只声明了 2 个 admin 项） |
| 后端被关域路由 | 注册（鉴权后 401） | **404**（未注册） | ✓ 符合预期 |
| 用户侧栏被关域入口 | 在 | **在，点进去 404** | ✗ 假入口（前端侧栏只判运行期 flag，不判档位） |
| 前端产物里被关域 chunk | — | 仍存在且**被其他 chunk 引用**（ark-assets 6 处 / teams 5 处 / drama-query-keys 4 处 / workbench 3+2） | ✗ 核心静态依赖回流 |
| 被关域钩子执行痕迹 | — | 0 条（三条正控成立） | ✓ 符合预期 |
| 画布 / 资产 / Agent 运行时 | 可用 | 可用（Agent 真跑通：工具执行 + 扣费 0.002） | ✓ 核心保住了 |

> 口径注：源码 `admin-shell` 里 `/admin*` 路由共 42 条；运行期再被一个 feature 闸滤掉 1 条 → 运行态 41。
> 引用这个数时要说清是「源码声明数」还是「运行态可见数」。

**教训**：上面五行里，前两行是我一开始没做的——只跑 personal 的「钩子零痕迹 + 构建成功 + 路由 404」就宣布验收通过，
而用户打开界面看到的是「什么都没变」。**并排比 + 用户亲手打开**才暴露问题。

**已知差距**（已归 phase 02）：
- 57 条「核心源码 → 被关域模块」静态依赖（drama 24 / teams 14 / ark 10 / traffic 7 / ecommerce 1 + 口径修正 +1）
- 用户侧栏缺档位第三闸（phase 02 票 02-02 覆盖）
- 管理台只有 2 个 admin 项声明 `requireModule`

## 实例 2：可执行配方（照着跑就能起一个独立档位实例）

```bash
# ① 构建目标档位产物（改源码产物 → 跑生成器 → 构建）
node scripts/build-deploy-profile.mjs --profile personal     # 仓库根执行
#    产物落点：web/dist（前端）+ 目标档位编译出的后端二进制

# ② 独立实例（独立容器 + 独立数据目录 + 独立端口）
#    挂载用宿主当前目录，不要写死绝对路径：
docker run -d --name yingce-personal -p 3001:3001 -p 8081:8081 \
  -v "$(pwd -W):/workspaces/open-ai-canvas" \
  yingce-devcontainer:local sleep infinity
# 注：进程靠 docker exec 起（容器本身只 sleep）；二进制必须放工作区共享路径（见「搬二进制」）

docker exec -d yingce-personal bash -c 'cd /workspaces/open-ai-canvas/backend && \
  export CANVAS_BACKEND_DATA_DIR=/workspaces/open-ai-canvas/.local/<实例数据目录> \
         CANVAS_BACKEND_ADDR=":8081" CANVAS_CORS_ORIGINS="http://127.0.0.1:3001" \
         CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS="host.docker.internal" \
         YINGCE_LLM_BASE_URL="http://host.docker.internal:33000/v1" \
         YINGCE_LLM_API_KEY="<key>" YINGCE_LLM_MODEL="glm-5" && \
  nohup /workspaces/open-ai-canvas/.local/bin/<档位二进制> > /workspaces/open-ai-canvas/.local/logs/<实例>.log 2>&1 &'

# ③ 就绪探针（宿主 → 容器发布的端口）
until curl -s -o /dev/null -m 5 -w '%{http_code}' http://127.0.0.1:8081/api/openapi.yaml | grep -q 200; do sleep 3; done
# 登录态：curl -c <cookie> -X POST http://127.0.0.1:8081/api/auth/login -H 'Content-Type: application/json' -d '{"username":"...","password":"..."}'

# ④ 前端：托管目标档位的构建产物并把 /api 代理到该实例（静态文件 + SPA 回退 index.html）
bun .local/personal-preview-server.mjs --port 3001 --api http://127.0.0.1:8081 --dist web/dist
```

> ④ 的脚本只存在于本地 `.local/`（该目录被 `.gitignore` 忽略，**不入库**）：
> 干净克隆上要自己写一个同参数的静态 + 代理服务（`--port` / `--api` / `--dist` 三个参数照上面用），
> 别把脚本当仓库资产。

**代理坑**：本项目里 `request.url` 是完整 URL，直接丢给 `new URL(url, apiBase)` 会让 base 被忽略 → 转发给自己 → 请求挂起。
重建目标要用 `pathname + search`。机理与最小复现见全局技能 R-7，这里不重复。

## 实例 2b：门禁在宿主上的正确跑法（LF 检出）

宿主是 CRLF 检出且没有 cgo，直接在宿主跑门禁会被行尾噪音与 cgo stub 淹没。正确姿势是**在容器里用 LF 检出跑**：

```bash
# ① 容器里做一份独立 LF 检出（node_modules 用软链复用宿主那份）
BRANCH=$(MSYS_NO_PATHCONV=1 docker exec yingce-dev git -C /workspaces/open-ai-canvas rev-parse --abbrev-ref HEAD)
MSYS_NO_PATHCONV=1 docker exec yingce-dev bash -c "cd /tmp && rm -rf verify-lf && \
  git clone --no-hardlinks -q /workspaces/open-ai-canvas verify-lf && cd verify-lf && \
  git checkout -q '$BRANCH' && \
  ln -sfn /workspaces/open-ai-canvas/web/node_modules web/node_modules && \
  echo 'web/node_modules' >> .git/info/exclude && \
  git update-ref refs/remotes/origin/main 05e4426ade904e9bc08e16c06bbe46b88f7edeb1"

# ② 在克隆里跑**仓库根的**门禁脚本（干净克隆里就有这份；技能目录里的封装是给人看的配方，不是门禁本体）
MSYS_NO_PATHCONV=1 docker exec -d yingce-dev bash -c 'cd /tmp/verify-lf && bun scripts/verify-before-push.mjs > /tmp/verify.log 2>&1'
```

三个要点：
- **技能包已入库，但门禁仍要用仓库根那份** —— 技能里的命令带本机路径（容器名、盘符），换台机器就未必成立；判据脚本必须是仓库根那份才与 CI 同口径。
- 克隆自本地仓库时 `origin/main` 可能不存在 → 脚本按「相对 `origin/main` 的改动」挑检查，
  补一条 `git update-ref refs/remotes/origin/main <合并基 sha>`，否则拿不到基准。
- **容器里的挂载目录不是 LF 检出**：`/workspaces/open-ai-canvas` 是宿主 D 盘的挂载，就是宿主那份
  CRLF 工作树（容器没配 autocrlf，`git status` 会显示几千个文件 modified）。**在挂载里跑前端全量得到
  的是宿主检出噪音**（实测 12 条失败；同一份代码在 `git archive` 展出的 LF 树里 121 pass / 0 fail）。
  要在挂载里验未提交的改动，就把改动复制进 LF 克隆，或用 `git archive` + 覆盖的方式重建一份。
- **验证节奏（2026-12-09 教训）**：全量门禁要 8~9 分钟，**不是每块任务的验证手段**。
  每块施工只跑**受影响范围**的窄判据（改动的测试文件 + 相关包的测试）；
  全量门禁在**收口时跑一次**，且必须 `docker exec -d` 后台跑 + 轮询取结果（前台挂等会让会话全程无反馈）。
  实测反例：连续三轮全量门禁（各 ~8 分钟）＝ 24 分钟纯等待，且每轮都因「上一轮没发现的问题」返工。

## 实例 7b：判据脚本的跨平台可执行（2026-12-07 实测）

本机的 `bun` 在 PATH 上是 **npm shim**（npm 全局目录下的 `bun` + `bun.cmd`，**没有 `bun.exe`**）。
Node 在 Windows 上不经 shell 无法 spawn 无扩展名的 shim → 判据脚本里
`execFileSync("bun", …)` 在这台机器上**直接 spawn 失败**，报出来的是「bun run build 失败」——
看起来像构建红，其实是「判据从没跑过」。

**通用机理**：可执行文件解析要在**每个候选上实探能不能 spawn**，不能只看名字。
逐个候选 `spawnSync(candidate, ["--version"])`，命中第一个 status=0 的再用；显式环境变量优先，
PATH 上的 `bun.exe` 次之，再试 shim 同级目录与 npm 全局包目录下的 `bun.exe`、`~/.bun/bin/bun`，
最后才退回裸 `bun`（经 shell）。

实测：改完 bun 解析到 npm 全局包目录下的真 `bun.exe`，三次前端构建全过（29.0s / 32.5s / 34.9s），
判据输出里不再出现「bun run build 失败」。

**判据脚本在本平台跑不起来 → 该平台的判据从来没成立过。** 交付前先确认判据脚本自己能在目标平台跑起来。

## 实例 8：并行施工与全量复跑的三条纪律（2026-12-07 实测）

1. **共享资源要划归属**：并行施工的两张票若都要用容器里那个共享后端二进制 / 开发库，指定**唯一归属票**；
   另一张要活跑就另起实例（独立数据目录 + 独立端口 + 自造数据），否则两边互相打断。
   本轮的划法：团队协作那张票独占共享后端（它要跑 S13 判据，要重建二进制并带齐
   `YINGCE_API_KEY` / `DSH_HOME` / dsh 的 PATH），计费运维那张票不碰共享后端与开发库。
2. **迁符号前 grep 全仓 import 点，必须含测试目录**：
   ```bash
   grep -rn "<被迁走的符号名>" web/ backend/ --include=*.ts --include=*.tsx --include=*.go --include=*.mjs
   ```
   迁走后旧路径仍留在 `web/test/` 与 `web/test/fixtures/` 的 harness 里 → 报 `TypeError: xxx is not a
   function`（本轮 4 个）。**只跑点名测试文件发现不了** —— 施工方跑 5 个点名文件报绿，全量跑出 5 条红。
3. **末次编辑之后再跑一次全量**：门禁红可能是**最后几次编辑**引入的，而施工方那轮全量测试跑在编辑之前
   （本轮：把一个 Go 文件顶到 605 行、越过「生产 Go 文件 ≤ 600 行」的架构门禁，施工方自报绿，下一张票
   的全量才暴露）。收口前：**最后一次改代码之后必须再跑一次全量**。

## 实例 3：mm-gsd 门禁会打回的具体条款（本项目踩过的现象 + 权威入口）

规则本体在 mm-gsd 工具链里，这里只留「本项目被退回去的现象」与权威入口指针，避免复述成第二真相源：

| 权威入口 | 规则 | 本项目踩到的现象 |
| --- | --- | --- |
| `~/.agents/skills/mm-gsd-discuss/SKILL.md` 的「深挖需求」节 + `~/.agents/skills/mm-gsd-loop/references/requirement-mining.mjs` 的 `checkRequirementMining` | 深挖块**五个标签**（真实需求 / 谁消费 / 什么时候会废 / 做完长什么样 / 来源）非空，且 `来源` 命中三前缀 | 缺任一标签 → 报错；`来源` 前缀只认三种 |
| `~/.agents/skills/mm-gsd-loop/references/state-derive.mjs`（阶段号解析） | 阶段号必须纯数字 | `S7a` → 解析成 NaN → 票不被阶段表点名 |
| `~/.agents/skills/mm-gsd-loop/references/plan-review-gate.mjs` 的 `checkSequencing` | 票必须被 CONTEXT `<sequencing>` 阶段表点名 | 加了阶段行但票没对上 → 报「本票 X 未被 CONTEXT <sequencing> 的任何阶段行点名 → 阶段序无从推导」 |
| `~/.agents/skills/mm-gsd-loop/references/verification-gates.mjs` 的 `validateCriteriaWiring` | 票面 `criteria` 声明的阶段必须在阶段表里有对应行，且正文要引用该阶段 | 阶段号写错 / 阶段表缺行 → 判红 |

另两条是本项目侧的契约（工具链里没有对应门禁）：

- 任务级 `files` 要含被引用的文件 —— verify 引用了票外文件 → 报「站在假前提上」。
- 命令路径相对仓库根 —— 票里写 `cd web && …` 而 cwd 已是根 → 「命令量错树」。

## 实例 4：票外文件会被工具丢掉

`mm-gsd commit` 只暂存票面声明的路径 → 偏差文件（接线、类型别名、注册表）会丢。
票外文件必须逐文件 `git add -- ":(literal)<path>"` 再单独提交，并在 SUMMARY 偏差区声明。

## 实例 5：图片能力配置的关键字段

`__M_*` 之外，图片模型还差一个字段：**`size.defaultTier`**。
多档位像素预设（1k/2k/4k）+ 分辨率档位禁用时，若不设默认档，画布按「比例 + 质量自动」提交会找不到映射 →
报「当前比例与分辨率缺少明确的像素尺寸映射」。缺它 = 界面直接失败。

## 实例 6：前端侧栏的死链判据

personal 档位下短剧入口点进去 404 —— 路由被档位折叠掉了，入口却只由运行期 flag 决定。
**验收这一类部署形态时，判据必须包含「用户会点的那个入口点下去会怎样」**。

## 实例 7：宿主改动 → 容器内 dev server 不同步

宿主改文件，容器里的 Vite 收不到 inotify 事件 → 模块图停在旧版本，浏览器 reload 也拿不到新代码
（`Cache-Control: no-cache` 但 ETag 没变）。判定办法：容器内 `grep` 新符号在不在文件里，
再用带 `?v=<时间戳>` 的请求看 dev server 实际吐出的模块内容。

**2026-12-09 复测修正**：`touch` 改过的文件**不一定能让 watcher 触发**（宿主挂载的文件事件
在容器侧不可靠）。实测顺序：改宿主文件 → 容器内 `grep` 已有新符号 → 浏览器请求 `/src/...?t=<ts>`
仍是旧模块 → 容器内 `touch` 同一批文件**仍无效** → **重启 dev server** 才生效。
处置：改完代码若浏览器行为没变，先用上面那两步确认「dev server 吐的是不是新代码」，
确认是旧代码就**重启 dev server**（别再反复 touch）。

## 实例 7c：vite dev server 重启的正确姿势（2026-12-09 实测）

```bash
MSYS_NO_PATHCONV=1 docker exec yingce-dev bash -c \
  'PID=$(pgrep -f "[v]ite --host" | head -1); kill "$PID"; sleep 2; \
   cd /workspaces/open-ai-canvas/web && nohup node node_modules/.bin/vite --host 0.0.0.0 --port 3000 \
   > /workspaces/open-ai-canvas/.local/logs/vite.log 2>&1 & sleep 8; \
   curl -s -o /dev/null -w "vite=%{http_code}\n" http://127.0.0.1:3000/'
```

要点：① 用 `pgrep -f "[v]ite --host"`（字符类避免自匹配）；② 必须 `nohup ... &`，
否则 `docker exec` 退出时子进程被杀（这条在 SKILL.md「容器内进程管理两坑」里）；
③ 重启后浏览器**整页 reload**，旧模块会被浏览器缓存。

## 实例 9：实例定位与「执行体探测在哪跑」（2026-12-08 实测）

1. **先钉住用户看的是哪个实例**：`docker ps` 里 `yingce-personal` 发布 3001/8081（personal 档位产物），
   `yingce-dev` 发布 3000/8080（开发实例）。浏览器访问 3001 → 打的是 `yingce-personal`。
   本轮把 personal 后端重启在 `yingce-dev` 里（那份没被发布），于是「页面 404」查了半轮——
   根因是**打错实例**，不是代码缺陷。
   定位动作：`docker ps`（谁发布 3001）→ 容器内 `ps`（跑的是哪个二进制）→
   `/api/health/live` 的 commit 与当前 HEAD 对齐。
2. **执行体可用性在「后端进程所在环境」里探测**：宿主 PATH 上有 dsh 0.1.5-rc.1，但后端跑在容器里，
   容器 PATH 上没有 → 管理台显示「CLI 未安装」。在容器里装 `@deepseek-ai/dsh@0.2.2-rc.5`
   （不动宿主全局安装）后，管理台显示「可用（实测版本 0.2.2-rc.5）」，画布下拉重新出现该执行体。
   **探测结论是那个实例的事实**——验收前先确认目标实例的环境与版本门槛。
3. **选项来源改成「管理台配置驱动」后，未配置的候选会从用户可见列表里消失**：
   画布「执行 Agent」下拉只列已启用 + 已接入 + 状态可用的执行体；管理台一条都没配时，下拉是空的。
   验收这类改动必须同时看**管理台清单**与**用户侧下拉**两处，少一处就漏。

## 实例 10：门禁偶发红先判噪音（2026-12-08 实测）

`web:test` 里 `新建短剧使用平台方案，作品草稿独立恢复` 偶发红（宿主 5.28s 超时，bun 默认每用例 5s；
该用例内部还要再起一个 bun test）。判定步骤：

```bash
# 同一台宿主跑改动前的提交（worktree + 软链 node_modules），排除「是不是我引入的」
# 在容器里跑（宿主 Git Bash 的 ln -sfn 不建真链接是复制；对拍比红/红，不受 CRLF 检出影响）
MSYS_NO_PATHCONV=1 docker exec yingce-dev bash -c 'git worktree add -q /tmp/yingce-prev <改动前的 sha> && \
  ln -sfn /workspaces/open-ai-canvas/web/node_modules /tmp/yingce-prev/web/node_modules && \
  cd /tmp/yingce-prev/web && bun test test/drama-create-platform-preset.test.ts'
```

实测旧提交同样 5.28s 超时；加 `--timeout 30000` 通过（5.34s）；Linux 容器里 2.79s 通过；
fork CI 一直绿 → **宿主速度问题，不是回归**。判完 `git worktree remove --force /tmp/yingce-prev`。

## 实例 11–12：部署档位逐模块矩阵与功能开放的挂件投影契约

这两条已按主题拆到独立文件：`references/deploy-profile-gates.md`（档位体积矩阵数值、
四层闸与挂件投影契约、对策与门禁）。

## 实例 13：判据脚本自己的三条纪律（2026-12-09 实测）

判据脚本可能「从没真跑过」却报绿。本轮在**自己的**判据上踩了三条，全部已修：

1. **环境门要真判**：脚本头写了「需要 `DEPLOY_E2E=1` 才跑」，代码里却从不检查该变量 →
   没环境的机器上它照跑、照报错。仓库里 11 个 `verify-*.mjs` 有 9 个有正规环境门 + SKIP 路径，
   门禁 `scripts/verify-judge-script-gates.mjs`（`JUDGE_GATES=1` 才真跑）逐个静态判定，缺门即判红。
2. **失败要非零退出**：算出了失败项却不据此 `exit 1`，判据红在机器上看起来是绿。
   同上门禁检查「存在非零退出路径」；注意静态判定只能看**路径存在**，可达性要靠实跑补。
3. **跑完要把被测系统还原**：功能开关运行时判据连打 5 组平台开关却不还原，
   **把开发实例的开关留在了「全关」**（实测：侧栏入口全部消失，只能从 DB/审计里查才知道是谁写的）。
   正确写法：**跑之前先快照，结束时（无论成败）原样写回**；读不到快照就直接退出，绝不盲改。
   写路径类判据（改配置、改开关、改档位）都适用这条。

另有一条**文档与代码必须一致**：参数解析只认 `--name=value`，而脚本头写的是 `--name value`——
照文档跑会静默拿到空值（表现为 401 或连错实例）。两种写法都认，或文档与实现对齐。


## 实例 14：退役一个运行时/模块时，三处引用都要查（2026-12-10 实测）

退役旧 pi 执行进程（2026-12-05，票 01-10）时**只改了代码与文档，没改镜像**，
留下两处引用，连续两次发布判红：

| 引用处 | 症状 | 何时才发现 |
|---|---|---|
| `yingce-agent/Dockerfile` 的 `COPY backend/agent-runtime/pi/*` | 多架构构建直接失败：`"/backend/agent-runtime/pi/package.json": not found` | **发布流水线**（质量检查不构建镜像） |
| `backend/Dockerfile` 复制 Dramagon 运行时只带 4 个入口文件，而 `runtime.mjs` 静态 import `bridge-loop/compaction/llm/session` | 镜像**能构建**，但内置执行体一起来就 import 失败 | 逐文件核对镜像内容时（构建期发现不了） |

**三处引用**：① 代码里的符号引用（grep）② 镜像构建里的引用（Dockerfile 的 COPY 源路径）③
构建脚本里的引用（CI 矩阵、发布工作流）。只查 ① 就会漏 ②③。

**已落成门禁**：`scripts/verify-dockerfile-copy-paths.mjs`（CI `rest` 分片）校验 Dockerfile 的
COPY 源路径都存在（反事实实测：把已退役的 pi 路径塞回去 → 精确报出该路径并 exit 1）。
覆盖不到的一类：**文件在但导入闭包不全**（如上面第二条）——构建期无解，只能逐文件核对镜像内容。

**判据自身也要过门禁**：新写的判据脚本第一次 CI 就被 `scripts/verify-judge-script-gates.mjs` 判红
（缺环境门/能力门）——那道门禁对自己的同类是认真的，新脚本先在本地跑一遍它再推。
