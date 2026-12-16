import { videoWorkspace } from "@/lib/commerce-workspace";
import { App } from "antd";
import { ApiError } from "@/services/api/request";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import {
    addVideoReplicationAsset,
    analyzeVideoReplication,
    createVideoReplicationProject,
    deleteVideoReplicationAsset,
    deleteVideoReplicationProject,
    getVideoReplicationProject,
    updateVideoReplicationProject,
    listVideoReplicationProjects,
    type VideoReplicationProject,
} from "@/services/api/video-replication";
import { deleteViralScriptBatch, saveViralScript, saveViralStory, type ViralStudioStory, type ViralStoryText, type ViralGenerateInput, type ViralInsight, type ViralPlanOptions, type ViralScript, type ViralStudioAssetSelection } from "@/services/api/viral-plan";
import { submitViralVideo } from "./viral-submission";
import { durationValues } from "./replication-strategy";
import { DEFAULT_VIRAL_OPTIONS, EMPTY_INSIGHT, normalizeViralAnalysis, normalizeViralInsight, normalizeViralOptions, normalizeViralProductEntryPace, planViralSegments, viralPreviewSegments, viralMaterialLimit, viralOptionsKey, viralCreativeKey, viralStudioChoicesKey } from "./viral-plan-model";
import type { EcommerceVideoState } from "./use-ecommerce-video";

export function useViralPlan(state: EcommerceVideoState, lockModel = false) {
    const { message, modal } = App.useApp();
    const user = state.draftOwner;
    const account = useUserStore((s) => s.user?.id || "");
    const [project, setProject] = useState<VideoReplicationProject | null>(null);
    const [options, setOptions] = useState<ViralPlanOptions>(DEFAULT_VIRAL_OPTIONS);
    const [step, setStep] = useState(0);
    const [confirmed, setConfirmed] = useState(false);
    const [seconds, setSeconds] = useState(15);
    const [busy, setBusy] = useState(false);
    const [submittingStage, setSubmittingStage] = useState<"recognize" | "story" | "script" | null>(null);
    const [error, setError] = useState("");
    const [hydrating, setHydrating] = useState(true);
    const [selectedId, setSelectedId] = useState("");
    const [materialReset, setMaterialReset] = useState(0);
    const lock = useRef(false);
    const activeProject = useRef("");
    const userRef = useRef(user);
    userRef.current = user;
    const restoreMaterials = useRef(state.restoreViralProject);
    restoreMaterials.current = state.restoreViralProject;
    const max = state.publicConfig?.maxViralSeconds || 60;
    const limit = viralMaterialLimit(state.profile);
    const productImages = state.images.filter((i) => i.slot === "viral-product");
    const studioMedia = [...(project?.parameters.viral?.studioAssets || []), ...(options.studioAssets || [])];
    const studioImageIds = new Set(studioMedia.flatMap((item) => item.imageId ? [item.imageId] : []));
    const studioAudioIds = new Set(studioMedia.flatMap((item) => item.audioId ? [item.audioId] : []));
    const planningReferences = state.images.filter((i) => i.slot === "viral-reference" && !studioImageIds.has(i.resourceId));
    const images = [...productImages, ...planningReferences];
    const voices = state.images.filter((i) => i.category === "voice_audio" && !studioAudioIds.has(i.resourceId));
    const maxAudios = Math.max(0, state.profile?.references.maxAudios || 0);
    const allowedSeconds = useMemo(() => durationValues(state.profile), [state.profile]);
    const analysis = useMemo(() => normalizeViralAnalysis(project?.analysis?.viral), [project?.analysis?.viral]);
    const story = analysis?.studioStory;
    const updateStudioAsset = useCallback((storyId: string, id: string, changes: Partial<Omit<ViralStudioAssetSelection, "id">>, expected?: { kind: "image" | "audio"; taskId: string }) => {
        setOptions((current) => {
            if (current.studioStoryId !== storyId) return current;
            const assets = current.studioAssets || [];
            const previous = assets.find((item) => item.id === id);
            if (expected && previous?.[expected.kind === "image" ? "imageTask" : "audioTask"] !== expected.taskId) return current;
            return { ...current, studioAssets: [...assets.filter((item) => item.id !== id), { ...previous, ...changes, id }] };
        });
    }, []);
    const audioCapability = state.profile?.generateAudio;
    const generateAudio = audioCapability?.supported === false
        ? audioCapability.default
        : state.canGenerateAudio && (state.audioLocked ? state.buildParameters().generateAudio : state.audio !== "mute");
    const storyReady = Boolean(story && story.id === options.studioStoryId && story.seconds === seconds &&
        story.supplement === options.supplement.trim() && (story.platform || "") === (options.platform || "") &&
        story.language === options.language && story.displayOnly === options.displayOnly && story.generateAudio === generateAudio && story.webSearch === Boolean(options.webSearch) &&
        viralStudioChoicesKey(story.choices) === viralStudioChoicesKey(options.studioChoices) &&
        normalizeViralProductEntryPace(story.productEntryPace) === normalizeViralProductEntryPace(options.productEntryPace) &&
        viralCreativeKey(story.confirmedAnswers || {}) === viralCreativeKey(options.answers || {}) &&
        viralCreativeKey(story.confirmedInsight ? normalizeViralInsight(story.confirmedInsight) : undefined) ===
            viralCreativeKey(options.insight ? normalizeViralInsight(options.insight) : undefined));
    const studioAssets = options.studioFlow && !options.format && story && story.id === options.studioStoryId ? options.studioAssets || [] : [];
    const studioImages = [...images.map((image) => image.resourceId), ...studioAssets.map((asset) => asset.imageId)].filter(Boolean);
    const studioVoices = [...voices.map((voice) => voice.resourceId), ...studioAssets.filter((asset) => !asset.audioPreviewOnly).map((asset) => asset.audioId)].filter(Boolean);
    const studioAssetPending = studioAssets.some((asset) => asset.imagePending || (asset.audioPending && !asset.audioPreviewOnly));
    const studioAssetIssue = !studioAssets.length ? ""
        : new Set(studioImages).size !== studioImages.length || new Set(studioVoices).size !== studioVoices.length
          ? "请移除重复的图片或声音"
          : studioImages.length > limit
            ? `当前模型最多支持 ${limit} 张参考图，请移除 ${studioImages.length - limit} 张图片或切换模型`
            : studioVoices.length > maxAudios
              ? `当前模型最多支持 ${maxAudios} 段参考声音，请移除 ${studioVoices.length - maxAudios} 段声音或切换模型`
              : "";
    const analysisDigest = project?.analysis?.mediaDigest;
    const batches = useMemo(() => {
        const saved = analysis?.batches || [];
        if (!lockModel || !analysisDigest) return saved;
        return saved.filter((batch) => !batch.inputs?.mediaDigest || batch.inputs.mediaDigest === analysisDigest);
    }, [analysis, analysisDigest, lockModel]);
    const scripts = useMemo(() => batches.flatMap((b) => b.scripts.map((s) => ({ ...s, batchId: b.id, requestedSeconds: b.seconds, seconds: s.extendedSeconds || b.seconds }))), [batches]);
    const selected = scripts.find((s) => s.id === selectedId) || scripts[scripts.length - 1] || null;
    const selectedBatch = batches.find((batch) => batch.id === selected?.batchId);
    // Model adaptation uses the saved script through the deterministic prepare API.
    // Product, material and creative-direction changes still require fresh analysis.
    const modelLockIssue = "";
    const assetReferences = (items?: ViralStudioAssetSelection[]) => JSON.stringify((items || [])
        .map((item) => [item.id, item.imageId || "", item.audioPreviewOnly ? "" : item.audioId || ""])
        .filter(([, imageId, audioId]) => imageId || audioId)
        .sort(([a], [b]) => a.localeCompare(b)));
    const scriptModelIssue = (() => {
        if (studioAssetIssue) return studioAssetIssue;
        if (studioAssetPending) return "请等待剧情资产生成完成";
        if (!selectedBatch) return "";
        const inputs = selectedBatch.inputs;
        if (options.studioFlow && !options.format &&
            (!storyReady || inputs?.studioStoryId !== options.studioStoryId ||
                assetReferences(inputs?.studioAssets) !== assetReferences(options.studioAssets))) {
            return "请按当前剧情生成分镜";
        }
        if ((inputs?.format || "") !== (options.format || "") || (inputs?.dramaStyle || "") !== (options.dramaStyle || "")) {
            return "创作类型或剧情风格已变化，请重新分析并生成脚本";
        }
        if (viralCreativeKey(inputs?.creativeBrief) !== viralCreativeKey(options.creativeBrief || analysis?.creativeBrief) ||
            (inputs?.conflictResolution || "") !== (options.conflictResolution || "")) {
            return "创作方向已变化，请重新生成脚本";
        }
        return "";
    })();
    // 模型只在任务执行期间禁用；原始分析和台词保留，生成预检适配当前模型。
    const modelLocked = busy || project?.status === "analyzing" || project?.stage === "正在提交视频";
    const requestModelChange = (model: string) => {
        if (modelLocked || model === state.selectedModel) return;
        state.setModel(model);
        setError("");
    };
    const fingerprint = JSON.stringify([
        images
            .map((i) => i.resourceId)
            .filter(Boolean)
            .sort(),
        voices
            .map((i) => i.resourceId)
            .filter(Boolean)
            .sort(),
        state.video?.resourceId || "",
        state.trim,
    ]);
    // 参考音色可以随时调整，商品图和人物图直接参与识别与脚本策划。
    const savedImages =
        project?.assets
            .filter((a) => a.category === "product_image" || (a.category === "viral_reference_image" && !studioImageIds.has(a.resourceId)))
            .map((a) => `${a.category}:${a.resourceId}`)
            .sort() || [];
    const readyImages = images.filter((i) => i.resourceId);
    const samePlanningImages = JSON.stringify(savedImages) === JSON.stringify(readyImages.map((i) => `${i.category}:${i.resourceId}`).sort());
    const recognizedImagesMatch = Boolean(analysis && analysis.materials.filter((m) => !studioImageIds.has(m.resourceId)).length === readyImages.length && readyImages.every((i) => analysis.materials.some((m) => m.resourceId === i.resourceId)));
    const planningImagesChanged = lockModel && state.feature === "viral" && Boolean(project && (analysis || project.error || error)) && (!samePlanningImages || Boolean(analysis?.materials.length && !recognizedImagesMatch));
    const fresh = Boolean(
        analysis &&
        !modelLockIssue &&
        (analysis.format ?? (options.mode ? "" : project?.parameters.viral?.format) ?? "") === (options.format || "") &&
        (analysis.dramaStyle || "") === (options.dramaStyle || "") &&
        (options.format !== "drama-commerce" || (analysis.productName || "") === state.productName.trim()) &&
        (!options.studioFlow || Boolean(options.format) || analysis.studioChoices === undefined || viralStudioChoicesKey(analysis.studioChoices) === viralStudioChoicesKey(options.studioChoices)) &&
        samePlanningImages &&
        readyImages.length === images.length &&
        recognizedImagesMatch &&
        analysis.sourceTrimStartMs === Math.round(state.trim?.startMs || 0) &&
        analysis.sourceTrimEndMs === Math.round(state.trim?.endMs || 0) &&
        analysis.subjectHint === state.subjectHint.trim() &&
        (project?.assets.find((a) => a.category === "reference_video")?.resourceId || "") === (state.video?.resourceId || ""),
    );
    const serverRunning = project?.status === "analyzing" || project?.stage === "正在提交视频";
    const running = busy || serverRunning;
    const stage = project?.parameters.viral?.stage;
    const directPlanning = project?.parameters.viral?.mode === "direct" && (project.progress >= 36 || project.stage === "正在提交视频");
    const scriptRunning = submittingStage === "script" || (serverRunning && (stage === "script" || directPlanning));
    const storyRunning = submittingStage === "story" || (serverRunning && stage === "story");
    const recognizing = submittingStage === "recognize" || (project?.status === "analyzing" && !scriptRunning && !storyRunning);
    const referenceImagesRunning = Boolean(project?.runs?.some((run) => run.kind === "viral_reference" && ["submitting", "queued", "running"].includes(run.status)));
    const insight: ViralInsight = options.insight || analysis?.insight || EMPTY_INSIGHT;

    const remember = useCallback(
        (p: VideoReplicationProject) => {
            if (!user || userRef.current !== user) return;
            activeProject.current = p.id;
            setProject(p);
            try {
                localStorage.setItem(`ecv-viral-project:${user}`, p.id);
            } catch {
                /* 服务端保存成功后，浏览器存储不可用不应报成提交失败。 */
            }
        },
        [user],
    );
    const clearPlan = useCallback(() => {
        activeProject.current = "";
        setProject(null);
        setStep(0);
        setConfirmed(false);
        setError("");
        setSelectedId("");
        try {
            if (user) {
                localStorage.removeItem(`ecv-viral-project:${user}`);
                localStorage.removeItem(`ecv-viral-options:${user}`);
            }
        } catch {
            /* 仍清除本次页面草稿。 */
        }
    }, [user]);
    const updateReferenceRuns = useCallback((saved: VideoReplicationProject) => {
        setProject((current) => {
            if (current?.id !== saved.id) return current;
            const runs = new Map(current.runs.map((run) => [run.id, run]));
            for (const run of saved.runs) {
                const existing = runs.get(run.id);
                if (!existing || existing.updatedAt <= run.updatedAt) runs.set(run.id, run);
            }
            return { ...current, runs: [...runs.values()] };
        });
    }, []);
    const projectId = project?.id;
    useEffect(() => {
        if (!projectId || !referenceImagesRunning) return;
        let active = true;
        let timer: ReturnType<typeof setTimeout>;
        const poll = async () => {
            try {
                const saved = await getVideoReplicationProject(projectId);
                if (active) updateReferenceRuns(saved);
            } catch {
                // A short connection loss leaves the existing task visible and polling continues.
            }
            if (active) timer = setTimeout(() => void poll(), 2200);
        };
        timer = setTimeout(() => void poll(), 1500);
        return () => {
            active = false;
            clearTimeout(timer);
        };
    }, [projectId, referenceImagesRunning, updateReferenceRuns]);
    const restore = useCallback(
        (p: VideoReplicationProject, cached?: { options: ViralPlanOptions; seconds: number; selectedId?: string; step?: number }) => {
            const currentStage = p.parameters.viral?.stage;
            const serverActive = p.status === "analyzing" || p.stage === "正在提交视频";
            const wasConfirmed = Boolean(p.parameters.viral?.confirmed || currentStage === "script" || p.analysis?.viral?.batches?.length);
            remember(p);
            if (!cached || serverActive) restoreMaterials.current(p);
            const restoredOptions = !serverActive && cached ? cached.options : normalizeViralOptions(p.parameters.viral);
            const savedStory = p.analysis?.viral?.studioStory;
            if (!serverActive && p.status === "analyzed" && currentStage === "story" && savedStory && restoredOptions.studioStoryId !== savedStory.id) {
                restoredOptions.studioStoryId = savedStory.id;
                restoredOptions.studioAssets = [];
            }
            if (p.status === "analyzed" && currentStage === "recognize" && !p.parameters.viral?.confirmed && restoredOptions.conflictResolution === undefined) {
                setOptions({ ...restoredOptions, conflictResolution: p.analysis?.viral?.suggestedConflictResolution });
            } else {
                setOptions(restoredOptions);
            }
            setSeconds(!serverActive && cached ? cached.seconds : p.parameters.targetSeconds || 15);
            setSelectedId(!serverActive ? cached?.selectedId || "" : "");
            setConfirmed(wasConfirmed);
            const completedRecognition = p.status === "analyzed" && currentStage === "recognize" && !p.parameters.viral?.confirmed && !cached?.options.insight;
            if (serverActive || completedRecognition) {
                setStep(serverActive && currentStage === "recognize" ? 0 : currentStage === "script" ? 2 : 1);
            } else if (p.analysis?.viral?.materials?.length) {
                setStep(Math.min(cached?.step ?? (wasConfirmed ? 2 : 1), wasConfirmed ? 2 : 1));
            } else {
                setStep(0);
            }
        },
        [remember],
    );
    useEffect(() => {
        let active = true;
        setHydrating(true);
        activeProject.current = "";
        setProject(null);
        setStep(0);
        setConfirmed(false);
        setOptions(DEFAULT_VIRAL_OPTIONS);
        let id: string | null = null;
        let cached: { projectId: string | null; options: ViralPlanOptions; seconds: number; selectedId?: string; step?: number } | null = null;
        try {
            const migrationKey = `ecv-viral-workspace-migrated:${account}`;
            if (state.workspace === "script" && account && user && !localStorage.getItem(migrationKey)) {
                for (const prefix of ["ecv-viral-project:", "ecv-viral-options:"]) {
                    const legacy = localStorage.getItem(prefix + account);
                    if (!localStorage.getItem(prefix + user) && legacy) localStorage.setItem(prefix + user, legacy);
                }
                localStorage.setItem(migrationKey, "1");
            }
            id = user ? localStorage.getItem(`ecv-viral-project:${user}`) : null;
            const raw = user ? localStorage.getItem(`ecv-viral-options:${user}`) : null;
            if (raw) {
                const value = JSON.parse(raw);
                if (value.options && Number.isFinite(value.seconds)) cached = { ...value, options: normalizeViralOptions(value.options) };
            }
        } catch {
            /* 浏览器禁用存储时从新草稿开始。 */
        }
        if (!id && cached && !cached.projectId) {
            setOptions(cached.options);
            setSeconds(cached.seconds);
        }
        const recover = async () => {
            if (id) return getVideoReplicationProject(id);
            if (!user || (cached && !cached.projectId)) return null;
            const summaries = await listVideoReplicationProjects(undefined, "viral");
            const own = summaries.filter((item) => (item.workspace || "script") === state.workspace);
            const candidate = own.find((item) => item.status === "analyzing") || own[0];
            return candidate ? getVideoReplicationProject(candidate.id) : null;
        };
        recover()
            .then((p) => {
                if (!active || !p || videoWorkspace(p) !== state.workspace) return;
                restore(p, cached?.projectId === p.id ? cached : undefined);
            })
            .catch((e) => {
                if (active) setError(e instanceof Error ? e.message : "草稿恢复失败");
            })
            .finally(() => {
                if (active) setHydrating(false);
            });
        return () => {
            active = false;
        };
        // 每次换账号只恢复一次，后续素材变化单独使识别失效。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [user, account, state.workspace, restore]);
    useEffect(() => {
        if (!user || hydrating) return;
        try {
            localStorage.setItem(`ecv-viral-options:${user}`, JSON.stringify({ projectId: project?.id || null, options, seconds, selectedId, step }));
        } catch {
            /* 草稿缓存失败不影响服务端任务。 */
        }
    }, [user, hydrating, project?.id, options, seconds, selectedId, step]);
    useEffect(() => {
        if (!state.publicConfig) return;
        setSeconds((v) => Math.max(4, Math.min(v, max)));
    }, [max, Boolean(state.publicConfig)]);
    // 识别完成：用识别结果初始化可编辑的素材描述与商品洞察。
    const adoptRecognition = useCallback((p: VideoReplicationProject) => {
        const viral = p.analysis?.viral;
        if (!viral) return;
        setOptions((v) => ({
            ...v,
            creativeBrief: viral.creativeBrief,
            conflictResolution: viral.suggestedConflictResolution,
            descriptions: Object.fromEntries((viral.materials || []).map((m) => [m.resourceId, m.description])),
            insight: viral.insight ? normalizeViralInsight(viral.insight) : null,
            answers: {},
        }));
    }, []);
    useEffect(() => {
        if (!project || !serverRunning) return;
        let disposed = false;
        let timer: ReturnType<typeof setTimeout>;
        const poll = async () => {
            try {
                const p = await getVideoReplicationProject(project.id);
                if (disposed || activeProject.current !== project.id) return;
                setError("");
                remember(p);
                if (p.status !== "analyzing" && p.stage !== "正在提交视频") {
                    if (p.status === "analyzed" && p.parameters.viral?.stage === "recognize") {
                        adoptRecognition(p);
                        setStep(1);
                    }
                    if (p.parameters.viral?.mode === "direct") void state.refreshProjects();
                    if (p.status === "analyzed" && p.parameters.viral?.stage === "story") {
                        const savedStory = p.analysis?.viral?.studioStory;
                        if (savedStory) {
                            setOptions((current) => ({
                                ...current,
                                studioStoryId: savedStory.id,
                                studioAssets: [],
                                productEntryPace: normalizeViralProductEntryPace(savedStory.productEntryPace) || undefined,
                                storyRevision: undefined,
                            }));
                        }
                    }
                    if (p.status === "analyzed" && p.parameters.viral?.stage === "script") {
                        const last = p.analysis?.viral?.batches?.at(-1);
                        if (last?.scripts[0]) setSelectedId(last.scripts[0].id);
                        if (last?.error) message.warning(last.error);
                    }
                    return;
                }
            } catch (e) {
                if (!disposed && activeProject.current === project.id) setError(e instanceof Error ? e.message : "进度读取失败，正在重试");
            }
            if (!disposed && activeProject.current === project.id) timer = setTimeout(poll, 2000);
        };
        timer = setTimeout(poll, 1200);
        return () => {
            disposed = true;
            clearTimeout(timer);
        };
    }, [project?.id, serverRunning, remember, adoptRecognition, message, state.refreshProjects]);
    // 草稿恢复后若还没有可编辑的洞察（旧草稿），用识别结果补上。
    useEffect(() => {
        if (hydrating || planningImagesChanged || !analysis || options.insight) return;
        if (analysis.insight)
            setOptions((v) => ({
                ...v,
                insight: normalizeViralInsight(analysis.insight),
                descriptions: Object.keys(v.descriptions || {}).length ? v.descriptions : Object.fromEntries((analysis.materials || []).map((m) => [m.resourceId, m.description])),
            }));
    }, [hydrating, planningImagesChanged, analysis, options.insight]);
    useEffect(() => {
        if (hydrating || running || !planningImagesChanged) return;
        // 旧素材和脚本留在原草稿，新素材从独立的识别流程开始。
        clearPlan();
        setOptions((current) => ({
            ...current,
            stage: "recognize",
            mode: undefined,
            confirmed: false,
            studioStoryId: undefined,
            studioAssets: undefined,
            insight: null,
            descriptions: {},
            answers: {},
            creativeBrief: undefined,
            conflictResolution: "",
            referenceDelivery: undefined,
            referenceFrameIds: [],
            bindings: current.bindings.map((binding) => ({ ...binding, imageResourceIds: [] })),
        }));
        setMaterialReset((value) => value + 1);
    }, [hydrating, running, planningImagesChanged, clearPlan]);
    const patch = (next: Partial<ViralPlanOptions>) =>
        setOptions((current) => {
            const updated = { ...current, ...next };
            // 首页也会从已保存的短剧草稿切到自由创作，不能携带短剧专属参数。
            if (updated.format !== "drama-commerce") updated.dramaStyle = "";
            return updated;
        });
    const patchInsight = (next: Partial<ViralInsight>) => setOptions((v) => ({ ...v, insight: { ...(v.insight || analysis?.insight || EMPTY_INSIGHT), ...next } }));
    useEffect(() => {
        if (hydrating) return;
        setOptions((current) => {
            // 每段已上传的音色都有一条绑定（缺省旁白、不绑图片），且恰好一段为默认音色。
            const ready = voices.filter((v) => v.resourceId && !v.error);
            const bindings = ready.map((v) => {
                const found = current.bindings.find((b) => b.audioResourceId === v.resourceId);
                return { audioResourceId: v.resourceId, role: found?.role || "旁白", default: Boolean(found?.default), imageResourceIds: (found?.imageResourceIds || []).filter((id) => images.some((i) => i.resourceId === id)) };
            });
            if (bindings.length && !bindings.some((b) => b.default)) bindings[0].default = true;
            let seen = false;
            for (const b of bindings) {
                if (b.default && seen) b.default = false;
                if (b.default) seen = true;
            }
            return JSON.stringify(bindings) === JSON.stringify(current.bindings) ? current : { ...current, bindings };
        });
        // 仅在素材变化时同步绑定。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [fingerprint, hydrating]);
    const exactSegments = useMemo(() => (state.profile?.durationSupported === false ? [] : planViralSegments([], seconds, allowedSeconds)), [state.profile?.durationSupported, seconds, allowedSeconds]);
    const selectedSegments = useMemo(
        () => (selected && state.profile?.durationSupported !== false ? viralPreviewSegments(selected.shots, selected.seconds, allowedSeconds, selected.segmentSeconds) : []),
        [selected, allowedSeconds, state.profile?.durationSupported],
    );
    const dramaMissing =
        options.format === "drama-commerce"
            ? options.dramaStyle === "reference" && !state.video
                ? "请添加参考视频以识别题材和画风"
                : options.dramaStyle === "custom" && !options.supplement.trim() && !options.creativeBrief?.genre
                  ? "请写明想要的题材或故事"
                  : ""
            : "";
    const missing = hydrating
        ? "正在恢复草稿"
        : !state.publicConfig
          ? "正在读取后台配置"
          : !state.selectedModel
            ? "请选择视频模型"
            : !exactSegments.length
              ? `当前模型无法生成 ${seconds} 秒，请调整时长或切换模型`
              : !limit
                ? "所选模型不支持商品图片"
                : !productImages.length
                  ? "请上传商品素材"
                  : new Set(images.map((image) => image.resourceId).filter(Boolean)).size < images.filter((image) => image.resourceId).length
                    ? "请移除重复的商品图或分镜参考图"
                    : images.some((i) => !i.resourceId || i.error)
                      ? "请等待上传完成，或移除失败素材"
                      : images.length > limit
                        ? `当前模型最多 ${limit} 张，请移除多余素材或切换模型`
                        : voices.length > maxAudios
                          ? `当前模型最多 ${maxAudios} 段音色`
                          : voices.some((i) => !i.resourceId || i.error)
                            ? "请等待音频上传完成"
                            : state.video?.uploading || state.linkBusy
                              ? "请等待参考视频上传完成"
                              : state.video && state.clipMs > 0 && state.clipMs < 3950
                                ? "参考视频至少 4 秒，请更换视频或调整裁剪范围"
                                : state.video && state.clipMs > state.maxReferenceSeconds * 1000
                                  ? "请裁剪参考视频到后台允许范围"
                                  : dramaMissing;
    const modelParams = () => ({
        workspace: state.workspace,
        model: modelOptionName(state.selectedModel),
        logicalModelId: logicalModelIDForConfig({ ...state.config, model: state.selectedModel }) || undefined,
        channelId: logicalModelIDForConfig({ ...state.config, model: state.selectedModel }) ? undefined : resolveModelChannel(state.config, state.selectedModel)?.id,
        modelLabel: modelDisplayName(state.config, state.selectedModel),
        ratio: state.ratio,
        resolution: state.resolution,
    });
    const run = async (runStage: "recognize" | "story" | "script" | "draft", overrides: Partial<ViralPlanOptions> = {}) => {
        if (lock.current || running || planningImagesChanged || (runStage !== "draft" && missing)) return false;
        if (runStage === "script" && (options.creativeBrief || analysis?.creativeBrief)?.conflicts?.length && !options.conflictResolution?.trim()) {
            setError("请先在创作方向中说明冲突如何处理，再生成脚本");
            return false;
        }
        if (runStage === "script" && studioAssetIssue) {
            setError(studioAssetIssue);
            return false;
        }
        if (runStage === "script" && !fresh) {
            setError(modelLockIssue || "素材已变化，请先重新分析");
            setStep(0);
            return false;
        }
        lock.current = true;
        // 提交前就标记本次入口，避免网络等待期间沿用上一任务的展示位置。
        if (overrides.mode) setOptions((current) => ({ ...current, mode: overrides.mode }));
        state.setSubmittingGuard(true);
        setBusy(true);
        setSubmittingStage(runStage === "draft" ? null : runStage);
        if (runStage === "recognize") setConfirmed(false);
        else if (!lockModel) setSelectedId("");
        setError("");
        let submittedId = "";
        try {
            const viral: ViralPlanOptions = {
                ...options,
                ...overrides,
                stage: runStage === "draft" ? options.stage : runStage,
                confirmed: runStage === "story" || runStage === "script" || (runStage === "draft" && confirmed),
                conflictResolution: runStage === "recognize" ? undefined : options.conflictResolution,
                insight: runStage === "recognize" ? null : options.insight,
                descriptions: runStage === "recognize" ? {} : options.descriptions,
                answers: runStage === "recognize" ? undefined : (overrides.answers ?? options.answers),
            };
            if (!viral.studioFlow || viral.format) {
                viral.studioFlow = undefined;
                viral.studioChoices = undefined;
                viral.studioAssets = undefined;
                viral.studioStoryId = undefined;
                viral.productEntryPace = undefined;
                viral.storyRevision = undefined;
                if (viral.stage === "story") viral.stage = "recognize";
            }
            if (viral.studioFlow && runStage === "recognize") {
                viral.studioStoryId = undefined;
                viral.studioAssets = undefined;
                viral.storyRevision = undefined;
            }
            if (viral.studioFlow && runStage === "script") {
                viral.storyRevision = undefined;
            }
            const generated: { resourceId: string; name: string; category: "viral_reference_image" | "voice_audio" }[] = [];
            if (viral.studioFlow && story && story.id === viral.studioStoryId && runStage !== "recognize") {
                const bindings = [...viral.bindings.filter((binding) => !studioAudioIds.has(binding.audioResourceId))];
                for (const asset of story.assets) {
                    const picked = viral.studioAssets?.find((item) => item.id === asset.id);
                    if (picked?.imageId) generated.push({ resourceId: picked.imageId, name: asset.name, category: "viral_reference_image" });
                    if (picked?.audioId && !picked.audioPreviewOnly && asset.kind === "character") {
                        generated.push({ resourceId: picked.audioId, name: asset.name, category: "voice_audio" });
                        bindings.push({ audioResourceId: picked.audioId, imageResourceIds: picked.imageId ? [picked.imageId] : [], role: asset.name, default: false });
                    }
                }
                viral.bindings = bindings;
            } else if (viral.studioFlow) {
                viral.bindings = viral.bindings.filter((binding) => !studioAudioIds.has(binding.audioResourceId));
            }
            if (viral.mode === "studio") viral.textOverlays = viral.subtitles;
            const params = {
                ...modelParams(),
                targetSeconds: seconds,
                shotSeconds: allowedSeconds,
                generateAudio,
                maxReferenceImages: limit,
                maxReferenceAudios: maxAudios,
                watermark: false,
                subtitles: Boolean(viral.subtitles) && !viral.displayOnly,
                faceConsent: false,
                subjectHint: state.subjectHint.trim(),
                productName: viral.format === "drama-commerce" ? state.productName.trim() : undefined,
                trimStartMs: state.trim ? Math.round(state.trim.startMs) : undefined,
                trimEndMs: state.trim ? Math.round(state.trim.endMs) : undefined,
                viral,
            };
            let p = project;
            const desired = [...images, ...voices, ...generated, ...(state.video?.resourceId ? [{ resourceId: state.video.resourceId, category: "reference_video" as const, name: state.video.name }] : [])].filter((item) => item.resourceId);
            if (
                runStage === "draft" &&
                p &&
                viralOptionsKey(p.parameters.viral) === viralOptionsKey(viral) &&
                p.parameters.targetSeconds === seconds &&
                p.parameters.subjectHint === params.subjectHint &&
                (p.parameters.productName || "") === (params.productName || "") &&
                p.parameters.ratio === params.ratio &&
                p.parameters.resolution === params.resolution &&
                p.parameters.model === params.model &&
                p.parameters.logicalModelId === params.logicalModelId &&
                p.parameters.channelId === params.channelId &&
                p.parameters.trimStartMs === params.trimStartMs &&
                p.parameters.trimEndMs === params.trimEndMs &&
                p.assets.length === desired.length &&
                desired.every((item) => p?.assets.some((asset) => asset.category === item.category && asset.resourceId === item.resourceId))
            )
                return true;
            if (!p) p = await createVideoReplicationProject({ title: (params.productName || state.subjectHint || options.supplement.trim() || images[0]?.name || "剧本草稿").slice(0, 60), parameters: params });
            else p = await updateVideoReplicationProject(p.id, { parameters: params });
            remember(p);
            for (const asset of p.assets.filter((a) => !desired.some((d) => d.resourceId === a.resourceId && d.category === a.category))) p = await deleteVideoReplicationAsset(p.id, asset.id);
            for (const d of desired) if (!p.assets.some((a) => a.resourceId === d.resourceId && a.category === d.category)) p = await addVideoReplicationAsset(p.id, { resourceId: d.resourceId, category: d.category, name: d.name });
            if (runStage === "draft") {
                remember(p);
                return true;
            }
            submittedId = p.id;
            setOptions((current) => ({ ...viral, studioAssets: current.studioStoryId === viral.studioStoryId ? current.studioAssets : viral.studioAssets }));
            const recognition = Math.round((state.publicConfig?.viralRecognizeCredits ?? 0) * 1_000_000);
            const script = Math.round((state.publicConfig?.viralScriptCredits ?? 0) * 1_000_000);
            const limitMicrocredits = viral.stage === "script" ? script * viral.count : viral.stage === "story" ? 0 : recognition + (viral.mode === "direct" ? script : 0);
            p = await analyzeVideoReplication(p.id, limitMicrocredits);
            remember(p);
            if (p.status === "analyzed") {
                if (runStage === "recognize") {
                    adoptRecognition(p);
                    setStep(1);
                } else if (runStage === "story") {
                    const savedStory = p.analysis?.viral?.studioStory;
                    if (savedStory) setOptions((current) => ({ ...current, studioStoryId: savedStory.id, studioAssets: [] }));
                } else {
                    setSelectedId(p.analysis?.viral?.batches?.at(-1)?.scripts[0]?.id || "");
                }
            }
            return true;
        } catch (e) {
            if (e instanceof ApiError && e.reason === "analysis_price_changed") {
                await state.refreshPublicConfig();
            } else if (submittedId && userRef.current === user) {
                try {
                    const submitted = await getVideoReplicationProject(submittedId);
                    if (submitted.status === "analyzing" || (submitted.status === "analyzed" && submitted.analysis?.analyzedAt !== project?.analysis?.analyzedAt)) {
                        restore(submitted);
                        return true;
                    }
                } catch {
                    // 保留原始提交错误；刷新或打开历史项目仍可重新连接。
                }
            }
            setError(e instanceof Error ? e.message : "提交失败，请重试");
            return false;
        } finally {
            state.setSubmittingGuard(false);
            setSubmittingStage(null);
            setBusy(false);
            lock.current = false;
        }
    };
    const persist = async () => {
        if (!project || running || lock.current) return false;
        lock.current = true;
        setBusy(true);
        setError("");
        try {
            remember(await updateVideoReplicationProject(project.id, { parameters: { ...project.parameters, ...modelParams(), viral: { ...options, confirmed: true, stage: project.parameters.viral?.stage || "recognize" }, targetSeconds: seconds } }));
            setConfirmed(true);
            return true;
        } catch (e) {
            setError(e instanceof Error ? e.message : "保存失败");
            return false;
        } finally {
            lock.current = false;
            setBusy(false);
        }
    };
    const removeMaterial = async (resourceId: string) => {
        if (running) return;
        const asset = project?.assets.find((a) => a.resourceId === resourceId);
        try {
            if (asset && project) remember(await deleteVideoReplicationAsset(project.id, asset.id));
            const image = images.find((i) => i.resourceId === resourceId);
            if (image) state.removeImage(image.id);
            setStep(0);
        } catch (e) {
            message.error(e instanceof Error ? e.message : "移除失败");
        }
    };
    const saveStory = async (original: ViralStudioStory, text: ViralStoryText) => {
        if (!project || !storyReady || original.id !== story?.id || planningImagesChanged) throw new Error("剧情或素材已变化，请重新打开草稿");
        const saved = await saveViralStory(project.id, original, text);
        if (activeProject.current !== project.id || userRef.current !== user) return false;
        remember(saved);
        message.success("剧情已保存");
        return true;
    };
    const saveScript = async (script: ViralScript) => {
        if (!project || planningImagesChanged) {
            message.warning("素材已变化，请重新打开草稿");
            return false;
        }
        try {
            const saved = await saveViralScript(project.id, script);
            if (activeProject.current === project.id) remember(saved);
            message.success("脚本已保存");
            return true;
        } catch (e) {
            message.error(e instanceof Error ? e.message : "脚本保存失败");
            return false;
        }
    };
    /** 按选中脚本提交生成；成功后生成项目加入右侧作品区。 */
    const generate = async (input: Omit<ViralGenerateInput, "idempotencyKey" | "model" | "logicalModelId" | "channelId" | "modelLabel" | "ratio" | "resolution" | "shotSeconds" | "maxReferenceImages" | "maxReferenceAudios" | "generateAudio">) => {
        if (!project || lock.current || running) return null;
        if (!fresh || modelLockIssue || scriptModelIssue) {
            message.warning(modelLockIssue || scriptModelIssue || "素材已变化，请先重新分析");
            return null;
        }
        lock.current = true;
        setBusy(true);
        state.setSubmittingGuard(true);
        try {
            const params = modelParams();
            if (!params.model) throw new Error("本次创作缺少模型记录，请新建草稿并选择模型");
            // 参考音色可能是在脚本生成之后才加的：提交前把选中的音色登记到策划项目。
            let current = project;
            for (const id of input.voiceResourceIds) {
                if (current.assets.some((a) => a.category === "voice_audio" && a.resourceId === id)) continue;
                const voice = voices.find((v) => v.resourceId === id);
                if (userRef.current !== user) return null;
                current = await addVideoReplicationAsset(current.id, { resourceId: id, category: "voice_audio", name: voice?.name || "参考音色" });
            }
            if (userRef.current !== user) return null;
            if (current !== project && activeProject.current === project.id) remember(current);
            const bindings = options.studioFlow ? current.parameters.viral?.bindings || options.bindings : options.bindings;
            current = await updateVideoReplicationProject(current.id, { parameters: { ...current.parameters, viral: { ...options, bindings, stage: current.parameters.viral?.stage || "script" } } });
            if (userRef.current !== user) return null;
            if (activeProject.current === project.id) remember(current);
            const created = await submitViralVideo(user, project.id, {
                ...input,
                ...params,
                model: params.model,
                shotSeconds: allowedSeconds,
                maxReferenceImages: limit,
                maxReferenceAudios: maxAudios,
                generateAudio,
            });
            if (userRef.current !== user) return null;
            state.addProject(created);
            return created;
        } catch (e) {
            if (userRef.current === user) message.error(e instanceof Error ? e.message : "提交生成失败");
            return null;
        } finally {
            lock.current = false;
            setBusy(false);
            state.setSubmittingGuard(false);
        }
    };
    const resetDraft = (next: Partial<ViralPlanOptions> = {}) => {
        clearPlan();
        setOptions({ ...DEFAULT_VIRAL_OPTIONS, ...next });
        setSeconds(Math.min(15, max));
    };
    const removeBatch = async (id: string) => {
        if (!projectId || running || lock.current) throw new Error("请等待当前操作完成");
        lock.current = true;
        setBusy(true);
        try {
            remember(await deleteViralScriptBatch(projectId, id));
        } finally {
            setBusy(false);
            lock.current = false;
        }
    };
    const removeProject = async (id: string) => {
        if (running || lock.current) throw new Error("请等待当前操作完成");
        lock.current = true;
        setBusy(true);
        try {
            await deleteVideoReplicationProject(id);
            if (projectId === id && userRef.current === user) {
                state.reset();
                resetDraft();
            }
        } finally {
            setBusy(false);
            lock.current = false;
        }
    };
    const openProject = async (id: string) => {
        if (lock.current) return false;
        const owner = userRef.current;
        lock.current = true;
        setBusy(true);
        setError("");
        try {
            const saved = await getVideoReplicationProject(id);
            if (owner !== userRef.current || !saved.parameters.viral || videoWorkspace(saved) !== state.workspace) return false;
            restore(saved);
            return true;
        } catch (e) {
            setError(e instanceof Error ? e.message : "项目恢复失败");
            return false;
        } finally {
            setBusy(false);
            lock.current = false;
        }
    };
    return {
        project,
        remember,
        options,
        patch,
        patchInsight,
        insight,
        step,
        setStep,
        confirmed,
        seconds,
        setSeconds,
        max,
        limit,
        maxAudios,
        allowedSeconds,
        modelLocked,
        modelLockIssue,
        scriptModelIssue,
        requestModelChange,
        exactSegments,
        selectedSegments,
        images,
        productImages,
        planningReferences,
        materialReset,
        voices,
        analysis,
        batches,
        scripts,
        selected,
        setSelectedId,
        fresh,
        running,
        busy,
        hydrating,
        scriptRunning,
        story,
        storyReady,
        storyRunning,
        updateStudioAsset,
        studioAssetIssue,
        studioAssetPending,
        recognizing,
        error,
        missing,
        run,
        persist,
        removeMaterial,
        saveStory,
        saveScript,
        generate,
        removeBatch,
        removeProject,
        generateAudio,
        setError,
        resetDraft,
        openProject,
    };
}
export type ViralPlan = ReturnType<typeof useViralPlan>;
