import { Alert, App, Button, Checkbox, Collapse, Input, InputNumber, Modal, Popconfirm, Progress, Select, Spin, Tag } from "antd";
import { ArrowRight, BookOpen, Check, Clapperboard, Film, FolderOpen, ImagePlus, Plus, RefreshCw, Save, Sparkles, Trash2 } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { AssetLibraryPickerModal } from "@/components/assets/asset-library-picker-modal";
import { createClientUUID } from "@/lib/client-id";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import { listCommerceSkillOptions, type CommerceSkillOption } from "@/services/api/commerce-skills";
import type { VideoReplicationAssetCategory, VideoReplicationParameters } from "@/services/api/video-replication";
import type { ViralBrief, ViralDirector, ViralOptions, ViralPreview, ViralScript, ViralShot } from "@/services/api/viral-video";
import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel, selectableModelsByCapability, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { quoteReplicationTasks } from "./replication-quote";
import { useViralVideo } from "./use-viral-video";
import "./viral-video.css";

const emptyBrief: ViralBrief = { name: "", category: "", features: [], sellingPoints: [], audience: "", scenarios: [], uncertainFacts: [] };
const defaultOptions: ViralOptions = { platform: "douyin", language: "中文", scene: "", contentType: "卖点演示", shootingStyle: "实景产品摄影", videoStyle: "自然真实", instruction: "", seconds: 15, count: 2, skillIds: [], voiceBindings: [] };
const directorLabels: Record<keyof ViralDirector, string> = {
    productTone: "商品调性",
    rhythm: "叙事节奏",
    firstFrame: "第一帧",
    firstThreeSeconds: "前三秒事件",
    productConnection: "商品关联",
    payoff: "后续兑现",
    editing: "剪辑方式",
    physicalLogic: "道具与物理逻辑",
    textDesign: "后期文字设计",
};
const shotLabels: Partial<Record<keyof ViralShot, string>> = {
    title: "镜头标题",
    scene: "场景",
    shotSize: "景别",
    camera: "运镜",
    action: "画面动作",
    evidence: "卖点证据",
    performance: "人物表演",
    lighting: "光线",
    voiceover: "口播／旁白",
    speaker: "说话人",
    delivery: "语气",
    sound: "声音",
    transition: "转场",
    subtitle: "后期字幕",
};
const slots: { category: VideoReplicationAssetCategory; label: string; hint: string; accept: string; max: number }[] = [
    { category: "product_image", label: "商品图", hint: "必填 · 1–9 张，展示同一商品的外观与细节", accept: "image/*", max: 9 },
    { category: "product_detail_image", label: "分镜参考图", hint: "选填 · 提供场景、构图或氛围参考", accept: "image/*", max: 9 },
    { category: "reference_video", label: "参考视频", hint: "选填 · 只作创意上下文，不要求复刻原片", accept: "video/mp4,video/quicktime,.mp4,.mov", max: 1 },
    { category: "voice_audio", label: "参考音色", hint: "选填 · MP3 / WAV，最多 3 段，合计 15 秒", accept: ".mp3,.wav,audio/mpeg,audio/wav", max: 3 },
];
const lines = (value: string) =>
    value
        .split("\n")
        .map((item) => item.trim())
        .filter(Boolean);

type Draft = {
    revision: number;
    brief: ViralBrief;
    manualBrief?: boolean;
    options: ViralOptions;
    scripts: ViralScript[];
    selected: string;
    model: string;
    ratio: string;
    resolution: string;
    audio: boolean;
    subtitles: boolean;
    title: string;
    pending?: string[];
};

export default function ViralVideoStudio(props: { kindSwitch: ReactNode; modeSwitch: ReactNode; hidden?: boolean }) {
    const userId = useUserStore((store) => store.user?.id || "");
    return <ViralWorkspace key={userId} userId={userId} {...props} />;
}

function ViralWorkspace({ userId, kindSwitch, modeSwitch, hidden }: { userId: string; kindSwitch: ReactNode; modeSwitch: ReactNode; hidden?: boolean }) {
    const state = useViralVideo(userId);
    const { message, modal } = App.useApp();
    const pending = useRef(new Set<string>());
    const loadedProject = useRef<string | undefined>(undefined);
    const config = useEffectiveConfig();
    const creditsEnabled = useUserStore((store) => store.features.creditsEnabled);
    const [step, setStep] = useState(0);
    const [draft, setDraft] = useState<Draft>({ revision: 0, brief: emptyBrief, options: defaultOptions, scripts: [], selected: "", model: "", ratio: "", resolution: "", audio: true, subtitles: true, title: "我的爆款策划" });
    const [dirty, setDirty] = useState(false);
    const [draftLoading, setDraftLoading] = useState(false);
    const [cacheSaved, setCacheSaved] = useState(false);
    const [skills, setSkills] = useState<CommerceSkillOption[]>([]);
    const [picker, setPicker] = useState<VideoReplicationAssetCategory | null>(null);
    const [link, setLink] = useState("");
    const [preview, setPreview] = useState<ViralPreview | null>(null);
    const [estimate, setEstimate] = useState<number | null>(null);
    const [quoting, setQuoting] = useState(false);
    const [budget, setBudget] = useState<number | null>(null);
    const project = state.project;
    const saved = project?.analysis?.viral;
    const cacheKey = `yingce:viral-edit:${project?.id || "new"}`;
    const draftStore = localForageStorageForScope(userId);
    const disabled = draftLoading || state.loading || Boolean(state.busy) || state.working || state.publicConfig?.viralDisabled === true;
    const modelAllowed = (model: string) => {
        const logical = logicalModelIDForConfig({ ...config, model });
        const channel = resolveModelChannel(config, model);
        if (!logical && channel?.scope !== "system") return false;
        if (!state.publicConfig?.restrictVideoModels) return true;
        return state.publicConfig.videoModels.some((entry) =>
            entry.logicalModelId ? entry.logicalModelId === logical : !logical && entry.channelId === channel?.id && entry.modelKey?.replace(/^models\//, "") === modelOptionName(model).replace(/^models\//, ""),
        );
    };
    const models = selectableModelsByCapability(config, "video").filter(modelAllowed);
    const selectedModel = models.includes(draft.model) ? draft.model : models.includes(config.videoModel || "") ? config.videoModel! : models[0] || "";
    const profile = selectedModel ? modelCapabilityConfigFor(config, selectedModel).video : undefined;
    const publicModel = state.publicConfig?.videoModels.find((entry) =>
        entry.logicalModelId ? entry.logicalModelId === logicalModelIDForConfig({ ...config, model: selectedModel }) : entry.channelId === resolveModelChannel(config, selectedModel)?.id && entry.modelKey === modelOptionName(selectedModel),
    );
    const allowedRatios = publicModel?.ratios?.length ? (profile?.ratios || []).filter((value) => publicModel.ratios!.includes(value)) : profile?.ratios || [];
    const allowedResolutions = publicModel?.resolutions?.length ? (profile?.resolutions || []).filter((value) => publicModel.resolutions!.includes(value)) : profile?.resolutions || [];
    const ratio = draft.ratio || publicModel?.defaultRatio || (allowedRatios.includes(profile?.defaultRatio || "") ? profile!.defaultRatio : allowedRatios[0]) || "";
    const resolution = draft.resolution || publicModel?.defaultResolution || (allowedResolutions.includes(profile?.defaultResolution || "") ? profile!.defaultResolution : allowedResolutions[0]) || "";
    const fixedAudio = publicModel && !publicModel.allowAudioToggle ? publicModel.generateAudio : profile && !profile.generateAudio.supported ? profile.generateAudio.default : undefined;
    const generateAudio = fixedAudio ?? draft.audio;
    const script = draft.scripts.find((item) => item.id === draft.selected);
    const productCount = project?.assets.filter((item) => item.category === "product_image").length || 0;
    const patch = (change: Partial<Draft>) => {
        setDraft((value) => ({ ...value, ...change }));
        for (const key of Object.keys(change)) {
            if (key === "scripts") {
                for (const item of change.scripts || []) {
                    if (JSON.stringify(item) !== JSON.stringify(draft.scripts.find((savedScript) => savedScript.id === item.id))) pending.current.add(`script:${item.id}`);
                }
            } else pending.current.add(key);
        }
        setDirty(true);
        setCacheSaved(false);
        setPreview(null);
    };
    const patchOptions = (change: Partial<ViralOptions>) => patch({ options: { ...draft.options, ...change } });
    const patchScript = (change: Partial<ViralScript>) => {
        if (script) patch({ scripts: draft.scripts.map((item) => (item.id === script.id ? { ...item, ...change } : item)) });
    };
    const patchShot = (id: string, change: Partial<ViralShot>) => {
        if (script) patchScript({ shots: script.shots.map((shot) => (shot.id === id ? { ...shot, ...change } : shot)) });
    };
    useEffect(() => {
        if (!project || !saved) {
            pending.current.clear();
            loadedProject.current = project?.id;
            setDraft({ revision: 0, brief: emptyBrief, options: defaultOptions, scripts: [], selected: "", model: "", ratio: "", resolution: "", audio: true, subtitles: true, title: "我的爆款策划" });
            setDirty(false);
            setStep(0);
            return;
        }
        if (loadedProject.current === project.id && pending.current.size) {
            setDraft((value) => ({ ...value, revision: project.storyboardRevision }));
            setPreview(null);
            return;
        }
        loadedProject.current = project.id;
        pending.current.clear();
        const p = project.parameters;
        const matched =
            selectableModelsByCapability(config, "video").find((model) =>
                p.logicalModelId ? logicalModelIDForConfig({ ...config, model }) === p.logicalModelId : modelOptionName(model) === p.model && resolveModelChannel(config, model)?.id === p.channelId,
            ) || "";
        let next: Draft = {
            revision: project.storyboardRevision,
            brief: { ...emptyBrief, ...saved.brief },
            manualBrief: saved.briefSource === "manual",
            options: { ...defaultOptions, ...saved.options, skillIds: saved.options.skillIds || [], voiceBindings: saved.options.voiceBindings || [] },
            scripts: saved.scripts || [],
            selected: saved.selectedScriptId,
            model: matched,
            ratio: p.ratio || "",
            resolution: p.resolution || "",
            audio: p.generateAudio ?? true,
            subtitles: p.subtitles ?? true,
            title: project.title,
        };
        let valid = true;
        setDraftLoading(true);
        setDirty(false);
        setPreview(null);
        setDraft(next);
        void Promise.resolve(draftStore.getItem(cacheKey))
            .then((text) => {
                if (!valid || !state.isCurrent()) return;
                try {
                    const local = JSON.parse(text || "null") as Draft | null;
                    if (local?.revision === project.storyboardRevision && Array.isArray(local.scripts) && local.brief && local.options) {
                        setDraft(local);
                        pending.current = new Set(local.pending || ["brief", "options", "title", "selected", "model", "ratio", "resolution", "audio", "subtitles", ...local.scripts.map((item) => `script:${item.id}`)]);
                        setDirty(true);
                        setCacheSaved(true);
                    }
                } catch {
                    /* A corrupt local draft never replaces the server snapshot. */
                }
            })
            .catch(() => {})
            .finally(() => {
                if (valid && state.isCurrent()) setDraftLoading(false);
            });
        setStep(saved.stage === "materials" || saved.stage === "recognize" ? 0 : saved.stage === "confirm" ? 1 : 2);
        return () => {
            valid = false;
        };
    }, [project?.id, project?.storyboardRevision]);
    useEffect(() => {
        if (!project || !dirty || draft.revision !== project.storyboardRevision) return;
        let valid = true;
        void Promise.resolve(draftStore.setItem(cacheKey, JSON.stringify({ ...draft, pending: [...pending.current] })))
            .then(() => {
                if (valid && state.isCurrent()) setCacheSaved(true);
            })
            .catch(() => {
                if (valid && state.isCurrent()) setCacheSaved(false);
            });
        return () => {
            valid = false;
        };
    }, [draft, dirty, cacheKey]);
    useEffect(() => {
        const beforeUnload = (event: BeforeUnloadEvent) => {
            if (dirty) {
                event.preventDefault();
                event.returnValue = "";
            }
        };
        window.addEventListener("beforeunload", beforeUnload);
        return () => window.removeEventListener("beforeunload", beforeUnload);
    }, [dirty]);
    useEffect(() => {
        let valid = true;
        setSkills([]);
        const abort = new AbortController();
        void listCommerceSkillOptions(abort.signal)
            .then((result) => {
                if (valid && state.isCurrent()) setSkills(result.skills);
            })
            .catch(() => {});
        return () => {
            valid = false;
            abort.abort();
        };
    }, [userId]);
    const parameters = (): VideoReplicationParameters => ({
        model: modelOptionName(selectedModel),
        logicalModelId: logicalModelIDForConfig({ ...config, model: selectedModel }) || undefined,
        channelId: resolveModelChannel(config, selectedModel)?.id,
        modelLabel: modelDisplayName(config, selectedModel),
        ratio,
        resolution,
        generateAudio,
        subtitles: draft.subtitles,
        faceConsent: false,
        watermark: false,
    });
    async function confirmAction(title: string, content: string) {
        return new Promise<boolean>((resolve) => modal.confirm({ title, content, okText: "继续", cancelText: "取消", onOk: () => resolve(true), onCancel: () => resolve(false) }));
    }
    async function leaveProject(action: () => void | Promise<unknown>) {
        if (dirty) {
            if (!(await confirmAction("当前策划还有未保存修改", "继续切换前会将完整编辑暂存本机，返回该项目后可以继续保存。"))) return;
            try {
                await draftStore.setItem(cacheKey, JSON.stringify({ ...draft, pending: [...pending.current] }));
            } catch {
                message.error("草稿暂存失败，请先保存当前编辑后再切换");
                return;
            }
        }
        await action();
    }
    async function save(kind: "title" | "brief" | "options" | "script", confirm = false) {
        const normalizedBrief = { ...draft.brief, ...Object.fromEntries((["features", "sellingPoints", "scenarios", "uncertainFacts"] as const).map((key) => [key, lines((draft.brief[key] || []).join("\n"))])) };
        const invalidatesScripts = draft.scripts.length > 0 && ((kind === "brief" && JSON.stringify(normalizedBrief) !== JSON.stringify(saved?.brief)) || (kind === "options" && JSON.stringify(draft.options) !== JSON.stringify(saved?.options)));
        if (invalidatesScripts && !(await confirmAction("商品信息或创作设定已修改", "保存后已有候选剧本将失效，包括尚未保存的分镜编辑。确认清除旧剧本并继续吗？"))) return;
        const changes =
            kind === "title"
                ? {}
                : kind === "brief"
                  ? { brief: normalizedBrief, confirmed: confirm, manualBrief: Boolean(draft.manualBrief) }
                  : kind === "options"
                    ? { options: draft.options, parameters: parameters() }
                    : { scripts: draft.scripts, selectedScriptId: draft.selected, parameters: parameters() };
        const value = await state.save({ ...changes, title: draft.title });
        if (value && state.isCurrent()) {
            const cleared =
                kind === "title"
                    ? ["title"]
                    : kind === "brief"
                      ? ["brief", "manualBrief", "title"]
                      : kind === "options"
                        ? ["options", "title", "model", "ratio", "resolution", "audio", "subtitles"]
                        : ["selected", "title", "model", "ratio", "resolution", "audio", "subtitles", ...[...pending.current].filter((key) => key.startsWith("script:"))];
            for (const key of cleared) pending.current.delete(key);
            if (invalidatesScripts) for (const key of [...pending.current]) if (key.startsWith("script:") || key === "selected") pending.current.delete(key);
            const stillDirty = pending.current.size > 0;
            setDirty(stillDirty);
            setCacheSaved(false);
            setDraft((current) => ({
                ...current,
                revision: value.storyboardRevision,
                ...(kind === "brief" ? { brief: normalizedBrief } : {}),
                ...(invalidatesScripts ? { scripts: [], selected: "" } : {}),
                ...(kind === "script" ? { scripts: value.analysis?.viral?.scripts || current.scripts, selected: value.analysis?.viral?.selectedScriptId || current.selected } : {}),
            }));
            if (!stillDirty) {
                try {
                    await draftStore.removeItem(cacheKey);
                } catch {
                    /* The saved revision remains authoritative. */
                }
            }
            if (confirm) setStep(2);
        }
        return value;
    }
    async function addManualScript() {
        const value = await save("options");
        if (!value || !state.isCurrent()) return;
        if (pending.current.size) {
            message.warning("请先保存其他分区的修改，再新建手工剧本");
            return;
        }
        const existing = value.analysis?.viral?.scripts || [];
        if (existing.length >= 3) return;
        const manual: ViralScript = {
            id: `local_${createClientUUID()}`,
            source: "manual",
            title: "手工填写剧本",
            angle: "",
            hook: "",
            director: Object.fromEntries(Object.keys(directorLabels).map((key) => [key, ""])) as ViralDirector,
            shots: Array.from({ length: Math.ceil(draft.options.seconds / 60) }, (_, index) => ({
                id: `shot_${index + 1}`,
                seconds: Math.min(60, draft.options.seconds - index * 60),
                title: `镜头 ${index + 1}`,
                scene: "",
                shotSize: "",
                camera: "",
                action: "",
                evidence: "",
                performance: "",
                lighting: "",
                voiceover: "",
                speaker: "",
                delivery: "",
                sound: "",
                transition: "",
                subtitle: "",
                referenceIds: [],
            })),
        };
        patch({ scripts: [...existing, manual], selected: manual.id });
        message.info("已创建手工编辑稿，请填写开场钩子和逐镜动作后保存；这不是 AI 生成结果");
    }
    async function startScripts() {
        const value = await save("options");
        if (pending.current.size) {
            message.warning("还有其他未保存修改，请先保存对应的信息或剧本");
            return;
        }
        if (value && state.isCurrent()) await state.analyze("script");
    }
    async function showPreview() {
        if (!selectedModel || !script) return;
        const value = await save("script");
        if (!value || !state.isCurrent()) return;
        if (pending.current.size) {
            message.warning("还有其他候选或设定未保存，请分别保存后再预览");
            return;
        }
        const plan = await state.preview();
        if (!plan || !state.isCurrent()) return;
        setPreview(plan);
        setEstimate(null);
        setBudget(null);
        setQuoting(true);
        try {
            if (!creditsEnabled) {
                setEstimate(0);
                return;
            }
            const quotes = await Promise.all(
                plan.segments.map((segment, index) =>
                    quoteReplicationTasks({
                        config,
                        model: selectedModel,
                        ratio: plan.parameters.ratio,
                        resolution: plan.parameters.resolution,
                        seconds: [segment.seconds],
                        referenceCount: plan.imageCount + (index > 0 && plan.parameters.referenceMode === "reference" ? 1 : 0),
                        referenceMode: plan.parameters.referenceMode || "reference",
                        audioCount: plan.audioCount,
                        generateAudio: plan.parameters.generateAudio,
                    }),
                ),
            );
            if (!state.isCurrent()) return;
            if (quotes.every((quote) => quote.credits !== null)) {
                const total = quotes.reduce((sum, quote) => sum + (quote.credits || 0), 0);
                setEstimate(total);
                setBudget(Math.ceil((total + (project?.spentCredits || 0)) * 100) / 100);
            }
        } catch (cause) {
            if (state.isCurrent()) message.warning(cause instanceof Error ? cause.message : "暂时无法估价，请填写预算上限");
        } finally {
            if (state.isCurrent()) setQuoting(false);
        }
    }
    async function submit() {
        if (!preview) return;
        const value = await state.generate({ revision: preview.revision, previewDigest: preview.digest, idempotencyKey: createClientUUID(), estimatedCredits: estimate || 0, budgetCredits: creditsEnabled ? budget || 0 : 0 });
        if (value && state.isCurrent()) setPreview(null);
    }
    const field = (label: string, node: ReactNode) => (
        <label className="vvp-field">
            <span>{label}</span>
            {node}
        </label>
    );
    return (
        <div className="vvp-shell" hidden={hidden}>
            <aside className="vvp-sidebar">
                <div className="vvp-kind">{kindSwitch}</div>
                {modeSwitch}
                <div className="vvp-brand">
                    <span className="vvp-icon">
                        <Sparkles size={23} />
                    </span>
                    <div>
                        <strong>爆款策划</strong>
                        <p>从一个商品，到一个好故事</p>
                    </div>
                </div>
                <ol className="vvp-steps">
                    {["商品素材", "确认信息", "视频设定"].map((title, index) => (
                        <li key={title}>
                            <button type="button" className={step === index ? "is-current" : ""} disabled={(index === 1 && !productCount) || (index > 1 && !saved?.confirmed)} onClick={() => setStep(index)}>
                                <span>{index < step ? <Check size={16} /> : `0${index + 1}`}</span>
                                <div>
                                    <strong>{title}</strong>
                                    <small>{["让创作看见真实商品", "核对卖点，减少虚构", "形成剧本与拍摄方案"][index]}</small>
                                </div>
                            </button>
                        </li>
                    ))}
                </ol>
                <div className="vvp-history-head">
                    <strong>历史策划</strong>
                    <Button type="text" size="small" aria-label="刷新策划历史" disabled={dirty || disabled} icon={<RefreshCw size={14} />} onClick={() => void state.reload()} />
                </div>
                <Button block icon={<Plus size={16} />} disabled={disabled} onClick={() => void leaveProject(() => state.newProject())}>
                    新建策划
                </Button>
                <div className="vvp-history">
                    {state.projects.map((item) => (
                        <button key={item.id} className={project?.id === item.id ? "is-current" : ""} disabled={disabled} onClick={() => void leaveProject(() => state.openProject(item.id))}>
                            <Film size={16} />
                            <span>
                                <strong>{item.title}</strong>
                                <small>{item.stage || "等待添加商品"}</small>
                            </span>
                        </button>
                    ))}
                    {!state.loading && !state.projects.length && <p>保存后的策划会出现在这里</p>}
                </div>
                <div className="vvp-note">
                    <BookOpen size={16} />
                    <span>先确认商品事实，再形成创意。每份剧本都可以继续编辑。</span>
                </div>
            </aside>
            <main className="vvp-main">
                <div className="vvp-mobile-history">
                    <Select
                        aria-label="切换历史策划"
                        value={project?.id}
                        placeholder="选择历史策划"
                        disabled={disabled}
                        options={state.projects.map((item) => ({ value: item.id, label: item.title }))}
                        onChange={(id) => void leaveProject(() => state.openProject(id))}
                    />
                    <Button icon={<Plus size={15} />} disabled={disabled} onClick={() => void leaveProject(() => state.newProject())}>
                        新建策划
                    </Button>
                </div>
                <header className="vvp-header">
                    <div>
                        <span className="vvp-eyebrow">商品视频创作</span>
                        <h1>{["好故事，从真实商品开始", "让每一个卖点都有依据", draft.scripts.length ? "把创意变成可拍的剧本" : "为你的商品选择表达方式"][step]}</h1>
                        <p>{["上传商品图片，描述你想呈现的细节。参考视频与音色都可以稍后加入。", "识别结果是草稿。请补充商品名称，核对可见特征和真实卖点。", "确定创作方向，比较候选方案，确认分镜后再生成视频。"][step]}</p>
                    </div>
                    <Tag>{saved?.ruleVersion || "原创策划"}</Tag>
                </header>
                {state.publicConfig?.viralDisabled && <Alert type="warning" showIcon title="爆款策划暂未开放" />}
                {state.error && <Alert type="error" showIcon title={state.error} closable />}
                {project?.error && <Alert type="error" showIcon title={project.error} />}
                {project?.plan && !project.planStale && !state.working && (project.status === "failed" || project.paused) && (
                    <Popconfirm title="重试未完成片段？" description="沿用已确认模型与累计预算，已成功片段会保留。" onConfirm={() => state.retry()}>
                        <Button disabled={disabled || dirty} icon={<RefreshCw size={15} />}>
                            重试未完成片段
                        </Button>
                    </Popconfirm>
                )}
                {state.loading ? (
                    <div className="vvp-loading">
                        <Spin tip="读取策划工作区" />
                    </div>
                ) : (
                    <>
                        {project && (
                            <div className="vvp-project-title">
                                <Input aria-label="策划名称" value={draft.title} maxLength={60} disabled={disabled} onChange={(event) => patch({ title: event.target.value })} />
                                <Button icon={<Save size={14} />} disabled={disabled || !pending.current.has("title") || !draft.title.trim()} onClick={() => void save("title")}>
                                    保存名称
                                </Button>
                                <Tag color={dirty ? "orange" : "green"}>{dirty ? (cacheSaved ? "修改已暂存本机，请保存" : "修改尚未保存，请点击保存") : "已保存到项目"}</Tag>
                                <Popconfirm title="删除这份策划？生成的媒体资源仍保留在素材库。" onConfirm={() => state.removeProject(project.id)}>
                                    <Button type="text" danger aria-label="删除当前策划" icon={<Trash2 size={15} />} disabled={disabled} />
                                </Popconfirm>
                            </div>
                        )}
                        {state.working && (
                            <section className="vvp-progress" aria-live="polite">
                                <Spin />
                                <div>
                                    <strong>{project?.stage || "正在处理"}</strong>
                                    <Progress percent={project?.progress || 0} showInfo={false} />
                                </div>
                                {project?.status !== "analyzing" && <Button onClick={() => void state.cancel()}>取消生成</Button>}
                            </section>
                        )}
                        {step === 0 && (
                            <section className="vvp-materials">
                                {slots.map((slot) => {
                                    const assets = project?.assets.filter((item) => item.category === slot.category) || [];
                                    return (
                                        <div className={`vvp-material ${slot.category === "product_image" ? "vvp-material-hero" : ""}`} key={slot.category}>
                                            <div className="vvp-section-title">
                                                <div>
                                                    <h2>{slot.label}</h2>
                                                    <p>{slot.hint}</p>
                                                </div>
                                                <span>
                                                    {assets.length}/{slot.max}
                                                </span>
                                            </div>
                                            <div className="vvp-asset-grid">
                                                {assets.map((asset) => (
                                                    <div className="vvp-asset" key={asset.id}>
                                                        {asset.mimeType.startsWith("image/") ? (
                                                            <img src={resourceFileUrl(asset.resourceId)} alt={asset.name} />
                                                        ) : asset.mimeType.startsWith("video/") ? (
                                                            <video src={resourceFileUrl(asset.resourceId)} controls preload="metadata" />
                                                        ) : (
                                                            <audio src={resourceFileUrl(asset.resourceId)} controls preload="metadata" />
                                                        )}
                                                        <small title={asset.name}>{asset.name}</small>
                                                        <Button type="text" danger size="small" disabled={disabled || dirty} aria-label={`移除${asset.name}`} icon={<Trash2 size={13} />} onClick={() => void state.removeAsset(asset.id)} />
                                                    </div>
                                                ))}
                                                {assets.length < slot.max && (
                                                    <label className={`vvp-upload ${disabled ? "is-disabled" : ""}`}>
                                                        <ImagePlus size={26} />
                                                        <strong>上传{slot.label}</strong>
                                                        <small>点击选择文件</small>
                                                        <input
                                                            type="file"
                                                            aria-label={`上传${slot.label}`}
                                                            accept={slot.accept}
                                                            multiple={slot.max > 1}
                                                            disabled={disabled || dirty}
                                                            onChange={(event) => {
                                                                const files = event.target.files;
                                                                if (files?.length) void state.upload(Array.from(files).slice(0, slot.max - assets.length), slot.category);
                                                                event.target.value = "";
                                                            }}
                                                        />
                                                    </label>
                                                )}
                                            </div>
                                            <Button type="text" icon={<FolderOpen size={14} />} disabled={disabled || dirty || assets.length >= slot.max} onClick={() => setPicker(slot.category)}>
                                                从素材库选择
                                            </Button>
                                            {slot.category === "reference_video" && !assets.length && (
                                                <div className="vvp-link">
                                                    <Input value={link} onChange={(event) => setLink(event.target.value)} disabled={disabled} placeholder="粘贴视频分享链接" aria-label="参考视频分享链接" />
                                                    <Button disabled={disabled || dirty || !link.trim()} onClick={() => void state.importLink(link)}>
                                                        导入
                                                    </Button>
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}
                                <div className="vvp-actions">
                                    {dirty && <span>请先保存其他步骤中的修改，再调整素材或重新识别。</span>}
                                    <Button
                                        disabled={disabled || !productCount || dirty}
                                        onClick={() => {
                                            patch({ manualBrief: true });
                                            setStep(1);
                                        }}
                                    >
                                        自行填写商品信息
                                    </Button>
                                    <span>商品图是唯一必填素材</span>
                                    <Button type="primary" size="large" icon={<Sparkles size={17} />} disabled={disabled || !productCount || dirty} loading={state.busy.includes("识别")} onClick={() => void state.analyze("recognize")}>
                                        识别商品并继续
                                    </Button>
                                </div>
                            </section>
                        )}
                        {step === 1 && (
                            <section className="vvp-panel">
                                <div className="vvp-section-title">
                                    <h2>确认商品信息</h2>
                                    <Tag>请人工核对</Tag>
                                </div>
                                <Alert type="info" showIcon title="可核对 AI 识别结果，也可以自行填写。手工填写代表你提供的商品信息，不是 AI 识别结论。" />
                                <Checkbox checked={Boolean(draft.manualBrief)} disabled={disabled} onChange={(event) => patch({ manualBrief: event.target.checked })}>
                                    以上商品信息由我填写，允许跳过 AI 识别
                                </Checkbox>
                                <div className="vvp-fields">
                                    {field("商品名称", <Input value={draft.brief.name} maxLength={120} disabled={disabled} onChange={(event) => patch({ brief: { ...draft.brief, name: event.target.value } })} />)}
                                    {field("具体品类", <Input value={draft.brief.category} maxLength={100} disabled={disabled} onChange={(event) => patch({ brief: { ...draft.brief, category: event.target.value } })} />)}
                                    {field("目标人群", <Input value={draft.brief.audience} disabled={disabled} onChange={(event) => patch({ brief: { ...draft.brief, audience: event.target.value } })} />)}
                                </div>
                                <div className="vvp-fields">
                                    {(
                                        [
                                            ["features", "可见特征"],
                                            ["sellingPoints", "已确认卖点"],
                                            ["scenarios", "使用场景"],
                                            ["uncertainFacts", "未确认信息（不会当作商品事实）"],
                                        ] as const
                                    ).map(([key, label]) => (
                                        <div key={key}>
                                            {field(
                                                label,
                                                <Input.TextArea
                                                    rows={4}
                                                    value={(draft.brief[key] || []).join("\n")}
                                                    disabled={disabled}
                                                    placeholder="每行一项"
                                                    onChange={(event) => patch({ brief: { ...draft.brief, [key]: event.target.value.split("\n") } })}
                                                />,
                                            )}
                                        </div>
                                    ))}
                                </div>
                                <div className="vvp-actions">
                                    <Button disabled={disabled} icon={<Save size={15} />} onClick={() => void save("brief")}>
                                        保存信息
                                    </Button>
                                    <Button type="primary" size="large" disabled={disabled || !draft.brief.name || !draft.brief.category} onClick={() => void save("brief", true)}>
                                        确认信息，进入视频设定 <ArrowRight size={16} />
                                    </Button>
                                </div>
                            </section>
                        )}
                        {step === 2 && (
                            <>
                                <section className="vvp-panel">
                                    <div className="vvp-section-title">
                                        <h2>视频设定</h2>
                                        <span>一个清晰角度，一条完整故事</span>
                                    </div>
                                    <div className="vvp-fields">
                                        {field(
                                            "目标平台",
                                            <Select
                                                value={draft.options.platform}
                                                onChange={(platform) => patchOptions({ platform })}
                                                disabled={disabled}
                                                options={[
                                                    { value: "douyin", label: "抖音" },
                                                    { value: "tiktok", label: "TikTok" },
                                                    { value: "xiaohongshu", label: "小红书" },
                                                    { value: "ecommerce", label: "商品详情" },
                                                ]}
                                            />,
                                        )}
                                        {field(
                                            "表达语言",
                                            <Select value={draft.options.language} onChange={(language) => patchOptions({ language })} disabled={disabled} options={["中文", "英语", "日语", "西班牙语"].map((value) => ({ value, label: value }))} />,
                                        )}
                                        {field("视频总时长（秒）", <InputNumber min={4} max={120} precision={0} value={draft.options.seconds} disabled={disabled} onChange={(seconds) => patchOptions({ seconds: seconds || 15 })} />)}
                                        {field("候选剧本", <Select value={draft.options.count} disabled={disabled} onChange={(count) => patchOptions({ count })} options={[1, 2, 3].map((value) => ({ value, label: `${value} 条候选` }))} />)}
                                        {field(
                                            "内容类型",
                                            <Select
                                                value={draft.options.contentType}
                                                disabled={disabled}
                                                onChange={(contentType) => patchOptions({ contentType })}
                                                options={["卖点演示", "场景种草", "痛点解决", "开箱体验", "品牌氛围"].map((value) => ({ value, label: value }))}
                                            />,
                                        )}
                                        {field(
                                            "拍摄方式",
                                            <Select
                                                value={draft.options.shootingStyle}
                                                disabled={disabled}
                                                onChange={(shootingStyle) => patchOptions({ shootingStyle })}
                                                options={["实景产品摄影", "真人分享", "桌面开箱", "商业棚拍", "电影感特写"].map((value) => ({ value, label: value }))}
                                            />,
                                        )}
                                        {field("视频风格", <Input value={draft.options.videoStyle} disabled={disabled} onChange={(event) => patchOptions({ videoStyle: event.target.value })} />)}
                                        {field("场景", <Input value={draft.options.scene} disabled={disabled} placeholder="例如：早晨的厨房" onChange={(event) => patchOptions({ scene: event.target.value })} />)}
                                    </div>
                                    {field(
                                        "补充要求",
                                        <Input.TextArea
                                            rows={3}
                                            value={draft.options.instruction}
                                            disabled={disabled}
                                            maxLength={4000}
                                            placeholder="想突出什么、避免什么、希望观众记住什么？"
                                            onChange={(event) => patchOptions({ instruction: event.target.value })}
                                        />,
                                    )}
                                    {field(
                                        "创作 Skills（可选）",
                                        <Select
                                            mode="multiple"
                                            maxCount={8}
                                            value={draft.options.skillIds}
                                            disabled={disabled}
                                            onChange={(skillIds) => patchOptions({ skillIds })}
                                            placeholder="可选择已安装且启用的技能；未选时使用内置创作规则"
                                            options={skills.map((skill) => ({ value: skill.skillId, label: skill.skillName }))}
                                        />,
                                    )}
                                    {(project?.assets || [])
                                        .filter((asset) => asset.category === "voice_audio")
                                        .map((asset) => (
                                            <div key={asset.id}>
                                                {field(
                                                    `音色「${asset.name}」对应的说话人`,
                                                    <Input
                                                        value={draft.options.voiceBindings.find((binding) => binding.assetId === asset.id)?.speaker || ""}
                                                        disabled={disabled}
                                                        placeholder="例如：旁白、主播、小李；与分镜说话人保持一致"
                                                        onChange={(event) => patchOptions({ voiceBindings: [...draft.options.voiceBindings.filter((binding) => binding.assetId !== asset.id), { assetId: asset.id, speaker: event.target.value }] })}
                                                    />,
                                                )}
                                            </div>
                                        ))}
                                    <div className="vvp-actions">
                                        <Button icon={<Save size={15} />} disabled={disabled} onClick={() => void save("options")}>
                                            保存设定
                                        </Button>
                                        <Button icon={<Plus size={16} />} disabled={disabled || !saved?.confirmed || draft.scripts.length >= 3} onClick={() => void addManualScript()}>
                                            手工新建剧本
                                        </Button>
                                        <Button type="primary" size="large" icon={<Sparkles size={17} />} disabled={disabled || !saved?.confirmed} onClick={() => void startScripts()}>
                                            {draft.scripts.length ? "重新策划候选剧本" : "开始策划剧本"}
                                        </Button>
                                    </div>
                                </section>
                                {!draft.scripts.length && (
                                    <div className="vvp-empty">
                                        <Clapperboard size={42} />
                                        <h2>让商品成为故事的主角</h2>
                                        <p>完成设定后，将生成可编辑的导演设计与逐镜分镜。</p>
                                        <div>
                                            <span>开场钩子</span>
                                            <ArrowRight size={14} />
                                            <span>卖点证据</span>
                                            <ArrowRight size={14} />
                                            <span>完整兑现</span>
                                        </div>
                                    </div>
                                )}
                                {draft.scripts.length > 0 && (
                                    <section className="vvp-scripts">
                                        <div className="vvp-section-title">
                                            <h2>候选剧本</h2>
                                            <span>{saved?.skills?.length ? `已使用 ${saved.skills.length} 份技能` : "内置原创视频创作规则"}</span>
                                        </div>
                                        <div className="vvp-candidates">
                                            {draft.scripts.map((item, index) => (
                                                <button type="button" key={item.id} disabled={disabled} className={item.id === draft.selected ? "is-current" : ""} onClick={() => patch({ selected: item.id })}>
                                                    <span>
                                                        方案 0{index + 1}
                                                        {item.source === "manual" ? " · 手工填写" : ""}
                                                    </span>
                                                    <h3>{item.title}</h3>
                                                    <p>{item.angle}</p>
                                                    <small>{item.hook}</small>
                                                    {item.id === draft.selected && <Check size={18} />}
                                                </button>
                                            ))}
                                        </div>
                                        {script && (
                                            <div className="vvp-panel">
                                                <div className="vvp-fields">
                                                    {field("剧本标题", <Input value={script.title} disabled={disabled} onChange={(event) => patchScript({ title: event.target.value })} />)}
                                                    {field("说服角度", <Input value={script.angle} disabled={disabled} onChange={(event) => patchScript({ angle: event.target.value })} />)}
                                                </div>
                                                {field("开场钩子", <Input.TextArea rows={2} value={script.hook} disabled={disabled} onChange={(event) => patchScript({ hook: event.target.value })} />)}
                                                <Collapse
                                                    items={[
                                                        {
                                                            key: "director",
                                                            label: "导演设计 · 开场、节奏与兑现",
                                                            children: (
                                                                <div className="vvp-fields">
                                                                    {(Object.entries(directorLabels) as [keyof ViralDirector, string][]).map(([key, label]) => (
                                                                        <div key={key}>
                                                                            {field(
                                                                                label,
                                                                                <Input.TextArea
                                                                                    rows={2}
                                                                                    value={script.director[key]}
                                                                                    disabled={disabled}
                                                                                    onChange={(event) => patchScript({ director: { ...script.director, [key]: event.target.value } })}
                                                                                />,
                                                                            )}
                                                                        </div>
                                                                    ))}
                                                                </div>
                                                            ),
                                                        },
                                                    ]}
                                                />
                                                <div className="vvp-section-title vvp-shot-heading">
                                                    <h2>逐镜分镜</h2>
                                                    <Tag color={script.shots.reduce((sum, shot) => sum + shot.seconds, 0) === draft.options.seconds ? "green" : "red"}>
                                                        合计 {script.shots.reduce((sum, shot) => sum + shot.seconds, 0)} / {draft.options.seconds} 秒
                                                    </Tag>
                                                </div>
                                                <div className="vvp-shots">
                                                    {script.shots.map((shot, index) => (
                                                        <article key={shot.id} className="vvp-shot">
                                                            <header>
                                                                <span>镜头 {String(index + 1).padStart(2, "0")}</span>
                                                                <label>
                                                                    时长{" "}
                                                                    <InputNumber
                                                                        aria-label={`镜头${index + 1}时长`}
                                                                        min={1}
                                                                        max={60}
                                                                        precision={0}
                                                                        value={shot.seconds}
                                                                        disabled={disabled}
                                                                        onChange={(seconds) => patchShot(shot.id, { seconds: seconds || 1 })}
                                                                    />{" "}
                                                                    秒
                                                                </label>
                                                                <Button
                                                                    danger
                                                                    type="text"
                                                                    disabled={disabled || script.shots.length <= 1}
                                                                    aria-label={`删除镜头${index + 1}`}
                                                                    icon={<Trash2 size={14} />}
                                                                    onClick={() => patchScript({ shots: script.shots.filter((item) => item.id !== shot.id) })}
                                                                />
                                                            </header>
                                                            <div className="vvp-fields">
                                                                {(Object.entries(shotLabels) as [keyof ViralShot, string][]).map(([key, label]) => (
                                                                    <div key={key}>
                                                                        {field(
                                                                            label,
                                                                            <Input.TextArea
                                                                                rows={key === "action" || key === "voiceover" ? 3 : 1}
                                                                                value={String(shot[key] || "")}
                                                                                disabled={disabled}
                                                                                onChange={(event) => patchShot(shot.id, { [key]: event.target.value })}
                                                                            />,
                                                                        )}
                                                                    </div>
                                                                ))}
                                                            </div>
                                                            {field(
                                                                "引用图片",
                                                                <Select
                                                                    mode="multiple"
                                                                    value={shot.referenceIds || []}
                                                                    disabled={disabled}
                                                                    onChange={(referenceIds) => patchShot(shot.id, { referenceIds })}
                                                                    options={(project?.assets || []).filter((asset) => asset.mimeType.startsWith("image/")).map((asset) => ({ value: asset.id, label: asset.name }))}
                                                                />,
                                                            )}
                                                        </article>
                                                    ))}
                                                </div>
                                                <Button
                                                    icon={<Plus size={14} />}
                                                    disabled={disabled || script.shots.length >= 40}
                                                    onClick={() =>
                                                        patchScript({
                                                            shots: [
                                                                ...script.shots,
                                                                {
                                                                    id: `shot_${createClientUUID().replaceAll("-", "").slice(0, 12)}`,
                                                                    seconds: 1,
                                                                    title: "新镜头",
                                                                    scene: "",
                                                                    shotSize: "",
                                                                    camera: "",
                                                                    action: "",
                                                                    evidence: "",
                                                                    performance: "",
                                                                    lighting: "",
                                                                    voiceover: "",
                                                                    speaker: "",
                                                                    delivery: "",
                                                                    sound: "",
                                                                    transition: "",
                                                                    subtitle: "",
                                                                    referenceIds: [],
                                                                },
                                                            ],
                                                        })
                                                    }
                                                >
                                                    添加镜头
                                                </Button>
                                                <div className="vvp-generation">
                                                    <div className="vvp-fields">
                                                        {field(
                                                            "视频模型",
                                                            <Select
                                                                showSearch
                                                                optionFilterProp="label"
                                                                value={selectedModel || undefined}
                                                                disabled={disabled}
                                                                placeholder="请在后台配置可用视频模型"
                                                                onChange={(model) => patch({ model, ratio: "", resolution: "" })}
                                                                options={models.map((model) => ({ value: model, label: modelDisplayName(config, model) }))}
                                                            />,
                                                        )}
                                                        {field("画面比例", <Select value={ratio} disabled={disabled} onChange={(ratio) => patch({ ratio })} options={allowedRatios.map((value) => ({ value, label: value }))} />)}
                                                        {field(
                                                            "分辨率",
                                                            <Select value={resolution || undefined} disabled={disabled} onChange={(resolution) => patch({ resolution })} options={allowedResolutions.map((value) => ({ value, label: value }))} />,
                                                        )}
                                                    </div>
                                                    <Checkbox checked={generateAudio} disabled={disabled || fixedAudio !== undefined} onChange={(event) => patch({ audio: event.target.checked })}>
                                                        生成声音与口播（需模型支持）
                                                    </Checkbox>
                                                    <Checkbox checked={draft.subtitles} disabled={disabled} onChange={(event) => patch({ subtitles: event.target.checked })}>
                                                        后期叠加分镜字幕
                                                    </Checkbox>
                                                    <div className="vvp-actions">
                                                        <Button icon={<Save size={15} />} disabled={disabled} onClick={() => void save("script")}>
                                                            保存全部剧本
                                                        </Button>
                                                        <Button size="large" type="primary" icon={<Film size={16} />} disabled={disabled || !selectedModel} onClick={() => void showPreview()}>
                                                            预览方案并生成视频
                                                        </Button>
                                                    </div>
                                                </div>
                                            </div>
                                        )}
                                    </section>
                                )}
                            </>
                        )}
                        {Boolean(project?.outputs.length || project?.runs.length) && (
                            <section className="vvp-panel">
                                <div className="vvp-section-title">
                                    <h2>视频作品</h2>
                                    <span>已消耗 {project?.spentCredits.toFixed(2)} 积分</span>
                                </div>
                                <div className="vvp-outputs">
                                    {project?.outputs.map((output) => (
                                        <article key={output.id}>
                                            {output.resourceId && <video controls src={resourceFileUrl(output.resourceId)} preload="metadata" />}
                                            <Tag color={output.status === "succeeded" ? "green" : "default"}>{output.status === "succeeded" ? "已完成" : output.status === "checking" ? "质量检查中" : output.status}</Tag>
                                            {output.error && <p>{output.error}</p>}
                                            {output.resourceId && (
                                                <a href={resourceFileUrl(output.resourceId)} target="_blank" rel="noreferrer">
                                                    打开完整视频
                                                </a>
                                            )}
                                        </article>
                                    ))}
                                </div>
                                <Collapse
                                    items={[
                                        {
                                            key: "runs",
                                            label: `生成片段与版本（${project?.runs.length || 0}）`,
                                            children: project?.runs.map((run) => (
                                                <div className="vvp-run" key={run.id}>
                                                    <Tag>{run.status}</Tag>
                                                    <span>版本 {run.version}</span>
                                                    {run.outputResourceId && <video controls src={resourceFileUrl(run.outputResourceId)} preload="metadata" />}
                                                    {run.error && <p>{run.error}</p>}
                                                </div>
                                            )),
                                        },
                                    ]}
                                />
                            </section>
                        )}
                    </>
                )}
            </main>
            {picker && (
                <AssetLibraryPickerModal
                    open
                    title="选择策划素材"
                    items={[]}
                    categoryLabels={{}}
                    remoteLibrary
                    acceptRemoteItems
                    mediaKinds={[picker === "reference_video" ? "video" : picker === "voice_audio" ? "audio" : "image"]}
                    remoteKind={picker === "reference_video" ? "video" : picker === "voice_audio" ? "audio" : "image"}
                    multiple={false}
                    onClose={() => setPicker(null)}
                    onConfirm={async (_ids, picked) => {
                        const item = picked?.[0];
                        const asset = item?.asset;
                        const key = asset && "storageKey" in asset.data ? asset.data.storageKey : item?.imageStorageKey;
                        const resourceId = resourceIdFromStorageKey(key);
                        if (!resourceId) {
                            message.error("请选择已上传到当前账号的媒体素材");
                            return;
                        }
                        const result = await state.addResource(picker, resourceId, item?.title || "参考素材");
                        if (result) setPicker(null);
                    }}
                />
            )}
            <Modal
                title="确认视频生成方案"
                open={Boolean(preview)}
                onCancel={() => !state.busy && setPreview(null)}
                footer={
                    <>
                        <Button disabled={Boolean(state.busy)} onClick={() => setPreview(null)}>
                            继续编辑
                        </Button>
                        <Button type="primary" loading={Boolean(state.busy) || quoting} disabled={quoting || (creditsEnabled && (budget === null || budget <= 0))} onClick={() => void submit()}>
                            确认并开始生成
                        </Button>
                    </>
                }
                width={620}
            >
                {preview && (
                    <div className="vvp-confirm">
                        <Alert
                            type="info"
                            showIcon
                            title={`将创建 ${preview.segments.length} 个视频任务，合计 ${preview.segments.reduce((sum, segment) => sum + segment.seconds, 0)} 秒`}
                            description={preview.usesTailFrame ? "各段依次生成，以上一段末帧衔接，完成后自动合成。" : "视频完成后进入后期合成与质量检查。"}
                        />
                        <div className="vvp-segments">
                            {preview.segments.map((segment, index) => (
                                <span key={segment.id}>
                                    第 {index + 1} 段 · {segment.start}–{segment.start + segment.seconds} 秒
                                </span>
                            ))}
                        </div>
                        <p>
                            {preview.parameters.modelLabel || preview.parameters.model} · {preview.parameters.ratio} · {preview.parameters.resolution} · {preview.parameters.generateAudio ? "生成音频" : "静音"}
                        </p>
                        <p>
                            参考图片 {preview.imageCount} 张 · 音色 {preview.audioCount} 段{preview.usesTailFrame ? " · 后续段另含衔接尾帧" : ""}
                        </p>
                        <strong>{quoting ? "正在获取模型报价…" : estimate === null ? "暂时无法预估，任务按现有计费规则结算" : `预计 ${estimate.toFixed(2)} 积分`}</strong>
                        {creditsEnabled && field("本项目累计预算上限（积分）", <InputNumber aria-label="生成预算上限" min={0.01} precision={2} value={budget} onChange={setBudget} />)}
                        <small>确认后会调用真实视频模型。修改剧本或模型后需要重新预览。</small>
                    </div>
                )}
            </Modal>
        </div>
    );
}
