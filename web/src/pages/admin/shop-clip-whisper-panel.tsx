import { useState } from "react";
import { useBeforeUnload, useBlocker } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Input, Spin, Tag } from "antd";
import { RadioTower } from "lucide-react";

import { clipLanguages, getClipWhisper, resetClipWhisper, saveClipWhisper, testClipWhisper, type ClipWhisperInput } from "@/services/api/clip-whisper";
import { AdminSelect } from "./ui/controls";
import { AdminModal } from "./ui/overlays";

const languageOptions = (Object.keys(clipLanguages) as Array<keyof typeof clipLanguages>).map((value) => ({ value, label: clipLanguages[value] }));
const sources = { admin: "后台配置", environment: "服务器配置", none: "未配置专用服务" };
const queryKey = ["admin-shop-clip-whisper"];

export default function ShopClipWhisperPanel() {
    const client = useQueryClient();
    const query = useQuery({ queryKey, queryFn: ({ signal }) => getClipWhisper(signal), retry: false, refetchOnWindowFocus: false });
    const [draft, setDraft] = useState<ClipWhisperInput>();
    const [busy, setBusy] = useState<"test" | "save" | "reset">();
    const [confirmReset, setConfirmReset] = useState(false);
    const [notice, setNotice] = useState<{ type: "success" | "error"; text: string }>();
    const saved = query.data;
    const dirty = !!draft && (draft.baseUrl.trim() !== saved?.baseUrl || draft.language !== saved?.language);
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
    const available = Boolean(values.baseUrl.trim() || saved.hasEnvironment);
    const disabled = Boolean(busy || query.isFetching);
    function edit(patch: Partial<ClipWhisperInput>) {
        setDraft({ ...values, ...patch });
        setNotice(undefined);
    }
    async function run(action: "test" | "save" | "reset") {
        if (disabled) return;
        setBusy(action);
        setNotice(undefined);
        try {
            if (action === "test") {
                const elapsed = await testClipWhisper(values);
                setNotice({ type: "success", text: `Whisper 已就绪，响应耗时 ${elapsed} ms。${dirty ? "当前修改尚未保存。" : ""}` });
                return;
            }
            const result = action === "save" ? await saveClipWhisper(values) : await resetClipWhisper();
            client.setQueryData(queryKey, result);
            setDraft(undefined);
            setNotice({ type: "success", text: action === "save" ? "已保存，后续剪辑将使用新配置。" : result.hasEnvironment ? "已恢复服务器配置。" : "已移除后台专用配置。" });
        } catch (error) {
            setNotice({ type: "error", text: error instanceof Error ? error.message : "操作失败，请重试" });
        } finally {
            setConfirmReset(false);
            setBusy(undefined);
        }
    }
    return (
        <section className="clip-pricing-panel" aria-labelledby="clip-whisper-title">
            <div className="clip-pricing-heading">
                <div>
                    <h2 id="clip-whisper-title">剪辑专用 Whisper</h2>
                    <p>为口播、混剪和字幕提供分段时间戳。修改只影响智能剪辑，爆款复刻保留原有听写方式。</p>
                </div>
                <Tag color={saved.source === "none" ? "warning" : "success"}>{sources[saved.source]}</Tag>
            </div>
            {query.isError && <Alert showIcon type="error" title={query.error.message} />}
            <div className="clip-pricing-field">
                <label htmlFor="clip-whisper-url">Whisper 服务地址</label>
                <Input
                    id="clip-whisper-url"
                    value={values.baseUrl}
                    placeholder={saved.hasEnvironment ? "留空使用服务器专用地址" : "https://whisper.example.com"}
                    allowClear
                    spellCheck={false}
                    autoComplete="off"
                    maxLength={2048}
                    disabled={disabled}
                    onChange={(e) => edit({ baseUrl: e.target.value })}
                />
                <p>填写 whisper.cpp 根地址，系统会追加 /inference。公网使用 HTTPS，内网主机需在服务器单独放行。请勿填写密钥或查询参数。</p>
                {values.baseUrl.trim() && <p>保存后，剪辑任务会把提取的音频发送到以上服务。请确认该地址可信。</p>}
            </div>
            <div className="clip-pricing-field">
                <span>识别语言</span>
                <AdminSelect ariaLabel="识别语言" className="w-full max-w-xs" options={languageOptions} value={values.language} disabled={disabled} onChange={(language) => edit({ language })} />
                <p>自动识别适合多语种素材。选择中文可跳过语言检测，两种模式均优先输出简体中文。</p>
            </div>
            {notice && (
                <div role="status">
                    <Alert showIcon type={notice.type} title={notice.text} />
                </div>
            )}
            <div className="clip-pricing-footer">
                <p>测试只检查模型是否就绪，不上传音频，也不保存修改。</p>
                <div className="flex flex-wrap gap-2">
                    {saved.source === "admin" && (
                        <Button onClick={() => setConfirmReset(true)} disabled={disabled || dirty}>
                            {saved.hasEnvironment ? "恢复服务器配置" : "移除配置"}
                        </Button>
                    )}
                    <Button loading={busy === "test"} disabled={disabled || !available} icon={<RadioTower size={15} aria-hidden />} onClick={() => void run("test")}>
                        测试连接
                    </Button>
                    <Button type="primary" disabled={disabled || !dirty || !available} loading={busy === "save"} onClick={() => void run("save")}>
                        保存配置
                    </Button>
                </div>
            </div>
            <AdminModal open={confirmReset} title={saved.hasEnvironment ? "恢复服务器配置？" : "移除剪辑专用配置？"} okText="确认" cancelText="取消" confirmLoading={busy === "reset"} onOk={() => void run("reset")} onCancel={() => setConfirmReset(false)}>
                {saved.hasEnvironment ? "将使用服务器预设的 Whisper 地址和自动识别语言。" : "移除后将沿用爆款复刻的语音识别设置。视频理解听写无法提供剪辑所需的精确时间戳。"}
            </AdminModal>
            <AdminModal open={blocker.state === "blocked"} title="放弃未保存的语音识别设置？" okText="放弃并离开" cancelText="继续编辑" onOk={() => blocker.proceed?.()} onCancel={() => blocker.reset?.()}>
                本次修改尚未保存，离开后将继续使用当前生效的配置。
            </AdminModal>
        </section>
    );
}
