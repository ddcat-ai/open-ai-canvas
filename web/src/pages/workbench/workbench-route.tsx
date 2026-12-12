import { App, Spin } from "antd";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { resolveWorkbenchResourceURL, type WorkbenchKind } from "@/services/api/workbench";
import { useUserStore } from "@/stores/use-user-store";
import { WorkbenchPage } from "./image-workbench-page";
import type { WorkbenchReference } from "./workbench-composer";

type DraftContent = {
    prompt: string;
    references: WorkbenchReference[];
    ratio: string;
};

export type WorkbenchDraft = DraftContent & ({ kind: "video"; seconds: string; videoQuality: string } | { kind: "image"; quality: string; imageResolution: string; count: number });

// 保留引用标识和顺序，临时预览链接只在当前会话有效。
async function readDraft(raw: string, kind: WorkbenchKind): Promise<WorkbenchDraft> {
    const saved: WorkbenchDraft = JSON.parse(raw);
    if (typeof saved.prompt !== "string" || !Array.isArray(saved.references) || typeof saved.ratio !== "string") throw new Error("草稿格式错误");
    // 旧视频草稿没有 kind，类型由按工作台隔离的存储键确定。
    if (kind === "image") {
        if (saved.kind !== "image" || typeof saved.quality !== "string" || typeof saved.imageResolution !== "string" || !Number.isInteger(saved.count) || saved.count < 1) throw new Error("图片设置不完整");
    } else if (saved.kind === "image" || typeof saved.seconds !== "string" || typeof saved.videoQuality !== "string") throw new Error("视频设置不完整");
    const references = await Promise.all(
        saved.references.map(async ({ id, name, kind: media, resourceId, slotKey }): Promise<WorkbenchReference> => {
            if (!resourceId || !id || !name || !(kind === "image" ? media === "image" : ["image", "video", "audio"].includes(media))) throw new Error("素材信息不完整");
            const previewUrl = await resolveWorkbenchResourceURL(resourceId, media === "image" ? "thumbnail" : "original").catch(() => null);
            return { id, name, kind: media, resourceId, slotKey, previewUrl: previewUrl || "", uploading: false, progress: 100, ...(!previewUrl ? { error: "素材已失效或暂时无法读取" } : {}) };
        }),
    );
    const content = { prompt: saved.prompt, ratio: saved.ratio, references };
    return saved.kind === "image" ? { ...content, kind: "image", quality: saved.quality, imageResolution: saved.imageResolution, count: saved.count } : { ...content, kind: "video", seconds: saved.seconds, videoQuality: saved.videoQuality };
}

function UserWorkbench({ userId, kind }: { userId: string; kind: WorkbenchKind }) {
    const label = kind === "image" ? "图片" : "视频";
    const draftKey = `workbench-${kind}-draft-v1`;
    const { message } = App.useApp();
    const storage = useMemo(() => localForageStorageForScope(userId), [userId]);
    const [params] = useSearchParams();
    const [externalEntry] = useState(() => Boolean(params.get("ref") || params.get("tool") || params.get("context")));
    const [key] = useState(() => (externalEntry || params.get("draft") === "external" ? draftKey + "-external" : draftKey));
    const [initial, setInitial] = useState<WorkbenchDraft | null | undefined>(externalEntry ? null : undefined);
    useEffect(() => {
        if (externalEntry) return;
        let live = true;
        void Promise.resolve(storage.getItem(key))
            .then((raw) => (raw ? readDraft(raw, kind) : null))
            .then((draft) => {
                if (live) setInitial(draft);
            })
            .catch(() => {
                if (!live) return;
                setInitial(null);
                message.warning(`本机${label}草稿读取失败，可从任务记录恢复。`);
            });
        return () => {
            live = false;
        };
    }, [storage, externalEntry, message, key, kind, label]);
    const save = useCallback(
        (draft: WorkbenchDraft) => {
            const { references, prompt } = draft;
            if (references.some((item) => !item.resourceId || item.uploading)) return;
            const saved = { ...draft, references: references.map(({ id, name, kind, resourceId, slotKey }) => ({ id, name, kind, resourceId, slotKey })) };
            const write = references.length || prompt.trim() ? storage.setItem(key, JSON.stringify(saved)) : storage.removeItem(key);
            void Promise.resolve(write).catch(() => message.warning({ key: draftKey, content: "本机草稿保存失败，请及时复制内容。" }));
        },
        [storage, message, key, draftKey],
    );
    if (initial === undefined) return <Spin tip={`正在恢复${label}草稿…`} size="large" fullscreen />;
    return <WorkbenchPage kind={kind} initialDraft={initial || undefined} onDraftChange={save} />;
}

export function WorkbenchRoute({ kind }: { kind: WorkbenchKind }) {
    const userId = useUserStore((state) => state.user?.id);
    return userId ? <UserWorkbench key={`${userId}:${kind}`} kind={kind} userId={userId} /> : null;
}
