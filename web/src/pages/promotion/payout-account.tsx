import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Descriptions, Form, Input, Select, Tag, Upload } from "antd";
import { Check, CreditCard, ImageIcon, Pencil, RefreshCw, Upload as UploadIcon, X } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal";
import { getPromotionPayout, getPromotionPayoutImage, reviewPromotionPayout, submitPromotionPayout, type PromotionPayoutAccount } from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";

export const payoutMethodLabels = { alipay: "支付宝", wechat: "微信", bank: "银行转账" };
const statusLabels = { pending: "待审核", approved: "审核通过", rejected: "已退回" };
type PayoutForm = Pick<PromotionPayoutAccount, "method" | "holder" | "account" | "bank">;

export function PromotionPayoutDetails({ row, partnerId }: { row: PromotionPayoutAccount; partnerId?: string }) {
    const [open, setOpen] = useState(false);
    const [url, setURL] = useState<string>();
    const [error, setError] = useState("");
    useEffect(() => {
        if (!open) return;
        const controller = new AbortController();
        let objectURL: string | undefined;
        setURL(undefined); setError("");
        void getPromotionPayoutImage(partnerId, row.id, controller.signal).then(blob => {
            if (controller.signal.aborted) return;
            objectURL = URL.createObjectURL(blob); setURL(objectURL);
        }).catch(e => { if (!controller.signal.aborted) setError(e instanceof Error ? e.message : "读取失败"); });
        return () => { controller.abort(); if (objectURL) URL.revokeObjectURL(objectURL); };
    }, [open, row.id, partnerId]);
    return <>
        <Descriptions size="small" column={1} items={[
            { key: "method", label: "收款方式", children: payoutMethodLabels[row.method] },
            { key: "holder", label: "收款人", children: <span className="break-all">{row.holder}</span> },
            ...(row.bank ? [{ key: "bank", label: "开户银行 / 支行", children: <span className="break-all">{row.bank}</span> }] : []),
            ...(row.account ? [{ key: "account", label: row.method === "bank" ? "银行卡号 / 转账账户" : "收款账号", children: <span className="select-all break-all font-mono">{row.account}</span> }] : []),
            ...(row.hasImage ? [{ key: "image", label: "收款二维码", children: <Button icon={<ImageIcon className="size-4" />} onClick={() => setOpen(true)}>查看收款码</Button> }] : []),
        ]} />
        <AppModal title="收款二维码" open={open} onCancel={() => setOpen(false)} footer={null} width={480}>
            {error ? <Alert type="error" title={error} /> : url ? <img src={url} alt={`${row.holder}的${payoutMethodLabels[row.method]}收款码`} className="max-h-[65vh] w-full object-contain" /> : <p>正在加载收款码</p>}
        </AppModal>
    </>;
}

export function PromotionPayoutPanel({ partnerId }: { partnerId?: string }) {
    const actorId = useUserStore(s => s.user?.id);
    const cache = useQueryClient();
    const { message } = App.useApp();
    const [editing, setEditing] = useState(false);
    const [file, setFile] = useState<File>();
    const [busy, setBusy] = useState(false);
    const [review, setReview] = useState<"approved" | "rejected">();
    const [note, setNote] = useState("");
    const [form] = Form.useForm<PayoutForm>();
    const method = Form.useWatch("method", form);
    const query = useQuery({ queryKey: ["promotion-payout", actorId, partnerId], queryFn: () => getPromotionPayout(partnerId), retry: false });
    const row = query.data;
    async function submit(values: PayoutForm) {
        if (values.method !== "bank" && !values.account?.trim() && !file) { message.error("请填写收款账号或上传收款二维码"); return; }
        setBusy(true);
        try {
            const data = new FormData();
            data.set("version", String(row?.version || 0));
            for (const key of ["method", "holder", "account", "bank"] as const) data.set(key, values[key]?.trim() || "");
            if (file && values.method !== "bank") data.set("image", file);
            await submitPromotionPayout(data);
            await cache.invalidateQueries({ queryKey: ["promotion-payout"] });
            setEditing(false); message.success("收款资料已提交，等待审核");
        } catch (e) { message.error(e instanceof Error ? e.message : "提交失败"); }
        finally { setBusy(false); }
    }
    async function finishReview() {
        if (!partnerId || !row || !review) return;
        if (review === "rejected" && !note.trim()) { message.error("请填写退回原因"); return; }
        setBusy(true);
        try {
            await reviewPromotionPayout(partnerId, { id: row.id, status: review, note: note.trim() });
            await cache.invalidateQueries({ queryKey: ["promotion-payout"] });
            setReview(undefined); message.success(review === "approved" ? "收款资料审核通过" : "收款资料已退回");
        } catch (e) { message.error(e instanceof Error ? e.message : "审核失败"); await query.refetch(); }
        finally { setBusy(false); }
    }
    return <section className="space-y-4 border-y border-border py-5" aria-label="收款资料">
        <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2"><h2 className="text-base font-semibold">收款资料</h2>{row && <Tag color={row.status === "approved" ? "success" : row.status === "rejected" ? "error" : "processing"}>{statusLabels[row.status]}</Tag>}</div>
            <div className="flex gap-2"><Button aria-label="刷新收款资料" title="刷新收款资料" icon={<RefreshCw className="size-4" />} loading={query.isFetching} onClick={() => void query.refetch()} />
                {!partnerId && <Button type={row ? "default" : "primary"} disabled={query.isPending || query.isError} icon={row ? <Pencil className="size-4" /> : <CreditCard className="size-4" />} onClick={() => { form.setFieldsValue({ method: row?.method || "alipay", holder: row?.holder || "", account: row?.account || "", bank: row?.bank || "" }); setFile(undefined); setEditing(true); }}>{row ? "修改收款资料" : "添加收款方式"}</Button>}
            </div>
        </div>
        {query.isError ? <Alert type="error" title={query.error.message} /> : query.isPending ? <p>正在读取收款资料</p> : row ? <>
            <PromotionPayoutDetails row={row} partnerId={partnerId} />
            {row.status === "pending" && <Alert type="info" showIcon title="收款资料待审核，通过后方可登记打款。" />}
            {row.reviewNote && <Alert type={row.status === "rejected" ? "warning" : "info"} title={row.status === "rejected" ? "退回原因" : "审核备注"} description={row.reviewNote} />}
            {partnerId && row.status === "pending" && <div className="flex gap-2"><Button type="primary" icon={<Check className="size-4" />} onClick={() => { setNote(""); setReview("approved"); }}>审核通过</Button><Button icon={<X className="size-4" />} onClick={() => { setNote(""); setReview("rejected"); }}>退回修改</Button></div>}
        </> : <p className="text-muted-foreground">{partnerId ? "推广者尚未提交收款资料。" : "尚未添加收款方式，提交并审核通过后可安排月度打款。"}</p>}
        <AppModal title={row ? "修改收款资料" : "添加收款方式"} open={editing} onCancel={() => !busy && setEditing(false)} onOk={() => form.submit()} okText="提交审核" confirmLoading={busy}>
            <Form form={form} layout="vertical" onFinish={values => void submit(values)} className="max-h-[65vh] overflow-y-auto pr-1">
                <Alert className="mb-4" type="info" showIcon title="资料仅本人和管理员可见；每次修改都需重新审核。" />
                <Form.Item name="method" label="收款方式" rules={[{ required: true }]}><Select options={Object.entries(payoutMethodLabels).map(([value, label]) => ({ value, label }))} onChange={() => { setFile(undefined); form.setFieldsValue({ account: "", bank: "" }); }} /></Form.Item>
                <Form.Item name="holder" label="收款人 / 开户名称" rules={[{ required: true, whitespace: true }]}><Input maxLength={120} autoComplete="off" /></Form.Item>
                {method === "bank" && <Form.Item name="bank" label="开户银行 / 支行" rules={[{ required: true, whitespace: true }]}><Input maxLength={120} /></Form.Item>}
                <Form.Item name="account" label={method === "bank" ? "银行卡号 / 转账账户" : "收款账号（与二维码至少填写一项）"} rules={method === "bank" ? [{ required: true }, { pattern: /^\d{8,40}$/, message: "请输入8至40位数字账号" }] : []}><Input maxLength={120} autoComplete="off" /></Form.Item>
                {method !== "bank" && <Form.Item label="收款二维码" extra={row?.hasImage ? "修改时请重新上传收款码，或填写可用于转账的收款账号。PNG / JPEG，不超过2MB。" : "PNG / JPEG，不超过2MB。"}>
                    <Upload accept="image/png,image/jpeg" maxCount={1} fileList={file ? [{ uid: "payout-code", name: file.name }] : []} onRemove={() => { setFile(undefined); return true; }} beforeUpload={f => { if (!["image/png", "image/jpeg"].includes(f.type) || f.size <= 0 || f.size > 2*1024*1024) { message.error("请上传不超过2MB的PNG或JPEG图片"); return Upload.LIST_IGNORE; } setFile(f); return false; }}><Button icon={<UploadIcon className="size-4" />}>上传收款码</Button></Upload>
                </Form.Item>}
            </Form>
        </AppModal>
        <AppModal title={review === "approved" ? "确认收款资料审核通过" : "退回收款资料"} open={Boolean(review)} onCancel={() => !busy && setReview(undefined)} onOk={() => void finishReview()} confirmLoading={busy} okText={review === "approved" ? "确认通过" : "确认退回"}>
            {row && <PromotionPayoutDetails row={row} partnerId={partnerId} />}
            <label className="mt-4 block">{review === "rejected" ? "退回原因（必填）" : "审核备注（选填）"}<Input.TextArea value={note} onChange={e => setNote(e.target.value)} rows={3} maxLength={500} /></label>
        </AppModal>
    </section>;
}
