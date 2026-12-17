import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { App, Button, Dropdown, Input, InputNumber, Select } from "antd";
import { AlertCircle, Check, ChevronDown, ChevronLeft, ChevronRight, ChevronsUpDown, Expand, Film, Library, ListFilter, Loader2, Pencil, Play, Plus, RotateCcw, Trash2 } from "lucide-react";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AppModal } from "@/components/ui/product/app-modal";
import { dramaKeys } from "@/lib/canvas/canvas-short-drama-contract";
import { dramaTextModelFor } from "@/lib/drama/model-choice";
import { TRANSITION_LABEL } from "@/lib/drama/storyboard";
import {
    listDramaTakes,
    restoreDramaSegmentTake,
    type DramaCast,
    type DramaEpisodeDetail,
    type DramaModelChoice,
    type DramaSegment,
    type DramaSegmentReferencePatch,
    type DramaSettings,
    type DramaShot,
    type DramaShotPatch,
    type DramaTransition,
} from "@/services/api/drama";
import { aspectRatioValue, mediaBusy } from "../drama-shared";
import { PipelineReferenceModal, ReferencePool } from "./pipeline-references";
import { SegmentPrompt, SegmentToolbar } from "./segment-dialog";
import { useStudioSegmentFocus } from "./segment-focus";
import { promptReady, secondsLabel, segmentState, SegmentVideo } from "./segment-parts";
import { StoryboardThumbnail } from "./storyboard-thumbnail";
import { useDramaInvalidate } from "./use-studio";
import "./pipeline-board.css";

const SHOT_SIZES = ["特写", "近景", "中景", "全景", "远景"];
const CAMERAS = ["固定", "推", "拉", "摇", "横移", "跟", "环绕", "升降", "手持"];

type Actions = {
    onSave: (segment: DramaSegment, prompt: string) => Promise<unknown>;
    onReferences: (segment: DramaSegment, patch: DramaSegmentReferencePatch) => Promise<unknown>;
    onPatch: (shot: DramaShot, patch: DramaShotPatch) => Promise<unknown>;
    onInsert: (shot: DramaShot, position: "after" | "segment_after") => void;
    onDelete: (shot: DramaShot) => void;
    onOpen: (index: number, shotId?: string, target?: "prompt") => void;
    onGenerate: (indexes: number[], model?: DramaModelChoice) => void;
    onWrite: (indexes: number[]) => void;
    onRecover: (index: number) => void;
};
const states = { all: "全部状态", ready: "已出片", running: "制作中", retry: "自动重试", failed: "待处理", pending: "待生成" } as const;
function filterState(segment: DramaSegment): keyof typeof states {
    if (mediaBusy(segment.videoStatus)) return segment.videoJob?.autoRetry ? "retry" : "running";
    if (segment.videoStatus === "failed" || segment.promptStatus === "failed") return "failed";
    if (segment.videoStatus === "ready") return "ready";
    return "pending";
}
function shotNumber(shot: DramaShot) {
    return shot.sourceNumber || String(shot.position + 1).padStart(2, "0");
}
function previewBoxStyle(aspectRatio: string) {
    const [w, h] = aspectRatio.split(":").map(Number);
    const portrait = w > 0 && h > 0 && h > w;
    const square = w > 0 && h > 0 && w === h;
    return {
        aspectRatio: aspectRatioValue(aspectRatio),
        width: portrait ? "50px" : square ? "64px" : "96px",
    };
}

function TakePreview({ segment, episodeId, projectId, aspectRatio }: { segment: DramaSegment; episodeId: string; projectId: string; aspectRatio: string }) {
    const [takeId, select] = useState("");
    const [open, setOpen] = useState(false);
    const { message } = App.useApp();
    const invalidate = useDramaInvalidate(projectId);
    const history = useQuery({ queryKey: dramaKeys.takes(projectId, "video", segment.id), queryFn: ({ signal }) => listDramaTakes(projectId, segment.id, "video", signal), enabled: Boolean(segment.videoResourceId), staleTime: 10_000 });
    const all = history.data?.takes || [];
    const current = all.find((take) => take.current) ?? all[0];
    const selected = all.find((take) => take.id === takeId) ?? current;
    const resource = current?.resourceId || segment.videoResourceId;
    const busy = mediaBusy(segment.videoStatus);
    const failed = segment.videoStatus === "failed";
    const restore = useMutation({
        mutationFn: () => restoreDramaSegmentTake(projectId, episodeId, segment.index, { takeId: selected!.id, expectedRevision: segment.revision }),
        onSuccess: async (result) => {
            await invalidate(episodeId);
            if (result.videoError) message.warning(result.videoError);
        },
        onError: (err) => message.error(err.message),
    });
    const boxStyle = previewBoxStyle(aspectRatio);
    return (
        <div className="drama-sheet-media">
            {resource ? (
                <button
                    type="button"
                    className="drama-sheet-take-card"
                    style={boxStyle}
                    aria-label={current ? `试看版本 ${current.version}` : "试看当前版本"}
                    onClick={() => {
                        select(current?.id ?? "");
                        setOpen(true);
                    }}
                >
                    <StoryboardThumbnail resourceId={resource} visible alt="" />
                    <span className="drama-sheet-take-play" aria-hidden>
                        <Play size={12} fill="currentColor" />
                    </span>
                    {all.length > 1 && current && <small>V{current.version}</small>}
                </button>
            ) : (
                <div className={`drama-sheet-take-empty ${busy ? "is-busy" : failed ? "is-failed" : ""}`} style={boxStyle} aria-hidden>
                    {busy ? <Loader2 size={15} className="animate-spin" /> : failed ? <AlertCircle size={15} /> : <Film size={15} />}
                </div>
            )}
            <AppModal open={open && Boolean(segment.videoResourceId)} onCancel={() => setOpen(false)} centered width={640} footer={null} title={`第 ${segment.index + 1} 段视频预览`} rootClassName="drama-root drama-preview-modal">
                <div className="drama-sheet-player">
                    <SegmentVideo segment={segment} aspectRatio={aspectRatio} previewResourceId={selected?.resourceId || segment.videoResourceId} />
                    {all.length > 1 && (
                        <div className="drama-sheet-take-options">
                            {all.map((take) => (
                                <button type="button" key={take.id} aria-pressed={selected?.id === take.id} onClick={() => select(take.id)}>
                                    V{take.version}
                                    {take.current && <Check size={12} />}
                                </button>
                            ))}
                        </div>
                    )}
                    {selected && !selected.current && (
                        <div className="flex justify-end">
                            <Button size="small" type="primary" loading={restore.isPending} onClick={() => restore.mutate()}>
                                采用 V{selected.version}
                            </Button>
                        </div>
                    )}
                </div>
            </AppModal>
            {history.isError && (
                <small className="drama-sheet-error" role="alert">
                    版本读取失败
                </small>
            )}
        </div>
    );
}

function ShotFields({ shot, onSave, busy, onDone }: { shot: DramaShot; onSave: Actions["onPatch"]; busy: boolean; onDone: () => void }) {
    const [draft, edit] = useState({
        action: shot.action,
        speaker: shot.speaker,
        dialogue: shot.dialogue,
        imagePrompt: shot.imagePrompt,
        durationSeconds: Math.max(1, Math.round((shot.durationMs / 1000) * 10) / 10),
        shotSize: shot.shotSize || "",
        camera: shot.camera || "",
        transition: (shot.transition || "cut") as DramaTransition,
    });
    const [error, setError] = useState("");
    return (
        <form
            className="drama-sheet-shot-form"
            onSubmit={async (event) => {
                event.preventDefault();
                const patch: DramaShotPatch = {};
                if (draft.action !== shot.action) patch.action = draft.action;
                if (draft.speaker !== shot.speaker) patch.speaker = draft.speaker;
                if (draft.dialogue !== shot.dialogue) patch.dialogue = draft.dialogue;
                if (draft.imagePrompt !== shot.imagePrompt) patch.imagePrompt = draft.imagePrompt;
                if (Math.abs(draft.durationSeconds * 1000 - shot.durationMs) >= 50) patch.durationSeconds = draft.durationSeconds;
                if (draft.shotSize !== (shot.shotSize || "")) patch.shotSize = draft.shotSize;
                if (draft.camera !== (shot.camera || "")) patch.camera = draft.camera;
                if (shot.position > 0 && draft.transition !== (shot.transition || "cut")) patch.transition = draft.transition;
                try {
                    if (Object.keys(patch).length) await onSave(shot, patch);
                    onDone();
                } catch (e) {
                    setError(e instanceof Error ? e.message : "分镜保存失败");
                }
            }}
        >
            <div className="drama-sheet-shot-grid">
                <label>
                    <span>说话人</span>
                    <Input value={draft.speaker} placeholder="旁白或角色名" onChange={(e) => edit({ ...draft, speaker: e.target.value })} />
                </label>
                <label>
                    <span>时长</span>
                    <InputNumber
                        className="!w-full"
                        min={1}
                        max={60}
                        step={0.5}
                        precision={1}
                        suffix="秒"
                        value={draft.durationSeconds}
                        onChange={(value) => {
                            if (typeof value === "number" && Number.isFinite(value)) edit({ ...draft, durationSeconds: value });
                        }}
                    />
                </label>
            </div>
            <div className="drama-sheet-shot-grid is-three">
                <label>
                    <span>景别</span>
                    <Select allowClear value={draft.shotSize || undefined} placeholder="自动" options={SHOT_SIZES.map((v) => ({ value: v, label: v }))} onChange={(v) => edit({ ...draft, shotSize: v || "" })} />
                </label>
                <label>
                    <span>运镜</span>
                    <Select allowClear value={draft.camera || undefined} placeholder="自动" options={CAMERAS.map((v) => ({ value: v, label: v }))} onChange={(v) => edit({ ...draft, camera: v || "" })} />
                </label>
                <label>
                    <span>转场</span>
                    <Select
                        value={draft.transition}
                        disabled={shot.position === 0}
                        options={(Object.keys(TRANSITION_LABEL) as DramaTransition[]).map((v) => ({ value: v, label: TRANSITION_LABEL[v] }))}
                        onChange={(v) => edit({ ...draft, transition: v })}
                    />
                </label>
            </div>
            <label>
                <span>对白 / 旁白</span>
                <Input.TextArea autoSize={{ minRows: 2, maxRows: 5 }} placeholder="无对白可留空" value={draft.dialogue} onChange={(e) => edit({ ...draft, dialogue: e.target.value })} />
            </label>
            <label>
                <span>动作描述</span>
                <Input.TextArea autoSize={{ minRows: 2, maxRows: 6 }} value={draft.action} onChange={(e) => edit({ ...draft, action: e.target.value })} />
            </label>
            <label>
                <span>起幅画面</span>
                <Input.TextArea autoSize={{ minRows: 2, maxRows: 4 }} placeholder="可选：描述该镜头起幅画面" value={draft.imagePrompt} onChange={(e) => edit({ ...draft, imagePrompt: e.target.value })} />
            </label>
            {shot.sourceQuote && (
                <div className="drama-sheet-shot-quote">
                    <span>原文参考</span>
                    <p>「{shot.sourceQuote}」</p>
                </div>
            )}
            {error && (
                <small className="drama-sheet-error" role="alert">
                    {error}
                </small>
            )}
            <div className="drama-sheet-shot-footer">
                <Button onClick={onDone}>取消</Button>
                <Button htmlType="submit" type="primary" loading={busy}>
                    保存
                </Button>
            </div>
        </form>
    );
}

function PipelineRow({
    segment,
    group,
    projectId,
    episodeId,
    settings,
    active,
    busy,
    pending,
    blocked,
    actions,
    castById,
    onSelect,
    onDraft,
    onOpenRefs,
    onEditShot,
}: {
    segment: DramaSegment;
    group: DramaShot[];
    projectId: string;
    episodeId: string;
    settings: DramaSettings;
    active: boolean;
    busy: boolean;
    pending: boolean;
    blocked?: string;
    actions: Actions;
    castById: Map<string, DramaCast>;
    onSelect: () => void;
    onDraft: (text: string) => void;
    onOpenRefs: () => void;
    onEditShot: (shot: DramaShot) => void;
}) {
    const [shotId, setShotId] = useState("");
    const shot = group.find((item) => item.id === shotId) ?? group[0];
    if (!shot) return null;
    const state = segmentState(segment);
    const job = segment.videoJob;
    const camera = [shot.shotSize, shot.camera].filter(Boolean).join(" · ");
    const showAction = !!shot.action && shot.action.trim() !== segment.videoPrompt.trim();
    return (
        <article className="drama-sheet-row" data-active={active} data-index={segment.index} onFocus={onSelect} onClick={onSelect} aria-label={`镜 ${shotNumber(shot)}`}>
            <div className="drama-sheet-id">
                {group.length > 1 ? (
                    <Dropdown trigger={["click"]} menu={{ selectedKeys: [shot.id], items: group.map((item) => ({ key: item.id, label: `镜 ${shotNumber(item)} · ${secondsLabel(item.durationMs)}` })), onClick: ({ key }) => setShotId(key) }}>
                        <button type="button" className="drama-sheet-shot-switch" title={`切换本段 ${group.length} 个镜头`}>
                            <span>{shotNumber(shot)}</span>
                            <ChevronsUpDown size={12} />
                        </button>
                    </Dropdown>
                ) : (
                    <strong>{shotNumber(shot)}</strong>
                )}
                <small>
                    {secondsLabel(shot.durationMs)}
                    {group.length > 1 ? ` · ${group.length} 镜` : ""}
                </small>
            </div>
            <div className="drama-sheet-version">
                <TakePreview segment={segment} episodeId={episodeId} projectId={projectId} aspectRatio={settings.aspectRatio} />
                <span className="drama-sheet-state" data-tone={state.tone} title={state.detail || segment.videoError || state.label}>
                    <i aria-hidden />
                    {state.label === "待生成视频" ? "待出片" : state.label === "视频已生成" ? "已出片" : state.label}
                </span>
                {!!job?.autoRetry && mediaBusy(segment.videoStatus) && <progress aria-label="自动重试进度" value={job.autoRetry} max={job.retryLimit} />}
            </div>
            <ReferencePool segment={segment} onOpenModal={onOpenRefs} />
            <SegmentPrompt
                inline
                segment={segment}
                projectId={projectId}
                episodeId={episodeId}
                promptModel={dramaTextModelFor(settings.models, "promptText")}
                castById={castById}
                disabled={busy || pending}
                writing={false}
                onSave={(text) => actions.onSave(segment, text)}
                onWrite={() => actions.onWrite([segment.index])}
                onDraftChange={onDraft}
                onOpenModal={() => actions.onOpen(segment.index, undefined, "prompt")}
                onRegenerate={blocked ? undefined : () => actions.onGenerate([segment.index])}
                // 长提示词很多时只让当前聚焦行创建 contentEditable 和引用胶囊，其他行使用轻量 textarea。
                highlightLabels={active}
            />
            <div className="drama-sheet-script">
                <button type="button" className="drama-sheet-dialogue" aria-label={`编辑镜 ${shotNumber(shot)} 的动作与对白`} onClick={() => onEditShot(shot)}>
                    <span>
                        <b>{shot.dialogue ? shot.speaker || "对白" : showAction ? "动作" : "无对白"}</b>
                        <Pencil size={11} />
                    </span>
                    {(shot.dialogue || showAction) && <span className="drama-sheet-dialogue-text">{shot.dialogue || shot.action}</span>}
                </button>
                {camera && <small>{camera}</small>}
            </div>
            <div className="drama-sheet-actions">
                {segment.videoReprocessable ? (
                    <button className="drama-sheet-command" type="button" disabled={busy} onClick={() => actions.onRecover(segment.index)} title="重新处理已有视频">
                        <RotateCcw size={13} />
                        修复
                    </button>
                ) : (
                    <SegmentToolbar
                        compact
                        segment={segment}
                        aspectRatio={settings.aspectRatio}
                        busy={busy}
                        writing={false}
                        videoBlockedReason={blocked}
                        defaultVideoModel={settings.models.video}
                        videoResolution={settings.videoResolution}
                        onGenerate={(model) => actions.onGenerate([segment.index], model)}
                        onWritePrompt={() => actions.onWrite([segment.index])}
                        onViewEpisode={() => actions.onOpen(segment.index)}
                    />
                )}
                <div className="drama-sheet-action-icons">
                    <Tooltip title="打开剧情段详情弹窗">
                        <button type="button" className="drama-sheet-icon" aria-label="打开剧情段详情" onClick={() => actions.onOpen(segment.index)}>
                            <Expand size={13} />
                        </button>
                    </Tooltip>
                    <Tooltip title={`在镜 ${shotNumber(shot)} 后插入分镜`}>
                        <button type="button" className="drama-sheet-icon" disabled={busy} aria-label="插入分镜" onClick={() => actions.onInsert(shot, group.length === 1 ? "segment_after" : "after")}>
                            <Plus size={14} />
                        </button>
                    </Tooltip>
                    <Tooltip title={`删除镜 ${shotNumber(shot)}`}>
                        <button type="button" className="drama-sheet-icon is-delete" disabled={busy} aria-label="删除分镜" onClick={() => actions.onDelete(shot)}>
                            <Trash2 size={13} />
                        </button>
                    </Tooltip>
                </div>
            </div>
        </article>
    );
}

const PAGE_SIZE = 24;
export function PipelineBoard({
    detail,
    castById,
    settings,
    busy,
    blocked,
    actions,
    onSettings,
    viewControl,
    onBatch,
}: {
    detail: DramaEpisodeDetail;
    castById: Map<string, DramaCast>;
    settings: DramaSettings;
    busy: boolean;
    blocked?: string;
    actions: Actions;
    onSettings: () => void;
    viewControl: ReactNode;
    onBatch?: () => void;
}) {
    const { focused, setFocused } = useStudioSegmentFocus();
    const { episode, segments, shots } = detail;
    const [filter, setFilter] = useState<keyof typeof states>("all");
    const [refSegmentIndex, setRefSegmentIndex] = useState<number | null>(null);
    const [editingShotId, setEditingShotId] = useState<string | null>(null);
    const [pending, setPending] = useState(false);
    const editLock = useRef(false);
    const drafts = useRef(new Map<string, { revision: number; text: string }>());
    const shotsBySegment = useMemo(() => {
        const map = new Map<number, DramaShot[]>();
        for (const shot of shots) {
            const list = map.get(shot.segmentIndex);
            if (list) list.push(shot);
            else map.set(shot.segmentIndex, [shot]);
        }
        return map;
    }, [shots]);
    const filtered = segments.filter((s) => filter === "all" || filterState(s) === filter);
    const target = filtered.find((s) => s.index === focused) || filtered[0];
    const page = Math.max(0, Math.floor(filtered.indexOf(target) / PAGE_SIZE));
    const visible = filtered.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE);
    const heading = useRef<HTMLDivElement>(null);
    const lastPage = useRef(page);
    useEffect(() => {
        if (lastPage.current !== page) heading.current?.scrollIntoView({ block: "start" });
        lastPage.current = page;
    }, [page]);
    const editReference = async (segment: DramaSegment, patch: DramaSegmentReferencePatch) => {
        if (editLock.current) return;
        editLock.current = true;
        setPending(true);
        try {
            const draft = drafts.current.get(segment.id);
            await actions.onReferences(segment, { ...patch, expectedRevision: segment.revision, referencePrompt: draft?.revision === segment.revision ? draft.text : undefined });
            drafts.current.delete(segment.id);
        } catch {
            /* Mutation reports the error and the editor keeps its draft. */
        } finally {
            editLock.current = false;
            setPending(false);
        }
    };
    const available = segments.filter((s) => promptReady(s) && !s.videoResourceId && !mediaBusy(s.videoStatus) && !["failed", "skipped"].includes(s.videoStatus));
    const failed = segments.filter((s) => s.videoStatus === "failed" && !s.videoReprocessable && promptReady(s));
    const refSegment = refSegmentIndex !== null ? segments.find((s) => s.index === refSegmentIndex) : undefined;
    const refGroup = refSegment ? shotsBySegment.get(refSegment.index) : undefined;
    const refShotLabel = refGroup?.length === 1 ? `镜 ${shotNumber(refGroup[0])}` : refSegment ? `第 ${refSegment.index + 1} 段` : "";
    const editingShot = editingShotId ? shots.find((s) => s.id === editingShotId) : undefined;
    return (
        <div className="drama-sheet" ref={heading}>
            <div className="drama-sheet-tools">
                {viewControl}
                <span className="drama-sheet-divider" />
                <Dropdown
                    trigger={["click"]}
                    menu={{
                        selectedKeys: [filter],
                        items: (Object.keys(states) as (keyof typeof states)[]).map((key) => ({ key, label: `${states[key]} · ${key === "all" ? segments.length : segments.filter((s) => filterState(s) === key).length}` })),
                        onClick: ({ key }) => setFilter(key as keyof typeof states),
                    }}
                >
                    <button type="button" className="drama-sheet-tool" aria-label="筛选镜头状态">
                        <ListFilter size={14} />
                        {states[filter]}
                        <ChevronDown size={11} />
                    </button>
                </Dropdown>
                <button type="button" className="drama-sheet-tool" title="直通保真导入与批产设置" onClick={onSettings}>
                    {episode.passthrough && <Check size={13} />} {episode.passthrough ? "保真导入" : "导入策略"}
                </button>
                <span className="drama-sheet-tools-space" />
                {!!failed.length && (
                    <button type="button" className="drama-sheet-tool is-alert" disabled={busy || !!blocked} onClick={() => actions.onGenerate(failed.map((s) => s.index))}>
                        <RotateCcw size={13} />
                        重试失败项 {failed.length}
                    </button>
                )}
                <button type="button" className="drama-sheet-tool" disabled={!target} aria-label="管理参考资产" onClick={() => target && setRefSegmentIndex(target.index)}>
                    <Library size={14} />
                    <span>资产库</span>
                </button>
                <Button size="small" type="primary" icon={<Play size={13} />} disabled={busy || !!blocked || (!onBatch && !available.length)} title={blocked} onClick={onBatch || (() => actions.onGenerate(available.map((s) => s.index)))}>
                    一键批产{available.length ? ` · ${available.length}` : ""}
                </Button>
            </div>
            <div className="drama-sheet-list">
                <div className="drama-sheet-head">
                    <span>镜号 / 时长</span>
                    <span>视频预览</span>
                    <span>参考资产</span>
                    <span>视频提示词</span>
                    <span>动作与对白</span>
                    <span>操作</span>
                </div>
                {visible.map((segment) => (
                    <PipelineRow
                        key={segment.id}
                        segment={segment}
                        group={shotsBySegment.get(segment.index) || []}
                        projectId={episode.projectId}
                        episodeId={episode.id}
                        settings={settings}
                        active={segment.id === target?.id}
                        busy={busy}
                        pending={pending}
                        blocked={blocked}
                        actions={actions}
                        castById={castById}
                        onSelect={() => setFocused(segment.index)}
                        onDraft={(text) => drafts.current.set(segment.id, { revision: segment.revision, text })}
                        onOpenRefs={() => {
                            setFocused(segment.index);
                            setRefSegmentIndex(segment.index);
                        }}
                        onEditShot={(shot) => {
                            setFocused(segment.index);
                            setEditingShotId(shot.id);
                        }}
                    />
                ))}
                {!visible.length && <p className="drama-sheet-empty">当前状态下没有分镜</p>}
                {filtered.length > PAGE_SIZE && (
                    <nav aria-label="流水线分页">
                        <button type="button" className="drama-sheet-icon" aria-label="上一页" disabled={!page} onClick={() => setFocused(filtered[(page - 1) * PAGE_SIZE].index)}>
                            <ChevronLeft size={15} />
                        </button>
                        <span>
                            {page + 1} / {Math.ceil(filtered.length / PAGE_SIZE)}
                        </span>
                        <button type="button" className="drama-sheet-icon" aria-label="下一页" disabled={(page + 1) * PAGE_SIZE >= filtered.length} onClick={() => setFocused(filtered[(page + 1) * PAGE_SIZE].index)}>
                            <ChevronRight size={15} />
                        </button>
                    </nav>
                )}
            </div>
            <PipelineReferenceModal
                open={refSegmentIndex !== null}
                segment={refSegment}
                shotLabel={refShotLabel}
                casts={castById}
                segments={segments}
                busy={pending || busy}
                onEdit={(seg, patch) => void editReference(seg, patch)}
                onClose={() => setRefSegmentIndex(null)}
                onOpenFull={refSegment ? () => actions.onOpen(refSegment.index) : undefined}
            />
            <AppModal open={Boolean(editingShot)} onCancel={() => setEditingShotId(null)} centered width={560} footer={null} title={editingShot ? `编辑镜 ${shotNumber(editingShot)} 分镜内容` : "编辑分镜"} rootClassName="drama-root drama-shot-edit-modal">
                {editingShot && <ShotFields key={editingShot.id} shot={editingShot} onSave={actions.onPatch} busy={busy} onDone={() => setEditingShotId(null)} />}
            </AppModal>
        </div>
    );
}
