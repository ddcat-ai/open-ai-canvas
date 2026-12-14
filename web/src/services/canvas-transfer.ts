import localforage from "localforage";
import { saveAs } from "file-saver";
import { listZipEntries, readZipEntry, type ZipEntry } from "@/lib/zip-entries";
import { createZip } from "@/lib/zip";
import { downloadName } from "@/lib/media-package";
import { captureUserSession, assertCurrentUserSession, getActiveUserScope } from "@/lib/user-scope";
import { useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { useCanvasTransferStore } from "@/stores/canvas/use-canvas-transfer-store";
import { appQueryClient } from "@/lib/query-client";
import { refreshCanvasAfterAgent, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { useAssetStore } from "@/stores/use-asset-store";
import {
    createCanvasTransferExport,
    downloadCanvasTransferExport,
    closeCanvasTransferExport,
    prepareCanvasTransferImport,
    uploadCanvasTransferFile,
    commitCanvasTransferImport,
    getCanvasTransferImport,
    refreshCanvasTransferTarget,
    type TransferManifest,
    type TransferImportStatus,
    type TransferTarget,
    type TransferFile,
} from "@/services/api/canvas-transfer";
import type { CanvasExportFile } from "@/types/canvas-export";
import { prepareCanvasTransferDrawings } from "@/services/canvas-transfer-drawings";
import { ApiError } from "@/services/api/request";
import type { CanvasTransferMode, TransferExport } from "@/services/api/canvas-transfer";

const archives = localforage.createInstance({ name: "yingce", storeName: "canvas_transfer_archives" });
type StoredTransferArchive = { file: Blob; expiresAt: string };
const FORMAT = "pixelshort.canvas-transfer" as const;
const MAX_BYTES = 20 * 1024 ** 3;
const MAX_METADATA_BYTES = 32 * 1024 ** 2;
export type PreparedTransferArchive = { file: Blob; manifest: TransferManifest; entries: Map<string, ZipEntry>; sidecars?: Map<string, Blob> };

export async function exportCanvasTransfer(projects: CanvasProject[], name: string, onProgress: (label: string) => void, signal?: AbortSignal) {
    const session = captureUserSession();
    const combined = signal ? AbortSignal.any([signal, session.signal]) : session.signal;
    let preferredMode: CanvasTransferMode = "internal";
    let warning: string | undefined;
    let mode: CanvasTransferMode;
    let exported: TransferExport;
    for (;;) {
        const choice = await useCanvasTransferStore.getState().chooseExport(combined, preferredMode, warning);
        if (!choice) return false;
        mode = choice;
        assertCurrentUserSession(session);
        onProgress("正在保存画布并检查导出依赖…");
        await saveRemoteUserDataNow(projects.map((project) => project.id));
        assertCurrentUserSession(session);
        combined.throwIfAborted();
        const drawings = await prepareCanvasTransferDrawings(projects, mode, combined);
        try {
            exported = await createCanvasTransferExport(
                projects.map((project) => project.id),
                mode,
                combined,
                drawings,
            );
            break;
        } catch (error) {
            // 只为明确的个人存储限制提供改用完整包；必须等用户再次确认，不能静默复制文件。
            if (mode === "internal" && error instanceof ApiError && error.reason === "transfer_requires_portable") {
                preferredMode = "portable";
                warning = error.message;
                continue;
            }
            throw error;
        }
    }
    let blob: Blob;
    try {
        if (mode === "internal") blob = await createZip([{ name: "transfer.json", data: JSON.stringify(exported.manifest) }]);
        else {
            onProgress("正在打包完整资源，完成后下载…");
            blob = await downloadCanvasTransferExport(exported.id, combined, (bytes) => onProgress(`正在接收完整包：${(bytes / 1024 ** 2).toFixed(1)} MB…`));
            // 缺少完整清单的截断流不能作为成功下载交付。
            await readCanvasTransferArchive(blob);
        }
        assertCurrentUserSession(session);
        combined.throwIfAborted();
        saveAs(blob, `${downloadName(name)}-${mode === "internal" ? "站内" : "完整"}.zip`);
        return true;
    } catch (error) {
        if (combined.aborted && !session.signal.aborted) await closeCanvasTransferExport(exported.id);
        throw error;
    }
}

export function safeTransferPath(name: string) {
    return !!name && !name.startsWith("/") && !/[\\\x00:]/.test(name) && name.split("/").every((part) => part && part !== "." && part !== "..");
}

export async function readCanvasTransferArchive(file: Blob, onProgress?: (label: string) => void): Promise<PreparedTransferArchive> {
    if (!file.size || file.size > MAX_BYTES) throw new Error("压缩包超过 20 GB 限制或内容为空");
    const listed = await listZipEntries(file, { maxEntries: 10001, maxDirectoryBytes: 16 << 20 });
    if (listed.length > 10001) throw new Error("压缩包文件数量超过限制");
    const entries = new Map<string, ZipEntry>();
    let bytes = 0;
    for (const entry of listed) {
        if (!safeTransferPath(entry.name) || entries.has(entry.name)) throw new Error("压缩包包含无效或重复路径");
        bytes += entry.size;
        if (bytes > MAX_BYTES + MAX_METADATA_BYTES) throw new Error("压缩包解压体积超过限制");
        entries.set(entry.name, entry);
    }
    const metadata = entries.get("transfer.json") || entries.get("projects.json");
    if (!metadata || metadata.size > MAX_METADATA_BYTES) throw new Error("缺少有效画布清单或清单过大");
    const raw: unknown = JSON.parse(await (await readZipEntry(file, metadata)).text());
    let manifest: TransferManifest;
    let sidecars: Map<string, Blob> | undefined;
    if (metadata.name === "projects.json") {
        const converted = await convertLegacyArchive(raw as CanvasExportFile, file, entries, onProgress);
        manifest = converted.manifest;
        sidecars = converted.sidecars;
    } else manifest = raw as TransferManifest;
    if (manifest.format !== FORMAT || manifest.schemaVersion !== 1 || !["internal", "portable"].includes(manifest.mode)) throw new Error("不支持的画布迁移格式");
    if (manifest.mode === "internal") {
        if (!manifest.ticket || !manifest.ticket.instanceId || !manifest.ticket.claim || manifest.snapshot) throw new Error("站内领取凭证无效");
    } else {
        if (!manifest.snapshot || !Array.isArray(manifest.snapshot.projects) || !Array.isArray(manifest.snapshot.assets) || !Array.isArray(manifest.snapshot.files) || manifest.ticket) throw new Error("完整包清单无效");
        for (const item of manifest.snapshot.files) {
            if (!safeTransferPath(item.path) || (entries.get(item.path)?.size ?? sidecars?.get(item.path)?.size) !== item.bytes || !/^[a-f\d]{64}$/.test(item.sha256 || "")) throw new Error(`媒体文件缺失或摘要清单无效：${item.path}`);
        }
    }
    return { file, manifest, entries, sidecars };
}

async function digest(blob: Blob) {
    return [...new Uint8Array(await crypto.subtle.digest("SHA-256", await blob.arrayBuffer()))].map((byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function convertLegacyArchive(raw: CanvasExportFile, file: Blob, entries: Map<string, ZipEntry>, onProgress?: (label: string) => void): Promise<{ manifest: TransferManifest; sidecars: Map<string, Blob> }> {
    if (raw.app !== "yingce" || ![3, 4].includes(raw.version) || !Array.isArray(raw.projects)) throw new Error("旧版画布包格式无效");
    const files: TransferFile[] = [];
    const replacements = new Map<string, string>();
    const sidecars = new Map<string, Blob>();
    for (const item of raw.projects) {
        if (!Array.isArray(item.files)) throw new Error("旧版媒体清单无效");
        for (const source of item.files) {
            if (replacements.has(source.storageKey)) continue;
            const entry = entries.get(source.path);
            if (!entry || entry.size !== source.bytes) throw new Error(`缺少媒体文件：${source.path}`);
            const id = `legacy-${files.length + 1}`;
            replacements.set(source.storageKey, id);
            const mimeType = source.mimeType || "application/octet-stream";
            onProgress?.(`正在校验旧版媒体 ${files.length + 1}…`);
            files.push({
                id,
                path: source.path,
                bytes: source.bytes,
                mimeType,
                kind: mimeType.startsWith("image/") ? "image" : mimeType.startsWith("video/") ? "video" : mimeType.startsWith("audio/") ? "audio" : "file",
                sha256: await digest(await readZipEntry(file, entry, mimeType)),
            });
        }
        for (const document of item.drawingDocuments || []) {
            const registerDrawingFile = async (path: string, mimeType: string) => {
                let saved = files.find((entry) => entry.path === path);
                if (!saved) {
                    const entry = entries.get(path);
                    if (!entry) throw new Error(`绘图缺少文件：${path}`);
                    saved = { id: `legacy-${files.length + 1}`, path, bytes: entry.size, mimeType, kind: "image", sha256: await digest(await readZipEntry(file, entry, mimeType)) };
                    files.push(saved);
                }
                return `resource:${saved.id}`;
            };
            const saved: Record<string, unknown> = { ...document, version: 2, engine: document.engine || "tldraw" };
            delete saved.previewPath;
            if (document.previewPath) saved.previewStorageKey = await registerDrawingFile(document.previewPath, "image/png");
            if (document.generationRender) {
                const { path, ...properties } = document.generationRender;
                saved.generationRender = { ...properties, storageKey: await registerDrawingFile(path, document.generationRender.mimeType) };
            }
            for (const node of item.project.nodes || []) {
                const metadata = node.metadata;
                if (node.type === "drawing" && metadata?.drawingId === document.drawingId) metadata.drawingDocument = saved as unknown as NonNullable<typeof metadata.drawingDocument>;
            }
        }
    }
    const materializeInline = async (value: unknown): Promise<unknown> => {
        if (Array.isArray(value)) {
            const result = [];
            for (const child of value) result.push(await materializeInline(child));
            return result;
        }
        if (value && typeof value === "object") {
            const result: Record<string, unknown> = {};
            for (const [key, child] of Object.entries(value)) result[key] = await materializeInline(child);
            return result;
        }
        if (typeof value === "string" && value.startsWith("data:image/")) {
            const response = await fetch(value);
            if (!response.ok) throw new Error("绘图内嵌图片无效");
            const blob = await response.blob();
            const sha256 = await digest(blob);
            let saved = files.find((entry) => entry.path === `inline/${sha256}`);
            if (!saved) {
                saved = { id: `legacy-${files.length + 1}`, path: `inline/${sha256}`, bytes: blob.size, mimeType: blob.type, kind: "image", sha256 };
                files.push(saved);
                sidecars.set(saved.path, blob);
            }
            return `/api/resources/${saved.id}/file`;
        }
        return value;
    };
    const remap = (value: unknown, field = "", drawing = false): unknown => {
        if (Array.isArray(value)) return value.map((item) => remap(item, field, drawing));
        if (value && typeof value === "object") {
            drawing = drawing || field === "drawingDocument";
            const result: Record<string, unknown> = {};
            for (const [key, child] of Object.entries(value)) {
                if (["assetId", "assetVersionId", "characterAssetId", "characterVersionId", "taskId", "taskStatus", "projectId", "folderId", "apiKey", "headers"].includes(key) && !(drawing && key === "assetId")) continue;
                result[key] = remap(child, key, drawing);
            }
            return result;
        }
        if (typeof value === "string" && ["storageKey", "content", "previewContent", "url", "dataUrl", "coverUrl", "imageUrl", "videoUrl", "audioUrl", "resourceId"].includes(field)) {
            const direct = replacements.get(value);
            const sourceId = value.match(/\/resources\/([^/?#]+)\/(?:file|thumbnail)/)?.[1];
            const id = direct || (sourceId && replacements.get(`resource:${sourceId}`));
            if (id) return field === "storageKey" ? `resource:${id}` : field === "resourceId" ? id : `/api/resources/${id}/file`;
            if (value.startsWith("blob:")) return "";
        }
        return value;
    };
    const projects: CanvasProject[] = [];
    for (const item of raw.projects) projects.push(remap(await materializeInline(item.project)) as CanvasProject);
    return { manifest: { format: FORMAT, schemaVersion: 1, mode: "portable", exportedAt: raw.exportedAt, snapshot: { projects, assets: [], files } }, sidecars };
}

export async function prepareTransferArchive(archive: PreparedTransferArchive, target: TransferTarget, requestId: string, signal?: AbortSignal) {
    const session = captureUserSession();
    const combined = signal ? AbortSignal.any([signal, session.signal]) : session.signal;
    if (target.canvasId) {
        await saveRemoteUserDataNow(target.canvasId);
        const current = useCanvasStore.getState().openProject(target.canvasId);
        if (!current?.revision) throw new Error("请先保存当前画布再导入");
        target = { ...target, revision: current.revision };
    }
    assertCurrentUserSession(session);
    const state = await prepareCanvasTransferImport(archive.manifest, target, requestId, combined);
    assertCurrentUserSession(session);
    // 本机续传缓存不可用不影响服务端会话，后续可重新选择原 ZIP。
    await archives.setItem<StoredTransferArchive>(`${session.scope}:${state.id}`, { file: archive.file, expiresAt: state.expiresAt }).catch(() => undefined);
    assertCurrentUserSession(session);
    return state;
}

export async function resumeTransferArchive(id: string): Promise<PreparedTransferArchive | null> {
    const key = `${getActiveUserScope()}:${id}`;
    const saved = await archives.getItem<StoredTransferArchive>(key);
    if (saved && Date.parse(saved.expiresAt) <= Date.now()) {
        await archives.removeItem(key);
        return null;
    }
    return saved ? readCanvasTransferArchive(saved.file) : null;
}

export async function discardTransferArchive(id: string) {
    await archives.removeItem(`${getActiveUserScope()}:${id}`);
}

export async function runCanvasTransferImport(id: string, archive: PreparedTransferArchive | null, signal: AbortSignal, progress: (label: string, state?: TransferImportStatus) => void) {
    const session = captureUserSession();
    const combined = AbortSignal.any([signal, session.signal]);
    let state = await getCanvasTransferImport(id, combined);
    if (state.status === "succeeded") return state;
    if (state.status === "failed" && state.reason === "transfer_target_conflict" && state.target.canvasId) {
        await saveRemoteUserDataNow(state.target.canvasId);
        const current = useCanvasStore.getState().openProject(state.target.canvasId);
        if (!current?.revision) throw new Error("请先保存当前画布再重试");
        state = await refreshCanvasTransferTarget(id, { ...state.target, revision: current.revision }, combined);
    }
    const completed = new Set(state.completedFiles);
    for (const file of state.files) {
        combined.throwIfAborted();
        if (completed.has(file.id)) continue;
        if (!archive) throw new Error("请重新选择原 ZIP 文件以继续上传剩余媒体");
        const entry = archive.entries.get(file.path);
        const sidecar = archive.sidecars?.get(file.path);
        if (!sidecar && (!entry || entry.size !== file.bytes)) throw new Error(`压缩包缺少文件：${file.path}`);
        const blob = sidecar || (await readZipEntry(archive.file, entry!, file.mimeType));
        state = await uploadCanvasTransferFile(id, file.id, blob, combined, (bytes) => progress(`正在上传素材 ${completed.size + 1}/${state.files.length}：${(bytes / 1024 ** 2).toFixed(1)} MB…`));
        completed.add(file.id);
        progress(`已读取素材 ${completed.size}/${state.files.length}`, state);
    }
    progress("正在保存资产和画布…", state);
    state = await commitCanvasTransferImport(id, combined);
    assertCurrentUserSession(session);
    await archives.removeItem(`${session.scope}:${id}`);
    return state;
}

export async function applyCanvasTransferResult(state: TransferImportStatus) {
    const session = captureUserSession();
    if (!state.result) throw new Error("缺少已提交的导入结果");
    for (const project of state.result.projects) {
        assertCurrentUserSession(session);
        await refreshCanvasAfterAgent(project.id, "sync");
        assertCurrentUserSession(session);
    }
    assertCurrentUserSession(session);
    const assets = useAssetStore.getState().assets;
    const byID = new Map(assets.map((asset) => [asset.id, asset]));
    for (const asset of state.result.assets) byID.set(asset.id, asset);
    useAssetStore.setState({ assets: [...byID.values()] });
    await appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
}
