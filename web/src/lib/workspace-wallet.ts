export const WORKSPACE_WALLET_OPEN_EVENT = "wallet:open";

export type WorkspaceWalletOpenDetail = {
    paymentOrderId?: string;
    paymentInvalid?: boolean;
    tab?: "topup" | "storage" | "redeem" | "history" | "plans" | "orders";
    /** 积分超市模式：只展示充值与订阅套餐。 */
    market?: boolean;
    /** 充值页的商品分类，默认“全部”。 */
    category?: "all" | "credits" | "storage";
};

/** 工作台任意入口打开积分中心弹窗，不再进入独立钱包页。 */
export function openWorkspaceWallet(detail: WorkspaceWalletOpenDetail = {}) {
    window.dispatchEvent(new CustomEvent<WorkspaceWalletOpenDetail>(WORKSPACE_WALLET_OPEN_EVENT, { detail }));
}
