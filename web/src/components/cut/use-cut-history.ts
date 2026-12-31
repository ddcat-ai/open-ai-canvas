import { useEffect, useRef, useState } from "react";
import { assertCurrentUserSession, type UserSessionSnapshot } from "@/lib/user-scope";
import type { EpisodeCut } from "@/lib/drama/episode-cut";
import { readCutDraft, writeCutDraft } from "@/services/drama-cut-media";

type History = { past: EpisodeCut[]; present: EpisodeCut; future: EpisodeCut[] };
const reasonText = (reason: unknown) => (reason instanceof Error ? reason.message : String(reason));

/** 两个入口共用顺序写入和撤销栈，各自提供初始素材与独立的草稿键。 */
export function useCutHistory(key: string, session: UserSessionSnapshot) {
    const [draftReadAttempt, setDraftReadAttempt] = useState(0);
    const [ready, setReady] = useState(false);
    const [history, setHistory] = useState<History | null>(null);
    const [storageStatus, setStorageStatus] = useState("");
    const [storageError, setStorageError] = useState("");
    const [saving, setSaving] = useState(false);
    const serial = useRef(0);
    useEffect(() => {
        let active = true;
        setReady(false);
        setStorageError("");
        void readCutDraft(key)
            .then((saved) => {
                if (!active || session.signal.aborted) return;
                setHistory(saved ? { past: [], present: saved, future: [] } : null);
                setStorageStatus(saved ? "已恢复本机草稿" : "");
                setReady(true);
            })
            .catch((reason) => {
                if (active) setStorageError(`本机草稿读取失败：${reasonText(reason)}`);
            });
        return () => {
            active = false;
            serial.current++;
        };
    }, [key, session, draftReadAttempt]);

    function commit(next: History) {
        if (!ready) return;
        assertCurrentUserSession(session);
        const ticket = ++serial.current;
        setHistory(next);
        setSaving(true);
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
            })
            .finally(() => {
                if (serial.current === ticket) setSaving(false);
            });
    }
    return {
        present: history?.present,
        ready,
        saving,
        storageStatus,
        storageError,
        canUndo: !!history?.past.length,
        canRedo: !!history?.future.length,
        retryRead: () => setDraftReadAttempt((current) => current + 1),
        retrySave: () => history && commit(history),
        change(cut: EpisodeCut, next: EpisodeCut) {
            if (next !== cut) commit({ past: [...(history?.past ?? []).slice(-49), cut], present: next, future: [] });
        },
        undo() {
            if (history?.past.length) commit({ past: history.past.slice(0, -1), present: history.past.at(-1)!, future: [history.present, ...history.future] });
        },
        redo() {
            if (history?.future.length) commit({ past: [...history.past, history.present], present: history.future[0], future: history.future.slice(1) });
        },
    };
}
