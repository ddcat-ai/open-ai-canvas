import { memo, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Input, InputNumber, Select, Switch } from "antd";
import { AlertCircle, BookCopy, Brush, Clapperboard, Film, FolderOpen, Gem, Inbox, Lock, MapPinned, Maximize2, Pencil, RefreshCw, ScrollText, SlidersHorizontal, Upload, UserRound, UsersRound, Cpu, Play, Plus, Link2, Shirt, Trash2, X } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { SettingsRow } from "@/components/ui/product/settings-row";
import { CanvasImagePreview } from "@/components/canvas/canvas-image-preview";
import { dramaChoiceKey, dramaResolutionAfterModelChange, dramaVideoRatioIssue, dramaVideoResolutionIssue } from "@/lib/drama/model-choice";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import { dramaKeys } from "@/lib/canvas/canvas-short-drama-contract";
import type { ThinkingRequest } from "@/lib/text-thinking";
import {
    getDramaCastImpact,
    regenerateDramaCast,
    regenerateDramaCasts,
    setDramaCastImage,
    updateDramaCast,
    updateDramaCastLook,
    deleteDramaCastLook,
    updateDramaSettings,
    type DramaAssetSettings,
    type DramaCapability,
    type DramaCast,
    type DramaCastKind,
    type DramaEpisodeMode,
    type DramaSettings,
    type DramaMediaMode,
    type DramaModelChoice,
    type DramaProductionView,
    type DramaReviewMode,
    type DramaSkillRef,
    type DramaTextThinking,
    type DramaVideoContinuity,
} from "@/services/api/drama";

import { aspectRatioValue, CAST_KIND_LABEL, EpisodeGroupField, formatCredits, MEDIA_MODE_LABEL, mediaBusy, MediaThumb, NovelDialogueField, parseList, REVIEW_LABEL, VIDEO_CONTINUITY_LABEL } from "../drama-shared";
import { AssetSchemePicker } from "../asset-scheme";
import { DramaModelPicker, useDramaModelCatalog } from "../drama-model-picker";
import { DramaAssetImageModels, DramaTextSteps, VideoResolutionField, type DramaAssetResolutionField, type DramaStepSkills } from "../step-settings";
import type { DramaSkillStep } from "../prompt-skill";
import { DramaSoundField, WorldNotesField } from "../drama-shared";
import { StoryboardRules } from "../storyboard-rules";
import { progressFillStyle } from "@/lib/progress-fill";
import { uploadResourceFile } from "@/services/api/resources";
import { DramaTakeList } from "./take-list";
import { CastLibraryPicker } from "./cast-library-picker";
import { CastBatchVoiceDialog, CastVoiceField, CastVoicePreview } from "./cast-voice";
import { CastLooks } from "./cast-looks";
import { CastImageFields, type CastImageFieldsValue } from "./cast-image-fields";
import { CastCreateDialog } from "./cast-create-dialog";
import { castCategories, CastCategoryInput } from "./cast-category";
import { CastProjectImport } from "./cast-project-import";
import { DramaSettingsSchemes } from "./settings-schemes";
import type { DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";

// ===== 设定 =====

const CAST_KIND_ICON: Record<DramaCastKind, ReactNode> = { character: <UserRound className="size-6 opacity-30" />, prop: <Gem className="size-6 opacity-30" />, scene: <MapPinned className="size-6 opacity-30" /> };
const CAST_KINDS: DramaCastKind[] = ["character", "prop", "scene"];
const CAST_TABS = ["character", "look", "prop", "scene"] as const;
type CastTab = (typeof CAST_TABS)[number];

type CastFilter = "all" | "failed" | "busy" | "locked";

/** 资产参考图统一横版 16:9；角色按参考图方案的画幅（内置方案均为 16:9）。图片完整显示不裁切，占位与成图同尺寸。 */
const ASSET_IMAGE_RATIO = "16:9";

function castRatio(kind: DramaCastKind, ratios: CastRatios) {
    const ratio = (kind === "character" && ratios.character) || ASSET_IMAGE_RATIO;
    const [width, height] = ratio.split(":").map(Number);
    const orientation = width && height ? (width > height ? "is-wide" : width < height ? "is-tall" : "is-square") : "is-tall";
    return { style: { "--drama-cast-ratio": aspectRatioValue(ratio) } as CSSProperties, orientation };
}

export type CastRatios = { character: string };

const castImageLoading = <span className="drama-cast-media-state is-loading" role="status" aria-label="参考图加载中" />;
const castImageFailed = (
    <span className="drama-cast-media-state">
        <AlertCircle className="size-3.5" />
        图片加载失败
    </span>
);

export function CastPanel({
    projectId,
    cast,
    ratios,
    focusId,
    assetsPending,
    releasing,
    onFocus,
    onOpenInbox,
    onChanged,
    onReleaseAssets,
    onOpenCanvas,
    canvasOpening,
}: {
    projectId: string;
    cast: DramaCast[];
    ratios: CastRatios;
    focusId: string;
    assetsPending: boolean;
    releasing: boolean;
    onFocus: (id: string) => void;
    onOpenInbox: () => void;
    onChanged: () => void;
    onReleaseAssets: () => void;
    /** 把设定投送到精修画布（已投送则定位）。 */
    onOpenCanvas: (castId: string) => void;
    /** 正在打开画布的设定 ID。 */
    canvasOpening?: string;
}) {
    const [kind, setKind] = useState<CastTab>("character");
    const [category, setCategory] = useState<string>();
    const [filter, setFilter] = useState<CastFilter>("all");
    const [creating, setCreating] = useState(false);
    const [importing, setImporting] = useState(false);
    const [batchVoiceOpen, setBatchVoiceOpen] = useState(false);
    const focused = cast.find((item) => item.id === focusId);
    const focusedKind = focused?.kind;
    const focusedParent = focused?.parentId;
    useEffect(() => {
        if (focusedKind) setKind((current) => (focusedParent ? (current === "character" ? current : "look") : focusedKind));
    }, [focusId, focusedKind, focusedParent]);
    const bases = cast.filter((item) => !item.parentId);
    const kindItems = kind === "look" ? cast.filter((item) => item.parentId) : bases.filter((item) => item.kind === kind);
    const baseCategory = new Map(bases.map((item) => [item.id, item.category || ""]));
    const categoryOf = (item: DramaCast) => baseCategory.get(item.parentId || item.id) || "";
    const categories = castCategories(kind === "look" ? "character" : kind, bases);
    const ofKind = category === undefined ? kindItems : kindItems.filter((item) => categoryOf(item) === category);
    const failed = cast.filter((item) => item.imageStatus === "failed").length;
    const count = (predicate: (item: DramaCast) => boolean) => ofKind.filter(predicate).length;
    const filters: Array<[CastFilter, string, number]> = [
        ["all", "全部", ofKind.length],
        ["failed", "失败", count((item) => item.imageStatus === "failed")],
        ["busy", "生成中", count((item) => mediaBusy(item.imageStatus))],
        ["locked", "已锁定", count((item) => item.locked)],
    ];
    const list = ofKind.filter((item) => {
        if (filter === "failed") return item.imageStatus === "failed";
        if (filter === "busy") return mediaBusy(item.imageStatus);
        if (filter === "locked") return item.locked;
        return true;
    });
    const active = focusId ? cast.find((item) => item.id === focusId) : undefined;
    const kindRatio = castRatio(kind === "look" ? "character" : kind, ratios);
    const tabLabel = (value: CastTab) => (value === "look" ? "造型" : CAST_KIND_LABEL[value]);
    // 导入或外部保存后回填新设定；媒体轮询和锁定状态变化不打断正在输入的表单。
    const activeFormKey = active
        ? JSON.stringify([
              active.id,
              active.name,
              active.category,
              active.lookName,
              active.appearance,
              active.aliasesJson,
              active.voiceInstructions,
              active.imagePrompt,
              active.imageStyleId,
              active.imageStyleName,
              active.imageStylePrompt,
              active.lookFromChapter,
              active.lookToChapter,
          ])
        : "";
    return (
        <div className="drama-view drama-cast-layout">
            <section className="drama-view-main">
                <div className="drama-view-head drama-cast-head">
                    <div className="drama-cast-head-row">
                        <div className="drama-tabs" role="tablist" aria-label="设定类型">
                            {CAST_TABS.map((value) => (
                                <button
                                    key={value}
                                    type="button"
                                    role="tab"
                                    className="drama-tab"
                                    aria-selected={kind === value}
                                    onClick={() => {
                                        setKind(value);
                                        setCategory(undefined);
                                        setFilter("all");
                                    }}
                                >
                                    {tabLabel(value)}
                                    <span className="drama-tab-count">{value === "look" ? cast.filter((item) => item.parentId).length : bases.filter((item) => item.kind === value).length}</span>
                                </button>
                            ))}
                        </div>
                        <div className="drama-cast-toolbar">
                            {failed ? (
                                <Button icon={<Inbox className="size-4" />} onClick={onOpenInbox}>
                                    查看失败原因 · {failed}
                                </Button>
                            ) : null}
                            {kind === "character" ? (
                                <Button icon={<Play className="size-4" />} onClick={() => setBatchVoiceOpen(true)}>
                                    批量生成音色
                                </Button>
                            ) : null}
                            <Button icon={<Link2 className="size-4" />} onClick={() => setImporting(true)}>
                                关联已有作品素材
                            </Button>
                            <Button type="primary" icon={<Plus className="size-4" />} onClick={() => setCreating(true)}>
                                新增设定
                            </Button>
                        </div>
                    </div>
                    <div className="drama-cast-head-filters">
                        <Select
                            aria-label="筛选创作分类"
                            showSearch
                            optionFilterProp="label"
                            className="drama-category-filter"
                            allowClear
                            placeholder="全部创作分类"
                            value={category}
                            onChange={setCategory}
                            options={[{ value: "", label: "未分类" }, ...categories.map((name) => ({ value: name, label: name }))]}
                        />
                        <div className="drama-filters" role="group" aria-label="筛选">
                            {filters.map(([key, label, value]) => (
                                <button key={key} type="button" className={`drama-filter ${key === "failed" && value ? "is-alert" : ""}`} aria-pressed={filter === key} onClick={() => setFilter(key)}>
                                    {label}
                                    <b>{value}</b>
                                </button>
                            ))}
                        </div>
                    </div>
                </div>
                <div className="drama-view-scroll thin-scrollbar">
                    {assetsPending && cast.some((item) => item.imageStatus === "" || item.imageStatus === "draft") ? (
                        <div className="drama-banner is-ready is-flush">
                            <Clapperboard className="size-5 shrink-0 text-[var(--workspace-accent)]" />
                            <div className="drama-banner-text">
                                <strong>参考图还没有生成</strong>
                                <span>先核对角色、道具、场景与造型的名称和外观描述，满意后再生成参考图；也可以点开卡片单独点「生成参考图」。参考图会随剧情段视频请求一起发送，保持人物和道具一致。</span>
                            </div>
                            <Button type="primary" icon={<Play className="size-4" />} loading={releasing} onClick={onReleaseAssets}>
                                生成全部参考图
                            </Button>
                        </div>
                    ) : null}
                    <div className={`drama-cast-grid ${kindRatio.orientation}`}>
                        {list.map((item) => {
                            const itemLooks = item.kind === "character" && !item.parentId ? cast.filter((look) => look.parentId === item.id) : [];
                            const summaryText = item.parentId
                                ? `${cast.find((base) => base.id === item.parentId)?.name || item.name} · ${item.imageStyleName || "沿用作品风格"}`
                                : item.appearance || item.role || parseList(item.aliasesJson).join("、") || item.description || "暂无外观描述";
                            return (
                                <div key={item.id} className="drama-cast-card" aria-current={item.id === active?.id || item.id === active?.parentId}>
                                    <button type="button" className="drama-cast-card-trigger" aria-label={`编辑${item.lookName || item.name}`} onClick={() => onFocus(item.id)}>
                                        <div className="drama-cast-card-media" style={kindRatio.style}>
                                            {item.imageResourceId ? <MediaThumb resourceId={item.imageResourceId} alt={item.name} loading={castImageLoading} failed={castImageFailed} /> : null}
                                            {!item.imageResourceId || mediaBusy(item.imageStatus) || item.imageStatus === "failed" || item.imageStatus === "" ? (
                                                <div className={`drama-shot-placeholder ${mediaBusy(item.imageStatus) ? "is-busy" : ""}`}>
                                                    {item.imageStatus === "failed" ? (
                                                        <span className="drama-cast-card-failed">
                                                            <AlertCircle className="size-3.5" />
                                                            生成失败
                                                        </span>
                                                    ) : item.imageResourceId ? (
                                                        "更新中…"
                                                    ) : (
                                                        CAST_KIND_ICON[item.kind]
                                                    )}
                                                </div>
                                            ) : null}
                                            {item.locked ? (
                                                <span className="drama-shot-flags">
                                                    <span className="drama-flag is-lock">
                                                        <Lock className="size-3" />
                                                    </span>
                                                </span>
                                            ) : null}
                                            <span className="drama-cast-card-edit-cue" aria-hidden>
                                                <Pencil className="size-3" />
                                                编辑
                                            </span>
                                        </div>
                                        <div className="drama-cast-card-body">
                                            <div className="drama-cast-card-title">
                                                <strong>{item.lookName || item.name}</strong>
                                                {categoryOf(item) && <span className="drama-category-badge">{categoryOf(item)}</span>}
                                                {!categoryOf(item) && item.role && <span className="drama-cast-role-tag">{item.role}</span>}
                                            </div>
                                            <p className="drama-cast-card-desc">{summaryText}</p>
                                        </div>
                                    </button>
                                    {itemLooks.length > 0 ? (
                                        <div className="drama-cast-look-switcher" role="group" aria-label={`${item.name}的造型`}>
                                            {[item, ...itemLooks].map((look) => (
                                                <button type="button" key={look.id} aria-label={`切换到${look.lookName || "基础造型"}`} title={look.lookName || "基础造型"} aria-pressed={look.id === active?.id} onClick={() => onFocus(look.id)}>
                                                    {look.imageResourceId ? <MediaThumb resourceId={look.imageResourceId} alt={look.lookName || "基础造型"} /> : <Shirt className="size-4 opacity-40" />}
                                                </button>
                                            ))}
                                        </div>
                                    ) : null}
                                    {item.kind === "character" && !item.parentId ? (
                                        <div className="drama-cast-card-foot">
                                            <CastVoicePreview resourceId={item.voiceSampleResourceId} name={item.name} />
                                            {itemLooks.length > 0 && <small className="drama-cast-look-count">{itemLooks.length} 套造型</small>}
                                        </div>
                                    ) : null}
                                </div>
                            );
                        })}
                    </div>
                    {!list.length ? (
                        <div className="drama-empty">
                            <UserRound className="size-7" />
                            <span>{category !== undefined || filter !== "all" ? "没有符合筛选的设定" : kind === "look" ? "选择角色后可添加造型，或从已有作品关联素材" : `可新增${CAST_KIND_LABEL[kind]}，也可从已有作品关联素材`}</span>
                        </div>
                    ) : null}
                </div>
            </section>
            <AppModal
                open={Boolean(active)}
                onCancel={() => onFocus("")}
                centered
                flush
                footer={null}
                closable={false}
                title={null}
                width="min(960px, calc(100vw - 48px))"
                rootClassName="drama-root drama-cast-modal"
                aria-label={active ? `编辑 ${active.lookName || active.name}` : "编辑设定"}
            >
                {active ? (
                    <CastEditor
                        key={activeFormKey}
                        projectId={projectId}
                        cast={active}
                        categories={categories}
                        parent={active.parentId ? cast.find((item) => item.id === active.parentId) : undefined}
                        looks={cast.filter((item) => item.parentId === active.id)}
                        ratios={ratios}
                        onChanged={onChanged}
                        onClose={() => onFocus("")}
                        onOpenCanvas={() => onOpenCanvas(active.id)}
                        canvasOpening={canvasOpening === active.id}
                    />
                ) : null}
            </AppModal>
            {creating ? (
                <CastCreateDialog
                    projectId={projectId}
                    initialKind={kind === "look" ? "character" : kind}
                    initialCategory={category}
                    cast={cast}
                    onClose={() => setCreating(false)}
                    onCreated={(item) => {
                        setKind(item.kind);
                        setCategory(undefined);
                        setFilter("all");
                        onFocus(item.id);
                        onChanged();
                    }}
                />
            ) : null}
            {importing ? <CastProjectImport projectId={projectId} currentCast={cast} onClose={() => setImporting(false)} onImported={onChanged} /> : null}
            {batchVoiceOpen ? <CastBatchVoiceDialog projectId={projectId} casts={cast} restyle={false} onClose={() => setBatchVoiceOpen(false)} onChanged={onChanged} /> : null}
        </div>
    );
}

function CastEditor({
    projectId,
    cast,
    categories,
    parent,
    looks,
    ratios,
    onChanged,
    onClose,
    onOpenCanvas,
    canvasOpening,
}: {
    projectId: string;
    cast: DramaCast;
    categories: string[];
    parent?: DramaCast;
    looks: DramaCast[];
    ratios: CastRatios;
    onChanged: () => void;
    onClose: () => void;
    onOpenCanvas: () => void;
    canvasOpening: boolean;
}) {
    const { message, modal } = App.useApp();
    const [previewing, setPreviewing] = useState(false);
    const [name, setName] = useState(cast.lookName || cast.name);
    const [category, setCategory] = useState(cast.category || "");
    const [aliases, setAliases] = useState(parseList(cast.aliasesJson));
    const [appearance, setAppearance] = useState(cast.appearance);
    const [voiceInstructions, setVoiceInstructions] = useState(cast.voiceInstructions);
    const [imageFields, setImageFields] = useState<CastImageFieldsValue>({ imagePrompt: cast.imagePrompt || "", imageStyleId: cast.imageStyleId || "", imageStyleName: cast.imageStyleName || "", imageStylePrompt: cast.imageStylePrompt || "" });
    const [from, setFrom] = useState<number | null>(cast.lookFromChapter || null);
    const [to, setTo] = useState<number | null>(cast.lookToChapter || null);
    const [restyle, setRestyle] = useState(true);
    const isLook = Boolean(cast.parentId);
    const impactQuery = useQuery({ queryKey: dramaKeys.castImpact(projectId, cast.id), queryFn: ({ signal }) => getDramaCastImpact(projectId, cast.id, signal) });
    const imageDirty = (["imagePrompt", "imageStyleId", "imageStyleName", "imageStylePrompt"] as const).some((key) => (imageFields[key] || "") !== (cast[key] || ""));
    const contentDirty =
        imageDirty ||
        name !== (cast.lookName || cast.name) ||
        appearance !== cast.appearance ||
        voiceInstructions !== cast.voiceInstructions ||
        aliases.join("|") !== parseList(cast.aliasesJson).join("|") ||
        (isLook && ((from || 0) !== (cast.lookFromChapter || 0) || (to || 0) !== (cast.lookToChapter || 0)));
    const categoryDirty = !isLook && category.trim() !== (cast.category || "");
    const dirty = contentDirty || categoryDirty;
    const fields = { ...(contentDirty ? { name, aliases, appearance, voiceInstructions, ...imageFields } : {}), ...(categoryDirty ? { category: category.trim() } : {}) };
    const saveFields = () => (isLook ? updateDramaCastLook(projectId, cast.id, { lookName: name, appearance, ...imageFields, fromChapter: from || 0, toChapter: to || 0, restyleSegments: restyle }) : updateDramaCast(projectId, cast.id, fields));
    const save = useMutation({
        mutationFn: async () => {
            await saveFields();
        },
        onSuccess: () => {
            message.success("设定已保存");
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });
    const lock = useMutation({ mutationFn: (locked: boolean) => updateDramaCast(projectId, cast.id, { locked }), onSuccess: onChanged });
    const regenerate = useMutation({
        mutationFn: async () => {
            if (dirty) await saveFields();
            return regenerateDramaCast(projectId, cast.id, restyle);
        },
        onSuccess: (result) => {
            message.success(result.affectedSegments ? `正在重新生成参考图；${result.affectedSegments} 个剧情段的视频需重新生成` : "正在重新生成参考图");
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "操作失败"),
    });
    // 上传或从素材库选的形象图直接成为参考图并锁定：不会被重新生成覆盖，剧情段视频按这张图生成。
    const fileRef = useRef<HTMLInputElement>(null);
    const [libraryOpen, setLibraryOpen] = useState(false);
    const imageAdopted = (result: Awaited<ReturnType<typeof setDramaCastImage>>) => {
        if (result.unchanged) message.info("已在使用这张图");
        else message.success(result.affectedSegments ? `已替换并锁定形象；${result.affectedSegments} 个剧情段的视频需重新生成` : "已替换并锁定形象，之后的剧情段视频按这张图生成");
        onChanged();
    };
    const upload = useMutation({
        mutationFn: async (file: File) => {
            const resource = await uploadResourceFile(file, "image", { fileName: file.name });
            return setDramaCastImage(projectId, cast.id, resource.id, restyle);
        },
        onSuccess: imageAdopted,
        onError: (error) => message.error(error instanceof Error ? error.message : "上传失败"),
    });
    // 素材库选图的失败由选择弹窗内联显示，这里只处理成功。
    const adoptLibraryImage = async (resourceId: string) => imageAdopted(await setDramaCastImage(projectId, cast.id, resourceId, restyle));
    const impact = impactQuery.data;
    const isCharacter = cast.kind === "character" && !isLook;
    const kindLabel = isLook ? "造型" : CAST_KIND_LABEL[cast.kind];
    const busy = save.isPending || regenerate.isPending || upload.isPending || mediaBusy(cast.imageStatus);
    const parentReady = !isLook || (parent?.imageStatus === "ready" && Boolean(parent.imageResourceId));
    return (
        <div className="drama-cast-modal-shell">
            <header className="drama-cast-modal-head">
                <div className="drama-cast-modal-title">
                    <span className="drama-eyebrow">{kindLabel}设定</span>
                    <h3>{cast.lookName || cast.name}</h3>
                    {cast.sourceProjectId ? (
                        <span className="drama-cast-modal-badge">
                            <Link2 className="size-3" /> 已关联其他作品素材
                        </span>
                    ) : null}
                </div>
                <div className="drama-cast-modal-head-ops">
                    <label className="drama-switch-label">
                        <Lock className="size-3.5" />
                        锁定形象
                        <Switch size="small" checked={cast.locked} loading={lock.isPending} onChange={(checked) => lock.mutate(checked)} />
                    </label>
                    <Button type="text" icon={<X className="size-4" />} aria-label="关闭设定弹窗" onClick={onClose} />
                </div>
            </header>
            <div className="drama-cast-modal-body">
                <div className="drama-cast-modal-media thin-scrollbar">
                    <div className="drama-cast-hero" style={castRatio(cast.kind, ratios).style}>
                        {cast.imageResourceId ? <MediaThumb resourceId={cast.imageResourceId} alt={cast.name} loading={castImageLoading} failed={castImageFailed} /> : null}
                        {cast.imageResourceId ? (
                            <button type="button" className="drama-cast-hero-zoom" aria-label={`放大查看${cast.lookName || cast.name}的参考图`} title="点击放大查看" onClick={() => setPreviewing(true)}>
                                <span className="drama-cast-hero-zoom-hint" aria-hidden="true">
                                    <Maximize2 className="size-3.5" />
                                </span>
                            </button>
                        ) : null}
                        {!cast.imageResourceId || mediaBusy(cast.imageStatus) || cast.imageStatus === "failed" ? (
                            <div className={`drama-shot-placeholder ${mediaBusy(cast.imageStatus) ? "is-busy" : ""}`}>
                                {cast.imageStatus === "failed" ? (
                                    <span className="drama-cast-card-failed">
                                        <AlertCircle className="size-4" />
                                        参考图生成失败
                                    </span>
                                ) : mediaBusy(cast.imageStatus) ? (
                                    "参考图生成中…"
                                ) : (
                                    "尚未生成参考图：确认描述后点下方生成，或上传已有的形象图"
                                )}
                            </div>
                        ) : null}
                    </div>
                    <div className="drama-editor-actions">
                        <Button
                            type="primary"
                            className="drama-editor-wide"
                            icon={<RefreshCw className="size-4" />}
                            disabled={cast.locked || busy || !parentReady || !name.trim() || !appearance.trim()}
                            title={!parentReady ? "请先生成或上传角色本体图" : undefined}
                            loading={regenerate.isPending}
                            onClick={() => regenerate.mutate()}
                        >
                            {cast.imageResourceId ? (dirty ? "保存并重新生成" : "重新生成") : dirty ? "保存并生成参考图" : "生成参考图"}
                        </Button>
                        <Button icon={<Upload className="size-4" />} loading={upload.isPending} onClick={() => fileRef.current?.click()}>
                            上传形象图
                        </Button>
                        <Button icon={<FolderOpen className="size-4" />} onClick={() => setLibraryOpen(true)}>
                            从素材库选择
                        </Button>
                        <Button className="drama-editor-wide" icon={<Brush className="size-4" />} loading={canvasOpening} onClick={onOpenCanvas}>
                            在画布中精修
                        </Button>
                    </div>
                    {libraryOpen ? <CastLibraryPicker open={libraryOpen} cast={cast} onClose={() => setLibraryOpen(false)} onPick={adoptLibraryImage} /> : null}
                    <input
                        ref={fileRef}
                        type="file"
                        accept="image/png,image/jpeg,image/webp"
                        className="hidden"
                        aria-label={`上传${cast.name}的形象图`}
                        onChange={(event) => {
                            const file = event.target.files?.[0];
                            event.target.value = "";
                            if (!file) return;
                            if (!file.type.startsWith("image/")) {
                                message.warning("请选择 PNG、JPG 或 WebP 图片");
                                return;
                            }
                            if (file.size > 20 * 1024 * 1024) {
                                message.warning("图片不超过 20MB");
                                return;
                            }
                            upload.mutate(file);
                        }}
                    />
                    <p className="drama-editor-note">旧版本保留在版本记录中；锁定后参考图不会被重新生成。上传或从画布采用的形象图会自动锁定，生成剧情段视频时随请求发送。</p>
                    <DramaTakeList projectId={projectId} ownerId={cast.id} kind="cast" />
                </div>
                <div className="drama-cast-modal-form thin-scrollbar">
                    {isLook ? <p className="drama-editor-note">所属角色：{parent?.name || cast.name}。造型使用角色的多视图参考图方案，服装、年龄和风格可独立设置。</p> : null}
                    <div className="drama-cast-modal-row">
                        <Field label={isLook ? "造型名称" : "名称"}>
                            <Input value={name} maxLength={60} disabled={busy} onChange={(event) => setName(event.target.value)} aria-label={isLook ? "造型名称" : "名称"} />
                        </Field>
                        {isLook ? (
                            <Field label="创作分类">
                                <p className="drama-editor-note">{parent?.category ? `${parent.category}（随角色）` : "随角色分类"}</p>
                            </Field>
                        ) : (
                            <Field label="创作分类">
                                <CastCategoryInput values={categories} value={category} disabled={busy} onChange={setCategory} />
                            </Field>
                        )}
                    </div>
                    {isCharacter ? (
                        <Field label="别名与称呼" hint="剧本里这些称呼都会归到此角色">
                            <Select mode="tags" className="w-full" value={aliases} onChange={setAliases} tokenSeparators={[",", "，", "、"]} placeholder="输入后回车" open={false} suffixIcon={null} aria-label="别名与称呼" />
                        </Field>
                    ) : null}
                    <Field label={APPEARANCE_LABEL[cast.kind]} hint="用于参考图与剧情段视频提示词">
                        <Input.TextArea value={appearance} maxLength={1000} disabled={busy} autoSize={{ minRows: 3, maxRows: 8 }} onChange={(event) => setAppearance(event.target.value)} aria-label={APPEARANCE_LABEL[cast.kind]} />
                    </Field>
                    <CastImageFields projectId={projectId} castId={cast.id} appearance={appearance} value={imageFields} disabled={busy} onChange={(patch) => setImageFields((current) => ({ ...current, ...patch }))} />
                    {isLook ? (
                        <Field label="默认适用章节" hint="留空表示不限，按本季原著章节设置">
                            <div className="drama-look-form-range">
                                <InputNumber aria-label="造型起始章" min={0} precision={0} value={from} placeholder="起始章" disabled={busy} onChange={setFrom} />
                                <span>至</span>
                                <InputNumber aria-label="造型结束章" min={0} precision={0} value={to} placeholder="结束章" disabled={busy} onChange={setTo} />
                            </div>
                        </Field>
                    ) : null}
                    {isCharacter ? (
                        <Field label="声线" hint="写进视频提示词，由视频模型生成对白">
                            <Input value={voiceInstructions} placeholder="少年音，坚毅，语速偏快" onChange={(event) => setVoiceInstructions(event.target.value)} aria-label="声线" />
                        </Field>
                    ) : null}
                    {isCharacter ? (
                        <Field label="声音样本" hint="支持参考音频的视频模型会在该角色开口的剧情段带上这段声音">
                            <CastVoiceField projectId={projectId} cast={cast} restyle={restyle} voiceInstructions={voiceInstructions} onChanged={onChanged} />
                        </Field>
                    ) : null}
                    {isCharacter ? <CastLooks projectId={projectId} character={cast} looks={looks} restyle={restyle} onChanged={onChanged} /> : null}
                    <div className="drama-editor-impact">
                        <Checkbox checked={restyle} onChange={(event) => setRestyle(event.target.checked)}>
                            让引用它的剧情段视频重新生成
                        </Checkbox>
                        {impact ? (
                            <span>
                                {impact.episodes} 集 · {impact.segments} 段
                            </span>
                        ) : null}
                    </div>
                </div>
            </div>
            <footer className="drama-cast-modal-foot">
                {isLook ? (
                    <Button
                        danger
                        icon={<Trash2 className="size-4" />}
                        disabled={busy}
                        onClick={() =>
                            modal.confirm({
                                title: `删除造型「${cast.lookName}」？`,
                                content: "引用这套造型的镜头将回到角色基础造型。",
                                okText: "删除造型",
                                cancelText: "取消",
                                onOk: async () => {
                                    await deleteDramaCastLook(projectId, cast.id, restyle);
                                    onChanged();
                                    onClose();
                                },
                            })
                        }
                    >
                        删除造型
                    </Button>
                ) : (
                    <span />
                )}
                <div className="drama-cast-modal-foot-actions">
                    <Button onClick={onClose}>关闭</Button>
                    <Button type="primary" disabled={!dirty || busy || !name.trim() || !appearance.trim()} loading={save.isPending} onClick={() => save.mutate()}>
                        保存设定
                    </Button>
                </div>
            </footer>
            {previewing && cast.imageResourceId ? <CanvasImagePreview storageKey={`resource:${cast.imageResourceId}`} alt={`${cast.lookName || cast.name} · ${kindLabel}参考图`} onClose={() => setPreviewing(false)} /> : null}
        </div>
    );
}

const APPEARANCE_LABEL: Record<DramaCastKind, string> = { character: "外貌描述", prop: "外形描述", scene: "环境描述" };

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
    return (
        <div className="drama-field">
            <div className="drama-field-label">
                <span>{label}</span>
                {hint ? <small>{hint}</small> : null}
            </div>
            {children}
        </div>
    );
}

// ===== 制作设置 =====

const CAPABILITY_META: Record<DramaCapability, { label: string; hint: string }> = {
    text: { label: "默认文本", hint: "分集规划，及没有单独指定模型的文字步骤" },
    image: { label: "默认图片", hint: "没有单独指定模型的参考图" },
    video: { label: "剧情段视频", hint: "每段一个带对白与音效的视频，可按段换模型" },
};
const CONCURRENCY = [2, 4, 6, 8, 12, 16];
const DEFAULT_TEXT_THINKING: DramaTextThinking = {};
type SettingsDraft = DramaSettingsSnapshot & { revision: number };
type SettingsUpdate = Partial<DramaSettings> | ((settings: DramaSettings) => Partial<DramaSettings>);

const SETTINGS_SECTIONS = [
    { id: "workflow", label: "流程与配额", icon: <SlidersHorizontal className="size-4" /> },
    { id: "storyboard", label: "分镜与剧本", icon: <Clapperboard className="size-4" /> },
    { id: "models", label: "模型与步骤", icon: <Cpu className="size-4" /> },
    { id: "assets", label: "参考图方案", icon: <UsersRound className="size-4" /> },
] as const;
type SettingsSection = (typeof SETTINGS_SECTIONS)[number]["id"];

export const SettingsPanel = memo(function SettingsPanel({
    projectId,
    production,
    novel,
    episodeCount,
    awaitingMediaCount,
    cast,
    onChanged,
}: {
    projectId: string;
    production: DramaProductionView;
    novel: boolean;
    episodeCount: number;
    awaitingMediaCount: number;
    cast: DramaCast[];
    onChanged: () => void;
}) {
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const { settings: current, revision: currentRevision, budgetMicrocredits } = production;
    const [draft, setDraft] = useState<SettingsDraft | null>(null);
    const [activeSection, setActiveSection] = useState<SettingsSection>("workflow");
    const [schemesOpen, setSchemesOpen] = useState(false);
    const schemesTrigger = useRef<HTMLButtonElement>(null);
    const source = useMemo(() => ({ revision: currentRevision, settings: current, budgetMicrocredits }), [currentRevision, current, budgetMicrocredits]);
    const currentSettingsJson = useMemo(() => JSON.stringify(current), [current]);
    const { settings, budgetMicrocredits: budgetMicro, revision } = draft || source;
    const changeDraft = useCallback(
        (update: (base: SettingsDraft) => Partial<SettingsDraft>) => {
            setDraft((previous) => {
                const base = previous || source;
                const next = { ...base, ...update(base) };
                return next.budgetMicrocredits === source.budgetMicrocredits && (next.settings === source.settings || JSON.stringify(next.settings) === currentSettingsJson) ? null : next;
            });
        },
        [source, currentSettingsJson],
    );
    const setSettings = useCallback((update: SettingsUpdate) => changeDraft(({ settings }) => ({ settings: { ...settings, ...(typeof update === "function" ? update(settings) : update) } })), [changeDraft]);
    const setBudget = (credits: number) => changeDraft(() => ({ budgetMicrocredits: Math.max(0, Math.round(credits * 1_000_000)) }));
    const dirty = draft !== null;
    const stale = dirty && revision !== source.revision;
    const save = useMutation({
        mutationFn: () => updateDramaSettings(projectId, { settings, budgetMicrocredits: budgetMicro, expectedRevision: revision }),
        onSuccess: (result) => {
            queryClient.setQueryData(dramaKeys.summary(projectId), result);
            setDraft(null);
            message.success("设置已保存，新任务会使用新配置");
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });
    const [restyleSegments, setRestyleSegments] = useState(true);
    const regenerateAll = useMutation({
        mutationFn: (kind: DramaCastKind) => regenerateDramaCasts(projectId, kind, restyleSegments),
        onSuccess: (result, kind) => {
            message.success(`已按当前方案重做 ${result.queued} 个${CAST_KIND_LABEL[kind]}参考图${result.skipped ? `，${result.skipped} 个已锁定或正在生成` : ""}${result.affectedSegments ? `，${result.affectedSegments} 个剧情段需重新生成` : ""}`);
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "操作失败"),
    });
    const catalog = useDramaModelCatalog().data;
    const videoOptions = catalog?.options.video;
    const videoOptionFor = useCallback(
        (choice?: DramaModelChoice) => {
            const key = dramaChoiceKey(choice);
            return videoOptions?.find((option) => dramaChoiceKey(option.choice) === key);
        },
        [videoOptions],
    );
    const videoOption = useMemo(() => videoOptionFor(settings.models.video), [videoOptionFor, settings.models.video]);
    // 角色参考图用单独指定的模型，没有就用默认图片模型；参考图方案按它检查角色画幅。
    const characterImageKey = dramaChoiceKey(settings.models.characterImage) || dramaChoiceKey(settings.models.image);
    const imageOptions = catalog?.options.image;
    const imageOption = useMemo(() => imageOptions?.find((option) => dramaChoiceKey(option.choice) === characterImageKey), [imageOptions, characterImageKey]);
    const videoRatioProblem = dramaVideoRatioIssue(videoOption, current.aspectRatio);
    const videoResolutionProblem = dramaVideoResolutionIssue(videoOption, settings.videoResolution);
    const setModels = useCallback((patch: Partial<DramaSettings["models"]>) => setSettings((settings) => ({ models: { ...settings.models, ...patch } })), [setSettings]);
    const setModelChoice = (capability: DramaCapability, choice: DramaModelChoice) => {
        if (capability !== "video") {
            setModels({ [capability]: choice });
            return;
        }
        // 视频模型与分辨率一起更新：新模型支持就保留，不支持就清空，按新模型默认档出片。
        const next = videoOptionFor(choice);
        setSettings((settings) => ({ models: { ...settings.models, video: choice }, ...(next ? { videoResolution: dramaResolutionAfterModelChange(next, settings.videoResolution) } : {}) }));
    };
    const setStoryboard = useCallback((storyboard: DramaSettings["storyboard"]) => setSettings({ storyboard }), [setSettings]);
    const setEpisodeSeconds = useCallback((episodeSeconds: number) => setSettings({ episodeSeconds }), [setSettings]);
    const setSkill = useCallback((step: DramaSkillStep, value?: DramaSkillRef) => setSettings({ [`${step}Skill`]: value }), [setSettings]);
    const setDirectorPreset = useCallback((preset: DramaStepSkills) => setSettings({ bibleSkill: preset.bible, planSkill: preset.plan, scriptSkill: preset.script, promptSkill: preset.prompt }), [setSettings]);
    const setThinking = useCallback((step: keyof DramaTextThinking, level: ThinkingRequest) => setSettings((settings) => ({ textThinking: { ...settings.textThinking, [step]: level === "auto" ? undefined : level } })), [setSettings]);
    const setAssets = useCallback((assets: DramaAssetSettings) => setSettings({ assets }), [setSettings]);
    const setAssetResolution = useCallback((field: DramaAssetResolutionField, value?: string) => setSettings((settings) => ({ assets: { ...settings.assets, [field]: value } })), [setSettings]);
    const setWorldNotes = useCallback((worldNotes: string) => setSettings({ worldNotes }), [setSettings]);
    const { bibleSkill, planSkill, scriptSkill, promptSkill, assets, stylePrompt } = settings;
    const skills = useMemo(() => ({ bible: bibleSkill, plan: planSkill, script: scriptSkill, prompt: promptSkill }), [bibleSkill, planSkill, scriptSkill, promptSkill]);
    const { resolution, propResolution, sceneResolution } = assets || {};
    const hasAssets = Boolean(assets);
    const assetResolutions = useMemo(() => (hasAssets ? { resolution, propResolution, sceneResolution } : undefined), [hasAssets, resolution, propResolution, sceneResolution]);
    const continuity: DramaVideoContinuity = settings.videoContinuity || "tail_frame";
    const { counts, samples } = useMemo(() => {
        const counts: Record<DramaCastKind, number> = { character: 0, scene: 0, prop: 0 };
        const samples: Partial<Record<DramaCastKind, DramaCast>> = {};
        for (const item of cast) {
            counts[item.kind]++;
            if (!samples[item.kind] && item.appearance) samples[item.kind] = item;
        }
        return { counts, samples };
    }, [cast]);
    const previewSample = useMemo(
        () => ({
            style: stylePrompt,
            characterName: samples.character?.name,
            characterAppearance: samples.character?.appearance,
            sceneName: samples.scene?.name,
            sceneAppearance: samples.scene?.appearance,
            propName: samples.prop?.name,
            propAppearance: samples.prop?.appearance,
        }),
        [samples, stylePrompt],
    );
    const spent = production.spentMicrocredits;
    const held = production.heldMicrocredits || 0;
    const schemeSnapshot = useMemo(() => ({ settings, budgetMicrocredits: budgetMicro }), [settings, budgetMicro]);
    const applyScheme = (snapshot: DramaSettingsSnapshot) => {
        changeDraft(() => snapshot);
    };
    // 预算占用与后端判断同一口径：已扣费加冻结中的订单。
    const usage = budgetMicro > 0 ? Math.min(1, (spent + held) / budgetMicro) : 0;
    return (
        <div className="drama-view">
            <section className="drama-view-main">
                <div className="drama-view-head">
                    <h2 className="drama-view-title">制作设置</h2>
                    <span className="drama-view-sub" role="status">
                        {stale ? "作品设置已有更新。已保留你的输入，可对照后载入最新设置。" : dirty ? "有未保存的修改" : "修改只影响之后新开始的任务"}
                    </span>
                    <div className="ml-auto flex gap-2">
                        <Button disabled={!dirty} onClick={() => setDraft(null)}>
                            {stale ? "载入最新设置" : "还原"}
                        </Button>
                        <Button ref={schemesTrigger} icon={<BookCopy className="size-4" />} aria-haspopup="dialog" aria-expanded={schemesOpen} disabled={save.isPending} onClick={() => setSchemesOpen(true)}>
                            设置方案
                        </Button>
                        <Button type="primary" disabled={!dirty || stale} loading={save.isPending} onClick={() => save.mutate()}>
                            保存设置
                        </Button>
                    </div>
                </div>
                <DramaSettingsSchemes
                    open={schemesOpen}
                    onClose={() => setSchemesOpen(false)}
                    afterClose={() => schemesTrigger.current?.focus({ preventScroll: true })}
                    current={schemeSnapshot}
                    canEditGrouping={novel && !production.planDone}
                    onApply={applyScheme}
                />
                <div className="drama-view-scroll thin-scrollbar">
                    <div className="drama-cfg">
                        <aside className="drama-cfg-nav" aria-label="设置分组">
                            <div className="drama-cfg-tablist" role="tablist" aria-label="设置分组" aria-orientation="vertical">
                                {SETTINGS_SECTIONS.map((section) => (
                                    <button key={section.id} type="button" role="tab" aria-selected={activeSection === section.id} aria-controls={`drama-cfg-panel-${section.id}`} className="drama-cfg-anchor" onClick={() => setActiveSection(section.id)}>
                                        {section.icon}
                                        <span>{section.label}</span>
                                    </button>
                                ))}
                            </div>
                            <section className="drama-cfg-card drama-cfg-summary">
                                <SettingsTitle title="作品信息" detail="开工时确定" />
                                <dl className="drama-cfg-kv">
                                    <div>
                                        <dt>画幅</dt>
                                        <dd>{current.aspectRatio}</dd>
                                    </div>
                                    <div>
                                        <dt>视觉风格</dt>
                                        <dd title={current.styleName}>{current.styleName || "—"}</dd>
                                    </div>
                                    <div>
                                        <dt>对白语言</dt>
                                        <dd>{current.language}</dd>
                                    </div>
                                </dl>
                            </section>
                        </aside>
                        <div className="drama-cfg-main">
                            <div id="drama-cfg-panel-workflow" role="tabpanel" hidden={activeSection !== "workflow"} className="drama-cfg-panel">
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="制作流程" detail="分集、审阅与视频推进节奏" icon={<Film className="size-4" />} />
                                    <div className="drama-cfg-rows">
                                        <EpisodeModeRow production={production} settings={settings} novel={novel} episodeCount={episodeCount} onChange={setSettings} />
                                        <SettingsRow
                                            label="审阅方式"
                                            description={REVIEW_LABEL[settings.reviewMode].detail}
                                            className="drama-cfg-row"
                                            control={
                                                <SegmentedControl<DramaReviewMode>
                                                    size="sm"
                                                    ariaLabel="审阅方式"
                                                    value={settings.reviewMode}
                                                    options={(Object.keys(REVIEW_LABEL) as DramaReviewMode[]).map((mode) => ({ value: mode, label: REVIEW_LABEL[mode].title }))}
                                                    onChange={(reviewMode) => setSettings({ reviewMode })}
                                                />
                                            }
                                        />
                                        <SettingsRow
                                            label="生成节奏"
                                            description={[
                                                MEDIA_MODE_LABEL[settings.mediaMode].detail,
                                                settings.mediaMode === "manual" && awaitingMediaCount ? `当前有 ${awaitingMediaCount} 集等待生成视频` : "",
                                                settings.mediaMode !== current.mediaMode && settings.mediaMode === "manual" ? "改为手动后，未放行的集停在当前阶段，已提交的任务会做完" : "",
                                            ]
                                                .filter(Boolean)
                                                .join(" · ")}
                                            className="drama-cfg-row"
                                            control={
                                                <SegmentedControl<DramaMediaMode>
                                                    size="sm"
                                                    ariaLabel="生成节奏"
                                                    value={settings.mediaMode}
                                                    options={[
                                                        { value: "manual", label: "先出剧本手动生成" },
                                                        { value: "auto", label: "自动生成素材" },
                                                    ]}
                                                    onChange={(mediaMode) => setSettings({ mediaMode })}
                                                />
                                            }
                                        />
                                        <SettingsRow
                                            label="段落衔接"
                                            description={[
                                                VIDEO_CONTINUITY_LABEL[continuity].detail,
                                                continuity !== "parallel" && videoOption && !videoOption.tailFrameChain ? "当前视频模型无法尾帧续接，建议改用并行出片或换模型" : "",
                                                continuity !== (current.videoContinuity || "tail_frame") ? "切换后可在剧情段中重新撰写已写好的提示词" : "",
                                            ]
                                                .filter(Boolean)
                                                .join(" · ")}
                                            className="drama-cfg-row"
                                            control={
                                                <SegmentedControl<DramaVideoContinuity>
                                                    size="sm"
                                                    ariaLabel="段落衔接"
                                                    value={continuity}
                                                    options={(Object.keys(VIDEO_CONTINUITY_LABEL) as DramaVideoContinuity[]).map((mode) => ({ value: mode, label: VIDEO_CONTINUITY_LABEL[mode].title }))}
                                                    onChange={(videoContinuity) => setSettings({ videoContinuity })}
                                                />
                                            }
                                        />
                                    </div>
                                </section>
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="并发与配额" detail="控制并行队列深度、参考图密度与积分预算" icon={<SlidersHorizontal className="size-4" />} />
                                    <div className="drama-cfg-rows">
                                        <SettingsRow
                                            label="同时生成数"
                                            description="文字、参考图、段视频分别计算，受账号并发上限约束"
                                            className="drama-cfg-row"
                                            control={
                                                <div className="drama-tabs drama-cfg-seg" role="radiogroup" aria-label="同时生成数">
                                                    {[...new Set([...CONCURRENCY, settings.concurrency])]
                                                        .sort((left, right) => left - right)
                                                        .map((value) => (
                                                            <button key={value} type="button" role="radio" className="drama-tab" aria-checked={settings.concurrency === value} onClick={() => setSettings({ concurrency: value })}>
                                                                {value}
                                                            </button>
                                                        ))}
                                                </div>
                                            }
                                        />
                                        <SettingsRow
                                            label="每段最多参考图"
                                            description="自动取参考图时的上限，人物优先；0 为按视频模型上限，超出部分按文字描述生成"
                                            className="drama-cfg-row"
                                            control={
                                                <InputNumber
                                                    className="drama-cfg-compact-num"
                                                    min={0}
                                                    max={20}
                                                    precision={0}
                                                    value={settings.referenceLimit || 0}
                                                    onChange={(value) => setSettings({ referenceLimit: value || 0 })}
                                                    suffix="张"
                                                    aria-label="每段最多参考图"
                                                />
                                            }
                                        />
                                        <SettingsRow
                                            label="预算上限"
                                            description="0 表示不限，含精修画布花费；达到上限后自动暂停，画布上也不能再生成"
                                            className="drama-cfg-row"
                                            control={<InputNumber className="drama-cfg-compact-num" min={0} value={budgetMicro / 1_000_000} onChange={(value) => setBudget(value || 0)} suffix="积分" aria-label="预算上限" />}
                                        />
                                    </div>
                                    <div className="drama-budget-meter">
                                        <div className="drama-budget-track">
                                            <span className={usage >= 0.9 ? "is-warn" : ""} style={progressFillStyle(budgetMicro ? Math.max(usage * 100, spent + held ? 2 : 0) : 0)} />
                                        </div>
                                        <span>
                                            已花费 <b>{formatCredits(spent)}</b>
                                            {held > 0 ? ` · 冻结中 ${formatCredits(held)}` : ""}
                                            {budgetMicro ? ` / ${formatCredits(budgetMicro)}` : " · 不限预算"}
                                        </span>
                                    </div>
                                    {production.canvasSpentMicrocredits > 0 ? (
                                        <p className="drama-cfg-note">
                                            其中流水线 {formatCredits(Math.max(0, spent - production.canvasSpentMicrocredits))}，精修画布 {formatCredits(production.canvasSpentMicrocredits)}。
                                        </p>
                                    ) : null}
                                </section>
                            </div>

                            <div id="drama-cfg-panel-storyboard" role="tabpanel" hidden={activeSection !== "storyboard"} className="drama-cfg-panel">
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="分镜规则" detail="对之后改编的集生效；已改编的集可在剧本页“重新改编”" icon={<Clapperboard className="size-4" />} />
                                    <StoryboardRules
                                        value={settings.storyboard}
                                        onChange={setStoryboard}
                                        episodeSeconds={settings.episodeSeconds}
                                        onEpisodeSecondsChange={setEpisodeSeconds}
                                        maxVideoSeconds={videoOption?.maxVideoSeconds}
                                        videoDuration={videoOption?.videoDuration}
                                        videoModelLabel={settings.models.video?.label}
                                        bare
                                    />
                                </section>
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="对白、声音与世界观" detail="约束改编台词口径、视频音频生成方式以及全剧时代背景" />
                                    <div className="drama-cfg-pair">
                                        <NovelDialogueField value={settings.novelDialogueMode} onChange={(novelDialogueMode) => setSettings({ novelDialogueMode })} />
                                        <DramaSoundField value={settings.soundMode || "as_written"} supported={videoOption?.generateAudio} onChange={(soundMode) => setSettings({ soundMode })} />
                                    </div>
                                    <WorldNotesField value={settings.worldNotes || ""} extracted={production.extractedWorld} onChange={setWorldNotes} />
                                </section>
                            </div>

                            <div id="drama-cfg-panel-models" role="tabpanel" hidden={activeSection !== "models"} className="drama-cfg-panel">
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="制作模型" detail="只列出平台可无人值守执行的模型" icon={<Cpu className="size-4" />} />
                                    <div className="drama-cfg-models">
                                        {(Object.keys(CAPABILITY_META) as DramaCapability[]).map((capability) => (
                                            <div key={capability} className="drama-cfg-model">
                                                <div className="drama-cfg-model-label">
                                                    <strong>{CAPABILITY_META[capability].label}</strong>
                                                    <small>{CAPABILITY_META[capability].hint}</small>
                                                </div>
                                                <DramaModelPicker
                                                    capability={capability}
                                                    value={settings.models[capability]}
                                                    aspectRatio={current.aspectRatio}
                                                    placeholder={`选择${CAPABILITY_META[capability].label}模型`}
                                                    onChange={(choice) => setModelChoice(capability, choice)}
                                                />
                                            </div>
                                        ))}
                                        <div className="drama-cfg-model">
                                            <div className="drama-cfg-model-label">
                                                <strong>视频分辨率</strong>
                                                <small>对之后提交的剧情段视频生效</small>
                                            </div>
                                            <VideoResolutionField option={videoOption} value={settings.videoResolution} onChange={(videoResolution) => setSettings({ videoResolution })} />
                                        </div>
                                    </div>
                                    {videoRatioProblem ? <p className="drama-cfg-note">当前视频模型{videoRatioProblem}，剧情段视频无法提交，请换模型。</p> : null}
                                    {videoResolutionProblem ? (
                                        <p className="drama-cfg-note">
                                            当前视频模型{videoResolutionProblem}，实际按模型默认{videoOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(videoOption.defaultVideoResolution)}` : ""}出片。
                                        </p>
                                    ) : null}
                                    {videoOption?.generateAudio === false ? <p className="drama-cfg-note">当前视频模型不同步生成声音，剧情段视频没有对白与音效。</p> : null}
                                </section>
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="文字步骤" detail="每一步可以单独设置思考意图、文本模型和写作技能；思考等级按实际使用模型的能力归一化，对之后执行的步骤生效" icon={<ScrollText className="size-4" />} />
                                    <DramaTextSteps
                                        models={settings.models}
                                        onModelsChange={setModels}
                                        skills={skills}
                                        onSkillChange={setSkill}
                                        onDirectorPreset={setDirectorPreset}
                                        textThinking={settings.textThinking || DEFAULT_TEXT_THINKING}
                                        onThinkingChange={setThinking}
                                    />
                                </section>
                            </div>

                            <div id="drama-cfg-panel-assets" role="tabpanel" hidden={activeSection !== "assets"} className="drama-cfg-panel">
                                <section className="drama-cfg-card">
                                    <SettingsTitle title="参考图" detail="参考图随剧情段视频请求一起发送，是人物与道具保持一致的锚点；角色、道具、场景可以用不同的图片模型与分辨率，修改只影响之后生成的参考图" icon={<UsersRound className="size-4" />} />
                                    <DramaAssetImageModels models={settings.models} onModelsChange={setModels} resolutions={assetResolutions} onResolutionChange={setAssetResolution} />
                                    <AssetSchemePicker value={assets} onChange={setAssets} sample={previewSample} imageModel={imageOption} />
                                    <div className="drama-settings-regen">
                                        <div>
                                            <strong>按当前方案重做已有参考图</strong>
                                            <span>
                                                {CAST_KINDS.map((kind) => `${counts[kind]} 个${CAST_KIND_LABEL[kind]}`).join(" · ")}；锁定的设定不会变。{dirty ? "请先保存设置。" : ""}
                                            </span>
                                        </div>
                                        <Checkbox checked={restyleSegments} onChange={(event) => setRestyleSegments(event.target.checked)}>
                                            同时让引用它们的剧情段视频重新生成
                                        </Checkbox>
                                        {CAST_KINDS.map((kind) => (
                                            <Button
                                                key={kind}
                                                disabled={dirty || !counts[kind]}
                                                loading={regenerateAll.isPending && regenerateAll.variables === kind}
                                                onClick={() =>
                                                    modal.confirm({
                                                        title: `按当前方案重做 ${counts[kind]} 个${CAST_KIND_LABEL[kind]}参考图？`,
                                                        content: `每张参考图都会重新生成并计费${restyleSegments ? "，引用它们且已生成的剧情段视频需要重新生成" : ""}。旧版本保留在版本记录中。`,
                                                        okText: "开始重做",
                                                        cancelText: "取消",
                                                        centered: true,
                                                        onOk: () => regenerateAll.mutateAsync(kind),
                                                    })
                                                }
                                            >
                                                重做{CAST_KIND_LABEL[kind]}
                                            </Button>
                                        ))}
                                    </div>
                                </section>
                            </div>
                        </div>
                    </div>
                </div>
            </section>
        </div>
    );
});

/**
 * 分集方式：只影响还没分集的章节。分集完成后已有的集可能写好了剧本，不再重新分组，
 * 之后用“逐集追加”继续；剧本与分镜作品总是每章一集。
 */
function EpisodeModeRow({
    production,
    settings,
    novel,
    episodeCount,
    onChange,
}: {
    production: Pick<DramaProductionView, "planDone" | "planCursor" | "chapterCount">;
    settings: DramaSettings;
    novel: boolean;
    episodeCount: number;
    onChange: (patch: Pick<DramaSettings, "episodeMode" | "chaptersPerEpisode">) => void;
}) {
    const editable = novel && !production.planDone;
    const mode = settings.episodeMode || (production.planDone ? undefined : "auto");
    const perEpisode = settings.chaptersPerEpisode || 1;
    const current = !novel ? "每章一集（剧本与分镜按标题分集）" : settings.episodeMode === "chapter" ? (perEpisode > 1 ? `按章分集 · 每 ${perEpisode} 章一集` : "按章分集 · 每章一集") : settings.episodeMode === "auto" ? "模型自动分集" : "已分集";
    const description = editable
        ? [mode === "chapter" ? "按章节顺序固定分集，只影响未分集章节" : "由模型按剧情把章节规划成集，可合并或拆分章节", production.planCursor > 0 ? `前 ${production.planCursor} 章已分成 ${episodeCount} 集保持不变` : ""].filter(Boolean).join(" · ")
        : `${current} · 共 ${production.chapterCount} 章 ${episodeCount} 集（分集已完成，之后可在制作台逐集追加）`;
    return (
        <SettingsRow
            label="分集方式"
            description={description}
            className="drama-cfg-row"
            control={
                editable ? (
                    <div className="drama-cfg-epmode-control">
                        <SegmentedControl<DramaEpisodeMode>
                            size="sm"
                            ariaLabel="分集方式"
                            value={mode || "auto"}
                            options={[
                                { value: "chapter", label: "按章分集" },
                                { value: "auto", label: "自动分集" },
                            ]}
                            onChange={(value) => onChange({ episodeMode: value, chaptersPerEpisode: value === "chapter" ? perEpisode : undefined })}
                        />
                        {mode === "chapter" ? (
                            <EpisodeGroupField value={perEpisode} onChange={(value) => onChange({ episodeMode: "chapter", chaptersPerEpisode: value })} chapterCount={Math.max(0, production.chapterCount - production.planCursor)} />
                        ) : null}
                    </div>
                ) : (
                    <span className="drama-cfg-locked">
                        <Lock className="size-3.5" aria-hidden />
                        已分集
                    </span>
                )
            }
        />
    );
}

function SettingsTitle({ title, detail, icon }: { title: string; detail?: string; icon?: ReactNode }) {
    return (
        <div className="drama-settings-title">
            <h3>
                {icon}
                {title}
            </h3>
            {detail ? <span>{detail}</span> : null}
        </div>
    );
}
