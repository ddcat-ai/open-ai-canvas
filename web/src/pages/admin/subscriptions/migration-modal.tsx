import { useEffect, useState } from "react";
import { App, Alert, Button, Modal, Radio, Select, Switch, Table } from "antd";
import type { ColumnsType } from "antd/es/table";

import {
    listAdminSubscriptionPlanSubscribers,
    listAdminSubscriptionPlans,
    type AdminSubscriptionSubscriber,
    type PlanMigrationInput,
    type SubscriptionPlanView,
} from "@/services/api/subscriptions";

const SUBSCRIBER_PREVIEW_LIMIT = 20;

/** 迁移确认弹窗：删除或修改影响存量订阅时，把生效订阅迁移到其他套餐或无套餐。 */
export function MigrationModal({
    open,
    plan,
    subscribersTotal,
    loading = false,
    onCancel,
    onConfirm,
}: {
    open: boolean;
    plan: SubscriptionPlanView;
    subscribersTotal: number;
    loading?: boolean;
    onCancel: () => void;
    onConfirm: (migration: PlanMigrationInput) => void | Promise<void>;
}) {
    const { message } = App.useApp();
    const [subscribers, setSubscribers] = useState<AdminSubscriptionSubscriber[]>([]);
    const [subscribersLoading, setSubscribersLoading] = useState(false);
    const [targetPlans, setTargetPlans] = useState<SubscriptionPlanView[]>([]);
    const [targetPlansLoading, setTargetPlansLoading] = useState(false);
    const [mode, setMode] = useState<"plan" | "none">("plan");
    const [targetPlanId, setTargetPlanId] = useState("");
    const [compensateUnused, setCompensateUnused] = useState(false);
    const [confirming, setConfirming] = useState(false);

    useEffect(() => {
        if (!open) return;
        setMode("plan");
        setTargetPlanId("");
        setCompensateUnused(false);
        setSubscribers([]);
        setTargetPlans([]);
        let cancelled = false;
        setSubscribersLoading(true);
        setTargetPlansLoading(true);
        listAdminSubscriptionPlanSubscribers(plan.id, { page: 1, pageSize: SUBSCRIBER_PREVIEW_LIMIT })
            .then((result) => {
                if (!cancelled) setSubscribers(result.subscribers ?? []);
            })
            .catch((error) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取订阅者列表失败");
            })
            .finally(() => {
                if (!cancelled) setSubscribersLoading(false);
            });
        listAdminSubscriptionPlans({ status: 0, page: 1, pageSize: 100 })
            .then((result) => {
                if (cancelled) return;
                const options = (result.plans ?? []).filter((item) => item.id !== plan.id);
                setTargetPlans(options);
                setTargetPlanId(options[0]?.id ?? "");
            })
            .catch((error) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取可迁移套餐失败");
            })
            .finally(() => {
                if (!cancelled) setTargetPlansLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [open, plan.id, message]);

    const handleConfirm = async () => {
        if (mode === "plan" && !targetPlanId) {
            message.warning("请选择要迁移到的目标套餐");
            return;
        }
        setConfirming(true);
        try {
            await onConfirm({ targetPlanId: mode === "plan" ? targetPlanId : "", compensateUnused });
        } finally {
            setConfirming(false);
        }
    };

    const columns: ColumnsType<AdminSubscriptionSubscriber> = [
        {
            title: "用户",
            render: (_, subscriber) => (
                <div className="min-w-0">
                    <div className="truncate text-sm">{subscriber.displayName || subscriber.username || subscriber.userId}</div>
                    {subscriber.username && subscriber.displayName ? <div className="truncate text-xs text-foreground/45">@{subscriber.username}</div> : null}
                </div>
            ),
        },
        { title: "到期时间", dataIndex: "expireAt", width: 170, align: "center", render: (value: string) => (value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "--") },
        { title: "来源", dataIndex: "source", width: 110, align: "center", render: (value: string) => <span className="text-foreground/70">{value || "--"}</span> },
    ];

    return (
        <Modal open={open} title="迁移生效订阅" width={680} onCancel={loading || confirming ? undefined : onCancel} closable={!loading && !confirming} keyboard={!loading && !confirming} mask={{ closable: false }} destroyOnHidden rootClassName="admin-modal-root"
            footer={
                <div className="flex justify-end gap-2">
                    <Button disabled={loading || confirming} onClick={onCancel}>
                        取消
                    </Button>
                    <Button type="primary" loading={confirming} disabled={loading || (mode === "plan" && !targetPlanId)} onClick={() => void handleConfirm()}>
                        确认迁移
                    </Button>
                </div>
            }
        >
            <div className="grid gap-4 py-1">
                <Alert
                    type="warning"
                    showIcon
                    title={`套餐「${plan.name}」仍有 ${subscribersTotal.toLocaleString("zh-CN")} 个生效订阅`}
                    description="请先把订阅迁移到其他套餐或迁移为无套餐，之后才能完成本次操作。迁移会立即改变订阅者的套餐额度与权益。"
                />
                <section aria-label="订阅者预览">
                    <div className="mb-2 flex items-center justify-between gap-2">
                        <h3 className="text-sm font-medium text-foreground">订阅者预览</h3>
                        {subscribersTotal > SUBSCRIBER_PREVIEW_LIMIT ? <span className="text-xs text-foreground/55">仅显示前 {SUBSCRIBER_PREVIEW_LIMIT} 条</span> : null}
                    </div>
                    <Table<AdminSubscriptionSubscriber>
                        size="small"
                        rowKey="subscriptionId"
                        columns={columns}
                        dataSource={subscribers}
                        loading={subscribersLoading}
                        pagination={false}
                        scroll={{ y: 220 }}
                        locale={{ emptyText: "暂无订阅者" }}
                    />
                </section>
                <section aria-label="迁移目标" className="grid gap-2">
                    <h3 className="text-sm font-medium text-foreground">迁移目标</h3>
                    <Radio.Group value={mode} onChange={(event) => setMode(event.target.value)} className="grid gap-2">
                        <Radio value="plan">
                            <span className="mr-2">迁移至其他套餐</span>
                            <Select
                                size="small"
                                className="w-56"
                                aria-label="选择目标套餐"
                                disabled={mode !== "plan"}
                                loading={targetPlansLoading}
                                value={targetPlanId || undefined}
                                placeholder={targetPlans.length ? "选择目标套餐" : "暂无可选套餐"}
                                options={targetPlans.map((item) => ({ value: item.id, label: item.name }))}
                                onChange={(value) => setTargetPlanId(value)}
                            />
                        </Radio>
                        <Radio value="none">迁移至无套餐</Radio>
                    </Radio.Group>
                    {mode === "none" ? <p className="pl-7 text-xs text-foreground/55">订阅者将立即失去当前套餐的额度与权益，仅保留账户积分。</p> : null}
                </section>
                <section aria-label="剩余额度补偿" className="flex items-start gap-3">
                    <Switch checked={compensateUnused} onChange={setCompensateUnused} aria-label="补偿剩余套餐积分" />
                    <div className="min-w-0">
                        <div className="text-sm font-medium">补偿当前周期剩余积分</div>
                        <p className="mt-0.5 text-xs text-foreground/55">将每个订阅当前周期剩余的套餐积分发放到账户积分。</p>
                    </div>
                </section>
            </div>
        </Modal>
    );
}
