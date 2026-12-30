import { useState } from "react";
import { App, Button, InputNumber, Select, Switch } from "antd";
import { useMutation } from "@tanstack/react-query";
import { AppModal } from "@/components/ui/product/app-modal";
import { updateDramaSettings, type DramaProductionView } from "@/services/api/drama";

export function BatchSettings({ projectId, production, onClose, onChanged, onAdvanced }: { projectId: string; production: DramaProductionView; onClose: () => void; onChanged: () => void; onAdvanced: () => void }) {
    const { message } = App.useApp();
    const [source] = useState(production);
    const [settings, setSettings] = useState(source.settings);
    const save = useMutation({
        mutationFn: () => updateDramaSettings(projectId, { expectedRevision: source.revision, settings }),
        onSuccess: () => {
            onChanged();
            onClose();
            message.success("批产设置已保存");
        },
        onError: (err) => message.error(err.message),
    });
    const patch = (changes: Partial<typeof settings>) => setSettings((current) => ({ ...current, ...changes }));
    return (
        <AppModal
            open
            onCancel={onClose}
            title="批产设置"
            centered
            width={520}
            rootClassName="drama-root drama-batch-modal"
            footer={
                <div className="drama-batch-footer">
                    <Button onClick={onAdvanced}>完整制作设置</Button>
                    <div className="drama-batch-footer-actions">
                        <Button onClick={onClose}>取消</Button>
                        <Button type="primary" loading={save.isPending} onClick={() => save.mutate()}>
                            保存设置
                        </Button>
                    </div>
                </div>
            }
        >
            <div className="drama-batch-options">
                <section className="drama-batch-section">
                    <h3>参考图与视频</h3>
                    <div className="drama-batch-row">
                        <div className="drama-batch-row-text">
                            <span>自动重试</span>
                            <small>模型限流或临时波动时自动退避重试（文本、图片、视频均生效），耗尽后再进入待处理。</small>
                        </div>
                        <Select aria-label="自动重试次数" value={settings.mediaRetries ?? 3} options={[1, 2, 3, 4, 5].map((v) => ({ value: v, label: `${v} 次` }))} onChange={(mediaRetries) => patch({ mediaRetries })} />
                    </div>
                    <div className="drama-batch-row">
                        <div className="drama-batch-row-text">
                            <span>模型异常自动切备用</span>
                            <small>主模型连续波动或画幅不符时，自动切至同能力健康备用模型继续制作。</small>
                        </div>
                        <Switch aria-label="模型异常自动切备用" checked={!!settings.autoFallbackModel} onChange={(autoFallbackModel) => patch({ autoFallbackModel })} />
                    </div>
                    <div className="drama-batch-row">
                        <div className="drama-batch-row-text">
                            <span>安全拦截自动合规润色</span>
                            <small>画面或视频描述触发模型安全审核时，自动改写为克制影视表达后重试一次。</small>
                        </div>
                        <Switch aria-label="安全拦截自动合规润色" checked={!!settings.autoSafeRewrite} onChange={(autoSafeRewrite) => patch({ autoSafeRewrite })} />
                    </div>
                    <div className="drama-batch-row">
                        <div className="drama-batch-row-text">
                            <span>主角定妆防降级锁</span>
                            <small>主角参考图失败时不静默退回纯文字生视频，避免前后镜头换脸。</small>
                        </div>
                        <Switch aria-label="主角定妆防降级锁" checked={!!settings.strictCastReferences} onChange={(strictCastReferences) => patch({ strictCastReferences })} />
                    </div>
                    <div className="drama-batch-row">
                        <div className="drama-batch-row-text">
                            <span>关键帧先行（首帧图 → 视频）</span>
                            <small>新场景首段先生成高清起幅关键帧锁定构图与人物，再由图生视频驱动动作。</small>
                        </div>
                        <Switch aria-label="关键帧先行" checked={!!settings.keyframeFirst} onChange={(keyframeFirst) => patch({ keyframeFirst })} />
                    </div>
                    {(
                        [
                            ["imageConcurrency", "参考图并发"],
                            ["videoConcurrency", "视频并发"],
                        ] as const
                    ).map(([key, label]) => (
                        <div className="drama-batch-row" key={key}>
                            <span className="drama-batch-row-text">{label}</span>
                            <InputNumber
                                aria-label={label}
                                min={1}
                                max={16}
                                precision={0}
                                value={settings[key] || settings.concurrency}
                                onChange={(v) => {
                                    if (v) patch({ [key]: v });
                                }}
                            />
                        </div>
                    ))}
                    <div className="drama-batch-row">
                        <div className="drama-batch-row-text">
                            <span>每段附图上限</span>
                            <small>0 表示使用模型上限。续接首帧会占用模型图片名额。</small>
                        </div>
                        <InputNumber
                            aria-label="每段附图上限"
                            min={0}
                            max={20}
                            precision={0}
                            value={settings.referenceLimit}
                            onChange={(v) => {
                                if (v != null) patch({ referenceLimit: v });
                            }}
                        />
                    </div>
                </section>
                <section className="drama-batch-section">
                    <h3>批量操作</h3>
                    <div className="drama-batch-row">
                        <span className="drama-batch-row-text">开工与放行免确认</span>
                        <Switch aria-label="开工与放行免确认" checked={!settings.confirmBatch} onChange={(v) => patch({ confirmBatch: !v })} />
                    </div>
                    <div className="drama-batch-row">
                        <span className="drama-batch-row-text">删除分镜免确认</span>
                        <Switch aria-label="删除分镜免确认" checked={!settings.confirmDelete} onChange={(v) => patch({ confirmDelete: !v })} />
                    </div>
                    <div className="drama-batch-row">
                        <span className="drama-batch-row-text">新增分集默认直通保真导入</span>
                        <Switch aria-label="直通保真导入" checked={!!settings.passthrough} onChange={(passthrough) => patch({ passthrough })} />
                    </div>
                </section>
            </div>
        </AppModal>
    );
}
