import { useEffect, useRef, useState } from "react";
import { App, Button, Input, Select, Switch } from "antd";
import { ArrowRight, Check, CloudUpload, ImagePlus, Trash2 } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { resourceFileUrl, uploadResourceFile } from "@/services/api/resources";
import { submitCanvasTemplate, templateQualityLabel } from "@/services/api/canvas-templates";
import "./publish-video-dialog.css";

export type PublishVideoSource = { resourceId?: string; title?: string; model?: string; prompt?: string; references?: string[]; referenceVideoId?: string; referenceCategories?: string[]; replaceMode?: string };
export function PublishVideoDialog({ source, onClose, onPublished }: { source: PublishVideoSource; onClose: () => void; onPublished?: () => void }) {
    const { message } = App.useApp();
    const [title, setTitle] = useState(source.title?.slice(0, 40) || "");
    const [prompt, setPrompt] = useState(source.prompt || "");
    const [model, setModel] = useState(source.model || "Seedance 2.0");
    const [description, setDescription] = useState("");
    const [video, setVideo] = useState({ id: source.resourceId || "", url: source.resourceId ? resourceFileUrl(source.resourceId) : "" });
    const [referenceVideo, setReferenceVideo] = useState({ id: source.referenceVideoId || "", url: source.referenceVideoId ? resourceFileUrl(source.referenceVideoId) : "" });
    const [refs, setRefs] = useState((source.references || []).slice(0, 3).map((id, i) => ({ id, url: resourceFileUrl(id), category: source.referenceCategories?.[i] || "product_image" })));
    const [download, setDownload] = useState(true);
    const [busy, setBusy] = useState("");
    const [error, setError] = useState("");
    const [quality, setQuality] = useState("");
    const [coverFile, setCoverFile] = useState<File | null>(null);
    const [published, setPublished] = useState(false);
    const player = useRef<HTMLVideoElement>(null);
    const referencePlayer = useRef<HTMLVideoElement>(null);
    const videoInput = useRef<HTMLInputElement>(null);
    const referenceVideoInput = useRef<HTMLInputElement>(null);
    const imageInput = useRef<HTMLInputElement>(null);
    const coverInput = useRef<HTMLInputElement>(null);
    const urls = useRef<string[]>([]);
    const controller = useRef(new AbortController());
    useEffect(
        () => () => {
            controller.current.abort();
            urls.current.forEach(URL.revokeObjectURL);
        },
        [],
    );
    const urlFor = (file: Blob) => {
        const url = URL.createObjectURL(file);
        urls.current.push(url);
        return url;
    };
    const upload = async (file: File, kind: "video" | "image", reference = false) => {
        if (busy) return;
        if (!file.type.startsWith(`${kind}/`) || file.size > (kind === "video" ? 2048 : 10) * 1024 * 1024) {
            setError(kind === "video" ? "请选择小于 2 GB 的视频" : "请选择小于 10 MB 的图片");
            return;
        }
        setBusy(kind === "video" ? "上传视频 0%" : "上传参考图…");
        setError("");
        try {
            let meta = {};
            if (kind === "video") {
                const probe = document.createElement("video");
                const url = urlFor(file);
                meta = await new Promise<{ width: number; height: number; durationMs: number }>((resolve, reject) => {
                    const timer = window.setTimeout(() => reject(new Error("视频信息读取超时，请使用 MP4 格式重试")), 15000);
                    probe.onloadedmetadata = () => {
                        window.clearTimeout(timer);
                        resolve({ width: probe.videoWidth, height: probe.videoHeight, durationMs: Math.round(probe.duration * 1000) });
                    };
                    probe.onerror = () => {
                        window.clearTimeout(timer);
                        reject(new Error("无法读取视频，请使用浏览器可播放的 MP4 文件"));
                    };
                    probe.src = url;
                });
                probe.removeAttribute("src");
                probe.load();
            }
            const result = await uploadResourceFile(file, kind, { ...meta, fileName: file.name, signal: controller.current.signal, ...(kind === "video" ? { purpose: "template-video" } : {}) }, (n, total) =>
                setBusy(`上传${kind === "video" ? "视频" : "参考图"} ${Math.round((n / total) * 100)}%`),
            );
            if (kind === "video") {
                if (reference) setReferenceVideo({ id: result.id, url: urlFor(file) });
                else setVideo({ id: result.id, url: urlFor(file) });
            } else setRefs((current) => [...current, { id: result.id, url: urlFor(file), category: "product_image" }].slice(0, 3));
        } catch (e) {
            if (!controller.current.signal.aborted) setError(e instanceof Error ? e.message : "上传未完成，请重新选择文件");
        } finally {
            setBusy("");
        }
    };
    const publish = async () => {
        if (busy) return;
        const element = player.current;
        if (!video.id || !referenceVideo.id || !title.trim() || !prompt.trim() || !model.trim()) {
            setError("请添加参考视频与生成结果，并填写作品名称、提示词和生成模型");
            return;
        }
        setBusy("正在提交审核…");
        setError("");
        try {
            let cover: Blob | null = coverFile;
            if (!cover) {
                if (!element?.videoWidth) throw new Error("视频尚未加载，请等待画面出现或选择封面图片");
                const canvas = document.createElement("canvas");
                const original = referencePlayer.current;
                const compare = Boolean(original?.videoWidth && original.readyState >= 2);
                canvas.width = element.videoWidth * (compare ? 2 : 1);
                canvas.height = element.videoHeight;
                const context = canvas.getContext("2d")!;
                if (compare && original) {
                    const scale = Math.min(element.videoWidth / original.videoWidth, element.videoHeight / original.videoHeight);
                    const w = original.videoWidth * scale,
                        h = original.videoHeight * scale;
                    context.drawImage(original, (element.videoWidth - w) / 2, (element.videoHeight - h) / 2, w, h);
                }
                context.drawImage(element, compare ? element.videoWidth : 0, 0);
                cover = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.88));
            }
            if (!cover) throw new Error("无法截取封面，请选择封面图片");
            const resource = await uploadResourceFile(cover, "image", { fileName: "ecommerce-cover.jpg", signal: controller.current.signal });
            await submitCanvasTemplate({
                canvasId: "",
                title: title.trim(),
                description,
                category: "ecommerce",
                tags: [],
                videoResourceId: video.id,
                coverResourceId: resource.id,
                allowDownload: download,
                ecommerce: {
                    prompt: prompt.trim(),
                    model: model.trim(),
                    referenceResourceIds: refs.map((r) => r.id),
                    referenceVideoResourceId: referenceVideo.id,
                    referenceCategories: refs.map((r) => r.category),
                    replaceMode: source.replaceMode || "product",
                },
            });
            setPublished(true);
            onPublished?.();
        } catch (e) {
            setError(e instanceof Error ? e.message : "提交审核未完成，填写内容已保留，请重试");
        } finally {
            setBusy("");
        }
    };
    return (
        <AppModal open centered width={920} title="上传电商作品" footer={null} onCancel={busy ? undefined : onClose} closable={!busy} mask={{ closable: !busy }} className="epv-dialog">
            {published ? (
                <div className="epv-success">
                    <Check size={32} />
                    <h2>作品已提交审核</h2>
                    <p>管理员审核通过后，将展示在首页的电商分类中</p>
                    <Button type="primary" onClick={onClose}>
                        完成
                    </Button>
                </div>
            ) : (
                <>
                    <div className="epv-body">
                        <section className="epv-preview">
                            <div className="epv-comparison">
                                <div className="epv-original">
                                    <strong>参考视频</strong>
                                    {referenceVideo.url ? (
                                        <video ref={referencePlayer} crossOrigin="anonymous" src={referenceVideo.url} controls playsInline preload="auto" />
                                    ) : (
                                        <button type="button" disabled={!!busy} onClick={() => referenceVideoInput.current?.click()}>
                                            <CloudUpload size={24} />
                                            <span>添加参考视频</span>
                                        </button>
                                    )}
                                    <Button type="text" size="small" disabled={!!busy} onClick={() => referenceVideoInput.current?.click()}>
                                        更换参考视频
                                    </Button>
                                </div>
                                <div className="epv-result">
                                    <strong>生成结果</strong>
                                    <div
                                        className="epv-stage"
                                        onDragOver={(e) => e.preventDefault()}
                                        onDrop={(e) => {
                                            e.preventDefault();
                                            const f = e.dataTransfer.files[0];
                                            if (f) void upload(f, "video");
                                        }}
                                    >
                                        {video.url ? (
                                            <video
                                                key={video.url}
                                                crossOrigin="anonymous"
                                                ref={player}
                                                src={video.url}
                                                controls
                                                playsInline
                                                preload="auto"
                                                onLoadedMetadata={(e) => setQuality(templateQualityLabel(e.currentTarget.videoWidth, e.currentTarget.videoHeight))}
                                            />
                                        ) : (
                                            <button type="button" onClick={() => videoInput.current?.click()}>
                                                <CloudUpload size={32} />
                                                <strong>添加成片视频</strong>
                                                <span>点击或拖入视频 · 最大 2 GB</span>
                                            </button>
                                        )}
                                    </div>
                                    <div className="epv-preview-tools">
                                        <span>{quality || "视频预览"}</span>
                                        <Button type="text" size="small" disabled={!!busy} onClick={() => videoInput.current?.click()}>
                                            更换视频
                                        </Button>
                                        <Button type="text" size="small" disabled={!!busy} onClick={() => coverInput.current?.click()}>
                                            {coverFile ? "更换封面" : "选择封面"}
                                        </Button>
                                    </div>
                                    <p className="epv-note">{coverFile ? `封面：${coverFile.name}` : "默认使用预览中的当前画面作为封面"}</p>
                                </div>
                            </div>
                            <div className="epv-reference-title">
                                <strong>参考图</strong>
                                <span>{refs.length} / 3</span>
                            </div>
                            <div className="epv-references">
                                {refs.map((ref, i) => (
                                    <div key={ref.id}>
                                        <img src={ref.url} alt={`参考图 ${i + 1}`} />
                                        <span>参考图 {i + 1}</span>
                                        <Button type="text" size="small" aria-label={`移除参考图 ${i + 1}`} icon={<Trash2 size={13} />} disabled={!!busy} onClick={() => setRefs((current) => current.filter((r) => r.id !== ref.id))} />
                                    </div>
                                ))}
                                {refs.length < 3 ? (
                                    <button type="button" disabled={!!busy} onClick={() => imageInput.current?.click()}>
                                        <ImagePlus size={20} />
                                        <span>添加参考图</span>
                                    </button>
                                ) : null}
                            </div>
                        </section>
                        <section className="epv-fields">
                            <label>
                                作品名称
                                <Input variant="filled" value={title} maxLength={40} showCount onChange={(e) => setTitle(e.target.value)} placeholder="例如：春日穿搭 · 商品同款视频" />
                            </label>
                            <div className="epv-row">
                                <label>
                                    发布分类
                                    <Select value="ecommerce" options={[{ value: "ecommerce", label: "电商" }]} disabled />
                                </label>
                                <label>
                                    生成模型
                                    <Select
                                        showSearch
                                        value={model}
                                        onChange={setModel}
                                        options={["Seedance 2.0", "Seedance 2.0 Fast", "Seedance 2.5", "Kling 4.0", ...(model && !["Seedance 2.0", "Seedance 2.0 Fast", "Seedance 2.5", "Kling 4.0"].includes(model) ? [model] : [])].map((value) => ({
                                            value,
                                            label: value,
                                        }))}
                                    />
                                </label>
                            </div>
                            <label>
                                生成提示词
                                <Input.TextArea variant="filled" value={prompt} maxLength={6000} showCount rows={5} onChange={(e) => setPrompt(e.target.value)} placeholder="描述主体、场景、动作和镜头，让其他创作者能生成同款" />
                            </label>
                            <label>
                                作品简介 · 选填
                                <Input.TextArea variant="filled" value={description} maxLength={500} rows={2} onChange={(e) => setDescription(e.target.value)} placeholder="介绍视频的创意或商品特点" />
                            </label>
                            <div className="epv-permission">
                                <div>
                                    允许下载<p>访客可下载公开的成片视频</p>
                                </div>
                                <Switch checked={download} onChange={setDownload} />
                            </div>
                            <p className="epv-note">审核通过后，视频、所选参考图和提示词将公开展示。请确认拥有素材的使用权。</p>
                        </section>
                    </div>
                    {error ? (
                        <p className="epv-error" role="alert">
                            {error}
                        </p>
                    ) : null}
                    <footer className="epv-footer">
                        <span role="status">{busy || "提交审核 · 电商"}</span>
                        <Button disabled={!!busy} onClick={onClose}>
                            取消
                        </Button>
                        <Button type="primary" loading={!!busy} icon={<ArrowRight size={16} />} onClick={() => void publish()}>
                            提交审核
                        </Button>
                    </footer>
                    <input
                        hidden
                        ref={referenceVideoInput}
                        type="file"
                        accept="video/mp4,video/webm,video/quicktime"
                        onChange={(e) => {
                            const file = e.target.files?.[0];
                            if (file) void upload(file, "video", true);
                            e.target.value = "";
                        }}
                    />
                    <input
                        hidden
                        ref={videoInput}
                        type="file"
                        accept="video/mp4,video/webm,video/quicktime"
                        onChange={(e) => {
                            const f = e.target.files?.[0];
                            if (f) void upload(f, "video");
                            e.target.value = "";
                        }}
                    />
                    <input
                        hidden
                        ref={imageInput}
                        type="file"
                        accept="image/jpeg,image/png,image/webp"
                        onChange={(e) => {
                            const f = e.target.files?.[0];
                            if (f) void upload(f, "image");
                            e.target.value = "";
                        }}
                    />
                    <input
                        hidden
                        ref={coverInput}
                        type="file"
                        accept="image/jpeg,image/png,image/webp"
                        onChange={(e) => {
                            const f = e.target.files?.[0];
                            if (f && f.size <= 10 * 1024 * 1024) setCoverFile(f);
                            else message.error("封面不能超过 10 MB");
                            e.target.value = "";
                        }}
                    />
                </>
            )}
        </AppModal>
    );
}
