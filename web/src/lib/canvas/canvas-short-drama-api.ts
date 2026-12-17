// 短剧域与画布核心之间的接口：核心只经这里触达短剧域的 HTTP 客户端。
// 域专属入口按部署档位 gate —— 档位关闭时整条省略为 null（不置成空函数），
// 摇树会把动态 import 连同 chunk 一起删掉，调用点据此抛可读错误。

// 部署档位模块开关，由 vite.config.ts 的 define 注入（生成器见 backend/cmd/deploy-profile）。
// 必须是构建期常量：档位关闭时下面的 import() 落在死分支里。
declare const __M_DRAMA__: boolean;

const loadDramaApiModule = __M_DRAMA__ ? () => import("@/services/api/drama") : null;

/** 触达短剧域的 HTTP 客户端；档位关闭时抛可读错误。 */
export async function loadDramaApi() {
    if (!loadDramaApiModule) throw new Error("当前部署未启用短剧，短剧数据不可用");
    return loadDramaApiModule();
}

/** 短剧 DTO 的类型契约：从域内客户端推导，核心不重复声明短剧结构，也不静态依赖域内实现文件。 */
export type DramaApi = Awaited<ReturnType<NonNullable<typeof loadDramaApiModule>>>;
export type DramaSummary = Awaited<ReturnType<DramaApi["getDrama"]>>;
export type DramaCast = Awaited<ReturnType<DramaApi["listDramaCast"]>>["cast"][number];
export type DramaEpisodeDetail = Awaited<ReturnType<DramaApi["getDramaEpisode"]>>;
export type DramaEpisode = DramaEpisodeDetail["episode"];
export type DramaSegment = DramaEpisodeDetail["segments"][number];
export type DramaShot = DramaEpisodeDetail["shots"][number];
export type DramaEpisodeRow = DramaSummary["episodes"][number];
export type DramaSettings = DramaSummary["production"]["settings"];
export type DramaCastKind = DramaCast["kind"];
export type DramaStatus = DramaSummary["production"]["status"];
export type DramaTake = Awaited<ReturnType<DramaApi["listDramaTakes"]>>["takes"][number];
export type DramaTakeKind = Parameters<DramaApi["listDramaTakes"]>[2];
