import { useQuery } from "@tanstack/react-query";
import { App, Button, Tabs, Tag } from "antd";
import { Copy, Link2 } from "lucide-react";
import { lazy, Suspense } from "react";
import { Navigate } from "react-router";
import { WorkspaceErrorState, WorkspaceLoadingState } from "@/components/layout/workspace-state";
import { WorkspacePage } from "@/components/layout/workspace-page";
import { getPromotionAccess } from "@/services/api/promotion";
import { getReferralOverview, referralLink } from "@/services/api/referral";
import { useUserStore } from "@/stores/use-user-store";
import { PromotionCustomersPanel } from "./customers";
import { PromotionInvitationsPanel } from "./invitations";
import { PromotionL2StatementsPanel } from "./l2-statements";
import { PromotionNoticeGate } from "./notice";
import { PromotionPayoutPanel } from "./payout-account";
import { PromotionStatementsPanel } from "./statements";

const ReferralPage = lazy(() => import("@/pages/referral"));

function PartnerInviteLinkCard({ role }: { role: string }) {
    const { message } = App.useApp();
    const overview = useQuery({ queryKey: ["referral", "overview"], queryFn: getReferralOverview, retry: false });
    const code = overview.data?.code || "";
    const link = code ? referralLink(code) : "";

    const copyText = async (value: string, label: string) => {
        if (!value) return;
        try {
            await navigator.clipboard.writeText(value);
            message.success(`已复制${label}`);
        } catch {
            message.error("复制失败，请手动复制");
        }
    };

    return (
        <section className="rounded-xl border border-border bg-card/80 p-4 shadow-xs">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                        <Link2 className="size-4 text-primary" aria-hidden />
                        <h2 className="text-sm font-semibold">我的专属客户邀请链接</h2>
                        <Tag color="blue">{role === "l2" ? "二级合作人" : "一级合作人"}</Tag>
                        {code ? <Tag className="font-mono">{code}</Tag> : null}
                    </div>
                    <p className="text-xs text-muted-foreground">新用户通过该链接注册后将自动绑定为你的直属客户，后续消费自动计入你的月度推广账单（不再重复发放充值返积分）。</p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <Button size="small" icon={<Copy className="size-3.5" />} disabled={!code} onClick={() => void copyText(code, "推广码")}>
                        复制推广码
                    </Button>
                    <Button type="primary" size="small" icon={<Copy className="size-3.5" />} loading={overview.isPending} disabled={!link} onClick={() => void copyText(link, "专属邀请链接")}>
                        复制邀请链接
                    </Button>
                </div>
            </div>
            {link ? <div className="mt-3 truncate rounded-lg bg-muted/60 px-3 py-2 font-mono text-xs text-foreground/80">{link}</div> : null}
        </section>
    );
}

export default function PromotionPage() {
    const userId = useUserStore((s) => s.user?.id);
    const referralAvailable = useUserStore((s) => s.referralAvailable);
    const access = useQuery({ queryKey: ["promotion-access", userId], queryFn: getPromotionAccess, enabled: Boolean(userId), retry: false, refetchOnMount: "always" });
    if (!userId) return <Navigate to="/" replace />;
    if (access.isPending || !access.isFetchedAfterMount) return <WorkspaceLoadingState />;
    if (access.isError) return <WorkspaceErrorState onRetry={() => void access.refetch()} />;
    if (!access.data?.enabled) {
        if (access.data?.pendingInvitationCount) {
            return (
                <WorkspacePage>
                    <PromotionInvitationsPanel userId={userId} />
                </WorkspacePage>
            );
        }
        if (referralAvailable) {
            return (
                <Suspense fallback={<WorkspaceLoadingState />}>
                    <ReferralPage />
                </Suspense>
            );
        }
        return (
            <WorkspacePage>
                <PromotionInvitationsPanel userId={userId} />
            </WorkspacePage>
        );
    }
    return (
        <WorkspacePage className="promotion-page">
            <div className="mx-auto w-full max-w-7xl space-y-5 pb-8">
                <h1 className="text-xl font-semibold">推广中心</h1>
                <PromotionNoticeGate key={userId}>
                    <div className="space-y-4">
                        <PartnerInviteLinkCard role={access.data.role} />
                        <Tabs
                            items={[
                                { key: "statements", label: "月度账单", children: access.data.role === "l2" ? <PromotionL2StatementsPanel key={userId} userId={userId} /> : <PromotionStatementsPanel key={userId} /> },
                                ...(access.data.role === "l1" ? [{ key: "invitations", label: "我的二级代理", children: <PromotionInvitationsPanel userId={userId} access={access.data} /> }] : []),
                                { key: "customers", label: "客户", children: <PromotionCustomersPanel access={access.data} /> },
                                { key: "payout", label: "收款方式", children: <PromotionPayoutPanel /> },
                            ]}
                        />
                    </div>
                </PromotionNoticeGate>
            </div>
        </WorkspacePage>
    );
}
