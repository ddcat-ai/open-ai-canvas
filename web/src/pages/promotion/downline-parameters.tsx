import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, App, Button, InputNumber, Table, Tag } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { getPromotionDownlineParameters, submitPromotionRateChange, withdrawPromotionRateChange, promotionRateStatusLabels, type PromotionDownlineParameters, type PromotionParameterValue, type PromotionRateChange } from "@/services/api/promotion-rates";
import { beijingTime } from "./customers";
const parameters = (value: PromotionParameterValue | null) => value ? `消费返利 ${value.rateBasisPoints / 100}% · 毛利封顶 ${value.capBasisPoints === null ? "未配置" : `${value.capBasisPoints / 100}%`}` : "无生效参数";
export function PromotionDownlineParametersPanel({ userId }: { userId: string }) {
    const { message } = App.useApp();
    const query = useQuery({ queryKey: ["promotion-downline-parameters", userId], queryFn: getPromotionDownlineParameters, retry: false });
    const [selected, setSelected] = useState<PromotionDownlineParameters>();
    const [rate, setRate] = useState<number | null>(null), [cap, setCap] = useState<number | null>(null);
    const [busy, setBusy] = useState(false);
    function open(row: PromotionDownlineParameters) {
        if (!row.canSubmit) return;
        const baseline = row.scheduled || row.current;
        setRate(baseline ? baseline.rateBasisPoints / 100 : null); setCap(baseline?.capBasisPoints == null ? null : baseline.capBasisPoints / 100); setSelected(row);
    }
    const baseline = selected?.scheduled || selected?.current;
    const unchanged = Boolean(baseline && rate !== null && cap !== null && Math.round(rate * 100) === baseline.rateBasisPoints && Math.round(cap * 100) === baseline.capBasisPoints);
    const valid = rate !== null && cap !== null && query.data?.maxCapBasisPoints != null && rate >= 0 && cap >= 0 && Math.round(rate * 100) <= query.data.maxRateBasisPoints && Math.round(cap * 100) <= query.data.maxCapBasisPoints;
    async function submit() {
        if (!selected || !valid || unchanged || busy || rate === null || cap === null) return;
        setBusy(true);
        try { await submitPromotionRateChange({ l2PartnerId: selected.partnerId, rateBasisPoints: Math.round(rate * 100), capBasisPoints: Math.round(cap * 100) }); setSelected(undefined); message.success("参数申请已提交，等待管理员审批"); }
        catch (error) { setSelected(undefined); message.error(error instanceof Error ? error.message : "申请失败，请刷新后重试"); }
        finally { await query.refetch(); setBusy(false); }
    }
    async function withdraw(row: PromotionRateChange) {
        if (busy || row.status !== "pending") return;
        setBusy(true);
        try { await withdrawPromotionRateChange(row.id); message.success("申请已撤回，原参数不变"); }
        catch (error) { message.error(error instanceof Error ? error.message : "撤回失败，请刷新状态"); }
        finally { await query.refetch(); setBusy(false); }
    }
    return <section className="space-y-4">
        <h2 className="font-semibold">下级参数与变更申请</h2>
        <Alert showIcon type="info" title="后续参数调整须管理员审批，批准后次日北京时间零点生效。审批无超时，拒绝或撤回不改变原参数。" description="以下为约定参数；实际结算仍受当时上级与全局规则约束。已批准待生效的参数单独展示，不提前作为当前参数。" />
        <Button loading={query.isFetching} onClick={() => void query.refetch()}>刷新参数与申请</Button>
        {query.error && <Alert type="error" title={query.error.message} />}
        <Table<PromotionDownlineParameters> rowKey="partnerId" loading={query.isFetching} dataSource={query.error ? [] : query.data?.items || []} scroll={{ x: 750 }} locale={{ emptyText: "暂无二级代理" }} columns={[
            { title: "二级代理", render: (_, row) => <div>{row.label}<Tag>{row.enabled && row.accountActive ? "有效" : "已停用"}</Tag></div> },
            { title: "当前生效参数", render: (_, row) => parameters(row.current) },
            { title: "已批准待生效", render: (_, row) => row.scheduled ? <div>{parameters(row.scheduled)}<div>{beijingTime(row.scheduled.startsAt)}（北京时间）</div></div> : "无" },
            { title: "操作", render: (_, row) => <div><Button disabled={busy || !row.canSubmit} onClick={() => open(row)}>申请调整</Button>{row.disabledReason && <p className="text-muted-foreground">{row.disabledReason}</p>}</div> },
        ]} expandable={{ expandedRowRender: row => <Table<PromotionRateChange> rowKey="id" dataSource={row.requests} size="small" locale={{ emptyText: "暂无参数申请" }} columns={[
            { title: "申请编号", dataIndex: "id" }, { title: "申请参数", render: (_, request) => `消费返利 ${request.newRateBasisPoints / 100}% · 毛利封顶 ${request.newCapBasisPoints / 100}%` },
            { title: "审批结果", render: (_, request) => <div>{promotionRateStatusLabels[request.status]}{request.effectiveAt && <div>批准安排：{beijingTime(request.effectiveAt)}（北京时间）</div>}{request.reviewNote && <div>{request.reviewNote}</div>}</div> },
            { title: "操作", render: (_, request) => request.status === "pending" ? <Button disabled={busy} onClick={() => void withdraw(request)}>撤回申请</Button> : "—" },
        ]} /> }} />
        <AppModal title="申请调整二级参数" open={Boolean(selected)} onCancel={() => !busy && setSelected(undefined)} onOk={() => void submit()} okText="提交申请" confirmLoading={busy} okButtonProps={{ disabled: !valid || unchanged }}>
            <div className="space-y-4"><p>{selected?.label}</p><p>当前：{parameters(selected?.current || null)}</p>{selected?.scheduled && <Alert type="warning" title={`已有待生效参数：${parameters(selected.scheduled)}`} description="再次申请并获批准可能替换同一零点的安排，以审批结果为准。表单以最新待生效参数为修改基准。" />}<label className="block">消费返利比例<InputNumber aria-label="申请消费返利比例" min={0} max={(query.data?.maxRateBasisPoints ?? 0) / 100} precision={2} suffix="%" value={rate} disabled={busy} onChange={setRate} /></label><label className="block">毛利封顶比例<InputNumber aria-label="申请毛利封顶比例" min={0} max={(query.data?.maxCapBasisPoints ?? 0) / 100} precision={2} suffix="%" value={cap} disabled={busy} onChange={setCap} /></label>{unchanged && <p>参数没有变化。</p>}<p>上限以服务端提交及审批时重新校验为准。全局封顶关闭时，下级封顶仍受全局比例限制。</p></div>
        </AppModal>
    </section>;
}
