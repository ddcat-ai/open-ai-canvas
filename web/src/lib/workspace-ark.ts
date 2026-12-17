// 核心触达方舟域的唯一入口：域内的 HTTP 客户端与设置页分栏都按部署档位 gate，
// 档位关闭时整条省略为 null（不置成空函数），摇树会把动态 import 连同 chunk 一起删掉，
// 调用点据此抛可读错误。
//
// 部署档位模块开关，由 vite.config.ts 的 define 注入（生成器见 backend/cmd/deploy-profile）。
// 必须是构建期常量：档位关闭时下面的 import() 落在死分支里。
declare const __M_ARK__: boolean;

const loadArkPortraitsModule = __M_ARK__ ? () => import("@/services/api/ark-portraits") : null;
const loadArkAssetsPaneModule = __M_ARK__ ? () => import("@/pages/settings/ark-assets-pane") : null;
// 这份动态 import 只用于推导域内的类型契约，运行期不调用它：核心不复制域内的进度结构，
// 只按域内映射函数的签名推导类型；域内实现仍由域内页面自己加载。
const loadArkAssetsModule = __M_ARK__ ? () => import("@/lib/ark-assets") : null;

type ArkPortraitsModule = Awaited<ReturnType<NonNullable<typeof loadArkPortraitsModule>>>;
type ArkAssetsModule = Awaited<ReturnType<NonNullable<typeof loadArkAssetsModule>>>;

/** 方舟域的 HTTP 客户端类型；核心按它推导数据契约，不静态依赖域内实现文件。 */
export type ArkPortraits = ArkPortraitsModule;

/** 方舟概览：取自域内客户端的返回类型。 */
export type ArkPortraitOverview = Awaited<ReturnType<ArkPortraitsModule["getArkPortraitOverview"]>>;

/** 素材库认证进度：取自域内进度映射的返回类型，核心不复制域内的进度结构。 */
export type ArkLibraryProgress = ReturnType<ArkAssetsModule["arkLibraryProgressMap"]> extends Map<string, infer Progress> ? Progress : never;

/** 方舟域的 HTTP 客户端；档位关闭时抛可读错误。 */
export async function loadArkPortraits() {
    if (!loadArkPortraitsModule) throw new Error("当前部署未启用方舟，认证概览不可用");
    return loadArkPortraitsModule();
}

/** 设置页的方舟素材库分栏（域内组件）；档位关闭时抛可读错误。 */
export async function loadArkAssetsPane() {
    if (!loadArkAssetsPaneModule) throw new Error("当前部署未启用方舟，素材库设置不可用");
    return loadArkAssetsPaneModule();
}
