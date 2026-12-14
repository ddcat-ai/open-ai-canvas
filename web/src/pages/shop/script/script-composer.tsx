import { useNativeDropState } from "@/hooks/use-native-drop-state";
import { App, Input, Popover, Switch } from "antd";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { ArrowUp, AtSign, ImagePlus, LoaderCircle, Mic, Scissors, UserRound, Video, X } from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState, type DragEvent, type ReactNode, type RefObject } from "react";

import { CreditStar } from "@/components/ui/credit-star";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { Select } from "@/components/ui/base/select";
import { ReferencePromptTextarea } from "@/components/ui/reference-prompt-textarea";
import type { CanvasResourceMentionTextareaActions } from "@/components/canvas/canvas-resource-mention-textarea";
import { linkProgressText } from "@/pages/ecommerce/video/link-progress";
import type { EcommerceVideoState } from "@/pages/ecommerce/video/use-ecommerce-video";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import type { MaterialSlot } from "@/pages/ecommerce/video/video-kinds";
import { viralReferenceItems } from "@/pages/ecommerce/video/viral-reference-images";
import { creditsLabel, useScriptCreditsQuote, useViralMedia, ViralPreviewModal } from "@/pages/ecommerce/video/viral-script-panel";
import { TrimVideoModal } from "@/pages/ecommerce/video/video-editors";
import { referencePick } from "@/pages/ecommerce/video/reference-link-dialog";
import { resourceFileUrl } from "@/services/api/resources";
import { modelDisplayName } from "@/stores/use-config-store";
import type { StudioCatalog } from "@/services/api/studio-catalog";
import "@/pages/ecommerce/composer.css";
import "@/pages/ecommerce/output-gallery.css";
import "@/pages/ecommerce/video/ecommerce-video.css";
import "@/pages/ecommerce/video/viral-plan.css";
import { BrainButtonLabel, ScriptBrainModal, type BrainView } from "./script-brain";
import { ScriptModelButton, ScriptPop, ScriptSpecButton } from "./script-spec";
import type { ScriptFormat } from "../script-formats";
import { ShopMediaLibrary } from "../shop-media-library";
import { ShopReferencePreview } from "../shop-reference-preview";
import { useMaterialPaste } from "../use-material-paste";
import { ScriptModelLibrary } from "./script-model-library";
import { applyStudioChoicePrompt, StudioChoiceControls, StudioSelectedTemplate } from "./script-studio-catalog";
import { SCRIPT_MODEL_LIMIT } from "./script-model-catalog";
import { DRAMA_COMMERCE_FORMAT, DRAMA_STYLES, dramaStyle } from "./drama-styles";
import "./drama-commerce.css";
import "../shop-video.css";
import "./script.css";

/**
 * 剧本创作输入框：场景使用商品图 / 模特图 / 音频参考，视频创作保留图片 / 视频 / 参考音频。
 * 剧本创作页和电商首页「视频」共用组件，草稿与任务按账号和入口分别保存。
 */
export function ScriptComposer({ state, p, format, textareaRef, studioCatalog }: { state: EcommerceVideoState; p: ViralPlan; format: ScriptFormat; textareaRef?: RefObject<HTMLTextAreaElement | null>; studioCatalog?: StudioCatalog }) {
    const { message } = App.useApp();
    const reduced = useReducedMotion();
    const productNameID = useId();
    const media = useViralMedia(p);
    const [brainOpen, setBrainOpen] = useState(false);
    const [brainView, setBrainView] = useState<BrainView>(1);
    const [preview, setPreview] = useState(false);
    const [dragging, setDragging] = useNativeDropState();
    const imageInput = useRef<HTMLInputElement>(null);
    const [modelLib, setModelLib] = useState(false);
    const [videoLib, setVideoLib] = useState(false);
    const [audioLib, setAudioLib] = useState(false);
    const [trimOpen, setTrimOpen] = useState(false);
    const ownTextarea = useRef<HTMLTextAreaElement>(null);
    const textarea = textareaRef || ownTextarea;
    const promptActions = useRef<CanvasResourceMentionTextareaActions | null>(null);

    useEffect(() => {
        setBrainOpen(false);
        setBrainView(1);
        setPreview(false);
    }, [p.materialReset]);

    const freeCreation = format.id === "free";
    const guidedStudio = state.workspace === "script" && freeCreation;
    const dramaCommerce = format.id === DRAMA_COMMERCE_FORMAT;
    const selectedDramaStyle = dramaStyle(p.options.dramaStyle);
    const productLabel = freeCreation ? "图片" : "商品图";
    const audioLabel = freeCreation || dramaCommerce ? "参考音频" : "音频参考";
    const productSlot: MaterialSlot = { key: "viral-product", category: "product_image", label: productLabel, max: Math.max(0, p.limit - p.planningReferences.length), note: `最多 ${p.limit} 张`, tip: "product" };
    const modelSlot: MaterialSlot = { key: "viral-reference", category: "viral_reference_image", label: "模特图", max: Math.min(SCRIPT_MODEL_LIMIT, Math.max(0, p.limit - Math.max(1, p.productImages.length))), note: "人物形象参考", tip: "model" };
    const voiceSlot: MaterialSlot = { key: "voice", category: "voice_audio", label: audioLabel, media: "audio", max: p.maxAudios, note: `最多 ${p.maxAudios} 段`, tip: "voice" };
    const productImages = p.productImages;
    const availableAudioCount = Math.max(0, p.maxAudios - p.voices.length);
    const hasAudioCapacity = availableAudioCount > 0;
    const recognizeFee = state.publicConfig?.viralRecognizeCredits || 0;
    const reusableScript = Boolean(p.selected && p.fresh && !p.scriptModelIssue && p.selected.requestedSeconds === p.seconds);
    const directFee = reusableScript ? 0 : recognizeFee + (state.publicConfig?.viralScriptCredits || 0);
    const quote = useScriptCreditsQuote(state, p, reusableScript);
    const quotedSegments = quote.segments;
    const referenceItems = viralReferenceItems(p);

    const works = useMemo(
        () =>
            state.projects.flatMap((project) =>
                (project.outputs || []).filter((output) => output.resourceId && output.status === "succeeded").map((output) => ({ resourceId: output.resourceId, name: project.title || "商品视频", durationMs: output.durationMs })),
            ),
        [state.projects],
    );
    // 链接解析成功后，与视频复刻一样收起素材库。
    const videoKey = state.video?.resourceId || "";
    const lastVideo = useRef(videoKey);
    useEffect(() => {
        if (videoKey && videoKey !== lastVideo.current) setVideoLib(false);
        lastVideo.current = videoKey;
    }, [videoKey]);

    // 剧本创作也支持长参考视频：裁切上限取当前模型的参考视频能力，避免
    // 选到后台允许但模型仍会拒绝的片段；模型能力未加载时回退到后台上限。
    const videoReady = Boolean(state.video?.resourceId && !state.video.uploading);
    const modelReferenceSeconds = state.profile?.references.maxVideoDurationSeconds || 0;
    const referenceTrimLimit = modelReferenceSeconds > 0 ? Math.min(state.maxReferenceSeconds, modelReferenceSeconds) : state.maxReferenceSeconds;
    const referenceClipMs = state.clipMs || state.video?.durationMs || 0;
    const overReferenceLimit = Boolean(state.video && referenceClipMs > referenceTrimLimit * 1000 + 50);
    const overReferenceLimitKey = overReferenceLimit && videoReady ? `${state.video!.previewUrl}:${referenceTrimLimit}:${referenceClipMs}` : "";
    useEffect(() => {
        if (overReferenceLimitKey) setTrimOpen(true);
    }, [overReferenceLimitKey]);

    const addImages = async (files: File[], slot = productSlot) => {
        if (p.running || p.hydrating) return;
        const images = files.filter((file) => file.type.startsWith("image/"));
        if (!images.length) return;
        if (!p.limit) {
            message.warning(state.profile ? "当前模型不支持参考图片，请换一个视频模型" : "正在读取模型能力，请稍候");
            return;
        }
        await state.addImageFiles(slot, images);
    };
    const onPick = (files: File[]) => {
        if (p.running || p.hydrating) return;
        const images = files.filter((file) => file.type.startsWith("image/"));
        const video = files.find((file) => file.type.startsWith("video/"));
        const audios = files.filter((file) => file.type.startsWith("audio/"));
        if (images.length) void addImages(images);
        if (video) {
            void state.addVideoFile(video);
        }
        if (audios.length) {
            if (!p.maxAudios) message.warning(`当前模型不支持${audioLabel}`);
            else void state.addImageFiles(voiceSlot, audios);
        }
    };
    const onDrop = (event: DragEvent<HTMLDivElement>) => {
        event.preventDefault();
        setDragging(false);
        onPick(Array.from(event.dataTransfer.files || []));
    };
    const materialPaste = useMaterialPaste({
        targets: {
            product: {
                kind: "image",
                label: productLabel,
                room: Math.max(0, productSlot.max - productImages.length),
                blocked: p.limit ? undefined : "当前模型不支持参考图片",
                addFiles: (files) => addImages(files),
                addImageResources: (images) => state.addPickedImages(productSlot, images),
            },
            ...(freeCreation
                ? {}
                : {
                      model: {
                          kind: "image",
                          label: "模特图",
                          room: Math.max(0, modelSlot.max - p.planningReferences.length),
                          blocked: p.limit ? undefined : "当前模型不支持参考图片",
                          addFiles: (files: File[]) => addImages(files, modelSlot),
                          addImageResources: (images: Array<{ resourceId: string; name: string }>) => state.addPickedImages(modelSlot, images),
                      } as const,
                  }),
            video: { kind: "video", label: "参考视频", addFiles: (files) => state.addVideoFile(files[0]) },
            audio: {
                kind: "audio",
                label: audioLabel,
                room: availableAudioCount,
                blocked: p.maxAudios ? undefined : `当前模型不支持${audioLabel}`,
                addFiles: (files) => state.addImageFiles(voiceSlot, files),
            },
        },
        defaults: { image: "product", video: "video", audio: "audio" },
        identity: format.id,
        pageFallback: true,
        disabled: p.running || p.hydrating || videoLib || audioLib || modelLib || trimOpen || brainOpen || preview,
        warn: (text) => message.warning(text),
    });
    const insertMention = (label: string) => {
        promptActions.current?.insertTextAtSelection(`@${label} `);
    };
    const clearMaterials = () => {
        for (const image of state.images) state.removeImage(image.id);
        if (state.video) state.removeVideo();
    };
    const startRecognize = async () => {
        if (p.missing) {
            message.warning(p.missing);
            return;
        }
        setBrainView(1);
        setBrainOpen(true);
        await p.run("recognize", { mode: "studio", format: format.id === "free" ? "" : format.id, scene: format.scene, ...(guidedStudio ? { studioFlow: true, subtitles: false } : {}) });
    };
    const openBrain = () => {
        const hasScript = p.scriptRunning || (p.scripts.length > 0 && p.fresh && !p.recognizing && (!guidedStudio || (p.storyReady && !p.scriptModelIssue)));
        setBrainView(guidedStudio ? (p.storyRunning ? 2 : hasScript ? 4 : p.storyReady ? 3 : 1) : hasScript ? 2 : 1);
        setBrainOpen(true);
    };
    const generate = () => {
        if (!productImages.some((image) => image.resourceId)) {
            message.warning(freeCreation ? "先上传至少一张图片（商品、人物或场景）" : "先上传至少一张商品图");
            return;
        }
        if (reusableScript) {
            setPreview(true);
            return;
        }
        if (p.missing) {
            message.warning(p.missing);
            return;
        }
        if (quote.loading || quote.failed) {
            message.warning(quote.loading ? "正在读取当前模型报价" : "当前模型报价失败，请稍后重试");
            return;
        }
        if (!freeCreation || state.video) {
            void startRecognize();
        } else {
            void p.run("recognize", { mode: "direct", format: "", scene: format.scene });
        }
    };

    const hasMaterials = p.images.length > 0 || Boolean(state.video) || p.voices.length > 0;
    const brainReady = productImages.some((image) => image.resourceId) && !productImages.some((image) => !image.resourceId && !image.error);
    const brainSession = p.running || (p.analysis && p.fresh) || Boolean(p.error || p.project?.error);

    return (
        <>
            <div
                className="ss-composer"
                {...materialPaste}
                data-drama={dramaCommerce || undefined}
                data-drag={dragging || undefined}
                onDragOver={(event) => (event.preventDefault(), setDragging(true))}
                onDragLeave={() => setDragging(false)}
                onDrop={onDrop}
            >
                <div className="ss-materials">
                    {productImages.map((image, index) => (
                        <span key={image.id} className="ss-thumb" data-material-paste="product" data-error={image.error ? true : undefined} title={image.error || image.name}>
                            <ShopReferencePreview src={image.previewUrl || (image.resourceId ? resourceFileUrl(image.resourceId) : "")} name={image.name || productLabel} />
                            <em>
                                {productLabel}
                                {index + 1}
                            </em>
                            {!image.resourceId && !image.error ? (
                                <span className="ss-thumb-mask">
                                    <LoaderCircle className="size-4 animate-spin" />
                                </span>
                            ) : null}
                            <button type="button" aria-label={`移除${productLabel}`} onClick={() => state.removeImage(image.id)} disabled={p.running}>
                                <X className="size-3" />
                            </button>
                        </span>
                    ))}
                    {productImages.length < productSlot.max || !p.limit ? (
                        <button type="button" className="ss-slot is-add" data-material-paste="product" title={`可粘贴${productLabel}（Ctrl+V）`} onClick={() => imageInput.current?.click()} disabled={p.running}>
                            <ImagePlus className="size-4" />
                            <span>{productImages.length ? `添加${productLabel}` : productLabel}</span>
                        </button>
                    ) : null}
                    {p.planningReferences.map((image, index) => (
                        <span key={image.id} className="ss-thumb" data-material-paste={freeCreation ? "product" : "model"} data-error={image.error ? true : undefined} title={image.error || image.name}>
                            <ShopReferencePreview src={image.previewUrl || (image.resourceId ? resourceFileUrl(image.resourceId) : "")} name={image.name || (freeCreation ? "参考图" : "模特图")} />
                            <em>
                                {freeCreation ? "参考图" : "模特图"}
                                {index + 1}
                            </em>
                            {!image.resourceId && !image.error ? (
                                <span className="ss-thumb-mask">
                                    <LoaderCircle className="size-4 animate-spin" />
                                </span>
                            ) : null}
                            <button type="button" aria-label={freeCreation ? "移除参考图" : "移除模特图"} onClick={() => state.removeImage(image.id)} disabled={p.running}>
                                <X className="size-3" />
                            </button>
                        </span>
                    ))}
                    {!freeCreation && (p.planningReferences.length < modelSlot.max || !p.limit) ? (
                        <Tooltip title="模特图（选填），支持 Ctrl+V 粘贴">
                            <button type="button" className="ss-slot" data-material-paste="model" onClick={() => setModelLib(true)} disabled={p.running} aria-haspopup="dialog">
                                <UserRound className="size-4" />
                                <span>{p.planningReferences.length ? "添加模特图" : "模特图"}</span>
                            </button>
                        </Tooltip>
                    ) : null}
                    {state.video ? (
                        <span className="ss-thumb is-video" data-material-paste="video" title={state.video.name}>
                            <button type="button" className="ss-thumb-open" aria-label="查看或更换参考视频" aria-haspopup="dialog" onClick={() => setVideoLib(true)} disabled={p.running || state.video.uploading}>
                                <video
                                    src={state.video.previewUrl}
                                    muted
                                    playsInline
                                    preload="metadata"
                                    onLoadedMetadata={(event) => {
                                        const video = event.currentTarget;
                                        if (Number.isFinite(video.duration)) state.setVideoMeta({ durationMs: Math.round(video.duration * 1000), width: video.videoWidth, height: video.videoHeight });
                                    }}
                                />
                                <em>视频</em>
                                {state.video.uploading ? (
                                    <span className="ss-thumb-mask">
                                        <LoaderCircle className="size-4 animate-spin" />
                                    </span>
                                ) : null}
                            </button>
                            <button type="button" aria-label="移除视频" onClick={state.removeVideo} disabled={p.running}>
                                <X className="size-3" />
                            </button>
                        </span>
                    ) : (
                        <Tooltip title="参考视频（选填），支持 Ctrl+V 粘贴">
                            <button type="button" className="ss-slot" data-material-paste="video" onClick={() => setVideoLib(true)} disabled={p.running} aria-haspopup="dialog">
                                <Video className="size-4" />
                                <span>参考视频</span>
                            </button>
                        </Tooltip>
                    )}
                    {p.voices.map((voice) => (
                        <span key={voice.id} className="ss-thumb is-audio" data-material-paste="audio" title={voice.error || voice.name} data-error={voice.error ? true : undefined}>
                            <button type="button" className="ss-thumb-open" aria-label={`查看${audioLabel}：${voice.name}`} aria-haspopup="dialog" onClick={() => setAudioLib(true)} disabled={p.running}>
                                <Mic className="size-4" />
                                <em className="truncate">{voice.name}</em>
                            </button>
                            <button type="button" aria-label="移除音频" onClick={() => state.removeImage(voice.id)} disabled={p.running}>
                                <X className="size-3" />
                            </button>
                        </span>
                    ))}
                    {hasAudioCapacity || p.voices.length > 0 ? (
                        <Tooltip title={`${audioLabel}（选填），支持 Ctrl+V 粘贴`}>
                            <button type="button" className="ss-slot" data-material-paste="audio" onClick={() => setAudioLib(true)} disabled={p.running} aria-haspopup="dialog">
                                <Mic className="size-4" />
                                <span>{audioLabel}</span>
                            </button>
                        </Tooltip>
                    ) : null}
                    <input ref={imageInput} hidden type="file" multiple accept="image/*" aria-label={`上传${productLabel}`} onChange={(event) => (void addImages(Array.from(event.target.files || [])), (event.target.value = ""))} />
                </div>
                {state.video ? (
                    <div className="ss-video-tools">
                        <button type="button" onClick={() => setTrimOpen(true)} disabled={p.running || state.video.uploading || !state.video.resourceId}>
                            <Scissors className="size-3.5" aria-hidden="true" />
                            裁剪视频
                        </button>
                        <span>{state.trim ? `已裁剪 · ${Math.round((state.clipMs || 0) / 1000)} 秒` : `当前模型支持 4–${referenceTrimLimit} 秒，可保留完整视频`}</span>
                    </div>
                ) : null}
                <AnimatePresence initial={false}>
                    {dramaCommerce && productImages.length > 0 ? (
                        <motion.div
                            className="ss-drama-product"
                            key="product-name"
                            initial={reduced ? false : { opacity: 0, height: 0 }}
                            animate={{ opacity: 1, height: "auto" }}
                            exit={reduced ? { opacity: 0 } : { opacity: 0, height: 0 }}
                            transition={{ duration: reduced ? 0 : 0.2 }}
                        >
                            <div className="ss-drama-product-field">
                                <label htmlFor={productNameID}>
                                    商品名称 <span>选填</span>
                                </label>
                                <Input id={productNameID} aria-label="商品名称" variant="filled" value={state.productName} maxLength={60} placeholder="例如：随行保温杯" disabled={p.running} onChange={(event) => state.setProductName(event.target.value)} />
                            </div>
                        </motion.div>
                    ) : null}
                </AnimatePresence>
                {guidedStudio ? (
                    <StudioSelectedTemplate
                        catalog={studioCatalog}
                        templateId={p.options.studioChoices?.template}
                        disabled={p.running}
                        onRemove={() => {
                            const previous = p.options.studioChoices;
                            const nextChoices = { ...previous, template: undefined };
                            const supplement = applyStudioChoicePrompt(p.options.supplement, previous, nextChoices, studioCatalog, "template");
                            p.patch({ studioChoices: nextChoices, supplement });
                            requestAnimationFrame(() => textarea.current?.focus({ preventScroll: true }));
                        }}
                    />
                ) : null}
                <ReferencePromptTextarea
                    ref={textarea}
                    actionsRef={promptActions}
                    materials={[...media.images, ...media.voices]}
                    className="ss-textarea"
                    value={p.options.supplement}
                    maxLength={2000}
                    rows={3}
                    placeholder={format.placeholder}
                    onChange={(supplement) => p.patch({ supplement })}
                    disabled={p.running}
                />
                <div className="ss-inline-tools">
                    <ScriptPop
                        trigger={(open, toggle) => (
                            <button type="button" className="ss-at" data-open={open || undefined} onClick={toggle} aria-label="引用素材">
                                <AtSign className="size-3.5" />
                                引用素材
                            </button>
                        )}
                    >
                        {(close) => (
                            <div className="ss-mention">
                                {[...media.images, ...media.voices].length ? (
                                    [...media.images, ...media.voices].map((item) => (
                                        <button key={item.resourceId} type="button" onClick={() => (insertMention(item.label), close())}>
                                            {item.kind === "image" ? <img src={resourceFileUrl(item.resourceId)} alt="" /> : <Mic className="size-4" />}
                                            <span>@{item.label}</span>
                                        </button>
                                    ))
                                ) : (
                                    <p className="ss-pop-empty">先上传图片或音频，再在这里引用</p>
                                )}
                            </div>
                        )}
                    </ScriptPop>
                    <BrainButton
                        ready={brainReady}
                        session={Boolean(brainSession)}
                        label={<BrainButtonLabel p={p} />}
                        fee={recognizeFee}
                        research={
                            guidedStudio && state.publicConfig?.viralWebSearchReady ? (
                                <label className="flex items-center justify-between gap-3 py-2 text-xs">
                                    识别时联网研究近期趋势
                                    <Switch size="small" checked={!!p.options.webSearch} onChange={(webSearch) => p.patch({ webSearch })} />
                                </label>
                            ) : null
                        }
                        modelLabel={modelDisplayName(state.config, state.selectedModel)}
                        images={productImages.filter((image) => image.resourceId).map((image) => image.previewUrl || resourceFileUrl(image.resourceId))}
                        running={p.running}
                        onOpen={openBrain}
                        onStart={() => void startRecognize()}
                    />
                </div>
                {dramaCommerce ? (
                    <div className="ss-bar ss-drama-video-parameters" aria-label="视频参数">
                        <ScriptModelButton state={state} p={p} />
                        <div className="ss-drama-video-controls">
                            <ScriptSpecButton state={state} p={p} />
                            <div className="ss-drama-style-field" title={selectedDramaStyle ? `剧情风格 · ${selectedDramaStyle.label}：${selectedDramaStyle.description}` : "选择剧情风格"}>
                                <Select
                                    className="ss-drama-style-select"
                                    ariaLabel="剧情风格"
                                    appearance="pill"
                                    placeholder="剧情风格"
                                    value={p.options.dramaStyle || "custom"}
                                    disabled={p.running}
                                    virtual={false}
                                    listHeight={360}
                                    popupMatchSelectWidth={320}
                                    placement="topRight"
                                    classNames={{ popup: { root: "ss-drama-style-popup ms-scope" } }}
                                    options={[
                                        { value: "reference", label: "从参考识别", description: "分析参考片的题材、年代与画风" },
                                        { value: "custom", label: "自定题材", description: "在创作要求中写明题材，例如抗战或科幻" },
                                        ...DRAMA_STYLES.map((style) => ({ value: style.id, label: style.label, description: style.description })),
                                    ]}
                                    optionRender={(option) => (
                                        <div className="ss-drama-style-option">
                                            <strong>{option.data.label}</strong>
                                            <small>{option.data.description}</small>
                                        </div>
                                    )}
                                    onChange={(dramaStyle: string) => p.patch({ dramaStyle })}
                                />
                            </div>
                        </div>
                    </div>
                ) : null}
                <div className="ss-bar">
                    {!dramaCommerce ? (
                        <>
                            <ScriptModelButton state={state} p={p} />
                            <ScriptSpecButton state={state} p={p} />
                        </>
                    ) : null}
                    {guidedStudio && (
                        <StudioChoiceControls
                            catalog={studioCatalog}
                            choices={p.options.studioChoices || {}}
                            disabled={p.running}
                            onChange={(studioChoices, changed) => {
                                if (changed === "creative" || changed === "skill") {
                                    const supplement = applyStudioChoicePrompt(p.options.supplement, p.options.studioChoices, studioChoices, studioCatalog, changed);
                                    p.patch({ studioChoices, supplement });
                                    requestAnimationFrame(() => textarea.current?.focus({ preventScroll: true }));
                                } else {
                                    p.patch({ studioChoices });
                                }
                            }}
                        />
                    )}
                    <span className="ss-bar-gap" />
                    {hasMaterials ? (
                        <button type="button" className="ss-clear" onClick={clearMaterials} disabled={p.running}>
                            <X className="size-3.5" /> 清空素材
                        </button>
                    ) : null}
                    {!guidedStudio && quote.enabled ? (
                        <Tooltip
                            title={`视频按所选模型计费，调用 ${quotedSegments.length} 次、共生成 ${quotedSegments.reduce((sum, segment) => sum + segment.seconds, 0)} 秒。${directFee ? `另含素材识别与脚本费用 ${creditsLabel(directFee)} 积分。` : "复用当前脚本，无需再次支付识别与脚本费用。"}`}
                        >
                            <span className="ss-quote" aria-live="polite">
                                <CreditStar className="size-3.5" aria-hidden />
                                {quote.loading ? "计算中…" : quote.failed ? "报价失败" : quote.credits !== null ? `${creditsLabel(quote.credits + directFee)} 积分` : "待报价"}
                            </span>
                        </Tooltip>
                    ) : null}
                    {!guidedStudio && (
                        <motion.button type="button" className="ss-generate" onClick={generate} disabled={p.running} whileTap={reduced ? undefined : { scale: 0.94 }}>
                            {p.running ? <LoaderCircle className="size-4 animate-spin" /> : null}
                            生成 <ArrowUp className="size-4" />
                        </motion.button>
                    )}
                </div>
            </div>
            {modelLib && !freeCreation ? (
                <ScriptModelLibrary
                    open={modelLib}
                    max={Math.max(0, modelSlot.max - p.planningReferences.length)}
                    current={p.planningReferences.filter((item) => item.resourceId).map((item) => ({ resourceId: item.resourceId, name: item.name }))}
                    disabled={p.running}
                    onClose={() => setModelLib(false)}
                    onPick={(items) =>
                        state.addPickedImages(
                            modelSlot,
                            items.filter((item) => !p.planningReferences.some((image) => image.resourceId === item.resourceId)),
                        )
                    }
                />
            ) : null}
            <ShopMediaLibrary
                kind="video"
                open={videoLib}
                onRemove={(item) => {
                    if (state.video?.resourceId === item.resourceId) state.removeVideo();
                }}
                current={state.video?.resourceId ? [{ resourceId: state.video.resourceId, name: state.video.name }] : []}
                onClose={() => setVideoLib(false)}
                onPick={(items) => items[0] && state.pickVideo(items[0])}
                onUpload={async (files) => {
                    if (files[0]) await state.addVideoFile(files[0]);
                }}
                works={works}
                link={{
                    text: state.linkText,
                    setText: state.setLinkText,
                    busy: state.linkBusy,
                    error: state.linkError?.message || undefined,
                    progress: state.linkProgress ? linkProgressText(state.linkProgress) : undefined,
                    parse: () => state.parseLink(),
                    paste: () => state.pasteLink(),
                }}
            />
            {state.video ? (
                <TrimVideoModal
                    open={trimOpen}
                    src={state.video.previewUrl}
                    value={state.trim && state.clipMs <= referenceTrimLimit * 1000 + 50 ? state.trim : null}
                    maxSeconds={referenceTrimLimit}
                    onMeta={state.setVideoMeta}
                    onCancel={() => setTrimOpen(false)}
                    resourceId={state.video.resourceId}
                    onClipped={(result) => {
                        state.pickVideo(referencePick(result));
                        setTrimOpen(false);
                    }}
                />
            ) : null}
            <ShopMediaLibrary
                kind="audio"
                label={audioLabel}
                open={audioLib}
                max={availableAudioCount}
                current={p.voices.filter((item) => item.resourceId && !item.error).map((item) => ({ resourceId: item.resourceId, name: item.name }))}
                onRemove={(item) => {
                    const voice = p.voices.find((voice) => voice.resourceId === item.resourceId);
                    if (voice) state.removeImage(voice.id);
                }}
                onClose={() => setAudioLib(false)}
                onPick={(items) => state.addPickedImages(voiceSlot, items)}
                onUpload={async (files) => {
                    await state.addImageFiles(voiceSlot, files);
                }}
                recordSeconds={Math.min(15, state.maxVoiceSeconds || 15)}
            />
            <ScriptBrainModal
                open={brainOpen}
                onClose={() => {
                    setBrainOpen(false);
                }}
                state={state}
                p={p}
                format={format}
                view={brainView}
                setView={setBrainView}
                onGenerate={() => setPreview(true)}
                studioCatalog={studioCatalog}
            />
            <ViralPreviewModal
                state={state}
                p={p}
                open={preview}
                onClose={() => setPreview(false)}
                onSubmitted={() => {
                    setPreview(false);
                    setBrainOpen(false);
                }}
                referenceItems={referenceItems}
                onModelChange={p.requestModelChange}
            />
        </>
    );
}

/** 灵犀中枢入口：悬停说明，点击先弹出「用这些素材开始识别？」确认卡；已有进行中的策划时直接回到弹窗。 */
function BrainButton({
    research,
    ready,
    session,
    label,
    fee,
    modelLabel,
    images,
    running,
    onOpen,
    onStart,
}: {
    ready: boolean;
    session: boolean;
    research: ReactNode;
    label: ReactNode;
    fee: number;
    modelLabel: string;
    images: string[];
    running: boolean;
    onOpen: () => void;
    onStart: () => void;
}) {
    const [confirm, setConfirm] = useState(false);
    const trigger = useRef<HTMLButtonElement>(null);
    const titleId = useId();
    const canConfirm = ready && !running && !session;
    const open = canConfirm && confirm;
    const closeAndFocus = () => {
        setConfirm(false);
        trigger.current?.focus({ preventScroll: true });
    };
    useEffect(() => {
        if (!canConfirm) setConfirm(false);
    }, [canConfirm]);
    useEffect(() => {
        if (!open) return;
        const onEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape" || event.defaultPrevented) return;
            event.preventDefault();
            event.stopPropagation();
            setConfirm(false);
            trigger.current?.focus({ preventScroll: true });
        };
        document.addEventListener("keydown", onEscape);
        return () => document.removeEventListener("keydown", onEscape);
    }, [open]);
    return (
        <Tooltip title={open ? undefined : session ? "回到策划弹窗，识别结果和脚本都在" : ready ? "识别商品，帮你策划爆款脚本" : "先上传图片，再让灵犀中枢识别商品、策划脚本"}>
            <Popover
                open={open}
                onOpenChange={setConfirm}
                trigger={canConfirm ? "click" : []}
                placement="top"
                arrow={false}
                destroyOnHidden
                getPopupContainer={() => document.body}
                align={{ overflow: { adjustX: true, adjustY: true, shiftX: true, shiftY: true } }}
                styles={{ root: { padding: 12, pointerEvents: "none" }, container: { padding: 0, background: "transparent", boxShadow: "none", pointerEvents: "auto" } }}
                content={
                    <div className="ss-brain-confirm ms-scope" role="dialog" aria-labelledby={titleId}>
                        <strong id={titleId}>以 {modelLabel} 开始分析？</strong>
                        <p>灵犀将依据所选模型的生成能力规划分镜。同系列模型可以随时切换并重新报价；更换模型类型后需要重新分析。</p>
                        {research}
                        <div className="ss-brain-confirm-images">
                            {images.slice(0, 6).map((src, index) => (
                                <img key={`${index}-${src}`} src={src} alt="" />
                            ))}
                        </div>
                        <footer>
                            <button type="button" className="ss-ghost" onClick={closeAndFocus} autoFocus>
                                取消
                            </button>
                            <button
                                type="button"
                                className="ss-primary"
                                onClick={() => {
                                    if (!open) return;
                                    setConfirm(false);
                                    onStart();
                                }}
                            >
                                {fee ? (
                                    <span className="ss-credits">
                                        <CreditStar className="size-3.5" aria-hidden />
                                        {creditsLabel(fee)}
                                    </span>
                                ) : null}
                                识别 <ArrowUp className="size-4" />
                            </button>
                        </footer>
                    </div>
                }
            >
                <button
                    ref={trigger}
                    type="button"
                    className="ss-brain-btn"
                    data-session={session || undefined}
                    data-ready={ready || undefined}
                    aria-haspopup="dialog"
                    aria-expanded={open}
                    onClick={() => {
                        if (!canConfirm) onOpen();
                    }}
                >
                    <span className="ss-brain-spark" aria-hidden />
                    {label}
                </button>
            </Popover>
        </Tooltip>
    );
}
