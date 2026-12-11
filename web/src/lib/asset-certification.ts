// 素材认证角标的纯派生规则：认证是否过期、角标文案与状态色调。
//
// 归属重划到核心：这几条规则的输入只有核心的素材记录类型（Asset / ArkCertification），
// 不依赖方舟域的类型与实现。画布节点与素材库卡片要在渲染时同步算出角标，
// 走域内动态 import 会让角标晚一帧才出现；域内的实现与费用/额度规则仍留在方舟域。

import type { ArkCertification, Asset } from "@/stores/use-asset-store";

/**
 * 方舟素材 ID 只对应素材库里认证时的那张图。画布节点换过图片（存储键不同）后不再引用该 ID，
 * 也不显示认证标识；节点或素材缺少存储键时无法比对，按绑定关系处理。
 */
export function arkAssetMatchesImage(asset: Asset, storageKey: string | undefined) {
    if (asset.kind !== "image") return false;
    return !asset.data.storageKey || !storageKey || asset.data.storageKey === storageKey;
}

export function arkCertificationExpired(certification: ArkCertification | undefined, now = Date.now()) {
    if (!certification?.expiresAt) return false;
    const time = Date.parse(certification.expiresAt);
    return Number.isFinite(time) && time <= now;
}

/** i18n 键：方舟认证角标。 */
export function arkCertificationBadgeKey(certification: ArkCertification) {
    return arkCertificationExpired(certification) ? "library.ark.badge.expired" : `library.ark.badge.${certification.kind}`;
}

export function arkAssetStatusTone(status: string): "neutral" | "success" | "warning" | "error" | "loading" {
    if (status === "active") return "success";
    if (status === "processing") return "loading";
    if (status === "pending_review") return "warning";
    if (status === "rejected" || status === "failed") return "error";
    return "neutral";
}

export function formatArkDate(value: string | undefined, locale: string) {
    if (!value) return "";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    return date.toLocaleDateString(locale, { year: "numeric", month: "2-digit", day: "2-digit" });
}
