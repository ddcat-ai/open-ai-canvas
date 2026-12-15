import { useState } from "react";
import { Link, useBeforeUnload, useBlocker } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Spin, Tag } from "antd";
import { RefreshCw } from "lucide-react";

import { clipLanguages, getClipASR, resetClipASR, saveClipASR, type ClipASRInput } from "@/services/api/clip-asr";
import { AdminSelect } from "./ui/controls";
import { AdminModal } from "./ui/overlays";

const languageOptions = (Object.keys(clipLanguages) as Array<keyof typeof clipLanguages>).map((value) => ({ value, label: clipLanguages[value] }));
const sources = { admin: "已选择模型", inherited: "沿用已有识别配置", none: "未配置", unavailable: "已选模型不可用" };
const queryKey = ["admin-shop-clip-asr"];

export default function ShopClipASRPanel() {
    const client = useQueryClient();
    const query = useQuery({ queryKey, queryFn: ({ signal }) => getClipASR(signal), retry: false, refetchOnWindowFocus: false });
    const [draft, setDraft] = useState<ClipASRInput>();
    const [busy, setBusy] = useState<"save" | "reset">();
    const [confirmReset, setConfirmReset] = useState(false);
    const [notice, setNotice] = useState<{ type: "success" | "error"; text: string }>();
    const saved = query.data;
    const dirty = !!draft && (draft.channelModelId !== saved?.channelModelId || draft.language !== saved?.language);
    const blocker = useBlocker(dirty);
    useBeforeUnload((event) => {
        if (dirty) event.preventDefault();
    });
    if (query.isPending)
        return (
            <div role="status">
                <Spin /> 正在读取识别配置
            </div>
        );
    if (!saved) return <Alert type="error" showIcon title={query.error?.message || "无法读取剪辑语音识别配置"} action={<Button onClick={() => void query.refetch()}>重试</Button>} />;
    const values = draft ?? saved;
    const choices = saved.models.map(({ id, label }) => ({ value: id, label }));
    const selected = choices.some((item) => item.value === values.channelModelId);
    const configured = saved.source === "admin" || saved.source === "unavailable";
    const disabled = Boolean(busy || query.isFetching);
    function edit(patch: Partial<ClipASRInput>) {
        setDraft({ ...values, ...patch });
        setNotice(undefined);
    }
    async function run(action: "save" | "reset") {
        if (disabled) return;
        setBusy(action);
        setNotice(undefined);
        try {
            const result = action === "save" ? await saveClipASR(values) : await resetClipASR();
            client.setQueryData(queryKey, result);
            setDraft(undefined);
            if (result.source === "unavailable") {
                setNotice({ type: "error", text: "已选模型不可用，请检查渠道或重新选择。" });
            } else {
                setNotice({ type: "success", text: action === "save" ? "剪辑识别模型已保存。" : "已移除剪辑的模型选择。" });
            }
        } catch (error) {
            setNotice({ type: "error", text: error instanceof Error ? error.message : "操作失败，请重试" });
        } finally {
            setConfirmReset(false);
            setBusy(undefined);
        }
    }
    return (
        <section className="clip-pricing-panel" aria-labelledby="clip-asr-title">
            <div className="clip-pricing-heading">
                <div>
                    <h2 id="clip-asr-title">语音识别模型（ASR）</h2>
                    <p>口播、混剪和字幕使用模型返回的分段时间戳。修改仅对智能剪辑生效。</p>
                </div>
                <Tag color={saved.source === "none" || saved.source === "unavailable" ? "warning" : "success"}>{sources[saved.source]}</Tag>
            </div>
            {query.isError && <Alert showIcon type="error" title={query.error.message} />}
            {saved.source === "unavailable" && <Alert showIcon type="warning" title="已选择的模型当前不可用，剪辑已停止使用它。请检查渠道、价格档和模型状态，或选择其他模型。" />}
            <div className="clip-pricing-field">
                <span>系统渠道模型</span>
                <div>
                    <AdminSelect
                        ariaLabel="系统渠道模型"
                        className="min-w-0 flex-1"
                        options={choices}
                        value={selected ? values.channelModelId : undefined}
                        placeholder={choices.length ? "请选择支持分段时间戳的语音识别模型" : "暂无可用的 ASR 模型"}
                        disabled={disabled || choices.length === 0}
                        onChange={(channelModelId) => edit({ channelModelId })}
                    />
                    <Button loading={query.isFetching} disabled={Boolean(busy)} icon={<RefreshCw size={15} aria-hidden />} onClick={() => void query.refetch()}>
                        刷新
                    </Button>
                </div>
                <p>
                    直接使用<Link to="/admin/channels">渠道与模型</Link>中的配置和权限。请确认模型已启用、已定价，并支持分段转写。
                </p>
                {choices.length === 0 && <p>配音和只返回整段文字的模型无法生成精确字幕。请先在渠道中配置支持分段时间戳的语音识别模型，再刷新列表。</p>}
            </div>
            <div className="clip-pricing-field">
                <span>识别语言</span>
                <AdminSelect ariaLabel="识别语言" className="w-full max-w-xs" options={languageOptions} value={values.language} disabled={disabled || !selected} onChange={(language) => edit({ language })} />
            </div>
            {notice && (
                <div role="status">
                    <Alert showIcon type={notice.type} title={notice.text} />
                </div>
            )}
            <div className="clip-pricing-footer">
                <p>保存时不会发送音频，也不会修改爆款复刻配置。</p>
                <div className="flex flex-wrap gap-2">
                    {configured && (
                        <Button onClick={() => setConfirmReset(true)} disabled={disabled || dirty}>
                            移除选择
                        </Button>
                    )}
                    <Button type="primary" disabled={disabled || !dirty || !selected} loading={busy === "save"} onClick={() => void run("save")}>
                        保存配置
                    </Button>
                </div>
            </div>
            <AdminModal open={confirmReset} title="移除剪辑的模型选择？" okText="确认移除" cancelText="取消" confirmLoading={busy === "reset"} onOk={() => void run("reset")} onCancel={() => setConfirmReset(false)}>
                移除后将沿用已有的语音识别配置。如果只有视频理解听写，精确字幕和依赖字幕的剪辑将暂时不可用。
            </AdminModal>
            <AdminModal open={blocker.state === "blocked"} title="放弃未保存的语音识别设置？" okText="放弃并离开" cancelText="继续编辑" onOk={() => blocker.proceed?.()} onCancel={() => blocker.reset?.()}>
                本次修改尚未保存，离开后将继续使用当前生效的配置。
            </AdminModal>
        </section>
    );
}
