import { currentLocale, translate } from "@/i18n";
import { DEFAULT_LOCALE } from "@/i18n/locales";

// 这些原因的含义足够明确，非中文界面可直接用本地化文案替换后端中文 msg；
// 其他原因（invalid_argument、conflict 等）的具体信息只在 msg 里，保留原文。
const LOCALIZED_REASONS = new Set<string>([
    "unauthorized",
    "forbidden",
    "not_found",
    "rate_limited",
    "quota_exceeded",
    "agent_history_capacity_exceeded",
    "storage_capacity_exceeded",
    "storage_read_only",
    "unavailable",
    "timeout",
    "bad_gateway",
    "upstream_dns_failed",
    "internal",
]);

/** 返回面向用户的错误文案：中文界面保留后端原文，其他语言对明确的 reason 使用本地化文案。 */
export function localizedApiErrorMessage(reason: string | undefined, fallback: string): string {
    if (!reason || currentLocale() === DEFAULT_LOCALE || !LOCALIZED_REASONS.has(reason)) return fallback;
    return translate(`errors.reason.${reason}`);
}
