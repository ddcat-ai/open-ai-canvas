import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Button, InputNumber, Segmented, Select } from "antd";
import { Eye, Image, Info, Type, Video } from "lucide-react";
import { ImageParameterFields } from "@/components/image-parameter-fields";
import { ImageSizePicker } from "@/components/image-size-picker";
import { VideoDurationMenu, VideoSettingsMenu } from "@/components/video-parameter-fields";
import { imageQualityLabel } from "@/lib/image-quality";
import { imageResolutionUsesQuality } from "@/lib/image-size-presets";
import { modelCapabilityConfigFor, normalizeImageValue, normalizeVideoValue } from "@/lib/model-capabilities";
import { modelQuoteDescription, systemModelQuoteRequest } from "@/lib/model-pricing";
import type { ModelRequirements } from "@/lib/model-selection";
import { refreshSystemChannels } from "@/lib/user-session";
import { CreationModelPicker } from "@/pages/create/creation-model-picker";
import type { CreationMode } from "@/pages/create/creation-types";
import { AdminModal } from "@/pages/admin/ui/overlays";
import { quoteModel, type LogicalModelQuote } from "@/services/api/logical-models";
import { useEffectiveConfig, type AiConfig } from "@/stores/use-config-store";
import { useModelCatalogStore } from "@/stores/use-model-catalog-store";
import "./creation-model-catalog-dialog.css";

const catalogModes = {
    video: { label: "视频", icon: Video },
    image: { label: "图片", icon: Image },
    text: { label: "文本", icon: Type },
} satisfies Record<CreationMode, { label: string; icon: typeof Video }>;

const catalogOptions = (Object.keys(catalogModes) as CreationMode[]).map((value) => {
    const { label, icon: Icon } = catalogModes[value];
    return { label, value, icon: <Icon aria-hidden="true" /> };
});

const billingModeLabels: Record<LogicalModelQuote["billingMode"], string> = {
    fixed_request: "按次计费",
    per_second: "按秒计费",
    token: "按 Token 计费",
    image_usage: "按图片用量计费",
};

type VideoSimParams = { seconds: number; ratio: string; resolution: string; audio: boolean; refImages: number; refVideos: number; refVideoSeconds: number; refAudios: number; count: number };
type ImageSimParams = { size: string; quality: string; imageResolution: string; imageParameters: string; count: number; refImages: number };

function reloadCatalog() {
    void refreshSystemChannels().catch(() => {});
}

function formatCredits(value: number) {
    return value.toLocaleString("zh-CN", { maximumFractionDigits: 6 });
}

export function CreationModelCatalogDialog({ onClose }: { onClose: () => void }) {
    const [mode, setMode] = useState<CreationMode>("video");
    const [selection, setSelection] = useState<Partial<Record<CreationMode, string>>>({});
    const config = useEffectiveConfig();
    const status = useModelCatalogStore((state) => state.status);
    const [hasOpened, setHasOpened] = useState(false);
    useEffect(() => {
        reloadCatalog();
        setHasOpened(true);
    }, []);
    const ready = hasOpened && status === "ready";
    const failed = hasOpened && status === "error";
    const selected = selection[mode];

    return (
        <AdminModal
            open
            flush
            width={640}
            className="admin-creation-catalog-dialog"
            title={
                <div className="admin-creation-catalog-title">
                    <span className="admin-creation-catalog-title-icon">
                        <Eye aria-hidden="true" />
                    </span>
                    <div>创作端模型预览</div>
                </div>
            }
            onCancel={onClose}
            footer={null}
        >
            <div className="admin-creation-catalog-body">
                <Segmented className="admin-creation-catalog-modes" block aria-label="创作模型分类" options={catalogOptions} value={mode} onChange={setMode} />
                <section className="admin-creation-catalog-panel" aria-label={`${catalogModes[mode].label}模型`} aria-busy={!ready && !failed}>
                    <div>
                        <h2>{catalogModes[mode].label}模型</h2>
                        <p>按当前账号在创作首页的可见范围展示{mode === "text" ? "。" : "，参数与创作端一致，调参实时模拟计费。"}</p>
                    </div>
                    {ready ? (
                        <CreationModelPicker
                            key={mode}
                            config={config}
                            value={selected}
                            onChange={(model) => setSelection((current) => ({ ...current, [mode]: model }))}
                            mode={mode}
                            fullWidth
                            placeholder={`选择${catalogModes[mode].label}模型`}
                            popoverClassName="admin-creation-catalog-popover"
                        />
                    ) : (
                        <div className="admin-creation-catalog-placeholder" aria-hidden="true">
                            {failed ? "暂无法预览模型" : "正在读取目录…"}
                        </div>
                    )}
                    {ready && mode !== "text" && selected ? <SimulationPanel key={`${mode}:${selected}`} config={config} mode={mode} model={selected} /> : null}
                    {ready && mode !== "text" && !selected ? <p className="admin-creation-catalog-sim-hint">选择模型后可调整真实参数并模拟计费。</p> : null}
                </section>
            </div>
            <div className="admin-creation-catalog-footer">
                <div className="admin-creation-catalog-state" data-state={ready ? "ready" : failed ? "error" : "loading"}>
                    <span role="status">{ready ? "目录已加载" : failed ? "读取创作端模型失败，当前列表无法确认。" : "正在加载模型…"}</span>
                    {failed ? (
                        <Button size="small" onClick={reloadCatalog}>
                            重试
                        </Button>
                    ) : null}
                </div>
                <p className="admin-creation-catalog-note">
                    <Info aria-hidden="true" />
                    仅模拟计费，不发送生成请求、不扣积分。
                </p>
            </div>
        </AdminModal>
    );
}

function SimulationPanel({ config, mode, model }: { config: AiConfig; mode: "video" | "image"; model: string }) {
    const capability = useMemo(() => modelCapabilityConfigFor(config, model), [config, model]);
    const videoProfile = capability.video!;
    const imageProfile = capability.image!;
    const [videoParams, setVideoParams] = useState<VideoSimParams>(() => {
        const normalized = normalizeVideoValue(videoProfile, { seconds: String(videoProfile.duration.default), ratio: videoProfile.defaultRatio, resolution: videoProfile.defaultResolution });
        return { seconds: Number(normalized.seconds), ratio: normalized.ratio, resolution: normalized.resolution, audio: videoProfile.generateAudio.default, refImages: 0, refVideos: 0, refVideoSeconds: 5, refAudios: 0, count: 1 };
    });
    const [imageParams, setImageParams] = useState<ImageSimParams>(() => {
        const normalized = normalizeImageValue(imageProfile, { size: imageProfile.size.default, quality: imageProfile.quality.default, imageResolution: imageProfile.resolution.default, count: "1" });
        return { size: normalized.size, quality: normalized.quality, imageResolution: normalized.imageResolution || imageProfile.resolution.default, imageParameters: normalized.imageParameters || "{}", count: 1, refImages: 0 };
    });
    const [multiplier, setMultiplier] = useState<number | null>(1);
    const [quote, setQuote] = useState<LogicalModelQuote | null>(null);
    const [quoteError, setQuoteError] = useState("");
    const [quoting, setQuoting] = useState(false);

    const quoteRequest = useMemo(() => {
        if (mode === "video") {
            const simConfig: AiConfig = {
                ...config,
                model,
                videoModel: model,
                size: videoParams.ratio,
                videoSeconds: String(videoParams.seconds),
                vquality: videoParams.resolution,
                videoGenerateAudio: String(videoParams.audio),
            };
            const requirements: ModelRequirements = {
                capability: "video",
                input: {
                    textCount: 1,
                    imageCount: videoParams.refImages,
                    videoCount: videoParams.refVideos,
                    audioCount: videoParams.refAudios,
                    characterCount: 0,
                    videoDurationsMs: videoParams.refVideos > 0 ? Array.from({ length: videoParams.refVideos }, () => Math.round(videoParams.refVideoSeconds * 1000)) : undefined,
                },
                videoSeconds: String(videoParams.seconds),
                options: { size: videoParams.ratio, videoSeconds: videoParams.seconds, vquality: videoParams.resolution, videoGenerateAudio: videoParams.audio },
            };
            return systemModelQuoteRequest(simConfig, model, "video", requirements);
        }
        const { size, quality, imageResolution, imageParameters, refImages } = imageParams;
        const simConfig: AiConfig = { ...config, model, imageModel: model, size, quality, imageResolution, imageParameters, count: "1" };
        const requirements: ModelRequirements = {
            capability: "image",
            input: { textCount: 1, imageCount: refImages, videoCount: 0, audioCount: 0, characterCount: 0 },
            imageSize: size,
            options: { size, quality, imageResolution, count: 1 },
        };
        return systemModelQuoteRequest(simConfig, model, "image", requirements);
    }, [
        config,
        imageParams.size,
        imageParams.quality,
        imageParams.imageResolution,
        imageParams.imageParameters,
        imageParams.refImages,
        mode,
        model,
        videoParams.seconds,
        videoParams.ratio,
        videoParams.resolution,
        videoParams.audio,
        videoParams.refImages,
        videoParams.refVideos,
        videoParams.refVideoSeconds,
        videoParams.refAudios,
    ]);

    useEffect(() => {
        if (!quoteRequest) {
            setQuote(null);
            setQuoteError("当前模型无法模拟报价：仅系统渠道模型支持，或当前参数组合不完整。");
            setQuoting(false);
            return;
        }
        const controller = new AbortController();
        setQuoting(true);
        const timer = window.setTimeout(() => {
            quoteModel(quoteRequest, controller.signal)
                .then(({ quote: next }) => {
                    setQuote(next);
                    setQuoteError("");
                })
                .catch((error: unknown) => {
                    if (controller.signal.aborted) return;
                    setQuote(null);
                    setQuoteError(error instanceof Error && error.message ? error.message : "报价失败，请稍后重试。");
                })
                .finally(() => {
                    if (!controller.signal.aborted) setQuoting(false);
                });
        }, 300);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [quoteRequest]);

    const taskCount = mode === "image" ? Math.max(1, Math.floor(imageParams.count) || 1) : Math.max(1, Math.floor(videoParams.count) || 1);
    const baseCredits = quote ? (quote.amountMicrocredits / 1_000_000) * taskCount : null;
    const effectiveMultiplier = multiplier !== null && Number.isFinite(multiplier) && multiplier > 0 ? multiplier : null;
    const simulatedCredits = baseCredits !== null && effectiveMultiplier !== null ? baseCredits * effectiveMultiplier : null;

    return (
        <div className="admin-creation-catalog-sim">
            <div className="admin-creation-catalog-sim-params">
                {mode === "video" ? (
                    <>
                        <div className="admin-creation-catalog-sim-wide admin-creation-catalog-sim-video-controls">
                            <VideoSettingsMenu
                                popoverClassName="admin-creation-catalog-video-popover"
                                profile={videoProfile}
                                ratio={videoParams.ratio}
                                onRatioChange={(ratio) => setVideoParams((current) => ({ ...current, ratio }))}
                                videoQuality={videoParams.resolution.replace(/p$/i, "")}
                                onVideoQualityChange={(quality) => setVideoParams((current) => ({ ...current, resolution: videoProfile.resolutions.find((value) => value.replace(/p$/i, "") === quality) || current.resolution }))}
                            />
                            <VideoDurationMenu
                                popoverClassName="admin-creation-catalog-video-popover"
                                profile={videoProfile}
                                seconds={String(videoParams.seconds)}
                                onChange={(seconds) => setVideoParams((current) => ({ ...current, seconds: Number(seconds) || current.seconds }))}
                            />
                            {videoProfile.generateAudio.supported ? (
                                <button type="button" className="creation-chat-control" aria-pressed={videoParams.audio} aria-label="生成音频" onClick={() => setVideoParams((current) => ({ ...current, audio: !current.audio }))}>
                                    <span>有声</span>
                                </button>
                            ) : null}
                        </div>
                        <SimField label="参考图">
                            <InputNumber
                                aria-label="参考图张数"
                                min={0}
                                max={videoProfile.references.maxImages}
                                value={videoParams.refImages}
                                suffix="张"
                                onChange={(refImages) => setVideoParams((current) => ({ ...current, refImages: refImages ?? 0 }))}
                            />
                        </SimField>
                        <SimField label="参考视频">
                            <InputNumber
                                aria-label="参考视频数量"
                                min={0}
                                max={videoProfile.references.maxVideos}
                                value={videoParams.refVideos}
                                suffix="段"
                                onChange={(refVideos) => setVideoParams((current) => ({ ...current, refVideos: refVideos ?? 0 }))}
                            />
                        </SimField>
                        {videoProfile.references.maxAudios > 0 ? (
                            <SimField label="参考音频">
                                <InputNumber
                                    aria-label="参考音频段数"
                                    min={0}
                                    max={videoProfile.references.maxAudios}
                                    value={videoParams.refAudios}
                                    suffix="段"
                                    onChange={(refAudios) => setVideoParams((current) => ({ ...current, refAudios: refAudios ?? 0 }))}
                                />
                            </SimField>
                        ) : null}
                        <SimField label="条数">
                            <InputNumber aria-label="生成条数" min={1} max={15} value={videoParams.count} suffix="条" onChange={(count) => setVideoParams((current) => ({ ...current, count: count ?? 1 }))} />
                        </SimField>
                        {videoParams.refVideos > 0 ? (
                            <SimField label="每段参考时长">
                                <InputNumber
                                    aria-label="每段参考视频时长（秒）"
                                    min={1}
                                    max={600}
                                    value={videoParams.refVideoSeconds}
                                    suffix="秒"
                                    onChange={(refVideoSeconds) => setVideoParams((current) => ({ ...current, refVideoSeconds: refVideoSeconds ?? current.refVideoSeconds }))}
                                />
                            </SimField>
                        ) : null}
                    </>
                ) : imageProfile.parameters ? (
                    <>
                        <div className="admin-creation-catalog-sim-wide">
                            <ImageParameterFields
                                profile={imageProfile}
                                countLimit={15}
                                config={{
                                    size: imageParams.size,
                                    quality: imageParams.quality,
                                    imageResolution: imageParams.imageResolution,
                                    imageParameters: imageParams.imageParameters,
                                    count: String(imageParams.count),
                                    transparentBackground: config.transparentBackground,
                                }}
                                onChange={(key, value) =>
                                    setImageParams((current) => ({
                                        ...current,
                                        ...(key === "size" ? { size: value } : {}),
                                        ...(key === "quality" ? { quality: value } : {}),
                                        ...(key === "imageResolution" ? { imageResolution: value } : {}),
                                        ...(key === "imageParameters" ? { imageParameters: value } : {}),
                                        ...(key === "count" ? { count: Math.max(1, Math.min(15, Number(value) || 1)) } : {}),
                                    }))
                                }
                            />
                        </div>
                        <SimField label="参考图">
                            <InputNumber
                                aria-label="参考图张数"
                                min={0}
                                max={imageProfile.references.maxImages}
                                value={imageParams.refImages}
                                suffix="张"
                                onChange={(refImages) => setImageParams((current) => ({ ...current, refImages: refImages ?? 0 }))}
                            />
                        </SimField>
                    </>
                ) : (
                    <>
                        <div className="admin-creation-catalog-sim-wide">
                            <ImageSizePicker
                                profile={imageProfile}
                                size={imageParams.size}
                                quality={imageParams.quality}
                                imageResolution={imageParams.imageResolution}
                                onChange={(size, quality, resolution) => setImageParams((current) => ({ ...current, size, ...(quality ? { quality } : {}), ...(resolution ? { imageResolution: resolution } : {}) }))}
                            />
                        </div>
                        {imageProfile.quality.supported && !imageResolutionUsesQuality(imageProfile) ? (
                            <SimField label="质量">
                                <Select
                                    aria-label="图片质量"
                                    value={imageParams.quality}
                                    options={imageProfile.quality.values.map((value) => ({ value, label: imageQualityLabel(value) }))}
                                    onChange={(quality) => setImageParams((current) => ({ ...current, quality }))}
                                />
                            </SimField>
                        ) : null}
                        <SimField label="张数">
                            <InputNumber aria-label="生成张数" min={1} max={15} value={imageParams.count} suffix="张" onChange={(count) => setImageParams((current) => ({ ...current, count: count ?? 1 }))} />
                        </SimField>
                        <SimField label="参考图">
                            <InputNumber
                                aria-label="参考图张数"
                                min={0}
                                max={imageProfile.references.maxImages}
                                value={imageParams.refImages}
                                suffix="张"
                                onChange={(refImages) => setImageParams((current) => ({ ...current, refImages: refImages ?? 0 }))}
                            />
                        </SimField>
                    </>
                )}
                <SimField label="倍率">
                    <InputNumber aria-label="模拟倍率" min={0} step={0.1} value={multiplier} prefix="×" onChange={(value) => setMultiplier(value)} />
                </SimField>
            </div>
            <div className="admin-creation-catalog-sim-result" role="status" aria-live="polite">
                {quoteError ? (
                    <p className="admin-creation-catalog-sim-error">{quoteError}</p>
                ) : quote && baseCredits !== null ? (
                    <>
                        <p className="admin-creation-catalog-sim-total">
                            {quote.estimated ? "预估 " : ""}原价 {formatCredits(baseCredits)} 积分
                            {effectiveMultiplier !== null && simulatedCredits !== null ? (
                                <>
                                    {" × "}
                                    {formatCredits(effectiveMultiplier)} = <strong>模拟 {formatCredits(simulatedCredits)} 积分</strong>
                                </>
                            ) : (
                                <span className="admin-creation-catalog-sim-error">（倍率需大于 0）</span>
                            )}
                            {quoting ? <span className="admin-creation-catalog-sim-quoting">报价中…</span> : null}
                        </p>
                        <p className="admin-creation-catalog-sim-detail">
                            {billingModeLabels[quote.billingMode]} · 计费数量 {formatCredits(quote.quantity)}
                            {quote.quantity > 0 ? ` · 单价 ${formatCredits(quote.amountMicrocredits / quote.quantity / 1_000_000)} 积分` : ""}
                            {taskCount > 1 ? ` · 单${mode === "image" ? "张" : "条"} ${formatCredits(quote.amountMicrocredits / 1_000_000)} 积分 × ${taskCount} ${mode === "image" ? "张" : "条"}` : ""}
                        </p>
                        <p className="admin-creation-catalog-sim-detail">{modelQuoteDescription(quote)}</p>
                    </>
                ) : (
                    <p className="admin-creation-catalog-sim-detail">{quoting ? "报价中…" : "调整参数后自动报价。"}</p>
                )}
            </div>
        </div>
    );
}

function SimField({ label, children }: { label: string; children: ReactNode }) {
    return (
        <label className="admin-creation-catalog-sim-field">
            <span>{label}</span>
            {children}
        </label>
    );
}
