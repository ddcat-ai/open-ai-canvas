import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Checkbox, Collapse, Drawer, Form, Grid, Input, InputNumber, Select, Skeleton, Switch as AntdSwitch, Table, Tabs, Tag } from "antd";
import {
    ArrowRight,
    ArrowUpRight,
    Check,
    Copy,
    FileText,
    Globe,
    Link2,
    Lock,
    Pencil,
    Plus,
    RefreshCw,
    Search,
    ShieldCheck,
    SlidersHorizontal,
    Sparkles,
    UserCheck,
    UserPlus,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { PaginationBar } from "@/components/layout/workspace-page";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { AppModal } from "@/components/ui/product/app-modal";
import { PromotionPayoutPanel } from "@/pages/promotion/payout-account";
import { PromotionStatementsPanel } from "@/pages/promotion/statements";
import { updateAdminUser } from "@/services/api/admin-users";
import { bindPromotionCustomer, getPromotionCustomers, getPromotionPartners, savePromotionPartner, type PromotionPartner } from "@/services/api/promotion";
import { disablePromotionL2 } from "@/services/api/promotion-admin";
import { getAdminPromotionRateChanges } from "@/services/api/promotion-rates";
import {
    formatReferralCredits,
    formatReferralRate,
    formatReferralYuan,
    getAdminReferralSetting,
    listAdminReferralCommissions,
    listAdminReferralInvitees,
    listAdminReferralMembers,
    referralLink,
    updateAdminReferralSetting,
    type AdminReferralMember,
    type ReferralCommission,
    type ReferralInvitee,
    type ReferralSetting,
} from "@/services/api/referral";
import { useUserStore } from "@/stores/use-user-store";
import { useAdminContext } from "./admin-context";
import { AdminPageFrame } from "./components/admin-shell";
import { PromotionCapSettings } from "./promotion-cap-settings";
import { PromotionCompanyBindingDialog } from "./promotion-company-binding-dialog";
import { PromotionDailyStatusPanel } from "./promotion-daily-status";
import { PromotionOwnershipHistoryPanel } from "./promotion-ownership-history";
import { PromotionRateChangesPanel } from "./promotion-rate-changes";
import "./promotion-ui.css";

type GradeFilter = "all" | "standard" | "partner";
type AccessScope = "off" | "all" | "assigned";

type PromoterMember = {
    userId: string;
    grade: "standard" | "partner";
    partnerLevel?: 1 | 2;
    enabled: boolean;
    partner?: PromotionPartner;
    referral?: AdminReferralMember;
    code: string;
    inviteeCount: number;
    commissionCount: number;
    commissionMicrocredits: number;
};

const RECORD_PAGE_SIZE = 15;
const LIST_PAGE_SIZE = 12;

function scopeFromSetting(setting?: ReferralSetting): AccessScope {
    if (!setting || !setting.enabled) return "off";
    return setting.mode === "assigned" ? "assigned" : "all";
}

function monogramOf(name: string): string {
    const trimmed = name.trim();
    if (!trimmed) return "推";
    return Array.from(trimmed)[0]?.toUpperCase() || "推";
}

function MemberReferralRecords({ inviterUserId, mode }: { inviterUserId: string; mode: "invitees" | "commissions" | "both" }) {
    const [inviteePage, setInviteePage] = useState(1);
    const [commissionPage, setCommissionPage] = useState(1);
    const showInvitees = mode === "invitees" || mode === "both";
    const showCommissions = mode === "commissions" || mode === "both";

    const invitees = useQuery({
        queryKey: ["admin", "referral", "invitees", inviterUserId, inviteePage],
        queryFn: () => listAdminReferralInvitees({ inviterUserId, page: inviteePage, pageSize: RECORD_PAGE_SIZE }),
        enabled: showInvitees,
    });
    const commissions = useQuery({
        queryKey: ["admin", "referral", "commissions", inviterUserId, commissionPage],
        queryFn: () => listAdminReferralCommissions({ inviterUserId, page: commissionPage, pageSize: RECORD_PAGE_SIZE }),
        enabled: showCommissions,
    });

    return (
        <div className="space-y-6">
            {showInvitees ? (
                <section className="space-y-3">
                    <div className="flex items-center justify-between gap-3">
                        <h3 className="text-sm font-semibold">已邀请用户（{invitees.data?.total ?? 0}）</h3>
                        <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={invitees.isFetching} onClick={() => void invitees.refetch()}>
                            刷新
                        </Button>
                    </div>
                    <Table<ReferralInvitee>
                        size="small"
                        rowKey={(row, idx) => `${row.name}:${row.createdAt}:${idx}`}
                        loading={invitees.isFetching}
                        dataSource={invitees.data?.invitees ?? []}
                        pagination={false}
                        locale={{ emptyText: "暂无邀请注册用户" }}
                        columns={[
                            { title: "用户", dataIndex: "name", render: (v: string) => <span className="font-medium">{v}</span> },
                            {
                                title: "注册时间",
                                dataIndex: "createdAt",
                                width: 200,
                                render: (v: string) => new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }),
                            },
                        ]}
                    />
                    <PaginationBar current={inviteePage} pageSize={RECORD_PAGE_SIZE} total={invitees.data?.total ?? 0} onChange={setInviteePage} />
                </section>
            ) : null}

            {showCommissions ? (
                <section className="space-y-3">
                    <div className="flex items-center justify-between gap-3">
                        <h3 className="text-sm font-semibold">积分返佣记录（{commissions.data?.total ?? 0}）</h3>
                        <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={commissions.isFetching} onClick={() => void commissions.refetch()}>
                            刷新
                        </Button>
                    </div>
                    <Table<ReferralCommission>
                        size="small"
                        rowKey="id"
                        loading={commissions.isFetching}
                        dataSource={commissions.data?.commissions ?? []}
                        pagination={false}
                        locale={{ emptyText: "暂无积分返佣记录" }}
                        columns={[
                            { title: "被邀请用户", dataIndex: "inviteeName", render: (v: string) => <span className="font-medium">{v}</span> },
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
                    <PaginationBar current={commissionPage} pageSize={RECORD_PAGE_SIZE} total={commissions.data?.total ?? 0} onChange={setCommissionPage} />
                </section>
            ) : null}
        </div>
    );
}

function CommissionLedgerDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
    const [page, setPage] = useState(1);
    const commissions = useQuery({
        queryKey: ["admin", "referral", "commissions", "drawer", page],
        queryFn: () => listAdminReferralCommissions({ page, pageSize: RECORD_PAGE_SIZE }),
        enabled: open,
    });

    return (
        <Drawer
            title="标准级返积分流水"
            open={open}
            onClose={onClose}
            width={760}
            extra={
                <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={commissions.isFetching} onClick={() => void commissions.refetch()}>
                    刷新
                </Button>
            }
        >
            <div className="space-y-4">
                <Table<ReferralCommission>
                    size="small"
                    rowKey="id"
                    loading={commissions.isFetching}
                    dataSource={commissions.data?.commissions ?? []}
                    pagination={false}
                    locale={{ emptyText: "暂无返积分流水" }}
                    columns={[
                        { title: "推广者", dataIndex: "inviterName", render: (v?: string) => <span className="font-medium">{v || "—"}</span> },
                        { title: "被邀请用户", dataIndex: "inviteeName" },
                        { title: "充值金额", dataIndex: "orderAmountFen", width: 100, render: (v: number) => formatReferralYuan(v) },
                        { title: "比例", dataIndex: "rateBasisPoints", width: 80, render: (v: number) => formatReferralRate(v) },
                        { title: "返佣积分", dataIndex: "commissionMicrocredits", width: 120, render: (v: number) => <Tag color="green">+{formatReferralCredits(v)}</Tag> },
                        {
                            title: "入账时间",
                            dataIndex: "createdAt",
                            width: 170,
                            render: (v: string) => new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }),
                        },
                    ]}
                />
                <PaginationBar current={page} pageSize={RECORD_PAGE_SIZE} total={commissions.data?.total ?? 0} onChange={setPage} />
            </div>
        </Drawer>
    );
}

function PromotionSettingsDrawer({
    open,
    onClose,
    setting,
    onSavedSetting,
    pendingApprovalCount,
    onOpenApprovals,
}: {
    open: boolean;
    onClose: () => void;
    setting?: ReferralSetting;
    onSavedSetting: (next: ReferralSetting) => void;
    pendingApprovalCount: number;
    onOpenApprovals: () => void;
}) {
    const { message } = App.useApp();
    const [scope, setScope] = useState<AccessScope>("off");
    const [ratePercent, setRatePercent] = useState<number>(10);
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (!setting) return;
        setScope(scopeFromSetting(setting));
        setRatePercent(setting.commissionRateBasisPoints / 100);
    }, [setting, open]);

    const nextSetting: ReferralSetting = {
        enabled: scope !== "off",
        mode: scope === "assigned" ? "assigned" : "all",
        commissionRateBasisPoints: Math.round(ratePercent * 100),
    };
    const dirty = Boolean(
        setting &&
            (nextSetting.enabled !== setting.enabled ||
                nextSetting.mode !== setting.mode ||
                nextSetting.commissionRateBasisPoints !== setting.commissionRateBasisPoints),
    );

    const saveBase = async () => {
        setSaving(true);
        try {
            const res = await updateAdminReferralSetting(nextSetting);
            onSavedSetting(res.setting);
            message.success("推广设置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const previewCredits = Math.round(ratePercent * 100) / 100;
    const strategies: { key: AccessScope; title: string; caption: string; icon: typeof Lock }[] = [
        { key: "off", title: "关闭", caption: "暂停标准级推广，合作级不受影响", icon: Lock },
        { key: "all", title: "全员开放", caption: "所有正常用户均可分享链接得积分", icon: Globe },
        { key: "assigned", title: "仅指定推广者", caption: "仅由后台添加的推广者可见入口", icon: UserCheck },
    ];

    return (
        <Drawer
            title={
                <div>
                    <div className="text-base font-semibold">推广设置</div>
                    <div className="mt-0.5 text-xs font-normal text-muted-foreground">统一配置推广开放范围与奖励规则</div>
                </div>
            }
            open={open}
            onClose={onClose}
            width="min(580px, 100vw)"
            destroyOnHidden={false}
            footer={
                <div className="promo-drawer-footer">
                    <span className="text-xs text-muted-foreground">{dirty ? "有未保存的更改" : "当前配置已生效"}</span>
                    <div className="flex items-center gap-2">
                        <Button onClick={onClose}>关闭</Button>
                        <Button type="primary" loading={saving} disabled={!dirty} onClick={() => void saveBase()}>
                            保存设置
                        </Button>
                    </div>
                </div>
            }
        >
            <div className="promo-drawer-body">
                <section>
                    <div className="promo-section-head">
                        <span className="promo-section-title">1. 谁可以推广</span>
                        <span className="promo-section-desc">选择标准级推广的开放策略</span>
                    </div>
                    <div className="promo-strategy-grid" role="radiogroup" aria-label="推广开放策略">
                        {strategies.map((item) => {
                            const Icon = item.icon;
                            const selected = scope === item.key;
                            return (
                                <button
                                    key={item.key}
                                    type="button"
                                    role="radio"
                                    aria-checked={selected}
                                    className={`promo-strategy-card ${selected ? "is-selected" : ""}`}
                                    onClick={() => setScope(item.key)}
                                >
                                    {selected ? (
                                        <span className="promo-strategy-check" aria-hidden>
                                            <Check className="size-3" />
                                        </span>
                                    ) : null}
                                    <span className="promo-strategy-icon" aria-hidden>
                                        <Icon className="size-4" />
                                    </span>
                                    <span className="promo-strategy-title">{item.title}</span>
                                    <span className="promo-strategy-caption">{item.caption}</span>
                                </button>
                            );
                        })}
                    </div>
                </section>

                <section>
                    <div className="promo-section-head">
                        <span className="promo-section-title">2. 标准级奖励</span>
                        <span className="promo-section-desc">被邀请用户在线充值积分后，按比例即时返还给推广者</span>
                    </div>
                    <div className="promo-rate-panel">
                        <div className="promo-rate-row">
                            <span className="text-sm font-medium">充值返积分比例</span>
                            <InputNumber
                                aria-label="标准级返积分比例"
                                min={0}
                                max={50}
                                step={0.5}
                                precision={2}
                                suffix="%"
                                value={ratePercent}
                                onChange={(v) => setRatePercent(Number(v ?? 0))}
                            />
                        </div>
                        <div className="promo-rate-preview">
                            <Sparkles className="size-3.5 shrink-0 text-primary" aria-hidden />
                            <span>
                                实时预览：好友充值 <strong>100</strong> 积分 → 推广者即时到账 <strong>{previewCredits}</strong> 积分
                            </span>
                        </div>
                    </div>
                </section>

                <section>
                    <div className="promo-section-head">
                        <span className="promo-section-title">3. 合作级奖励</span>
                        <span className="promo-section-desc">按归属客户有效消费毛利月结；毛利封顶与二级参数审批按需展开</span>
                    </div>
                    <Collapse
                        ghost
                        items={[
                            {
                                key: "cap",
                                label: <span className="text-sm font-medium">高级设置 · 合作级毛利封顶规则</span>,
                                children: (
                                    <div className="promo-rate-panel">
                                        <PromotionCapSettings />
                                    </div>
                                ),
                            },
                            {
                                key: "approvals",
                                label: (
                                    <span className="inline-flex items-center gap-2 text-sm font-medium">
                                        高级设置 · 二级参数审批
                                        {pendingApprovalCount > 0 ? <span className="promo-count-dot">{pendingApprovalCount}</span> : null}
                                    </span>
                                ),
                                children: (
                                    <div className="promo-rate-panel">
                                        <div className="promo-rate-row">
                                            <span className="text-xs text-muted-foreground">
                                                {pendingApprovalCount > 0 ? `当前有 ${pendingApprovalCount} 条待审批申请` : "当前无待审批申请，可查看历史记录"}
                                            </span>
                                            <Button size="small" icon={<ShieldCheck className="size-3.5" />} onClick={onOpenApprovals}>
                                                打开审批面板
                                            </Button>
                                        </div>
                                    </div>
                                ),
                            },
                        ]}
                    />
                </section>
            </div>
        </Drawer>
    );
}

export default function AdminPromotionPage() {
    const { references } = useAdminContext();
    const { message } = App.useApp();
    const cache = useQueryClient();
    const actorId = useUserStore((s) => s.user?.id);
    const [params, setParams] = useSearchParams();

    const selected = params.get("member") || params.get("partner") || undefined;
    const tab = params.get("tab") || "";

    const screens = Grid.useBreakpoint();
    const [gradeFilter, setGradeFilter] = useState<GradeFilter>("all");
    const [search, setSearch] = useState("");
    const [status, setStatus] = useState("all");
    const [page, setPage] = useState(1);

    const [settingsOpen, setSettingsOpen] = useState(false);
    const [ledgerOpen, setLedgerOpen] = useState(false);
    const [approvalsOpen, setApprovalsOpen] = useState(false);

    const [addOpen, setAddOpen] = useState(false);
    const [addGrade, setAddGrade] = useState<"standard" | "partner">("partner");
    const [editingPartner, setEditingPartner] = useState(false);
    const [upgradingStandard, setUpgradingStandard] = useState(false);
    const [viewingStatement, setViewingStatement] = useState(false);

    const [binding, setBinding] = useState(false);
    const [companyAction, setCompanyAction] = useState<{ source: string; company?: { id: string; name: string } }>();
    const [disableTarget, setDisableTarget] = useState<string>();
    const [confirmed, setConfirmed] = useState(false);
    const [disableError, setDisableError] = useState("");
    const [busy, setBusy] = useState(false);

    const [addForm] = Form.useForm<{ userId: string; percent: number }>();
    const [partnerForm] = Form.useForm<{ userId: string; enabled: boolean; percent: number; version: number }>();
    const [bindingForm] = Form.useForm<{ userId: string; customerLabel: string }>();

    const partners = useQuery({ queryKey: ["promotion-partners", actorId], queryFn: getPromotionPartners, retry: false });
    const referralMembers = useQuery({ queryKey: ["admin", "referral", "members", actorId], queryFn: listAdminReferralMembers, retry: false });
    const referralSetting = useQuery({
        queryKey: ["admin", "referral", "setting"],
        queryFn: async () => (await getAdminReferralSetting()).setting,
        retry: false,
    });
    const pendingRateChanges = useQuery({
        queryKey: ["admin", "promotion-rate-changes", actorId, "pending"],
        queryFn: () => getAdminPromotionRateChanges("pending"),
        retry: false,
    });

    const userMap = useMemo(() => {
        const map = new Map<string, { primary: string; username: string; full: string }>();
        for (const u of references.users) {
            const primary = u.displayName || u.username;
            map.set(u.id, { primary, username: u.username, full: `${primary} (${u.username})` });
        }
        return map;
    }, [references.users]);

    const options = useMemo(
        () => references.users.map((user) => ({ value: user.id, label: `${user.displayName || user.username} (${user.username})` })),
        [references.users],
    );

    const userMeta = (id: string) => {
        const hit = userMap.get(id);
        if (hit) return hit;
        const fromMember = referralMembers.data?.items.find((m) => m.userId === id);
        if (fromMember) {
            const primary = fromMember.displayName || fromMember.username;
            return { primary, username: fromMember.username, full: `${primary} (${fromMember.username})` };
        }
        return { primary: id, username: "", full: id };
    };
    const userName = (id: string) => userMeta(id).full;

    const allPartners = partners.data?.items || [];
    const allReferralMembers = referralMembers.data?.items || [];
    const settingData = referralSetting.data;
    const pendingApprovalCount = pendingRateChanges.data?.items.length ?? 0;

    const members = useMemo<PromoterMember[]>(() => {
        const refMap = new Map<string, AdminReferralMember>();
        for (const row of allReferralMembers) refMap.set(row.userId, row);

        const list: PromoterMember[] = [];
        const seen = new Set<string>();

        for (const p of allPartners) {
            seen.add(p.userId);
            const ref = refMap.get(p.userId);
            list.push({
                userId: p.userId,
                grade: "partner",
                partnerLevel: p.level,
                enabled: p.enabled,
                partner: p,
                referral: ref,
                code: ref?.code || "",
                inviteeCount: ref?.inviteeCount ?? 0,
                commissionCount: ref?.commissionCount ?? 0,
                commissionMicrocredits: ref?.commissionMicrocredits ?? 0,
            });
        }

        for (const ref of allReferralMembers) {
            if (seen.has(ref.userId)) continue;
            const active = ref.status === "active" && Boolean(settingData?.enabled) && (settingData?.mode === "all" || ref.isPromoter);
            list.push({
                userId: ref.userId,
                grade: "standard",
                enabled: active,
                referral: ref,
                code: ref.code || "",
                inviteeCount: ref.inviteeCount,
                commissionCount: ref.commissionCount,
                commissionMicrocredits: ref.commissionMicrocredits,
            });
        }
        return list;
    }, [allPartners, allReferralMembers, settingData]);

    const selectedMember = selected ? members.find((m) => m.userId === selected) : undefined;
    const activePartnerTab = ["statements", "customers", "payout", "history", "legacy-referral"].includes(tab) ? tab : "statements";
    const activeStandardTab = ["invitees", "commissions"].includes(tab) ? tab : "invitees";

    const customers = useQuery({
        queryKey: ["promotion-customers", actorId, selected],
        queryFn: () => getPromotionCustomers(selected!),
        enabled: Boolean(selected && selectedMember?.partner && activePartnerTab === "customers"),
        retry: false,
    });

    const filteredMembers = useMemo(() => {
        const keyword = search.trim().toLowerCase();
        return members.filter((m) => {
            if (gradeFilter !== "all" && m.grade !== gradeFilter) return false;
            if (status === "enabled" && !m.enabled) return false;
            if (status === "disabled" && m.enabled) return false;
            if (!keyword) return true;
            return `${userName(m.userId)} ${m.code}`.toLowerCase().includes(keyword);
        });
    }, [members, gradeFilter, status, search, userMap, allReferralMembers]);

    const pagedMembers = useMemo(() => {
        const start = (page - 1) * LIST_PAGE_SIZE;
        return filteredMembers.slice(start, start + LIST_PAGE_SIZE);
    }, [filteredMembers, page]);

    function navigateMember(id?: string, nextTab?: string) {
        setParams((previous) => {
            const updated = new URLSearchParams(previous);
            updated.delete("partner");
            updated.delete("member");
            updated.delete("tab");
            updated.delete("section");
            if (id) {
                updated.set("member", id);
                if (nextTab) updated.set("tab", nextTab);
            }
            return updated;
        });
        setBinding(false);
        setCompanyAction(undefined);
    }

    function openAddPromoter() {
        setAddGrade("partner");
        addForm.setFieldsValue({ userId: undefined, percent: 10 });
        setAddOpen(true);
    }

    async function handleAddPromoter(values: { userId: string; percent?: number }) {
        setBusy(true);
        try {
            if (addGrade === "partner") {
                const percent = Number(values.percent ?? 0);
                const rate = Math.round(percent * 100);
                if (!Number.isFinite(percent) || Math.abs(rate - percent * 100) > 0.000001) {
                    message.error("比例最多两位小数");
                    return;
                }
                await savePromotionPartner({ userId: values.userId, enabled: true, rateBasisPoints: rate, version: 0 });
                message.success("已添加合作级推广者");
            } else {
                await updateAdminUser(values.userId, { isPromoter: true });
                message.success(
                    settingData?.enabled ? "已添加标准级推广者" : "已标记为标准级推广者（请在「推广设置」中开启推广）",
                );
            }
            await Promise.all([
                cache.invalidateQueries({ queryKey: ["promotion-partners", actorId] }),
                cache.invalidateQueries({ queryKey: ["admin", "referral", "members", actorId] }),
                cache.invalidateQueries({ queryKey: ["promotion-access"] }),
            ]);
            setAddOpen(false);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "添加失败");
        } finally {
            setBusy(false);
        }
    }

    function openPartnerEditor(partner?: PromotionPartner, upgradeUserId?: string) {
        if (partner?.level === 2) {
            setApprovalsOpen(true);
            return;
        }
        setUpgradingStandard(!partner && Boolean(upgradeUserId));
        partnerForm.setFieldsValue({
            userId: partner?.userId || upgradeUserId,
            enabled: partner?.enabled ?? true,
            percent: (partner?.rateBasisPoints ?? 1000) / 100,
            version: partner?.version ?? 0,
        });
        setEditingPartner(true);
    }

    async function savePartner(values: { userId: string; enabled: boolean; percent: number; version: number }) {
        const rate = Math.round(values.percent * 100);
        if (!Number.isFinite(values.percent) || Math.abs(rate - values.percent * 100) > 0.000001) {
            message.error("比例最多两位小数");
            return;
        }
        setBusy(true);
        try {
            await savePromotionPartner({ userId: values.userId, enabled: values.enabled, rateBasisPoints: rate, version: values.version || 0 });
            await Promise.all([
                cache.invalidateQueries({ queryKey: ["promotion-partners", actorId] }),
                cache.invalidateQueries({ queryKey: ["admin", "referral", "members", actorId] }),
                cache.invalidateQueries({ queryKey: ["promotion-access"] }),
                cache.invalidateQueries({ queryKey: ["promotion-notice"] }),
            ]);
            setEditingPartner(false);
            message.success(upgradingStandard ? "已升级为合作级推广者" : "推广配置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setBusy(false);
        }
    }

    async function removeStandardPromoter(userId: string) {
        setBusy(true);
        try {
            await updateAdminUser(userId, { isPromoter: false });
            await cache.invalidateQueries({ queryKey: ["admin", "referral", "members", actorId] });
            message.success("已取消指定推广资格");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setBusy(false);
        }
    }

    async function disableL2() {
        if (!disableTarget || !confirmed) return;
        setBusy(true);
        setDisableError("");
        try {
            await disablePromotionL2(disableTarget, confirmed);
            await Promise.all([
                cache.invalidateQueries({ queryKey: ["promotion-partners"] }),
                cache.invalidateQueries({ queryKey: ["promotion-access"] }),
                cache.invalidateQueries({ queryKey: ["promotion-downline-parameters"] }),
            ]);
            setDisableTarget(undefined);
            message.success("二级推广资格已停用");
        } catch (error) {
            setDisableError(error instanceof Error ? error.message : "停用失败");
        } finally {
            setBusy(false);
        }
    }

    async function bindCustomer(values: { userId: string; customerLabel: string }) {
        if (!selected) return;
        setBusy(true);
        try {
            await bindPromotionCustomer({ ...values, partnerId: selected });
            await cache.invalidateQueries({ queryKey: ["promotion-customers", actorId, selected] });
            setBinding(false);
            message.success("客户已绑定");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "绑定失败");
        } finally {
            setBusy(false);
        }
    }

    const copyText = async (value: string, label: string) => {
        if (!value) return;
        try {
            await navigator.clipboard.writeText(value);
            message.success(`已复制${label}`);
        } catch {
            message.error("复制失败，请手动复制");
        }
    };

    const refreshAll = () => {
        void Promise.all([partners.refetch(), referralMembers.refetch(), referralSetting.refetch(), pendingRateChanges.refetch()]);
    };

    const partnerCount = members.filter((m) => m.grade === "partner").length;
    const enabledPartnerCount = members.filter((m) => m.grade === "partner" && m.enabled).length;
    const standardCount = members.filter((m) => m.grade === "standard").length;
    const scope = scopeFromSetting(settingData);
    const listLoading = partners.isPending || referralMembers.isPending;

    return (
        <AdminPageFrame
            title={selected ? "推广者详情" : "推广中心"}
            scroll
            back={selected ? { label: "返回推广者列表", onClick: () => navigateMember() } : undefined}
            actions={
                !selected ? (
                    <>
                        <Button icon={<SlidersHorizontal className="size-4" />} onClick={() => setSettingsOpen(true)}>
                            推广设置
                        </Button>
                        <Button type="primary" icon={<Plus className="size-4" />} disabled={!partners.data || partners.isError} onClick={openAddPromoter}>
                            添加推广者
                        </Button>
                    </>
                ) : undefined
            }
        >
            <div className="promo-shell">
                {partners.error ? (
                    <Alert
                        type="error"
                        showIcon
                        title={partners.error instanceof Error ? partners.error.message : "读取推广者列表失败"}
                        action={<Button onClick={() => void partners.refetch()}>重试</Button>}
                    />
                ) : null}

                {!selected ? (
                    <>
                        <section className="promo-hero-strip" aria-label="推广概览">
                            <div className="promo-metrics">
                                <div className="promo-metric">
                                    <span className="promo-metric-label">推广者</span>
                                    <span className="promo-metric-value">
                                        {partners.data ? members.length : "—"}
                                        <span className="promo-metric-sub">人</span>
                                    </span>
                                </div>
                                <div className="promo-metric">
                                    <span className="promo-metric-label">合作级</span>
                                    <span className="promo-metric-value">
                                        {partners.data ? partnerCount : "—"}
                                        <span className="promo-metric-sub">启用 {enabledPartnerCount}</span>
                                    </span>
                                </div>
                                <div className="promo-metric">
                                    <span className="promo-metric-label">标准级策略</span>
                                    <div className="promo-metric-status-row">
                                        <span className={`promo-dot ${scope !== "off" ? "is-active" : ""}`} aria-hidden />
                                        <span>
                                            {scope === "off"
                                                ? "已关闭"
                                                : scope === "all"
                                                  ? `全员开放 · 返 ${formatReferralRate(settingData?.commissionRateBasisPoints ?? 0)}`
                                                  : `指定推广者 · 返 ${formatReferralRate(settingData?.commissionRateBasisPoints ?? 0)}`}
                                        </span>
                                        <button
                                            type="button"
                                            className="text-xs font-medium text-primary hover:underline"
                                            onClick={() => setSettingsOpen(true)}
                                        >
                                            调整
                                        </button>
                                    </div>
                                </div>
                            </div>

                            <div className="promo-quick-actions">
                                <button type="button" className="promo-ghost-pill" onClick={() => setApprovalsOpen(true)}>
                                    <ShieldCheck className="size-3.5" />
                                    <span>待审批</span>
                                    {pendingApprovalCount > 0 ? <span className="promo-count-dot">{pendingApprovalCount}</span> : null}
                                </button>
                                <button type="button" className="promo-ghost-pill" onClick={() => setLedgerOpen(true)}>
                                    <FileText className="size-3.5" />
                                    <span>返积分流水</span>
                                </button>
                                <button
                                    type="button"
                                    className="promo-ghost-pill promo-ghost-pill-icon"
                                    aria-label="刷新列表"
                                    title="刷新列表"
                                    onClick={refreshAll}
                                >
                                    <RefreshCw className={`size-3.5 ${partners.isFetching || referralMembers.isFetching ? "animate-spin" : ""}`} />
                                </button>
                            </div>
                        </section>

                        <div className="promo-toolbar">
                            <SegmentedControl<GradeFilter>
                                ariaLabel="按等级筛选推广者"
                                size="sm"
                                value={gradeFilter}
                                onChange={(next) => {
                                    setGradeFilter(next);
                                    setPage(1);
                                }}
                                options={[
                                    { value: "all", label: `全部 (${members.length})` },
                                    { value: "partner", label: `合作级 (${partnerCount})` },
                                    { value: "standard", label: `标准级 (${standardCount})` },
                                ]}
                            />
                            <div className="promo-toolbar-right">
                                <Input
                                    aria-label="搜索推广者"
                                    placeholder="搜索姓名、账号或推广码"
                                    prefix={<Search className="size-4 text-muted-foreground" />}
                                    allowClear
                                    value={search}
                                    onChange={(e) => {
                                        setSearch(e.target.value);
                                        setPage(1);
                                    }}
                                    className="!w-full sm:!w-64"
                                />
                                <Select
                                    aria-label="状态筛选"
                                    className="!w-32"
                                    value={status}
                                    onChange={(v) => {
                                        setStatus(v);
                                        setPage(1);
                                    }}
                                    options={[
                                        { value: "all", label: "全部状态" },
                                        { value: "enabled", label: "已启用" },
                                        { value: "disabled", label: "已停用" },
                                    ]}
                                />
                            </div>
                        </div>

                        <section className="promo-list-wrap" aria-label="推广者列表">
                            <div className="promo-list-head">
                                <span>推广者</span>
                                <span>推广等级与规则</span>
                                <span>邀请与客户</span>
                                <span>状态</span>
                                <span className="promo-list-head-right">详情</span>
                            </div>

                            {listLoading ? (
                                <div className="space-y-3 py-4">
                                    <Skeleton active paragraph={{ rows: 2 }} title={false} />
                                    <Skeleton active paragraph={{ rows: 2 }} title={false} />
                                </div>
                            ) : pagedMembers.length === 0 ? (
                                <div className="promo-empty">
                                    <span className="promo-empty-title">
                                        {search || status !== "all" || gradeFilter !== "all" ? "没有匹配的推广者" : "还没有推广者"}
                                    </span>
                                    <span className="text-xs">点击右上角「添加推广者」即可快速开通标准级或合作级资格</span>
                                </div>
                            ) : (
                                <div>
                                    {pagedMembers.map((row) => {
                                        const meta = userMeta(row.userId);
                                        const downlines = row.partnerLevel === 1 ? allPartners.filter((p) => p.parentPartnerId === row.userId).length : 0;
                                        const partnerSummaryParts: string[] = [];
                                        if (downlines > 0) partnerSummaryParts.push(`下级 ${downlines} 人`);
                                        if (row.inviteeCount > 0) partnerSummaryParts.push(`链接注册 ${row.inviteeCount} 人`);

                                        return (
                                            <button
                                                key={row.userId}
                                                type="button"
                                                className="promo-row"
                                                onClick={() => navigateMember(row.userId)}
                                            >
                                                <div className="promo-identity">
                                                    <span className={`promo-avatar ${row.grade === "partner" ? "is-partner" : ""}`} aria-hidden>
                                                        {monogramOf(meta.primary)}
                                                    </span>
                                                    <div className="promo-name-stack">
                                                        <span className="promo-name">{meta.primary}</span>
                                                        <span className="promo-subline">
                                                            {meta.username ? <span>@{meta.username}</span> : null}
                                                            {row.code ? <span className="promo-code-chip">{row.code}</span> : null}
                                                        </span>
                                                    </div>
                                                </div>

                                                <div className="promo-grade-cell promo-row-hide-sm">
                                                    {row.grade === "partner" ? (
                                                        <>
                                                            <span className={`promo-pill ${row.partnerLevel === 2 ? "promo-pill-l2" : "promo-pill-partner"}`}>
                                                                {row.partnerLevel === 2 ? "合作级 · 二级" : "合作级"}
                                                            </span>
                                                            <span className="promo-rule-hint">
                                                                {row.partnerLevel === 2
                                                                    ? "按审批区间月结"
                                                                    : row.partner
                                                                      ? `毛利 ${row.partner.rateBasisPoints / 100}% 月结`
                                                                      : "消费月结"}
                                                            </span>
                                                        </>
                                                    ) : (
                                                        <>
                                                            <span className="promo-pill promo-pill-standard">标准级</span>
                                                            <span className="promo-rule-hint">
                                                                {settingData?.enabled
                                                                    ? `充值返 ${formatReferralRate(settingData.commissionRateBasisPoints)} 积分`
                                                                    : "已关闭"}
                                                            </span>
                                                        </>
                                                    )}
                                                </div>

                                                <div className="promo-rule-hint promo-row-hide-sm">
                                                    {row.grade === "standard"
                                                        ? `邀请 ${row.inviteeCount} 人 · 返 ${formatReferralCredits(row.commissionMicrocredits)} 积分`
                                                        : partnerSummaryParts.join(" · ") || "查看月结与客户"}
                                                </div>

                                                <div className="promo-row-hide-sm">
                                                    <span className={`promo-status ${row.enabled ? "is-active" : ""}`}>
                                                        <span className={`promo-dot ${row.enabled ? "is-active" : ""}`} aria-hidden />
                                                        {row.enabled ? "已启用" : "已停用"}
                                                    </span>
                                                </div>

                                                <div className="promo-row-cta">
                                                    <span>查看</span>
                                                    <ArrowRight className="size-3.5" />
                                                </div>
                                            </button>
                                        );
                                    })}
                                </div>
                            )}

                            {filteredMembers.length > LIST_PAGE_SIZE ? (
                                <div className="pt-4">
                                    <PaginationBar current={page} pageSize={LIST_PAGE_SIZE} total={filteredMembers.length} onChange={setPage} />
                                </div>
                            ) : null}
                        </section>
                    </>
                ) : selectedMember ? (
                    <>
                        {(() => {
                            const meta = userMeta(selectedMember.userId);
                            return (
                                <header className="promo-profile-hero">
                                    <div className="flex min-w-0 items-center gap-4">
                                        <span className={`promo-avatar promo-avatar-lg ${selectedMember.grade === "partner" ? "is-partner" : ""}`} aria-hidden>
                                            {monogramOf(meta.primary)}
                                        </span>
                                        <div className="min-w-0 space-y-1.5">
                                            <div className="flex flex-wrap items-center gap-2">
                                                <h2 className="break-all text-lg font-semibold">{meta.primary}</h2>
                                                {meta.username ? <span className="text-sm text-muted-foreground">@{meta.username}</span> : null}
                                                {selectedMember.grade === "partner" ? (
                                                    <span className={`promo-pill ${selectedMember.partnerLevel === 2 ? "promo-pill-l2" : "promo-pill-partner"}`}>
                                                        {selectedMember.partnerLevel === 2 ? "合作级 · 二级" : "合作级"}
                                                    </span>
                                                ) : (
                                                    <span className="promo-pill promo-pill-standard">标准级</span>
                                                )}
                                                <span className={`promo-status ${selectedMember.enabled ? "is-active" : ""}`}>
                                                    <span className={`promo-dot ${selectedMember.enabled ? "is-active" : ""}`} aria-hidden />
                                                    {selectedMember.enabled ? "已启用" : "已停用"}
                                                </span>
                                            </div>
                                            <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
                                                {selectedMember.grade === "partner" && selectedMember.partner ? (
                                                    <span>
                                                        {selectedMember.partnerLevel === 2
                                                            ? `上级：${selectedMember.partner.parentPartnerId ? userName(selectedMember.partner.parentPartnerId) : "未记录"} · 按审批区间月结`
                                                            : `消费毛利 ${selectedMember.partner.rateBasisPoints / 100}% 月结`}
                                                    </span>
                                                ) : (
                                                    <span>
                                                        {settingData?.enabled
                                                            ? `被邀请用户充值返 ${formatReferralRate(settingData.commissionRateBasisPoints)} 积分`
                                                            : "标准级推广当前已关闭"}
                                                    </span>
                                                )}
                                                {selectedMember.code ? (
                                                    <button
                                                        type="button"
                                                        className="promo-ghost-pill !h-6 !px-2 !text-xs"
                                                        onClick={() => void copyText(referralLink(selectedMember.code), "邀请链接")}
                                                    >
                                                        <Link2 className="size-3" />
                                                        <span className="font-mono">{selectedMember.code}</span>
                                                        <Copy className="size-3 opacity-70" />
                                                    </button>
                                                ) : null}
                                            </div>
                                        </div>
                                    </div>

                                    <div className="flex max-w-full flex-wrap items-center gap-2">
                                        <Select
                                            aria-label="切换推广者"
                                            className="!w-52 max-w-full"
                                            value={selectedMember.userId}
                                            showSearch
                                            optionFilterProp="label"
                                            options={members.map((m) => ({ value: m.userId, label: userName(m.userId) }))}
                                            onChange={(id) => navigateMember(id)}
                                        />
                                        {selectedMember.grade === "partner" && selectedMember.partner ? (
                                            selectedMember.partnerLevel === 2 ? (
                                                <>
                                                    <Button onClick={() => setApprovalsOpen(true)}>参数审批</Button>
                                                    {selectedMember.partner.enabled ? (
                                                        <Button
                                                            danger
                                                            onClick={() => {
                                                                setDisableTarget(selectedMember.userId);
                                                                setConfirmed(false);
                                                                setDisableError("");
                                                            }}
                                                        >
                                                            停用二级
                                                        </Button>
                                                    ) : null}
                                                </>
                                            ) : (
                                                <Button icon={<Pencil className="size-4" />} onClick={() => openPartnerEditor(selectedMember.partner)}>
                                                    修改配置
                                                </Button>
                                            )
                                        ) : (
                                            <>
                                                {selectedMember.referral?.isPromoter ? (
                                                    <Button loading={busy} onClick={() => void removeStandardPromoter(selectedMember.userId)}>
                                                        取消指定资格
                                                    </Button>
                                                ) : null}
                                                <Button
                                                    type="primary"
                                                    icon={<ArrowUpRight className="size-4" />}
                                                    onClick={() => openPartnerEditor(undefined, selectedMember.userId)}
                                                >
                                                    升级为合作级
                                                </Button>
                                            </>
                                        )}
                                    </div>
                                </header>
                            );
                        })()}

                        {selectedMember.partner ? (
                            <Tabs
                                key={selectedMember.userId}
                                activeKey={activePartnerTab}
                                onChange={(key) => {
                                    setViewingStatement(false);
                                    navigateMember(selectedMember.userId, key);
                                }}
                                tabBarStyle={viewingStatement ? { display: "none" } : undefined}
                                destroyOnHidden
                                items={[
                                    {
                                        key: "statements",
                                        label: "月度结算",
                                        children: (
                                            <div className="space-y-4">
                                                {!viewingStatement ? <PromotionDailyStatusPanel partnerId={selectedMember.userId} /> : null}
                                                <PromotionStatementsPanel
                                                    key={`statements:${selectedMember.userId}`}
                                                    partnerId={selectedMember.userId}
                                                    onDetailChange={setViewingStatement}
                                                />
                                            </div>
                                        ),
                                    },
                                    {
                                        key: "customers",
                                        label: "客户管理",
                                        children: (
                                            <section className="space-y-4">
                                                <div className="flex flex-wrap items-center justify-between gap-3">
                                                    <h3 className="text-sm font-semibold">已绑定客户{customers.data ? `（${customers.data.items.length}）` : ""}</h3>
                                                    <div className="flex flex-wrap gap-2">
                                                        <Button
                                                            size="small"
                                                            disabled={!selectedMember.partner.enabled || !customers.data || customers.isError}
                                                            onClick={() => setCompanyAction({ source: selectedMember.userId })}
                                                        >
                                                            绑定企业
                                                        </Button>
                                                        <Button
                                                            type="primary"
                                                            size="small"
                                                            icon={<UserPlus className="size-3.5" />}
                                                            disabled={!selectedMember.partner.enabled || !customers.data || customers.isError}
                                                            onClick={() => {
                                                                bindingForm.resetFields();
                                                                setBinding(true);
                                                            }}
                                                        >
                                                            绑定个人客户
                                                        </Button>
                                                    </div>
                                                </div>
                                                {!selectedMember.partner.enabled ? <Alert type="info" title="合作资格已停用，无法绑定新客户。" /> : null}
                                                {customers.error ? (
                                                    <Alert
                                                        type="error"
                                                        title={customers.error instanceof Error ? customers.error.message : "读取客户列表失败"}
                                                        action={<Button onClick={() => void customers.refetch()}>重试</Button>}
                                                    />
                                                ) : null}
                                                <Table
                                                    size="middle"
                                                    rowKey={(row) => (row.customerType === "company" ? `company:${row.companyId}` : `personal:${row.userId}`)}
                                                    loading={customers.isFetching}
                                                    dataSource={customers.isError ? [] : customers.data?.items || []}
                                                    pagination={{ pageSize: 10, showSizeChanger: false, hideOnSinglePage: true }}
                                                    columns={[
                                                        {
                                                            title: "客户信息",
                                                            render: (_, row) => {
                                                                const isCompany = row.customerType === "company";
                                                                const title = isCompany ? row.companyName || "未命名企业" : row.customerLabel || "未命名客户";
                                                                const meta = !isCompany && row.userId ? userMeta(row.userId) : undefined;
                                                                return (
                                                                    <div className="space-y-0.5">
                                                                        <div className="flex flex-wrap items-center gap-2">
                                                                            <span className="font-medium text-foreground">{title}</span>
                                                                            <span className={`promo-pill ${isCompany ? "promo-pill-l2" : "promo-pill-partner"}`}>
                                                                                {isCompany ? "企业" : "个人"}
                                                                            </span>
                                                                        </div>
                                                                        {meta ? (
                                                                            <div className="text-xs text-muted-foreground">
                                                                                {meta.primary}
                                                                                {meta.username ? ` (@${meta.username})` : ""}
                                                                            </div>
                                                                        ) : null}
                                                                    </div>
                                                                );
                                                            },
                                                        },
                                                        {
                                                            title: "绑定时间",
                                                            dataIndex: "createdAt",
                                                            width: screens.md ? 200 : 140,
                                                            render: (v: string) => (
                                                                <span className="text-xs text-muted-foreground">
                                                                    {new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false })}
                                                                </span>
                                                            ),
                                                        },
                                                        {
                                                            title: "操作",
                                                            width: 120,
                                                            align: "right",
                                                            render: (_, row) =>
                                                                row.customerType === "company" ? (
                                                                    <Button
                                                                        type="link"
                                                                        size="small"
                                                                        className="!px-0"
                                                                        onClick={() =>
                                                                            setCompanyAction({
                                                                                source: row.partnerId,
                                                                                company: { id: row.companyId, name: row.companyName },
                                                                            })
                                                                        }
                                                                    >
                                                                        转移企业
                                                                    </Button>
                                                                ) : null,
                                                        },
                                                    ]}
                                                    locale={{ emptyText: "暂无绑定客户" }}
                                                />
                                            </section>
                                        ),
                                    },
                                    {
                                        key: "payout",
                                        label: "收款审核",
                                        children: <PromotionPayoutPanel key={`payout:${selectedMember.userId}`} partnerId={selectedMember.userId} />,
                                    },
                                    {
                                        key: "history",
                                        label: "归属历史",
                                        children: <PromotionOwnershipHistoryPanel partnerId={selectedMember.userId} resolveUser={userMeta} />,
                                    },
                                    ...(selectedMember.commissionCount > 0
                                        ? [
                                              {
                                                  key: "legacy-referral",
                                                  label: `历史返积分（${selectedMember.commissionCount}）`,
                                                  children: <MemberReferralRecords inviterUserId={selectedMember.userId} mode="commissions" />,
                                              },
                                          ]
                                        : []),
                                ]}
                            />
                        ) : (
                            <Tabs
                                key={`standard:${selectedMember.userId}`}
                                activeKey={activeStandardTab}
                                onChange={(key) => navigateMember(selectedMember.userId, key)}
                                items={[
                                    {
                                        key: "invitees",
                                        label: `邀请用户（${selectedMember.inviteeCount}）`,
                                        children: <MemberReferralRecords inviterUserId={selectedMember.userId} mode="invitees" />,
                                    },
                                    {
                                        key: "commissions",
                                        label: `积分返佣（${selectedMember.commissionCount}）`,
                                        children: <MemberReferralRecords inviterUserId={selectedMember.userId} mode="commissions" />,
                                    },
                                ]}
                            />
                        )}
                    </>
                ) : !listLoading ? (
                    <Alert type="warning" title="未找到该推广者，请返回列表重新选择。" />
                ) : null}
            </div>

            <PromotionSettingsDrawer
                open={settingsOpen}
                onClose={() => setSettingsOpen(false)}
                setting={settingData}
                onSavedSetting={(next) => cache.setQueryData(["admin", "referral", "setting"], next)}
                pendingApprovalCount={pendingApprovalCount}
                onOpenApprovals={() => {
                    setSettingsOpen(false);
                    setApprovalsOpen(true);
                }}
            />

            <CommissionLedgerDrawer open={ledgerOpen} onClose={() => setLedgerOpen(false)} />

            <AppModal title="二级参数审批" open={approvalsOpen} onCancel={() => setApprovalsOpen(false)} footer={null} width={960} destroyOnHidden>
                {approvalsOpen ? <PromotionRateChangesPanel actorId={actorId} resolveUser={userMeta} /> : null}
            </AppModal>

            <AppModal
                forceRender
                destroyOnHidden={false}
                title="添加推广者"
                open={addOpen}
                onCancel={() => !busy && setAddOpen(false)}
                onOk={() => addForm.submit()}
                okText="确认添加"
                confirmLoading={busy}
            >
                <Form form={addForm} layout="vertical" onFinish={(values) => void handleAddPromoter(values)}>
                    <Form.Item name="userId" label="选择用户" rules={[{ required: true, message: "请选择用户" }]}>
                        <Select
                            disabled={busy}
                            showSearch
                            optionFilterProp="label"
                            placeholder="搜索姓名或账号"
                            options={options.filter((o) => !allPartners.some((p) => p.userId === o.value))}
                        />
                    </Form.Item>
                    <Form.Item label="推广等级">
                        <SegmentedControl<"standard" | "partner">
                            ariaLabel="选择推广等级"
                            size="sm"
                            value={addGrade}
                            onChange={setAddGrade}
                            options={[
                                { value: "standard", label: "标准级（充值返积分）" },
                                { value: "partner", label: "合作级（消费毛利月结）" },
                            ]}
                        />
                    </Form.Item>
                    {addGrade === "partner" ? (
                        <Form.Item name="percent" label="消费毛利返利比例" rules={[{ required: true, message: "请填写返利比例" }]}>
                            <InputNumber min={0} max={100} precision={2} step={0.5} suffix="%" disabled={busy} />
                        </Form.Item>
                    ) : (
                        <p className="text-xs text-muted-foreground">
                            标准级按全站推广设置中的返积分比例结算（当前 {formatReferralRate(settingData?.commissionRateBasisPoints ?? 0)}）。
                        </p>
                    )}
                </Form>
            </AppModal>

            <AppModal
                forceRender
                destroyOnHidden={false}
                title={upgradingStandard ? "升级为合作级推广者" : "修改合作级配置"}
                open={editingPartner}
                onCancel={() => !busy && setEditingPartner(false)}
                onOk={() => partnerForm.submit()}
                okText={upgradingStandard ? "确认升级" : "保存配置"}
                confirmLoading={busy}
            >
                <Form form={partnerForm} layout="vertical" onFinish={(values) => void savePartner(values)}>
                    <Form.Item name="userId" label="推广者账号" rules={[{ required: true }]}>
                        <Select disabled showSearch optionFilterProp="label" options={options} />
                    </Form.Item>
                    <Form.Item name="percent" label="消费毛利返利比例" rules={[{ required: true }]}>
                        <InputNumber min={0} max={100} precision={2} step={0.1} suffix="%" disabled={busy} />
                    </Form.Item>
                    <Form.Item name="enabled" label="启用合作资格" valuePropName="checked">
                        <AntdSwitch disabled={busy} />
                    </Form.Item>
                    <Form.Item name="version" hidden>
                        <InputNumber />
                    </Form.Item>
                    <Alert
                        type="info"
                        showIcon
                        title={
                            upgradingStandard
                                ? "升级仅对生效后新绑定的客户启用消费毛利月结；升级前已邀请的老客户沿用标准级充值返积分，不追回、不重算。"
                                : "修改配置后，推广者需重新确认收益规则告知书；历史消费按原适用规则结算。"
                        }
                    />
                </Form>
            </AppModal>

            {companyAction && companyAction.source === selected ? (
                <PromotionCompanyBindingDialog
                    actorId={actorId}
                    partnerId={companyAction.source}
                    partnerName={userName(companyAction.source)}
                    company={companyAction.company}
                    targets={allPartners
                        .filter((p) => p.enabled && p.userId !== companyAction.source)
                        .map((p) => ({ value: p.userId, label: userName(p.userId) }))}
                    onClose={() => setCompanyAction(undefined)}
                />
            ) : null}

            <AppModal
                forceRender
                destroyOnHidden={false}
                title="绑定个人客户"
                open={binding}
                onCancel={() => !busy && setBinding(false)}
                onOk={() => bindingForm.submit()}
                okText="确认绑定"
                confirmLoading={busy}
            >
                <p className="mb-4 break-all text-sm text-muted-foreground">推广者：{selected && userName(selected)}</p>
                <Form form={bindingForm} layout="vertical" onFinish={(values) => void bindCustomer(values)}>
                    <Form.Item name="userId" label="客户账号" rules={[{ required: true }]}>
                        <Select
                            showSearch
                            optionFilterProp="label"
                            options={options.filter(
                                (o) => !allPartners.some((p) => p.userId === o.value) && !customers.data?.items.some((c) => c.userId === o.value),
                            )}
                        />
                    </Form.Item>
                    <Form.Item name="customerLabel" label="客户名称" rules={[{ required: true, whitespace: true }]}>
                        <Input maxLength={120} />
                    </Form.Item>
                    <Alert type="warning" showIcon title="绑定后不支持改绑，请核对客户账号。" />
                </Form>
            </AppModal>

            <AppModal
                title="停用二级推广者"
                open={Boolean(disableTarget)}
                onCancel={() => !busy && setDisableTarget(undefined)}
                onOk={() => void disableL2()}
                okText="确认停用"
                okButtonProps={{ disabled: !confirmed, danger: true }}
                confirmLoading={busy}
            >
                <p>
                    停用 {disableTarget && userName(disableTarget)} 后，推广资格立即关闭，邀请链接失效；旧订单仍按原归属和规则核算，历史账单与归属保留。
                </p>
                {disableError ? <Alert type="error" title={disableError} /> : null}
                <Checkbox checked={confirmed} disabled={busy} onChange={(e) => setConfirmed(e.target.checked)}>
                    我确认停用该二级推广者
                </Checkbox>
            </AppModal>
        </AdminPageFrame>
    );
}
