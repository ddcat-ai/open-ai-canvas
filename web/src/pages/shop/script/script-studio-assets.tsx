import { App } from "antd";
import { ArrowUp, AudioLines, Check, ImagePlus, Link2, MapPinned, Sparkles, Upload, UserRound, X } from "lucide-react";
import { motion, useReducedMotion } from "motion/react";
import { useRef, useState } from "react";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { isAPIMartMusicProtocol } from "@/lib/apimart-music-options";
import { resourceFileUrl, uploadResourceFile } from "@/services/api/resources";
import type { ViralStudioAssetSelection, ViralStudioStory } from "@/services/api/viral-plan";
import { resolveModelChannel, resolveModelRequestConfig, selectableModelsByCapability, useEffectiveConfig } from "@/stores/use-config-store";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import { CreationMediaPending } from "@/components/creation-shared/creation-workspace-messages";
import { quoteStoryAsset, submitStoryAsset, type StoryAssetMode, type StoryAssetQuote } from "./library/studio-story-assets-api";
import { studioStoryVoice } from "./library/studio-story-voice";
import { studioModelOptions } from "./library/studio-models";
import { ModelPicker } from "@/components/model-picker";
import { CastVoicePreview } from "@/pages/projects/studio/cast-voice";
import "@/pages/projects/studio/asset-browser.css";
import "./script-studio-assets.css";
import { studioAssetFields as fields } from "./script-studio-asset-tasks";

const assetCategories = [{ id: "character", label: "角色" }, { id: "scene", label: "场景" }, { id: "audio", label: "声音" }] as const;
type AssetCategory = (typeof assetCategories)[number]["id"];
const assetStatusLabels = { draft: "待生成", pending: "生成中", ready: "已就绪", failed: "可重试" };
type AssetFilter = keyof typeof assetStatusLabels | "all";
const assetFilters: { id: AssetFilter; label: string }[] = [
    { id: "all", label: "全部" }, { id: "draft", label: "待生成" }, { id: "pending", label: "生成中" },
    { id: "ready", label: "已就绪" }, { id: "failed", label: "可重试" },
];

type Job = { asset: ViralStudioStory["assets"][number]; kind: StoryAssetMode };
const inputs = { textCount: 1, characterCount: 0, imageCount: 0, videoCount: 0, audioCount: 0 };
const labels = { image: "图片", audio: "声音" };

export default function StudioAssetsPanel({ p, story, onBusy }: { p: ViralPlan; story: ViralStudioStory; onBusy: (busy: boolean) => void }) {
    const { modal, message } = App.useApp();
    const config = useEffectiveConfig();
    const reduced = useReducedMotion();
    const [imageModel, setImageModel] = useState("");
    const [audioModel, setAudioModel] = useState("");
    const [busy, setBusy] = useState(false);
    const lock = useRef(false);
    const [category, setCategory] = useState<AssetCategory>("character");
    const [filter, setFilter] = useState<AssetFilter>("all");
    const [selection, setSelection] = useState("");
    const detailRef = useRef<HTMLElement>(null);
    const resultsRef = useRef<HTMLElement>(null);
    const jobs: Job[] = story.assets.flatMap((asset) => [
        ...(!asset.voiceOnly ? [{ asset, kind: "image" as const }] : []),
        ...(asset.kind === "character" && asset.voiceText && p.generateAudio && !story.displayOnly ? [{ asset, kind: "audio" as const }] : []),
    ]);
    const pick = (job: Job): Partial<ViralStudioAssetSelection> => p.options.studioAssets?.find((item) => item.id === job.asset.id) || {};
    const isPending = (job: Job) => Boolean(pick(job)[fields[job.kind].pending]);
    const isReady = (job: Job) => Boolean(pick(job)[fields[job.kind].resource]);
    const room = {
        image: Math.max(0, p.limit - p.images.length - jobs.filter((job) => job.kind === "image" && (isReady(job) || isPending(job))).length),
        audio: Math.max(0, p.maxAudios - p.voices.length - jobs.filter((job) => job.kind === "audio" && !pick(job).audioPreviewOnly && (isReady(job) || isPending(job))).length),
    };
    const imageModels = selectableModelsByCapability(config, "image").filter((model) => resolveModelChannel(config, model).scope === "system");
    const audioModels = selectableModelsByCapability(config, "audio").filter((model) =>
        resolveModelChannel(config, model).scope === "system" && !isAPIMartMusicProtocol(resolveModelRequestConfig(config, model).interfaceType));
    const models = {
        image: imageModels.includes(imageModel) ? imageModel : imageModels[0] || "",
        audio: audioModels.includes(audioModel) ? audioModel : audioModels[0] || "",
    };
    const setWorking = (value: boolean) => {
        lock.current = value;
        setBusy(value);
        onBusy(value);
    };
    const missing = jobs.filter((job) => !isReady(job) && !isPending(job));
    let imageSlots = room.image;
    const batch = missing.filter(({ kind }) => {
        if (!models[kind]) return false;
        if (kind === "audio") return true;
        if (imageSlots <= 0) return false;
        imageSlots--;
        return true;
    });
    const audioReferenceSetting = (job: Job, hasSlot: boolean) => {
        const current = pick(job);
        return { audioPreviewOnly: current.audioId ? current.audioPreviewOnly : !hasSlot || undefined };
    };

    const generate = async (requested: Job[]) => {
        const projectId = p.project?.id;
        if (lock.current || !projectId || !requested.length) return;
        const session = captureUserSession();
        setWorking(true);
        try {
            const variants = studioModelOptions(config, models.image);
            const quoted: { job: Job; quote: StoryAssetQuote }[] = [];
            for (const job of requested) {
                const { kind, asset } = job;
                const ratio = variants.ratio;
                const quote = await quoteStoryAsset({
                    kind, item: asset, text: kind === "image" ? asset.prompt : asset.voiceText || "", voice: kind === "audio" ? studioStoryVoice(asset, story.plot) : { gender: "", instructions: "" },
                    settings: { model: models.image, ratio, resolution: variants.resolution, view: "turnaround", voice: true },
                    config, audioModel: models.audio, conversationId: projectId, messageId: ["studio", story.id, asset.id, kind].join(":"),
                    previousId: pick(job)[fields[kind].task], signal: session.signal, imageRatio: ratio,
                });
                quoted.push({ job, quote });
            }
            assertCurrentUserSession(session);
            const total = quoted.reduce((sum, item) => sum + item.quote.amountMicrocredits, 0);
            const price = (total / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
            const approved = await modal.confirm({
                title: quoted.length === 1 ? "生成" + labels[quoted[0].job.kind] : "生成剧情资产",
                content: "提交 " + quoted.length + " 项素材，预计使用 " + price + " 积分。",
                okText: "确认生成", cancelText: "取消",
            });
            if (!approved) return;
            if (quoted.length === 1) setSelection(quoted[0].job.asset.id);
            let audioSlots = room.audio;
            for (const { job, quote } of quoted) {
                assertCurrentUserSession(session);
                const task = await submitStoryAsset(job.kind, quote);
                assertCurrentUserSession(session);
                const field = fields[job.kind];
                const audioSetting: Pick<ViralStudioAssetSelection, "audioPreviewOnly"> = job.kind === "audio" ? audioReferenceSetting(job, audioSlots > 0) : {};
                if (job.kind === "audio" && !isReady(job) && !audioSetting.audioPreviewOnly) audioSlots--;
                p.updateStudioAsset(story.id, job.asset.id, { ...audioSetting, [field.task]: task.id, [field.pending]: true, [field.failed]: undefined });
            }
        } catch {
            if (!session.signal.aborted) message.warning("部分素材暂未提交。已提交的任务仍会生成，可重试剩余素材。");
        } finally {
            setWorking(false);
        }
    };

    const upload = async (job: Job, file?: File) => {
        if (lock.current || !file) return;
        const session = captureUserSession();
        setWorking(true);
        try {
            const resource = await uploadResourceFile(file, job.kind, { fileName: file.name, signal: session.signal });
            assertCurrentUserSession(session);
            const field = fields[job.kind];
            const audioSetting = job.kind === "audio" ? audioReferenceSetting(job, room.audio > 0) : {};
            p.updateStudioAsset(story.id, job.asset.id, { ...audioSetting, [field.resource]: resource.id, [field.pending]: false, [field.failed]: undefined });
        } catch {
            if (!session.signal.aborted) message.warning("素材还没上传完成，请检查格式后重试。");
        } finally {
            setWorking(false);
        }
    };

    if (!jobs.length) return <p className="ss-studio-empty">这段剧情可直接使用商品素材写分镜。</p>;

    const statusFor = (job: Job) => isPending(job) ? "pending" : pick(job)[fields[job.kind].failed] ? "failed" : isReady(job) ? "ready" : "draft";
    const entriesFor = (category: AssetCategory) => jobs.filter((job) =>
        category === "audio" ? job.kind === "audio" : job.kind === "image" && job.asset.kind === category,
    );
    const categories = assetCategories.filter(({ id }) => entriesFor(id).length > 0);
    const currentCategory = categories.find(({ id }) => id === category) || categories[0];
    const entries = entriesFor(currentCategory.id);
    const visible = entries.filter((job) => filter === "all" || statusFor(job) === filter);
    const active = entries.find(({ asset }) => asset.id === selection) || visible[0];
    const readyCount = jobs.filter(isReady).length;

    const chooseCategory = (next: AssetCategory) => {
        setCategory(next);
        setFilter("all");
        setSelection("");
    };

    const chooseAsset = (id: string) => {
        setSelection(id);
        if (window.matchMedia("(max-width: 960px)").matches) {
            requestAnimationFrame(() => detailRef.current?.scrollIntoView({ block: "nearest", behavior: reduced ? "instant" : "smooth" }));
        }
    };

    const renderTools = (job: Job) => {
        const { kind, asset } = job;
        const field = fields[kind];
        const current = pick(job);
        const resource = current[field.resource];
        const pending = isPending(job);
        const blocked = busy || pending || (kind === "image" && !resource && !room.image);
        return <div className="ss-asset-tools">
            <button type="button" className="ss-ghost ss-asset-generate" disabled={blocked || !models[kind]} onClick={() => void generate([job])}>
                {kind === "image" ? <ImagePlus size={15} /> : <AudioLines size={15} />}
                {pending ? "生成中…" : resource ? "重新生成" + labels[kind] : "生成" + labels[kind]}
            </button>
            <label className="ss-ghost ss-studio-upload" data-disabled={blocked || undefined}>
                <Upload size={15} />上传{labels[kind]}
                <input type="file" accept={kind + "/*"} disabled={blocked} aria-label={"为" + asset.name + "上传" + labels[kind]} onChange={(event) => {
                    void upload(job, event.currentTarget.files?.[0]);
                    event.currentTarget.value = "";
                }} />
            </label>
            {resource && <button type="button" className="ss-icon-btn" title={"移除" + labels[kind]} aria-label={"为" + asset.name + "移除" + labels[kind]} disabled={busy || pending}
                onClick={() => p.updateStudioAsset(story.id, asset.id, { [field.resource]: undefined, [field.failed]: undefined })}><X size={15} /></button>}
        </div>;
    };

    const renderPreview = (job: Job) => {
        const asset = pick(job);
        const resource = asset[fields[job.kind].resource];
        const status = statusFor(job);
        const Icon = job.kind === "audio" ? AudioLines : job.asset.kind === "scene" ? MapPinned : UserRound;
        if (status === "pending") {
            const taskId = asset[fields[job.kind].task];
            return <div className="generation-pending-host">
                <CreationMediaPending
                    item={{ id: job.asset.id, role: "assistant", mode: "image", content: "", createdAt: "", taskIds: taskId ? [taskId] : undefined }}
                    audio={job.kind === "audio"}
                />
            </div>;
        }
        return <>
            {job.kind === "image" && resource && <img src={resourceFileUrl(resource)} alt={job.asset.name} loading="lazy" />}
            {(!resource || job.kind === "audio") && <div className="ss-asset-placeholder" data-kind={job.kind} aria-hidden="true">
                <Icon size={27} strokeWidth={1.4} />
            </div>}
            <span className="ss-asset-status" data-status={status}>
                {status === "ready" && <Check size={12} />}
                {assetStatusLabels[status]}
            </span>
        </>;
    };

    const renderVoice = (job: Job) => {
        const { audioId: resource, audioPreviewOnly, audioFailed } = pick(job);
        return <section className="ss-asset-voice" aria-label={job.asset.name + "的声音"}>
            <h4><AudioLines size={15} />角色声音</h4>
            {job.asset.voiceText && <p className="ss-asset-sample">{job.asset.voiceText}</p>}
            {resource && <div className="ss-asset-binding">
                <CastVoicePreview name={job.asset.name} resourceId={resource} />
                <span>{!audioPreviewOnly && <Link2 size={13} />}{audioPreviewOnly ? "仅试听" : "已绑定给 " + job.asset.name}</span>
            </div>}
            {audioFailed && <p className="ss-asset-notice" role="status">声音暂未生成，可以重试或上传。</p>}
            {renderTools(job)}
            {resource && (!audioPreviewOnly || room.audio > 0) && <div className="ss-asset-tools">
                <button type="button" className="ss-ghost" disabled={busy || isPending(job)}
                    onClick={() => p.updateStudioAsset(story.id, job.asset.id, { audioPreviewOnly: audioPreviewOnly ? undefined : true })}>
                    {audioPreviewOnly ? "用作参考音频" : "仅保留试听"}
                </button>
            </div>}
        </section>;
    };

    const modelPicker = (kind: StoryAssetMode, options: string[], onChange: (model: string) => void) => (
        <div className="ss-asset-model">
            <span>{kind === "image" ? "图片模型" : "声音模型"}</span>
            <ModelPicker config={config} capability={kind} value={models[kind]} onChange={(model) => { if (!busy) onChange(model); }}
                modelFilter={(model) => options.includes(model)} placeholder="暂无可用模型" closeOnSelect showSelectedPrice={false} adaptiveTrigger fullWidth workspaceSurface />
        </div>
    );

    return <motion.section className="ss-asset-browser" initial={reduced ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} aria-label="剧情资产库">
        <header className="ss-asset-toolbar">
            <div className="ss-asset-toolbar-row">
                <div className="drama-tabs" role="tablist" aria-label="资产类型">
                    {categories.map(({ id, label }, index) => <button key={id} type="button" className="drama-tab" role="tab" id={"ss-assets-tab-" + id}
                        aria-selected={id === currentCategory.id} aria-controls="ss-asset-results" tabIndex={id === currentCategory.id ? 0 : -1}
                        onClick={() => chooseCategory(id)} onKeyDown={(event) => {
                            const offset = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
                            if (!offset) return;
                            event.preventDefault();
                            const next = categories[(index + offset + categories.length) % categories.length].id;
                            chooseCategory(next);
                            document.getElementById("ss-assets-tab-" + next)?.focus();
                        }}>
                        {label}<span className="drama-tab-count">{entriesFor(id).length}</span>
                    </button>)}
                </div>
                <div className="ss-asset-batch">
                    <span role="status">{readyCount} / {jobs.length} 项就绪</span>
                    <button type="button" className="ss-primary" disabled={busy || !batch.length} onClick={() => void generate(batch)}><Sparkles size={15} />全部生成</button>
                </div>
            </div>
            <div className="ss-asset-toolbar-row ss-asset-models">
                {modelPicker("image", imageModels, setImageModel)}
                {jobs.some(({ kind }) => kind === "audio") && modelPicker("audio", audioModels, setAudioModel)}
            </div>
        </header>
        {missing.length > batch.length && <p className="ss-asset-notice ss-asset-banner" role="status">部分资产超出视频模型的参考数量，或缺少生成模型。可调整模型、替换资产，或用已就绪的资产写分镜。</p>}
        {currentCategory.id === "audio" && p.maxAudios === 0 && <p className="ss-asset-notice ss-asset-banner">当前视频模型不支持参考音频，生成或上传声音后可试听。</p>}
        <div className="ss-asset-workbench">
            <section id="ss-asset-results" className="ss-asset-results" ref={resultsRef} tabIndex={-1} role="tabpanel" aria-labelledby={"ss-assets-tab-" + currentCategory.id}>
                <div className="drama-filters ss-asset-filters" role="group" aria-label="按状态筛选">
                    {assetFilters.map(({ id, label }) => {
                        const count = id === "all" ? entries.length : entries.filter((job) => statusFor(job) === id).length;
                        return (id === "all" || count > 0 || id === filter) && <button key={id} type="button" className={id === "failed" ? "drama-filter is-alert" : "drama-filter"}
                            aria-pressed={filter === id} onClick={() => { setFilter(id); setSelection(""); }}>{label}<b>{count}</b></button>;
                    })}
                </div>
                <div className="drama-cast-grid ss-asset-grid">
                    {visible.map((job) => (
                        <article className="drama-cast-card" key={job.asset.id} aria-current={active?.asset.id === job.asset.id}>
                            <button type="button" className="drama-cast-card-trigger" aria-label={"查看" + job.asset.name + "的" + (job.kind === "audio" ? "声音" : "参考图")} onClick={() => chooseAsset(job.asset.id)}>
                                <div className="drama-cast-card-media ss-asset-card-media">{renderPreview(job)}</div>
                                <div className="drama-cast-card-body">
                                    <strong>{job.asset.name}</strong>
                                    <p className="drama-cast-card-desc">{job.kind === "audio" ? job.asset.voicePrompt || job.asset.voiceText : job.asset.description}</p>
                                </div>
                            </button>
                            {job.kind === "image" && pick(job).audioId && <div className="ss-asset-card-voice">
                                <CastVoicePreview name={job.asset.name} resourceId={pick(job).audioId} />
                            </div>}
                        </article>
                    ))}
                </div>
                {!visible.length && <p className="ss-asset-empty">当前筛选下没有资产</p>}
            </section>
            <aside className="ss-asset-detail" ref={detailRef} aria-label="资产详情">
                {active ? <motion.div className="ss-asset-identity" key={active.asset.id + active.kind} initial={reduced ? false : { opacity: 0 }} animate={{ opacity: 1 }}>
                    <button type="button" className="ss-asset-back" onClick={() => {
                        resultsRef.current?.focus({ preventScroll: true });
                        resultsRef.current?.scrollIntoView({ block: "start", behavior: reduced ? "instant" : "smooth" });
                    }}><ArrowUp size={14} />返回资产列表</button>
                    <div className="ss-asset-detail-heading">
                        <div><small>{currentCategory.label}设定</small><h3>{active.asset.name}</h3></div>
                        {active.kind === "audio" && <AudioLines size={19} aria-hidden="true" />}
                    </div>
                    {active.kind === "image" ? <>
                        <div className="drama-cast-hero ss-asset-detail-media">{renderPreview(active)}</div>
                        {active.asset.description && <p className="ss-asset-description">{active.asset.description}</p>}
                        {pick(active).imageFailed && <p className="ss-asset-notice" role="status">图片暂未生成，可以重试或上传。</p>}
                        {renderTools(active)}
                        {jobs.some((job) => job.kind === "audio" && job.asset.id === active.asset.id) && renderVoice({ asset: active.asset, kind: "audio" })}
                    </> : renderVoice(active)}
                </motion.div> : <p className="ss-asset-empty">选择资产查看详情</p>}
            </aside>
        </div>
    </motion.section>;
}
