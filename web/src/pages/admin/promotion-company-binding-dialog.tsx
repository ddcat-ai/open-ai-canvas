import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Input, Select } from "antd";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { bindPromotionCustomer, getPromotionCompanyOptions, transferPromotionCompany } from "@/services/api/promotion";

type Props = {
    actorId?: string;
    partnerId: string;
    partnerName: string;
    company?: { id: string; name: string };
    targets: { value: string; label: string }[];
    onClose: () => void;
};

export function PromotionCompanyBindingDialog({ actorId, partnerId, partnerName, company, targets, onClose }: Props) {
    const { message } = App.useApp();
    const cache = useQueryClient();
    const options = useQuery({
        queryKey: ["promotion-company-options", actorId],
        queryFn: getPromotionCompanyOptions,
        enabled: !company,
        retry: false,
    });
    const [selectedId, setSelectedId] = useState<string>();
    const [reason, setReason] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    async function save() {
        if (!selectedId || busy || (company && !reason.trim())) return;
        setBusy(true);
        setError("");
        try {
            if (company) await transferPromotionCompany(company.id, { expectedPartnerId: partnerId, targetPartnerId: selectedId, reason: reason.trim() });
            else await bindPromotionCustomer({ partnerId, companyId: selectedId });
            await Promise.all([
                cache.invalidateQueries({ queryKey: ["promotion-customers"] }),
                cache.invalidateQueries({ queryKey: ["promotion-ownership-history"] }),
            ]);
            message.success(company ? "企业归属已转移" : "企业已绑定");
            onClose();
        } catch (err) {
            setError(err instanceof Error ? err.message : "保存失败，请刷新客户列表后重试");
        } finally {
            setBusy(false);
        }
    }

    return (
        <AppModal
            title={company ? "转移企业归属" : "绑定企业"}
            open
            onCancel={() => !busy && onClose()}
            okText={company ? "确认转移" : "确认绑定"}
            confirmLoading={busy}
            okButtonProps={{ disabled: !selectedId || (company ? !reason.trim() : !options.data || options.isError) }}
            onOk={() => void save()}
        >
            <Form layout="vertical" disabled={busy}>
                {company ? (
                    <>
                        <p className="mb-4 break-all text-sm text-muted-foreground">
                            企业 <strong className="text-foreground">{company.name}</strong> 当前归属：{partnerName}
                        </p>
                        <Form.Item label="目标推广者" required>
                            <Select
                                aria-label="目标推广者"
                                showSearch
                                optionFilterProp="label"
                                value={selectedId}
                                onChange={setSelectedId}
                                options={targets}
                                placeholder="选择接收企业的推广者"
                            />
                        </Form.Item>
                        <Form.Item label="转移原因" required>
                            <Input.TextArea aria-label="转移原因" maxLength={120} rows={3} value={reason} onChange={(event) => setReason(event.target.value)} showCount />
                        </Form.Item>
                        <Alert type="warning" showIcon title="确认后立即生效，之前的归属历史记录保留。" />
                    </>
                ) : (
                    <>
                        <p className="mb-4 break-all text-sm text-muted-foreground">
                            归属推广者：<strong className="text-foreground">{partnerName}</strong>
                        </p>
                        {options.error ? (
                            <Alert
                                className="mb-3"
                                type="error"
                                title={options.error instanceof Error ? options.error.message : "读取企业列表失败"}
                                action={<Button onClick={() => void options.refetch()}>重试</Button>}
                            />
                        ) : null}
                        <Form.Item label="选择企业" required>
                            <Select
                                aria-label="选择企业"
                                showSearch
                                optionFilterProp="label"
                                loading={options.isFetching}
                                value={selectedId}
                                onChange={setSelectedId}
                                options={options.data?.items.map((item) => ({ value: item.id, label: item.name }))}
                                placeholder="搜索并选择企业"
                            />
                        </Form.Item>
                        <Alert type="info" showIcon title="每个企业仅能归属一位推广者，已有归属不会被覆盖。" />
                    </>
                )}
                {error ? <Alert className="mt-4" type="error" showIcon title={error} /> : null}
            </Form>
        </AppModal>
    );
}
