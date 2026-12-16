import { ProductIdentification } from "@/pages/ecommerce/video/product-identification";
import { canDeliverVideo } from "@/pages/ecommerce/video/replication-verdict";
import { App, AutoComplete, Input, Popover } from "antd";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import {
    ArrowUp,
    Box,
    FileText,
    ScanFace,
    Shirt,
    Ban,
    Check,
    ChevronDown,
    CircleHelp,
    Image as ImageIcon,
    LoaderCircle,
    Mic,
    Music2,
    Package,
    Pause,
    Play,
    Plus,
    Scissors,
    Sparkles,
    SquareDashedMousePointer,
    Type,
    User,
    Video,
    Volume2,
    VolumeX,
    X,
} from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { ModelPicker } from "@/components/model-picker";
import { RollingCreditAmount } from "@/components/rolling-credit-text";
import { CreditStar } from "@/components/ui/credit-star";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";
import { getActiveUserScope } from "@/lib/user-scope";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import { WorkbenchAssetPicker } from "@/pages/workbench/workbench-asset-picker";
import { ReferenceLinkDialog, referencePick } from "@/pages/ecommerce/video/reference-link-dialog";
import type { EcommerceVideoState } from "@/pages/ecommerce/video/use-ecommerce-video";
import { RegionSelectModal, TrimVideoModal } from "@/pages/ecommerce/video/video-editors";
import { subjectExamples, VOICE_SLOT, type AudioChoice, type MaterialSlot } from "@/pages/ecommerce/video/video-kinds";
import { TryOnReferenceLibrary } from "@/pages/ecommerce/tryon/reference-library";
import { referenceView, type ReferenceSelection } from "@/pages/ecommerce/tryon/reference-catalog";

import { VIDEO_GUIDES, uploadGuide } from "./shop-video-guide";
import { ShopMediaLibrary } from "./shop-media-library";
import { ShopReferencePreview } from "./shop-reference-preview";
import { ScriptModelLibrary } from "./script/script-model-library";
import { ShopMaterialLibraryButton } from "./shop-material-library-button";
import { useMaterialPaste, type PasteTarget } from "./use-material-paste";
import { ShopPromptPopup } from "./shop-creation-dock";
type ShopCanvasReferenceInput = {
    nodeId?: string;
    resourceId?: string;
    kind: "image" | "video" | "audio" | "text";
    name?: string;
    materialCategory?: string;
};

import "./shop-video-library.css";

const PRODUCT_TYPES = ["上衣", "裤子", "裙子", "连衣裙", "外套", "鞋子", "帽子", "包", "项链", "耳环", "眼镜", "手表", "口红", "护肤品", "饮料", "零食", "手机", "小家电"];

const AUDIO_MODES: Array<{ value: AudioChoice; label: string; hint: string; icon: ReactNode }> = [
    { value: "keep", label: "保留原声", hint: "保留参考视频的原声音轨", icon: <Volume2 className="size-3.5" /> },
    { value: "replace", label: "替换音色", hint: "选择一段单人录音，按原片台词配音", icon: <Sparkles className="size-3.5" /> },
    { value: "mute", label: "静音", hint: "成片不带声音", icon: <VolumeX className="size-3.5" /> },
];
const CANVAS_HINT_CLASSES = { root: "sp-canvas-field-tip ms-scope", container: "sp-canvas-field-tip-inner" };

type VideoMaterialMention = {
    token: string;
    resourceId: string;
    category: "reference_video" | MaterialSlot["category"];
    kind: "video" | "image" | "audio";
    thumb?: string;
    slot?: MaterialSlot;
    source?: CanvasResourceReference;
};
type VideoComposerMention = VideoMaterialMention | { kind: "text"; token: string; source: CanvasResourceReference };

function isProductSupplement(slot: MaterialSlot) {
    return slot.category === "product_detail_image" || slot.category === "packaging_image";
}

function slotIcon(slot: MaterialSlot) {
    if (slot.category === "packaging_image") return <Package className="size-5" strokeWidth={1.6} />;
    if (slot.category === "product_detail_image") return <FileText className="size-5" strokeWidth={1.6} />;
    if (slot.category === "product_image") return <Box className="size-5" strokeWidth={1.6} />;
    if (slot.category === "face_image") return <ScanFace className="size-5" strokeWidth={1.6} />;
    if (slot.category === "apparel_image") return <Shirt className="size-5" strokeWidth={1.6} />;
    if (slot.category === "background_image") return <ImageIcon className="size-5" strokeWidth={1.6} />;
    return <User className="size-5" strokeWidth={1.6} />;
}

function clock(ms?: number) {
    if (!ms) return "";
    const seconds = Math.round(ms / 1000);
    return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

function VideoSpecs({ state, ratioChoice }: { state: EcommerceVideoState; ratioChoice: boolean }) {
    const [open, setOpen] = useState(false);
    const popoverRef = usePopoverAnchorAlign(open);
    const trigger = useRef<HTMLButtonElement>(null);
    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: globalThis.KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            setOpen(false);
            trigger.current?.focus({ preventScroll: true });
        };
        document.addEventListener("keydown", onKeyDown);
        return () => document.removeEventListener("keydown", onKeyDown);
    }, [open]);
    if (!state.selectedModel) return null;
    const choose = (label: string, values: string[], current: string, onChange: (value: string) => void) => (
        <div className="svc-video-spec-field" role="group" aria-label={label}>
            <small>{label}</small>
            <div className="svc-seg is-wrap">
                {values.map((value) => (
                    <button key={value} type="button" aria-pressed={value === current} data-active={value === current || undefined} onClick={() => onChange(value)}>
                        {value === current ? <i /> : null}
                        <span>{value.toUpperCase()}</span>
                    </button>
                ))}
            </div>
        </div>
    );
    return (
        <Popover
            ref={popoverRef}
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topLeft"
            align={{ overflow: { adjustY: true, shiftX: true } }}
            arrow={false}
            classNames={{ root: "ms-scope svc-video-spec-popover", container: "svc-video-spec-surface" }}
            content={
                <div className="svc-video-spec-content" data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()}>
                    {state.resolutions.length > 0 && choose("清晰度", state.resolutions, state.resolution, state.setResolution)}
                    {ratioChoice && state.ratios.length ? choose("画面比例", state.ratios, state.ratio, state.setRatio) : <p className="svc-note">画面比例跟随参考视频{state.ratio ? `（${state.ratio}）` : ""}</p>}
                    <p className="svc-note">{state.editMode ? `每段最多生成 ${state.referenceSegmentSeconds} 秒，按原片顺序生成。动作和口型可能有差异。` : "请更换支持参考视频的模型。"}</p>
                </div>
            }
        >
            <button ref={trigger} type="button" className="svc-video-spec" aria-label="视频规格" aria-expanded={open} onPointerDown={(event) => event.stopPropagation()}>
                <span>{[state.ratio, state.resolution.toUpperCase()].filter(Boolean).join(" · ") || "视频规格"}</span>
                <ChevronDown size={14} />
            </button>
        </Popover>
    );
}

/** 原片中的商品：下拉常见品类，也可以自己输入。 */
function ProductType({ value, onChange, canvas }: { value: string; onChange: (value: string) => void; canvas: boolean }) {
    const [open, setOpen] = useState(false);
    const input = useRef<HTMLInputElement>(null);
    const options = useMemo(() => [...new Set([...PRODUCT_TYPES, ...subjectExamples()])], []);
    const shown = options.filter((item) => !value || item.includes(value));
    const inputId = useId();
    if (canvas) {
        return (
            <div className="svc-product sp-canvas-product">
                <div className="sp-canvas-field-label">
                    <label htmlFor={inputId}>原片中的商品</label>
                    <small>可修改</small>
                    <Tooltip title="可修改原视频里要换掉的商品，例如「黑色短靴」。画面里有多件商品时，具体名称能帮助模型定位。" trigger={["hover", "focus", "click"]} classNames={CANVAS_HINT_CLASSES}>
                        <button type="button" className="sp-canvas-field-help" aria-label="商品类型填写说明">
                            <CircleHelp size={14} aria-hidden />
                        </button>
                    </Tooltip>
                </div>
                <AutoComplete id={inputId} className="sp-canvas-product-select" options={shown.map((item) => ({ value: item }))} value={value} onChange={(text) => onChange(Array.from(text).slice(0, 10).join(""))} variant="filled">
                    <Input maxLength={10} placeholder="如左侧的白色瓶子" />
                </AutoComplete>
            </div>
        );
    }
    return (
        <div className="svc-product">
            <label htmlFor={inputId}>原片中的商品</label>
            <div className="svc-product-field">
                <input
                    ref={input}
                    value={value}
                    maxLength={10}
                    id={inputId}
                    placeholder="如左侧的白色瓶子"
                    onFocus={() => setOpen(true)}
                    onBlur={() => window.setTimeout(() => setOpen(false), 150)}
                    onChange={(event) => onChange(Array.from(event.target.value).slice(0, 10).join(""))}
                />
                <ChevronDown className="size-3.5" />
                <AnimatePresence>
                    {open && shown.length ? (
                        <ShopPromptPopup anchor={input}>
                            <motion.div className="svc-product-menu" initial={{ opacity: 0, y: -4, scale: 0.98 }} animate={{ opacity: 1, y: 0, scale: 1 }} exit={{ opacity: 0, y: -4 }} transition={{ duration: 0.14 }}>
                                {shown.map((item) => (
                                    <button
                                        key={item}
                                        type="button"
                                        data-active={item === value || undefined}
                                        onMouseDown={(event) => {
                                            event.preventDefault();
                                            onChange(item);
                                            setOpen(false);
                                        }}
                                    >
                                        {item}
                                        {item === value ? <Check className="size-3" /> : null}
                                    </button>
                                ))}
                            </motion.div>
                        </ShopPromptPopup>
                    ) : null}
                </AnimatePresence>
            </div>
            <small>可修改商品或位置</small>
        </div>
    );
}

/**
 * 视频复刻输入区：上面是素材卡（参考视频、各类替换素材、参考音频），中间补充说明（可 @ 引用素材），
 * 底部模型 / 声音 / 报价 / 生成。所有能力都是商品视频复刻原有的接口，只换了界面。
 */
export function ShopVideoComposer({
    state,
    canvas = false,
    guided = false,
    canvasReferences,
    onReferenceMention,
    toolbarStart,
    showMaterialLibraryShortcuts = true,
}: {
    state: EcommerceVideoState;
    canvas?: boolean;
    guided?: boolean;
    canvasReferences?: CanvasResourceReference[];
    onReferenceMention?: (reference: ShopCanvasReferenceInput) => void;
    toolbarStart?: ReactNode;
    showMaterialLibraryShortcuts?: boolean;
}) {
    const { message } = App.useApp();
    const reduced = useReducedMotion();
    const notesId = useId();
    const kindConfig = state.kindConfig;
    const [parseOpen, setParseOpen] = useState(false);
    const [videoLib, setVideoLib] = useState(false);
    const [audioLib, setAudioLib] = useState(false);
    const [assetSlot, setAssetSlot] = useState<MaterialSlot | null>(null);
    const [modelSlot, setModelSlot] = useState<MaterialSlot | null>(null);
    const [garmentSlot, setGarmentSlot] = useState<MaterialSlot | null>(null);
    const [trimOpen, setTrimOpen] = useState(false);
    const [regionOpen, setRegionOpen] = useState(false);
    const [mention, setMention] = useState<{ at: number; active: number } | null>(null);
    const [playing, setPlaying] = useState(false);
    const player = useRef<HTMLAudioElement | null>(null);
    const textarea = useRef<HTMLTextAreaElement>(null);
    const fileInput = useRef<HTMLInputElement>(null);
    const fileSlot = useRef<MaterialSlot | null>(null);
    const dance = state.feature === "dance";
    const mode = dance ? "dance" : kindConfig.id;
    // 组合模式先展示三个独立选项，提交与素材引用仍沿用原有顺序。
    const slots = guided && mode === "combination" ? [...kindConfig.slots].sort((a, b) => Number(isProductSupplement(a)) - Number(isProductSupplement(b))) : kindConfig.slots;
    const scope = getActiveUserScope();
    const materialSession = useRef({ active: true, kind: kindConfig.id, scope });
    materialSession.current.kind = kindConfig.id;
    materialSession.current.scope = scope;
    useEffect(() => {
        materialSession.current.active = true;
        return () => {
            materialSession.current.active = false;
        };
    }, []);
    useEffect(() => {
        setModelSlot(null);
        setGarmentSlot(null);
        setAssetSlot(null);
    }, [kindConfig.id, dance, scope]);
    const rhythm = kindConfig.audio === "rhythm";
    const voiceVisible = rhythm || (kindConfig.audio === "modes" && state.audio === "replace");
    const voices = state.slotImages(VOICE_SLOT.key).filter((image) => image.category === VOICE_SLOT.category);
    const videoReady = Boolean(state.video?.resourceId);
    const notesCount = Array.from(state.notes).length;
    const newNameId = useId();
    const productVisible = state.sourceIdentification.visible || state.productIdentification.visible;

    const overLimit = Boolean(state.video && Math.floor(state.video.durationMs / 1000) > state.maxReferenceSeconds && !state.trim);
    // 链接解析出参考视频后关闭素材库。
    const videoKey = state.video?.resourceId || "";
    const lastVideo = useRef(videoKey);
    useEffect(() => {
        if (videoKey && videoKey !== lastVideo.current) setVideoLib(false);
        lastVideo.current = videoKey;
    }, [videoKey]);
    useEffect(() => () => player.current?.pause(), []);

    const works = useMemo(
        () => state.projects.flatMap((project) => (project.outputs || []).filter((output) => canDeliverVideo(project, output)).map((output) => ({ resourceId: output.resourceId, name: project.title || "商品视频", durationMs: output.durationMs }))),
        [state.projects],
    );

    // @ 引用：参考视频、每张素材图、参考音频。
    const mentionables = useMemo(() => {
        const list: VideoComposerMention[] = [];
        if (state.video?.resourceId) list.push({ token: "参考视频", resourceId: state.video.resourceId, category: "reference_video", kind: "video" });
        for (const slot of kindConfig.slots) {
            state
                .slotImages(slot.key)
                .filter((image) => image.category === slot.category && image.resourceId)
                .forEach((image, index) => list.push({ token: `${slot.label}${index + 1}`, resourceId: image.resourceId, category: image.category, thumb: image.previewUrl, kind: "image" }));
        }
        voices.filter((voice) => voice.resourceId).forEach((voice, index) => list.push({ token: `参考音频${index + 1}`, resourceId: voice.resourceId, category: "voice_audio", kind: "audio" }));
        const materialIds = new Set(list.flatMap((item) => (item.kind === "text" ? [] : [item.resourceId])));
        for (const source of canvasReferences || []) {
            const token = source.title || source.label;
            if (source.kind === "text" && source.text?.trim()) {
                list.push({ kind: "text", token, source });
                continue;
            }
            const resourceId = resourceIdFromStorageKey(source.storageKey);
            if (!resourceId || materialIds.has(resourceId)) continue;
            if (source.kind === "video" && !state.video) {
                list.push({ kind: "video", token, resourceId, category: "reference_video", thumb: source.previewUrl, source });
            } else if (source.kind === "audio" && state.voiceSupported && state.canGenerateAudio && voices.length < state.maxVoiceAudios) {
                list.push({ kind: "audio", token, resourceId, category: VOICE_SLOT.category, slot: VOICE_SLOT, source });
            } else if (source.kind === "image") {
                const canUse = (slot: MaterialSlot) => {
                    const count = state.slotImages(slot.key).filter((image) => image.category === slot.category).length;
                    return slot.media !== "audio" && count < slot.max && (!slot.requires || state.slotImages(slot.requires).some((image) => image.resourceId && !image.error));
                };
                const materialCategory = source.materialCategory;
                const slot = (materialCategory ? kindConfig.slots.find((entry) => entry.category === materialCategory && canUse(entry)) : undefined) ?? kindConfig.slots.find(canUse);
                if (slot) list.push({ kind: "image", token, resourceId, category: slot.category, slot, thumb: source.previewUrl, source });
            }
        }
        return list;
    }, [canvasReferences, kindConfig.slots, state, voices]);
    const insertMention = (item: VideoComposerMention | undefined) => {
        const area = textarea.current;
        if (!area || !mention || !item) return;
        const before = state.notes.slice(0, mention.at);
        const after = state.notes.slice(area.selectionStart);
        let text: string;
        if (item.kind === "text") {
            text = `${item.source.text?.trim() || ""} `;
        } else {
            if (item.source && item.kind === "video") state.pickVideo({ resourceId: item.resourceId, name: item.token, durationMs: item.source.durationMs, canvasNodeId: item.source.nodeId });
            if (item.slot) {
                state.addPickedImages(item.slot, [{ resourceId: item.resourceId, name: item.token, durationMs: item.source?.durationMs, canvasNodeId: item.source?.nodeId }]);
                if (item.kind === "audio" && kindConfig.audio === "modes") state.setAudio("replace");
            }
            text = `@${state.bindMention(item.token, item.resourceId, item.category)} `;
        }
        state.setNotes(before + text + after);
        if (item.kind === "text") onReferenceMention?.({ nodeId: item.source.nodeId, kind: "text", name: item.source.title });
        setMention(null);
        requestAnimationFrame(() => {
            area.focus();
            const caret = before.length + text.length;
            area.setSelectionRange(caret, caret);
        });
    };
    const onNotes = (value: string, caret: number) => {
        state.setNotes(value);
        const at = value.lastIndexOf("@", caret - 1);
        if (at >= 0 && at === caret - 1 && mentionables.length) setMention({ at, active: 0 });
        else if (mention && (caret <= mention.at || /\s/.test(value.slice(mention.at, caret)))) setMention(null);
    };
    const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
        if (!mention || !mentionables.length) return;
        if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            setMention({ ...mention, active: (mention.active + (event.key === "ArrowDown" ? 1 : -1) + mentionables.length) % mentionables.length });
        } else if (event.key === "Enter" || event.key === "Tab") {
            event.preventDefault();
            insertMention(mentionables[mention.active]);
        } else if (event.key === "Escape") {
            event.preventDefault();
            setMention(null);
        }
    };

    const pickFiles = (slot: MaterialSlot) => {
        fileSlot.current = slot;
        fileInput.current?.click();
    };
    const openMaterialLibrary = (slot: MaterialSlot) => {
        if (slot.category === "model_image") setModelSlot(slot);
        else if (slot.category === "apparel_image" && slot.key === "front") setGarmentSlot(slot);
        else setAssetSlot(slot);
    };
    const addGarmentReferences = async (slot: MaterialSlot, selections: ReferenceSelection[]) => {
        const session = { ...materialSession.current };
        const assertSession = () => {
            if (!materialSession.current.active || materialSession.current.kind !== session.kind || getActiveUserScope() !== session.scope) throw new Error("当前节点或账号已切换，请重新打开服装素材库");
        };
        assertSession();
        const room = slot.max - state.slotImages(slot.key).filter((image) => image.category === slot.category).length;
        if (!selections.length || selections.length > room || selections.some(({ entry }) => entry.kind !== "garment")) throw new Error("素材类型或数量不符合服装位要求，请重新选择");
        const files: File[] = [];
        for (const { entry, angle } of selections) {
            const response = await fetch(referenceView(entry, angle).image);
            if (!response.ok) throw new Error("服装图片读取失败，请稍后重试");
            const blob = await response.blob();
            if (!blob.size || !blob.type.startsWith("image/")) throw new Error("服装图片不可用，请选择其他素材");
            files.push(new File([blob], `${entry.title}.webp`, { type: blob.type }));
        }
        assertSession();
        const uploaded = await state.addImageFiles(slot, files);
        if (uploaded !== files.length) throw new Error("部分服装图片上传失败，请关闭素材库检查上传位后重试");
    };
    const playVoice = () => {
        const voice = voices.find((item) => item.resourceId);
        if (!voice) return;
        if (playing) {
            player.current?.pause();
            setPlaying(false);
            return;
        }
        const audio = new Audio(resourceFileUrl(voice.resourceId));
        audio.onended = () => setPlaying(false);
        void audio.play();
        player.current = audio;
        setPlaying(true);
    };
    const chooseAudio = (value: AudioChoice) => {
        state.setAudio(value);
        if (value === "replace" && !voices.length) setAudioLib(true);
    };

    const pasteTargets: Record<string, PasteTarget> = {
        video: { kind: "video", label: "参考视频", addFiles: (files) => state.addVideoFile(files[0]) },
    };
    for (const slot of kindConfig.slots) {
        const images = state.slotImages(slot.key).filter((image) => image.category === slot.category);
        const missingRequired = slot.requires && !state.slotImages(slot.requires).some((image) => image.resourceId);
        pasteTargets[slot.key] = {
            kind: "image",
            label: slot.label,
            room: Math.max(0, slot.max - images.length),
            blocked: missingRequired ? slot.requiresNote || "请先添加主图" : undefined,
            addFiles: (files) => state.addImageFiles(slot, files),
            addImageResources: (images) => state.addPickedImages(slot, images),
        };
    }
    if (rhythm || kindConfig.audio === "modes") {
        pasteTargets.voice = {
            kind: "audio",
            label: "参考音频",
            room: Math.max(0, VOICE_SLOT.max - voices.length),
            blocked: state.voiceSupported ? undefined : "所选模型不支持参考音频",
            addFiles: (files) => {
                if (kindConfig.audio === "modes") state.setAudio("replace");
                return state.addImageFiles(VOICE_SLOT, files);
            },
        };
    }
    const preferredImageSlot = kindConfig.slots.find((slot) => slot.category === "product_image") ?? kindConfig.slots.find((slot) => !slot.requires);
    const materialPaste = useMaterialPaste({
        targets: pasteTargets,
        defaults: { image: preferredImageSlot?.key, video: "video", audio: "voice" },
        identity: `${kindConfig.id}:${dance}`,
        pageFallback: !canvas,
        disabled: state.submitting || videoLib || parseOpen || audioLib || Boolean(assetSlot || modelSlot || garmentSlot || trimOpen || regionOpen),
        warn: (text) => message.warning(text),
    });

    const tile = (key: string, children: ReactNode, props: { onClick?: () => void; disabled?: boolean; filled?: boolean; dashed?: boolean; title?: string }) => {
        const button = (
            <motion.button
                key={key}
                type="button"
                layout={!reduced}
                className="svc-tile"
                data-filled={props.filled || undefined}
                data-dashed={props.dashed || undefined}
                disabled={props.disabled}
                title={canvas ? undefined : props.title}
                onClick={props.onClick}
                initial={reduced ? false : { opacity: 0, scale: 0.9, y: 6 }}
                animate={{ opacity: 1, scale: 1, y: 0 }}
                exit={{ opacity: 0, scale: 0.9 }}
                whileHover={reduced || props.disabled || canvas ? undefined : { y: -3 }}
                whileTap={reduced || props.disabled ? undefined : { scale: 0.97 }}
                transition={{ type: "spring", stiffness: 420, damping: 28 }}
            >
                {children}
            </motion.button>
        );
        return canvas && props.title ? (
            <Tooltip key={key} title={props.title} trigger={["hover", "focus"]} classNames={CANVAS_HINT_CLASSES}>
                <span className="sp-canvas-slot-trigger" aria-disabled={props.disabled || undefined} tabIndex={props.disabled ? 0 : undefined}>
                    {button}
                </span>
            </Tooltip>
        ) : (
            button
        );
    };

    const missing = state.missing;
    const busy = state.submitting;
    const disabled = Boolean(missing) || busy;
    const agent = state.publicConfig?.viralRecognizeCredits ?? 0;
    const actionHint = busy
        ? "正在提交视频生成，请稍候"
        : missing || (state.estimatedVideoTasks ? `预计生成 ${state.estimatedVideoTasks} 次 · Agent 分析 ${agent} 积分 · 模型生成 ${state.estimate.credits === null ? state.estimate.label : state.estimate.credits + " 积分"}` : "成片时长跟随参考视频");
    const start = (
        <motion.button type="button" className="svc-go" data-ready={!disabled || undefined} disabled={disabled} aria-busy={busy} onClick={() => void state.generate()} whileTap={reduced ? undefined : { scale: 0.97 }}>
            <span className="svc-go-price">
                {state.estimate.credits === null ? (
                    <em>{state.estimate.label || "--"}</em>
                ) : (
                    <>
                        <CreditStar />
                        <RollingCreditAmount value={state.estimate.credits + agent} maximumFractionDigits={6} />
                    </>
                )}
            </span>
            <i aria-hidden />
            {busy ? <LoaderCircle className="sp-spin size-4" aria-hidden /> : null}
            {canvas ? (busy ? "提交中" : "生成视频") : "生成"}
            {!busy && (canvas && disabled ? <Ban className="size-3.5" aria-hidden /> : <ArrowUp className="size-4" strokeWidth={2.4} aria-hidden />)}
        </motion.button>
    );
    return (
        <div className="svc" data-guided={guided || undefined} {...materialPaste}>
            <input
                ref={fileInput}
                type="file"
                hidden
                multiple
                accept="image/*"
                onChange={(event) => {
                    const slot = fileSlot.current;
                    if (slot) void state.addImageFiles(slot, [...(event.target.files || [])]);
                    event.target.value = "";
                }}
            />
            <div className="svc-content">
                {guided && (
                    <div className="svc-material-head">
                        <strong>复刻素材</strong>
                        <small>支持拖放或 Ctrl+V 粘贴</small>
                    </div>
                )}
                <div className="svc-tiles" data-mode={mode}>
                    <div className="svc-material-slot" key="video-slot" data-material-paste="video" title="可粘贴参考视频（Ctrl+V）">
                        {state.video
                            ? tile(
                                  "video",
                                  <>
                                      <video
                                          key={state.video.previewUrl}
                                          src={`${state.video.previewUrl}#t=0.5`}
                                          muted
                                          playsInline
                                          preload="metadata"
                                          onLoadedMetadata={(event) => {
                                              const video = event.currentTarget;
                                              state.setVideoMeta({ durationMs: Number.isFinite(video.duration) ? Math.round(video.duration * 1000) : 0, width: video.videoWidth, height: video.videoHeight }, state.video?.previewUrl);
                                          }}
                                      />
                                      {state.video.uploading ? (
                                          <i className="svc-tile-progress">
                                              <LoaderCircle className="sp-spin size-4" />
                                              {Math.round((state.video.progress || 0) * 100)}%
                                          </i>
                                      ) : null}
                                      <em>{state.trim ? `${clock(state.trim.endMs - state.trim.startMs)} 已裁剪` : clock(state.video.durationMs) || "参考视频"}</em>
                                      <span
                                          role="button"
                                          tabIndex={0}
                                          className="svc-tile-x"
                                          aria-label="移除参考视频"
                                          onClick={(event) => {
                                              event.stopPropagation();
                                              state.removeVideo();
                                          }}
                                      >
                                          <X className="size-3" strokeWidth={2.6} />
                                      </span>
                                  </>,
                                  { filled: true, onClick: () => setVideoLib(true), title: "点开可以换一个参考视频" },
                              )
                            : tile(
                                  "video-empty",
                                  <>
                                      <Video className="size-5" strokeWidth={1.6} />
                                      <span>{guided ? "选择需要参考的视频" : "参考视频"}</span>
                                      {guided && <small>上传视频或粘贴链接</small>}
                                  </>,
                                  { onClick: () => setVideoLib(true), title: canvas ? "上传或选取决定画面与运镜的参考视频" : undefined },
                              )}
                        {showMaterialLibraryShortcuts ? <ShopMaterialLibraryButton label="视频素材库" kind="video" disabled={busy} disabledReason="正在提交，请稍候" onClick={() => setVideoLib(true)} /> : null}
                    </div>
                    {slots.map((slot) => {
                        const [action, detail] = uploadGuide(slot, mode);
                        const images = state.slotImages(slot.key).filter((image) => image.category === slot.category);
                        const blocked = Boolean(slot.requires && !state.slotImages(slot.requires).some((image) => image.resourceId));
                        const nodes = images.map((image, index) => (
                            <motion.span
                                key={image.id}
                                className="svc-tile"
                                data-filled
                                title={image.error || image.name}
                                layout={!reduced}
                                initial={reduced ? false : { opacity: 0, scale: 0.9 }}
                                animate={{ opacity: 1, scale: 1 }}
                                exit={reduced ? { opacity: 0 } : { opacity: 0, scale: 0.9 }}
                            >
                                <ShopReferencePreview
                                    src={image.previewUrl || (image.resourceId ? resourceFileUrl(image.resourceId) : "")}
                                    fullSrc={image.resourceId ? resourceFileUrl(image.resourceId) : image.previewUrl}
                                    name={image.name || slot.label}
                                />
                                {!image.resourceId && !image.error ? (
                                    <i className="svc-tile-progress">
                                        <LoaderCircle className="sp-spin size-4" />
                                    </i>
                                ) : null}
                                <em data-error={image.error ? true : undefined}>{image.error ? "上传失败" : `${slot.label}${images.length > 1 ? index + 1 : ""}`}</em>
                                <button type="button" className="svc-tile-x" aria-label="移除" onClick={() => state.removeImage(image.id)}>
                                    <X className="size-3" strokeWidth={2.6} />
                                </button>
                            </motion.span>
                        ));
                        if (images.length < slot.max)
                            nodes.push(
                                tile(
                                    `${slot.key}-add`,
                                    <>
                                        {images.length ? <Plus className="size-4" /> : slotIcon(slot)}
                                        <span>{images.length ? `添加${slot.label}` : guided ? action : slot.label}</span>
                                        {guided && !images.length && <small>{blocked ? "选填 · 先上传正面图" : mode === "combination" && isProductSupplement(slot) && !state.hasProductImage ? "选填 · 与商品主图搭配" : detail}</small>}
                                    </>,
                                    { dashed: images.length > 0, disabled: blocked, title: blocked ? slot.requiresNote : slot.note, onClick: () => pickFiles(slot) },
                                ),
                            );
                        return (
                            <div className="svc-material-slot" key={`${slot.category}:${slot.key}`} data-material-paste={slot.key} title={`可粘贴${slot.label}（Ctrl+V）`}>
                                <div className="svc-material-slot-cards">{nodes}</div>
                                {showMaterialLibraryShortcuts ? (
                                    <ShopMaterialLibraryButton
                                        label={slot.category === "model_image" ? "模特素材库" : slot.category === "apparel_image" && slot.key === "front" ? "服装素材库" : `${slot.label}素材库`}
                                        disabled={blocked || images.length >= slot.max || busy}
                                        disabledReason={blocked ? slot.requiresNote : busy ? "正在提交，请稍候" : undefined}
                                        onClick={() => openMaterialLibrary(slot)}
                                    />
                                ) : null}
                            </div>
                        );
                    })}
                    {voiceVisible ? (
                        <div className="svc-material-slot" key="voice-slot" data-material-paste="voice" title="可粘贴参考音频（Ctrl+V）">
                            {voices.length
                                ? tile(
                                      "voice",
                                      <>
                                          <span
                                              role="button"
                                              tabIndex={0}
                                              className="svc-voice-play"
                                              data-playing={playing || undefined}
                                              onClick={(event) => {
                                                  event.stopPropagation();
                                                  playVoice();
                                              }}
                                          >
                                              {playing ? <Pause className="size-4" fill="currentColor" /> : <Play className="size-4" fill="currentColor" />}
                                          </span>
                                          <span className="svc-voice-wave" data-playing={playing || undefined} aria-hidden>
                                              {Array.from({ length: 9 }, (_, index) => (
                                                  <i key={index} style={{ animationDelay: `${index * 0.08}s` }} />
                                              ))}
                                          </span>
                                          <em>{voices[0].resourceId ? "参考音频" : "上传中"}</em>
                                          <span
                                              role="button"
                                              tabIndex={0}
                                              className="svc-tile-x"
                                              aria-label="移除参考音频"
                                              onClick={(event) => {
                                                  event.stopPropagation();
                                                  player.current?.pause();
                                                  setPlaying(false);
                                                  state.removeImage(voices[0].id);
                                              }}
                                          >
                                              <X className="size-3" strokeWidth={2.6} />
                                          </span>
                                      </>,
                                      { filled: true, onClick: () => setAudioLib(true), title: "点开可以试听或更换参考音频" },
                                  )
                                : tile(
                                      "voice-empty",
                                      <>
                                          <Mic className="size-5" strokeWidth={1.6} />
                                          <span>{guided ? "选择配音音色" : "参考音频"}</span>
                                          {guided && <small>上传或录制一段单人语音</small>}
                                      </>,
                                      { onClick: () => setAudioLib(true), title: canvas ? "上传或选取用于配音的参考音频" : undefined },
                                  )}
                            {showMaterialLibraryShortcuts ? <ShopMaterialLibraryButton label="音频素材库" kind="audio" disabled={busy} disabledReason="正在提交，请稍候" onClick={() => setAudioLib(true)} /> : null}
                        </div>
                    ) : null}
                </div>

                {voiceVisible && <p className="svc-note">{state.adaptProductSpeech ? "录音只提供音色，口播按新商品改写。" : "录音只提供音色，台词沿用原片。"}</p>}
                {videoReady && (state.durationWarning || state.estimatedVideoTasks > 0) && (
                    <p className="svc-note" role="status">
                        {state.durationWarning || `成片 ${state.outputSeconds} 秒，分析后自动生成 ${state.estimatedVideoTasks} 次。${state.compactReference ? "成片按原速播放。" : ""}`}
                    </p>
                )}
                <AnimatePresence initial={false}>
                    {productVisible ? (
                        <motion.div
                            className="svc-product-row"
                            key="product"
                            initial={reduced ? false : { opacity: 0, height: 0 }}
                            animate={{ opacity: 1, height: "auto" }}
                            exit={{ opacity: 0, height: 0 }}
                            transition={{ duration: reduced ? 0 : 0.22, ease: [0.22, 1, 0.36, 1] }}
                        >
                            <ProductIdentification label="原片中的商品" field={state.sourceIdentification}>
                                <ProductType canvas={canvas} value={state.subjectHint} onChange={state.setSubjectHint} />
                            </ProductIdentification>
                            <ProductIdentification label="新商品名称" field={state.productIdentification}>
                                <div className={canvas ? "svc-product sp-canvas-product" : "svc-product"}>
                                    <label htmlFor={newNameId}>新商品名称</label>
                                    <div className="svc-product-field">
                                        <input id={newNameId} maxLength={60} placeholder="可留空" value={state.productName} onChange={(event) => state.setProductName(event.target.value)} />
                                    </div>
                                </div>
                            </ProductIdentification>
                        </motion.div>
                    ) : null}
                </AnimatePresence>

                <div className="svc-options">
                    {videoReady ? (
                        <button type="button" className="svc-option" data-alert={overLimit || undefined} onClick={() => setTrimOpen(true)}>
                            <Scissors className="size-3.5" />
                            {state.trim ? "重新裁剪" : "裁剪视频"}
                        </button>
                    ) : null}
                    {kindConfig.lock ? (
                        <button type="button" className="svc-option" disabled={!videoReady} title={!videoReady ? "先上传参考视频" : undefined} data-on={Boolean(state.regions) || undefined} onClick={() => setRegionOpen(true)}>
                            <SquareDashedMousePointer className="size-3.5" />
                            {state.regions ? "检查已选目标" : `${kindConfig.lock === "product" ? "框选商品" : "框选人物"}${!videoReady ? " · 先选择视频" : ""}`}
                        </button>
                    ) : null}
                    {rhythm ? (
                        <Tooltip
                            trigger={["hover", "focus"]}
                            title={
                                state.adaptProductSpeech
                                    ? state.effectiveAudio === "mute"
                                        ? "所选模型不能生成声音，成片为静音。"
                                        : state.uploadedVoices > 0
                                          ? "已上传参考音频：优先用参考音色讲新商品，保留原片伴奏和节奏，原有字幕同步改写。"
                                          : state.keepMusic
                                            ? "开启：保留原片伴奏和节奏，沿用原视频音色讲新商品，原有字幕同步改写。关闭后由 AI 重新生成声音和配乐。"
                                            : "已关闭：由 AI 重新生成声音和配乐，口播按新商品改写，原有字幕同步改写。开启后保留原片伴奏和节奏。"
                                    : state.effectiveAudio === "replace"
                                      ? "已上传参考音频：用参考音色说原视频台词，沿用原片背景音乐和节奏；此时优先使用参考音色配音。"
                                      : state.keepMusic
                                        ? "开启：成片使用原视频音轨（含原有人声和音乐），动作与镜头跟随原片节奏。关闭：由 AI 重新生成声音；模型不支持声音时成片静音。"
                                        : state.effectiveAudio === "generate"
                                          ? "已关闭：由 AI 按新画面生成声音和配乐，不使用原片音轨。开启后将保留原片音轨和节奏。"
                                          : "已关闭：所选模型不能生成声音，成片静音。开启后将保留原片音轨和节奏。"
                            }
                        >
                            <label className="svc-switch">
                                <input type="checkbox" checked={state.keepMusic} onChange={(event) => state.setKeepMusic(event.target.checked)} />
                                <i />
                                保留原视频音乐和节奏
                            </label>
                        </Tooltip>
                    ) : null}
                    {kindConfig.talking && rhythm ? (
                        <Tooltip trigger={["hover", "focus"]} title="开启：识别参考视频台词，要求人物口型与最终台词同步；换商品时按新商品改写口播。关闭后仍会自动识别出镜口播并对口型，走秀、跳舞、展示类视频无需开启。">
                            <label className="svc-switch">
                                <input type="checkbox" checked={state.talking} onChange={(event) => state.setTalking(event.target.checked)} />
                                <i />
                                口播视频
                            </label>
                        </Tooltip>
                    ) : null}
                    {kindConfig.consent ? (
                        <label className="svc-switch">
                            <input type="checkbox" checked={state.faceConsent} onChange={(event) => state.setFaceConsent(event.target.checked)} />
                            <i />
                            已取得照片人物肖像授权
                        </label>
                    ) : null}
                    {voiceVisible && voices.length && !state.voiceSupported ? <span className="svc-warn">所选模型不支持参考音频，请换用支持参考音频的模型</span> : null}
                </div>

                <div className="svc-notes">
                    <small>
                        <label htmlFor={notesId}>补充说明</label>
                        {guided && <span>输入 @ 引用素材</span>}
                    </small>
                    <textarea
                        id={notesId}
                        ref={textarea}
                        aria-label="视频提示词"
                        value={state.notes}
                        rows={3}
                        placeholder={
                            guided ? `例如，${VIDEO_GUIDES[mode].example}` : canvas ? "例如：保留原片的运镜和节奏，让商品标识保持清晰。输入 @ 引用素材。" : "描述你想要的视频效果，输入 @ 引用素材。例如：保持商品 logo 清晰，沿用参考视频的运镜与节奏…"
                        }
                        onChange={(event) => onNotes(event.target.value, event.target.selectionStart)}
                        onKeyDown={onKeyDown}
                        onBlur={() => window.setTimeout(() => setMention(null), 150)}
                        data-over={notesCount > kindConfig.notesLimit || undefined}
                    />
                    <span className="svc-count" data-over={notesCount > kindConfig.notesLimit || undefined}>
                        {notesCount}/{kindConfig.notesLimit}
                    </span>
                    <AnimatePresence>
                        {mention && mentionables.length ? (
                            <ShopPromptPopup anchor={textarea}>
                                <motion.div className="sp-mention svc-mention" initial={{ opacity: 0, y: -4, scale: 0.97 }} animate={{ opacity: 1, y: 0, scale: 1 }} exit={{ opacity: 0, y: -4 }} transition={{ duration: 0.14 }}>
                                    <div className="sp-list-title">引用素材</div>
                                    {mentionables.map((item, index) => (
                                        <button
                                            key={item.source?.id || item.token}
                                            type="button"
                                            data-active={index === mention.active || undefined}
                                            onMouseDown={(event) => {
                                                event.preventDefault();
                                                insertMention(item);
                                            }}
                                            onMouseEnter={() => setMention({ ...mention, active: index })}
                                        >
                                            {item.kind !== "text" && item.thumb ? (
                                                <img src={item.thumb} alt="" />
                                            ) : (
                                                <span className="svc-mention-icon">
                                                    {item.kind === "text" ? (
                                                        <Type className="size-3.5" />
                                                    ) : item.kind === "video" ? (
                                                        <Video className="size-3.5" />
                                                    ) : item.kind === "image" ? (
                                                        <ImageIcon className="size-3.5" />
                                                    ) : (
                                                        <Music2 className="size-3.5" />
                                                    )}
                                                </span>
                                            )}
                                            <span>{item.token}</span>
                                        </button>
                                    ))}
                                </motion.div>
                            </ShopPromptPopup>
                        ) : null}
                    </AnimatePresence>
                </div>
            </div>

            <footer className="svc-bar">
                <div className="svc-bar-options">
                    {toolbarStart}
                    <ModelPicker
                        config={state.config}
                        value={state.selectedModel}
                        onChange={state.setModel}
                        capability="video"
                        className="creation-model-picker svc-video-model"
                        placeholder="选择视频模型"
                        placement="topLeft"
                        showSelectedPrice={false}
                        showOptionPrices
                        adaptiveTrigger
                        mobileBack
                        modelFilter={state.systemModel}
                    />
                    <VideoSpecs state={state} ratioChoice={kindConfig.canvas === "ratio"} />
                    {kindConfig.audio === "modes" ? (
                        <div className="svc-audio" role="radiogroup" aria-label="声音">
                            {AUDIO_MODES.map((option) => {
                                const item =
                                    state.adaptProductSpeech && option.value === "keep"
                                        ? { ...option, label: "沿用音色", hint: "参考原片音色，按新商品改写口播和字幕" }
                                        : state.adaptProductSpeech && option.value === "replace"
                                          ? { ...option, hint: "参考所选音色，按新商品改写口播和字幕" }
                                          : option;
                                const disabled = item.value === "replace" && (!state.canGenerateAudio || !state.voiceSupported) && state.audio !== "replace";
                                const active = state.audio === item.value;
                                const control = (
                                    <button type="button" role="radio" aria-checked={active} data-active={active || undefined} disabled={disabled} onClick={() => chooseAudio(item.value)}>
                                        {active ? <motion.i layoutId={reduced ? undefined : "svc-audio-pill"} transition={{ type: "spring", stiffness: 500, damping: 36 }} /> : null}
                                        <span>
                                            {item.icon}
                                            {item.label}
                                        </span>
                                    </button>
                                );
                                return (
                                    <Tooltip
                                        key={item.value}
                                        title={disabled ? "请选择支持生成声音和参考音频的模型" : item.hint}
                                        mouseEnterDelay={0.3}
                                        trigger={canvas && disabled ? ["hover", "focus", "click"] : ["hover", "focus"]}
                                        classNames={canvas ? CANVAS_HINT_CLASSES : undefined}
                                    >
                                        {canvas && disabled ? (
                                            <span className="sp-canvas-slot-trigger" aria-disabled="true" tabIndex={0}>
                                                {control}
                                            </span>
                                        ) : (
                                            control
                                        )}
                                    </Tooltip>
                                );
                            })}
                        </div>
                    ) : null}
                </div>
                {canvas ? (
                    <Tooltip title={actionHint} trigger={disabled ? ["hover", "focus", "click"] : ["hover", "focus"]} classNames={CANVAS_HINT_CLASSES}>
                        <span className="sp-canvas-video-submit" data-disabled={disabled || undefined} tabIndex={disabled && !busy ? 0 : undefined} aria-label={disabled && !busy ? "查看生成条件" : undefined}>
                            {start}
                        </span>
                    </Tooltip>
                ) : (
                    <Tooltip title={actionHint}>{start}</Tooltip>
                )}
            </footer>

            {garmentSlot ? (
                <TryOnReferenceLibrary
                    kind="garment"
                    room={Math.max(0, garmentSlot.max - state.slotImages(garmentSlot.key).filter((image) => image.category === garmentSlot.category).length)}
                    onClose={() => setGarmentSlot(null)}
                    onPersonal={() => {
                        setAssetSlot(garmentSlot);
                        setGarmentSlot(null);
                    }}
                    onPick={(selections) => addGarmentReferences(garmentSlot, selections)}
                />
            ) : null}
            {modelSlot ? (
                <ScriptModelLibrary
                    open
                    max={Math.max(0, modelSlot.max - state.slotImages(modelSlot.key).filter((item) => item.category === modelSlot.category).length)}
                    current={state
                        .slotImages(modelSlot.key)
                        .filter((item) => item.category === modelSlot.category && item.resourceId)
                        .map((item) => ({ resourceId: item.resourceId, name: item.name }))}
                    disabled={busy}
                    onClose={() => setModelSlot(null)}
                    onPick={(items) => state.addPickedImages(modelSlot, items)}
                />
            ) : null}
            <ShopMediaLibrary
                kind="video"
                guided={guided}
                open={videoLib}
                current={state.video?.resourceId ? [{ resourceId: state.video.resourceId, name: state.video.name }] : []}
                onClose={() => setVideoLib(false)}
                onPick={(items) => items[0] && state.pickVideo(items[0])}
                onUpload={async (files) => {
                    if (files[0]) await state.addVideoFile(files[0]);
                }}
                works={works}
                onParseLink={() => {
                    setVideoLib(false);
                    setParseOpen(true);
                }}
            />
            {parseOpen && (
                <ReferenceLinkDialog
                    onClose={() => {
                        setParseOpen(false);
                        setVideoLib(true);
                    }}
                    onUse={(item) => {
                        state.pickVideo(item);
                        setParseOpen(false);
                    }}
                />
            )}
            <ShopMediaLibrary
                kind="audio"
                guided={guided}
                open={audioLib}
                max={1}
                current={voices.filter((item) => item.resourceId).map((item) => ({ resourceId: item.resourceId, name: item.name }))}
                onClose={() => setAudioLib(false)}
                onPick={(items) => {
                    voices.forEach((item) => state.removeImage(item.id));
                    state.addPickedImages(VOICE_SLOT, items);
                    if (kindConfig.audio === "modes") state.setAudio("replace");
                }}
                onUpload={async (files) => {
                    voices.forEach((item) => state.removeImage(item.id));
                    await state.addImageFiles(VOICE_SLOT, files);
                    if (kindConfig.audio === "modes") state.setAudio("replace");
                }}
                recordSeconds={Math.min(15, state.maxVoiceSeconds || 15)}
            />
            {assetSlot ? (
                <WorkbenchAssetPicker
                    open
                    accept={["image"]}
                    maxCount={Math.max(0, assetSlot.max - state.slotImages(assetSlot.key).filter((image) => image.category === assetSlot.category).length)}
                    slotName={assetSlot.label}
                    onClose={() => setAssetSlot(null)}
                    onPick={(picked) => state.addPickedImages(assetSlot, picked)}
                />
            ) : null}
            {state.video ? (
                <TrimVideoModal
                    open={trimOpen}
                    src={state.video.previewUrl}
                    value={state.trim}
                    maxSeconds={state.maxReferenceSeconds}
                    onMeta={state.setVideoMeta}
                    onCancel={() => setTrimOpen(false)}
                    resourceId={state.video.resourceId}
                    onClipped={(result) => {
                        state.pickVideo(referencePick(result));
                        setTrimOpen(false);
                    }}
                />
            ) : null}
            {state.video && kindConfig.lock ? (
                <RegionSelectModal
                    open={regionOpen}
                    kind={kindConfig.lock}
                    src={state.video.previewUrl}
                    resourceId={state.video.resourceId}
                    trim={state.trim}
                    value={state.regions}
                    onMeta={state.setVideoMeta}
                    onCancel={() => setRegionOpen(false)}
                    onApply={(regions) => {
                        state.setRegions(regions);
                        setRegionOpen(false);
                    }}
                />
            ) : null}
        </div>
    );
}
