import { useEffect, useRef, useState } from "react";
import { createStore, useStore } from "zustand";
import { assertCurrentUserSession, type UserSessionSnapshot } from "@/lib/user-scope";
import { addCutMedia, addCutText, defaultCutDestination, type CanvasCut, type CanvasCutSource, type CutDestination } from "@/lib/canvas/canvas-cut";
import type { CutAsset } from "@/lib/drama/episode-cut";
import { importCanvasCutSource, importCutCard, readCutText } from "@/services/canvas-cut-media";
import { downloadCutFile } from "@/services/drama-cut-media";
import type { CutRenderProgress } from "@/services/drama-cut-render";
import type { CutPanel } from "./canvas-cut-inspector";

type Task = (signal: AbortSignal, report: (value: CutRenderProgress) => void) => Promise<void>;
type ExportKind = "mp4" | "canvas" | "timeline" | "mix";

export function useCanvasCutTasks({
    cut,
    storageKey,
    session,
    title,
    ratio,
    position,
    pause,
    commit,
    show,
    selectCue,
    onAddToCanvas,
}: {
    cut: CanvasCut;
    storageKey: string;
    session: UserSessionSnapshot;
    title: string;
    ratio: string;
    position: number;
    pause: () => void;
    commit: (next: CanvasCut, time: number) => void;
    show: (panel: CutPanel) => void;
    selectCue: (time: number, id?: string) => void;
    onAddToCanvas: (file: File) => Promise<boolean>;
}) {
    const [progress] = useState(() => createStore<CutRenderProgress | null>(() => null));
    const busy = useStore(progress, Boolean);
    const [publishing, setPublishing] = useState(false);
    const [error, setError] = useState("");
    const [mixUrl, setMixUrl] = useState<string>();
    const pending = useRef<AbortController | null>(null);
    const files = useRef(new Map<string, CutAsset>());
    useEffect(() => () => pending.current?.abort(), []);
    useEffect(
        () => () => {
            if (mixUrl) URL.revokeObjectURL(mixUrl);
        },
        [mixUrl],
    );

    function fail(reason: unknown) {
        pause();
        setError(reason instanceof Error ? reason.message : String(reason));
    }
    async function run(label: string, task: Task) {
        if (pending.current) return;
        const controller = new AbortController();
        const signal = AbortSignal.any([controller.signal, session.signal]);
        pending.current = controller;
        pause();
        setError("");
        progress.setState({ kind: "indeterminate", label }, true);
        try {
            assertCurrentUserSession(session);
            await task(signal, (value) => {
                if (!signal.aborted) progress.setState(value, true);
            });
        } catch (reason) {
            if (!signal.aborted) fail(reason);
        } finally {
            pending.current = null;
            progress.setState(null, true);
            setPublishing(false);
        }
    }
    function add(source: CanvasCutSource | File, target?: CutDestination, time?: number | "head") {
        void run(`正在读取「${source.name}」`, async (signal) => {
            const kind = source instanceof File ? source.type.split("/")[0] : source.kind;
            if (kind !== "audio" && kind !== "image" && kind !== "video" && kind !== "txt" && kind !== "markdown") throw new Error("请选择图片、视频或音频文件");
            const base = defaultCutDestination(kind);
            const destination = target ?? (base === "audio" && cut.music ? "ambience" : base);
            const at = time === "head" ? position : (time ?? (destination === "picture" ? undefined : position));
            if (destination !== "picture" && !cut.clips.length) throw new Error("请先添加一段画面或字卡");
            if (destination === "captions" && base === "captions" && !(source instanceof File)) {
                const text = await readCutText(source, signal);
                signal.throwIfAborted();
                const { cue, next } = addCutText(cut, text, at ?? 0);
                commit(next, cue.startMs);
                selectCue(cue.startMs, cue.id);
                return;
            }
            if (destination === "captions" || base === "captions" || (destination === "picture" || destination === "overlay") !== (base === "picture")) throw new Error("请把图片或视频放到画面或叠加轨，文字放到字幕轨，音频放到声音轨");
            const identity = !(source instanceof File) && source.node.metadata?.storageKey;
            const cacheKey = identity ? `${kind}:${identity}` : undefined;
            const cached = cacheKey && files.current.get(cacheKey);
            const asset = cached ? { ...cached, name: source.name } : await importCanvasCutSource(source, storageKey, signal);
            signal.throwIfAborted();
            if (cacheKey) files.current.set(cacheKey, asset);
            const result = addCutMedia(cut, asset, destination, at);
            commit(result.next, result.at);
            show(destination === "picture" ? "picture" : destination === "overlay" ? "overlay" : "audio");
        });
    }
    function card(atMs: number, text: string, durationMs: number) {
        void run("正在添加字卡", async (signal) => {
            const asset = await importCutCard(text, durationMs, ratio, storageKey, signal);
            signal.throwIfAborted();
            const result = addCutMedia(cut, asset, "picture", atMs);
            commit(result.next, result.at);
            show("clip");
        });
    }
    function output(kind: ExportKind) {
        if (kind === "mix" && mixUrl) {
            pause();
            setMixUrl(undefined);
            return;
        }
        const name = title.replace(/[\\/:*?"<>|]/g, "-") + "-剪辑版";
        void run(kind === "mix" ? "正在合成试听音轨" : "正在准备导出", async (signal, report) => {
            if (kind === "timeline") {
                const { createTimelineStudioProject } = await import("@/services/drama-timeline-studio");
                const project = await createTimelineStudioProject(cut, storageKey, ratio, signal, report);
                signal.throwIfAborted();
                assertCurrentUserSession(session);
                downloadCutFile(project, `${name}.timeline`);
                return;
            }
            const { renderEpisodeCut } = await import("@/services/drama-cut-render");
            const { blob } = await renderEpisodeCut(cut, storageKey, ratio, signal, report, kind === "mix");
            signal.throwIfAborted();
            assertCurrentUserSession(session);
            if (kind === "mix") setMixUrl(URL.createObjectURL(blob));
            else if (kind === "canvas") {
                setPublishing(true);
                report({ kind: "indeterminate", label: "正在添加成片到画布" });
                if (!(await onAddToCanvas(new File([blob], `${name}.mp4`, { type: blob.type })))) throw new Error("添加失败，剪辑稿已保留，可重新导出");
            } else downloadCutFile(blob, `${name}.mp4`);
        });
    }
    return {
        add,
        card,
        output,
        fail,
        error,
        busy,
        publishing,
        progress,
        cancel: () => {
            if (!publishing) pending.current?.abort();
        },
        clear: () => {
            setMixUrl(undefined);
            setError("");
        },
        mixUrl,
    };
}
