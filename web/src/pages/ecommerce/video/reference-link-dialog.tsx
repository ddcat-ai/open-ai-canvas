import { Button, Input } from "antd";
import { useQueryClient } from "@tanstack/react-query";
import { ClipboardPaste, Download, FolderPlus, Link2, Video } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { resourceFileUrl } from "@/services/api/resources";
import { previewReferenceLink, saveReferenceMaterial, type ReferencePreview } from "@/services/api/video-replication";
import "./reference-link-dialog.css";

export type ReferencePick = { resourceId: string; name: string; width: number; height: number; durationMs: number };
export function referencePick(result: ReferencePreview): ReferencePick {
    const { title, width, height, durationMs } = result.source;
    return { resourceId: result.resourceId, name: title || "参考视频", width, height, durationMs };
}

export function ReferenceLinkDialog({ onClose, onUse }: { onClose: () => void; onUse: (item: ReferencePick) => void }) {
    const queryClient = useQueryClient();
    const [step, setStep] = useState<"input" | "result">("input");
    const [text, setText] = useState("");
    const [preview, setPreview] = useState<ReferencePreview>();
    const [link, setLink] = useState("");
    const [status, setStatus] = useState("");
    const [error, setError] = useState("");
    const [saving, setSaving] = useState(false);
    const [saved, setSaved] = useState(false);
    const request = useRef<AbortController | null>(null);
    useEffect(() => () => request.current?.abort(), []);
    async function parse() {
        if (!text.trim() || request.current) return;
        const controller = new AbortController();
        request.current = controller;
        setError("");
        setStatus("正在识别链接");
        try {
            const next = await previewReferenceLink(
                text.trim(),
                (event) => {
                    if (!controller.signal.aborted) setStatus(event.message || "正在解析视频");
                },
                controller.signal,
            );
            if (controller.signal.aborted) return;
            setPreview(next);
            setLink(text.trim());
            setSaved(false);
            setStep("result");
        } catch (cause) {
            if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "解析失败，请检查链接后重试");
        } finally {
            request.current = null;
            if (!controller.signal.aborted) setStatus("");
        }
    }
    async function paste() {
        try {
            setText(await navigator.clipboard.readText());
            setError("");
        } catch {
            setError("请在输入框中粘贴分享链接");
        }
    }
    async function save() {
        if (!preview || saving) return;
        setSaving(true);
        setError("");
        try {
            await saveReferenceMaterial(preview);
            setSaved(true);
            for (const library of ["shop-media-library", "asset-library", "asset-picker"]) {
                void queryClient.invalidateQueries({ queryKey: [library] });
            }
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "保存失败，请重试");
        } finally {
            setSaving(false);
        }
    }
    const source = preview?.source;
    return (
        <AppModal open title="短视频解析" centered footer={null} width={900} onCancel={onClose} className="ref-link-modal">
            <div className="ref-link-layout">
                <div className="ref-link-preview">
                    {preview ? (
                        <video key={preview.resourceId} src={resourceFileUrl(preview.resourceId)} controls playsInline preload="metadata" />
                    ) : (
                        <div>
                            <Video size={30} />
                            <span>解析后在这里预览视频</span>
                        </div>
                    )}
                </div>
                <section className="ref-link-panel" key={step}>
                    {step === "input" ? (
                        <>
                            <Input.TextArea aria-label="短视频分享链接" autoFocus rows={5} value={text} disabled={!!status} placeholder="粘贴短视频分享链接或分享文案" onChange={(e) => setText(e.target.value)} />
                            <Button icon={<ClipboardPaste size={15} />} disabled={!!status} onClick={() => void paste()}>
                                粘贴
                            </Button>
                            <Button block type="primary" loading={!!status} disabled={!text.trim()} onClick={() => void parse()}>
                                解析
                            </Button>
                            {status && <span role="status">{status}</span>}
                        </>
                    ) : source && preview ? (
                        <>
                            <h3>{source.title || "短视频"}</h3>
                            <p>{[source.platformLabel, `${(source.durationMs / 1000).toFixed(1)} 秒`, `${source.width}×${source.height}`, source.sizeBytes != null ? `${(source.sizeBytes / 1048576).toFixed(1)} MB` : ""].filter(Boolean).join(" · ")}</p>
                            <div className="ref-link-actions">
                                <Button block type="primary" onClick={() => onUse(referencePick(preview))}>
                                    用作参考视频
                                </Button>
                                <div>
                                    <Button type="text" href={`${resourceFileUrl(preview.resourceId)}?download=1`} download={`${source.title || "视频"}.mp4`} icon={<Download size={15} />}>
                                        下载
                                    </Button>
                                    <Button type="text" disabled={saved} loading={saving} onClick={() => void save()} icon={<FolderPlus size={15} />}>
                                        {saved ? "已保存到我的素材" : "保存到我的素材"}
                                    </Button>
                                </div>
                            </div>
                            <footer>
                                <Link2 size={15} />
                                <span title={source.sourceUrl || link}>{source.sourceUrl || link}</span>
                                <Button
                                    type="link"
                                    disabled={saving}
                                    onClick={() => {
                                        setText("");
                                        setError("");
                                        setStep("input");
                                    }}
                                >
                                    换一个
                                </Button>
                            </footer>
                        </>
                    ) : null}
                    {error && <div role="alert">{error}</div>}
                </section>
            </div>
        </AppModal>
    );
}
