import { promotionDecimal } from "@/services/api/promotion";

export function formatPromotionMonth(month: string): string {
    const match = /^(\d{4})-(\d{2})$/.exec((month || "").trim());
    if (!match) return month || "—";
    return `${match[1]} 年 ${Number(match[2])} 月`;
}

/** 统一人民币格式化：至少两位小数，保留有效厘位（如 0.003），千分位，零值标记。 */
export function formatPromotionYuan(raw: string | undefined | null, forceNegative = false): { text: string; isZero: boolean } {
    if (raw == null || raw === "") return { text: "¥0.00", isZero: true };
    const clean = promotionDecimal(String(raw).trim());
    const negative = forceNegative || clean.startsWith("-");
    const unsigned = clean.replace(/^-/, "");
    const [intRaw = "0", fracRaw = ""] = unsigned.split(".");
    const intNum = Number(intRaw);
    const intFormatted = Number.isFinite(intNum) ? intNum.toLocaleString("en-US") : intRaw;
    const frac = fracRaw.length >= 2 ? fracRaw : fracRaw.padEnd(2, "0");
    const isZero = /^0+$/.test(intRaw) && /^0*$/.test(fracRaw);
    const prefix = !isZero && negative ? "−¥" : "¥";
    return { text: `${prefix}${intFormatted}.${frac}`, isZero };
}

export function formatBeijingTime(value: string | null | undefined, empty = "待处理"): string {
    if (!value) return empty;
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", {
        timeZone: "Asia/Shanghai",
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        hour12: false,
    });
}

export function maskPayoutAccount(raw: string | undefined | null): string {
    const trimmed = (raw || "").trim();
    if (!trimmed) return "";
    if (trimmed.includes("@")) {
        const [local, domain] = trimmed.split("@");
        const head = local.slice(0, Math.min(2, local.length));
        return `${head}***@${domain}`;
    }
    if (trimmed.length <= 6) return `${trimmed.slice(0, 1)}***${trimmed.slice(-1)}`;
    return `${trimmed.slice(0, 4)} **** ${trimmed.slice(-4)}`;
}

export function isLikelyUuid(value: string | undefined | null): boolean {
    const trimmed = (value || "").trim();
    return /^[0-9a-f]{24,36}$/i.test(trimmed) || /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(trimmed);
}
