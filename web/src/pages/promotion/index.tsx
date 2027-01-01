import { useQuery } from "@tanstack/react-query";
import { App, Button, Table, Tabs, Tag } from "antd";
import { Copy, Link2 } from "lucide-react";
import { lazy, Suspense, useState } from "react";
import { Navigate } from "react-router";
import { PaginationBar, WorkspacePage } from "@/components/layout/workspace-page";
import { WorkspaceErrorState, WorkspaceLoadingState } from "@/components/layout/workspace-state";
import { getPromotionAccess } from "@/services/api/promotion";
import {
    formatReferralCredits,
    formatReferralRate,
    formatReferralYuan,
    getReferralOverview,
    listReferralCommissions,
    referralLink,
    type ReferralCommission,
} from "@/services/api/referral";
import { useUserStore } from "@/stores/use-user-store";
import { PromotionCustomersPanel } from "./customers";
import { PromotionInvitationsPanel } from "./invitations";
import { PromotionL2StatementsPanel } from "./l2-statements";
import { PromotionNoticeGate } from "./notice";
import { PromotionPayoutPanel } from "./payout-account";
import { PromotionStatementsPanel } from "./statements";
import "@/pages/admin/promotion-ui.css";

const ReferralPage = lazy(() => import("@/pages/referral"));

function PartnerInviteLinkCard({ role, code, loading }: { role: string; code: string; loading: boolean }) {
    const { message } = App.useApp();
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
        <section className="promo-invite-card">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                        <Link2 className="size-4 text-primary" aria-hidden />
                        <h2 className="text-sm font-semibold">我的专属邀请链接</h2>
                        <span className={`promo-pill ${role === "l2" ? "promo-pill-l2" : "promo-pill-partner"}`}>
                            {role === "l2" ? "合作级 · 二级" : "合作级"}
                        </span>
                        {code ? <span className="promo-code-chip">{code}</span> : null}
                    </div>
                    <p className="text-xs text-muted-foreground">
                        新用户通过该链接注册后将自动成为你的归属客户，按有效消费毛利月结；升级前已邀请的老客户沿用原规则。
                    </p>
                </div>
                <Button size="small" icon={<Copy className="size-3.5" />} disabled={!code} onClick={() => void copyText(code, "推广码")}>
                    复制推广码
                </Button>
            </div>
            {link ? (
                <div className="promo-invite-link-bar">
                    <span className="promo-invite-url">{link}</span>
                    <Button type="primary" size="small" icon={<Copy className="size-3.5" />} loading={loading} onClick={() => void copyText(link, "专属邀请链接")}>
                        复制链接
                    </Button>
                </div>
            ) : null}
        </section>
    );
}

function PartnerLegacyCommissionsPanel() {
    const [page, setPage] = useState(1);
    const commissions = useQuery({
        queryKey: ["referral", "commissions", "legacy", page],
        queryFn: () => listReferralCommissions({ page, pageSize: 15 }),
    });

    return (
        <div className="space-y-4">
            <p className="text-xs text-muted-foreground">
                以下为你成为合作人之前通过普通推广获得的充值返积分历史记录，仅作只读留存；成为合作人后新邀请客户的收益请在「月度账单」中查看。
            </p>
            <Table<ReferralCommission>
                size="small"
                rowKey="id"
                loading={commissions.isFetching}
                dataSource={commissions.data?.commissions ?? []}
                pagination={false}
                locale={{ emptyText: "暂无历史返积分记录" }}
                columns={[
                    { title: "被邀请用户", dataIndex: "inviteeName" },
                    { title: "充值金额", dataIndex: "orderAmountFen", width: 120, render: (v: number) => formatReferralYuan(v) },
                    { title: "返佣比例", dataIndex: "rateBasisPoints", width: 100, render: (v: number) => formatReferralRate(v) },
                    { title: "返佣积分", dataIndex: "commissionMicrocredits", width: 130, render: (v: number) => <Tag color="green">+{formatReferralCredits(v)} 积分</Tag> },
                    {
                        title: "入账时间",
                        dataIndex: "createdAt",
                        width: 190,
                        render: (v: string) => new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }),
                    },
                ]}
            />
            <PaginationBar current={page} pageSize={15} total={commissions.data?.total ?? 0} onChange={setPage} />
        </div>
    );
}

export default function PromotionPage() {
    const userId = useUserStore((s) => s.user?.id);
    const referralAvailable = useUserStore((s) => s.referralAvailable);
    const [viewingStatement, setViewingStatement] = useState(false);
    const access = useQuery({
        queryKey: ["promotion-access", userId],
        queryFn: getPromotionAccess,
        enabled: Boolean(userId),
        retry: false,
        refetchOnMount: "always",
    });
    const overview = useQuery({
        queryKey: ["referral", "overview"],
        queryFn: getReferralOverview,
        enabled: Boolean(userId && access.data?.enabled),
        retry: false,
    });

    if (!userId) return <Navigate to="/" replace />;
    if (access.isPending || !access.isFetchedAfterMount) return <WorkspaceLoadingState />;
    if (access.isError) return <WorkspaceErrorState onRetry={() => void access.refetch()} />;

    if (!access.data?.enabled) {
        if (access.data?.pendingInvitationCount) {
            return (
                <WorkspacePage className="promotion-page">
                    <div className="mx-auto w-full max-w-7xl space-y-5 pb-8">
                        <h1 className="text-xl font-semibold">推广中心</h1>
                        <PromotionInvitationsPanel userId={userId} />
                    </div>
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
            <WorkspacePage className="promotion-page">
                <div className="mx-auto w-full max-w-7xl space-y-5 pb-8">
                    <h1 className="text-xl font-semibold">推广中心</h1>
                    <PromotionInvitationsPanel userId={userId} />
                </div>
            </WorkspacePage>
        );
    }

    const legacyCommissionCount = overview.data?.stats.commissionCount ?? 0;

    return (
        <WorkspacePage className="promotion-page">
            <div className="mx-auto w-full max-w-7xl space-y-5 pb-8">
                <h1 className="text-xl font-semibold">推广中心</h1>
                <PromotionNoticeGate key={userId}>
                    <div className="space-y-4">
                        {!viewingStatement ? <PartnerInviteLinkCard role={access.data.role} code={overview.data?.code || ""} loading={overview.isPending} /> : null}
                        <Tabs
                            tabBarStyle={viewingStatement ? { display: "none" } : undefined}
                            onChange={() => setViewingStatement(false)}
                            items={[
                                {
                                    key: "statements",
                                    label: "月度账单",
                                    children:
                                        access.data.role === "l2" ? (
                                            <PromotionL2StatementsPanel key={userId} userId={userId} onDetailChange={setViewingStatement} />
                                        ) : (
                                            <PromotionStatementsPanel key={userId} onDetailChange={setViewingStatement} />
                                        ),
                                },
                                ...(access.data.role === "l1"
                                    ? [{ key: "invitations", label: "我的二级代理", children: <PromotionInvitationsPanel userId={userId} access={access.data} /> }]
                                    : []),
                                { key: "customers", label: "客户", children: <PromotionCustomersPanel access={access.data} /> },
                                { key: "payout", label: "收款方式", children: <PromotionPayoutPanel /> },
                                ...(legacyCommissionCount > 0
                                    ? [{ key: "legacy-commissions", label: `历史返积分（${legacyCommissionCount}）`, children: <PartnerLegacyCommissionsPanel /> }]
                                    : []),
                            ]}
                        />
                    </div>
                </PromotionNoticeGate>
            </div>
        </WorkspacePage>
    );
}
