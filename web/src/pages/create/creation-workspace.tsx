import { ImageSizePicker } from "@/components/image-size-picker";
import { ParameterSettingSection, VideoDurationMenu, VideoSettingsMenu } from "@/components/video-parameter-fields";
import { workspaceTeamId } from "@/lib/workspace-routes";
import { ImageParameterFields } from "@/components/image-parameter-fields";
import { imageResolutionUsesQuality, imageSizePresets } from "@/lib/image-size-presets";
import { createPortal } from "react-dom";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent, type ReactNode, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { Button, Dropdown, Popover } from "antd";
import { useWorkspaceTopBarMount } from "@/components/layout/workspace-top-bar-extension";
import { Tooltip } from "@/components/ui/base/tooltip";
import { Reorder, LayoutGroup, motion, useReducedMotion } from "motion/react";
import { AlertCircle, ArrowUp, AtSign, Blocks, Check, ChevronDown, ChevronRight, Clapperboard, Copy, Film, History, Image as ImageIcon, LoaderCircle, MessageSquareText, Plus, SlidersHorizontal, Sparkles, Trash2, Waves, X, Orbit, PenLine } from "lucide-react";
import { THINKING_LEVELS, type ThinkingLevel, type ThinkingRequest } from "@/lib/text-thinking";

import { WorkingGlow } from "@/components/ai/working-indicator";
import { CanvasResourceMentionTextarea, type CanvasResourceMentionTextareaActions } from "@/components/canvas/canvas-resource-mention-textarea";
import { VoiceRecordingButton } from "@/components/conversation/voice-recording-button";
import { SpotlightSurface } from "@/components/ui/aceternity/spotlight-surface";
import { CreationModelPicker } from "./creation-model-picker";
import { CreationSelectedSkillsBar } from "./creation-skill-picker";
import { CreationModeDropdown, CreationReferenceSlotZone, VideoReferenceModePicker, type ReferenceSlotTarget, type VideoReferenceSubMode } from "./creation-jimeng-slots";
import type { Skill } from "@/services/api/skills";
import { aceternityMotion } from "@/lib/aceternity-motion";
import { CreditSymbol, requestCreditCost } from "@/constant/credits";
import { ASSET_CATEGORY_LABELS } from "@/lib/asset-category";
import { formatShotOrdinal } from "@/lib/shot-label";
import { buildImageResolutionOptions, formatImageResolutionSize, supportsImageResolutionPresets } from "@/lib/image-resolution-tiers";
import type { ImageCapabilityConfig, VideoCapabilityConfig } from "@/lib/model-capabilities";
import { mediaSettingIssues } from "@/lib/media-settings";
import { MediaSettingsNotice } from "@/components/media-settings-notice";
import { mergedImageCapabilityConfig, type ModelRequirements } from "@/lib/model-selection";
import { imageQualityLabel } from "@/lib/image-quality";
import { modelQuoteDescription, modelQuoteRequest } from "@/lib/model-pricing";
import { quoteModel, type LogicalModelQuote } from "@/services/api/logical-models";
import { modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { useGenerationBatchLimit, batchQuoteTotal } from "@/lib/generation-batch-limit";
import type { PromptOptimizerProvider } from "@/lib/plugins/plugin-types";
import { type CreationReference } from "./creation-references";
import { hasCreationReferenceDrop, readCreationReferenceDrop, type CreationReferenceDrop } from "./creation-reference-drop";
import { creationAttachmentKind, type CreationAttachment, type CreationMode } from "./creation-assets";
import { countOptions, qualityOptions, type CreationShotRailEntry } from "./creation-types";
import { creationMessageNeedsResultSync } from "./creation-conversations";
import "./creation-product.css";
import "./creation-scrollbars.css";
import { CreationAttachmentThumbnail, CreationMediaPreviewModal } from "./creation-workspace-messages";

export { CreationHistoryDrawer } from "./creation-workspace-history";
export { CreationMessageView } from "./creation-workspace-messages";
export { CreationEmptyBanner, CreationEmptySuggest, CreationFeaturedWorks } from "./creation-workspace-empty";

const CanvasPromptOptimizerDrawer = lazy(() => import("@/components/canvas/canvas-prompt-optimizer-drawer").then((module) => ({ default: module.CanvasPromptOptimizerDrawer })));

export const creationAssetCategoryLabels: Record<string, string> = { all: "全部素材", ...ASSET_CATEGORY_LABELS };

export function CreationWorkspaceToolbar({
    shots,
    onJumpToShot,
    onNewConversation,
    onOpenHistory,
    onContinueCanvas,
    openingCanvas,
}: {
    shots: CreationShotRailEntry[];
    onJumpToShot: (shot: CreationShotRailEntry) => void;
    onNewConversation: () => void;
    onOpenHistory: () => void;
    onContinueCanvas: () => void;
    openingCanvas: boolean;
}) {
    const [railOpen, setRailOpen] = useState(false);
    const railRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!railOpen) return;
        const onPointerDown = (event: MouseEvent) => {
            if (railRef.current && !railRef.current.contains(event.target as Node)) setRailOpen(false);
        };
        window.addEventListener("mousedown", onPointerDown);
        return () => window.removeEventListener("mousedown", onPointerDown);
    }, [railOpen]);
    const mount = useWorkspaceTopBarMount();
    const toolbar = (
        <header className="creation-thread-toolbar">
            <div className="creation-toolbar-shots" ref={railRef}>
                <button type="button" className="creation-rail-trigger" aria-expanded={railOpen} aria-haspopup="listbox" onClick={() => setRailOpen((open) => !open)}>
                    <Clapperboard />
                    镜头时间线{shots.length > 0 ? <em className="creation-rail-count">{shots.length}</em> : null}
                </button>
                {railOpen ? (
                    <div className="creation-rail-pop" role="listbox" aria-label="镜头时间线">
                        <div className="creation-rail-pop-head">
                            <span className="creation-rail-pop-title">
                                镜头时间线<small>{shots.length ? `共 ${shots.length} 镜` : "空轨道"}</small>
                            </span>
                            <button type="button" className="creation-rail-pop-close" aria-label="关闭镜头列表" onClick={() => setRailOpen(false)}>
                                <X />
                            </button>
                        </div>
                        {shots.length ? (
                            <ol className="creation-rail-list">
                                {shots.map((shot) => {
                                    const resultStatus = shot.result?.status;
                                    const resultNeedsSync = Boolean(shot.result && creationMessageNeedsResultSync(shot.result));
                                    const statusLabel = resultStatus === "done" ? "完成" : resultNeedsSync ? "待同步" : resultStatus === "error" ? "生成失败" : resultStatus === "pending" ? "生成中" : resultStatus === "cancelled" ? "已停止" : "待生成";
                                    return (
                                        <li key={shot.key}>
                                            <button
                                                type="button"
                                                role="option"
                                                aria-selected="false"
                                                className="creation-rail-row"
                                                onClick={() => {
                                                    setRailOpen(false);
                                                    onJumpToShot(shot);
                                                }}
                                            >
                                                <span className="creation-rail-row-shot">{formatShotOrdinal(shot.ordinal - 1)}</span>
                                                <span className="creation-rail-row-prompt">{shot.user.content || "视频镜头"}</span>
                                                <span className={`creation-rail-row-state is-${resultNeedsSync ? "sync" : resultStatus || "idle"}`}>{statusLabel}</span>
                                            </button>
                                        </li>
                                    );
                                })}
                            </ol>
                        ) : (
                            <p className="creation-rail-empty">在下方发送一条视频消息，就会自动成为第 1 镜。</p>
                        )}
                    </div>
                ) : null}
            </div>
            <div className="creation-toolbar-actions">
                <Button size="small" loading={openingCanvas} onClick={onContinueCanvas}>
                    画布中继续
                </Button>
                <Tooltip title="新建创作">
                    <button type="button" aria-label="新建创作" className="creation-toolbar-action" onClick={onNewConversation}>
                        <Plus />
                    </button>
                </Tooltip>
                <Tooltip title="历史对话">
                    <button type="button" aria-label="查看历史对话" className="creation-toolbar-action" onClick={onOpenHistory}>
                        <History />
                    </button>
                </Tooltip>
            </div>
        </header>
    );
    if (mount) return createPortal(toolbar, mount);
    if (mount === null) return null;
    return toolbar;
}

type ComposerProps = {
    variant: "empty" | "thread";
    studio?: { modePicker: ReactNode; history: ReactNode; canUseSkills: boolean; landing?: boolean };
    mode: CreationMode;
    prompt: string;
    setPrompt: (value: string) => void;
    busy: boolean;
    generationActive: boolean;
    referenceReplacementBusy: boolean;
    referenceDropBusy: boolean;
    onReferenceDrop: (drop: CreationReferenceDrop) => void;
    attachments: CreationAttachment[];
    referenceImageSize?: { width: number; height: number };
    maxReferences: number;
    references: CreationReference[];
    onRemoveAttachment: (id: string) => void;
    onClearAttachments: () => void;
    onClearComposer: () => void;
    onReorderAttachments: (attachments: CreationAttachment[]) => void;
    onReplaceAttachment: (targetAttachmentId: string, replacement: CreationAttachment) => void;
    onReplaceReferenceFiles: (targetAttachmentId: string, files: File[]) => void;
    onOpenLibrary: (slot?: ReferenceSlotTarget) => void;
    onDropSlotFiles?: (slot: ReferenceSlotTarget, files: File[]) => void;
    referenceError?: string;
    editingMessageActive?: boolean;
    onCancelEdit?: () => void;
    onModeChange: (mode: CreationMode) => void;
    onAgentSelect?: () => void;
    model: string;
    modelRequirements: ModelRequirements;
    videoProfile: VideoCapabilityConfig;
    imageProfile: ImageCapabilityConfig;
    config: AiConfig;
    onModelChange: (value: string) => void;
    ratio: string;
    setRatio: (value: string) => void;
    seconds: string;
    setSeconds: (value: string) => void;
    quality: string;
    setQuality: (value: string) => void;
    imageResolution: string;
    setImageResolution: (value: string) => void;
    imageParameters?: string;
    setImageParameters: (value: string) => void;
    setTransparentBackground: (value: string) => void;
    videoQuality: string;
    setVideoQuality: (value: string) => void;
    count: string;
    setCount: (value: string) => void;
    textStreaming: boolean;
    setTextStreaming: (value: boolean) => void;
    /** 当前模型可选的思考档位；为空时不显示思考控件。 */
    textThinkingLevels: ThinkingLevel[];
    /** 当前生效档位；空字符串表示跟随模型默认且模型没有声明默认值。 */
    textThinkingLevel: ThinkingLevel | "";
    textThinkingRequest: ThinkingRequest;
    setTextThinkingLevel: (value: ThinkingRequest) => void;
    promptOptimizerProvider: PromptOptimizerProvider | null;
    canUseSkills?: boolean;
    selectedSkills?: Skill[];
    selectedSkillIds?: string[];
    onOpenSkills?: () => void;
    onRemoveSkill?: (skillId: string) => void;
    composerFocusRef: RefObject<HTMLTextAreaElement | null>;
    onPromptFocus: () => void;
    placeholderOverride?: string;
    onSubmit: () => void;
};

type CreationReferenceFilter = "all" | "image" | "video" | "audio" | "file";

const CREATION_PROMPT_MIN_HEIGHT = 48;
const CREATION_PROMPT_MAX_HEIGHT = 300;

function clampCreationPromptHeight(height: number) {
    return Math.min(CREATION_PROMPT_MAX_HEIGHT, Math.max(CREATION_PROMPT_MIN_HEIGHT, Math.ceil(height)));
}

export function CreationComposer(props: ComposerProps) {
    const editorActions = useRef<CanvasResourceMentionTextareaActions>(null);
    const { t } = useTranslation();
    const [referenceDragOver, setReferenceDragOver] = useState(false);
    const [previewUrl, setPreviewUrl] = useState("");
    const [previewStorageKey, setPreviewStorageKey] = useState<string | undefined>(undefined);
    const [previewType, setPreviewType] = useState<"image" | "video">("image");
    const [promptOptimizerOpen, setPromptOptimizerOpen] = useState(false);
    const [promptHeight, setPromptHeight] = useState(CREATION_PROMPT_MIN_HEIGHT);
    const [referenceFilter, setReferenceFilter] = useState<CreationReferenceFilter>("all");
    const [videoRefMode, setVideoRefMode] = useState<VideoReferenceSubMode>("all");
    const mentionActionsRef = useRef<CanvasResourceMentionTextareaActions | null>(null);
    const controlsScrollRef = useRef<HTMLDivElement>(null);
    const [controlsCanScrollRight, setControlsCanScrollRight] = useState(false);
    const [canDragReferences, setCanDragReferences] = useState(false);
    const [dropTargetReferenceId, setDropTargetReferenceId] = useState<string | null>(null);
    const attachmentTrackRef = useRef<HTMLUListElement>(null);
    const cardDragRef = useRef<{ startX: number; startY: number; moved: boolean } | null>(null);
    const suppressAttachmentClickRef = useRef(false);
    const [trackState, setTrackState] = useState({ canScrollLeft: false, canScrollRight: false, isExpanded: true, isDragging: false });
    const previousAttachmentCountRef = useRef(0);
    const interactionBusy = props.busy || props.referenceReplacementBusy || props.referenceDropBusy;
    // 创作页张数等于拆单数，上限按账号同时任务数，硬上限仍为 15。
    const imageBatchLimit = Math.min(15, useGenerationBatchLimit());
    const settingsError = mediaSettingIssues(props.config, props.mode, props.model)
        .map((item) => item.message)
        .join("；");
    const canSubmit = Boolean(props.prompt.trim()) && !interactionBusy && !settingsError && !props.referenceError;
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const userId = useUserStore((state) => state.user?.id);
    const priceChannel = resolveModelChannel(props.config, props.model);
    // 实际提交单数与 index.tsx 的 taskCount 同样 clamp。
    const imageTaskCount = Math.max(1, Math.min(imageBatchLimit, Math.floor(Number(props.count)) || 1));
    // 服务端按单任务报价，图片按每单 1 张询价，显示时再乘实际单数。
    const quoteRequirements = useMemo(() => (props.mode === "image" ? { ...props.modelRequirements, options: { ...props.modelRequirements.options, count: 1 } } : props.modelRequirements), [props.mode, props.modelRequirements]);
    const quoteRequest = useMemo(() => modelQuoteRequest(props.config, props.model, props.mode, quoteRequirements), [props.config, props.mode, props.model, quoteRequirements]);
    const [routeQuote, setRouteQuote] = useState<LogicalModelQuote | null>(null);
    const canOptimizePrompt = Boolean(props.promptOptimizerProvider) && (props.mode === "image" || props.mode === "video");
    const optimizerReferences = props.references.filter((reference) => reference.active && reference.kind !== "skill");
    const credits = requestCreditCost({
        channelMode: priceChannel.scope === "system" ? "remote" : "local",
        modelCosts: priceChannel.modelCosts,
        model: modelOptionName(props.model),
        count: props.mode === "image" ? imageTaskCount : 1,
        seconds: props.mode === "video" ? props.seconds : 1,
        capability: props.mode,
        config: props.config,
        requirements: props.modelRequirements,
    });
    useEffect(() => {
        if (!userId || !creditsEnabled || !quoteRequest) {
            setRouteQuote(null);
            return;
        }
        const controller = new AbortController();
        setRouteQuote(null);
        quoteModel(quoteRequest, controller.signal)
            .then(({ quote }) => setRouteQuote(quote))
            .catch(() => {
                if (!controller.signal.aborted) setRouteQuote(null);
            });
        return () => controller.abort();
    }, [creditsEnabled, quoteRequest, userId]);
    const generationCredits = routeQuote ? batchQuoteTotal(routeQuote.amountMicrocredits, props.mode === "image" ? imageTaskCount : 1) : credits;
    const showCost = creditsEnabled && generationCredits !== null && generationCredits !== undefined;
    const formattedCredits = generationCredits?.toLocaleString("zh-CN", { maximumFractionDigits: 6 });
    const landing = props.variant === "empty" && props.studio?.landing;
    const submitText = landing ? t(`create.landing.submit.${props.mode}`) : "开始创作";
    const actionLabel = props.referenceReplacementBusy
        ? "正在替换参考图"
        : interactionBusy || (props.generationActive && !canSubmit)
          ? "生成中"
          : showCost
            ? `${!userId || routeQuote?.estimated ? "预估" : "消耗"} ${formattedCredits} 积分，${landing ? submitText : "发送"}`
            : landing
              ? submitText
              : "发送";
    // Send-button working state must span the WHOLE generation (not just the
    // submit-lock window): spinner + glow stay while a message is pending and
    // the composer is empty; typing a next prompt returns the arrow so the
    // user knows a new send is possible.
    const showWorkingSpinner = interactionBusy || (props.generationActive && !canSubmit);
    const showWorkingGlow = props.generationActive && !canSubmit;
    const placeholder = props.mode === "text" ? "描述你的故事、角色或想继续讨论的创意" : props.mode === "image" ? "描述画面、人物、场景、构图与风格" : "描述镜头内容、运动、光线与节奏";
    const emptyPlaceholder = landing ? t(`create.landing.placeholder.${props.mode}`) : "输入你的镜头、画面或故事。也可以添加参考图开始创作";
    const imageReferencesSupported = props.imageProfile.references.maxImages > 0;
    const referencesSupported = props.mode === "image" ? imageReferencesSupported : props.mode !== "video" || props.maxReferences > 0;
    const canAddMoreReferences = referencesSupported && props.attachments.length < props.maxReferences;
    const addReferenceLabel = interactionBusy
        ? props.referenceReplacementBusy
            ? "正在替换参考图"
            : "生成中暂不能添加参考内容"
        : landing && !referencesSupported
          ? "请选择支持参考素材的模型"
          : canAddMoreReferences
            ? "添加更多参考内容"
            : `已达到当前模型的参考内容上限（${props.maxReferences} 个）`;
    const handlePromptContentSizeChange = useCallback((naturalHeight: number) => {
        const nextHeight = clampCreationPromptHeight(naturalHeight);
        setPromptHeight((currentHeight) => (currentHeight === nextHeight ? currentHeight : nextHeight));
    }, []);
    const referenceCounts = useMemo(
        () =>
            props.attachments.reduce(
                (counts, attachment) => {
                    const kind = creationAttachmentKind(attachment);
                    counts[kind] += 1;
                    return counts;
                },
                { image: 0, video: 0, audio: 0, file: 0 },
            ),
        [props.attachments],
    );
    const visibleAttachments = useMemo(() => (referenceFilter === "all" ? props.attachments : props.attachments.filter((attachment) => creationAttachmentKind(attachment) === referenceFilter)), [props.attachments, referenceFilter]);
    const imageSettingsSupported = props.imageProfile.size.parameter !== "none" || props.imageProfile.quality.supported || imageBatchLimit > 1;
    const updateTrackScrollState = useCallback(() => {
        const track = attachmentTrackRef.current;
        if (!track) return;
        setTrackState((current) => ({
            ...current,
            canScrollLeft: track.scrollLeft > 1,
            canScrollRight: track.scrollLeft + track.clientWidth < track.scrollWidth - 1,
        }));
    }, []);
    const setReferencePanelExpanded = useCallback((isExpanded: boolean) => {
        setTrackState((current) => ({ ...current, isExpanded }));
        if (!isExpanded) setReferenceFilter("all");
    }, []);
    const updateControlsScroll = useCallback(() => {
        const element = controlsScrollRef.current;
        if (!element) {
            setControlsCanScrollRight(false);
            return;
        }
        setControlsCanScrollRight(element.scrollWidth - element.scrollLeft - element.clientWidth > 6);
    }, []);
    useEffect(() => {
        updateControlsScroll();
        const element = controlsScrollRef.current;
        if (!element || typeof ResizeObserver === "undefined") return;
        const observer = new ResizeObserver(updateControlsScroll);
        observer.observe(element);
        return () => observer.disconnect();
    }, [updateControlsScroll, props.mode, props.model, props.selectedSkillIds?.length, props.textThinkingLevels.length, videoRefMode]);
    const scrollControlsRight = () => {
        controlsScrollRef.current?.scrollBy({ left: 180, behavior: "smooth" });
    };
    const swapVideoFrames = () => {
        const imageIndices = props.attachments.flatMap((item, index) => (creationAttachmentKind(item) === "image" ? [index] : []));
        if (imageIndices.length < 2) return;
        const next = [...props.attachments];
        const [firstIdx, secondIdx] = imageIndices;
        [next[firstIdx], next[secondIdx]] = [next[secondIdx], next[firstIdx]];
        props.onReorderAttachments(next);
    };
    const insertMentionTrigger = () => {
        props.onPromptFocus();
        if (mentionActionsRef.current) {
            mentionActionsRef.current.openReferencePicker();
            return;
        }
        const needsSpace = props.prompt.length > 0 && !/\s$/.test(props.prompt);
        props.setPrompt(`${props.prompt}${needsSpace ? " " : ""}@`);
        window.requestAnimationFrame(() => props.composerFocusRef.current?.focus());
    };
    useEffect(() => {
        const hadAttachments = previousAttachmentCountRef.current > 0;
        if (!props.attachments.length) setReferencePanelExpanded(false);
        else if (!hadAttachments) setReferencePanelExpanded(true);
        previousAttachmentCountRef.current = props.attachments.length;
        updateTrackScrollState();
    }, [props.attachments.length, setReferencePanelExpanded, updateTrackScrollState]);
    useEffect(() => {
        const query = window.matchMedia("(hover: hover) and (pointer: fine)");
        const update = () => setCanDragReferences(query.matches);
        update();
        query.addEventListener("change", update);
        return () => query.removeEventListener("change", update);
    }, []);
    useEffect(() => {
        const frame = window.requestAnimationFrame(updateTrackScrollState);
        return () => window.cancelAnimationFrame(frame);
    }, [referenceFilter, trackState.isExpanded, updateTrackScrollState, visibleAttachments.length]);
    const beginCardDrag = (event: PointerEvent<HTMLElement>) => {
        if (event.button !== 0 || interactionBusy || !trackState.isExpanded) return;
        if ((event.target as HTMLElement).closest(".creation-reference-card-remove")) return;
        cardDragRef.current = { startX: event.clientX, startY: event.clientY, moved: false };
    };
    const endCardDrag = (event: PointerEvent<HTMLElement>) => {
        const drag = cardDragRef.current;
        if (!drag) return;
        cardDragRef.current = null;
        if (drag.moved) {
            suppressAttachmentClickRef.current = true;
            window.setTimeout(() => {
                suppressAttachmentClickRef.current = false;
            }, 0);
        }
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
        setTrackState((current) => ({ ...current, isDragging: false }));
    };
    const moveCardDrag = (event: PointerEvent<HTMLElement>) => {
        const drag = cardDragRef.current;
        if (!drag || drag.moved) return;
        if (Math.hypot(event.clientX - drag.startX, event.clientY - drag.startY) <= 4) return;
        drag.moved = true;
        setTrackState((current) => ({ ...current, isDragging: true, isExpanded: true }));
    };
    const previewAttachment = (type: "image" | "video", url: string, storageKey?: string) => {
        if (suppressAttachmentClickRef.current || cardDragRef.current?.moved) return;
        setPreviewType(type);
        setPreviewStorageKey(storageKey);
        setPreviewUrl(url);
    };
    const reorderVisibleAttachments = useCallback(
        (next: CreationAttachment[]) => {
            if (referenceFilter === "all") {
                props.onReorderAttachments(next);
                return;
            }
            const visibleIds = new Set(visibleAttachments.map((attachment) => attachment.id));
            const reordered = [...next];
            props.onReorderAttachments(props.attachments.map((attachment) => (visibleIds.has(attachment.id) ? reordered.shift() || attachment : attachment)));
        },
        [props.attachments, props.onReorderAttachments, referenceFilter, visibleAttachments],
    );
    useEffect(() => {
        if (!canOptimizePrompt) setPromptOptimizerOpen(false);
    }, [canOptimizePrompt]);

    const scrollAttachmentTrack = (direction: -1 | 1) => {
        const track = attachmentTrackRef.current;
        if (!track) return;
        track.scrollBy({ left: direction * Math.max(track.clientWidth * 0.72, 120), behavior: "smooth" });
        window.setTimeout(updateTrackScrollState, 180);
    };
    const imageReferenceAtPoint = (x: number, y: number) => {
        for (const element of document.elementsFromPoint(x, y)) {
            const chip = element.closest<HTMLElement>("[data-mention-reference-id]");
            const referenceId = chip?.dataset.mentionReferenceId;
            const reference = referenceId ? props.references.find((item) => item.id === referenceId) : undefined;
            if (reference?.kind === "image" && reference.attachmentId) return reference;
        }
        return undefined;
    };
    // 首页空态嵌在 CreationModeCard 里：外框、投影和悬停描边由卡片统一提供。指针高光也关掉，
    // 否则高光停在页签下沿，会把选中页签和内容面切成两块。
    const embedded = props.variant === "empty";
    const studio = embedded && props.studio;
    const voice = <VoiceRecordingButton className="creation-voice-trigger" disabled={interactionBusy} onTranscribed={(text) => props.setPrompt(props.prompt.trim() ? `${props.prompt} ${text}` : text)} />;
    const clearButton =
        props.prompt.trim() || props.attachments.length || props.selectedSkillIds?.length ? (
            <Tooltip title="清空提示词和参考内容">
                <button type="button" className="creation-chat-control is-clear is-icon-only" onClick={props.onClearComposer} disabled={interactionBusy} aria-label="清空提示词和参考内容">
                    <Trash2 />
                </button>
            </Tooltip>
        ) : null;
    const surface = (
        <SpotlightSurface
            className={`creation-chat-composer creation-jm is-${props.variant}${referenceDragOver ? " is-reference-drag-over" : ""}`}
            contentClassName="contents"
            spotlightColor={embedded ? "transparent" : "color-mix(in srgb, var(--user-ink) 12%, transparent)"}
            spotlightRadius={280}
            onDragOver={(event) => {
                if (!hasCreationReferenceDrop(event.dataTransfer)) return;
                if (event.defaultPrevented) {
                    setReferenceDragOver(false);
                    return;
                }
                event.preventDefault();
                event.dataTransfer.dropEffect = interactionBusy ? "none" : "copy";
                setReferenceDragOver(!interactionBusy);
            }}
            onDragLeave={(event) => {
                if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) setReferenceDragOver(false);
            }}
            onDrop={(event) => {
                setReferenceDragOver(false);
                // 引用标签已处理的文件替换不能再追加一遍。
                if (event.defaultPrevented || !hasCreationReferenceDrop(event.dataTransfer)) return;
                event.preventDefault();
                event.stopPropagation();
                if (interactionBusy) return;
                const drop = readCreationReferenceDrop(event.dataTransfer);
                if (drop) props.onReferenceDrop(drop);
            }}
        >
            {referenceDragOver || props.referenceDropBusy ? (
                <div className="creation-reference-drop-hint" role="status">
                    {props.referenceDropBusy ? "正在添加参考图…" : "松开添加参考图"}
                </div>
            ) : null}
            <div className="creation-chat-writing-surface">
                <div className="creation-jimeng-upper">
                    {props.mode === "video" || props.mode === "image" || (props.mode === "text" && referencesSupported) ? (
                        <CreationReferenceSlotZone
                            mode={props.mode}
                            videoRefMode={videoRefMode}
                            attachments={props.attachments}
                            canAddMore
                            disabled={interactionBusy}
                            onOpenLibrary={props.onOpenLibrary}
                            onRemoveAttachment={props.onRemoveAttachment}
                            onClearAttachments={props.onClearAttachments}
                            onSwapFrames={swapVideoFrames}
                            onDropSlotFiles={props.onDropSlotFiles}
                            onPreviewAttachment={previewAttachment}
                        />
                    ) : null}
                    {clearButton ? <div className="creation-jm-clear">{clearButton}</div> : null}
                    <div className="creation-chat-editor min-w-0 flex-1">
                        {props.editingMessageActive ? (
                            <div className="creation-jm-edit-banner" role="status">
                                <span>正在编辑历史消息，发送后将回退到此条并重新生成</span>
                                {props.onCancelEdit ? (
                                    <button type="button" onClick={props.onCancelEdit} disabled={interactionBusy}>
                                        取消编辑
                                    </button>
                                ) : null}
                            </div>
                        ) : null}
                        {props.canUseSkills && props.selectedSkills?.length && props.onRemoveSkill ? (
                            <CreationSelectedSkillsBar skills={props.selectedSkills} disabled={interactionBusy} onRemove={props.onRemoveSkill} onOpen={props.onOpenSkills} />
                        ) : null}
                        <div className="creation-chat-editor-input" style={props.variant === "empty" ? { height: promptHeight } : undefined}>
                        <CanvasResourceMentionTextarea
                            ref={props.composerFocusRef}
                            actionsRef={mentionActionsRef}
                            value={props.prompt}
                            references={props.references}
                            includeAssetLibrary={!workspaceTeamId}
                            mentionMenuWidth={640}
                            mentionMenuLabels={{ connected: t("create.references.currentTitle") }}
                            sendOnEnter
                            onFocus={props.onPromptFocus}
                            onChange={props.setPrompt}
                            onSubmit={props.onSubmit}
                            onContentSizeChange={props.variant === "empty" ? handlePromptContentSizeChange : undefined}
                            containerClassName={`creation-chat-mention-container${props.variant === "empty" ? " h-full" : ""}`}
                            className="creation-chat-mention-editor creation-scrollbar"
                            style={{ color: "var(--creation-text)" }}
                            placeholder={props.placeholderOverride || (props.variant === "empty" ? emptyPlaceholder : placeholder)}
                            aria-label="创作提示词，可使用 @ 引用当前参考内容或技能；回车发送，Shift+回车换行"
                            spellCheck
                            disabled={interactionBusy}
                            activeDropReferenceId={dropTargetReferenceId}
                            onReferenceFilesDrop={(reference, files) => {
                                const target = props.references.find((item) => item.id === reference.id);
                                if (target?.attachmentId) props.onReplaceReferenceFiles(target.attachmentId, files);
                            }}
                        />
                    </div>
                    </div>
                </div>
                {props.referenceError ? (
                    <div className="creation-jm-ref-warning" role="alert">
                        <AlertCircle className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>{props.referenceError}</span>
                    </div>
                ) : null}
            </div>
            <footer className="creation-chat-dock creation-jimeng-dock">
                <div className="creation-dock-controls-wrap">
                    <div ref={controlsScrollRef} className="creation-chat-controls creation-jimeng-controls" onScroll={updateControlsScroll}>
                        {!workspaceTeamId ? <CreationModeDropdown mode={props.mode} disabled={interactionBusy} onModeChange={props.onModeChange} onAgentSelect={props.onAgentSelect} /> : null}
                        <CreationModelPicker config={props.config} value={props.model} onChange={props.onModelChange} mode={props.mode} requirements={props.modelRequirements} />
                        {props.mode === "video" ? <VideoReferenceModePicker value={videoRefMode} disabled={interactionBusy} onChange={setVideoRefMode} /> : null}
                        {props.mode === "video" ? (
                            <VideoSettingsMenu profile={props.videoProfile} ratio={props.ratio} onRatioChange={props.setRatio} videoQuality={props.videoQuality} onVideoQualityChange={props.setVideoQuality} />
                        ) : props.mode === "image" && imageSettingsSupported ? (
                            <>
                                <GenerationSettingsMenu {...props} />
                                {imageBatchLimit > 1 ? <ImageCountMenu count={props.count} limit={imageBatchLimit} disabled={interactionBusy} onChange={props.setCount} /> : null}
                            </>
                        ) : null}
                        {props.mode === "video" ? <VideoDurationMenu profile={props.videoProfile} seconds={props.seconds} onChange={props.setSeconds} /> : null}
                        {props.canUseSkills && props.onOpenSkills ? (
                            <Tooltip title={props.selectedSkillIds?.length ? `已挂载 ${props.selectedSkillIds.length} 个创作技能` : "选择技能辅助对话与提示词创作"}>
                                <button
                                    type="button"
                                    className="creation-chat-control"
                                    aria-label="选择创作技能"
                                    aria-pressed={Boolean(props.selectedSkillIds?.length)}
                                    disabled={interactionBusy}
                                    onClick={props.onOpenSkills}
                                >
                                    <Blocks aria-hidden="true" />
                                    <span className="creation-jm-collapsible">技能</span>
                                    {props.selectedSkillIds?.length ? <span className="creation-jm-count">{props.selectedSkillIds.length}</span> : null}
                                </button>
                            </Tooltip>
                        ) : null}
                        {props.mode === "text" ? (
                            <>
                                <Tooltip title={interactionBusy ? "生成中，此开关将在下次发送时生效" : props.textStreaming ? "流式输出已开启（逐字吐出）" : "流式输出已关闭（点击开启）"}>
                                    <button type="button" className="creation-chat-control is-stream-toggle" aria-pressed={props.textStreaming} disabled={interactionBusy} onClick={() => props.setTextStreaming(!props.textStreaming)}>
                                        <Waves />
                                        <span className="creation-jm-collapsible">流式</span>
                                        <span className="creation-jm-stream-dot" aria-hidden="true" />
                                    </button>
                                </Tooltip>
                                <ThinkingControl levels={props.textThinkingLevels} value={props.textThinkingRequest} resolvedLevel={props.textThinkingLevel} onChange={props.setTextThinkingLevel} disabled={interactionBusy} />
                            </>
                        ) : null}
                        {canOptimizePrompt ? (
                            <Tooltip title="用 AI 优化提示词">
                                <button type="button" className="creation-chat-control" onClick={() => setPromptOptimizerOpen(true)} aria-label="优化提示词" aria-expanded={promptOptimizerOpen} aria-haspopup="dialog">
                                    <PenLine />
                                    <span>优化</span>
                                </button>
                            </Tooltip>
                        ) : null}
                        <Tooltip title="输入 @ 引用参考素材或技能">
                            <button type="button" className="creation-chat-control is-icon-only" disabled={interactionBusy} aria-label="输入 @ 引用素材或技能" onClick={insertMentionTrigger}>
                                <AtSign aria-hidden="true" />
                            </button>
                        </Tooltip>
                    </div>
                    {controlsCanScrollRight ? (
                        <button type="button" className="creation-dock-scroll-next" aria-label="查看更多工具" onClick={scrollControlsRight}>
                            <ChevronRight className="size-3.5" aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
                <div className="creation-jimeng-right-cluster">
                    {studio && studio.history}
                    <VoiceRecordingButton className="creation-voice-trigger" disabled={interactionBusy} onTranscribed={(text) => props.setPrompt(props.prompt.trim() ? `${props.prompt} ${text}` : text)} />
                    {showCost ? (
                        <span className="creation-jimeng-cost" title={routeQuote ? modelQuoteDescription(routeQuote) : undefined}>
                            <CreditSymbol />
                            <span>{routeQuote?.estimated ? `预估 ${formattedCredits}` : formattedCredits}</span>
                        </span>
                    ) : null}
                    <Tooltip title={props.referenceError || settingsError || (!canSubmit && !interactionBusy ? "输入创作想法后即可生成" : actionLabel)}>
                        <Button
                            type="text"
                            className={`creation-submit creation-jimeng-submit${canSubmit ? " is-ready" : ""}`}
                            disabled={interactionBusy || !canSubmit}
                            style={{ position: "relative" } as CSSProperties}
                            onClick={interactionBusy ? undefined : props.onSubmit}
                            aria-label={actionLabel}
                        >
                            {showWorkingGlow ? <WorkingGlow active color="var(--creation-text)" radius="999px" /> : null}
                            <span className="creation-jimeng-submit-icon" aria-hidden="true">
                                {showWorkingSpinner ? <LoaderCircle className="size-4 animate-spin" /> : <ArrowUp className="size-4" />}
                            </span>
                        </Button>
                    </Tooltip>
                </div>
            </footer>
            {props.mode === "image" || props.mode === "video" ? (
                <MediaSettingsNotice
                    config={{ ...props.config, model: props.model }}
                    capability={props.mode}
                    onChange={(field, value) => {
                        if (field === "size") props.setRatio(value);
                        else if (field === "quality") props.setQuality(value);
                        else if (field === "imageResolution") props.setImageResolution(value);
                        else if (field === "imageParameters") props.setImageParameters(value);
                        else if (field === "count") props.setCount(value);
                        else if (field === "videoSeconds") props.setSeconds(value);
                        else if (field === "vquality") props.setVideoQuality(value);
                    }}
                />
            ) : null}
            <CreationMediaPreviewModal
                url={previewUrl}
                storageKey={previewStorageKey}
                type={previewType}
                onClose={() => {
                    setPreviewUrl("");
                    setPreviewStorageKey(undefined);
                }}
            />
        </SpotlightSurface>
    );
    const composer = embedded ? (
        surface
    ) : (
        <div className="creation-composer-shell">
            <div className="creation-composer-shell-inner">{surface}</div>
        </div>
    );

    if (!promptOptimizerOpen) return composer;

    return (
        <Suspense fallback={composer}>
            <CanvasPromptOptimizerDrawer
                open={promptOptimizerOpen}
                prompt={props.prompt}
                generationMode={props.mode === "video" ? "video" : "image"}
                targetModel={modelOptionName(props.model) || props.model}
                targetProtocol={priceChannel.modelCosts?.find((item) => item.model === modelOptionName(props.model))?.protocol || priceChannel.interfaceType}
                config={props.config}
                optimizerModel={props.config.textModel}
                references={optimizerReferences}
                provider={props.promptOptimizerProvider}
                onClose={() => setPromptOptimizerOpen(false)}
                onApply={props.setPrompt}
            >
                {composer}
            </CanvasPromptOptimizerDrawer>
        </Suspense>
    );
}

const creationModeItems: { mode: CreationMode; icon: ReactNode; label: string }[] = [
    { mode: "video", icon: <Film />, label: "视频" },
    { mode: "image", icon: <ImageIcon />, label: "图片" },
    { mode: "text", icon: <MessageSquareText />, label: "文本" },
];

type CreationModeKey = CreationMode | "agent";

const homeModeOptions: { mode: CreationModeKey; icon: ReactNode; label: string }[] = workspaceTeamId ? creationModeItems.filter((item) => item.mode === "text") : [...creationModeItems, { mode: "agent", icon: <Orbit />, label: "Agent" }];

export function StudioModePicker({ active, onChange }: { active: CreationModeKey; onChange: (next: CreationModeKey) => void }) {
    const current = homeModeOptions.find((item) => item.mode === active)!;
    return (
        <Dropdown
            trigger={["click"]}
            placement="bottomLeft"
            classNames={{ root: "creation-mode-dropdown" }}
            menu={{
                selectable: true,
                selectedKeys: [active],
                items: homeModeOptions.map(({ mode, label, icon }) => ({
                    key: mode,
                    label,
                    icon,
                    onClick: () => {
                        if (mode !== active) onChange(mode);
                    },
                })),
            }}
        >
            <button type="button" aria-haspopup="menu" aria-label={`创作模式：${current.label}`} className="creation-chat-control studio-mode-picker">
                {current.icon}
                <span>{current.label}</span>
                <ChevronDown aria-hidden />
            </button>
        </Dropdown>
    );
}

export function CreationModeCard({
    headerAction,
    children,
}: {
    mode: CreationMode;
    agentActive: boolean;
    onModeChange: (mode: CreationMode) => void;
    onAgentSelect: () => void;
    headerAction?: ReactNode;
    children: ReactNode;
}) {
    return (
        <>
            {headerAction ? <div className="creation-mode-card-head">{headerAction}</div> : null}
            <div className="creation-mode-card">
                <div className="creation-mode-card-inner">
                    <div className="creation-mode-panel">{children}</div>
                </div>
            </div>
        </>
    );
}

function CreationModeTabs({ mode, onModeChange, orientation = "horizontal" }: { mode: CreationMode; onModeChange: (mode: CreationMode) => void; orientation?: "horizontal" | "vertical" }) {
    const reducedMotion = useReducedMotion();
    const indicator = (pressed: boolean) => (pressed ? <motion.span layoutId={`creation-mode-indicator-${orientation}`} className="creation-mode-indicator" aria-hidden transition={reducedMotion ? { duration: 0 } : aceternityMotion.spring.dock} /> : null);
    return (
        <LayoutGroup id={`creation-mode-tabs-${orientation}`}>
            <div className="creation-mode-tabs" role="group" aria-label="创作模式" data-active-mode={mode} data-orientation={orientation} style={{ gridTemplateColumns: orientation === "vertical" ? "minmax(0, 1fr)" : "repeat(3, minmax(0, 1fr))" }}>
                {creationModeItems.map((item) => (
                    <button key={item.mode} type="button" className="creation-mode-button" data-mode={item.mode} aria-pressed={item.mode === mode} aria-label={`${item.label}生成`} onClick={() => onModeChange(item.mode)}>
                        {indicator(item.mode === mode)}
                        {item.icon}
                        <span>{item.label}</span>
                    </button>
                ))}
            </div>
        </LayoutGroup>
    );
}

function ModePicker({ mode, onModeChange }: { mode: CreationMode; onModeChange: (mode: CreationMode) => void }) {
    return <CreationModeTabs mode={mode} onModeChange={onModeChange} />;
}

function GenerationSettingsMenu(props: ComposerProps) {
    const [open, setOpen] = useState(false);
    // 张数上限与发送时的实际单数保持一致。
    const imageBatchLimit = Math.min(15, useGenerationBatchLimit());
    const activeQualityOptions = props.imageProfile.quality.values.map((value) => qualityOptions.find((item) => item.value === value) || { value, label: imageQualityLabel(value), description: "模型支持的质量/分辨率" });
    const qualityLabel = activeQualityOptions.find((item) => item.value === props.quality)?.label || qualityOptions.find((item) => item.value === props.quality)?.label || props.quality || "自动";
    // 尺寸/比例/分辨率选项取同显示名分组内全部模型的并集，路由模型只决定发送参数。
    const mergedProfile = mergedImageCapabilityConfig(props.config, props.model || props.config.imageModel);
    const usesImageResolutionPicker = props.mode === "image" && supportsImageResolutionPresets(mergedProfile.size);
    const imageResolutionOptions = usesImageResolutionPicker ? buildImageResolutionOptions(mergedProfile.size.values) : [];
    const referenceImageSize = props.mode === "image" && mergedProfile.size.allowCustom ? props.referenceImageSize : undefined;
    const referenceImageSizeValue = referenceImageSize ? String(referenceImageSize.width) + "x" + String(referenceImageSize.height) : "";
    const referenceImageSizeLabel = referenceImageSize ? String(referenceImageSize.width) + " × " + String(referenceImageSize.height) : "";
    const referenceImageSizeSelected = Boolean(referenceImageSizeValue && props.ratio === referenceImageSizeValue);
    const selectReferenceImageSize = () => {
        if (!referenceImageSizeValue) return;
        props.setRatio(referenceImageSizeValue);
    };
    const imageSummary = [
        ...(mergedProfile.size.parameter !== "none" ? [referenceImageSizeSelected ? referenceImageSizeLabel : usesImageResolutionPicker ? formatImageResolutionSize(props.ratio, imageResolutionOptions) : props.ratio] : []),
        ...(props.imageProfile.quality.supported ? [qualityLabel] : []),
    ].join(" · ");
    const summary = imageSummary || "尺寸";
    const transparentOn = props.config.transparentBackground === "true";
    const panel =
        props.mode === "image" && props.imageProfile.parameters ? (
            <div className="creation-parameter-menu max-h-[65vh] overflow-y-auto">
                <ImageParameterFields
                    profile={props.imageProfile}
                    countLimit={imageBatchLimit}
                    config={{ size: props.ratio, quality: props.quality, imageResolution: props.imageResolution, imageParameters: props.imageParameters, count: props.count, transparentBackground: props.config.transparentBackground }}
                    onChange={(key, value) => {
                        const setters = {
                            size: props.setRatio,
                            quality: props.setQuality,
                            imageResolution: props.setImageResolution,
                            imageParameters: props.setImageParameters,
                            count: props.setCount,
                            transparentBackground: props.setTransparentBackground,
                        };
                        setters[key](value);
                    }}
                />
            </div>
        ) : (
            <div className="creation-parameter-menu">
                {
                    <ImageSizePicker
                        profile={mergedProfile}
                        size={props.ratio}
                        quality={props.quality}
                        imageResolution={props.imageResolution}
                        onChange={(size, quality, resolution) => {
                            props.setRatio(size);
                            if (quality) props.setQuality(quality);
                            if (resolution) props.setImageResolution(resolution);
                        }}
                    />
                }
                {props.mode === "image" && referenceImageSizeValue ? (
                    <button type="button" className="creation-custom-trigger" onClick={selectReferenceImageSize}>
                        使用参考图尺寸 · {referenceImageSizeLabel}
                    </button>
                ) : null}
                {props.imageProfile.quality.supported && !imageResolutionUsesQuality(mergedProfile) ? (
                    <ParameterSettingSection title={activeQualityOptions.some((item) => item.value === "1k" || item.value === "2k") ? "分辨率" : "图片质量"} value={qualityLabel}>
                        <div className="creation-choice-grid is-quality">
                            {activeQualityOptions.map((option) => (
                                <button key={option.value} type="button" aria-pressed={option.value === props.quality} className={option.value === props.quality ? "is-selected" : ""} onClick={() => props.setQuality(option.value)}>
                                    <span>{option.label}</span>
                                    <small>{option.description}</small>
                                </button>
                            ))}
                        </div>
                    </ParameterSettingSection>
                ) : null}
                <ParameterSettingSection title="背景" value={transparentOn ? "透明背景" : "自动"}>
                    <div className="creation-choice-grid is-quality">
                        <button type="button" aria-pressed={!transparentOn} className={!transparentOn ? "is-selected" : ""} onClick={() => props.setTransparentBackground("false")}>
                            <span>自动</span>
                        </button>
                        <button type="button" aria-pressed={transparentOn} className={transparentOn ? "is-selected" : ""} onClick={() => props.setTransparentBackground("true")}>
                            <span>透明背景</span>
                        </button>
                    </div>
                </ParameterSettingSection>
            </div>
        );
    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topLeft"
            arrow={false}
            classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={panel}
        >
            <button type="button" className="creation-chat-control is-settings" aria-label={`生成设置：${summary}`}>
                <SlidersHorizontal />
                <span>{summary}</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}

function ImageCountMenu({ count, limit, disabled, onChange }: { count: string; limit: number; disabled?: boolean; onChange: (value: string) => void }) {
    const [open, setOpen] = useState(false);
    const current = String(Math.max(1, Math.min(limit, Math.floor(Number(count)) || 1)));
    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topLeft"
            arrow={false}
            classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={
                <div className="creation-parameter-menu">
                    <ParameterSettingSection title="生成张数" value={`${current} 张`}>
                        <div className="creation-parameter-content">
                            <div className="creation-choice-grid is-count">
                                {countOptions
                                    .filter((option) => Number(option) <= limit)
                                    .map((option) => (
                                        <button
                                            key={option}
                                            type="button"
                                            aria-pressed={option === current}
                                            className={option === current ? "is-selected" : ""}
                                            onClick={() => {
                                                onChange(option);
                                                setOpen(false);
                                            }}
                                        >
                                            {option}
                                        </button>
                                    ))}
                            </div>
                            <label className="creation-custom-value">
                                <span>自定义</span>
                                <input
                                    inputMode="numeric"
                                    pattern="[0-9]*"
                                    value={current}
                                    onChange={(event) => onChange(String(Math.max(1, Math.min(limit, Number(event.target.value) || 1))))}
                                    aria-label={`生成张数，范围 1 到 ${limit}`}
                                />
                                <em>张</em>
                            </label>
                        </div>
                    </ParameterSettingSection>
                </div>
            }
        >
            <button type="button" className="creation-chat-control" disabled={disabled} aria-label={`生成张数：${current}张`} aria-expanded={open}>
                <Copy className="size-3.5" aria-hidden="true" />
                <span>{current}张</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}

const THINKING_MENU_META: Record<ThinkingRequest, { label: string; description: string }> = {
    auto: { label: "默认", description: "跟随模型默认思考策略" },
    off: { label: "关闭", description: "不启用深度思考，最快响应" },
    minimal: { label: "极低", description: "极轻量推理，几乎无额外延迟" },
    low: { label: "低", description: "轻量思考，适合常规对话" },
    medium: { label: "中", description: "速度与推理深度均衡" },
    high: { label: "高", description: "深入分析，适合复杂任务" },
    deep: { label: "极高", description: "充分推演，高难度推理优先" },
    max: { label: "最高", description: "最大推理预算，极限思考深度" },
};

// Codex / Claude 桌面端风格的离散思考深度菜单：清晰列出低/中/高/极高/最高，点选即生效。
function ThinkingControl({ levels, value, resolvedLevel, onChange, disabled }: { levels: ThinkingLevel[]; value: ThinkingRequest; resolvedLevel: ThinkingLevel | ""; onChange: (value: ThinkingRequest) => void; disabled: boolean }) {
    const [open, setOpen] = useState(false);
    if (!levels.length) return null;
    const isLegacyToggleOnly = levels.length === 2 && levels[0] === "off" && levels[1] === "medium";
    const effectiveLevels: ThinkingLevel[] = isLegacyToggleOnly ? [...THINKING_LEVELS] : levels;
    const options: ThinkingRequest[] = ["auto"];
    if (effectiveLevels.includes("off")) options.push("off");
    if (effectiveLevels.includes("minimal")) options.push("minimal");
    if (effectiveLevels.includes("low")) options.push("low");
    if (effectiveLevels.includes("medium")) options.push("medium");
    if (effectiveLevels.includes("high")) options.push("high");
    if (effectiveLevels.includes("high") || effectiveLevels.includes("max")) options.push("deep");
    if (effectiveLevels.includes("max")) options.push("max");

    const currentRequest: ThinkingRequest = value || "auto";
    const active = currentRequest !== "auto" && currentRequest !== "off";
    const label = THINKING_MENU_META[currentRequest]?.label || (resolvedLevel ? THINKING_MENU_META[resolvedLevel]?.label : "") || "默认";

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topLeft"
            arrow={false}
            classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={
                <div className="creation-jimeng-mode-menu creation-thinking-menu" role="menu" aria-label="选择思考深度">
                    <div className="creation-thinking-menu-head">
                        <span>思考深度</span>
                        <small>{label}</small>
                    </div>
                    {options.map((option) => {
                        const meta = THINKING_MENU_META[option];
                        const selected = option === currentRequest;
                        return (
                            <button
                                key={option}
                                type="button"
                                role="menuitemradio"
                                aria-checked={selected}
                                disabled={disabled}
                                className={`creation-jimeng-mode-option${selected ? " is-active" : ""}`}
                                onClick={() => {
                                    onChange(option);
                                    setOpen(false);
                                }}
                            >
                                <span className="creation-jimeng-mode-option-body">
                                    <strong>{meta.label}</strong>
                                    <small>{meta.description}</small>
                                </span>
                                {selected ? <Check className="size-3.5 shrink-0" aria-hidden="true" /> : null}
                            </button>
                        );
                    })}
                </div>
            }
        >
            <button type="button" className="creation-chat-control" aria-pressed={Boolean(active)} disabled={disabled} aria-label={`思考深度：${label}`} aria-expanded={open}>
                <Sparkles className="size-3.5" aria-hidden="true" />
                <span>思考 · {label}</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}
