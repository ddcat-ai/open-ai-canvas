import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type DragEvent } from "react";
import { App, Button, Dropdown, Select } from "antd";
import { ArrowLeft, Check, ChevronDown, Clapperboard, Download, FileArchive, Frame, Maximize, Minimize, Pause, Play, Plus, SkipBack, SkipForward, StepBack, StepForward, X } from "lucide-react";
import { CutPreview } from "@/components/cut/cut-preview";
import { CutTaskProgress } from "@/components/cut/cut-task-progress";
import { CutTimeline } from "@/components/cut/cut-timeline";
import { useCutHistory } from "@/components/cut/use-cut-history";
import { canvasCutKey, canvasCutSources, CUT_RATIOS, type CanvasCut, type CutDestination } from "@/lib/canvas/canvas-cut";
import { CUT_FPS, applyCutEdit, canSplitClip, cutFramingAt, cutLayout, cutTimecode, ORIGINAL_FRAMING, sourceAt, type CutEdit, type CutFraming } from "@/lib/drama/episode-cut";
import { cutCaptionTrack, editedCueTrack } from "@/lib/drama/cut-captions";
import { captureUserSession } from "@/lib/user-scope";
import type { CanvasNodeData } from "@/types/canvas";
import { CanvasCutInspector, type CutPanel } from "./canvas-cut-inspector";
import { CanvasCutLibrary, CUT_SOURCE_MIME } from "./canvas-cut-library";
import { useCanvasCutTasks } from "./use-canvas-cut-tasks";
import "@/components/cut/episode-cut.css";
import "./canvas-cut-editor.css";

const empty: CanvasCut = { clips: [], music: null };
const defaultTrackHeight = 40;
const dropLanes = ".cut-picture-lane,[data-cut-lane]";
type Props = { canvasId: string; title: string; nodes: CanvasNodeData[]; onClose: () => void; onAddToCanvas: (file: File) => Promise<boolean> };
const docks = [
    ["library", "素材"],
    ["timeline", "时间线"],
    ["properties", "属性"],
] as const;

export default function CanvasCutEditor({ canvasId, title, nodes, onClose, onAddToCanvas }: Props) {
    const { modal } = App.useApp();
    const host = useRef<HTMLDivElement>(null);
    const [session] = useState(() => captureUserSession(true));
    const storageKey = canvasCutKey(session.scope, canvasId);
    const history = useCutHistory(storageKey, session);
    const cut: CanvasCut = history.present ?? empty;
    const ratio = cut.aspectRatio ?? "16:9";
    const [head, setHead] = useState(0);
    const [playing, setPlaying] = useState(false);
    const [seekSerial, setSeekSerial] = useState(0);
    const [panel, setPanel] = useState<CutPanel>("picture");
    const [dock, setDock] = useState<(typeof docks)[number][0]>("library");
    const [expanded, setExpanded] = useState(false);
    const [safeZone, setSafeZone] = useState(false);
    const [height, setHeight] = useState(defaultTrackHeight);
    const [target, setTarget] = useState<{ id?: string; startMs: number; serial: number }>({ startMs: 0, serial: 0 });
    const [preview, setPreview] = useState<CutFraming>();
    const sources = useMemo(() => canvasCutSources(nodes), [nodes]);
    const layout = useMemo(() => cutLayout(cut.clips), [cut.clips]);
    const duration = layout.at(-1)?.end ?? 0;
    const position = Math.min(duration, Math.max(0, head));
    const index = layout.findIndex((row, i) => position < row.end || i === layout.length - 1);
    const active = layout[index];
    const sourceMs = active ? sourceAt(active.clip, position - active.start) : 0;
    const framing = preview ?? (active ? cutFramingAt(active.clip, sourceMs) : ORIGINAL_FRAMING);
    const cues = useMemo(() => cutCaptionTrack(cut), [cut]);
    const cue = cues.find((item) => item.startMs <= position && position < item.endMs);

    function seek(ms: number) {
        setHead(Math.max(0, Math.round(ms)));
        setPlaying(false);
        setPreview(undefined);
        setSeekSerial((n) => n + 1);
    }
    function show(next: CutPanel) {
        setPanel(next);
        setDock("properties");
    }
    function selectCue(time: number, id?: string) {
        seek(time);
        setTarget((last) => ({ startMs: time, id, serial: last.serial + 1 }));
        show("captions");
    }
    function commit(next: CanvasCut, time: number) {
        if (next === cut) return;
        tasks.clear();
        history.change(cut, next);
        seek(Math.min(time, cutLayout(next.clips).at(-1)?.end ?? 0));
    }
    const tasks = useCanvasCutTasks({ cut, storageKey, session, title, ratio, position, pause: () => setPlaying(false), commit, show, selectCue, onAddToCanvas });
    const disabled = !history.ready || tasks.busy;
    // 播放头每秒更新 30 次，素材列表只在素材或入轨选项变化时重绘。
    const addRef = useRef(tasks.add);
    useLayoutEffect(() => {
        addRef.current = tasks.add;
    });
    const add = useCallback((...args: Parameters<typeof tasks.add>) => addRef.current(...args), []);
    useLayoutEffect(() => {
        host.current?.focus({ preventScroll: true });
    }, []);

    function change(edit: CutEdit) {
        if (disabled) return;
        const next = applyCutEdit(cut, edit);
        let time = position;
        if (active) {
            if (edit.type === "remove") time = active.start;
            if (edit.type === "duplicate") time = active.end;
            if (edit.type === "move") time = cutLayout(next.clips)[edit.to]?.start ?? position;
            if (edit.type === "trim" || edit.type === "speed") time = Math.min(time, (cutLayout(next.clips)[index]?.end ?? duration) - 1);
        }
        commit(next, time);
        if (["remove", "split", "splitEqual"].includes(edit.type)) host.current?.focus({ preventScroll: true });
    }
    function travel(direction: "undo" | "redo") {
        if (disabled) return;
        tasks.clear();
        seek(position);
        history[direction]();
    }
    function toggle() {
        if (!duration || disabled) return;
        if (!playing && position >= duration) seek(0);
        setPlaying(!playing);
    }
    function step(delta: number) {
        seek(Math.min(duration, ((Math.round((position * CUT_FPS) / 1000) + delta) * 1000) / CUT_FPS));
    }
    function close() {
        if (tasks.busy || history.saving) return;
        if (history.ready && history.storageError) {
            modal.confirm({ title: "本机剪辑稿还未保存", content: "退出会丢失未保存的修改。可以返回后重试保存。", okText: "放弃修改并退出", cancelText: "继续编辑", okButtonProps: { danger: true }, onOk: onClose });
        } else onClose();
    }
    // 工具按钮切换图标或置灰后，浏览器可能把焦点交还给 body。不要接管文字输入或外部浮层。
    const shortcut = useEffectEvent((event: KeyboardEvent) => {
        const target = event.target;
        if (event.defaultPrevented || event.isComposing || !(target instanceof HTMLElement)) return;
        if (target !== document.body && !host.current?.contains(target)) return;
        if (target.closest("input:not([data-cut-playhead]),textarea,select,[contenteditable=true],.ant-popover,.ant-dropdown,.ant-select,[role=slider]")) return;
        if (target === document.body && document.querySelector('.ant-modal-wrap:not([style*="display: none"]),.ant-dropdown:not(.ant-dropdown-hidden),.ant-popover:not(.ant-popover-hidden)')) return;
        const command = event.ctrlKey || event.metaKey;
        const key = event.key.toLowerCase();
        if (key === " " && target.closest("button:focus-visible")) return;
        if (key === "escape") {
            if (expanded) setExpanded(false);
            else if (tasks.busy) tasks.cancel();
            else close();
        } else if (disabled || event.altKey) return;
        else if (expanded && (command || key === "delete" || key === "backspace")) return;
        else if (command && key === "z") travel(event.shiftKey ? "redo" : "undo");
        else if (command && key === "y") travel("redo");
        else if (command && key === "b") {
            if (active && canSplitClip(active.clip, position - active.start)) change({ type: "split", id: active.clip.id, offsetMs: position - active.start, newId: crypto.randomUUID() });
        } else if (command) return;
        else if (key === " ") toggle();
        else if (key === "arrowleft" || key === "arrowright") step((key === "arrowleft" ? -1 : 1) * (event.shiftKey ? 10 : 1));
        else if (key === "home" || key === "end") seek(key === "end" ? duration : 0);
        else if ((key === "delete" || key === "backspace") && active) change({ type: "remove", id: active.clip.id });
        else return;
        event.preventDefault();
        event.stopPropagation();
    });
    useEffect(() => {
        document.addEventListener("keydown", shortcut);
        return () => document.removeEventListener("keydown", shortcut);
    }, []);
    const dragLane = useRef<HTMLElement | null>(null);
    function clearDrag() {
        dragLane.current?.style.removeProperty("--cut-drop-x");
        dragLane.current = null;
    }
    function dragOver(event: DragEvent<HTMLDivElement>) {
        if (!event.dataTransfer.types.includes(CUT_SOURCE_MIME) && !event.dataTransfer.types.includes("Files")) return;
        event.preventDefault();
        event.stopPropagation();
        event.dataTransfer.dropEffect = disabled || expanded ? "none" : "copy";
        if (disabled || expanded) return;
        const lane = event.target instanceof Element ? event.target.closest<HTMLElement>(dropLanes) : null;
        if (dragLane.current !== lane) clearDrag();
        if (!lane) return;
        dragLane.current = lane;
        lane.style.setProperty("--cut-drop-x", `${event.clientX - lane.getBoundingClientRect().left}px`);
    }
    function drop(event: DragEvent<HTMLDivElement>) {
        clearDrag();
        event.preventDefault();
        event.stopPropagation();
        if (disabled || expanded) return;
        const item = sources.find((source) => source.key === event.dataTransfer.getData(CUT_SOURCE_MIME)) ?? event.dataTransfer.files[0];
        if (!item) return;
        const lane = event.target instanceof Element && event.target.closest<HTMLElement>(dropLanes);
        if (!lane) return add(item);
        const rect = lane.getBoundingClientRect();
        const at = Math.max(0, Math.min(duration, Math.round(((event.clientX - rect.left) * duration) / rect.width)));
        add(item, (lane.dataset.cutLane as CutDestination | undefined) ?? "picture", at);
    }
    function resize(value: number) {
        setHeight(Math.min(60, Math.max(20, Math.round(value))));
    }

    return (
        <div
            ref={host}
            className="canvas-cut episode-cut"
            tabIndex={-1}
            data-section={dock}
            data-expanded={expanded || undefined}
            style={{ "--cut-height": `${height}%` } as CSSProperties}
            onDragOverCapture={dragOver}
            onDragLeave={(event) => {
                if (!(event.relatedTarget instanceof Node && dragLane.current?.contains(event.relatedTarget))) clearDrag();
            }}
            onDragEnd={clearDrag}
            onDropCapture={drop}
        >
            <header className="canvas-cut-bar">
                <Button type="text" aria-label="返回画布" title="返回画布（Esc）" icon={<ArrowLeft />} disabled={tasks.busy || history.saving} onClick={close}>
                    <span>返回画布</span>
                </Button>
                <Clapperboard />
                <h2>在线剪辑</h2>
                <strong title={title}>{title}</strong>
                <span className="canvas-cut-save" role="status">
                    {!history.storageError && (history.storageStatus || (history.ready ? "本机草稿" : "读取中…"))}
                </span>
                <Select aria-label="画幅" value={ratio} disabled={disabled} options={CUT_RATIOS.map((value) => ({ label: value, value }))} onChange={(aspectRatio) => commit({ ...cut, aspectRatio }, position)} />
                <div className="canvas-cut-export">
                    <Button type="primary" icon={<Download />} disabled={!duration || disabled} onClick={() => tasks.output("mp4")} aria-label="导出 MP4">
                        导出<span> MP4</span>
                    </Button>
                    <Dropdown
                        disabled={!duration || disabled}
                        trigger={["click"]}
                        menu={{
                            items: [
                                { key: "canvas", label: "成片加入画布", icon: <Plus /> },
                                { key: "timeline", label: "下载 .timeline 工程", icon: <FileArchive /> },
                            ],
                            onClick: ({ key }) => tasks.output(key === "canvas" ? "canvas" : "timeline"),
                        }}
                    >
                        <Button type="primary" disabled={!duration || disabled} icon={<ChevronDown />} aria-label="更多导出方式" />
                    </Dropdown>
                </div>
            </header>
            <CutTaskProgress store={tasks.progress} onCancel={tasks.publishing ? undefined : tasks.cancel} />
            {(history.storageError || tasks.error) && (
                <div className="canvas-cut-alert" role="alert">
                    {history.storageError || tasks.error}
                    {history.storageError ? (
                        <Button size="small" onClick={history.ready ? history.retrySave : history.retryRead}>
                            重试{history.ready ? "保存" : "读取"}
                        </Button>
                    ) : (
                        <Button size="small" type="text" icon={<X />} aria-label="关闭提示" onClick={tasks.clear} />
                    )}
                </div>
            )}
            <div className="canvas-cut-body">
                <CanvasCutLibrary sources={sources} disabled={disabled} hasMusic={!!cut.music} hasOverlay={!!cut.overlay} onAdd={add} />
                <div className="cut-viewer">
                    {active ? (
                        <CutPreview
                            active={active}
                            nextClip={layout[index + 1]?.clip}
                            framing={framing}
                            caption={cue?.text ?? ""}
                            captionStyle={cut.captionStyle}
                            safeZone={safeZone}
                            storageKey={storageKey}
                            ratio={ratio}
                            position={position}
                            seekSerial={seekSerial}
                            playing={playing}
                            music={cut.music}
                            layers={cut.audioLayers}
                            mixUrl={tasks.mixUrl}
                            timelineDuration={duration}
                            clips={cut.clips}
                            index={index}
                            overlay={cut.overlay}
                            onTime={setHead}
                            onEnd={() => {
                                setHead(active.end);
                                if (active.end >= duration) setPlaying(false);
                            }}
                            onError={tasks.fail}
                        />
                    ) : (
                        <div className="cut-monitor">
                            <div className="canvas-cut-start">
                                <Clapperboard />
                                <strong>加入第一段画面</strong>
                                <span>选择画布里的图片或视频，也可以拖入本机文件</span>
                            </div>
                        </div>
                    )}
                    <div className="cut-transport">
                        <span className="cut-time cut-timecode" title="时、分、秒、帧">
                            {cutTimecode(position)} <span>/ {cutTimecode(duration)}</span>
                        </span>
                        <div>
                            <Button size="small" type="text" aria-label="上一片段" disabled={!active || disabled} icon={<SkipBack />} onClick={() => seek(layout[Math.max(0, index - 1)].start)} />
                            <Button size="small" type="text" aria-label="上一帧" title="上一帧（←）" disabled={!position || disabled} icon={<StepBack />} onClick={() => step(-1)} />
                            <Button size="small" type="text" aria-label={playing ? "暂停预览" : "播放剪辑"} title="播放或暂停（空格）" disabled={!duration || disabled} icon={playing ? <Pause /> : <Play />} onClick={toggle} />
                            <Button size="small" type="text" aria-label="下一帧" title="下一帧（→）" disabled={position >= duration || disabled} icon={<StepForward />} onClick={() => step(1)} />
                            <Button size="small" type="text" aria-label="下一片段" disabled={!layout[index + 1] || disabled} icon={<SkipForward />} onClick={() => seek(layout[index + 1].start)} />
                        </div>
                        <div>
                            <small>{CUT_FPS} fps</small>
                            {ratio === "9:16" && <Button size="small" type="text" aria-pressed={safeZone} aria-label="竖屏安全区" title="竖屏安全区" icon={safeZone ? <Check /> : <Frame />} onClick={() => setSafeZone(!safeZone)} />}
                            <Button size="small" type="text" aria-label={expanded ? "还原预览" : "放大预览"} icon={expanded ? <Minimize /> : <Maximize />} onClick={() => setExpanded(!expanded)} />
                        </div>
                    </div>
                </div>
                <nav className="canvas-cut-dock">
                    {docks.map(([id, label]) => (
                        <button type="button" key={id} aria-pressed={id === dock} onClick={() => setDock(id)}>
                            {label}
                        </button>
                    ))}
                </nav>
                <CanvasCutInspector
                    cut={cut}
                    index={index}
                    panel={panel}
                    onPanel={(id) => (id === "captions" ? selectCue(cue?.startMs ?? position, cue?.id) : show(id))}
                    sourceMs={sourceMs}
                    position={position}
                    duration={duration}
                    disabled={disabled}
                    framing={framing}
                    cues={cues}
                    target={target}
                    title={title}
                    rendered={!!tasks.mixUrl}
                    onChange={change}
                    onPreview={(value) => {
                        setPlaying(false);
                        setPreview(value);
                    }}
                    onSelect={selectCue}
                    onImport={add}
                    onMix={() => tasks.output("mix")}
                />
                <div
                    className="canvas-cut-splitter"
                    role="separator"
                    aria-label="时间线高度"
                    tabIndex={0}
                    aria-valuemin={20}
                    aria-valuemax={60}
                    aria-valuenow={height}
                    onPointerDown={(event) => {
                        event.currentTarget.setPointerCapture(event.pointerId);
                    }}
                    onPointerMove={(event) => {
                        if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
                        const bounds = event.currentTarget.parentElement!.getBoundingClientRect();
                        resize((100 * (bounds.bottom - event.clientY)) / bounds.height);
                    }}
                    onDoubleClick={() => resize(defaultTrackHeight)}
                    onKeyDown={(event) => {
                        if (event.key === "ArrowUp" || event.key === "ArrowDown") {
                            event.preventDefault();
                            resize(height + (event.key === "ArrowUp" ? 5 : -5));
                        }
                    }}
                />
                <CutTimeline
                    storageKey={storageKey}
                    layout={layout}
                    active={active}
                    position={position}
                    duration={duration}
                    music={cut.music}
                    layers={cut.audioLayers}
                    overlay={cut.overlay}
                    cues={cues}
                    onTitleCard={tasks.card}
                    onImport={add}
                    onSetKey={() => {
                        if (active) {
                            change({ type: "framingKey", id: active.clip.id, sourceMs, framing });
                            show("picture");
                        }
                    }}
                    onSourceAudio={(ms) => {
                        seek(ms);
                        show("clip");
                    }}
                    onMoveCue={(item, startMs) => {
                        try {
                            change({ type: "captions", cues: editedCueTrack(cues, [{ ...item, startMs, endMs: startMs + item.endMs - item.startMs }], duration) });
                        } catch (reason) {
                            tasks.fail(reason);
                        }
                    }}
                    onOverlay={() => {
                        if (cut.overlay) seek(cut.overlay.startMs);
                        show("overlay");
                    }}
                    onSeek={seek}
                    onKeyframe={(ms) => {
                        seek(ms);
                        show("picture");
                    }}
                    onChange={change}
                    onLayer={(layer) => {
                        seek(layer.startMs);
                        show("audio");
                    }}
                    onMusic={() => {
                        if (cut.music) seek(cut.music.startMs);
                        show("audio");
                    }}
                    onCaption={selectCue}
                    undo={() => travel("undo")}
                    redo={() => travel("redo")}
                    canUndo={history.canUndo}
                    canRedo={history.canRedo}
                    disabled={disabled}
                    emptyPicture={
                        <button
                            type="button"
                            className="canvas-cut-drop"
                            disabled={disabled}
                            onClick={() => {
                                setDock("library");
                                host.current?.querySelector<HTMLButtonElement>("[data-cut-source]")?.focus();
                            }}
                        >
                            <Plus />
                            拖入图片或视频，开始剪辑
                        </button>
                    }
                />
            </div>
        </div>
    );
}
