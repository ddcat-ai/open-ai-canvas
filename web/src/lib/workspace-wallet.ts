import { workspacePath, workspaceTeamId } from "./workspace-routes";

export const WORKSPACE_WALLET_OPEN_EVENT = "wallet:open";

export type WorkspaceWalletOpenDetail = {
    paymentOrderId?: string;
    paymentInvalid?: boolean;
    tab?: "topup" | "storage" | "redeem" | "income" | "history" | "plans" | "orders";
    /** 积分超市模式：只展示充值、订阅套餐与存储空间。 */
    market?: boolean;
    /** 积分余额模式：只展示兑换、订单和积分消耗历史。 */
    balance?: boolean;
    /** 充值页的商品分类，默认“全部”。 */
    category?: "all" | "credits" | "storage";
    /** 打开积分中心时优先选中的商品。 */
    productId?: string;
    /** 打开订阅套餐时优先选中的规格。 */
    planSpecId?: string;
    /** 选好套餐规格后直接进入支付确认，不再让用户二次点击订阅。 */
    autoCheckout?: boolean;
};

/** 工作台任意入口打开积分中心弹窗，不再进入独立钱包页。 */
export function openWorkspaceWallet(detail: WorkspaceWalletOpenDetail = {}) {
    if (workspaceTeamId) {
        window.location.assign(workspacePath("/wallet"));
        return;
    }
    window.dispatchEvent(new CustomEvent<WorkspaceWalletOpenDetail>(WORKSPACE_WALLET_OPEN_EVENT, { detail }));
}
