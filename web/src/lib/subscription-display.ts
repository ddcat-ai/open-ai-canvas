import { formatCredits } from "@/constant/credits";
import { formatStorageBytes } from "@/lib/account-storage-usage";
import type {
    PlanAllowedScopeNames,
    PlanBenefitsConfig,
    PlanQuotaConfig,
    PublicSubscriptionPlan,
    QuotaPeriodType,
    SubscriptionPlanTag,
    SubscriptionQuotaWindow,
} from "@/services/api/subscriptions";

// 订阅套餐展示纯函数：周期文案、额度摘要、权益摘要与权益说明注册表。
// 保持无副作用便于 bun test 覆盖；组件层只消费这些投影。

export const SUBSCRIPTION_QUOTA_ORDER: QuotaPeriodType[] = ["daily", "weekly", "monthly", "one_time"];

export const QUOTA_PERIOD_WINDOW_LABELS: Record<QuotaPeriodType, string> = {
    daily: "今日",
    weekly: "本周",
    monthly: "本月",
    one_time: "总额度",
};

export const QUOTA_PERIOD_TITLE_LABELS: Record<QuotaPeriodType, string> = {
    daily: "日额度",
    weekly: "周额度",
    monthly: "月额度",
    one_time: "一次性额度",
};

export type QuotaWindowDisplay = {
    periodType: QuotaPeriodType;
    periodEndAt: string;
    label: string;
    usedLabel: string;
    grantedLabel: string;
    percent: number;
    tone: "ok" | "warn" | "critical";
    full: boolean;
};

/** 周期额度行按 日→周→月→一次性 排序；未启用的窗口不产出。 */
export function orderedQuotaWindows(quota: SubscriptionQuotaWindow[] | undefined | null): QuotaWindowDisplay[] {
    if (!quota || quota.length === 0) return [];
    const byType = new Map<QuotaPeriodType, SubscriptionQuotaWindow>();
    for (const window of quota) {
        if (!byType.has(window.periodType)) byType.set(window.periodType, window);
    }
    const result: QuotaWindowDisplay[] = [];
    for (const periodType of SUBSCRIPTION_QUOTA_ORDER) {
        const window = byType.get(periodType);
        if (!window) continue;
        const granted = Math.max(0, window.granted || 0);
        const used = Math.max(0, window.used || 0);
        const percent = granted > 0 ? Math.min(100, (used / granted) * 100) : 0;
        result.push({
            periodType,
            periodEndAt: window.periodEndAt,
            label: QUOTA_PERIOD_WINDOW_LABELS[periodType],
            usedLabel: formatCredits(used),
            grantedLabel: formatCredits(granted),
            percent,
            tone: percent >= 90 ? "critical" : percent >= 70 ? "warn" : "ok",
            full: granted > 0 && used >= granted,
        });
    }
    return result;
}

export function quotaWindowEndText(window: Pick<SubscriptionQuotaWindow, "periodType" | "periodEndAt">, expireAt: string, now = new Date()): string | null {
    const end = new Date(window.periodEndAt);
    if (Number.isNaN(end.getTime())) return null;
    const expiry = new Date(expireAt);
    const date = `${end.getMonth() + 1}月${end.getDate()}日`;
    const year = end.getFullYear() === now.getFullYear() ? "" : `${end.getFullYear()}年`;
    const time = `${String(end.getHours()).padStart(2, "0")}:${String(end.getMinutes()).padStart(2, "0")}`;
    const isExpiry = window.periodType === "one_time" || (!Number.isNaN(expiry.getTime()) && end.getTime() >= expiry.getTime());
    return `${isExpiry ? "额度到期" : "下次刷新"} ${year}${date} ${time}`;
}

export function nextQuotaRefetchDelay(quota: SubscriptionQuotaWindow[] | undefined | null, now = Date.now()): number | false {
    const ends = quota?.map((window) => Date.parse(window.periodEndAt)).filter(Number.isFinite) ?? [];
    if (ends.length === 0) return false;
    const delay = Math.min(...ends) - now + 1_000;
    return delay > 0 ? Math.min(delay, 24 * 60 * 60 * 1_000) : 60_000;
}

/** 主进度条窗口：取启用周期顺序中的第一个（日 > 周 > 月 > 一次性）。 */
export function primaryQuotaWindow(quota: SubscriptionQuotaWindow[] | undefined | null): QuotaWindowDisplay | null {
    return orderedQuotaWindows(quota)[0] ?? null;
}

/** 其余周期文本行（组合额度时主窗口之外的展示，如"本周 320 / 1,000"）。 */
export function secondaryQuotaLines(quota: SubscriptionQuotaWindow[] | undefined | null): string[] {
    const windows = orderedQuotaWindows(quota);
    return windows.slice(1).map((window) => `${window.label} ${window.usedLabel} / ${window.grantedLabel}`);
}

/** 套餐积分 = 所有启用周期上限中的最小剩余额度。 */
export function planCreditsTotal(quota: SubscriptionQuotaWindow[] | undefined | null): number {
    if (!quota || quota.length === 0) return 0;
    return Math.min(...quota.map((window) => Math.max(0, (window.granted || 0) - (window.used || 0))));
}

export function enabledQuotaEntries(quota: PlanQuotaConfig | undefined | null): Array<{ type: QuotaPeriodType; amountMicrocredits: number }> {
    if (!quota) return [];
    const entries: Array<{ type: QuotaPeriodType; amountMicrocredits: number }> = [];
    if (quota.daily?.enabled) entries.push({ type: "daily", amountMicrocredits: quota.daily.amountMicrocredits || 0 });
    if (quota.weekly?.enabled) entries.push({ type: "weekly", amountMicrocredits: quota.weekly.amountMicrocredits || 0 });
    if (quota.monthly?.enabled) entries.push({ type: "monthly", amountMicrocredits: quota.monthly.amountMicrocredits || 0 });
    if (quota.oneTime?.enabled) entries.push({ type: "one_time", amountMicrocredits: quota.oneTime.amountMicrocredits || 0 });
    return entries;
}

/** 每个启用周期一行完整额度文案（如"日额度 10 积分"），积分中心套餐卡使用。 */
export function benefitSummaryQuotaLabels(quota: PlanQuotaConfig | undefined | null): string[] {
    return enabledQuotaEntries(quota).map(
        (entry) => `${QUOTA_PERIOD_TITLE_LABELS[entry.type]} ${formatCredits(entry.amountMicrocredits, 2)} 积分`,
    );
}

/** 套餐额度摘要：如"日额度 10 积分 · 月额度 50 积分"。 */
export function quotaSummaryText(quota: PlanQuotaConfig | undefined | null): string {
    const entries = enabledQuotaEntries(quota);
    if (entries.length === 0) return "未配置额度";
    return entries
        .map((entry) => `${QUOTA_PERIOD_TITLE_LABELS[entry.type]} ${formatCredits(entry.amountMicrocredits, 2)} 积分`)
        .join(" · ");
}

export type BenefitSummaryItem = {
    key: string;
    label: string;
    value: string;
    help?: string;
    /** scope 项专用：限定范围的展示名称列表；"all" 表示不限制。 */
    scopeNames?: PlanAllowedScopeNames | "all";
};

/** 权益问号 Popover 文案注册表（/prices 与积分中心共用）。 */
export const BENEFIT_HELP: Record<string, string> = {
    priority: "高峰期资源特别紧张时，会优先保障会员用户的使用体验。极端情况下会员用户也可能需要排队；会员等级越高，处理优先级越高。",
    concurrency: "同时排队或运行中的生成任务数量上限。",
    requests: "每分钟可发起的生成任务请求数上限。",
    storage: "会员可获得更大的素材与生成文件存储空间，上传与生成文件均计入。",
    earlyAccess: "新上线模型将先向拥有该权益的会员开放，之后逐步开放给全部用户。",
    inherits: "包含所选套餐的全部权益（不含额度）。",
};

export type PlanBenefitSource = Pick<PublicSubscriptionPlan, "benefits" | "allowedScope" | "allowedScopeNames">;

/** 权益摘要（积分中心卡片与 /prices 共用）：仅列出已配置的权益项，并附带可用渠道/模型范围项。 */
export function planBenefitItems(plan: PlanBenefitSource | undefined | null): BenefitSummaryItem[] {
    const benefits = plan?.benefits;
    if (!benefits) return [];
    const items: BenefitSummaryItem[] = [];
    if ((benefits.priorityLevel || 0) > 0) {
        items.push({
            key: "priority",
            // 优先级 1 是普通提升；更高等级按"高峰期优先处理"展示。
            label: benefits.priorityLevel > 1 ? "高峰期优先处理" : "任务优先处理",
            value: `优先级 ${benefits.priorityLevel}`,
            help: BENEFIT_HELP.priority,
        });
    }
    if ((benefits.maxConcurrentTasks || 0) > 0) {
        items.push({ key: "concurrency", label: "同时任务数", value: `${benefits.maxConcurrentTasks} 项`, help: BENEFIT_HELP.concurrency });
    }
    if ((benefits.requestsPerMinute || 0) > 0) {
        items.push({ key: "requests", label: "每分钟请求", value: `${benefits.requestsPerMinute} 次`, help: BENEFIT_HELP.requests });
    }
    if ((benefits.storageBytes || 0) > 0) {
        items.push({ key: "storage", label: "存储空间", value: formatStorageBytes(benefits.storageBytes), help: BENEFIT_HELP.storage });
    }
    if (benefits.newModelEarlyAccess) {
        items.push({ key: "earlyAccess", label: "新模型尝鲜", value: "优先开放", help: BENEFIT_HELP.earlyAccess });
    }
    const scope = plan.allowedScope;
    const names = plan.allowedScopeNames;
    const unrestricted = !scope || (scope.channelIds.length === 0 && scope.channelModelIds.length === 0);
    items.push({
        key: "scope",
        label: "可用渠道 / 模型",
        value: unrestricted ? "全部" : `${scope.channelIds.length} 渠道 / ${scope.channelModelIds.length} 模型`,
        scopeNames: unrestricted ? "all" : { channels: names?.channels ?? [], models: names?.models ?? [] },
    });
    return items;
}

/** /prices 对比表行 = 权益项，列 = 套餐；行集合取所有套餐权益的并集。 */
export function benefitComparisonRows(plans: PublicSubscriptionPlan[]): Array<{ key: string; label: string; help?: string; values: Array<string | null> }> {
    const rowsByKey = new Map<string, { key: string; label: string; help?: string; values: Array<string | null> }>();
    const itemKeyOrder = ["priority", "concurrency", "requests", "storage", "earlyAccess", "scope"];
    const perPlan = plans.map((plan) => planBenefitItems(plan));
    for (let planIndex = 0; planIndex < plans.length; planIndex += 1) {
        for (const item of perPlan[planIndex]) {
            let row = rowsByKey.get(item.key);
            if (!row) {
                row = { key: item.key, label: item.label, help: item.help, values: plans.map(() => null) };
                rowsByKey.set(item.key, row);
            }
            row.values[planIndex] = item.value;
        }
    }
    return itemKeyOrder.map((key) => rowsByKey.get(key)).filter((row): row is NonNullable<typeof row> => Boolean(row));
}

export type PlanTagTone = { className: string; style?: undefined } | { className?: string; style: { color: string; backgroundColor: string } };

/** 内置 7 色预设的样式映射（data-tone 由 globals.css 消费）。 */
export const PLAN_TAG_PRESETS = ["teal", "violet", "amber", "rose", "sky", "lime", "slate"] as const;

export function planTagTone(tag: SubscriptionPlanTag): PlanTagTone {
    if (tag.colorFg && tag.colorBg) {
        return { style: { color: tag.colorFg, backgroundColor: tag.colorBg } };
    }
    const preset = (PLAN_TAG_PRESETS as readonly string[]).includes(tag.preset || "") ? tag.preset! : "teal";
    return { className: `plan-tag is-${preset}` };
}

export function formatPlanPrice(priceFen: number): string {
    return `¥ ${(priceFen / 100).toFixed(2)}`;
}

export function planHasDiscount(spec: { priceFen: number; originalPriceFen: number }): boolean {
    return spec.originalPriceFen > spec.priceFen;
}
