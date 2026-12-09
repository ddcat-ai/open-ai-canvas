# 部署档位与功能开放：验收口径（专题）

本文件是项目技能 `yingce-dev-env` 的**档位与功能开放**专题：部署档位（编译期模块闸）与功能开放
（运行期开关）的判定口径、逐模块体积矩阵与挂件投影契约。

通用机理（验收判据本身）只在全局技能 `evidence-before-claim` 写一次；此处只留影策的实例、数值与入口。

## 实例 11：部署档位逐模块矩阵（2026-12-09 实测）

**背景**：只跑 full ↔ personal 两端会漏掉「某个域单独关不掉」与「某个 key 其实是假开关」。

**跑法**：

```bash
# 10 组合（full + personal + 8 个「只关它」）；需 go + bun，会真实改写两份入库生成物并跑 10 次完整构建
DEPLOY_E2E=1 node scripts/measure-deploy-profile-sizes.mjs
# 只跑某几个域；断点续跑：已算过的组合命中 .local/deploy-matrix/combo-<域>.json 会跳过构建
DEPLOY_E2E=1 node scripts/measure-deploy-profile-sizes.mjs --modules drama,ecommerce
```

没设 `DEPLOY_E2E=1` 时脚本打印 SKIP 并以 0 退出（没有环境的机器上它不是失败）。
**跑完确认两份生成物已还原**（`git checkout -- backend/internal/app/modules_generated.go web/src/lib/deploy-modules.generated.ts`）。

**实测数值**（宿主 12-09，dist 184.7 MB 基线）：

| 档位 | 源码入口 | Δ入口 | Δ体积 | 该域专属入口残留 |
| --- | ---: | ---: | ---: | ---: |
| full（基线） | 124 | — | — | — |
| 只关 poselib | 124 | **0** | **0 B** | 0 |
| 只关 inspiration | 123 | −1 | −54 KB | 0 |
| 只关 traffic | 122 | −2 | −145 KB | 0 |
| 只关 ark | 119 | −5 | −124 KB | 0 |
| 只关 workbench | 120 | −4 | −164 KB | 0 |
| 只关 ecommerce | 118 | −6 | −606 KB | 0 |
| 只关 teams | 116 | −8 | −53 KB | 0 |
| 只关 drama | 114 | −10 | −872 KB | 0 |
| personal（8 域全关） | 88 | −36 | **−1.9 MB（1.1%）** | 0 |

**三条结论**（写任何关于档位收益的说法之前先看这三条）：
1. 档位闸的是代码：全关只省 1.1%。**不要用包体大小当档位的收益依据**。
2. 域入口残留全为 0：关掉任一域，它的专属入口真的从产物清单消失（gating 生效）。
3. 零贡献的 key 是假开关：`poselib` 关掉后 0 入口 0 字节（叶子域已从前端搬出）→ 档位表里留着它会误导。

**判据口径**（脚本内判红，不需要人看表）：
① 某域关掉后专属入口仍残留 → FAIL；
② personal 按所有域的残留之和判（不写死 0）；
③ 后端 `moduleKeys` 出现没有对应 `DOMAIN_RULES` 的 key → FAIL（否则该域根本没被判定 = 假绿）；
④ 零贡献 key 只报 WARN 不判红（档位表是维护者的控制权）。

## 实例 12：功能开放的两层闸与挂件投影契约（2026-12-09 事故）

**四层闸是正交的**（排查时先分清是哪一层，key 故意不同名：`ecommerce` 档位 vs `ecommerceEnabled` 开关）：

| 层 | 谁决定 | 关掉的后果 |
| --- | --- | --- |
| ① 档位域 | 编译期常量 `DEPLOY_MODULES` | 该域的行一律 `notLoaded`；**运行期开关救不回来** |
| ② 运行期开关 | 管理员在「功能开放」页改 | 行状态 `on` / `off` / `partial` / `blocked` |
| ③ 执行体可用性 | Agent 运行时清单 | 侧栏条目还要过这一闸 |
| ④ 挂件投影 | 后端 `ProjectWidgets(features)` 派生 | 任务入口 / 积分余额 / 灵感署名 / 公告的显隐 |

**④ 不是第二套开关**：它是 ② 的投影。

**事故**：管理员关掉「任务中心」「积分计费」后，**新登录的普通用户仍看到任务入口与积分余额**。
根因三处同向叠加：
1. 登录/会话恢复的返回体只有 `features`，没有 `widgets`；
2. 前端 store 的 `setFeatures` 在没收到 `widgets` 时把挂件显隐**重置为默认（默认 = 全开）**；
3. 刷新只挂在 `visibilitychange` 上 → 页面刷新 / 新开标签页继续读 localforage 里的旧值。

**对策（已是门禁）**：
- 任何返回 `features` 的接口必须**同批返回 `widgets`**（当前三处同源：`/features`、管理台 GET/PATCH）。
- 前端 store 收到 `features` 但没有 `widgets` 时**保留现值**，不得重置为默认。
- 页面挂载时也要刷一次（不能只靠 `visibilitychange`）。
- 门禁：`web/test/feature-flag-widget-projection.test.ts`（5 项）+ `web/test/feature-flag-combinations.test.ts`（8192 组合穷举）。
- 运行时矩阵：`scripts/verify-feature-flag-runtime.mjs`（5 组合 × 3 受管接口 × 2 角色；需 `--cookie` 与 `--user-cookie` 两个会话）。

**角色分层**：受开关约束的接口，**admin 默认豁免**（`backend/internal/handler/plugin.go:312` 显式放行），普通用户 403。
新增受开关约束的接口时，守卫里必须显式写「admin 是否豁免」——这是设计，不是漏洞。
