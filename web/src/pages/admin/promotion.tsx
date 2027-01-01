import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Grid, Input, InputNumber, Select, Switch, Table, Tabs, Tag } from "antd";
import { ArrowRight, Pencil, Plus, RefreshCw, Search, Settings, UserPlus } from "lucide-react";
import { useSearchParams } from "react-router";
import { AppModal } from "@/components/ui/product/app-modal";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { lazy, Suspense, useState } from "react";
import { bindPromotionCustomer, getPromotionCustomers, getPromotionPartners, savePromotionPartner, type PromotionPartner } from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";
import { PromotionStatementsPanel } from "@/pages/promotion/statements";
import { useAdminContext } from "./admin-context";
import { AdminPageFrame } from "./components/admin-shell";
import { PromotionCapSettings } from "./promotion-cap-settings";
import { PromotionPayoutPanel } from "@/pages/promotion/payout-account";
import { PromotionRateChangesPanel } from "./promotion-rate-changes";
import { Checkbox } from "antd";
import { disablePromotionL2 } from "@/services/api/promotion-admin";
import { PromotionCompanyBindingDialog } from "./promotion-company-binding-dialog";
import { PromotionOwnershipHistoryPanel } from "./promotion-ownership-history";
import { PromotionDailyStatusPanel } from "./promotion-daily-status";

const AdminReferralPage = lazy(() => import("./referral/referral-admin-page"));

export default function AdminPromotionPage() {
    const { references } = useAdminContext();
    const { message } = App.useApp();
    const cache = useQueryClient();
    const actorId = useUserStore(s => s.user?.id);
    const [params, setParams] = useSearchParams();
    const view: "partners" | "referral" = params.get("view") === "referral" ? "referral" : "partners";
    const selected = view === "partners" ? params.get("partner") || undefined : undefined;
    const tab = ["statements", "payout", "customers", "history"].includes(params.get("tab") || "") ? params.get("tab")! : "statements";
    function switchView(nextView: "partners" | "referral") {
        setParams(previous => {
            const next = new URLSearchParams(previous);
            next.delete("partner");
            next.delete("tab");
            if (nextView === "referral") next.set("view", "referral");
            else next.delete("view");
            return next;
        });
    }
    const screens = Grid.useBreakpoint();
    const [search, setSearch] = useState("");
    const [status, setStatus] = useState("all");
    const [page, setPage] = useState(1);
    const [editing, setEditing] = useState(false);
    const [editingId, setEditingId] = useState<string>();
    const [binding, setBinding] = useState(false);
    const [companyAction, setCompanyAction] = useState<{ source: string; company?: { id: string; name: string } }>();
    const [rules, setRules] = useState(false);
    const [rateReviews, setRateReviews] = useState(false);
    const [disableTarget, setDisableTarget] = useState<string>();
    const [confirmed, setConfirmed] = useState(false);
    const [disableError, setDisableError] = useState("");
    async function disable() {
        if (!disableTarget || !confirmed) return;
        setBusy(true); setDisableError("");
        try {
            await disablePromotionL2(disableTarget, confirmed);
            await cache.invalidateQueries({ queryKey: ["promotion-partners"] });
            await cache.invalidateQueries({ queryKey: ["promotion-access"] });
            await cache.invalidateQueries({ queryKey: ["promotion-downline-parameters"] });
            setDisableTarget(undefined); message.success("二级推广资格已停用");
        } catch (error) { setDisableError(error instanceof Error ? error.message : "停用失败"); }
        finally { setBusy(false); }
    }
    const [busy, setBusy] = useState(false);
    const [partnerForm] = Form.useForm<{ userId: string; enabled: boolean; percent: number; version: number }>();
    const [bindingForm] = Form.useForm<{ userId: string; customerLabel: string }>();
    const partners = useQuery({ queryKey: ["promotion-partners", actorId], queryFn: getPromotionPartners, retry: false });
    const customers = useQuery({ queryKey: ["promotion-customers", actorId, selected], queryFn: () => getPromotionCustomers(selected!), enabled: Boolean(selected && tab === "customers"), retry: false });
    const options = references.users.map(user => ({ value: user.id, label: `${user.displayName || user.username} (${user.username})` }));
    const userName = (id: string) => options.find(o => o.value === id)?.label || id;
    const all = partners.data?.items || [];
    const partner = all.find(p => p.userId === selected);
    const filtered = all.filter(p => (status === "all" || p.enabled === (status === "enabled")) && userName(p.userId).toLowerCase().includes(search.trim().toLowerCase()));
    function navigatePartner(id?: string, nextTab = "statements") {
        setParams(previous => { const next = new URLSearchParams(previous); next.delete("partner"); next.delete("tab"); if (id) { next.set("partner", id); next.set("tab", nextTab); } return next; });
        setBinding(false); setCompanyAction(undefined);
    }
    function edit(p?: PromotionPartner) {
        if (p?.level === 2) { setRateReviews(true); return; }
        setEditingId(p?.userId);
        partnerForm.setFieldsValue({ userId: p?.userId, enabled: p?.enabled ?? true, percent: (p?.rateBasisPoints ?? 100) / 100, version: p?.version ?? 0 });
        setEditing(true);
    }
    async function savePartner(values: { userId: string; enabled: boolean; percent: number; version: number }) {
        const rate = Math.round(values.percent * 100);
        if (!Number.isFinite(values.percent) || Math.abs(rate - values.percent * 100) > 0.000001) { message.error("比例最多两位小数"); return; }
        setBusy(true);
        try {
            await savePromotionPartner({ userId: values.userId, enabled: values.enabled, rateBasisPoints: rate, version: values.version || 0 });
            await cache.invalidateQueries({ queryKey: ["promotion-partners", actorId] });
            await cache.invalidateQueries({ queryKey: ["promotion-access"] });
            await cache.invalidateQueries({ queryKey: ["promotion-notice"] });
            setEditing(false); message.success("推广配置已保存");
        } catch (error) { message.error(error instanceof Error ? error.message : "保存失败"); }
        finally { setBusy(false); }
    }
    async function bindCustomer(values: { userId: string; customerLabel: string }) {
        if (!selected) return;
        setBusy(true);
        try {
            await bindPromotionCustomer({ ...values, partnerId: selected });
            await cache.invalidateQueries({ queryKey: ["promotion-customers", actorId, selected] });
            setBinding(false); message.success("客户已绑定");
        } catch (error) { message.error(error instanceof Error ? error.message : "绑定失败"); }
        finally { setBusy(false); }
    }
    if (view === "referral") {
        return (
            <div className="min-w-0 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-3 px-6 pt-5">
                    <SegmentedControl
                        ariaLabel="切换推广管理模式"
                        value={view}
                        onChange={(next) => switchView(next as "partners" | "referral")}
                        options={[
                            { value: "partners", label: "合作分销（L1/L2 月结）" },
                            { value: "referral", label: "全民推广与充值返佣" },
                        ]}
                    />
                </div>
                <div className="px-6">
                    <Alert type="info" showIcon title="已绑定 L1/L2 推广合作人的客户自动按消费毛利走月度结算，不会重复发放官方充值即时返积分；停用的合作人链接不会降级为普通推广。" />
                </div>
                <Suspense fallback={<div className="px-6 py-8 text-sm text-muted-foreground">正在加载全民推广设置…</div>}>
                    <AdminReferralPage />
                </Suspense>
            </div>
        );
    }
    return <AdminPageFrame title={selected ? "推广人管理" : "推广中心"} scroll back={selected ? { label: "返回推广人列表", onClick: () => navigatePartner() } : undefined}
        actions={!selected && <><SegmentedControl ariaLabel="切换推广管理模式" value={view} onChange={(next) => switchView(next as "partners" | "referral")} options={[{ value: "partners", label: "合作分销（L1/L2 月结）" }, { value: "referral", label: "全民推广与充值返佣" }]} /><Button onClick={() => setRateReviews(true)}>二级参数审批</Button><Button icon={<Settings className="size-4" />} onClick={() => setRules(true)}>全局收益规则</Button><Button type="primary" icon={<Plus className="size-4" />} disabled={!partners.data || partners.isError} onClick={() => edit()}>新增推广人</Button></>}>
        <div className="min-w-0 space-y-5">
            {partners.error && <Alert type="error" showIcon title={partners.error.message} action={<Button onClick={() => void partners.refetch()}>重试</Button>} />}
            {!selected ? <>
                <div className="flex flex-wrap items-end gap-4 border-b border-border pb-4">
                    <div className="flex gap-6 text-sm"><span>推广人 <strong className="ml-1 text-xl">{partners.data ? all.length : "—"}</strong></span><span>已开通 <strong className="ml-1 text-xl">{partners.data ? all.filter(p => p.enabled).length : "—"}</strong></span></div>
                    <div className="ml-auto flex w-full flex-wrap gap-2 md:w-auto">
                        <Input aria-label="搜索推广人" placeholder="搜索姓名或账号" prefix={<Search className="size-4" />} allowClear value={search} onChange={e => { setSearch(e.target.value); setPage(1); }} className="!w-full md:!w-64" />
                        <Select aria-label="推广资格筛选" className="!w-32" value={status} onChange={v => { setStatus(v); setPage(1); }} options={[{ value: "all", label: "全部状态" }, { value: "enabled", label: "已开通" }, { value: "disabled", label: "已停用" }]} />
                        <Button aria-label="刷新推广人列表" title="刷新推广人列表" icon={<RefreshCw className="size-4" />} loading={partners.isFetching} onClick={() => void partners.refetch()} />
                    </div>
                </div>
                <Table<PromotionPartner> size="middle" rowKey="userId" loading={partners.isFetching} dataSource={partners.isError ? [] : filtered} pagination={{ current: page, onChange: setPage, pageSize: 10, showSizeChanger: false, showTotal: total => `共 ${total} 位推广人` }} columns={[
                    { title: "推广人", dataIndex: "userId", render: (id: string, row) => <div className="min-w-0"><Button type="link" className="!h-auto !max-w-full !whitespace-normal !p-0 !text-left" onClick={() => navigatePartner(id)}><span className="break-all font-semibold">{userName(id)}</span></Button><Tag>{row.level === 2 ? "二级" : "一级"}</Tag>{!screens.md && <div className="mt-2 flex flex-wrap gap-2 text-xs"><span>{row.level === 2 ? "参数通过审批调整" : `返利 ${row.rateBasisPoints / 100}%`}</span><Tag color={row.enabled ? "success" : "default"}>{row.enabled ? "已开通" : "已停用"}</Tag></div>}</div> },
                    { title: "上下级关系", render: (_, row) => row.level === 2 ? <span>上级：{row.parentPartnerId ? userName(row.parentPartnerId) : "未记录"}</span> : <span>下级：{all.filter(p => p.parentPartnerId === row.userId).map(p => userName(p.userId)).join("、") || "无"}</span> },
                    { title: "归属与资格", render: (_, row) => <div className="flex flex-wrap gap-2"><Button onClick={() => navigatePartner(row.userId, "history")}>归属历史</Button>{row.level === 2 && row.enabled && <Button danger onClick={() => {setDisableTarget(row.userId);setConfirmed(false);setDisableError("");}}>停用二级</Button>}</div> },
                    ...(screens.md ? [
                        { title: "约定返利", dataIndex: "rateBasisPoints", width: 130, render: (v: number, row: PromotionPartner) => row.level === 2 ? "按生效区间" : `${v / 100}%` },
                        { title: "推广资格", dataIndex: "enabled", width: 130, render: (v: boolean) => <Tag color={v ? "success" : "default"}>{v ? "已开通" : "已停用"}</Tag> },
                    ] : []),
                    { title: "操作", width: screens.md ? 240 : 86, render: (_, row) => <div className="flex flex-wrap gap-2"><Button icon={<ArrowRight className="size-4" />} onClick={() => navigatePartner(row.userId)}>管理</Button>{row.level === 2 ? <Button onClick={() => setRateReviews(true)}>参数审批</Button> : screens.md && <Button icon={<Pencil className="size-4" />} onClick={() => edit(row)}>修改配置</Button>}</div> },
                ]} locale={{ emptyText: search || status !== "all" ? "没有匹配的推广人" : "暂无推广人" }} />
            </> : partner ? <>
                <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border pb-4">
                    <div className="min-w-0"><h2 className="break-all text-lg font-semibold">{userName(selected)}</h2><div className="mt-2 flex flex-wrap items-center gap-3 text-sm"><Tag>{partner.level === 2 ? "二级推广人" : "一级推广人"}</Tag><Tag color={partner.enabled ? "success" : "default"}>{partner.enabled ? "已开通" : "已停用"}</Tag>{partner.level === 2 ? <span>参数通过申请审批调整</span> : <span>约定返利 <strong>{partner.rateBasisPoints / 100}%</strong></span>}</div></div>
                    <div className="flex max-w-full flex-wrap gap-2"><Select aria-label="切换推广人" className="!w-56 max-w-full" value={selected} showSearch optionFilterProp="label" options={all.map(p => ({ value: p.userId, label: userName(p.userId) }))} onChange={id => navigatePartner(id, tab)} />{partner.level === 2 ? <Button onClick={() => setRateReviews(true)}>参数审批</Button> : <Button icon={<Pencil className="size-4" />} onClick={() => edit(partner)}>修改配置</Button>}</div>
                </header>
                <Tabs key={selected} activeKey={tab} onChange={key => navigatePartner(selected, key)} destroyOnHidden items={[
                    { key: "history", label: "归属历史", children: <PromotionOwnershipHistoryPanel partnerId={selected} /> },
                    { key: "statements", label: "月度结算", children: <div className="space-y-4"><PromotionDailyStatusPanel partnerId={selected} /><PromotionStatementsPanel key={`statements:${selected}`} partnerId={selected} /></div> },
                    { key: "payout", label: "收款审核", children: <PromotionPayoutPanel key={`payout:${selected}`} partnerId={selected} /> },
                    { key: "customers", label: "客户管理", children: <section className="space-y-4">
                        <div className="flex flex-wrap items-center justify-between gap-3"><h3 className="font-semibold">已绑定客户{customers.data ? `（${customers.data.items.length}）` : ""}</h3><div className="flex flex-wrap gap-2"><Button disabled={!partner.enabled || !customers.data || customers.isError} onClick={() => setCompanyAction({source:selected})}>绑定公司</Button><Button type="primary" icon={<UserPlus className="size-4" />} disabled={!partner.enabled || !customers.data || customers.isError} onClick={() => { bindingForm.resetFields(); setBinding(true); }}>绑定个人客户</Button></div></div>
                        {!partner.enabled && <Alert type="info" title="推广资格已停用，无法绑定新客户。" />}
                        {customers.error && <Alert type="error" title={customers.error.message} action={<Button onClick={() => void customers.refetch()}>重试</Button>} />}
                        <Table size="small" rowKey={row => row.customerType === "company" ? `company:${row.companyId}` : `personal:${row.userId}`} scroll={{x:620}} loading={customers.isFetching} dataSource={customers.isError ? [] : customers.data?.items || []} pagination={{ pageSize: 10, showSizeChanger: false }} columns={[
                            { title: "个人客户", dataIndex: "customerLabel", render: (label: string, row) => row.customerType === "company" ? "—" : <div className="break-all"><strong>{label}</strong><div className="mt-1 text-xs text-muted-foreground">{row.userId && userName(row.userId)}</div></div> },
                            { title: "公司名称", render: (_,row) => row.companyName || "—" },
                            { title: "公司归属", render: (_,row) => row.customerType === "company" ? <Button onClick={() => setCompanyAction({source:row.partnerId,company:{id:row.companyId,name:row.companyName}})}>转移公司</Button> : "—" },
                            { title: "绑定时间", dataIndex: "createdAt", width: screens.md ? 200 : 120, render: (v: string) => new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }) },
                        ]} locale={{ emptyText: "暂无绑定客户" }} />
                    </section> },
                ]} />
            </> : !partners.isPending && !partners.isError ? <Alert type="warning" title="未找到该推广人，请返回列表重新选择。" /> : null}
        </div>
        <AppModal forceRender destroyOnHidden={false} title={editingId ? "修改推广配置" : "新增推广人"} open={editing} onCancel={() => !busy && setEditing(false)} onOk={() => partnerForm.submit()} okText="保存配置" confirmLoading={busy}>
            <Form form={partnerForm} layout="vertical" onFinish={values => void savePartner(values)}>
                <Form.Item name="userId" label="推广人账号" rules={[{ required: true }]}><Select disabled={Boolean(editingId) || busy} showSearch optionFilterProp="label" options={editingId ? options : options.filter(o => !all.some(p => p.userId === o.value))} /></Form.Item>
                <Form.Item name="percent" label="约定返利比例" rules={[{ required: true }]}><InputNumber min={0} max={100} precision={2} step={0.1} suffix="%" disabled={busy} /></Form.Item>
                <Form.Item name="enabled" label="推广资格" valuePropName="checked"><Switch disabled={busy} /></Form.Item>
                <Form.Item name="version" hidden><InputNumber /></Form.Item>
                <Alert type="info" showIcon title="修改配置后，推广人需重新确认收益规则告知书。历史消费按原适用规则结算。" />
            </Form>
        </AppModal>
        {companyAction && companyAction.source === selected && <PromotionCompanyBindingDialog actorId={actorId} partnerId={companyAction.source} partnerName={userName(companyAction.source)} company={companyAction.company} targets={all.filter(p => p.enabled && p.userId !== companyAction.source).map(p => ({ value:p.userId,label:userName(p.userId) }))} onClose={() => setCompanyAction(undefined)} />}
        <AppModal forceRender destroyOnHidden={false} title="绑定个人客户" open={binding} onCancel={() => !busy && setBinding(false)} onOk={() => bindingForm.submit()} okText="确认绑定" confirmLoading={busy}>
            <p className="mb-4 break-all text-sm text-muted-foreground">推广人：{selected && userName(selected)}</p>
            <Form form={bindingForm} layout="vertical" onFinish={values => void bindCustomer(values)}>
                <Form.Item name="userId" label="客户账号" rules={[{ required: true }]}><Select showSearch optionFilterProp="label" options={options.filter(o => !all.some(p => p.userId === o.value) && !customers.data?.items.some(c => c.userId === o.value))} /></Form.Item>
                <Form.Item name="customerLabel" label="客户名称" rules={[{ required: true, whitespace: true }]}><Input maxLength={120} /></Form.Item>
                <Alert type="warning" showIcon title="绑定后当前不支持改绑，请核对客户账号和推广人。" />
            </Form>
        </AppModal>
        <AppModal title="全局收益规则" open={rules} onCancel={() => setRules(false)} footer={null} width={640}><PromotionCapSettings /></AppModal>
        <AppModal title="停用二级推广人" open={Boolean(disableTarget)} onCancel={() => !busy && setDisableTarget(undefined)} onOk={() => void disable()} okText="确认停用" okButtonProps={{ disabled: !confirmed, danger: true }} confirmLoading={busy}>
            <p>停用 {disableTarget && userName(disableTarget)} 后，二级推广资格立即关闭，当前分成参数结束，未生效参数不再生效。旧订单仍按原归属和规则核算，客户归属历史保留；不会自动转移客户。</p>
            {disableError && <Alert type="error" title={disableError} />}
            <Checkbox checked={confirmed} disabled={busy} onChange={e => setConfirmed(e.target.checked)}>我确认停用该二级推广人</Checkbox>
        </AppModal>
        <AppModal title="二级参数审批" open={rateReviews} onCancel={() => setRateReviews(false)} footer={null} width={1100} destroyOnHidden>{rateReviews && <PromotionRateChangesPanel actorId={actorId} />}</AppModal>
    </AdminPageFrame>;
}
