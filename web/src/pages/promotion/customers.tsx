import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, App, Button, Input, Select, Table } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { getPromotionMyCustomers, transferPromotionCustomer, type PromotionAccess, type PromotionTransferCustomer, type PromotionTransferRequest } from "@/services/api/promotion";

export const beijingTime = (value: string) => new Date(value).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false });

export function PromotionCustomersPanel({ access }: { access: PromotionAccess }) {
    const { message } = App.useApp();
    const query = useQuery({ queryKey: ["promotion-customers", access.userId], queryFn: getPromotionMyCustomers, retry: false });
    const [selected, setSelected] = useState<PromotionTransferCustomer>();
    const [target, setTarget] = useState<string>();
    const [reason, setReason] = useState("");
    const [busy, setBusy] = useState(false);
    const request = useRef<PromotionTransferRequest | null>(null);
    const label = (id: string) => (id === access.userId ? "本人" : id === access.parentPartnerId ? "上级" : access.downlines.find((item) => item.partnerId === id)?.label || "二级推广人");
    const actionLabel = (row: PromotionTransferCustomer) => (access.role === "l2" ? "退回上级" : row.partnerId === access.userId ? "下放" : "收回");
    const cannotAssign = (row: PromotionTransferCustomer) => access.role === "l1" && row.partnerId === access.userId && !access.downlines.length;
    function open(row: PromotionTransferCustomer) {
        request.current = null;
        setSelected(row);
        setReason("");
        setTarget(access.role === "l2" ? access.parentPartnerId : row.partnerId === access.userId ? undefined : access.userId);
    }
    async function submit() {
        if (!selected?.customerId || selected.customerType === "company" || !target || busy) return;
        // Freeze the submitted payload after a failure: retries reuse its ID and parameters.
        request.current ??= { customerId: selected.customerId, targetPartnerId: target, requestId: crypto.randomUUID(), reason: reason.trim() };
        setBusy(true);
        try {
            const result = await transferPromotionCustomer(request.current);
            setSelected(undefined);
            request.current = null;
            message.success(`转接已安排，将于 ${beijingTime(result.effectiveAt)}（北京时间）生效`);
            await query.refetch();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "转接失败，请重试");
        } finally {
            setBusy(false);
        }
    }
    return (
        <section className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="promo-note-bar flex-1">
                    <span>
                        转接于次日北京时间零点生效，历史消费仍按原归属结算。
                        {access.role === "l2" ? "每个客户在同一生效月份内，跨全部二级推广人合计最多主动转出一次。" : "下放和收回不占用二级推广人的转出额度；已有待生效转接时不能再次安排。"}
                    </span>
                </div>
                <Button size="small" loading={query.isFetching} onClick={() => void query.refetch()}>
                    刷新客户
                </Button>
            </div>
            {query.error && <Alert type="error" showIcon title={query.error.message} />}
            <Table<PromotionTransferCustomer>
                rowKey={(row) => (row.customerType === "company" ? `company:${row.companyId}` : `personal:${row.customerId}`)}
                loading={query.isFetching}
                dataSource={query.error ? [] : query.data?.items || []}
                scroll={{ x: 680 }}
                locale={{ emptyText: "暂无客户" }}
                columns={[
                    { title: "个人客户", render: (_, row) => (row.customerType === "company" ? "—" : row.customerLabel) },
                    { title: "公司名称", render: (_, row) => row.companyName || "—" },
                    { title: "当前归属", render: (_, row) => label(row.partnerId) },
                    { title: "转接安排", render: (_, row) => (row.pendingPartnerId && row.effectiveAt ? `${label(row.pendingPartnerId)} · ${beijingTime(row.effectiveAt)}（北京时间）` : row.disabledReason || "无待生效转接") },
                    {
                        title: "操作",
                        render: (_, row) =>
                            row.customerType === "company" ? (
                                "由管理员转移"
                            ) : (
                                <div>
                                    <Button disabled={!row.canTransfer || cannotAssign(row)} onClick={() => open(row)}>
                                        {actionLabel(row)}
                                    </Button>
                                    {cannotAssign(row) && <small className="block text-muted-foreground">暂无可接收的二级推广人</small>}
                                </div>
                            ),
                    },
                ]}
            />
            <AppModal
                title={selected ? `${actionLabel(selected)}客户` : "客户转接"}
                open={Boolean(selected)}
                onCancel={() => !busy && setSelected(undefined)}
                okText={request.current ? "重试同一转接" : "确认转接"}
                confirmLoading={busy}
                okButtonProps={{ disabled: !target }}
                onOk={() => void submit()}
            >
                <div className="space-y-4">
                    <p>{selected?.customerLabel}</p>
                    {selected?.partnerId === access.userId && access.role === "l1" ? (
                        <Select
                            className="w-full"
                            aria-label="接收的二级推广人"
                            placeholder="请选择二级推广人"
                            value={target}
                            disabled={busy || Boolean(request.current)}
                            onChange={setTarget}
                            options={access.downlines.map((item) => ({ value: item.partnerId, label: item.label }))}
                        />
                    ) : (
                        <p>转接至：{target && label(target)}</p>
                    )}
                    <Input.TextArea aria-label="转接备注" placeholder="备注（选填）" maxLength={120} value={reason} disabled={busy || Boolean(request.current)} onChange={(event) => setReason(event.target.value)} />
                    {selected && <p className="text-muted-foreground">预计 {beijingTime(selected.nextEffectiveAt)}（北京时间）生效，以提交结果为准。</p>}
                    {request.current && <p className="text-muted-foreground">本次重试沿用原请求，避免重复安排。需更换目标或备注时，请关闭后重新操作。</p>}
                </div>
            </AppModal>
        </section>
    );
}
