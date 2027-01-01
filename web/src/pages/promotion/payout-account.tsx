import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Descriptions, Form, Input, Select, Skeleton, Tag, Upload } from "antd";
import { Check, CreditCard, Eye, EyeOff, ImageIcon, Pencil, RefreshCw, Upload as UploadIcon, X } from "lucide-react";
import { useEffect, useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatBeijingTime, maskPayoutAccount } from "@/pages/promotion/format";
import {
    getPromotionPayout,
    getPromotionPayoutImage,
    reviewPromotionPayout,
    submitPromotionPayout,
    type PromotionPayoutAccount,
} from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";

export const payoutMethodLabels = { alipay: "支付宝", wechat: "微信", bank: "银行转账" };
const statusLabels = { pending: "待审核", approved: "审核通过", rejected: "已退回" };
const statusColors = { pending: "gold", approved: "green", rejected: "red" };
type PayoutForm = Pick<PromotionPayoutAccount, "method" | "holder" | "account" | "bank">;

export function PromotionPayoutDetails({ row, partnerId }: { row: PromotionPayoutAccount; partnerId?: string }) {
    const [open, setOpen] = useState(false);
    const [revealed, setRevealed] = useState(false);
    const [url, setURL] = useState<string>();
    const [error, setError] = useState("");

    useEffect(() => {
        if (!open) return;
        const controller = new AbortController();
        let objectURL: string | undefined;
        setURL(undefined);
        setError("");
        void getPromotionPayoutImage(partnerId, row.id, controller.signal)
            .then((blob) => {
                if (controller.signal.aborted) return;
                objectURL = URL.createObjectURL(blob);
                setURL(objectURL);
            })
            .catch((e) => {
                if (!controller.signal.aborted) setError(e instanceof Error ? e.message : "读取失败");
            });
        return () => {
            controller.abort();
            if (objectURL) URL.revokeObjectURL(objectURL);
        };
    }, [open, row.id, partnerId]);

    return (
        <>
            <Descriptions
                size="small"
                column={{ xs: 1, md: 2 }}
                items={[
                    { key: "method", label: "收款方式", children: <span className="font-medium">{payoutMethodLabels[row.method]}</span> },
                    { key: "holder", label: "收款人", children: <span className="break-all font-medium">{row.holder}</span> },
                    ...(row.bank ? [{ key: "bank", label: "开户银行 / 支行", children: <span className="break-all">{row.bank}</span> }] : []),
                    ...(row.account
                        ? [
                              {
                                  key: "account",
                                  label: row.method === "bank" ? "银行卡号" : "收款账号",
                                  children: (
                                      <span className="inline-flex items-center gap-2">
                                          <span className="select-all break-all font-mono">{revealed ? row.account : maskPayoutAccount(row.account)}</span>
                                          <button
                                              type="button"
                                              className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
                                              onClick={() => setRevealed((v) => !v)}
                                          >
                                              {revealed ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                                              <span>{revealed ? "隐藏" : "查看完整"}</span>
                                          </button>
                                      </span>
                                  ),
                              },
                          ]
                        : []),
                    ...(row.hasImage
                        ? [
                              {
                                  key: "image",
                                  label: "收款二维码",
                                  children: (
                                      <Button size="small" icon={<ImageIcon className="size-3.5" />} onClick={() => setOpen(true)}>
                                          查看收款码
                                      </Button>
                                  ),
                              },
                          ]
                        : []),
                    { key: "updated", label: "提交时间", children: <span className="text-xs text-muted-foreground">{formatBeijingTime(row.createdAt)}</span> },
                ]}
            />
            <AppModal title="收款二维码" open={open} onCancel={() => setOpen(false)} footer={null} width={480}>
                {error ? (
                    <Alert type="error" title={error} />
                ) : url ? (
                    <img src={url} alt={`${row.holder}的${payoutMethodLabels[row.method]}收款码`} className="max-h-[65vh] w-full object-contain" />
                ) : (
                    <Skeleton active paragraph={{ rows: 4 }} />
                )}
            </AppModal>
        </>
    );
}

export function PromotionPayoutPanel({ partnerId }: { partnerId?: string }) {
    const actorId = useUserStore((s) => s.user?.id);
    const cache = useQueryClient();
    const { message } = App.useApp();
    const [editing, setEditing] = useState(false);
    const [file, setFile] = useState<File>();
    const [busy, setBusy] = useState(false);
    const [review, setReview] = useState<"approved" | "rejected">();
    const [note, setNote] = useState("");
    const [form] = Form.useForm<PayoutForm>();
    const method = Form.useWatch("method", form);
    const query = useQuery({
        queryKey: ["promotion-payout", actorId, partnerId],
        queryFn: () => getPromotionPayout(partnerId),
        retry: false,
    });
    const row = query.data;

    function openEditor() {
        form.setFieldsValue({
            method: row?.method || "alipay",
            holder: row?.holder || "",
            account: row?.account || "",
            bank: row?.bank || "",
        });
        setFile(undefined);
        setEditing(true);
    }

    async function submit(values: PayoutForm) {
        if (values.method !== "bank" && !values.account?.trim() && !file) {
            message.error("请填写收款账号或上传收款二维码");
            return;
        }
        setBusy(true);
        try {
            const data = new FormData();
            data.set("version", String(row?.version || 0));
            for (const key of ["method", "holder", "account", "bank"] as const) data.set(key, values[key]?.trim() || "");
            if (file && values.method !== "bank") data.set("image", file);
            await submitPromotionPayout(data);
            await cache.invalidateQueries({ queryKey: ["promotion-payout"] });
            setEditing(false);
            message.success("收款资料已提交，等待管理员审核");
        } catch (e) {
            message.error(e instanceof Error ? e.message : "提交失败");
        } finally {
            setBusy(false);
        }
    }

    async function finishReview() {
        if (!partnerId || !row || !review || busy) return;
        if (review === "rejected" && !note.trim()) {
            message.error("退回收款资料时必须填写原因");
            return;
        }
        setBusy(true);
        try {
            await reviewPromotionPayout(partnerId, { id: row.id, status: review, note: note.trim() });
            await cache.invalidateQueries({ queryKey: ["promotion-payout"] });
            setReview(undefined);
            message.success(review === "approved" ? "收款资料审核通过" : "收款资料已退回修改");
        } catch (e) {
            message.error(e instanceof Error ? e.message : "审核失败");
            await query.refetch();
        } finally {
            setBusy(false);
        }
    }

    return (
        <section className="space-y-4" aria-label="收款资料">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2.5">
                    <h3 className="text-sm font-semibold">收款资料</h3>
                    {row ? <Tag color={statusColors[row.status]}>{statusLabels[row.status]}</Tag> : null}
                </div>
                <div className="flex items-center gap-2">
                    {!partnerId ? (
                        <Button
                            size="small"
                            type={row && row.status !== "rejected" ? "default" : "primary"}
                            disabled={query.isPending || query.isError}
                            icon={row ? <Pencil className="size-3.5" /> : <CreditCard className="size-3.5" />}
                            onClick={openEditor}
                        >
                            {row ? (row.status === "rejected" ? "修改并重新提交" : "修改收款资料") : "添加收款方式"}
                        </Button>
                    ) : null}
                    <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={query.isFetching} onClick={() => void query.refetch()}>
                        刷新
                    </Button>
                </div>
            </div>

            {query.isError ? (
                <Alert
                    type="error"
                    showIcon
                    title={query.error instanceof Error ? query.error.message : "读取收款资料失败"}
                    action={<Button onClick={() => void query.refetch()}>重试</Button>}
                />
            ) : query.isPending ? (
                <Skeleton active paragraph={{ rows: 3 }} />
            ) : row ? (
                <div className="space-y-4">
                    <div className="promo-rate-panel">
                        <PromotionPayoutDetails row={row} partnerId={partnerId} />
                    </div>

                    {row.status === "pending" ? (
                        <div className="promo-note-bar">
                            <span>收款资料待审核，审核通过后方可安排月度打款。</span>
                        </div>
                    ) : null}

                    {row.reviewNote ? (
                        <Alert
                            type={row.status === "rejected" ? "warning" : "info"}
                            showIcon
                            title={row.status === "rejected" ? "退回原因" : "审核备注"}
                            description={row.reviewNote}
                        />
                    ) : null}

                    {partnerId && row.status === "pending" ? (
                        <div className="flex flex-wrap gap-2">
                            <Button
                                type="primary"
                                icon={<Check className="size-4" />}
                                onClick={() => {
                                    setNote("");
                                    setReview("approved");
                                }}
                            >
                                审核通过
                            </Button>
                            <Button
                                danger
                                icon={<X className="size-4" />}
                                onClick={() => {
                                    setNote("");
                                    setReview("rejected");
                                }}
                            >
                                退回修改
                            </Button>
                        </div>
                    ) : null}
                </div>
            ) : (
                <div className="promo-empty">
                    <span className="promo-empty-title">{partnerId ? "推广者尚未提交收款资料" : "尚未添加收款方式"}</span>
                    <span className="text-xs">
                        {partnerId ? "待推广者在个人「推广中心」提交收款方式后，可在此审核" : "提交收款方式并审核通过后，平台将按月安排线下打款"}
                    </span>
                </div>
            )}

            <AppModal title={row ? "修改收款资料" : "添加收款方式"} open={editing} onCancel={() => !busy && setEditing(false)} onOk={() => form.submit()} okText="提交审核" confirmLoading={busy}>
                <Form form={form} layout="vertical" onFinish={(values) => void submit(values)} className="max-h-[65vh] overflow-y-auto pr-1">
                    <div className="promo-note-bar mb-4">
                        <span>收款资料仅本人和管理员可见；每次修改后需重新审核，不影响已打款的历史账单。</span>
                    </div>
                    <Form.Item name="method" label="收款方式" rules={[{ required: true }]}>
                        <Select
                            options={Object.entries(payoutMethodLabels).map(([value, label]) => ({ value, label }))}
                            onChange={() => {
                                setFile(undefined);
                                form.setFieldsValue({ account: "", bank: "" });
                            }}
                        />
                    </Form.Item>
                    <Form.Item name="holder" label="收款人 / 开户名称" rules={[{ required: true, whitespace: true }]}>
                        <Input maxLength={120} autoComplete="off" />
                    </Form.Item>
                    {method === "bank" ? (
                        <Form.Item name="bank" label="开户银行 / 支行" rules={[{ required: true, whitespace: true }]}>
                            <Input maxLength={120} />
                        </Form.Item>
                    ) : null}
                    <Form.Item
                        name="account"
                        label={method === "bank" ? "银行卡号 / 转账账户" : "收款账号（与二维码至少填写一项）"}
                        rules={method === "bank" ? [{ required: true }, { pattern: /^\d{8,40}$/, message: "请输入 8 至 40 位数字账号" }] : []}
                    >
                        <Input maxLength={120} autoComplete="off" />
                    </Form.Item>
                    {method !== "bank" ? (
                        <Form.Item
                            label="收款二维码"
                            extra={row?.hasImage ? "修改时请重新上传收款码，或填写可用于转账的收款账号（PNG / JPEG，≤ 2MB）。" : "PNG / JPEG，不超过 2MB。"}
                        >
                            <Upload
                                accept="image/png,image/jpeg"
                                maxCount={1}
                                fileList={file ? [{ uid: "payout-code", name: file.name }] : []}
                                onRemove={() => {
                                    setFile(undefined);
                                    return true;
                                }}
                                beforeUpload={(f) => {
                                    if (!["image/png", "image/jpeg"].includes(f.type) || f.size <= 0 || f.size > 2 * 1024 * 1024) {
                                        message.error("请上传不超过 2MB 的 PNG 或 JPEG 图片");
                                        return Upload.LIST_IGNORE;
                                    }
                                    setFile(f);
                                    return false;
                                }}
                            >
                                <Button icon={<UploadIcon className="size-4" />}>上传收款码</Button>
                            </Upload>
                        </Form.Item>
                    ) : null}
                </Form>
            </AppModal>

            <AppModal
                title={review === "approved" ? "确认审核通过" : "退回收款资料"}
                open={Boolean(review)}
                onCancel={() => !busy && setReview(undefined)}
                onOk={() => void finishReview()}
                confirmLoading={busy}
                okText={review === "approved" ? "确认通过" : "确认退回"}
                okButtonProps={{ danger: review === "rejected" }}
            >
                {row ? (
                    <div className="space-y-4">
                        <div className="promo-rate-panel">
                            <PromotionPayoutDetails row={row} partnerId={partnerId} />
                        </div>
                        <div>
                            <label className="mb-1.5 block text-sm font-medium">{review === "rejected" ? "退回原因（必填）" : "审核备注（选填）"}</label>
                            <Input.TextArea
                                value={note}
                                onChange={(e) => setNote(e.target.value)}
                                rows={3}
                                maxLength={500}
                                placeholder={review === "rejected" ? "请说明需要修改的问题，将直接展示给推广者" : "可选填写备注"}
                            />
                        </div>
                    </div>
                ) : null}
            </AppModal>
        </section>
    );
}
