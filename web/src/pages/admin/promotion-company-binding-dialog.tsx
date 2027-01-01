import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Input, Select } from "antd";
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
    const options = useQuery({ queryKey: ["promotion-company-options", actorId], queryFn: getPromotionCompanyOptions, enabled: !company, retry: false });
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
            await Promise.all([cache.invalidateQueries({ queryKey: ["promotion-customers"] }), cache.invalidateQueries({ queryKey: ["promotion-ownership-history"] })]);
            message.success(company ? "公司归属已转移" : "公司已绑定");
            onClose();
        } catch (err) {
            setError(err instanceof Error ? err.message : "保存失败，请刷新客户列表后重试");
        } finally {
            setBusy(false);
        }
    }
    return (
        <AppModal
            title={company ? "转移公司归属" : "绑定公司"}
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
                        <p className="mb-4 break-all">
                            {company.name} 当前归属：{partnerName}
                        </p>
                        <Form.Item label="目标推广人" required>
                            <Select aria-label="目标推广人" showSearch optionFilterProp="label" value={selectedId} onChange={setSelectedId} options={targets} placeholder="选择接收公司的推广人" />
                        </Form.Item>
                        <Form.Item label="转移原因" required>
                            <Input.TextArea aria-label="转移原因" maxLength={120} value={reason} onChange={(event) => setReason(event.target.value)} showCount />
                        </Form.Item>
                        <Alert type="warning" showIcon title="确认后立即生效，之前的归属记录保留。" />
                    </>
                ) : (
                    <>
                        <p className="mb-4 break-all">归属推广人：{partnerName}</p>
                        {options.error && <Alert type="error" title={options.error.message} action={<Button onClick={() => void options.refetch()}>重试</Button>} />}
                        <Form.Item label="公司名称" required>
                            <Select
                                aria-label="公司名称"
                                showSearch
                                optionFilterProp="label"
                                loading={options.isFetching}
                                value={selectedId}
                                onChange={setSelectedId}
                                options={options.data?.items.map((item) => ({ value: item.id, label: item.name }))}
                                placeholder="选择顶级公司"
                            />
                        </Form.Item>
                        <Alert type="info" showIcon title="公司只能归属一位推广人。已有归属不会被覆盖。" />
                    </>
                )}
                {error && <Alert className="mt-4" type="error" showIcon title={error} />}
            </Form>
        </AppModal>
    );
}
