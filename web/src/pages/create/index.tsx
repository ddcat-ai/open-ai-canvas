import { workspacePath, workspaceTeamId } from "@/lib/workspace-routes";
import { captureSkillLibraryAccess, hasSkillLibraryAccess, isSkillLibraryAccessCurrent, useSkillLibraryAccess } from "@/lib/skill-access";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { App, Button, Spin } from "antd";
import { Tooltip } from "@/components/ui/base/tooltip";
import { History, Link2, Maximize2, PanelsTopLeft, PenLine, WandSparkles } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { mediaParseQuery } from "@/services/api/media-parse";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";

import type { AssetLibraryPickerItem } from "@/components/assets/asset-library-picker-modal";
import { PersonalSpaceCreditOverview } from "@/components/layout/team-space-directory";
import { generationErrorCode, generationErrorMessage } from "@/lib/generation-error";
import { creationMessageMayHaveExternalVideoResult } from "@/lib/creation-message-recovery";
import { useGenerationBatchLimit } from "@/lib/generation-batch-limit";
import { isGenerationCostUncertainError } from "@/lib/canvas/canvas-generation-batch";
import { imageParameterRequest } from "@/lib/image-parameters";
import { creationResultAssetIds, creationResultStorageKeysForMessage } from "@/lib/canvas/canvas-asset-handoff";
import { captureUserSession, getActiveUserScope, isUserSessionInvalidated } from "@/lib/user-scope";
import { continueCreationConversationOnCanvas } from "@/services/creation-canvas-conversation";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { useExternalAssetSources } from "@/hooks/use-external-asset-sources";
import { LEGACY_TEXT_THINKING_CONFIG, isThinkingLevel, resolveThinkingLevel, thinkingLevelsFor, type ThinkingLevel, type ThinkingRequest } from "@/lib/text-thinking";
import { modelCapabilityConfigFor, normalizeVideoValue, videoDurationAllowed, videoDurationOptions } from "@/lib/model-capabilities";
import { preserveImageSettings as normalizeImageValue, mediaSettingIssues } from "@/lib/media-settings";
import { inferVideoOperation, modelGroupReferenceLimits, resolveCompatibleModel, mergedImageCapabilityConfig, resolveModelVideoBooleanOptions, type ModelRequirements } from "@/lib/model-selection";
import type { BackendGenerationResult } from "@/services/api/generation-task";
import type { Skill } from "@/services/api/skills";
import type { GenerationTask } from "@/services/api/task-center";
import { loadCreationConversations, pendingCreationTaskIds, removeCreationConversationSnapshot, sweepOrphanedCreationMessages, updateCreationConversationSnapshot } from "@/services/creation-conversation-store";
import { readCreationConversationSnapshot, writeCreationConversationSnapshot } from "@/services/creation-conversation-snapshot";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { creationHistoryAPI } from "@/services/api/creation-history";
import { CreationHistorySync, CREATION_HISTORY_SYNC_KEY, type HistorySyncStatus } from "@/services/creation-history-sync";
import { creationHistoryMedia, restoreHistoryMedia } from "@/services/creation-history-media";
import { resolveModelChannel, resolveModelRequestConfig, selectableModelsByCapability, useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { useCreationPreferencesStore } from "@/stores/use-creation-preferences-store";
import { useAssetStore } from "@/stores/use-asset-store";
import { loadAssetsForUse, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useThemePack } from "@/themes/use-theme-pack";
import { cn } from "@/lib/utils";
import { useUserStore } from "@/stores/use-user-store";
import type { PromptOptimizerProvider } from "@/lib/plugins/plugin-types";
import { promptOptimizerPlugin, PROMPT_OPTIMIZER_PLUGIN_ID } from "@/lib/plugins/builtin/prompt-optimizer";
import { createPluginHostContext } from "@/services/plugin-host";
import { usePluginStore } from "@/stores/use-plugin-store";
import {
    buildCreationMentionReferences,
    expandCreationPrompt,
    reconcileCreationAttachmentLimit,
    reconcileCreationAttachmentLimits,
    removeCreationReferenceTokens,
    replaceCreationAttachmentReference,
    selectedCreationReferences,
    type CreationReference,
} from "./creation-references";
import { creationAttachmentKind, creationFileAccepted, creationMediaAspectRatio, creationUploadAccept, removeCreationAttachment, splitCreationAttachments, type CreationAttachment } from "./creation-assets";
import { creationLibraryDisabledReason, creationLibrarySelectionToAttachments } from "./creation-library";
import { defaultCreationMode, modeLabels, type CreationConversation, type CreationMessage, type CreationMode, type CreationRetryContext, type CreationSettings, type CreationShotRailEntry, type CreationStatus } from "./creation-types";
import {
    attachCreationTaskContexts,
    completedCreationGenerationTask,
    conversationTimestamp,
    creationMessageNeedsResultSync,
    creationShotRail,
    creationVideoShotOrdinal,
    isImageAttachment,
    isVideoAttachment,
    materializeCreationTaskResults,
    newConversation,
    newMessage,
    reconcileCreationTaskMessages,
    type PersistedCreationTask,
} from "./creation-conversations";
import { CreationComposer, CreationEmptySuggest, CreationHistoryDrawer, CreationMessageView, CreationModeCard, CreationWorkspaceToolbar, StudioModePicker, creationAssetCategoryLabels } from "./creation-workspace";
import { CreationLandingTools, CreationPromptChoice, type LandingChange } from "./creation-landing-tools";
import "./creation-landing.css";
import { appendCreationReference, creationAttachmentFromResult, type CreationReferenceDrop } from "./creation-reference-drop";
import { declaredInspirationSources } from "@/lib/inspirations/catalog";
import { fillablePrompt } from "@/lib/inspirations/resolve";
import { CreationRecentCanvases } from "./creation-recent-canvases";
import { CreationAgentEntry } from "./creation-agent-entry";
import { CreationModeDropdown, type ReferenceSlotTarget } from "./creation-jimeng-slots";
import { CreationSkillModal } from "./creation-skill-picker";
import { CreationHistoryConflicts } from "./creation-history-conflicts";
import { createCreationSubmitGate } from "./creation-submit-gate";
import { useCreationConversationRoute } from "./use-creation-conversation-route";
import { creationVideoConfig, creationVideoSettings } from "./creation-generation-config";
import { trackSiteTrafficAction } from "@/services/site-traffic";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { getPublicHomeHallConfig } from "@/services/api/auth";
import type { HomeHallMode } from "@/stores/use-user-store";

const AssetLibraryPickerModal = lazy(() => import("@/components/assets/asset-library-picker-modal").then((module) => ({ default: module.AssetLibraryPickerModal })));
const InspirationHall = lazy(() => import("@/pages/inspirations"));
const DiscoverHall = lazy(() => import("@/pages/discover"));
const loadCreationRuntime = () => import("./creation-runtime");
const uploadCreationAsset = async (file: File) => (await loadCreationRuntime()).uploadCreationAsset(file);

// 仅保留当前登录会话中的首页输入。换号会更换 signal，附件不写入偏好或历史记录。
const landingDrafts = new WeakMap<AbortSignal, { conversationId: string; prompt: string; attachments: CreationAttachment[]; references: CreationReference[] }>();
type CreationRuntime = Awaited<ReturnType<typeof loadCreationRuntime>>;

const TEXT_STREAMING_PREF_KEY = "creation.composer.text-streaming";
// 思考档位按模型分别记住：{ [model]: level }。只存小型 UI 偏好。
const TEXT_THINKING_LEVELS_PREF_KEY = "creation.composer.text-thinking-levels";

function isStoredThinkingRequest(value: unknown): value is ThinkingRequest {
    return isThinkingLevel(value) || value === "deep";
}

function readThinkingLevelPrefs(): Record<string, ThinkingRequest> {
    try {
        const parsed = JSON.parse(window.localStorage.getItem(TEXT_THINKING_LEVELS_PREF_KEY) || "{}") as Record<string, unknown>;
        return Object.fromEntries(Object.entries(parsed).filter((entry): entry is [string, ThinkingRequest] => isStoredThinkingRequest(entry[1])));
    } catch {
        return {};
    }
}

function writeThinkingLevelPrefs(value: Record<string, ThinkingRequest>) {
    try {
        window.localStorage.setItem(TEXT_THINKING_LEVELS_PREF_KEY, JSON.stringify(value));
    } catch {
        // 存储不可用：仅当前会话生效
    }
}

function readComposerPref(key: string, fallback: boolean): boolean {
    try {
        const stored = window.localStorage.getItem(key);
        return stored === null ? fallback : stored === "1";
    } catch {
        return fallback;
    }
}
function writeComposerPref(key: string, value: boolean) {
    try {
        window.localStorage.setItem(key, value ? "1" : "0");
    } catch {
        // 存储不可用（隐私模式/禁用）：仅当前会话生效，忽略
    }
}

export default function CreatePage() {
    const { t } = useTranslation();
    const [agentMode, setAgentMode] = useState(false);
    const { message: toast, modal } = App.useApp();
    const navigate = useNavigate();
    const [openingCanvas, setOpeningCanvas] = useState(false);
    const openingCanvasRef = useRef(false);
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const themePack = useThemePack();
    const themeHomeHeading = themePack?.copy?.homeHeading;
    const studioHome = themePack?.homeLayout === "studio" && !workspaceTeamId;
    const [homeMode, setHomeMode] = useState<"generate" | "canvas">("generate");
    const landingHome = !workspaceTeamId && !themePack;
    const useBottomControls = landingHome || studioHome;
    const showCanvases = useBottomControls && homeMode === "canvas";
    const [pendingChange, setPendingChange] = useState<LandingChange | null>(null);
    const config = useEffectiveConfig();
    const composerPreferencesHydrated = useCreationPreferencesStore((state) => state.hydrated);
    const rememberMode = useCreationPreferencesStore((state) => state.rememberMode);
    const rememberImageSettings = useCreationPreferencesStore((state) => state.rememberImageSettings);
    const rememberVideoSettings = useCreationPreferencesStore((state) => state.rememberVideoSettings);
    const initialComposerPreferences = useCreationPreferencesStore.getState().preferences;
    const promptOptimizerInstallation = usePluginStore((state) => state.installations.find((item) => item.manifest.id === PROMPT_OPTIMIZER_PLUGIN_ID));
    const promptOptimizerEnabled = usePluginStore((state) => state.pluginStates[PROMPT_OPTIMIZER_PLUGIN_ID]?.effectiveEnabled ?? Boolean(state.installations.find((item) => item.manifest.id === PROMPT_OPTIMIZER_PLUGIN_ID)?.enabled));
    const promptOptimizerProvider = useMemo<PromptOptimizerProvider | null>(() => {
        if (!promptOptimizerEnabled || !promptOptimizerInstallation || !promptOptimizerPlugin.createPromptOptimizer) return null;
        return promptOptimizerPlugin.createPromptOptimizer(createPluginHostContext(promptOptimizerPlugin, promptOptimizerInstallation, config));
    }, [config, promptOptimizerEnabled, promptOptimizerInstallation]);
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const assets = useAssetStore((state) => state.assets);
    const addAsset = useAssetStore((state) => state.addAsset);
    const userId = useUserStore((state) => state.user?.id || null);
    const userSessionHydrated = useUserStore((state) => state.hydrated);
    // 一次可选张数按账号同时任务数，硬上限仍为 15；每张图仍拆成独立任务提交。
    const imageBatchLimit = Math.min(15, useGenerationBatchLimit());
    const activeConversationScope = getActiveUserScope();
    const initialConversationSnapshot = userSessionHydrated ? readCreationConversationSnapshot<CreationConversation>(activeConversationScope) : null;
    const [params] = useSearchParams();
    const requestedConversation = params.get("conversation");
    const draftSession = useMemo(() => {
        if (!landingHome || !userSessionHydrated || isUserSessionInvalidated()) return;
        const session = captureUserSession();
        return session.scope === activeConversationScope ? session.signal : undefined;
    }, [landingHome, userSessionHydrated, activeConversationScope]);
    const [initialDraft] = useState(() => {
        const draft = draftSession && landingDrafts.get(draftSession);
        if (!draft || (requestedConversation && requestedConversation !== draft.conversationId)) return;
        if (initialConversationSnapshot?.some((item) => item.id === draft.conversationId && !item.messages.length)) return draft;
    });
    const [conversations, setConversations] = useState<CreationConversation[]>(() => initialConversationSnapshot || []);
    const conversationsRef = useRef<CreationConversation[]>(initialConversationSnapshot || []);
    const [activeId, setActiveId] = useState(() => initialDraft?.conversationId || initialConversationSnapshot?.[0]?.id || "");
    const activeIdRef = useRef(activeId);
    useEffect(() => {
        setPendingChange(null);
    }, [activeConversationScope, activeId]);
    const [hydrated, setHydrated] = useState(() => Boolean(initialConversationSnapshot?.length));
    const [conversationStorageReady, setConversationStorageReady] = useState(false);
    const [conversationStorageError, setConversationStorageError] = useState("");
    const [conversationLoadAttempt, setConversationLoadAttempt] = useState(0);
    const historySessionRef = useRef<CreationHistorySync | null>(null);
    const historyTimerRef = useRef<number | null>(null);
    const remoteHistorySnapshots = useRef(new WeakSet<CreationConversation[]>());
    const [historySync, setHistorySync] = useState<HistorySyncStatus>({ phase: "local" });
    const storeInspirationSourcesVisible = useUserStore((state) => state.features.inspirationSourcesVisible);
    const storeHomeHallMode = useUserStore((state) => state.features.homeHallMode);
    const [publicHomeHall, setPublicHomeHall] = useState<{ homeHallMode: HomeHallMode; inspirationSourcesVisible: boolean } | null>(null);
    const [bothActiveHall, setBothActiveHall] = useState<"discover" | "inspirations">("discover");

    useEffect(() => {
        if (workspaceTeamId || userId) {
            setPublicHomeHall(null);
            return;
        }
        let active = true;
        void getPublicHomeHallConfig()
            .then((res) => {
                if (active) setPublicHomeHall(res);
            })
            .catch(() => {
                // 保持默认配置兜底
            });
        return () => {
            active = false;
        };
    }, [userId]);

    const effectiveHomeHallMode: HomeHallMode = userId ? storeHomeHallMode : publicHomeHall?.homeHallMode || storeHomeHallMode;
    const inspirationSourcesVisible = userId ? storeInspirationSourcesVisible : (publicHomeHall?.inspirationSourcesVisible ?? storeInspirationSourcesVisible);
    const [conversationScope, setConversationScope] = useState<string | null>(() => (initialConversationSnapshot ? activeConversationScope : null));
    const [mode, setMode] = useState<CreationMode>(() => (workspaceTeamId ? "text" : initialComposerPreferences.mode || defaultCreationMode));
    const [prompt, setPrompt] = useState(initialDraft?.prompt ?? "");
    const [attachments, setAttachments] = useState<CreationAttachment[]>(initialDraft?.attachments ?? []);
    const [editingMessageId, setEditingMessageId] = useState<string | null>(null);
    const [selectedSkillIds, setSelectedSkillIds] = useState<string[]>([]);
    const [skillsOpen, setSkillsOpen] = useState(false);
    const promptRef = useRef(prompt);
    const attachmentsRef = useRef(attachments);
    const [draftReferences, setDraftReferences] = useState<CreationReference[]>(initialDraft?.references ?? []);
    const canUseSkills = useSkillLibraryAccess();
    const [addedSkills, setAddedSkills] = useState<Skill[]>([]);
    const addedSkillsRequestedRef = useRef(false);
    const [ratio, setRatio] = useState("16:9");
    const [seconds, setSeconds] = useState("6");
    const [quality, setQuality] = useState("auto");
    const [imageResolution, setImageResolution] = useState("auto");
    const [imageParameters, setImageParameters] = useState("{}");
    const [videoQuality, setVideoQuality] = useState(config.vquality || "720");
    const [count, setCount] = useState(String(Math.max(1, Math.min(4, Number(config.count) || 1))));
    const [textStreaming, setTextStreaming] = useState(() => readComposerPref(TEXT_STREAMING_PREF_KEY, true));
    const [textThinkingPrefs, setTextThinkingPrefs] = useState(readThinkingLevelPrefs);
    const [busy, setBusy] = useState(false);
    const [referenceReplacementBusy, setReferenceReplacementBusy] = useState(false);
    const [referenceDropBusy, setReferenceDropBusy] = useState(false);
    const referenceDropLock = useRef(false);
    const [historyOpen, setHistoryOpen] = useState(false);
    const { openAuth } = useAuthEntry();
    const [libraryOpen, setLibraryOpen] = useState(false);
    const pendingFrameSlotRef = useRef<ReferenceSlotTarget | null>(null);
    const requireCreationLogin = useCallback(() => {
        if (useUserStore.getState().user) return true;
        setLibraryOpen(false);
        openAuth({ preferDialog: true });
        return false;
    }, [openAuth]);
    const openReferenceLibrary = (slot?: ReferenceSlotTarget) => {
        if (!requireCreationLogin()) return;
        pendingFrameSlotRef.current = slot || "any";
        setLibraryOpen(true);
    };
    const externalAssetSources = useExternalAssetSources(libraryOpen && !workspaceTeamId);
    const abortRef = useRef<AbortController | null>(null);
    const composerFocusRef = useRef<HTMLTextAreaElement>(null);
    const threadScrollRef = useRef<HTMLElement>(null);
    const launchpadRef = useRef<HTMLElement>(null);
    const reducedMotion = useReducedMotion();
    const [launchpadCondensed, setLaunchpadCondensed] = useState(false);
    const followLatestMessageRef = useRef(true);
    const taskSyncWarningRef = useRef(false);
    const activeGenerationTaskIdsRef = useRef(new Set<string>());
    const retryPreparingRef = useRef(new Set<string>());
    const submitGateRef = useRef(createCreationSubmitGate());
    const pendingRetryRef = useRef<{ context: CreationRetryContext; lockKey: string } | null>(null);
    const [retrySequence, setRetrySequence] = useState(0);
    // 递增即重建恢复监听：订阅服务会缓存已结束的任务快照，任务被重新拉起或交接时需要重新订阅。
    const [recoveryEpoch, setRecoveryEpoch] = useState(0);
    const resultRefreshIdsRef = useRef(new Set<string>());
    const [resultRefreshIds, setResultRefreshIds] = useState<ReadonlySet<string>>(() => new Set());
    const resultRefreshControllersRef = useRef(new Set<AbortController>());
    const [composerPreferencesInitialized, setComposerPreferencesInitialized] = useState(false);
    promptRef.current = prompt;
    attachmentsRef.current = attachments;

    const activeConversation = useMemo(() => (conversationScope === activeConversationScope ? conversations.find((item) => item.id === activeId) || conversations[0] : undefined), [activeConversationScope, activeId, conversationScope, conversations]);
    const historyConversations = useMemo(
        () => conversations.filter((conversation) => conversation.id === activeId || conversation.messages.length > 0).sort((left, right) => conversationTimestamp(right.updatedAt) - conversationTimestamp(left.updatedAt)),
        [activeId, conversations],
    );
    const preferredModel = mode === "text" ? config.textModel : mode === "image" ? config.imageModel : config.videoModel;
    const hasPrompt = Boolean(prompt.trim());
    const modelRequirements = useMemo<ModelRequirements>(
        () => ({
            capability: mode,
            input: {
                textCount: hasPrompt ? 1 : 0,
                imageCount: attachments.filter(isImageAttachment).length,
                videoCount: attachments.filter(isVideoAttachment).length,
                audioCount: attachments.filter((attachment) => creationAttachmentKind(attachment) === "audio").length,
                characterCount: 0,
            },
            videoSeconds: mode === "video" ? seconds : undefined,
            imageSize: mode === "image" ? ratio : undefined,
            options:
                mode === "image"
                    ? (imageParameterRequest(modelCapabilityConfigFor(config, preferredModel).image!, { ...config, size: ratio, imageResolution, quality, count, imageParameters }) ?? {
                          size: ratio,
                          imageResolution,
                          quality,
                          count: Number(count),
                          transparentBackground: config.transparentBackground === "true",
                      })
                    : mode === "video"
                      ? { size: ratio, videoSeconds: Number(seconds), vquality: videoQuality }
                      : {},
        }),
        [attachments, config, preferredModel, count, hasPrompt, imageResolution, imageParameters, mode, quality, ratio, seconds, videoQuality],
    );
    const selectedModel = resolveCompatibleModel(config, preferredModel, modelRequirements) || preferredModel;
    const generationConfig = useMemo(
        () =>
            mode === "video"
                ? creationVideoConfig(config, selectedModel, { ratio, seconds, videoQuality })
                : mode === "image"
                  ? { ...config, model: selectedModel, imageModel: selectedModel, size: ratio, quality, imageResolution, imageParameters, count }
                  : config,
        [config, mode, ratio, seconds, selectedModel, videoQuality, quality, imageResolution, imageParameters, count],
    );
    const imageProfile = useMemo(() => modelCapabilityConfigFor(config, selectedModel).image!, [config, selectedModel]);
    const videoProfile = useMemo(() => modelCapabilityConfigFor(config, selectedModel).video!, [config, selectedModel]);
    const textThinkingConfig = useMemo(() => (mode === "text" ? modelCapabilityConfigFor(config, selectedModel).text?.thinking || LEGACY_TEXT_THINKING_CONFIG : undefined), [config, mode, selectedModel]);
    const textThinkingLevels = useMemo(() => thinkingLevelsFor(textThinkingConfig), [textThinkingConfig]);
    // 记住的档位已不被模型支持时按后端同一规则就近取档；没记住时用模型默认值。
    const textThinkingLevel = resolveThinkingLevel(textThinkingConfig, textThinkingPrefs[selectedModel] || "auto");
    const textThinkingRequest = textThinkingPrefs[selectedModel] || "auto";
    const setTextThinkingLevel = (level: ThinkingRequest) => {
        setTextThinkingPrefs((current) => {
            const next = { ...current };
            if (isStoredThinkingRequest(level)) next[selectedModel] = level;
            else delete next[selectedModel];
            writeThinkingLevelPrefs(next);
            return next;
        });
    };
    // 同名逻辑模型可能把文生视频、图生视频和全模态参考拆到不同路由。
    // 入口需要展示整个模型组的引用能力，添加素材后再由兼容路由选择具体模型。
    const videoReferenceLimits = useMemo(() => (mode === "video" ? modelGroupReferenceLimits(config, preferredModel || selectedModel, "video") || { maxImages: 0, maxVideos: 0, maxAudios: 0 } : undefined), [config, mode, preferredModel, selectedModel]);
    const maxReferences = mode === "video" ? (videoReferenceLimits?.maxImages || 0) + (videoReferenceLimits?.maxVideos || 0) + (videoReferenceLimits?.maxAudios || 0) : mode === "image" ? imageProfile.references.maxImages : 6;
    const referenceCompatibilityError = useMemo(() => {
        if (!attachments.length || !selectedModel) return "";
        const counts = attachments.reduce(
            (acc, item) => {
                acc[creationAttachmentKind(item)] += 1;
                return acc;
            },
            { image: 0, video: 0, audio: 0, file: 0 },
        );
        const issues: string[] = [];
        if (mode === "video" && videoReferenceLimits) {
            if (counts.image > videoReferenceLimits.maxImages) {
                issues.push(videoReferenceLimits.maxImages === 0 ? "当前视频模型不支持参考图片" : `当前视频模型最多支持 ${videoReferenceLimits.maxImages} 张参考图片`);
            }
            if (counts.video > videoReferenceLimits.maxVideos) {
                issues.push(videoReferenceLimits.maxVideos === 0 ? "当前视频模型不支持参考视频" : `当前视频模型最多支持 ${videoReferenceLimits.maxVideos} 个参考视频`);
            }
            if (counts.audio > videoReferenceLimits.maxAudios) {
                issues.push(videoReferenceLimits.maxAudios === 0 ? "当前视频模型不支持参考音频" : `当前视频模型最多支持 ${videoReferenceLimits.maxAudios} 个参考音频`);
            }
            if (counts.file > 0) issues.push("当前视频模型不支持文档类参考文件");
        } else if (mode === "image") {
            if (counts.video > 0 || counts.audio > 0 || counts.file > 0) issues.push("当前生图模型仅支持参考图片，请移除非图片素材");
            if (counts.image > imageProfile.references.maxImages) {
                issues.push(imageProfile.references.maxImages === 0 ? "当前生图模型不支持参考图" : `当前生图模型最多支持 ${imageProfile.references.maxImages} 张参考图`);
            }
        } else if (mode === "text" && attachments.length > maxReferences) {
            issues.push(`当前对话模型最多支持 ${maxReferences} 个参考内容`);
        }
        return issues.length ? `${issues.join("；")}，请切换兼容模型或移除不支持的参考` : "";
    }, [attachments, imageProfile.references.maxImages, maxReferences, mode, selectedModel, videoReferenceLimits]);
    const referenceImageSize = useMemo(() => {
        const imageAttachments = attachments.filter(isImageAttachment);
        if (imageAttachments.length !== 1) return undefined;
        const { width, height } = imageAttachments[0];
        if (typeof width !== "number" || typeof height !== "number" || width <= 0 || height <= 0) return undefined;
        return { width, height };
    }, [attachments]);
    const mentionReferences = useMemo(
        () =>
            buildCreationMentionReferences(
                canUseSkills ? addedSkills : [],
                attachments,
                draftReferences.filter((reference) => canUseSkills || (reference.kind !== "skill" && !reference.skill)),
            ),
        [addedSkills, attachments, draftReferences, canUseSkills],
    );
    const isEmpty = !activeConversation?.messages.length;
    const conversationReady = userSessionHydrated && hydrated && conversationStorageReady && conversationScope === activeConversationScope;
    const draftOwner = useRef(draftSession);
    useLayoutEffect(() => {
        if (draftSession && draftOwner.current !== draftSession) {
            const previous = draftOwner.current;
            draftOwner.current = draftSession;
            if (previous) {
                setPrompt("");
                setAttachments([]);
                setDraftReferences([]);
                return;
            }
        }
        if (!draftSession || !conversationReady || !activeId || (requestedConversation && requestedConversation !== activeId)) return;
        if (isEmpty && (prompt || attachments.length || draftReferences.length)) {
            landingDrafts.set(draftSession, { conversationId: activeId, prompt, attachments, references: draftReferences });
        } else {
            landingDrafts.delete(draftSession);
        }
    }, [draftSession, conversationReady, activeId, requestedConversation, isEmpty, prompt, attachments, draftReferences]);

    // 空首页从顶部开始；有消息的对话由跟随消息逻辑管理滚动。
    useLayoutEffect(() => {
        if (!hydrated || !isEmpty) return;
        const frame = window.requestAnimationFrame(() => {
            threadScrollRef.current?.scrollTo({ top: 0, behavior: "auto" });
        });
        return () => window.cancelAnimationFrame(frame);
    }, [activeId, hydrated, isEmpty]);
    const pendingTaskIds = useMemo(() => pendingCreationTaskIds(conversations), [conversations]);
    const recoveryTaskKey = useMemo(() => {
        const ids = pendingTaskIds.filter((id) => !activeGenerationTaskIdsRef.current.has(id));
        return ids.length ? `${recoveryEpoch}:${ids.join("|")}` : "";
    }, [pendingTaskIds, recoveryEpoch]);
    const videoShots = useMemo(() => creationShotRail(activeConversation?.messages || []), [activeConversation]);
    const jumpToShot = (shot: CreationShotRailEntry) => {
        const id = shot.result?.id;
        if (id) document.getElementById(`creation-shot-${id}`)?.scrollIntoView({ block: "start", behavior: "smooth" });
    };

    useEffect(() => {
        writeComposerPref(TEXT_STREAMING_PREF_KEY, textStreaming);
    }, [textStreaming]);
    useEffect(() => {
        if (!composerPreferencesHydrated || composerPreferencesInitialized) return;
        const saved = useCreationPreferencesStore.getState().preferences;
        const nextMode = workspaceTeamId ? "text" : saved.mode || defaultCreationMode;
        setMode(nextMode);
        if (nextMode === "image" && saved.image) {
            if (saved.image.ratio) setRatio(saved.image.ratio);
            if (saved.image.quality) setQuality(saved.image.quality);
            if (saved.image.count) setCount(saved.image.count);
        }
        if (nextMode === "video" && saved.video) {
            if (saved.video.ratio) setRatio(saved.video.ratio);
            if (saved.video.seconds) setSeconds(saved.video.seconds);
            if (saved.video.videoQuality) setVideoQuality(saved.video.videoQuality);
        }
        setComposerPreferencesInitialized(true);
    }, [composerPreferencesHydrated, composerPreferencesInitialized]);

    useEffect(() => {
        if (!composerPreferencesHydrated || !composerPreferencesInitialized || mode !== "image") return;
        const saved = useCreationPreferencesStore.getState().preferences.image;
        // 优先恢复用户上次选择；只有当前模型不支持该值时，normalizeImageValue 才回退到模型默认值。
        const normalized = normalizeImageValue(
            imageProfile,
            {
                size: saved?.ratio || imageProfile.size.default,
                quality: saved?.quality || imageProfile.quality.default,
                imageResolution: saved?.imageResolution,
                imageParameters: saved?.imageParameters,
                count: saved?.count || count,
            },
            resolveModelRequestConfig(config, selectedModel).interfaceType,
        );
        setRatio(normalized.size);
        setQuality(normalized.quality);
        setImageResolution(normalized.imageResolution || imageProfile.resolution.default);
        setImageParameters(normalized.imageParameters || "{}");
        // 恢复上次张数时按账号同时任务数 clamp，不再被单模型 maxOutputs(=1) 压回 1。
        setCount(String(Math.max(1, Math.min(imageBatchLimit, Math.floor(Number(saved?.count || count)) || 1))));
    }, [composerPreferencesHydrated, composerPreferencesInitialized, mode, selectedModel, imageProfile]);

    useEffect(() => {
        if (!composerPreferencesHydrated || !composerPreferencesInitialized || mode !== "video") return;
        const saved = useCreationPreferencesStore.getState().preferences.video;
        // 恢复旧消息或偏好时使用与最终提交相同的目标协议适配。
        const normalized = creationVideoSettings(config, selectedModel, saved);
        setSeconds(normalized.seconds);
        setRatio(normalized.ratio);
        setVideoQuality(normalized.videoQuality);
    }, [composerPreferencesHydrated, composerPreferencesInitialized, mode, selectedModel, videoProfile]);

    // 允许用户先自由选择素材或切换模型，不静默清空已选素材；不兼容时通过 referenceCompatibilityError 提醒并阻止发送。

    useEffect(() => {
        if (!userSessionHydrated) return;
        const scope = getActiveUserScope();
        const controller = new AbortController();
        const active = () => !controller.signal.aborted && getActiveUserScope() === scope && (useUserStore.getState().user?.id || null) === userId;
        const storage = localForageStorageForScope(scope);
        setConversationStorageReady(false);
        setConversationStorageError("");
        setHydrated(false);
        const draft = draftSession && landingDrafts.get(draftSession);
        let emptyConversation = draft && conversationsRef.current.find((item) => item.id === draft.conversationId && !item.messages.length);
        const display = (items: CreationConversation[]) => {
            if (!active()) return;
            if (items.length) emptyConversation = undefined;
            // 页面刷新会让提交中的消息与任务失联（taskIds 未写入），先收敛孤儿 pending 再进入恢复链路。
            const next = items.length
                ? sweepOrphanedCreationMessages(items).map((item) => ({ ...item, messages: item.messages.map(restoreHistoryMedia) }))
                : [(emptyConversation ??= newConversation())];
            remoteHistorySnapshots.current.add(next);
            conversationsRef.current = next;
            writeCreationConversationSnapshot(scope, next);
            setConversations(next);
            setActiveId((current) => (next.some((item) => item.id === current) ? current : next[0].id));
            setConversationScope(scope);
        };
        const session = new CreationHistorySync({
            read: async () => await storage.getItem(CREATION_HISTORY_SYNC_KEY),
            readLegacy: () => loadCreationConversations<CreationConversation>(scope),
            write: async (value) => {
                await storage.setItem(CREATION_HISTORY_SYNC_KEY, value);
            },
            api: creationHistoryAPI(scope, controller.signal),
            prepare: creationHistoryMedia(scope, controller.signal, active),
            cloud: Boolean(userId),
            active,
            onChange: display,
            onStatus: (status) => {
                if (active()) setHistorySync(status);
            },
        });
        historySessionRef.current = session;
        void session
            .load()
            .then((items) => {
                if (!active()) return;
                display(items);
                setConversationStorageReady(true);
                setHydrated(true);
                void session.sync();
            })
            .catch((error: unknown) => {
                if (active()) setConversationStorageError(error instanceof Error ? error.message : "读取本地创作记录失败");
            });
        const refresh = () => {
            if (active() && document.visibilityState !== "hidden") void session.sync();
        };
        window.addEventListener("online", refresh);
        window.addEventListener("focus", refresh);
        document.addEventListener("visibilitychange", refresh);
        const poll = window.setInterval(refresh, 15000);
        return () => {
            controller.abort();
            session.dispose();
            if (historySessionRef.current === session) historySessionRef.current = null;
            if (historyTimerRef.current) window.clearTimeout(historyTimerRef.current);
            historyTimerRef.current = null;
            window.clearInterval(poll);
            window.removeEventListener("online", refresh);
            window.removeEventListener("focus", refresh);
            document.removeEventListener("visibilitychange", refresh);
        };
    }, [userId, userSessionHydrated, conversationLoadAttempt]);

    const saveConversationHistory = useCallback(async (items: CreationConversation[]) => {
        const session = historySessionRef.current;
        if (!session) throw new Error("创作历史尚未就绪");
        await session.save(items);
        if (session !== historySessionRef.current) return;
        if (!historyTimerRef.current)
            historyTimerRef.current = window.setTimeout(() => {
                historyTimerRef.current = null;
                if (session === historySessionRef.current) void session.sync();
            }, 700);
    }, []);

    useEffect(() => () => abortRef.current?.abort(), []);

    useEffect(() => {
        activeIdRef.current = activeId;
    }, [activeId]);

    useEffect(() => {
        conversationsRef.current = conversations;
        if (!userSessionHydrated || !hydrated || !conversationStorageReady || conversationScope !== getActiveUserScope()) return;
        writeCreationConversationSnapshot(conversationScope, conversations);
        if (remoteHistorySnapshots.current.has(conversations)) return;
        void saveConversationHistory(conversations).catch((error) => {
            setHistorySync({ phase: "error", message: error instanceof Error ? error.message : "本地缓存写入失败" });
        });
    }, [conversations, conversationScope, hydrated, userSessionHydrated]);

    useEffect(
        () => () => {
            for (const controller of resultRefreshControllersRef.current) controller.abort();
            resultRefreshControllersRef.current.clear();
        },
        [],
    );

    useEffect(() => {
        setAddedSkills([]);
        setSelectedSkillIds([]);
        setSkillsOpen(false);
        addedSkillsRequestedRef.current = false;
    }, [canUseSkills, userId]);
    const loadAddedSkills = useCallback(() => {
        const access = captureSkillLibraryAccess();
        if (!access || addedSkillsRequestedRef.current) return;
        addedSkillsRequestedRef.current = true;
        void import("@/services/api/skills")
            .then(({ listAddedSkills }) => listAddedSkills())
            .then(({ skills }) => {
                if (isSkillLibraryAccessCurrent(access)) setAddedSkills(skills);
            })
            .catch(() => setAddedSkills([]));
    }, []);
    const selectedSkills = useMemo(
        () =>
            selectedSkillIds.flatMap((id) => {
                const found = addedSkills.find((skill) => skill.skillId === id && skill.isAdded);
                return found ? [found] : [];
            }),
        [addedSkills, selectedSkillIds],
    );
    const toggleCreationSkill = useCallback(
        (skillId: string) => {
            setSelectedSkillIds((current) => {
                if (current.includes(skillId)) return current.filter((id) => id !== skillId);
                if (current.length >= 4) {
                    toast.warning("单次对话最多同时挂载 4 个技能");
                    return current;
                }
                return [...current, skillId];
            });
        },
        [toast],
    );
    const openCreationSkills = useCallback(() => {
        if (!requireCreationLogin()) return;
        loadAddedSkills();
        setSkillsOpen(true);
    }, [loadAddedSkills, requireCreationLogin]);

    useEffect(() => {
        if (isEmpty || !followLatestMessageRef.current) return;
        const frame = window.requestAnimationFrame(() => {
            const container = threadScrollRef.current;
            if (container) container.scrollTop = container.scrollHeight;
        });
        return () => window.cancelAnimationFrame(frame);
    }, [activeConversation?.id, activeConversation?.messages, isEmpty]);

    const updateActive = useCallback(
        (updater: (conversation: CreationConversation) => CreationConversation) => {
            const next = updateCreationConversationSnapshot(conversationsRef.current, activeId, updater);
            conversationsRef.current = next;
            setConversations(next);
        },
        [activeId],
    );

    const updateConversationMessage = useCallback(async (conversationId: string, id: string, updater: (item: CreationMessage) => CreationMessage) => {
        const next = updateCreationConversationSnapshot(conversationsRef.current, conversationId, (conversation) => ({
            ...conversation,
            updatedAt: new Date().toISOString(),
            messages: conversation.messages.map((item) => (item.id === id ? updater(item) : item)),
        }));
        conversationsRef.current = next;
        setConversations(next);
        await saveConversationHistory(next);
    }, []);

    /**
     * 把后端任务快照接回创作消息：成功的任务先资源化再挂到对应消息上。
     * 刷新恢复、断线重连和“重新获取结果”共用这一条链路，只读取原任务，从不创建新任务。
     */
    const applyCreationTaskSnapshots = useCallback(
        async (runtime: CreationRuntime, tasks: GenerationTask[], signal: AbortSignal): Promise<PersistedCreationTask[]> => {
            const session = historySessionRef.current;
            const scope = getActiveUserScope();
            const active = () => !signal.aborted && session === historySessionRef.current && scope === getActiveUserScope();
            const contextual = attachCreationTaskContexts(tasks, conversationsRef.current);
            const persistedTasks = await materializeCreationTaskResults(runtime, contextual, signal);
            if (!active()) return persistedTasks;
            const assetsAlreadyInLibrary = useAssetStore.getState().assets;
            const recoveredTasks = persistedTasks.map((task) => {
                const messageId = task.clientContext?.messageId;
                if (task.status !== "succeeded" || !messageId || task.creationResultStorageKeys?.length || task.creationResultUrls?.length) return task;
                const existingStorageKeys = creationResultStorageKeysForMessage(assetsAlreadyInLibrary, { messageId, taskIds: [task.id] });
                return existingStorageKeys.length ? { ...task, creationResultStorageKeys: existingStorageKeys } : task;
            });
            for (const task of recoveredTasks.filter(
                (candidate) => candidate.status === "succeeded" && Boolean(candidate.clientContext?.conversationId && candidate.clientContext.messageId) && Boolean(candidate.creationResultUrls?.length || candidate.creationResultStorageKeys?.length),
            )) {
                const conversationId = task.clientContext!.conversationId!;
                const messageId = task.clientContext!.messageId!;
                try {
                    await runtime.consumeGenerationTaskMessage(
                        task,
                        messageId,
                        async ({ effectKey, resultUrls, resultStorageKeys }) => {
                            if (!active()) return;
                            await updateConversationMessage(
                                conversationId,
                                messageId,
                                (item) =>
                                    runtime.applyGenerationConsumerEffect(item, effectKey, (current) => ({
                                        ...current,
                                        status: current.mode === "image" ? current.status : ("done" as const),
                                        content: current.mode === "video" ? t("create.status.videoGenerated") : t("create.status.imageGenerated"),
                                        error: undefined,
                                        errorKind: undefined,
                                        syncInterrupted: undefined,
                                        mediaRecoverable: undefined,
                                        generationStatus: "succeeded" as const,
                                        ...(resultUrls.length ? { resultUrls: Array.from(new Set([...(current.resultUrls || []), ...resultUrls])) } : {}),
                                        ...(resultStorageKeys.length ? { resultStorageKeys: Array.from(new Set([...(current.resultStorageKeys || []), ...resultStorageKeys])) } : {}),
                                    })).value,
                            );
                        },
                        { signal, materialize: async () => task, materializedUrls: runtime.generationTaskMaterializedUrls, materializedStorageKeys: runtime.generationTaskMaterializedStorageKeys },
                    );
                } catch (error) {
                    if (signal.aborted) return persistedTasks;
                    console.warn("创作任务结果挂载失败，将使用已物化结果收敛消息状态", error);
                }
            }
            return recoveredTasks;
        },
        [updateConversationMessage],
    );

    useEffect(() => {
        if (!hydrated || !recoveryTaskKey || !pendingTaskIds.length) return;
        // 当前页面主动提交的任务由 submit 自己等待并收尾；恢复监听只接管刷新前遗留、或 submit 交接过来的任务，避免同一任务被双重轮询。
        const recoverableTaskIds = pendingTaskIds.filter((id) => !activeGenerationTaskIdsRef.current.has(id));
        if (!recoverableTaskIds.length) return;
        let cancelled = false;
        const observationController = new AbortController();
        // 一条消息可能对应多张图的多个任务：保留每个任务的最新快照一起收敛，不会只看到其中一个就提前定论。
        const knownTasks = new Map<string, PersistedCreationTask>();
        const applyTasks = async (tasks: GenerationTask[]) => {
            const runtime = await loadCreationRuntime();
            const persistedTasks = await applyCreationTaskSnapshots(runtime, tasks, observationController.signal);
            if (cancelled) return;
            taskSyncWarningRef.current = false;
            for (const task of persistedTasks) knownTasks.set(task.id, task);
            setConversations((current) => reconcileCreationTaskMessages(runtime, current, [...knownTasks.values()]));
        };
        const warnSync = (error: unknown) => {
            if (cancelled || observationController.signal.aborted) return;
            console.warn("创作任务状态同步失败", error);
            if (!taskSyncWarningRef.current) {
                taskSyncWarningRef.current = true;
                toast.warning(t("create.page.taskSyncFailed"));
            }
        };
        let applyChain = Promise.resolve();
        let unsubscribe: () => void = () => {};
        void loadCreationRuntime()
            .then((runtime) => {
                if (cancelled) return;
                unsubscribe = runtime.subscribeGenerationTasks(recoverableTaskIds, (task) => {
                    applyChain = applyChain.then(() => applyTasks([task])).catch(warnSync);
                });
            })
            .catch(warnSync);
        return () => {
            cancelled = true;
            observationController.abort();
            unsubscribe();
        };
    }, [applyCreationTaskSnapshots, hydrated, recoveryTaskKey, toast]);

    useEffect(() => {
        const remountRecovery = () => {
            if (document.visibilityState === "hidden") return;
            const hasExternallyRecoverableTask = conversationsRef.current.some((conversation) => conversation.messages.some((message) => creationMessageMayHaveExternalVideoResult(message)));
            if (hasExternallyRecoverableTask) setRecoveryEpoch((value) => value + 1);
        };
        window.addEventListener("focus", remountRecovery);
        document.addEventListener("visibilitychange", remountRecovery);
        return () => {
            window.removeEventListener("focus", remountRecovery);
            document.removeEventListener("visibilitychange", remountRecovery);
        };
    }, []);

    const beginResultRefresh = (messageId: string) => {
        if (resultRefreshIdsRef.current.has(messageId)) return null;
        resultRefreshIdsRef.current.add(messageId);
        setResultRefreshIds(new Set(resultRefreshIdsRef.current));
        const controller = new AbortController();
        resultRefreshControllersRef.current.add(controller);
        return {
            signal: controller.signal,
            finish() {
                resultRefreshControllersRef.current.delete(controller);
                resultRefreshIdsRef.current.delete(messageId);
                setResultRefreshIds(new Set(resultRefreshIdsRef.current));
            },
        };
    };

    // 重新查询原任务并接回结果：任务仍在进行就回到生成中继续跟进，已成功就补回作品；不会提交新任务。
    const refreshMessageResult = async (item: CreationMessage) => {
        const taskIds = item.taskIds || [];
        if (!taskIds.length) return;
        const refresh = beginResultRefresh(item.id);
        if (!refresh) return;
        const scope = getActiveUserScope();
        try {
            const runtime = await loadCreationRuntime();
            const snapshots = await Promise.all(taskIds.map((id) => runtime.queryGenerationTask(id, { signal: refresh.signal })));
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            const queries = await Promise.allSettled(snapshots.map((task) => runtime.recoverMissingVideoResult(task, refresh.signal)));
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            const tasks = queries.map((query, index) => (query.status === "fulfilled" && query.value ? query.value.task : snapshots[index]));
            const persistedTasks = await applyCreationTaskSnapshots(runtime, tasks, refresh.signal);
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            setConversations((current) => reconcileCreationTaskMessages(runtime, current, persistedTasks, { reviveMessageIds: new Set([item.id]) }));
            const rejected = queries.find((query) => query.status === "rejected");
            if (rejected) throw rejected.reason;
            if (queries.some((query) => query.status === "fulfilled" && query.value?.recovered === false)) {
                toast.info(t("library.tasks.page.upstreamPending"));
            } else if (tasks.some((task) => task.status === "queued" || task.status === "running")) {
                setRecoveryEpoch((value) => value + 1);
                toast.info(t("create.page.taskStillRunning"));
            } else if (persistedTasks.some((task) => task.status === "succeeded" && !task.creationResultUrls?.length && !task.creationResultStorageKeys?.length)) {
                toast.warning(t("create.page.resultNotLoaded"));
            }
        } catch (error) {
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            toast.error(t("create.page.resultFetchFailed", { reason: generationErrorMessage(error) }));
        } finally {
            refresh.finish();
        }
    };

    // 作品已生成但后端保存失败：重放保存检查点，不重新生成、不重复扣费，随后回到生成中跟进保存结果。
    const recoverMessageMedia = async (item: CreationMessage) => {
        const taskIds = item.taskIds || [];
        if (!taskIds.length) return;
        const refresh = beginResultRefresh(item.id);
        if (!refresh) return;
        const scope = getActiveUserScope();
        try {
            const runtime = await loadCreationRuntime();
            const recovered = await Promise.allSettled(taskIds.map((id) => runtime.recoverGenerationTaskMedia(id)));
            if (!recovered.some((entry) => entry.status === "fulfilled")) {
                const rejected = recovered.find((entry): entry is PromiseRejectedResult => entry.status === "rejected");
                throw rejected?.reason instanceof Error ? rejected.reason : new Error(t("create.page.resaveUnavailable"));
            }
            const tasks = await Promise.all(taskIds.map((id) => runtime.queryGenerationTask(id, { signal: refresh.signal })));
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            const persistedTasks = await applyCreationTaskSnapshots(runtime, tasks, refresh.signal);
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            setConversations((current) => reconcileCreationTaskMessages(runtime, current, persistedTasks, { reviveMessageIds: new Set([item.id]) }));
            setRecoveryEpoch((value) => value + 1);
        } catch (error) {
            if (refresh.signal.aborted || scope !== getActiveUserScope()) return;
            toast.error(t("create.page.resaveFailed", { reason: generationErrorMessage(error) }));
        } finally {
            refresh.finish();
        }
    };

    const selectMode = (next: CreationMode) => {
        if (workspaceTeamId && next !== "text") return;
        setMode(next);
        rememberMode(next);
        const nextModels = selectableModelsByCapability(config, next);
        const current = next === "text" ? config.textModel : next === "image" ? config.imageModel : config.videoModel;
        if (!nextModels.includes(current) && nextModels[0]) {
            updateConfig(next === "text" ? "textModel" : next === "image" ? "imageModel" : "videoModel", nextModels[0]);
        }
    };

    const setComposerRatio = (value: string) => {
        setRatio(value);
        if (mode === "image") rememberImageSettings({ ratio: value });
        if (mode === "video") rememberVideoSettings({ ratio: value });
    };
    const setComposerSeconds = (value: string) => {
        setSeconds(value);
        if (mode === "video") rememberVideoSettings({ seconds: value });
    };
    const setComposerQuality = (value: string) => {
        setQuality(value);
        if (mode === "image") rememberImageSettings({ quality: value });
    };
    const setComposerImageResolution = (value: string) => {
        setImageResolution(value);
        if (mode === "image") rememberImageSettings({ imageResolution: value });
    };
    const setComposerVideoQuality = (value: string) => {
        setVideoQuality(value);
        if (mode === "video") rememberVideoSettings({ videoQuality: value });
    };
    const setComposerCount = (value: string) => {
        setCount(value);
        if (mode === "image") rememberImageSettings({ count: value });
    };

    const externalLibraryItems = useMemo<AssetLibraryPickerItem[]>(
        () =>
            externalAssetSources.items.map((item) => ({
                ...item,
                disabledReason: workspaceTeamId ? creationLibraryDisabledReason(mode, item.external?.item.kind, videoReferenceLimits, true) : undefined,
            })),
        [externalAssetSources.items, mode, videoReferenceLimits],
    );
    const libraryItems = useMemo<AssetLibraryPickerItem[]>(
        () => [
            ...assets
                .filter((asset) => (workspaceTeamId ? asset.kind === "text" : asset.kind === "image" || asset.kind === "video" || asset.kind === "audio"))
                .map((asset) => ({
                    id: asset.id,
                    title: asset.title,
                    category: asset.category || "other",
                    kindLabel: asset.kind === "text" ? t("library.picker.kind.text") : asset.kind === "video" ? t("create.kind.video") : asset.kind === "audio" ? t("create.kind.audio") : t("create.kind.image"),
                    archived: asset.status === "archived",
                    asset,
                    searchText: (asset.tags || []).join(" "),
                    disabledReason: workspaceTeamId ? creationLibraryDisabledReason(mode, asset.kind, videoReferenceLimits, true) : undefined,
                })),
            ...externalLibraryItems,
        ],
        [assets, externalLibraryItems, mode, videoReferenceLimits],
    );
    const uploadLibraryAssets = async (files: FileList | File[]) => {
        if (!requireCreationLogin()) return [];
        const next = Array.from(files).filter((file) => creationFileAccepted(mode, file));
        if (!next.length) return [];
        const settled = await Promise.allSettled(
            next.map(async (file) => {
                const { asset } = await uploadCreationAsset(file);
                return asset ? addAsset(asset) : "";
            }),
        );
        const assetIds = settled.flatMap((entry) => (entry.status === "fulfilled" && entry.value ? [entry.value] : []));
        const failed = settled.filter((entry) => entry.status === "rejected");
        if (assetIds.length) toast.success(t("create.page.uploadSucceeded", { count: assetIds.length }));
        if (failed.length) toast.error(t("create.page.uploadFailed", { count: failed.length }));
        return assetIds;
    };

    const handleLibrarySelect = async (selectedIds: string[], pickedItems = libraryItems) => {
        if (!requireCreationLogin()) return;
        if (workspaceTeamId) {
            await loadAssetsForUse(selectedIds, { refresh: true });
            const byId = new Map(useAssetStore.getState().assets.map((asset) => [asset.id, asset]));
            const passages = selectedIds.map((id) => {
                const asset = byId.get(id);
                if (asset?.kind !== "text" || asset.status === "archived") throw new Error("请选择当前空间中未归档的文本素材");
                return asset.data.content;
            });
            setPrompt((current) => [current, ...passages].filter(Boolean).join("\n\n"));
            setLibraryOpen(false);
            return;
        }
        const next = creationLibrarySelectionToAttachments(selectedIds, pickedItems, mode, videoReferenceLimits, !workspaceTeamId);
        if (!next.length) return;
        const selected = new Set(selectedIds);
        const cachedIds = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
        const uncachedAssetIds = pickedItems.filter((item) => item.asset && selected.has(item.id) && !cachedIds.has(item.id)).map((item) => item.id);
        if (uncachedAssetIds.length) await loadAssetsForUse(uncachedAssetIds);
        const targetSlot = pendingFrameSlotRef.current;
        pendingFrameSlotRef.current = null;
        setAttachments((current) => {
            if (mode === "video" && (targetSlot === "first" || targetSlot === "last")) {
                const pickedImage = next.find((item) => creationAttachmentKind(item) === "image");
                if (pickedImage) {
                    const images = current.filter((item) => creationAttachmentKind(item) === "image" && item.id !== pickedImage.id);
                    const others = current.filter((item) => creationAttachmentKind(item) !== "image");
                    const nextImages = targetSlot === "first" ? [pickedImage, ...images.slice(1)] : images.length >= 1 ? [images[0], pickedImage, ...images.slice(2)] : [pickedImage];
                    return [...nextImages, ...others];
                }
            }
            return [...current.filter((item) => !next.some((candidate) => candidate.id === item.id)), ...next];
        });
        setLibraryOpen(false);
    };

    const addComposerReferences = async (drop: CreationReferenceDrop) => {
        if (!requireCreationLogin() || busy || referenceReplacementBusy || referenceDropLock.current) return;
        const maxImages = mode === "video" ? videoReferenceLimits?.maxImages || 0 : maxReferences;
        const maxAttachments = mode === "video" ? Infinity : maxReferences;
        if (maxImages <= 0) {
            toast.warning("当前模型或模式不支持参考图");
            return;
        }
        const scope = getActiveUserScope();
        const conversationId = activeId;
        const active = () => scope === getActiveUserScope() && conversationId === activeIdRef.current;
        referenceDropLock.current = true;
        setReferenceDropBusy(true);
        try {
            if (drop.kind === "result") {
                const attachment = await creationAttachmentFromResult(
                    drop.image,
                    conversationsRef.current.flatMap((conversation) => conversation.messages),
                    useAssetStore.getState().assets,
                );
                if (!active()) return;
                const next = appendCreationReference(attachmentsRef.current, attachment, maxImages, maxAttachments);
                attachmentsRef.current = next;
                setAttachments(next);
                window.requestAnimationFrame(() => {
                    if (active()) composerFocusRef.current?.focus({ preventScroll: true });
                });
                return;
            }
            const files = drop.files.filter((file) => file.type.startsWith("image/"));
            if (files.length !== drop.files.length) toast.warning("这里只能拖入图片文件");
            // 逐张上传，先检查容量；多文件保留原始顺序，失败不阻止后续合法图片。
            for (const file of files) {
                if (!active()) break;
                if (attachmentsRef.current.length >= maxAttachments || attachmentsRef.current.filter((item) => item.type.startsWith("image/")).length >= maxImages) {
                    toast.warning(t("create.page.referenceLimitExceeded"));
                    break;
                }
                try {
                    const { asset, attachment } = await uploadCreationAsset(file);
                    if (!active()) break;
                    if (asset) addAsset(asset);
                    const next = appendCreationReference(attachmentsRef.current, attachment, maxImages, maxAttachments);
                    attachmentsRef.current = next;
                    setAttachments(next);
                } catch (error) {
                    if (active()) toast.error(error instanceof Error ? error.message : "参考图上传失败");
                }
            }
        } catch (error) {
            toast.error(error instanceof Error ? error.message : "添加参考图失败");
        } finally {
            referenceDropLock.current = false;
            setReferenceDropBusy(false);
        }
    };

    const removeAttachment = (id: string) => {
        const reference = mentionReferences.find((item) => item.attachmentId === id);
        setAttachments((current) => removeCreationAttachment(current, id));
        if (reference) setPrompt((current) => removeCreationReferenceTokens(current, [reference]));
    };

    const clearAttachments = () => {
        const attachmentIds = new Set(attachments.map((item) => item.id));
        const references = mentionReferences.filter((item) => item.attachmentId && attachmentIds.has(item.attachmentId));
        setAttachments([]);
        if (references.length) setPrompt((current) => removeCreationReferenceTokens(current, references));
    };

    const clearComposer = () => {
        promptRef.current = "";
        attachmentsRef.current = [];
        setPrompt("");
        setAttachments([]);
        setDraftReferences([]);
        setSelectedSkillIds([]);
        setEditingMessageId(null);
        window.requestAnimationFrame(() => composerFocusRef.current?.focus());
    };

    const handleDropSlotFiles = async (slot: ReferenceSlotTarget, files: File[]) => {
        if (!requireCreationLogin() || busy || referenceReplacementBusy || referenceDropLock.current) return;
        const imageFile = files.find((file) => file.type.startsWith("image/"));
        if (!imageFile) {
            toast.warning("这里只能拖入图片文件");
            return;
        }
        if (slot === "any") {
            await addComposerReferences({ kind: "files", files });
            return;
        }
        setReferenceDropBusy(true);
        try {
            const { asset, attachment } = await uploadCreationAsset(imageFile);
            if (asset) addAsset(asset);
            setAttachments((current) => {
                const images = current.filter((item) => creationAttachmentKind(item) === "image" && item.id !== attachment.id);
                const others = current.filter((item) => creationAttachmentKind(item) !== "image");
                const nextImages = slot === "first" ? [attachment, ...images.slice(1)] : images.length >= 1 ? [images[0], attachment, ...images.slice(2)] : [attachment];
                const nextList = [...nextImages, ...others];
                attachmentsRef.current = nextList;
                return nextList;
            });
        } catch (error) {
            toast.error(error instanceof Error ? error.message : "参考图上传失败");
        } finally {
            setReferenceDropBusy(false);
        }
    };

    const reorderAttachments = useCallback((next: CreationAttachment[]) => {
        attachmentsRef.current = next;
        setAttachments(next);
    }, []);

    const replaceAttachmentReference = useCallback((targetAttachmentId: string, replacement: CreationAttachment) => {
        const currentAttachments = attachmentsRef.current;
        const target = currentAttachments.find((attachment) => attachment.id === targetAttachmentId);
        if (!target) throw new Error(t("create.page.replaceTargetMissing"));
        if (creationAttachmentKind(target) !== "image" || creationAttachmentKind(replacement) !== "image") throw new Error(t("create.page.replaceImageOnly"));
        if (target.id === replacement.id) return false;

        const result = replaceCreationAttachmentReference(promptRef.current, currentAttachments, targetAttachmentId, replacement);
        promptRef.current = result.prompt;
        attachmentsRef.current = result.attachments;
        setPrompt(result.prompt);
        setAttachments(result.attachments);
        return true;
    }, []);

    const replaceReferenceFromTrack = useCallback(
        (targetAttachmentId: string, replacement: CreationAttachment) => {
            try {
                if (replaceAttachmentReference(targetAttachmentId, replacement)) toast.success(t("create.page.referenceReplaced"));
            } catch (error) {
                toast.error(error instanceof Error ? error.message : t("create.page.replaceFailed"));
            }
        },
        [replaceAttachmentReference, toast],
    );

    const replaceReferenceFromFiles = useCallback(
        async (targetAttachmentId: string, files: File[]) => {
            if (!requireCreationLogin()) return;
            if (busy || referenceReplacementBusy) return;
            const file = files.find((item) => item.type.startsWith("image/"));
            if (!file) {
                toast.warning(t("create.page.dropImageToReplace"));
                return;
            }
            setReferenceReplacementBusy(true);
            try {
                const { asset, attachment } = await uploadCreationAsset(file);
                if (creationAttachmentKind(attachment) !== "image") throw new Error(t("create.page.uploadNotImage"));
                if (asset) addAsset(asset);
                if (replaceAttachmentReference(targetAttachmentId, attachment)) toast.success(t("create.page.referenceReplaced"));
            } catch (error) {
                toast.error(error instanceof Error ? error.message : t("create.page.uploadReplaceFailed"));
            } finally {
                setReferenceReplacementBusy(false);
            }
        },
        [addAsset, busy, referenceReplacementBusy, replaceAttachmentReference, requireCreationLogin, toast],
    );

    const submit = async (retryContext?: CreationRetryContext, retryLockKey?: string) => {
        const releaseRetryLock = () => {
            if (retryLockKey) retryPreparingRef.current.delete(retryLockKey);
        };
        const submitToken = submitGateRef.current.tryAcquire();
        if (!submitToken) {
            // 以前这里是静默返回：上一条还在生成时点发送毫无反应，只能靠猜。
            releaseRetryLock();
            toast.warning(t("create.page.submitInProgress"));
            return;
        }
        const releaseSubmitGate = () => submitGateRef.current.release(submitToken);
        const text = prompt.trim();
        if (!text || busy || referenceReplacementBusy || referenceDropLock.current || !activeConversation) {
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        if (!useUserStore.getState().user) {
            // 未发送的提示词只保存在本页内存里，跳转登录页会丢失；两种登录模式都改用弹窗。
            openAuth({ preferDialog: true });
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        if (!selectedModel) {
            toast.warning(t("create.page.configureModel", { mode: modeLabels[mode] }));
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        const settingsError = mediaSettingIssues(generationConfig, mode, selectedModel)
            .map((item) => item.message)
            .join("；");
        if (settingsError) {
            toast.error(settingsError);
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        if (mode === "video" && videoProfile.durationSupported !== false && !videoDurationAllowed(videoProfile, Number(generationConfig.videoSeconds))) {
            toast.error(t("create.page.durationUnsupported"));
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        if (referenceCompatibilityError) {
            toast.warning(referenceCompatibilityError);
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        const reconciledAttachments = mode === "video" && videoReferenceLimits ? reconcileCreationAttachmentLimits(attachments, mentionReferences, videoReferenceLimits) : reconcileCreationAttachmentLimit(attachments, mentionReferences, maxReferences);
        if (reconciledAttachments.attachments !== attachments) {
            toast.warning(t("create.page.referenceLimitExceeded"));
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        const settings = { ratio, seconds, quality, videoQuality, count };
        const references = selectedCreationReferences(text, mentionReferences);
        // 后端对图片和视频使用不同的参考字段；这里先拆分，避免媒体类型在写入任务时被误判。
        const { referenceImages, referenceVideos, referenceAudios } = splitCreationAttachments(attachments);
        const videoOperation = inferVideoOperation({
            textCount: text ? 1 : 0,
            imageCount: referenceImages.length,
            videoCount: referenceVideos.length,
            audioCount: referenceAudios.length,
            characterCount: 0,
        });
        const mentionedSkills = hasSkillLibraryAccess() ? references.flatMap((reference) => (reference.skill ? [reference.skill] : [])) : [];
        let availableSkills = addedSkills;
        if (hasSkillLibraryAccess() && selectedSkillIds.length > 0 && selectedSkillIds.some((id) => !availableSkills.some((skill) => skill.skillId === id))) {
            try {
                const { listAddedSkills } = await import("@/services/api/skills");
                const refreshed = await listAddedSkills();
                availableSkills = refreshed.skills;
                setAddedSkills(refreshed.skills);
            } catch {
                // Keep locally cached skills if refresh fails
            }
        }
        const mergedSkillsMap = new Map<string, Skill>();
        for (const skill of [...availableSkills, ...mentionedSkills]) {
            if (skill.isAdded) mergedSkillsMap.set(skill.skillId, skill);
        }
        const combinedSkillIds = hasSkillLibraryAccess() ? Array.from(new Set([...selectedSkillIds.filter((id) => mergedSkillsMap.has(id)), ...mentionedSkills.map((skill) => skill.skillId)])) : [];
        const skillReferences = combinedSkillIds.flatMap((id) => (mergedSkillsMap.has(id) ? [mergedSkillsMap.get(id)!] : []));
        let runtime: CreationRuntime;
        try {
            runtime = await loadCreationRuntime();
        } catch (error) {
            toast.error(error instanceof Error ? error.message : t("create.page.runtimeLoadFailed"));
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        let skillExecution: Awaited<ReturnType<typeof runtime.skillRuntime.prepare>>;
        try {
            skillExecution = await runtime.skillRuntime.prepare({
                profile: "creation",
                prompt: expandCreationPrompt(text, references, attachments),
                skills: skillReferences,
                selectedSkillIds: combinedSkillIds,
            });
        } catch (error) {
            toast.error(error instanceof Error ? error.message : t("create.page.skillContextFailed"));
            releaseRetryLock();
            releaseSubmitGate();
            return;
        }
        const expandedPrompt = skillExecution.prompt;
        const referenceMetadata = skillExecution.metadata;
        const attachedSkillMentionRefs: CreationReference[] = skillReferences.map((skill) => ({
            id: `skill:${skill.skillId}`,
            nodeId: `skill:${skill.skillId}`,
            kind: "skill",
            label: skill.skillName,
            title: skill.skillName,
            text: skill.description,
            active: true,
            skill,
        }));
        const messageReferences = [...references, ...attachedSkillMentionRefs.filter((ref) => !references.some((existing) => existing.id === ref.id))];
        const editTargetId = editingMessageId;
        const editTargetIndex = editTargetId ? activeConversation.messages.findIndex((item) => item.id === editTargetId) : -1;
        const baseMessages = editTargetIndex >= 0 ? activeConversation.messages.slice(0, editTargetIndex) : activeConversation.messages;
        followLatestMessageRef.current = true;
        const userMessage = newMessage("user", text, { mode, model: selectedModel, attachments, references: messageReferences, settings });
        const assistantMessage = newMessage("assistant", "", { mode, model: selectedModel, status: mode === "text" && textStreaming ? "streaming" : "pending", settings, ...retryContext });
        const originConversationId = activeConversation.id;
        const updateOriginAssistant = (updater: (item: CreationMessage) => CreationMessage) => updateConversationMessage(originConversationId, assistantMessage.id, updater);
        const boundTaskIds = new Set<string>();
        const boundTaskIdsByBatchIndex = new Map<number, string>();
        const boundTasks = new Map<string, GenerationTask>();
        const bindTask = (task: GenerationTask) => {
            if (typeof task.clientContext?.batchIndex === "number") boundTaskIdsByBatchIndex.set(task.clientContext.batchIndex, task.id);
            boundTaskIds.add(task.id);
            activeGenerationTaskIdsRef.current.add(task.id);
            boundTasks.set(task.id, task);
            updateOriginAssistant((item) => ({
                ...item,
                generationStage: task.stage,
                generationStatus: task.status,
                generationMediaStage: task.mediaStage,
                generationProgress: typeof task.progress === "number" && Number.isFinite(task.progress) ? Math.round(task.progress) : undefined,
                syncInterrupted: undefined,
                generationOperation: task.operation,
                generationErrorCode: task.errorCode,
                taskIds: Array.from(new Set([...(item.taskIds || []), task.id])),
                clientOperationId: task.clientOperationId,
                retryOf: task.retryOf,
                attemptGroupId: task.attemptGroupId,
            }));
            if (abortRef.current === controller) {
                abortRef.current = null;
                setBusy(false);
                // 任务已经建出来了：提交阶段到此结束。立刻放闸，这样上一条还在生成时
                // 也能继续提交下一条，不必等它跑完。
                releaseSubmitGate();
            }
        };
        updateActive((conversation) => {
            const cutIndex = editTargetId ? conversation.messages.findIndex((item) => item.id === editTargetId) : -1;
            const kept = cutIndex >= 0 ? conversation.messages.slice(0, cutIndex) : conversation.messages;
            return {
                ...conversation,
                title: kept.length ? conversation.title : text.slice(0, 24),
                updatedAt: new Date().toISOString(),
                messages: [...kept, userMessage, assistantMessage],
            };
        });
        setEditingMessageId(null);
        setPrompt("");
        setAttachments([]);
        setDraftReferences([]);
        setBusy(true);
        const controller = new AbortController();
        const requestLifecycle = runtime.beginGenerationConsumer(controller.signal);
        abortRef.current = controller;
        const normalizedImage = mode === "image"
            ? imageProfile.parameters
                ? { size: ratio, quality, imageResolution, imageParameters, count }
                : normalizeImageValue(imageProfile, { size: ratio, quality, imageResolution, imageParameters, count }, resolveModelRequestConfig(config, selectedModel).interfaceType)
            : undefined;
        // #554 重构时误删了这行定义，导致视频提交在 try 外抛 ReferenceError：任务不会创建、卡片永久 pending。
        const normalizedVideo = mode === "video" ? normalizeVideoValue(videoProfile, { seconds, ratio, resolution: videoQuality }) : undefined;
        const requestConfig = {
            ...generationConfig,
            model: selectedModel,
            imageModel: selectedModel,
            imageResolution: normalizedImage?.imageResolution || imageResolution,
            imageParameters: normalizedImage?.imageParameters || imageParameters,
            videoModel: selectedModel,
            textModel: selectedModel,
            ...(mode === "image"
                ? { size: normalizedImage?.size || ratio, quality: normalizedImage?.quality || quality, count: normalizedImage?.count || count, videoSeconds: config.videoSeconds }
                : mode === "video"
                  ? { size: normalizedVideo?.ratio ?? ratio, videoSeconds: normalizedVideo?.seconds || seconds, vquality: (normalizedVideo?.resolution ?? videoQuality).replace(/p$/i, ""), ...resolveModelVideoBooleanOptions(config, selectedModel, { videoGenerateAudio: config.videoGenerateAudio, videoWatermark: config.videoWatermark }) }
                  : {}),
        };
        let handedOverToRecovery = false;
        try {
            if (mode === "text") {
                const result = await runtime.runGenerationOperationOnce(retryContext?.clientOperationId, () =>
                    runtime.runBackendGenerationTask({
                        mode: "text",
                        prompt: expandedPrompt,
                        config: requestConfig,
                        referenceImages,
                        referenceVideos,
                        referenceAudios,
                        textHistory: baseMessages.filter((item) => item.content.trim()).map((item) => ({ role: item.role, content: item.content })),
                        signal: requestLifecycle.signal,
                        metadata: { source: "create-page", conversationId: activeConversation.id, messageId: assistantMessage.id, ...referenceMetadata },
                        onTaskUpdate: bindTask,
                        streamText: textStreaming,
                        thinkingLevel: textThinkingRequest,
                        onTextDelta: textStreaming ? (value) => updateOriginAssistant((item) => ({ ...item, content: value })) : undefined,
                        ...retryContext,
                    }),
                );
                if (!result.text?.trim()) throw new Error(t("create.page.noTextResult"));
                updateOriginAssistant((item) => ({ ...item, content: result.text || "", reasoning: result.reasoning }));
            } else if (mode === "image") {
                const taskCount = Math.max(1, Math.min(imageBatchLimit, Math.floor(Number(count) || 1)));
                const settled = await runtime.runGenerationOperationOnce(retryContext?.clientOperationId, () =>
                    runtime.runBackendGenerationTaskBatch({
                        mode: "image",
                        prompt: expandedPrompt,
                        config: { ...requestConfig, count: "1" },
                        referenceImages,
                        signal: requestLifecycle.signal,
                        metadata: { source: "create-page", conversationId: activeConversation.id, messageId: assistantMessage.id, ...referenceMetadata },
                        onTaskUpdate: bindTask,
                        count: taskCount,
                        ...retryContext,
                    }),
                );
                if (requestLifecycle.signal.aborted) throw new DOMException("Aborted", "AbortError");
                const boundTaskIdList = Array.from(boundTaskIds);
                const generatedTasks = settled.flatMap((entry, batchIndex) => {
                    if (entry.status !== "fulfilled") return [];
                    return [
                        {
                            result: entry.value,
                            taskId: boundTaskIdsByBatchIndex.get(batchIndex) || boundTaskIdList[batchIndex],
                            batchIndex,
                        },
                    ];
                });
                const taskFailures = settled.filter((entry): entry is PromiseRejectedResult => entry.status === "rejected");
                const storedImages = await Promise.allSettled(
                    generatedTasks.map(async ({ result, taskId, batchIndex }) => {
                        if (!taskId) throw new Error(t("create.page.missingTaskId"));
                        const task = completedCreationGenerationTask(runtime, {
                            taskId,
                            task: boundTasks.get(taskId),
                            mode: "image",
                            prompt: expandedPrompt,
                            result,
                            conversationId: activeConversation.id,
                            messageId: assistantMessage.id,
                            batchIndex,
                            batchCount: taskCount,
                        });
                        const materialized = await runtime.consumeGenerationTaskMessage(
                            task,
                            assistantMessage.id,
                            async ({ resultUrls, resultStorageKeys, effectKey }) => {
                                await updateOriginAssistant(
                                    (item) =>
                                        runtime.applyGenerationConsumerEffect(item, effectKey, (current) => ({
                                            ...current,
                                            content: t("create.status.imageGenerated"),
                                            ...(resultUrls.length ? { resultUrls: Array.from(new Set([...(current.resultUrls || []), ...resultUrls])) } : {}),
                                            ...(resultStorageKeys.length ? { resultStorageKeys: Array.from(new Set([...(current.resultStorageKeys || []), ...resultStorageKeys])) } : {}),
                                        })).value,
                                );
                            },
                            { signal: requestLifecycle.signal },
                        );
                        const urls = runtime.generationTaskMaterializedUrls(materialized);
                        const storageKeys = runtime.generationTaskMaterializedStorageKeys(materialized);
                        if (!urls.length && !storageKeys.length) throw new Error(t("create.page.imageResultUnavailable"));
                        return { urls, storageKeys };
                    }),
                );
                const results = storedImages.flatMap((entry) => (entry.status === "fulfilled" ? [entry.value] : []));
                const resultUrls = results.flatMap(({ urls }) => urls);
                const resultStorageKeys = results.flatMap(({ storageKeys }) => storageKeys);
                const resourceFailures = storedImages.filter((entry): entry is PromiseRejectedResult => entry.status === "rejected");
                const failedCount = taskFailures.length + resourceFailures.length;
                const reasons = [...taskFailures, ...resourceFailures].map((entry) => entry.reason);
                const interrupted = reasons.find((reason) => !runtime.isGenerationTaskTerminalError(reason));
                if (interrupted || !results.length) {
                    // 一张图连接中断时，已返回的图片也不能让整批任务提前结束。
                    const reason = interrupted ?? reasons[0];
                    throw reason instanceof Error ? reason : new Error(t("create.page.noImageResult"));
                }
                const done = resultStorageKeys.length || resultUrls.length;
                if (failedCount) toast.warning(t("create.page.imagesPartiallyGenerated", { done, failed: failedCount }));
                updateOriginAssistant((item) => ({
                    ...item,
                    content: failedCount ? t("create.status.imagesPartiallyGenerated", { done, failed: failedCount }) : t("create.status.imageGenerated"),
                    ...(resultUrls.length ? { resultUrls: Array.from(new Set([...(item.resultUrls || []), ...resultUrls])) } : {}),
                    ...(resultStorageKeys.length ? { resultStorageKeys: Array.from(new Set([...(item.resultStorageKeys || []), ...resultStorageKeys])) } : {}),
                }));
            } else {
                const result = await runtime.runGenerationOperationOnce(retryContext?.clientOperationId, () =>
                    runtime.runBackendGenerationTask({
                        mode: "video",
                        prompt: expandedPrompt,
                        config: requestConfig,
                        referenceImages,
                        referenceVideos,
                        referenceAudios,
                        signal: requestLifecycle.signal,
                        metadata: { source: "create-page", conversationId: activeConversation.id, messageId: assistantMessage.id, videoEditOperation: videoOperation, ...referenceMetadata },
                        onTaskUpdate: bindTask,
                        ...retryContext,
                    }),
                );
                if (!result.video?.dataUrl) throw new Error(t("create.page.noVideoResult"));
                const taskId = Array.from(boundTaskIds)[0];
                if (!taskId) throw new Error(t("create.page.missingTaskId"));
                const task = completedCreationGenerationTask(runtime, { taskId, task: boundTasks.get(taskId), mode: "video", prompt: expandedPrompt, result, conversationId: activeConversation.id, messageId: assistantMessage.id });
                const materialized = await runtime.consumeGenerationTaskMessage(
                    task,
                    assistantMessage.id,
                    async ({ resultUrls, resultStorageKeys, effectKey }) => {
                        await updateOriginAssistant(
                            (item) =>
                                runtime.applyGenerationConsumerEffect(item, effectKey, (current) => ({
                                    ...current,
                                    status: "done" as const,
                                    content: t("create.status.videoGenerated"),
                                    resultUrls,
                                    ...(resultStorageKeys.length ? { resultStorageKeys } : {}),
                                })).value,
                        );
                    },
                    { signal: requestLifecycle.signal },
                );
                if (!runtime.generationTaskMaterializedUrls(materialized)[0]) throw new Error(t("create.page.videoResultUnavailable"));
            }
            updateOriginAssistant((item) => ({ ...item, status: "done" }));
        } catch (error) {
            if (runtime.isGenerationTaskCancelled(error, requestLifecycle.signal)) {
                updateOriginAssistant((item) => ({ ...item, status: "cancelled", content: t("create.status.stopped") }));
                return;
            }
            if (boundTaskIds.size && !runtime.isGenerationTaskTerminalError(error)) {
                // 任务已在后端建立，只是页面没等到终态或没读到结果（轮询中断、网络抖动、结果下载失败）：
                // 这不是生成失败。交给恢复监听继续跟进原任务；默认引导重新生成会让用户再付一次费。
                handedOverToRecovery = true;
                console.warn("创作任务等待中断，转交恢复监听继续跟进原任务", error);
                updateOriginAssistant((item) => ({ ...item, status: "pending", syncInterrupted: true, error: undefined, errorKind: undefined, createdAt: assistantMessage.createdAt }));
                return;
            }
            const message = generationErrorMessage(error);
            const failedTask = runtime.isGenerationTaskTerminalError(error) ? error.task : undefined;
            updateOriginAssistant((item) => ({
                ...item,
                status: "error",
                error: message,
                errorKind: boundTaskIds.size ? "task" : undefined,
                mediaRecoverable: failedTask?.canRecoverMedia || undefined,
                generationStatus: failedTask?.status ?? item.generationStatus,
                generationErrorCode: item.generationErrorCode || generationErrorCode(error),
                generationOperation: item.generationOperation || (mode === "video" ? videoOperation : mode),
                createdAt: assistantMessage.createdAt,
                content: t("create.status.failed"),
            }));
        } finally {
            for (const taskId of boundTaskIds) activeGenerationTaskIdsRef.current.delete(taskId);
            if (handedOverToRecovery) setRecoveryEpoch((value) => value + 1);
            requestLifecycle.release();
            releaseRetryLock();
            releaseSubmitGate();
            if (abortRef.current === controller) {
                abortRef.current = null;
                setBusy(false);
            }
        }
    };

    useEffect(() => {
        if (!retrySequence) return;
        const pending = pendingRetryRef.current;
        if (!pending) return;
        pendingRetryRef.current = null;
        void submit(pending.context, pending.lockKey);
    }, [retrySequence]);

    const startNewConversation = () => {
        if (busy || openingCanvas || !conversationStorageReady) return activeId;
        const next = newConversation();
        setAgentMode(false);
        followLatestMessageRef.current = true;
        setConversations((current) => [next, ...current]);
        setActiveId(next.id);
        setPrompt("");
        setAttachments([]);
        setDraftReferences([]);
        setHistoryOpen(false);
        return next.id;
    };

    const continueOnCanvas = async (selectedAssetIds?: string[]) => {
        if (!activeConversation || openingCanvasRef.current) return;
        openingCanvasRef.current = true;
        setOpeningCanvas(true);
        const scope = getActiveUserScope();
        const source = activeConversation;
        try {
            const assets = useAssetStore.getState().assets;
            const generatedAssetIds =
                selectedAssetIds ||
                source.messages.flatMap((item) => {
                    const resultStorageKeys = item.resultStorageKeys || [];
                    const resultUrls = item.resultUrls || [];
                    if (!resultStorageKeys.length && !resultUrls.length) return [];
                    const ids = creationResultAssetIds(assets, { messageId: item.id, taskIds: item.taskIds || [], resultUrls, resultStorageKeys });
                    if (ids.length !== Math.max(resultStorageKeys.length, resultUrls.length)) throw new Error(t("create.page.handoffAssetsPending"));
                    return ids;
                });
            const referenceKeys = new Set(source.messages.flatMap((item) => (item.attachments || []).map((attachment) => attachment.storageKey).filter(Boolean)));
            const referenceAssetIds = assets.filter((asset) => (asset.kind === "image" || asset.kind === "video") && asset.data.storageKey && referenceKeys.has(asset.data.storageKey)).map((asset) => asset.id);
            const assetIds = [...generatedAssetIds, ...referenceAssetIds];
            if (assetIds.length) await saveRemoteUserDataNow([]);
            const result = await continueCreationConversationOnCanvas(source);
            if (scope !== getActiveUserScope()) return;
            const next = updateCreationConversationSnapshot(conversationsRef.current, source.id, (item) => ({ ...item, canvasId: result.id }));
            conversationsRef.current = next;
            setConversations(next);
            await saveConversationHistory(next);
            if (scope !== getActiveUserScope()) return;
            if (result.syncError) toast.warning(t("create.page.handoffSyncPending"));
            const params = new URLSearchParams({ conversation: result.sessionId });
            if (assetIds.length) {
                params.set("mode", "handoff");
                [...new Set(assetIds)].forEach((id) => params.append("asset", id));
            }
            navigate(workspacePath(`/canvas/${result.id}?${params.toString()}`));
        } catch (cause) {
            if (scope === getActiveUserScope()) toast.error(cause instanceof Error ? cause.message : t("create.page.handoffFailed"));
        } finally {
            openingCanvasRef.current = false;
            setOpeningCanvas(false);
        }
    };

    const selectConversation = (conversation: CreationConversation) => {
        if (busy || openingCanvas || !conversationStorageReady) return;
        setAgentMode(false);
        followLatestMessageRef.current = true;
        setActiveId(conversation.id);
        setPrompt("");
        setAttachments([]);
        setDraftReferences([]);
        setHistoryOpen(false);
    };

    const selectConversationRoute = useCreationConversationRoute({
        scope: activeConversationScope,
        ready: conversationReady,
        activeId,
        canSelect: !busy && !openingCanvas,
        ids: conversations.map((conversation) => conversation.id),
        onSelect: (id) => {
            const conversation = conversationsRef.current.find((item) => item.id === id);
            if (conversation) selectConversation(conversation);
        },
        onNew: startNewConversation,
    });
    const startNewConversationFromHistory = () => selectConversationRoute(startNewConversation());
    const selectConversationFromHistory = (conversation: CreationConversation) => {
        if (busy || openingCanvas || !conversationStorageReady) return;
        selectConversation(conversation);
        selectConversationRoute(conversation.id);
    };

    const confirmDeleteConversation = (conversation: CreationConversation) => {
        const session = historySessionRef.current;
        const scope = getActiveUserScope();
        const title = conversation.title.trim() || t("create.conversation.untitled");
        const label = title.length > 32 ? `${title.slice(0, 32)}...` : title;
        modal.confirm({
            className: "workspace-modal workspace-modal-compact",
            title: t("create.page.deleteTitle"),
            content: t("create.page.deleteContent", { title: label }),
            okText: t("create.history.delete"),
            okButtonProps: { danger: true },
            cancelText: t("create.page.deleteKeep"),
            onOk: async () => {
                try {
                    if (!session || session !== historySessionRef.current || scope !== getActiveUserScope()) throw new Error("账号已切换");
                    const remaining = removeCreationConversationSnapshot(conversationsRef.current, conversation.id);
                    const sortedRemaining = [...remaining].sort((left, right) => conversationTimestamp(right.updatedAt) - conversationTimestamp(left.updatedAt));
                    const fallback = sortedRemaining.find((item) => item.messages.length > 0) || sortedRemaining[0] || newConversation();
                    const next = remaining.length ? remaining : [fallback];
                    await session.remove(conversation.id, next);
                    if (session !== historySessionRef.current || scope !== getActiveUserScope()) return;
                    void session.sync();
                    conversationsRef.current = next;
                    setConversations(next);
                    if (activeIdRef.current === conversation.id) {
                        followLatestMessageRef.current = true;
                        activeIdRef.current = fallback.id;
                        setActiveId(fallback.id);
                        selectConversationRoute(fallback.id);
                        setPrompt("");
                        setAttachments([]);
                        setDraftReferences([]);
                    }
                    toast.success(t("create.page.deleted"));
                } catch (error) {
                    toast.error(error instanceof Error ? error.message : t("create.page.deleteFailed"));
                    throw error;
                }
            },
        });
    };

    const renameConversationTitle = (conversation: CreationConversation, title: string) => {
        const nextTitle = title.trim().slice(0, 120);
        if (!nextTitle || nextTitle === conversation.title.trim()) return;
        const next = updateCreationConversationSnapshot(conversationsRef.current, conversation.id, (item) => ({ ...item, title: nextTitle }));
        conversationsRef.current = next;
        setConversations(next);
        void saveConversationHistory(next).catch((error) => toast.error(error instanceof Error ? error.message : t("create.page.renameFailed")));
    };

    const restoreMessageDraft = (item: CreationMessage) => {
        const nextMode = item.mode || "text";
        const nextSettings = item.settings;
        selectMode(nextMode);
        setPrompt(item.content);
        setAttachments(item.attachments ? [...item.attachments] : []);
        setDraftReferences(item.references ? [...item.references] : []);
        if (item.model) updateConfig(nextMode === "text" ? "textModel" : nextMode === "image" ? "imageModel" : "videoModel", item.model);
        if (!nextSettings) return;
        setRatio(nextSettings.ratio);
        setSeconds(nextSettings.seconds);
        setQuality(nextSettings.quality);
        setVideoQuality(nextSettings.videoQuality);
        setCount(nextSettings.count);
        if (nextMode === "image") rememberImageSettings({ ratio: nextSettings.ratio, quality: nextSettings.quality, count: nextSettings.count });
        if (nextMode === "video") rememberVideoSettings({ ratio: nextSettings.ratio, seconds: nextSettings.seconds, videoQuality: nextSettings.videoQuality });
    };

    const retryFailedMessage = async (item: CreationMessage, index: number) => {
        const previous = item.role === "assistant" ? activeConversation?.messages[index - 1] : item;
        if (!previous?.content || busy) return;
        const retryOf = item.taskIds?.[0];
        const restoreForRetry = () => {
            followLatestMessageRef.current = true;
            restoreMessageDraft(previous);
            const removedIds = new Set([item.id, previous.id]);
            if (activeConversation)
                void historySessionRef.current?.removeMessages(activeConversation.id, [...removedIds]).catch((error: unknown) => setHistorySync({ phase: "error", message: error instanceof Error ? error.message : "本地删除记录保存失败" }));
            updateActive((conversation) => {
                const messages = conversation.messages.filter((message) => !removedIds.has(message.id));
                const firstPrompt = messages.find((message) => message.role === "user")?.content.trim();
                return { ...conversation, title: firstPrompt ? firstPrompt.slice(0, 24) : t("create.conversation.untitled"), updatedAt: new Date().toISOString(), messages };
            });
        };
        if (!retryOf) {
            restoreForRetry();
            return;
        }
        if (retryPreparingRef.current.has(retryOf)) return;
        retryPreparingRef.current.add(retryOf);
        try {
            const runtime = await loadCreationRuntime();
            const attemptGroupId = item.attemptGroupId || item.retryOf || retryOf;
            const context: CreationRetryContext = {
                ...(await runtime.createGenerationRetryContext(retryOf, attemptGroupId)),
                ...(item.taskIds && item.taskIds.length > 1 ? { retryContextsByBatchIndex: await runtime.createGenerationBatchRetryContexts(item.taskIds, attemptGroupId) } : {}),
            };
            restoreForRetry();
            pendingRetryRef.current = { context, lockKey: retryOf };
            setRetrySequence((current) => current + 1);
        } catch (error) {
            retryPreparingRef.current.delete(retryOf);
            toast.error(generationErrorMessage(error));
        }
    };

    // 作品可能已经生成（页面只是没拿到结果，或仍在重连），或上游超时后费用不确定时，重新生成会提交新任务并再次扣费，先确认。
    const regenerateMessage = (item: CreationMessage, index: number) => {
        const resultMayExist = creationMessageNeedsResultSync(item) || Boolean(item.syncInterrupted && (item.status === "pending" || item.status === "streaming"));
        const costUncertain = item.status === "error" && isGenerationCostUncertainError(item.error);
        if (!resultMayExist && !costUncertain) {
            void retryFailedMessage(item, index);
            return;
        }
        modal.confirm({
            className: "workspace-modal workspace-modal-compact",
            title: t(resultMayExist ? "create.page.regenerateTitle" : "create.page.regenerateUncertainTitle"),
            content: t(resultMayExist ? "create.page.regenerateContent" : "create.page.regenerateUncertainContent"),
            okText: t("create.page.regenerateConfirm"),
            cancelText: t("create.page.regenerateCancel"),
            onOk: () => retryFailedMessage(item, index),
        });
    };

    const createVariant = (item: CreationMessage, index: number) => {
        const previous = item.role === "assistant" ? activeConversation?.messages[index - 1] : item;
        if (!previous?.content || busy) return;
        restoreMessageDraft(previous);
    };

    if ((!hydrated || !activeConversation) && conversationStorageError) {
        return (
            <div className="grid h-full place-items-center">
                <div className="text-center">
                    <p role="alert" className="mb-3 text-sm text-foreground/65">
                        创作记录读取失败：{conversationStorageError}
                    </p>
                    <Button
                        onClick={() => {
                            setConversationStorageError("");
                            setConversationLoadAttempt((attempt) => attempt + 1);
                        }}
                    >
                        重试
                    </Button>
                </div>
            </div>
        );
    }
    if (!hydrated || !activeConversation)
        return (
            <div className="grid h-full place-items-center">
                <Spin />
            </div>
        );

    const handleThreadScroll = () => {
        const container = threadScrollRef.current;
        if (!container) return;
        followLatestMessageRef.current = container.scrollHeight - container.scrollTop - container.clientHeight <= 160;
        if (isEmpty) {
            // Keep the original editor in flow: changing its height here feeds
            // scroll anchoring back into this handler and causes flicker.
            const bottom = launchpadRef.current?.getBoundingClientRect().bottom;
            if (bottom === undefined) return;
            const remaining = bottom - container.getBoundingClientRect().top;
            if (remaining < -16) setLaunchpadCondensed(true);
            else if (remaining > 24 || container.scrollTop <= 24) setLaunchpadCondensed(false);
        }
    };

    const generationActive = activeConversation.messages.some((message) => message.role === "assistant" && message.status === "pending");
    const canReferencePreviousImage =
        mode === "image" &&
        maxReferences > 0 &&
        !attachments.some((attachment) => creationAttachmentKind(attachment) === "image") &&
        activeConversation.messages.some((message) => message.mode === "image" && message.status === "done" && (message.resultStorageKeys?.length || message.resultUrls?.length));
    const startPrompt = (nextMode: CreationMode, nextPrompt: string) => {
        setHomeMode("generate");
        setAgentMode(false);
        selectMode(nextMode);
        setPrompt(nextPrompt);
        threadScrollRef.current?.scrollTo({ top: 0, behavior: reducedMotion ? "auto" : "smooth" });
        window.requestAnimationFrame(() => composerFocusRef.current?.focus({ preventScroll: true }));
    };

    const applyLandingChange = (change: LandingChange, append = false) => {
        setPendingChange(null);
        const next = change.prompt === undefined ? prompt : append ? `${prompt}\n\n${change.prompt}` : change.prompt;
        startPrompt(change.mode, next);
    };
    const requestLandingChange = (change: LandingChange) => {
        if (busy || referenceDropBusy || referenceReplacementBusy) {
            toast.info(t("create.landing.waitForComposer"));
            return;
        }
        if ((change.prompt !== undefined && prompt.trim() && change.prompt !== prompt) || (attachments.length && change.mode !== mode)) {
            setPendingChange(change);
            return;
        }
        applyLandingChange(change);
    };

    const composerProps = {
        mode,
        prompt,
        setPrompt,
        busy,
        generationActive,
        referenceReplacementBusy,
        referenceDropBusy,
        onReferenceDrop: addComposerReferences,
        attachments,
        referenceImageSize,
        maxReferences,
        references: mentionReferences,
        onRemoveAttachment: removeAttachment,
        onClearAttachments: clearAttachments,
        onClearComposer: clearComposer,
        onReorderAttachments: reorderAttachments,
        onReplaceAttachment: replaceReferenceFromTrack,
        onReplaceReferenceFiles: replaceReferenceFromFiles,
        onOpenLibrary: openReferenceLibrary,
        onDropSlotFiles: handleDropSlotFiles,
        referenceError: referenceCompatibilityError,
        editingMessageActive: Boolean(editingMessageId),
        onCancelEdit: () => {
            setEditingMessageId(null);
            setPrompt("");
        },
        onModeChange: selectMode,
        onAgentSelect: !workspaceTeamId
            ? () => {
                  if (!isEmpty) startNewConversationFromHistory();
                  setAgentMode(true);
              }
            : undefined,
        model: selectedModel,
        modelRequirements,
        imageProfile,
        videoProfile,
        config: generationConfig,
        onModelChange: (value: string) => updateConfig(mode === "text" ? "textModel" : mode === "image" ? "imageModel" : "videoModel", value),
        ratio,
        setRatio: setComposerRatio,
        seconds,
        setSeconds: setComposerSeconds,
        quality,
        setQuality: setComposerQuality,
        imageResolution,
        setImageResolution: setComposerImageResolution,
        imageParameters,
        setImageParameters: (value: string) => {
            setImageParameters(value);
            rememberImageSettings({ model: selectedModel, imageParameters: value });
        },
        setTransparentBackground: (value: string) => useConfigStore.getState().updateConfig("transparentBackground", value),
        videoQuality,
        setVideoQuality: setComposerVideoQuality,
        count,
        setCount: setComposerCount,
        textStreaming,
        setTextStreaming,
        textThinkingLevels,
        textThinkingLevel,
        textThinkingRequest,
        setTextThinkingLevel,
        promptOptimizerProvider,
        canUseSkills: canUseSkills && !workspaceTeamId,
        selectedSkills,
        selectedSkillIds,
        onOpenSkills: openCreationSkills,
        onRemoveSkill: toggleCreationSkill,
        composerFocusRef,
        onPromptFocus: loadAddedSkills,
        onSubmit: () => {
            if (prompt.trim() && !busy && !referenceReplacementBusy) trackSiteTrafficAction(mode === "text" ? "creation_submit_text" : mode === "image" ? "creation_submit_image" : "creation_submit_video");
            void submit();
        },
    };

    const showHistorySyncBanner = historySync.phase === "error" || historySync.phase === "conflict" || Boolean(historySync.unresolvedCount) || Boolean(historySync.message);
    const studioModePicker = useBottomControls ? (
        <StudioModePicker
            active={agentMode ? "agent" : mode}
            onChange={(next) => {
                if (landingHome && next !== "agent") {
                    requestLandingChange({ mode: next });
                    return;
                }
                setAgentMode(next === "agent");
                if (next !== "agent") selectMode(next);
            }}
        />
    ) : null;
    const historyTrigger = (
        <button type="button" className="creation-history-entry" aria-label={t("create.page.viewHistory")} aria-expanded={historyOpen} onClick={() => setHistoryOpen(true)}>
            <History aria-hidden="true" />
            <span>{t("create.history.title")}</span>
        </button>
    );

    return (
        <>
            {landingHome && pendingChange && (
                <CreationPromptChoice
                    change={pendingChange}
                    canAppend={pendingChange.prompt !== undefined && !!prompt.trim() && pendingChange.prompt !== prompt}
                    showReferenceWarning={attachments.length > 0 && pendingChange.mode !== mode}
                    onCancel={() => setPendingChange(null)}
                    onApply={(append) => applyLandingChange(pendingChange, append)}
                />
            )}
            <div className={cn("creation-home relative flex h-full min-h-0 flex-col overflow-hidden", landingHome && isEmpty && "creation-landing")}>
                <p role="status" aria-live="polite" className={showHistorySyncBanner ? "relative z-10 mx-auto px-4 py-1 text-xs text-foreground/55" : "sr-only"}>
                    <span title={historySync.message}>{t(`create.historySync.${historySync.phase}`)}</span>
                    {historySync.message ? <span> · {historySync.message}</span> : null}
                    {historySync.phase === "error" ? (
                        <button type="button" className="ml-2 underline" onClick={() => void historySessionRef.current?.sync()}>
                            {t("create.historySync.retry")}
                        </button>
                    ) : null}
                    <CreationHistoryConflicts key={activeConversationScope} session={historySessionRef.current} status={historySync} busy={busy} />
                </p>
                {conversationStorageError ? (
                    <p role="status" className="relative z-10 mx-auto mb-3 max-w-3xl px-4 text-xs text-foreground/55">
                        本地历史读取失败，当前会话仍保留。 {conversationStorageError}{" "}
                        <button
                            type="button"
                            className="underline underline-offset-2"
                            onClick={() => {
                                setConversationStorageError("");
                                setConversationLoadAttempt((attempt) => attempt + 1);
                            }}
                        >
                            重试
                        </button>
                    </p>
                ) : null}
                {isEmpty ? (
                    <>
                        <AnimatePresence>
                            {launchpadCondensed && !agentMode && !showCanvases ? (
                                <motion.div
                                    className="creation-floating-prompt"
                                    key="floating-prompt"
                                    style={{ x: "-50%" }}
                                    initial={{ opacity: 0, y: -12, scale: 0.97 }}
                                    animate={{ opacity: 1, y: 0, scale: 1 }}
                                    exit={{ opacity: 0, y: -8, scale: 0.98 }}
                                    transition={reducedMotion ? { duration: 0 } : { type: "spring", stiffness: 360, damping: 32, mass: 0.8 }}
                                >
                                    <PenLine aria-hidden="true" />
                                    <input aria-label={t("create.page.quickEditLabel")} placeholder={t("create.page.quickEditPlaceholder")} value={prompt} disabled={busy || referenceReplacementBusy} onChange={(event) => setPrompt(event.target.value)} />
                                    <Tooltip title={t("create.page.expandComposer")}>
                                        <button
                                            type="button"
                                            aria-label={t("create.page.expandComposer")}
                                            onClick={() => {
                                                threadScrollRef.current?.scrollTo({ top: 0, behavior: reducedMotion ? "auto" : "smooth" });
                                                composerFocusRef.current?.focus({ preventScroll: true });
                                            }}
                                        >
                                            <Maximize2 />
                                        </button>
                                    </Tooltip>
                                </motion.div>
                            ) : null}
                        </AnimatePresence>
                        <main ref={threadScrollRef} onScroll={handleThreadScroll} className="creation-home-scroll creation-scrollbar relative z-10">
                            <section ref={launchpadRef} className="creation-launchpad" aria-label={t("create.page.launchpadLabel")}>
                                <header className="creation-start-heading">
                                    <div>
                                        <h1>{themeHomeHeading || t(landingHome ? "create.page.commerceHeading" : "create.page.heading", { brand: brandName })}</h1>
                                        <p>{t(landingHome ? "create.page.commerceSubheading" : "create.page.subheading")}</p>
                                    </div>
                                </header>
                                {useBottomControls ? (
                                    <SegmentedControl<"generate" | "canvas">
                                        className={landingHome ? "creation-landing-switch" : "studio-home-switch"}
                                        ariaLabel={t("create.page.launchpadLabel")}
                                        value={homeMode}
                                        onChange={setHomeMode}
                                        options={[
                                            { value: "generate", label: t("create.studio.generate"), icon: landingHome && <WandSparkles size={15} aria-hidden /> },
                                            { value: "canvas", label: t("nav.tools.canvas"), icon: landingHome && <PanelsTopLeft size={15} aria-hidden /> },
                                        ]}
                                    />
                                ) : null}
                                {showCanvases ? <CreationRecentCanvases onRequireLogin={() => openAuth()} /> : null}
                                <div hidden={showCanvases} className={cn("creation-composer-stage is-home-mode", agentMode && "is-agent-mode")}>
                                    <CreationModeCard
                                        mode={mode}
                                        agentActive={agentMode}
                                        headerAction={historyTrigger}
                                        onAgentSelect={() => setAgentMode(true)}
                                        onModeChange={(next) => {
                                            setAgentMode(false);
                                            selectMode(next);
                                        }}
                                    >
                                        {agentMode ? (
                                            <CreationAgentEntry
                                                modeSwitcher={
                                                    <CreationModeDropdown
                                                        mode="agent"
                                                        onModeChange={(next) => {
                                                            setAgentMode(false);
                                                            selectMode(next);
                                                        }}
                                                        onAgentSelect={() => setAgentMode(true)}
                                                    />
                                                }
                                            />
                                        ) : (
                                            <div className="creation-empty-composer">
                                                <CreationComposer {...composerProps} variant="empty" />
                                            </div>
                                        )}
                                    </CreationModeCard>
                                </div>
                            </section>
                            {landingHome && <CreationLandingTools hidden={showCanvases} onPick={requestLandingChange} />}
                            {!workspaceTeamId && !landingHome && !showCanvases && <MediaParseShortcut />}
                            {!workspaceTeamId && !landingHome && !showCanvases && (
                                <CreationEmptySuggest
                                    studio={studioHome}
                                    onStartPrompt={startPrompt}
                                    onRequireLogin={() => openAuth()}
                                    onOpenLibrary={() => {
                                        if (!requireCreationLogin()) return;
                                        setAgentMode(false);
                                        selectMode("image");
                                        setLibraryOpen(true);
                                    }}
                                />
                            )}
                            {workspaceTeamId ? <CreationRecentCanvases onRequireLogin={() => openAuth()} /> : null}
                            {!workspaceTeamId && effectiveHomeHallMode === "both" ? (
                                <div className="mx-auto mt-8 flex w-[min(1180px,100%)] items-center justify-between gap-3">
                                    <SegmentedControl
                                        ariaLabel="切换发现广场与灵感大厅"
                                        value={bothActiveHall}
                                        onChange={(value) => setBothActiveHall(value as "discover" | "inspirations")}
                                        options={[
                                            { label: "发现广场 · 画布模板", value: "discover" },
                                            { label: "灵感大厅 · 提示词库", value: "inspirations" },
                                        ]}
                                    />
                                </div>
                            ) : null}
                            <Suspense
                                fallback={
                                    <div className="creation-hall-loading" role="status">
                                        {t("create.page.hallLoading")}
                                    </div>
                                }
                            >
                                {!workspaceTeamId && (effectiveHomeHallMode === "discover" || (effectiveHomeHallMode === "both" && bothActiveHall === "discover")) ? <DiscoverHall /> : null}
                                {!workspaceTeamId && (effectiveHomeHallMode === "inspirations" || (effectiveHomeHallMode === "both" && bothActiveHall === "inspirations")) ? (
                                    <InspirationHall landing={landingHome} onUse={(item) => (landingHome ? requestLandingChange({ mode: item.mode, title: item.title, prompt: fillablePrompt(item) }) : startPrompt(item.mode, fillablePrompt(item)))} />
                                ) : null}
                            </Suspense>
                            {!workspaceTeamId && <PersonalSpaceCreditOverview />}
                            {inspirationSourcesVisible && (effectiveHomeHallMode === "inspirations" || (effectiveHomeHallMode === "both" && bothActiveHall === "inspirations")) ? (
                                <div className="creation-source-notice">
                                    <details>
                                        <summary>{t("create.page.sourcesSummary")}</summary>
                                        {declaredInspirationSources().map((source) => (
                                            <p key={source.name ?? source.label}>
                                                {source.notice}
                                                {source.repository ? (
                                                    <>
                                                        {" "}
                                                        <a href={source.repository} target="_blank" rel="noreferrer">
                                                            {source.name} · {source.license}
                                                        </a>
                                                    </>
                                                ) : null}
                                            </p>
                                        ))}
                                    </details>
                                </div>
                            ) : null}
                        </main>
                    </>
                ) : (
                    <div className="creation-thread-workbench">
                        <CreationWorkspaceToolbar
                            onNewConversation={startNewConversationFromHistory}
                            onOpenHistory={() => setHistoryOpen(true)}
                            shots={videoShots}
                            onJumpToShot={jumpToShot}
                            onContinueCanvas={() => void continueOnCanvas()}
                            openingCanvas={openingCanvas}
                        />
                        <main ref={threadScrollRef} onScroll={handleThreadScroll} className="creation-thread-scroll creation-scrollbar">
                            <section className="creation-thread-stage">
                                <div className="creation-results">
                                    {activeConversation.messages.map((item, index) => (
                                        <div key={item.id} id={`creation-shot-${item.id}`} className="creation-thread-message">
                                            <CreationMessageView
                                                item={item}
                                                shotNumber={creationVideoShotOrdinal(videoShots, item)}
                                                onRetryFailure={() => regenerateMessage(item, index)}
                                                onRefreshResult={() => void refreshMessageResult(item)}
                                                onRecoverMedia={() => void recoverMessageMedia(item)}
                                                refreshingResult={resultRefreshIds.has(item.id)}
                                                onCreateVariant={() => createVariant(item, index)}
                                                onUseImageReference={(image) => void addComposerReferences({ kind: "result", image })}
                                                imageReferenceBusy={busy || referenceReplacementBusy || referenceDropBusy}
                                                onContinueCanvas={(ids) => void continueOnCanvas(ids)}
                                                openingCanvas={openingCanvas}
                                                onEditUserMessage={(text) => {
                                                    const targetMode: CreationMode = workspaceTeamId ? "text" : item.mode || "text";
                                                    setEditingMessageId(item.id);
                                                    setAgentMode(false);
                                                    selectMode(targetMode);
                                                    if (item.model && selectableModelsByCapability(config, targetMode).includes(item.model)) {
                                                        updateConfig(targetMode === "text" ? "textModel" : targetMode === "image" ? "imageModel" : "videoModel", item.model);
                                                    }
                                                    if (item.settings) {
                                                        if (item.settings.ratio) setRatio(item.settings.ratio);
                                                        if (item.settings.seconds) setSeconds(item.settings.seconds);
                                                        if (item.settings.quality) setQuality(item.settings.quality);
                                                        if (item.settings.videoQuality) setVideoQuality(item.settings.videoQuality);
                                                        if (item.settings.count) setCount(item.settings.count);
                                                    }
                                                    const restoredAttachments = item.attachments ? [...item.attachments] : [];
                                                    attachmentsRef.current = restoredAttachments;
                                                    setAttachments(restoredAttachments);
                                                    const restoredSkillIds = (item.references || []).filter((ref) => ref.kind === "skill" && ref.skill?.skillId).map((ref) => ref.skill!.skillId);
                                                    setSelectedSkillIds(restoredSkillIds);
                                                    setPrompt(text);
                                                    window.requestAnimationFrame(() => composerFocusRef.current?.focus());
                                                }}
                                            />
                                        </div>
                                    ))}
                                </div>
                            </section>
                        </main>
                        <section className="creation-thread-composer">
                            <CreationComposer {...composerProps} variant="thread" placeholderOverride={canReferencePreviousImage ? "描述新画面，修改之前的图请先点「用作参考图」" : undefined} />
                        </section>
                    </div>
                )}
            </div>
            <CreationHistoryDrawer
                open={historyOpen}
                conversations={historyConversations}
                activeId={activeConversation.id}
                onNew={startNewConversationFromHistory}
                onClose={() => setHistoryOpen(false)}
                onSelect={selectConversationFromHistory}
                onDelete={confirmDeleteConversation}
                onRename={renameConversationTitle}
            />
            {canUseSkills && !workspaceTeamId ? (
                <CreationSkillModal open={skillsOpen} installedSkills={addedSkills} selectedSkillIds={selectedSkillIds} onClose={() => setSkillsOpen(false)} onToggle={toggleCreationSkill} onInstalledSkillsChange={setAddedSkills} />
            ) : null}
            {libraryOpen ? (
                <Suspense fallback={null}>
                    <AssetLibraryPickerModal
                        remoteLibrary
                        remoteKind={workspaceTeamId ? "text" : undefined}
                        confirmLabel={workspaceTeamId ? (count) => `插入文本（${count}）` : undefined}
                        acceptRemoteItems
                        remoteItemDisabledReason={workspaceTeamId ? (asset) => creationLibraryDisabledReason(mode, asset.kind, videoReferenceLimits, true) : undefined}
                        open={libraryOpen}
                        items={libraryItems}
                        categoryLabels={{ ...creationAssetCategoryLabels, ...externalAssetSources.categoryLabels }}
                        folders={externalAssetSources.folders}
                        initialSelectedIds={attachments.flatMap((item) => (item.id.startsWith("asset:") ? [item.id.slice(6)] : item.id.startsWith("external:") ? [item.id] : []))}
                        upload={
                            workspaceTeamId
                                ? undefined
                                : {
                                      accept: creationUploadAccept(mode),
                                      description: mode === "text" ? t("create.page.uploadHintText") : mode === "video" ? t("create.page.uploadHintVideo") : t("create.page.uploadHintImage"),
                                      onUpload: uploadLibraryAssets,
                                      external: {
                                          accept: "image/*",
                                          description: t("create.page.uploadHintEagle"),
                                          onUpload: (files, folderId) => {
                                              if (!requireCreationLogin()) return Promise.resolve([]);
                                              return externalAssetSources.uploadExternalFiles(files, folderId);
                                          },
                                      },
                                  }
                        }
                        onClose={() => {
                            pendingFrameSlotRef.current = null;
                            setLibraryOpen(false);
                        }}
                        onConfirm={handleLibrarySelect}
                    />
                </Suspense>
            ) : null}
        </>
    );
}

function MediaParseShortcut() {
    const { t } = useTranslation();
    const { data } = useQuery(mediaParseQuery);
    if (!data?.enabled || !data.home) return null;
    return (
        <div className="mx-auto mt-4 flex justify-center">
            <Link to="/toolbox/media-parse" className="inline-flex items-center gap-2 rounded-full border border-border bg-background px-4 py-2 text-sm text-foreground transition-colors hover:bg-muted">
                <Link2 className="size-4 text-primary" aria-hidden="true" />
                <span className="font-semibold">{t("nav.pageTitles.mediaParse")}</span>
                <span className="text-muted-foreground">粘贴链接，提取素材</span>
            </Link>
        </div>
    );
}
