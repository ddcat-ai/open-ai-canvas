import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Table } from "antd";
import { RefreshCw } from "lucide-react";
import { beijingTime } from "@/pages/promotion/customers";
import { getPromotionOwnershipHistory, type PromotionOwnershipHistory } from "@/services/api/promotion-admin";
import { useUserStore } from "@/stores/use-user-store";

const stateLabels: Record<PromotionOwnershipHistory["state"], string> = {
    current: "当前生效",
    scheduled: "待生效",
    history: "历史归属",
};

const reasonMap: Record<string, string> = {
    "bind:admin": "管理员手动绑定",
    "bind:referral": "邀请链接自动绑定",
    "bind:register": "注册时自动绑定",
    "unbind:admin": "管理员解除绑定",
    "transfer:admin": "管理员调整归属",
    "transfer:company": "管理员转移企业归属",
    "transfer:partner": "合作人转接客户",
    "disable:l2": "二级推广停用",
    "邀请链接注册": "邀请链接自动绑定",
};

function formatReason(raw: string): string {
    const trimmed = (raw || "").trim();
    if (!trimmed) return "归属变更";
    const mapped = reasonMap[trimmed] || reasonMap[trimmed.toLowerCase()];
    if (mapped) return mapped;
    if (/^[a-z0-9_]+:[a-z0-9_-]+$/i.test(trimmed)) return "其他归属变更";
    return trimmed;
}

function formatOperator(raw: string, resolveUser?: (id: string) => { primary: string; username: string }): string {
    const trimmed = (raw || "").trim();
    if (!trimmed || trimmed.startsWith("system:")) return "系统自动";
    if (resolveUser) {
        const hit = resolveUser(trimmed);
        if (hit.primary && hit.primary !== trimmed) return hit.primary;
    }
    if (/^[0-9a-f]{24,36}$/i.test(trimmed)) return "管理员";
    return trimmed;
}

function formatPartner(id: string, resolveUser?: (id: string) => { primary: string; username: string }): string {
    if (!id) return "未绑定";
    if (resolveUser) {
        const hit = resolveUser(id);
        if (hit.primary && hit.primary !== id) return hit.username ? `${hit.primary} (@${hit.username})` : hit.primary;
    }
    if (/^[0-9a-f]{24,36}$/i.test(id)) return "已注销推广人";
    return id;
}

export function PromotionOwnershipHistoryPanel({
    partnerId,
    resolveUser,
}: {
    partnerId: string;
    resolveUser?: (id: string) => { primary: string; username: string };
}) {
    const actorId = useUserStore((s) => s.user?.id);
    const query = useQuery({
        queryKey: ["promotion-ownership-history", actorId, partnerId],
        queryFn: () => getPromotionOwnershipHistory(partnerId),
        retry: false,
    });

    return (
        <section className="space-y-4">
            <div className="flex items-center justify-between gap-3">
                <h3 className="text-sm font-semibold">客户归属变更记录</h3>
                <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={query.isFetching} onClick={() => void query.refetch()}>
                    刷新
                </Button>
            </div>
            {query.error ? <Alert type="error" showIcon title={query.error instanceof Error ? query.error.message : "读取归属历史失败"} /> : null}
            <Table<PromotionOwnershipHistory>
                size="middle"
                rowKey="id"
                loading={query.isFetching}
                dataSource={query.data?.items || []}
                pagination={{ pageSize: 10, showSizeChanger: false, hideOnSinglePage: true }}
                locale={{ emptyText: "暂无归属变更记录" }}
                columns={[
                    {
                        title: "客户",
                        render: (_, row) => {
                            const isCompany = row.customerType === "company";
                            const name = isCompany ? row.companyName || "未命名企业" : row.customerLabel || "未命名客户";
                            return (
                                <div className="flex flex-wrap items-center gap-2">
                                    <span className="font-medium text-foreground">{name}</span>
                                    <span className={`promo-pill ${isCompany ? "promo-pill-l2" : "promo-pill-partner"}`}>
                                        {isCompany ? "企业" : "个人"}
                                    </span>
                                </div>
                            );
                        },
                    },
                    {
                        title: "归属推广人",
                        dataIndex: "partnerId",
                        render: (id: string) => <span className="text-sm">{formatPartner(id, resolveUser)}</span>,
                    },
                    {
                        title: "状态",
                        dataIndex: "state",
                        width: 110,
                        render: (state: PromotionOwnershipHistory["state"]) => (
                            <span className={`promo-status ${state === "current" ? "is-active" : ""}`}>
                                <span className={`promo-dot ${state === "current" ? "is-active" : ""}`} aria-hidden />
                                {stateLabels[state]}
                            </span>
                        ),
                    },
                    {
                        title: "生效区间",
                        width: 220,
                        render: (_, row) => (
                            <span className="text-xs text-muted-foreground">
                                {row.endsAt ? `${beijingTime(row.startsAt)} ～ ${beijingTime(row.endsAt)}` : `${beijingTime(row.startsAt)} 起`}
                            </span>
                        ),
                    },
                    {
                        title: "变更说明",
                        render: (_, row) => (
                            <div className="space-y-0.5">
                                <div className="text-sm text-foreground">{formatReason(row.reason)}</div>
                                <div className="text-xs text-muted-foreground">操作人：{formatOperator(row.operator, resolveUser)}</div>
                            </div>
                        ),
                    },
                ]}
            />
        </section>
    );
}
