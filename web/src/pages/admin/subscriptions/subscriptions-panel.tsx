import { useEffect, useRef, useState } from "react";
import { App, Button, Input, Segmented } from "antd";
import { ArrowRightLeft, Pencil, Plus, RefreshCw, Search, Trash2 } from "lucide-react";

import { formatBytes } from "@/lib/image-utils";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { ApiError } from "@/services/api/request";
import {
    SUBSCRIPTION_PLAN_STATUS_LABELS,
    deleteAdminSubscriptionPlan,
    listAdminSubscriptionPlans,
    migrateAdminSubscriptionPlan,
    updateAdminSubscriptionPlan,
    type SubscriptionPlanStats,
    type SubscriptionPlanStatus,
    type SubscriptionPlanTag,
    type SubscriptionPlanView,
} from "@/services/api/subscriptions";
import {
    AdminRowActions,
    AdminStatTile,
    AdminStatusBadge,
    AdminTableEmpty,
    ListToolbar,
    PaginationBar,
} from "../components/admin-ui";
import { MigrationModal } from "./migration-modal";
import { PlanEditor } from "./plan-editor";
import {
    formatYuanFromFen,
    planBenefitsSummary,
    planQuotaSummary,
    planInputFromView,
    planTagDotStyle,
} from "./plan-editor-form";

type StatusFilter = "all" | SubscriptionPlanStatus;

const STATUS_FILTER_OPTIONS: Array<{ label: string; value: StatusFilter }> = [
    { label: "全部", value: "all" },
    { label: SUBSCRIPTION_PLAN_STATUS_LABELS[0], value: 0 },
    { label: SUBSCRIPTION_PLAN_STATUS_LABELS[1], value: 1 },
    { label: SUBSCRIPTION_PLAN_STATUS_LABELS[2], value: 2 },
];

export default function SubscriptionsPanel({
    editorOpen,
    onEditorOpenChange,
    editingPlan,
    onEditingPlanChange,
}: {
    editorOpen: boolean;
    onEditorOpenChange: (open: boolean) => void;
    editingPlan: SubscriptionPlanView | null;
    onEditingPlanChange: (plan: SubscriptionPlanView | null) => void;
}) {
    const { message } = App.useApp();
    const [plans, setPlans] = useState<SubscriptionPlanView[]>([]);
    const [stats, setStats] = useState<SubscriptionPlanStats | null>(null);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [listError, setListError] = useState("");
    const [status, setStatus] = useState<StatusFilter>("all");
    const [keyword, setKeyword] = useState("");
    const debouncedKeyword = useDebouncedValue(keyword);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [togglingIds, setTogglingIds] = useState<Set<string>>(() => new Set());
    const [migrationPlan, setMigrationPlan] = useState<SubscriptionPlanView | null>(null);
    const [migrating, setMigrating] = useState(false);
    const requestRef = useRef(0);

    const reload = async (targetPage = page, targetPageSize = pageSize, queryOverride?: { keyword?: string; status?: StatusFilter }) => {
        const requestId = ++requestRef.current;
        const queryKeyword = (queryOverride?.keyword ?? debouncedKeyword).trim();
        const queryStatus = queryOverride?.status ?? status;
        setLoading(true);
        setListError("");
        try {
            const result = await listAdminSubscriptionPlans({
                keyword: queryKeyword || undefined,
                status: queryStatus === "all" ? "" : queryStatus,
                page: targetPage,
                pageSize: targetPageSize,
            });
            if (requestId !== requestRef.current) return false;
            const lastPage = Math.max(1, Math.ceil(result.total / targetPageSize));
            if (targetPage > lastPage) {
                setPage(lastPage);
                return true;
            }
            setPlans(result.plans ?? []);
            setStats(result.stats ?? null);
            setTotal(result.total);
            return true;
        } catch (error) {
            if (requestId === requestRef.current) {
                const detail = error instanceof Error ? error.message : "读取订阅套餐失败";
                setListError(detail);
                message.error(detail);
            }
            return false;
        } finally {
            if (requestId === requestRef.current) setLoading(false);
        }
    };

    useEffect(() => {
        void reload(page, pageSize);
    }, [debouncedKeyword, status, page, pageSize]);

    const hasFilters = Boolean(keyword.trim()) || status !== "all";

    const openCreate = () => {
        onEditingPlanChange(null);
        onEditorOpenChange(true);
    };

    const openEdit = (plan: SubscriptionPlanView) => {
        onEditingPlanChange(plan);
        onEditorOpenChange(true);
    };

    const toggleStatus = async (plan: SubscriptionPlanView) => {
        if (togglingIds.has(plan.id)) return;
        const nextStatus: SubscriptionPlanStatus = plan.status === 0 ? 1 : 0;
        setTogglingIds((current) => new Set(current).add(plan.id));
        try {
            await updateAdminSubscriptionPlan(plan.id, { ...planInputFromView(plan), status: nextStatus });
            message.success(nextStatus === 0 ? "套餐已上架" : "套餐已下架");
            await reload(page, pageSize);
        } catch (error) {
            message.error(error instanceof Error ? error.message : nextStatus === 0 ? "上架套餐失败" : "下架套餐失败");
        } finally {
            setTogglingIds((current) => {
                const next = new Set(current);
                next.delete(plan.id);
                return next;
            });
        }
    };

    const deletePlan = async (plan: SubscriptionPlanView) => {
        try {
            await deleteAdminSubscriptionPlan(plan.id);
            message.success("套餐已删除");
            await reload(page, pageSize);
        } catch (error) {
            if (error instanceof ApiError && error.reason === "plan_migration_required") {
                message.warning("仍有生效订阅，请先迁移订阅后再删除");
                setMigrationPlan(plan);
            } else {
                message.error(error instanceof Error ? error.message : "删除套餐失败");
            }
        }
    };

    const confirmMigration = async (plan: SubscriptionPlanView, migration: { targetPlanId: string; compensateUnused: boolean }) => {
        setMigrating(true);
        try {
            const result = await migrateAdminSubscriptionPlan(plan.id, migration);
            message.success(`已迁移 ${result.activeSubscribers.toLocaleString("zh-CN")} 个生效订阅`);
            setMigrationPlan(null);
            await reload(page, pageSize);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "迁移订阅失败");
        } finally {
            setMigrating(false);
        }
    };

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-4 pt-4">
            <div className="grid overflow-hidden rounded-md border border-border sm:grid-cols-2 xl:grid-cols-4">
                <AdminStatTile label="套餐总数" value={stats ? stats.totalPlans.toLocaleString("zh-CN") : "--"} />
                <AdminStatTile label="开启中" value={stats ? stats.activePlans.toLocaleString("zh-CN") : "--"} />
                <AdminStatTile label="生效订阅数" value={stats ? stats.activeSubscribers.toLocaleString("zh-CN") : "--"} detail="当前处于有效期内的订阅" />
                <AdminStatTile label="本月新购" value={stats ? stats.monthlyNewPurchase.toLocaleString("zh-CN") : "--"} detail="自然月内新增的付费订阅" />
            </div>
            <ListToolbar
                active={hasFilters}
                onReset={() => {
                    setKeyword("");
                    setStatus("all");
                    setPage(1);
                }}
                trailing={
                    <div className="flex items-center gap-2">
                        <Button
                            type="text"
                            size="small"
                            icon={<RefreshCw className="size-3.5" />}
                            loading={loading}
                            onClick={() => {
                                void reload();
                            }}
                        >
                            刷新
                        </Button>
                        <Button type="primary" icon={<Plus className="size-4" />} onClick={openCreate}>
                            新增套餐
                        </Button>
                    </div>
                }
            >
                <Segmented
                    aria-label="按套餐状态筛选"
                    options={STATUS_FILTER_OPTIONS}
                    value={status}
                    onChange={(value) => {
                        setStatus(value as StatusFilter);
                        setPage(1);
                    }}
                />
                <Input
                    allowClear
                    aria-label="搜索订阅套餐"
                    autoComplete="off"
                    className="app-list-search w-56"
                    prefix={<Search className="size-4 text-foreground/40" />}
                    value={keyword}
                    placeholder="搜索套餐名称或介绍"
                    onChange={(event) => {
                        setKeyword(event.target.value);
                        setPage(1);
                    }}
                />
            </ListToolbar>
            <div className="admin-table-frame">
                <div className="min-h-0 flex-1 overflow-y-auto p-3" role="region" aria-label="订阅套餐列表">
                    {loading && plans.length === 0 ? (
                        <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
                            {Array.from({ length: 6 }).map((_, index) => (
                                <PlanCardSkeleton key={index} />
                            ))}
                        </div>
                    ) : plans.length === 0 ? (
                        <AdminTableEmpty
                            filtered={hasFilters}
                            title={listError ? "套餐读取失败" : hasFilters ? undefined : "暂无订阅套餐"}
                            description={listError || (hasFilters ? undefined : "创建套餐并配置规格、额度与权益后，用户即可在选购页订阅。")}
                            action={
                                !listError && !hasFilters ? (
                                    <Button type="primary" icon={<Plus className="size-4" />} onClick={openCreate}>
                                        创建首个套餐
                                    </Button>
                                ) : undefined
                            }
                        />
                    ) : (
                        <div className="grid items-start gap-3 md:grid-cols-2 2xl:grid-cols-3">
                            {plans.map((plan) => (
                                <PlanCard
                                    key={plan.id}
                                    plan={plan}
                                    toggling={togglingIds.has(plan.id)}
                                    onEdit={() => openEdit(plan)}
                                    onMigrate={() => setMigrationPlan(plan)}
                                    onToggleStatus={() => void toggleStatus(plan)}
                                    onDelete={() => void deletePlan(plan)}
                                />
                            ))}
                        </div>
                    )}
                </div>
                <div className="admin-table-pagination">
                    <PaginationBar
                        alwaysShow
                        current={page}
                        pageSize={pageSize}
                        total={total}
                        onChange={(nextPage, nextPageSize) => {
                            setPage(nextPageSize !== pageSize ? 1 : nextPage);
                            setPageSize(nextPageSize);
                        }}
                    />
                </div>
            </div>

            <PlanEditor
                key={editingPlan?.id || "create"}
                open={editorOpen}
                plan={editingPlan}
                onClose={() => onEditorOpenChange(false)}
                onSaved={() => {
                    void reload(page, pageSize);
                }}
            />
            {migrationPlan ? (
                <MigrationModal
                    open
                    plan={migrationPlan}
                    subscribersTotal={migrationPlan.activeSubscribers}
                    loading={migrating}
                    onCancel={() => setMigrationPlan(null)}
                    onConfirm={(migration) => confirmMigration(migrationPlan, migration)}
                />
            ) : null}
        </div>
    );
}

function PlanStatusBadge({ status }: { status: SubscriptionPlanStatus }) {
    const tone = status === 0 ? "success" : status === 1 ? "warning" : "neutral";
    return <AdminStatusBadge label={SUBSCRIPTION_PLAN_STATUS_LABELS[status]} tone={tone} />;
}

function PlanTagDot({ tag }: { tag: SubscriptionPlanTag }) {
    const style = planTagDotStyle(tag);
    return (
        <span className="rounded px-1.5 py-0.5 text-xs leading-4" style={{ color: style.color, backgroundColor: style.background }}>
            {tag.text}
        </span>
    );
}

function PlanCard({
    plan,
    toggling,
    onEdit,
    onMigrate,
    onToggleStatus,
    onDelete,
}: {
    plan: SubscriptionPlanView;
    toggling: boolean;
    onEdit: () => void;
    onMigrate: () => void;
    onToggleStatus: () => void;
    onDelete: () => void;
}) {
    const quotaSummary = planQuotaSummary(plan);
    const benefitsSummary = planBenefitsSummary(plan);
    if (plan.benefits?.storageBytes > 0) benefitsSummary.push(`空间 ${formatBytes(plan.benefits.storageBytes)}`);
    const validityDays = [...new Set((plan.specs ?? []).map((spec) => spec.validityDays))];
    const hasActiveSpecs = (plan.specs ?? []).some((spec) => spec.status === 0);

    return (
        <article className="flex min-w-0 flex-col gap-3 rounded-md border border-border bg-surface p-4">
            <header className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                        <h3 className="truncate text-sm font-semibold text-foreground">{plan.name}</h3>
                        {(plan.tags ?? []).map((tag, index) => (
                            <PlanTagDot key={`${tag.text}-${index}`} tag={tag} />
                        ))}
                    </div>
                    <p className="mt-1 line-clamp-2 min-h-4 text-xs text-foreground/60">{plan.description || "未填写介绍"}</p>
                </div>
                <div className="shrink-0">
                    <PlanStatusBadge status={plan.status} />
                </div>
            </header>
            {plan.specs?.length ? (
                <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
                    {plan.specs.map((spec) => (
                        <span key={spec.id} className="text-sm font-semibold tabular-nums text-foreground">
                            {formatYuanFromFen(spec.priceFen)}
                            {spec.originalPriceFen > spec.priceFen ? (
                                <span className="ml-1 text-xs font-normal text-foreground/45 line-through">{formatYuanFromFen(spec.originalPriceFen)}</span>
                            ) : null}
                            <span className="ml-1.5 text-xs font-normal text-foreground/50">{spec.name}</span>
                        </span>
                    ))}
                </div>
            ) : (
                <div className="text-xs text-foreground/45">未配置规格</div>
            )}
            <dl className="grid gap-1.5 text-xs text-foreground/70">
                <div className="flex gap-2">
                    <dt className="shrink-0 text-foreground/45">有效期</dt>
                    <dd className="min-w-0">{validityDays.length ? `${validityDays.join(" / ")} 天` : "--"}</dd>
                </div>
                <div className="flex gap-2">
                    <dt className="shrink-0 text-foreground/45">额度</dt>
                    <dd className="min-w-0">{quotaSummary.length ? quotaSummary.join(" · ") : "未配置额度"}</dd>
                </div>
                {benefitsSummary.length ? (
                    <div className="flex gap-2">
                        <dt className="shrink-0 text-foreground/45">权益</dt>
                        <dd className="min-w-0">{benefitsSummary.join(" · ")}</dd>
                    </div>
                ) : null}
            </dl>
            <footer className="mt-auto flex items-center justify-between gap-2 border-t border-border pt-3">
                <span className="text-xs text-foreground/55">
                    生效订阅 <span className="font-medium tabular-nums text-foreground">{plan.activeSubscribers.toLocaleString("zh-CN")}</span>
                    {hasActiveSpecs ? null : <span className="ml-2 text-foreground/45">无可售规格</span>}
                </span>
                <AdminRowActions
                    visibleActionCount={3}
                    primary={{ label: "编辑", icon: <Pencil className="size-3.5" />, onClick: onEdit }}
                    actions={[
                        { key: "migrate", label: "迁移", icon: <ArrowRightLeft className="size-3.5" />, disabled: plan.activeSubscribers <= 0, onClick: onMigrate },
                        {
                            key: "toggle",
                            label: plan.status === 0 ? "下架" : "上架",
                            disabled: toggling,
                            onClick: onToggleStatus,
                        },
                        {
                            key: "delete",
                            label: "删除",
                            icon: <Trash2 className="size-3.5" />,
                            danger: true,
                            confirm: {
                                title: `删除套餐「${plan.name}」？`,
                                description: "仍有生效订阅时需要先迁移；删除后不可恢复。",
                                okText: "确认删除",
                            },
                            onClick: onDelete,
                        },
                    ]}
                />
            </footer>
        </article>
    );
}

function PlanCardSkeleton() {
    return (
        <div className="flex flex-col gap-3 rounded-md border border-border bg-surface p-4" aria-hidden="true">
            <div className="flex items-center justify-between gap-2">
                <div className="h-4 w-28 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 10%, transparent)" }} />
                <div className="h-4 w-10 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 7%, transparent)" }} />
            </div>
            <div className="h-3 w-full rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 7%, transparent)" }} />
            <div className="h-4 w-20 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 10%, transparent)" }} />
            <div className="grid gap-2">
                <div className="h-3 w-3/4 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 7%, transparent)" }} />
                <div className="h-3 w-2/3 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 7%, transparent)" }} />
            </div>
            <div className="mt-auto flex items-center justify-between border-t border-border pt-3">
                <div className="h-3 w-16 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 7%, transparent)" }} />
                <div className="h-6 w-24 rounded" style={{ background: "color-mix(in srgb, var(--admin-text) 7%, transparent)" }} />
            </div>
        </div>
    );
}
