// 核心触达团队域的唯一入口：域内的 HTTP 客户端与界面组件都按部署档位 gate，
// 档位关闭时整条省略为 null（不置成空函数），摇树会把动态 import 连同 chunk 一起删掉，
// 调用点据此抛可读错误。
//
// 档位常量只在本文件声明：侧栏与顶栏按既有契约读 @/lib/deploy-modules 的派生，
// 不得自带第二套开关来源；而动态 import 必须待在带档位常量的文件里，摇树才删得掉。

// 部署档位模块开关，由 vite.config.ts 的 define 注入（生成器见 backend/cmd/deploy-profile）。
// 必须是构建期常量：档位关闭时下面的 import() 落在死分支里。
declare const __M_TEAMS__: boolean;

const loadTeamsApiModule = __M_TEAMS__ ? () => import("@/services/api/teams") : null;

/** 触达团队域的 HTTP 客户端；档位关闭时抛可读错误。 */
export async function loadTeamsApi() {
    if (!loadTeamsApiModule) throw new Error("当前部署未启用团队协作，团队数据不可用");
    return loadTeamsApiModule();
}

/** 团队域 DTO 的类型契约：从域内客户端推导，核心不重复声明团队结构，也不静态依赖域内实现文件。 */
export type TeamsApi = Awaited<ReturnType<NonNullable<typeof loadTeamsApiModule>>>;
export type SpaceCreditOverview = Awaited<ReturnType<TeamsApi["getSpaceCreditOverview"]>>;
export type TeamSpaceCredit = SpaceCreditOverview["spaces"][number];

const loadTeamInvitationCenterModule = __M_TEAMS__ ? () => import("@/components/layout/team-invitation-center") : null;

/** 团队邀请中心（域内组件）；档位关闭时抛可读错误。 */
export async function loadTeamInvitationCenter() {
    if (!loadTeamInvitationCenterModule) throw new Error("当前部署未启用团队协作，团队邀请不可用");
    return loadTeamInvitationCenterModule();
}

const loadTeamSpaceDirectoryModule = __M_TEAMS__ ? () => import("@/components/layout/team-space-directory") : null;

/** 空间目录（域内组件）；档位关闭时抛可读错误。 */
export async function loadTeamSpaceDirectory() {
    if (!loadTeamSpaceDirectoryModule) throw new Error("当前部署未启用团队协作，空间目录不可用");
    return loadTeamSpaceDirectoryModule();
}

const loadTeamSpaceSwitcherModule = __M_TEAMS__ ? () => import("@/components/layout/team-space-switcher") : null;

/** 空间切换器（域内组件）；档位关闭时抛可读错误。 */
export async function loadTeamSpaceSwitcher() {
    if (!loadTeamSpaceSwitcherModule) throw new Error("当前部署未启用团队协作，空间切换器不可用");
    return loadTeamSpaceSwitcherModule();
}

const loadTeamAssetShareModalModule = __M_TEAMS__ ? () => import("@/components/assets/team-asset-share-modal") : null;

/** 素材库的团队共享弹窗（域内组件）；档位关闭时抛可读错误。 */
export async function loadTeamAssetShareModal() {
    if (!loadTeamAssetShareModalModule) throw new Error("当前部署未启用团队协作，团队共享不可用");
    return loadTeamAssetShareModalModule();
}
