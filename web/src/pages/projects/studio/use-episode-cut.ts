import { useEffect, useMemo, useRef, useState } from "react";
import { applyCutEdit, wholeClip, type CutAsset, type CutEdit, type EpisodeCut } from "@/lib/drama/episode-cut";
import { probeMediaUrlDurationMs } from "@/lib/media-metadata";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import type { DramaSegment } from "@/services/api/drama";
import { cutAssetUrl, readCutDraft, writeCutDraft } from "@/services/drama-cut-media";

type History = { past: EpisodeCut[]; present: EpisodeCut; future: EpisodeCut[] };
type SourceMetadata = { durationMs: number } | { error: string };
const reasonText = (reason: unknown) => (reason instanceof Error ? reason.message : String(reason));

export function useEpisodeCut(projectId: string, episodeId: string, segments: DramaSegment[]) {
    const [session] = useState(() => captureUserSession(true));
    const key = JSON.stringify([session.scope, projectId, episodeId]);
    const sources = useMemo(() => segments.filter((item) => item.videoResourceId && (item.videoStatus === "ready" || item.videoStatus === "stale")).sort((left, right) => left.index - right.index), [segments]);
    const sourceIds = useMemo(() => JSON.stringify([...new Set(sources.map((source) => source.videoResourceId!))].sort()), [sources]);
    const [metadata, setMetadata] = useState(new Map<string, SourceMetadata>());
    const measured = useRef(new Map<string, SourceMetadata>());
    const [revision, setRevision] = useState(0);
    const [draftReadAttempt, setDraftReadAttempt] = useState(0);
    const [ready, setReady] = useState(false);
    const [history, setHistory] = useState<History | null>(null);
    const [storageStatus, setStorageStatus] = useState("");
    const [storageError, setStorageError] = useState("");
    const serial = useRef(0);
    useEffect(() => {
        let active = true;
        void readCutDraft(key)
            .then((saved) => {
                if (!active) return;
                setHistory(saved ? { past: [], present: saved, future: [] } : null);
                setStorageStatus(saved ? "已恢复本机草稿" : "");
                setStorageError("");
                setReady(true);
            })
            .catch((reason) => {
                if (active) setStorageError(`本机草稿读取失败：${reasonText(reason)}`);
            });
        return () => {
            active = false;
        };
    }, [key, draftReadAttempt]);
    useEffect(() => {
        const controller = new AbortController();
        const signal = AbortSignal.any([session.signal, controller.signal]);
        const ids = JSON.parse(sourceIds) as string[];
        const results = new Map(ids.flatMap((id) => (measured.current.has(id) ? [[id, measured.current.get(id)!] as const] : [])));
        setMetadata(new Map(results));
        const remaining = ids.filter((id) => !results.has(id)).values();
        async function readNext() {
            for (const id of remaining) {
                if (signal.aborted) break;
                try {
                    const link = await cutAssetUrl({ id, origin: "episode", name: id }, key);
                    const durationMs = await probeMediaUrlDurationMs(link.url, "video", signal);
                    if (!durationMs) throw new Error("无法读取视频时长");
                    measured.current.set(id, { durationMs });
                    results.set(id, { durationMs });
                } catch (reason) {
                    if (signal.aborted) break;
                    results.set(id, { error: reasonText(reason) });
                }
                setMetadata(new Map(results));
            }
        }
        void Promise.all(Array.from({ length: Math.min(3, ids.length - results.size) }, readNext));
        return () => controller.abort();
    }, [key, revision, sourceIds, session]);
    const { assets, sourceErrors, measuring } = useMemo(() => {
        const assets: CutAsset[] = [];
        const sourceErrors: string[] = [];
        let measuring = false;
        for (const source of sources) {
            const id = source.videoResourceId!;
            const name = `第 ${source.index + 1} 段 · ${source.title}`;
            const result = metadata.get(id);
            if (!result) measuring = true;
            else if ("error" in result) sourceErrors.push(`${name}：${result.error}`);
            else assets.push({ id, origin: "episode", name, segmentIndex: source.index, posterId: source.tailFrameResourceId, durationMs: result.durationMs });
        }
        return { assets, sourceErrors, measuring };
    }, [metadata, sources]);
    const original = useMemo<EpisodeCut>(() => ({ clips: assets.map((asset) => wholeClip(asset, `segment-${asset.segmentIndex}`)), music: null }), [assets]);
    const cut = history?.present ?? original;
    function commit(next: History) {
        assertCurrentUserSession(session);
        const ticket = ++serial.current;
        setHistory(next);
        setStorageStatus("正在保存…");
        setStorageError("");
        void writeCutDraft(key, next.present)
            .then(() => {
                if (serial.current === ticket) setStorageStatus("已保存到本机");
            })
            .catch((reason) => {
                if (serial.current === ticket) {
                    setStorageStatus("");
                    setStorageError(`本机草稿未保存：${reasonText(reason)}`);
                }
            });
    }
    function change(edit: CutEdit) {
        if (!ready || (!history && measuring)) return;
        const next = applyCutEdit(cut, edit);
        if (next !== cut) commit({ past: [...(history?.past ?? []).slice(-49), cut], present: next, future: [] });
    }
    function undo() {
        if (history?.past.length) commit({ past: history.past.slice(0, -1), present: history.past.at(-1)!, future: [cut, ...history.future] });
    }
    function redo() {
        if (history?.future.length) commit({ past: [...history.past, cut], present: history.future[0], future: history.future.slice(1) });
    }
    return {
        key,
        session,
        assets,
        sources,
        cut,
        ready: ready && (!!history || !measuring),
        readingDraft: !ready && !storageError,
        draftReadFailed: !ready && Boolean(storageError),
        hasDraft: history !== null,
        measuring,
        sourceErrors,
        storageStatus,
        storageError,
        change,
        undo,
        redo,
        canUndo: !!history?.past.length,
        canRedo: !!history?.future.length,
        retrySources: () => setRevision((current) => current + 1),
        retryRead: () => setDraftReadAttempt((current) => current + 1),
        retrySave: () => history && commit(history),
    };
}
