import { Gem } from "lucide-react";
import { Link } from "react-router";

import { useSubscriptionQuota } from "@/hooks/use-subscription-quota";
import { orderedQuotaWindows, quotaWindowEndText } from "@/lib/subscription-display";
import { cn } from "@/lib/utils";
import { useUserStore } from "@/stores/use-user-store";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";

// 侧栏套餐额度卡：未订阅或功能关闭时不渲染；位于存储卡与用户卡之间。
// 展开态把每个启用周期（日/周/月/一次性）各渲染一行进度条，不再只展示第一个周期。

function PlanGlyph() {
    return (
        <span className="app-workspace-sidebar-plan-icon" aria-hidden="true">
            <Gem strokeWidth={1.75} />
        </span>
    );
}

export function WorkspaceSidebarPlanQuota({ collapsed }: { collapsed: boolean }) {
    const user = useUserStore((state) => state.user);
    const subscriptionsEnabled = useUserStore((state) => state.features.subscriptionsEnabled);
    const { subscription, quota } = useSubscriptionQuota(user?.id, Boolean(user) && subscriptionsEnabled);

    if (!user || !subscriptionsEnabled || !subscription) return null;

    const windows = orderedQuotaWindows(quota);
    const primary = windows[0];
    const summary = primary ? `${primary.label}已用 ${primary.usedLabel} / ${primary.grantedLabel}` : "套餐额度已就绪";
    const windowEndTexts = windows.map((window) => quotaWindowEndText(window, subscription.expireAt));
    const quotaDescription = [summary, ...windows.flatMap((window, index) => windowEndTexts[index] ? [`${window.label}${windowEndTexts[index]}`] : [])].join("，");
    const expireText = `有效期至 ${new Date(subscription.expireAt).toLocaleDateString("zh-CN")}`;
    const tagTone = subscription.tags?.[0];

    if (collapsed) {
        return (
            <button
                type="button"
                className={cn("app-workspace-sidebar-plan is-collapsed", primary?.tone === "warn" && "is-warn", primary?.tone === "critical" && "is-critical")}
                title={`订阅套餐 ${subscription.planName}，${quotaDescription}`}
                aria-label={`订阅套餐，${quotaDescription}`}
                onClick={() => openWorkspaceWallet({ tab: "plans" })}
            >
                <PlanGlyph />
                {primary ? (
                    <span
                        className="app-workspace-sidebar-plan-track"
                        role="progressbar"
                        aria-label="套餐额度使用进度"
                        aria-valuemin={0}
                        aria-valuemax={100}
                        aria-valuenow={Math.round(primary.percent)}
                        aria-valuetext={summary}
                    >
                        <span style={{ width: `${primary.percent}%` }} />
                    </span>
                ) : null}
            </button>
        );
    }

    return (
        <Link
            to="/"
            className={cn(
                "app-workspace-sidebar-plan",
                primary?.tone === "warn" && "is-warn",
                primary?.tone === "critical" && "is-critical",
            )}
            title={`订阅套餐 ${subscription.planName}，${quotaDescription}。点击查看套餐详情`}
            aria-label={`订阅套餐，${quotaDescription}`}
            onClick={(event) => {
                event.preventDefault();
                openWorkspaceWallet({ tab: "plans" });
            }}
        >
            <PlanGlyph />
            <span className="app-workspace-sidebar-plan-body">
                <span className="app-workspace-sidebar-plan-copy">
                    <span className="app-workspace-sidebar-plan-name">
                        <span className="truncate">{subscription.planName}</span>
                        {tagTone ? (
                            <span
                                className="app-workspace-sidebar-plan-tag-dot"
                                style={tagTone.colorFg && tagTone.colorBg ? { color: tagTone.colorFg, backgroundColor: tagTone.colorBg } : undefined}
                                data-preset={tagTone.preset || undefined}
                                aria-hidden
                            />
                        ) : null}
                    </span>
                    <span className="app-workspace-sidebar-plan-meta">{expireText}</span>
                </span>
                <span className="app-workspace-sidebar-plan-windows">
                    {windows.map((window, index) => (
                        <span key={window.periodType} className="app-workspace-sidebar-plan-window">
                            <span className="app-workspace-sidebar-plan-window-copy">
                                <span className="app-workspace-sidebar-plan-window-label">{window.label}</span>
                                <span className="app-workspace-sidebar-plan-window-usage">
                                    {window.usedLabel} / {window.grantedLabel}
                                </span>
                            </span>
                            <span
                                className={cn(
                                    "app-workspace-sidebar-plan-track",
                                    window.tone === "warn" && "is-warn",
                                    window.tone === "critical" && "is-critical",
                                )}
                                role="progressbar"
                                aria-label={`${subscription.planName}${window.label}额度使用进度`}
                                aria-valuemin={0}
                                aria-valuemax={100}
                                aria-valuenow={Math.round(window.percent)}
                                aria-valuetext={`${window.label}已用 ${window.usedLabel} / ${window.grantedLabel}`}
                            >
                                <span style={{ width: `${window.percent}%` }} />
                            </span>
                            {windowEndTexts[index] ? <span className="app-workspace-sidebar-plan-window-refresh">{windowEndTexts[index]}</span> : null}
                        </span>
                    ))}
                </span>
            </span>
        </Link>
    );
}
