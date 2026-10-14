import { useEffect, useMemo, useReducer, useRef, useState } from "react";
import { Alert, App, Button, Checkbox, Form, Input, InputNumber, Segmented, Select, Switch, Tabs } from "antd";
import { Plus, Trash2 } from "lucide-react";

import { ApiError } from "@/services/api/request";
import {
    PURCHASE_LIMIT_TYPE_LABELS,
    SUBSCRIPTION_PLAN_STATUS_LABELS,
    createAdminSubscriptionPlan,
    listAdminSubscriptionPlans,
    updateAdminSubscriptionPlan,
    type PlanMigrationInput,
    type PurchaseLimitType,
    type SubscriptionPlanInput,
    type SubscriptionPlanView,
} from "@/services/api/subscriptions";
import { listAdminChannelModels, type ChannelModel } from "@/services/api/wallet";
import { AdminModal } from "@/pages/admin/ui/overlays";
import { useAdminContext } from "../admin-context";
import { MigrationModal } from "./migration-modal";
import { PlanTagsEditor } from "./plan-tags-editor";
import {
    MAX_PLAN_SPECS,
    QUOTA_PERIOD_DRAFT_LABELS,
    QUOTA_PERIOD_KEYS,
    STORAGE_UNITS,
    applyQuotaToggle,
    defaultBenefitsDraft,
    defaultQuotaDraft,
    initialPlanFormValues,
    planEditorSectionForField,
    planInputFromFormValues,
    validateSpecOriginalPrice,
    type BenefitsDraft,
    type PlanEditorSection,
    type PlanFormValues,
    type QuotaDraft,
    type QuotaPeriodKey,
    type SpecDraft,
} from "./plan-editor-form";

// antd v6 useWatch 通知失效的兜底：以重渲染计数驱动 store 直读（见 PlanEditor 内注释）。
function countReducer(count: number): number {
    return count + 1;
}

const PLAN_STATUS_OPTIONS = ([0, 1, 2] as const).map((value) => ({ value, label: SUBSCRIPTION_PLAN_STATUS_LABELS[value] }));
const PURCHASE_LIMIT_OPTIONS = (Object.entries(PURCHASE_LIMIT_TYPE_LABELS) as Array<[PurchaseLimitType, string]>).map(([value, label]) => ({ value, label }));

const QUOTA_PERIOD_DRAFT_HINTS: Record<QuotaPeriodKey, string> = {
    daily: "每个自然日 0 点重置发放",
    weekly: "自订阅生效起每 7 天滚动发放",
    monthly: "自订阅生效起每 30 天滚动发放",
    oneTime: "整个订阅有效期发放一次，用完即止",
};

export function PlanEditor({
    open,
    plan,
    onClose,
    onSaved,
}: {
    open: boolean;
    plan: SubscriptionPlanView | null;
    onClose: () => void;
    onSaved: () => void | Promise<void>;
}) {
    const { message, modal } = App.useApp();
    const { references } = useAdminContext();
    const [form] = Form.useForm<PlanFormValues>();
    // 开关一律"读当前 store 值 → 生成新对象 → setFieldsValue 定向写入"：
    // 依赖 useWatch 旧值做整对象展开会丢字段或被浅比较吞掉更新，表现为"点击无反应"。
    const setBenefitEnabled = (key: "priorityLevel" | "maxConcurrentTasks" | "requestsPerMinute" | "storage", checked: boolean) => {
        const current = (form.getFieldValue("benefits") as BenefitsDraft | undefined) ?? defaultBenefitsDraft();
        form.setFieldsValue({ benefits: { ...current, [key]: { ...current[key], enabled: checked } } });
        bumpReadTick();
    };
    const setEarlyAccess = (checked: boolean) => {
        const current = (form.getFieldValue("benefits") as BenefitsDraft | undefined) ?? defaultBenefitsDraft();
        form.setFieldsValue({ benefits: { ...current, newModelEarlyAccess: checked } });
        bumpReadTick();
    };
    const [activeSection, setActiveSection] = useState<PlanEditorSection>("basic");
    const [saving, setSaving] = useState(false);
    const [migrationOpen, setMigrationOpen] = useState(false);
    const [planOptions, setPlanOptions] = useState<SubscriptionPlanView[]>([]);
    const [planOptionsLoading, setPlanOptionsLoading] = useState(false);
    const [modelsByChannel, setModelsByChannel] = useState<Record<string, ChannelModel[]>>({});
    // 渠道模型加载状态用 ref 跟踪：loadingSet / modelsMap 作为 state 会把 effect 的清理函数
    // 变成"自取消"（setState 触发 effect 重跑 → 上一次请求被 cancelled → 永远停在加载中）。
    const modelsByChannelRef = useRef<Record<string, ChannelModel[]>>({});
    const inFlightChannelsRef = useRef<Set<string>>(new Set());
    // antd v6（@rc-component/form）的 useWatch 在本编辑器的挂载时序下不向订阅者推送更新
    // （实测 store 已写入但视图不动，表现为"开关点击无反应"）。
    // 兜底：任何 store 变更（onValuesChange / 手动写入 / 打开弹窗）都 bump 一次重渲染，
    // 渲染期用 getFieldValue 直读最新草稿。
    const [readTick, bumpReadTick] = useReducer(countReducer, 0);
    const quota = (form.getFieldValue("quota") as QuotaDraft | undefined) ?? defaultQuotaDraft();
    const benefits = (form.getFieldValue("benefits") as BenefitsDraft | undefined) ?? defaultBenefitsDraft();
    const specs = (form.getFieldValue("specs") as SpecDraft[] | undefined) ?? [];
    const channelIds = (form.getFieldValue("channelIds") as string[] | undefined) ?? [];
    const editing = Boolean(plan);

    useEffect(() => {
        if (!open) return;
        // 表单完成初始化（initialValues 注入 store）后再读一次，编辑态才能显示已有配置。
        bumpReadTick();
    }, [open, plan]);

    useEffect(() => {
        if (!open) return;
        let cancelled = false;
        setPlanOptionsLoading(true);
        listAdminSubscriptionPlans({ page: 1, pageSize: 100 })
            .then((result) => {
                if (!cancelled) setPlanOptions((result.plans ?? []).filter((item) => item.id !== plan?.id));
            })
            .catch((error) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取套餐列表失败");
            })
            .finally(() => {
                if (!cancelled) setPlanOptionsLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [open, plan?.id, message]);

    const channelIdsKey = channelIds.join("|");
    useEffect(() => {
        const missing = channelIds.filter((id) => !(id in modelsByChannelRef.current) && !inFlightChannelsRef.current.has(id));
        if (missing.length === 0) return;
        missing.forEach((id) => inFlightChannelsRef.current.add(id));
        void Promise.all(
            missing.map(async (id) => {
                try {
                    const result = await listAdminChannelModels(id);
                    return [id, result.models ?? []] as const;
                } catch {
                    return [id, []] as const;
                }
            }),
        ).then((entries) => {
            entries.forEach(([id]) => inFlightChannelsRef.current.delete(id));
            setModelsByChannel((current) => {
                const next = { ...current, ...Object.fromEntries(entries) };
                modelsByChannelRef.current = next;
                return next;
            });
        });
    }, [channelIdsKey, channelIds]);

    const modelOptions = useMemo(
        () =>
            channelIds
                .map((channelId) => {
                    const channel = references.channels.find((item) => item.id === channelId);
                    const models = modelsByChannel[channelId] ?? [];
                    return {
                        label: channel?.name ?? channelId,
                        options: models.map((model) => ({
                            value: model.id,
                            label: `${model.displayName || model.modelKey}${model.enabled ? "" : "（已停用）"}`,
                        })),
                    };
                })
                .filter((group) => group.options.length > 0),
        [channelIds, modelsByChannel, references.channels],
    );
    // 已选渠道中还有未返回模型清单的，列表处于加载态。
    const modelsPending = channelIds.some((id) => !(id in modelsByChannel));
    // 加载完成但所选渠道下没有任何模型时，不能显示"请先选择渠道"误导管理员。
    const modelListEmpty = !modelsPending && channelIds.length > 0 && modelOptions.length === 0;

    const requestClose = () => {
        if (saving) return;
        modal.confirm({
            title: "放弃未保存的修改？",
            content: "当前修改尚未保存，关闭后将丢弃。",
            okText: "放弃修改",
            cancelText: "继续编辑",
            onOk: onClose,
        });
    };

    const save = async (migration?: PlanMigrationInput) => {
        let values: PlanFormValues;
        try {
            values = await form.validateFields();
            // validateFields 只返回注册字段：quota/benefits 的 enabled/disabled 开关没有对应的
            // Form.Item，会被整个丢掉（组装时被当成全部未启用，报"请至少启用一项套餐额度"）。
            // 开关草稿必须从 store 直读合并回 values。
            values = {
                ...values,
                quota: (form.getFieldValue("quota") as QuotaDraft | undefined) ?? values.quota,
                benefits: (form.getFieldValue("benefits") as BenefitsDraft | undefined) ?? values.benefits,
            };
        } catch (error) {
            const fields = (error as { errorFields?: { name: (string | number)[] }[] }).errorFields;
            if (fields?.length) {
                setActiveSection(planEditorSectionForField(fields[0].name));
                requestAnimationFrame(() => form.scrollToField(fields[0].name, { block: "center", focus: true }));
                message.warning("请检查标记的配置项后重试");
            }
            return;
        }
        let input: SubscriptionPlanInput;
        try {
            input = planInputFromFormValues(values);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "表单校验失败");
            return;
        }
        setSaving(true);
        try {
            if (plan) await updateAdminSubscriptionPlan(plan.id, input, migration);
            else await createAdminSubscriptionPlan(input);
            setMigrationOpen(false);
            try {
                await onSaved();
            } catch {
                message.warning("套餐已保存，但列表刷新失败，请手动刷新");
            }
            onClose();
            message.success(plan ? "套餐已更新" : "套餐已创建");
        } catch (error) {
            if (error instanceof ApiError && error.reason === "plan_migration_required") {
                if (plan) {
                    setMigrationOpen(true);
                } else {
                    message.error(error.message || "保存套餐失败");
                }
            } else {
                message.error(error instanceof Error ? error.message : "保存套餐失败");
            }
        } finally {
            setSaving(false);
        }
    };

    return (
        <>
            <AdminModal
                open={open}
                title={plan ? "编辑套餐" : "新增套餐"}
                width={1040}
                centered
                flush
                mask={{ closable: false }}
                keyboard={!saving}
                closable={!saving}
                onCancel={requestClose}
                styles={{ body: { minHeight: 0, maxHeight: "min(72vh, 720px)", overflow: "hidden", display: "flex", flexDirection: "column" } }}
                footer={
                    <div className="admin-subscription-editor-footer">
                        <Button disabled={saving} onClick={requestClose}>
                            取消
                        </Button>
                        <Button type="primary" loading={saving} onClick={() => void save()}>
                            {plan ? "保存修改" : "创建套餐"}
                        </Button>
                    </div>
                }
            >
                <Form
                    form={form}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={initialPlanFormValues(plan)}
                    disabled={saving}
                    onValuesChange={() => bumpReadTick()}
                    className="admin-subscription-editor-form"
                >
                    <Tabs
                        activeKey={activeSection}
                        onChange={(key) => setActiveSection(key as PlanEditorSection)}
                        animated={false}
                        items={[
                            {
                                key: "basic",
                                label: "基本信息",
                                forceRender: true,
                                children: (
                                    <div className="admin-subscription-editor-tab">
    <section className="admin-subscription-editor-section">
                                            <SectionHeading title="基本信息" description="套餐名称与介绍会展示在用户选购页，标签用于突出卖点。" />
                                            <div className="grid gap-x-4 sm:grid-cols-2">
                                                <Form.Item
                                                    name="name"
                                                    label="套餐名称"
                                                    rules={[
                                                        {
                                                            validator: async (_, value: string) => {
                                                                const length = Array.from(value?.trim() || "").length;
                                                                if (length < 1 || length > 10) throw new Error("套餐名称须为 1–10 字");
                                                            },
                                                        },
                                                    ]}
                                                >
                                                    <Input maxLength={10} showCount placeholder="例如：尝鲜月卡" />
                                                </Form.Item>
                                                <Form.Item name="sortOrder" label="排序" extra="数值越小越靠前。">
                                                    <InputNumber className="w-full" precision={0} placeholder="0" />
                                                </Form.Item>
                                            </div>
                                            <Form.Item
                                                name="description"
                                                label="套餐介绍"
                                                rules={[
                                                    {
                                                        validator: async (_, value: string) => {
                                                            const length = Array.from(value?.trim() || "").length;
                                                            if (length < 2 || length > 50) throw new Error("套餐介绍须为 2–50 字");
                                                        },
                                                    },
                                                ]}
                                            >
                                                <Input.TextArea rows={2} maxLength={50} showCount placeholder="一句话说明套餐的适用人群与卖点" />
                                            </Form.Item>
                                            <Form.Item name="status" label="状态">
                                                <Segmented options={PLAN_STATUS_OPTIONS} />
                                            </Form.Item>
                                            <PlanTagsEditor disabled={saving} />
    </section>
                                    </div>
                                ),
                            },
                            {
                                key: "specs",
                                label: "套餐规格",
                                forceRender: true,
                                children: (
                                    <div className="admin-subscription-editor-tab">
    <section className="admin-subscription-editor-section">
                                            <SectionHeading title="套餐规格" description="每个规格是一个可购买的档位；划线价用于展示原价对比，留空表示不展示。" />
                                            <Form.List
                                                name="specs"
                                                rules={[
                                                    {
                                                        validator: async (_, value: SpecDraft[]) => {
                                                            const list = value ?? [];
                                                            if (list.length > MAX_PLAN_SPECS) throw new Error(`最多配置 ${MAX_PLAN_SPECS} 个套餐规格`);
                                                            const duplicates = new Set<string>();
                                                            for (const spec of list) {
                                                                const name = spec?.name?.trim();
                                                                if (!name) continue;
                                                                if (duplicates.has(name)) throw new Error("规格名称不能重复");
                                                                duplicates.add(name);
                                                            }
                                                        },
                                                    },
                                                ]}
                                            >
                                                {(fields, { add, remove }, { errors }) => (
                                                    <div className="grid gap-3">
                                                        {fields.map(({ key, name }) => (
                                                            <SpecRow key={key} index={name} spec={specs[name]} disabled={saving} onRemove={() => remove(name)} />
                                                        ))}
                                                        <div className="flex items-center gap-3">
                                                            <Button type="dashed" icon={<Plus className="size-4" />} disabled={saving || fields.length >= MAX_PLAN_SPECS} onClick={() => add()}>
                                                                添加规格
                                                            </Button>
                                                            <span className="text-xs text-foreground/50">最多 {MAX_PLAN_SPECS} 个规格</span>
                                                        </div>
                                                        <Form.ErrorList errors={errors} />
                                                    </div>
                                                )}
                                            </Form.List>
    </section>
                                    </div>
                                ),
                            },
                            {
                                key: "quota",
                                label: "套餐额度",
                                forceRender: true,
                                children: (
                                    <div className="admin-subscription-editor-tab">
    <section className="admin-subscription-editor-section">
                                            <SectionHeading title="套餐额度" description="日、周、月额度是叠加上限，每次套餐消费同时计入所有开启的周期；任一周期用尽后，超出部分从账户积分扣除。日额度每日 0 点刷新，周/月额度从订阅开始时每 7/30 天刷新。" />
                                            {quota?.oneTime?.enabled ? <Alert type="info" showIcon title="一次性额度只能单独启用" description="启用一次性额度后，日/周/月额度会被关闭并锁定；关闭一次性额度后可重新配置周期额度。" /> : null}
                                            <div className="admin-subscription-editor-card">
                                                {QUOTA_PERIOD_KEYS.map((key) => (
                                                    <QuotaRow
                                                    key={key}
                                                    periodKey={key}
                                                    quota={quota}
                                                    disabled={saving}
                                                    onToggle={() => {
                                                        const current = (form.getFieldValue("quota") as QuotaDraft | undefined) ?? defaultQuotaDraft();
                                                        form.setFieldsValue({ quota: applyQuotaToggle(current, key) });
                                                        bumpReadTick();
                                                    }}
                                                />
                                                ))}
                                            </div>
    </section>
                                    </div>
                                ),
                            },
                            {
                                key: "benefits",
                                label: "套餐权益",
                                forceRender: true,
                                children: (
                                    <div className="admin-subscription-editor-tab">
    <section className="admin-subscription-editor-section">
                                            <SectionHeading title="套餐权益" description="权益不影响额度发放，仅增强调度、并发、频控与存储体验；未勾选的项按系统默认值执行。" />
                                            <div className="admin-subscription-editor-card">
                                                <BenefitRow
                                                    label="高峰优先处理"
                                                    hint="排队调度优先级，数值越大越优先。"
                                                    enabled={Boolean(benefits?.priorityLevel?.enabled)}
                                                    onToggle={(checked) => setBenefitEnabled("priorityLevel", checked)}
                                                >
                                                    <Form.Item name={["benefits", "priorityLevel", "value"]} className="admin-subscription-editor-inline-field" rules={[{ required: benefits?.priorityLevel?.enabled === true, message: "请填写优先级" }]}>
                                                        <InputNumber className="w-full" min={1} max={99} precision={0} disabled={!benefits?.priorityLevel?.enabled} placeholder="1–99" />
                                                    </Form.Item>
                                                </BenefitRow>
                                                <BenefitRow
                                                    label="同时任务数"
                                                    hint="允许同时进行的生成任务上限。"
                                                    enabled={Boolean(benefits?.maxConcurrentTasks?.enabled)}
                                                    onToggle={(checked) => setBenefitEnabled("maxConcurrentTasks", checked)}
                                                >
                                                    <Form.Item name={["benefits", "maxConcurrentTasks", "value"]} className="admin-subscription-editor-inline-field" rules={[{ required: benefits?.maxConcurrentTasks?.enabled === true, message: "请填写任务数" }]}>
                                                        <InputNumber className="w-full" min={1} precision={0} disabled={!benefits?.maxConcurrentTasks?.enabled} placeholder="例如 3" />
                                                    </Form.Item>
                                                </BenefitRow>
                                                <BenefitRow
                                                    label="每分钟请求"
                                                    hint="生成请求的每分钟频控上限。"
                                                    enabled={Boolean(benefits?.requestsPerMinute?.enabled)}
                                                    onToggle={(checked) => setBenefitEnabled("requestsPerMinute", checked)}
                                                >
                                                    <Form.Item name={["benefits", "requestsPerMinute", "value"]} className="admin-subscription-editor-inline-field" rules={[{ required: benefits?.requestsPerMinute?.enabled === true, message: "请填写请求数" }]}>
                                                        <InputNumber className="w-full" min={1} precision={0} disabled={!benefits?.requestsPerMinute?.enabled} placeholder="例如 60" />
                                                    </Form.Item>
                                                </BenefitRow>
                                                <BenefitRow
                                                    label="空间大小"
                                                    hint="订阅期内可用的素材存储空间。"
                                                    enabled={Boolean(benefits?.storage?.enabled)}
                                                    onToggle={(checked) => setBenefitEnabled("storage", checked)}
                                                >
                                                    <div className="flex items-center gap-2">
                                                        <Form.Item name={["benefits", "storage", "value"]} className="admin-subscription-editor-inline-field is-flex" rules={[{ required: benefits?.storage?.enabled === true, message: "请填写大小" }]}>
                                                            <InputNumber className="w-full" min={0} disabled={!benefits?.storage?.enabled} placeholder="例如 50" />
                                                        </Form.Item>
                                                        <Form.Item name={["benefits", "storage", "unit"]} className="admin-subscription-editor-inline-unit">
                                                            <Select aria-label="存储单位" disabled={!benefits?.storage?.enabled} options={STORAGE_UNITS.map((unit) => ({ value: unit.value, label: unit.label }))} />
                                                        </Form.Item>
                                                    </div>
                                                </BenefitRow>
                                                <BenefitRow
                                                    label="新模型尝鲜"
                                                    hint="优先体验平台新上线模型。"
                                                    enabled={Boolean(benefits?.newModelEarlyAccess)}
                                                    onToggle={setEarlyAccess}
                                                    switchOnly
                                                >
                                                    {null}
                                                </BenefitRow>
                                            </div>
                                            <Form.Item
                                                name="inheritPlanId"
                                                label="继承权益"
                                                extra="包含所选套餐的全部权益（不含额度）；当本套餐未配置某项权益时按继承结果生效。"
                                            >
                                                <Select
                                                    allowClear
                                                    loading={planOptionsLoading}
                                                    placeholder="不继承其他套餐"
                                                    options={planOptions.map((item) => ({ value: item.id, label: item.name }))}
                                                />
                                            </Form.Item>
    </section>
                                    </div>
                                ),
                            },
                            {
                                key: "scope",
                                label: "可用范围",
                                forceRender: true,
                                children: (
                                    <div className="admin-subscription-editor-tab">
    <section className="admin-subscription-editor-section">
                                            <SectionHeading title="可用范围" description="限定套餐额度可调用的渠道与模型；两者都留空表示不限制。" />
                                            <Alert type="info" showIcon title="不限制时，套餐额度可用于全部系统渠道模型。" />
                                            <Form.Item name="channelIds" label="可用渠道">
                                                <Select
                                                    mode="multiple"
                                                    allowClear
                                                    placeholder="全部渠道（不限制）"
                                                    options={references.channels.map((channel) => ({ value: channel.id, label: channel.enabled ? channel.name : `${channel.name}（已停用）` }))}
                                                />
                                            </Form.Item>
                                            <Form.Item
                                                name="channelModelIds"
                                                label="可用模型"
                                                extra="先选择渠道，再从渠道模型中精确勾选；留空表示所选渠道下全部模型可用。"
                                            >
                                                <Select
                                                    mode="multiple"
                                                    allowClear
                                                    loading={modelsPending}
                                                    placeholder="全部模型（不限制）"
                                                    options={modelOptions}
                                                    notFoundContent={modelsPending ? "正在读取渠道模型..." : channelIds.length === 0 ? "请先选择渠道" : "所选渠道下暂无模型"}
                                                />
                                            </Form.Item>
    </section>
                                    </div>
                                ),
                            },
                        ]}
                    />
                </Form>
            </AdminModal>
            {plan ? (
                <MigrationModal
                    open={migrationOpen}
                    plan={plan}
                    subscribersTotal={plan.activeSubscribers}
                    loading={saving}
                    onCancel={() => setMigrationOpen(false)}
                    onConfirm={(migration) => save(migration)}
                />
            ) : null}
        </>
    );
}

function SectionHeading({ title, description }: { title: string; description?: string }) {
    return (
        <header className="admin-subscription-editor-heading">
            <h2>{title}</h2>
            {description ? <p>{description}</p> : null}
        </header>
    );
}

function QuotaRow({ periodKey, quota, disabled, onToggle }: { periodKey: QuotaPeriodKey; quota: PlanFormValues["quota"] | undefined; disabled?: boolean; onToggle: () => void }) {
    const current = quota?.[periodKey];
    const enabled = Boolean(current?.enabled);
    const locked = Boolean(current?.disabled);
    return (
        <div className="admin-subscription-editor-row">
            <div className="admin-subscription-editor-row-info">
                <span className="admin-subscription-editor-row-title">
                    <Switch
                        aria-label={`${QUOTA_PERIOD_DRAFT_LABELS[periodKey]}开关`}
                        checked={enabled}
                        disabled={disabled || (periodKey !== "oneTime" && locked)}
                        onChange={onToggle}
                    />
                    {QUOTA_PERIOD_DRAFT_LABELS[periodKey]}
                </span>
                <span className="admin-subscription-editor-row-hint">{QUOTA_PERIOD_DRAFT_HINTS[periodKey]}</span>
            </div>
            <div className="admin-subscription-editor-row-control">
                <Form.Item
                    name={["quota", periodKey, "credits"]}
                    className="admin-subscription-editor-inline-field"
                    rules={[
                        {
                            validator: async (_, value: number | null) => {
                                if (!enabled) return;
                                if (typeof value !== "number" || !Number.isFinite(value) || value < 0) throw new Error("请填写不小于 0 的积分");
                            },
                        },
                    ]}
                >
                    <InputNumber className="w-full" min={0} precision={2} disabled={disabled || !enabled} placeholder="积分" addonAfter="积分" />
                </Form.Item>
            </div>
        </div>
    );
}

function BenefitRow({
    label,
    hint,
    enabled,
    onToggle,
    switchOnly = false,
    children,
}: {
    label: string;
    hint: string;
    enabled: boolean;
    onToggle: (checked: boolean) => void;
    switchOnly?: boolean;
    children: React.ReactNode;
}) {
    return (
        <div className="admin-subscription-editor-row">
            <div className="admin-subscription-editor-row-info">
                <span className="admin-subscription-editor-row-title">
                    {switchOnly ? (
                        <Switch checked={enabled} onChange={onToggle} aria-label={label} />
                    ) : (
                        <Checkbox checked={enabled} onChange={(event) => onToggle(event.target.checked)} aria-label={label} />
                    )}
                    {label}
                </span>
                <span className="admin-subscription-editor-row-hint">{hint}</span>
            </div>
            <div className="admin-subscription-editor-row-control">{children}</div>
        </div>
    );
}

function SpecRow({ index, spec, disabled, onRemove }: { index: number; spec: SpecDraft | undefined; disabled?: boolean; onRemove: () => void }) {
    const form = Form.useFormInstance<PlanFormValues>();
    return (
        <div className="admin-subscription-editor-spec">
            <div className="admin-subscription-editor-spec-head">
                <span className="admin-subscription-editor-spec-index">规格 {index + 1}</span>
                <Button type="text" size="small" aria-label={`删除规格 ${index + 1}`} icon={<Trash2 className="size-3.5" />} disabled={disabled} onClick={onRemove} />
            </div>
            <div className="admin-subscription-editor-grid is-specs">
                <Form.Item
                    name={[index, "name"]}
                    label="规格名"
                    rules={[
                        {
                            validator: async (_, value: string) => {
                                const length = Array.from(value?.trim() || "").length;
                                if (length < 1 || length > 10) throw new Error("规格名须为 1–10 字");
                            },
                        },
                    ]}
                >
                    <Input maxLength={10} placeholder="例如：月卡" disabled={disabled} />
                </Form.Item>
                <Form.Item name={[index, "price"]} label="售价（元）" rules={[{ required: true, message: "请填写售价" }]}>
                    <InputNumber className="w-full" min={0} precision={2} placeholder="0.00" disabled={disabled} />
                </Form.Item>
                <Form.Item
                    name={[index, "originalPrice"]}
                    label="划线价（元）"
                    extra="留空或 0 表示不展示。"
                    rules={[
                        {
                            validator: async (_, value: number | null) => {
                                const error = validateSpecOriginalPrice(form.getFieldValue(["specs", index, "price"]), value);
                                if (error) throw new Error(error);
                            },
                        },
                    ]}
                >
                    <InputNumber className="w-full" min={0} precision={2} placeholder="选填" disabled={disabled} />
                </Form.Item>
                <Form.Item name={[index, "validityDays"]} label="有效天数" rules={[{ required: true, message: "请填写有效天数" }]}>
                    <InputNumber className="w-full" min={1} precision={0} placeholder="30" disabled={disabled} />
                </Form.Item>
                <Form.Item name={[index, "status"]} label="状态" initialValue={0}>
                    <Segmented options={PLAN_STATUS_OPTIONS} disabled={disabled} />
                </Form.Item>
                <Form.Item name={[index, "limitType"]} label="限购" initialValue="none">
                    <Select options={PURCHASE_LIMIT_OPTIONS} disabled={disabled} />
                </Form.Item>
                <Form.Item
                    name={[index, "limitCount"]}
                    label="限购阈值"
                    rules={[
                        {
                            validator: async (_, value: number | null) => {
                                if (!spec || spec.limitType === "none") return;
                                if (typeof value !== "number" || !Number.isInteger(value) || value < 1) throw new Error("请填写不小于 1 的整数");
                            },
                        },
                    ]}
                >
                    <InputNumber className="w-full" min={1} precision={0} placeholder="选择限购后必填" disabled={disabled || !spec || spec.limitType === "none"} />
                </Form.Item>
            </div>
        </div>
    );
}
