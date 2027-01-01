import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Select, Table } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { getAdminPromotionRateChanges, reviewPromotionRateChange, promotionRateStatusLabels, type PromotionRateChange, type PromotionRateStatus } from "@/services/api/promotion-rates";
import { beijingTime } from "@/pages/promotion/customers";

export function PromotionRateChangesPanel({ actorId }: { actorId?: string }) {
    const { message } = App.useApp();
    const cache = useQueryClient();
    const [status, setStatus] = useState<PromotionRateStatus | "">("pending");
    const query = useQuery({ queryKey: ["admin-promotion-rate-changes", actorId, status], queryFn: () => getAdminPromotionRateChanges(status), retry: false });
    const [decision, setDecision] = useState<{ row: PromotionRateChange; approve: boolean }>();
    const [note, setNote] = useState("");
    const [busy, setBusy] = useState(false);
    const [result, setResult] = useState<PromotionRateChange>();
    function open(row: PromotionRateChange, approve: boolean) { if (row.status !== "pending") return; setDecision({ row, approve }); setNote(""); }
    async function submit() {
        if (!decision || busy) return;
        setBusy(true);
        try {
            const reviewed = await reviewPromotionRateChange(decision.row.id, decision.approve, note.trim());
            setResult(reviewed); setDecision(undefined); message.success(reviewed.status === "approved" ? "已批准，按返回时间生效" : "已拒绝，原参数不变");
            await cache.invalidateQueries({ queryKey: ["promotion-downline-parameters"] });
        } catch (error) { setDecision(undefined); message.error(error instanceof Error ? error.message : "审批失败，请刷新申请状态"); }
        finally { await cache.invalidateQueries({ queryKey: ["admin-promotion-rate-changes", actorId] }); setBusy(false); }
    }
    return <section className="space-y-4">
        <Alert type="info" showIcon title="二级参数变更审批" description="仅处理待审批申请，无审批超时。批准时重新检查上级比例和全局封顶，次日北京时间零点生效。拒绝不会改变参数；同一零点的新批准可替换旧安排。" />
        <div className="flex flex-wrap gap-2"><Select aria-label="参数申请状态" value={status} onChange={setStatus} options={[{ value: "", label: "全部申请" }, ...Object.entries(promotionRateStatusLabels).map(([value, label]) => ({ value, label }))]} /><Button loading={query.isFetching} onClick={() => void query.refetch()}>刷新审批列表</Button></div>
        {query.error && <Alert type="error" title={query.error.message} />}
        {result && <Alert type="success" title={`申请 ${result.id}：${promotionRateStatusLabels[result.status]}`} description={result.effectiveAt ? `生效时间：${beijingTime(result.effectiveAt)}（北京时间）；此前仍按原参数执行。` : "原参数保持不变。"} />}
        <Table<PromotionRateChange> rowKey="id" dataSource={query.error ? [] : query.data?.items || []} loading={query.isFetching} scroll={{ x: 900 }} locale={{ emptyText: "暂无该状态的参数申请" }} columns={[
            { title: "申请", render: (_, row) => <div>{row.id}<div>一级：{row.l1PartnerId}</div><div>二级：{row.l2PartnerId}</div></div> },
            { title: "申请基准 → 新参数", render: (_, row) => <div><div>消费返利：{row.oldRateBasisPoints / 100}% → {row.newRateBasisPoints / 100}%</div><div>毛利封顶：{row.oldCapBasisPoints / 100}% → {row.newCapBasisPoints / 100}%</div><small>基准可能为上一条待生效安排</small></div> },
            { title: "结果与时间（北京时间）", render: (_, row) => <div>{promotionRateStatusLabels[row.status]}<div>申请：{beijingTime(row.createdAt)}</div>{row.effectiveAt && <div>批准安排：{beijingTime(row.effectiveAt)}</div>}{row.reviewNote && <div>{row.reviewNote}</div>}</div> },
            { title: "操作", render: (_, row) => row.status === "pending" ? <div className="flex gap-2"><Button type="primary" disabled={busy} onClick={() => open(row, true)}>批准</Button><Button disabled={busy} onClick={() => open(row, false)}>拒绝</Button></div> : "—" },
        ]} />
        <AppModal title={decision?.approve ? "批准参数申请" : "拒绝参数申请"} open={Boolean(decision)} onCancel={() => !busy && setDecision(undefined)} onOk={() => void submit()} okText={decision?.approve ? "确认批准" : "确认拒绝"} confirmLoading={busy}>
            <div className="space-y-4"><p>申请：{decision?.row.id}</p><p>{decision?.approve ? "批准后次日北京时间零点生效；最终以服务端返回时间为准。" : "拒绝后原参数保持不变。"}</p><Input.TextArea aria-label="审批说明" value={note} maxLength={400} disabled={busy} onChange={event => setNote(event.target.value)} placeholder="审批说明（选填）" /></div>
        </AppModal>
    </section>;
}
