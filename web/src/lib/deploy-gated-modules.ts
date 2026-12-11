import { lazy } from "react";

/**
 * 部署档位门控的**界面模块**：被关域的组件只能在这里条件展开，
 * 消费方（页面/面板）只负责渲染，不得自带档位常量声明或 key → 开关的映射
 * ——那会变成第二套开关来源（见 web/test/deploy-profile-single-source.test.ts）。
 *
 * 值的唯一来源是构建期注入：`backend/cmd/deploy-profile` 生成的
 * `web/src/lib/deploy-modules.generated.ts` → `web/vite.config.ts` 的 define。
 */

// 部署档位模块开关，由 vite.config.ts 的 define 注入（生成器见 backend/cmd/deploy-profile）。
// 必须是构建期常量：域关闭时这块组件连同它的 import() 一起不存在。
declare const __M_INSPIRATION__: boolean;

/**
 * 灵感上新行属灵感域的 feed 半（可摘）：域关闭时这一行连同它的 chunk 一起不存在。
 */
export const InspirationFeedRow = __M_INSPIRATION__ ? lazy(() => import("@/pages/admin/components/inspiration-feed-row").then((module) => ({ default: module.InspirationFeedRow }))) : null;
