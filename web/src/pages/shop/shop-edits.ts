import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { useShopWorkspace } from "./shop-context";
import { imageWorkspace } from "@/lib/commerce-workspace";

import { createClientUUID } from "@/lib/client-id";
import { localForageStorageForScope, saveRequiredLocalItem } from "@/lib/localforage-storage";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { systemModelQuoteRequest } from "@/lib/model-pricing";
import { getActiveUserScope } from "@/lib/user-scope";
import { quoteModel } from "@/services/api/logical-models";
import { resourceIdFromStorageKey, resourceVariantUrl, uploadResourceFile } from "@/services/api/resources";
import { appQueryClient } from "@/lib/query-client";
import { flushAssetStorePersistence, useAssetStore, type Asset } from "@/stores/use-asset-store";
import { loadAssetLibraryPage, loadAssetsForUse, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { listGenerationTasks, retryGenerationTask, subscribeGenerationTasks, type GenerationTask } from "@/services/api/task-center";
import { createWorkbenchTask } from "@/services/api/workbench";
import { materializeGenerationTaskAssets } from "@/services/project-asset-sync";
import { cacheGenerationTasks, getCachedGenerationTasks, loadCachedGenerationTasks } from "@/services/generation-task-cache";
import { logicalModelIDForConfig, modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { submitCommerceTaskWhenSlotAvailable } from "@/pages/ecommerce/generation-slot";
import { mergeCommerceTask } from "@/pages/ecommerce/task-state";
import { outputResourceId } from "@/pages/ecommerce/tryon/tryon-runtime";
import { commerceImageParameters } from "@/pages/ecommerce/workflow";
import { deleteEcommerceProjects, getEcommerceProject, listEcommerceProjects, projectDraft, retryEcommerceExecution, saveEcommerceProject, type EcommerceBatchExecutionRequest, type EcommerceProject } from "@/services/api/ecommerce";
import { isTerminalDetailRequestError, retryStoredDetailRequest, sendDetailRequest } from "./detail-outbox";
import { ApiError } from "@/services/api/request";

/**
 * 电商模式里不属于批量换装的出图：对话生图，以及对照台里的局部重绘、智能重绘、高清放大、图片抠图；
 * 裁剪和加噪点在本机完成，结果上传后同样记成一条。任务在服务端，本机只记任务编号与回填信息。
 */

export type ShopEditKind = "chat" | "inpaint" | "repaint" | "upscale" | "cutout" | "crop" | "noise" | "upload";

export const SHOP_EDIT_LABEL: Record<ShopEditKind, string> = {
    chat: "对话生图",
    inpaint: "局部重绘",
    repaint: "智能重绘",
    upscale: "高清放大",
    cutout: "图片抠图",
    crop: "裁剪",
    noise: "加噪点",
    upload: "本地上传",
};

export type ShopEditRecord = {
    workspace?: string;
    id: string;
    /** 同一次提交的多张共用一个 group。 */
    group: string;
    index: number;
    kind: ShopEditKind;
    createdAt: string;
    /** 用户写的话：卡片上展示，「重新编辑」回填到输入框。 */
    text: string;
    prompt: string;
    model: string;
    modelLabel: string;
    ratio: string;
    resolution: string;
    /** 「重新编辑」回填的参考图。 */
    references: string[];
    /** 实际提交给模型的参考图（局部重绘含标注图）。 */
    submitRefs: string[];
    /** 原图：对照台按 O 查看。 */
    baseResourceId?: string;
    /** 本机加工直接得到的成片。 */
    resourceId?: string;
    taskId?: string;
    projectId?: string;
    canvasProjectId?: string;
    executionRequest?: EcommerceBatchExecutionRequest;
    state: "waiting" | "submitting" | "submitted" | "done" | "failed";
    error?: string;
    width?: number;
    height?: number;
};

type EditState = { scope: string; records: ShopEditRecord[]; removed: Set<string>; tasks: Record<string, GenerationTask>; loaded: boolean };

const KEY = "shop-edit-records";
const REMOVED_KEY = "shop-edit-removed";
const MAX_RECORDS = 400;
let state: EditState = { scope: "", records: [], removed: new Set(), tasks: {}, loaded: false };
const DELETED_KEY = "shop-edit-deleted:";
const FULL_SYNC_COOLDOWN_MS = 15_000;
const lastFullSyncAt = new Map<string, number>();
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((listener) => listener());
const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
};

function importedRemovalIds(scope: string): string[] {
    try {
        const raw = window.localStorage.getItem(DELETED_KEY + scope);
        const ids: unknown = raw ? JSON.parse(raw) : [];
        return Array.isArray(ids) ? ids.filter((id): id is string => typeof id === "string" && id.length > 0) : [];
    } catch {
        return [];
    }
}

function save(scope: string) {
    if (state.scope !== scope) return;
    return Promise.resolve(localForageStorageForScope(scope).setItem(KEY, JSON.stringify(state.records.slice(0, MAX_RECORDS))));
}

function setRecords(scope: string, updater: (records: ShopEditRecord[]) => ShopEditRecord[]) {
    if (state.scope !== scope) return;
    const next = updater(state.records);
    if (next === state.records) return;
    state = { ...state, records: next };
    emit();
    void save(scope)?.catch(() => undefined);
}

function patchRecord(scope: string, id: string, patch: Partial<ShopEditRecord>) {
    setRecords(scope, (records) => records.map((record) => (record.id === id ? { ...record, ...patch } : record)));
}

async function load(scope: string) {
    if (state.scope === scope) return;
    state = { scope, records: [], removed: new Set(), tasks: Object.fromEntries(getCachedGenerationTasks(scope).map((task) => [task.id, task])), loaded: false };
    emit();
    let records: ShopEditRecord[] = [];
    try {
        const storage = localForageStorageForScope(scope);
        const [raw, cached, hidden] = await Promise.all([storage.getItem(KEY), loadCachedGenerationTasks(scope), storage.getItem(REMOVED_KEY)]);
        if (state.scope !== scope) return;
        const removed = new Set<string>([...(hidden ? JSON.parse(hidden) : []), ...importedRemovalIds(scope)]);
        state = { ...state, removed, tasks: { ...Object.fromEntries(cached.map((task) => [task.id, task])), ...state.tasks } };
        const parsed = raw ? (JSON.parse(String(raw)) as ShopEditRecord[]) : [];
        records = Array.isArray(parsed) ? parsed.filter((record) => record && typeof record.id === "string" && record.kind in SHOP_EDIT_LABEL && !removed.has(record.id)) : [];
    } catch {
        records = [];
    }
    if (state.scope !== scope) return;
    // 页面关闭时还没拿到任务编号的张：无法确认是否已创建，标记失败让用户手动重试，避免重复扣费。
    records = records.map((record) =>
        (record.state === "waiting" || record.state === "submitting") && !record.taskId && !record.projectId && !record.executionRequest ? { ...record, state: "failed", error: "旧任务提交回执未确认，请查看历史记录后重试" } : record,
    );
    state = { ...state, records, loaded: true };
    emit();
    void reconcilePersistedTasks(scope, records);
}

/**
 * 页面关闭或项目接口短暂失败时，批量执行可能已经创建任务，但本地记录还没有拿到 taskId。
 * 按项目 ID补查服务端任务，避免这种记录永久停留在 waiting/submitting。
 */
async function reconcilePersistedTasks(scope: string, records: ShopEditRecord[]) {
    const projectIds = [...new Set(records.filter((record) => !record.taskId && record.projectId && record.state !== "failed").map((record) => record.projectId as string))];
    for (const projectId of projectIds) {
        if (state.scope !== scope || getActiveUserScope() !== scope) return;
        let tasks: GenerationTask[];
        try {
            tasks = await listGenerationTasks(100, { projectId, activeOnly: false });
        } catch {
            continue;
        }
        if (!tasks.length || state.scope !== scope) continue;

        const matched: GenerationTask[] = [];
        setRecords(scope, (current) => {
            const available = tasks.filter((task) => !current.some((record) => record.taskId === task.id));
            return current.map((record) => {
                if (record.projectId !== projectId || record.taskId || record.state === "failed") return record;
                const exact = available.find((task) => task.prompt === record.prompt);
                const task = exact || (available.length === 1 ? available[0] : undefined);
                if (!task) return record;
                const index = available.indexOf(task);
                if (index >= 0) available.splice(index, 1);
                matched.push(task);
                return { ...record, taskId: task.id, state: "submitted", error: undefined };
            });
        });
        matched.forEach((task) => setTask(scope, task));
    }
}

const materializing = new Set<string>();

function setTask(scope: string, task: GenerationTask) {
    if (state.scope !== scope || getActiveUserScope() !== scope) return;
    if (state.tasks[task.id] && state.tasks[task.id].updatedAt > task.updatedAt) return;
    const merged = mergeCommerceTask(task, state.tasks[task.id]);
    if (merged === state.tasks[task.id]) return;
    state = { ...state, tasks: { ...state.tasks, [task.id]: merged } };
    cacheGenerationTasks([merged], scope);
    emit();
    // 成片登记进资产库（与换装一致），素材库与作品页都能看到。
    if (merged.status === "succeeded" && !merged.outputs?.some((output) => output.materializedAssetId) && !materializing.has(task.id)) {
        materializing.add(task.id);
        void materializeGenerationTaskAssets(merged)
            .then((ready) => setTask(scope, ready))
            .catch(() => materializing.delete(task.id));
    }
}

/** 一条记录当前的成片资源；没有成片时为空串。 */
export function shopEditOutput(record: ShopEditRecord, tasks: Record<string, GenerationTask>) {
    if (record.resourceId) return record.resourceId;
    return record.taskId ? outputResourceId(tasks[record.taskId]) : "";
}

export function useShopEdits(scope: string, canvasProjectId?: string, watchedEditIds?: ReadonlySet<string>, active = true) {
    const pageWorkspace = useShopWorkspace();
    const workspace = canvasProjectId ? `canvas:${canvasProjectId}` : pageWorkspace;
    const snapshot = useSyncExternalStore(subscribe, () => state);
    useEffect(() => {
        if (scope) void load(scope);
    }, [scope]);
    const records = useMemo(
        () => (snapshot.scope === scope ? snapshot.records.filter((record) => workspace === "works" || imageWorkspace(record) === workspace || Boolean(canvasProjectId && watchedEditIds?.has(record.id))) : []),
        [snapshot, scope, workspace, canvasProjectId, watchedEditIds],
    );
    const tasks = snapshot.scope === scope ? snapshot.tasks : {};
    // 画布优先恢复本项目；完成结果直接展示，并与进行中任务一起在后台校准。
    const watchIds = useMemo(
        () =>
            records
                .filter((record) => (!canvasProjectId || record.canvasProjectId === canvasProjectId || watchedEditIds?.has(record.id)) && record.taskId)
                .sort((a, b) => Number(["succeeded", "failed", "cancelled"].includes(tasks[a.taskId!]?.status || "")) - Number(["succeeded", "failed", "cancelled"].includes(tasks[b.taskId!]?.status || "")))
                .map((record) => record.taskId as string)
                .slice(0, 80),
        [canvasProjectId, records, tasks, watchedEditIds],
    );
    const key = watchIds.join("|");
    useEffect(() => {
        if (!watchIds.length) return;
        return subscribeGenerationTasks(watchIds, (task) => setTask(scope, task));
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [key, scope]);
    // 明确失败(4xx)的记录不自动重提，等待用户手动点击重试；仅自动恢复回执不确定的待提交分组。
    const restoreKey = useMemo(() => {
        const groups = new Set<string>();
        for (const record of records) {
            if (!record.projectId && record.executionRequest && record.state !== "failed") {
                groups.add(record.group);
            }
        }
        return [...groups].join("|");
    }, [records]);
    // 只有仍有服务端待分配 taskId 的进行中项目才需要短间隔按项目轮询，空闲时不再全量拉取列表。
    const activeProjectKey = useMemo(() => {
        const ids = new Set<string>();
        for (const record of records) {
            if (record.projectId && !record.taskId && record.state !== "failed" && record.state !== "done") {
                ids.add(record.projectId);
            }
        }
        return [...ids].sort().join("|");
    }, [records]);
    useEffect(() => {
        if (!active || !snapshot.loaded || snapshot.scope !== scope) return;
        void restoreShopExecutions(scope, false);
        const onVisible = () => {
            if (document.visibilityState === "visible") void restoreShopExecutions(scope, false);
        };
        document.addEventListener("visibilitychange", onVisible);
        return () => document.removeEventListener("visibilitychange", onVisible);
    }, [active, scope, snapshot.loaded]);
    useEffect(() => {
        if (!active || !snapshot.loaded || snapshot.scope !== scope || !activeProjectKey) return;
        const projectIds = activeProjectKey.split("|").filter(Boolean);
        const pollActive = () => {
            if (document.visibilityState === "hidden") return;
            void pollActiveShopExecutions(scope, projectIds);
        };
        const timer = window.setInterval(pollActive, 3000);
        return () => window.clearInterval(timer);
    }, [active, activeProjectKey, scope, snapshot.loaded]);
    useEffect(() => {
        if (!restoreKey) return;
        const seen = new Set<string>();
        for (const record of records) {
            if (!record.projectId && record.executionRequest && record.state !== "failed" && !seen.has(record.group)) {
                seen.add(record.group);
                void resumeShopExecution(scope, record.group);
            }
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [scope, restoreKey]);
    return { records, tasks, loaded: snapshot.scope === scope && snapshot.loaded };
}

// 移除队列串行保存同一批次的隐藏记录和服务端版本，避免后一次写入覆盖前一次。
let removalQueue: Promise<unknown> = Promise.resolve();
export function removeShopEdit(scope: string, ids: string | string[]) {
    const update = removalQueue.then(async () => {
        if (state.scope !== scope || getActiveUserScope() !== scope) throw new Error("账号已切换，请重新打开生图记录");
        const idSet = new Set(typeof ids === "string" ? [ids] : ids);
        const projects = new Set<string>();
        for (const record of state.records) {
            if (idSet.has(record.id) && record.projectId) projects.add(record.projectId);
        }
        const removed = new Set([...state.removed, ...idSet]);
        await saveRequiredLocalItem(scope, REMOVED_KEY, JSON.stringify([...removed]));
        if (state.scope !== scope || getActiveUserScope() !== scope) return false;
        state = { ...state, removed };
        setRecords(scope, (records) => records.filter((record) => !removed.has(record.id)));
        return syncShopEditRemovals(scope, projects, removed);
    });
    removalQueue = update.catch(() => undefined);
    return update;
}

// 返回 false 表示本机已隐藏，但其他设备仍可能显示该记录。
async function syncShopEditRemovals(scope: string, projects: Set<string>, removed: Set<string>) {
    const empty: string[] = [];
    let synced = true;
    for (const id of projects) {
        for (let attempt = 0; attempt < 2; attempt++) {
            if (getActiveUserScope() !== scope) return false;
            try {
                const project = await getEcommerceProject(id);
                if (getActiveUserScope() !== scope) return false;
                const draft = projectDraft(project);
                const run = draft.execution;
                if (run?.kind !== "shop-edit" || !Array.isArray(run.clientState)) {
                    synced = false;
                    break;
                }
                const remaining = (run.clientState as ShopEditRecord[]).filter((record) => !removed.has(record.id));
                if (!remaining.length) empty.push(id);
                else if (remaining.length !== run.clientState.length) {
                    await saveEcommerceProject(project, { ...draft, execution: { ...run, clientState: remaining } }, null);
                }
                break;
            } catch (error) {
                if (error instanceof ApiError && error.status === 404) break;
                if (attempt === 0 && error instanceof ApiError && error.status === 409) continue;
                synced = false;
                break;
            }
        }
    }
    if (empty.length) {
        if (getActiveUserScope() !== scope) return false;
        try {
            const result = await deleteEcommerceProjects({ ids: empty, expectedTotal: empty.length });
            if (result.deleted !== empty.length) synced = false;
        } catch {
            synced = false;
        }
    }
    return synced;
}

// ---------- 提交 ----------

export type ShopRunContext = { scope: string; config: AiConfig };

export type ShopEditSpec = {
    kind: ShopEditKind;
    text: string;
    prompt: string;
    references: string[];
    submitRefs: string[];
    baseResourceId?: string;
    width?: number;
    height?: number;
};

export function nearestRatio(width: number | undefined, height: number | undefined, values: string[], fallback: string) {
    if (!width || !height) return fallback;
    const target = width / height;
    let best = fallback;
    let bestDiff = Infinity;
    for (const value of values) {
        const match = /^(\d+(?:\.\d+)?)\s*[:x×]\s*(\d+(?:\.\d+)?)$/i.exec(value);
        if (!match) continue;
        const diff = Math.abs(Math.log(Number(match[1]) / Number(match[2]) / target));
        if (diff < bestDiff) {
            bestDiff = diff;
            best = value;
        }
    }
    return best;
}

/** 按模型支持的比例换算：有原图时跟随原图比例，否则用选中的比例。 */
export function editSize(config: AiConfig, model: string, ratio: string, width?: number, height?: number) {
    const profile = modelCapabilityConfigFor(config, model).image;
    const values = profile?.size.values.length ? profile.size.values : [profile?.size.default || "1:1"];
    if (width && height)
        return nearestRatio(
            width,
            height,
            values.filter((value) => value !== "auto"),
            values.includes("auto") ? "auto" : values[0],
        );
    if (ratio && values.includes(ratio)) return ratio;
    return profile?.size.default || values[0];
}

const running = new Set<string>();

async function pump(ctx: ShopRunContext) {
    const { scope } = ctx;
    if (running.has(scope)) return;
    running.add(scope);
    try {
        for (;;) {
            if (state.scope !== scope) break;
            // 先提交的在前：记录按时间倒序存放，从末尾找最早的等待项。
            const next = [...state.records].reverse().find((record) => record.state === "waiting" && !record.projectId && !record.executionRequest);
            if (!next) break;
            const profile = modelCapabilityConfigFor(ctx.config, next.model).image;
            if (!profile) {
                patchRecord(scope, next.id, { state: "failed", error: "这张使用的图片模型已不可用，请换一个模型后重试" });
                continue;
            }
            if (next.submitRefs.length > Math.min(20, profile.references.maxImages || 0)) {
                patchRecord(scope, next.id, { state: "failed", error: `当前图片模型最多接收 ${profile.references.maxImages || 0} 张参考图，这张需要 ${next.submitRefs.length} 张，请换用支持多图参考的模型` });
                continue;
            }
            const parameters = commerceImageParameters(profile, next.ratio, next.resolution);
            const logicalModelId = logicalModelIDForConfig({ ...ctx.config, model: next.model });
            const max = profile.references.promptMaxChars;
            patchRecord(scope, next.id, { state: "submitting", error: undefined });
            try {
                const task = await submitCommerceTaskWhenSlotAvailable({
                    activeLimit: () => useUserStore.getState().runtimeLimits.activeTaskLimit,
                    listActive: (limit) => listGenerationTasks(limit, { activeOnly: true }),
                    assertCurrent: () => {
                        if (getActiveUserScope() !== scope) throw new DOMException("账号已切换", "AbortError");
                    },
                    onWaiting: () => undefined,
                    submit: () =>
                        createWorkbenchTask({
                            kind: "image",
                            prompt: max && next.prompt.length > max ? next.prompt.slice(0, max) : next.prompt,
                            model: modelOptionName(next.model),
                            ...(logicalModelId ? { logicalModelId } : { channelId: resolveModelChannel(ctx.config, next.model).id }),
                            parameters,
                            references: next.submitRefs.map((resourceId) => ({ resourceId, kind: "image" as const, role: "reference" as const })),
                        }),
                });
                patchRecord(scope, next.id, { state: "submitted", taskId: task.id });
                setTask(scope, task);
            } catch (cause) {
                if (cause instanceof DOMException && cause.name === "AbortError") {
                    patchRecord(scope, next.id, { state: "waiting" });
                    break;
                }
                const message = cause instanceof Error && cause.message ? cause.message : "提交失败";
                patchRecord(scope, next.id, { state: "failed", error: message });
                // 余额不足、权限或模型问题会让同批后面的张都失败：同组剩下的一并停下，不连续扣费。
                setRecords(scope, (records) => records.map((record) => (record.group === next.group && record.state === "waiting" ? { ...record, state: "failed", error: `同批前一张提交失败：${message}` } : record)));
            }
        }
    } finally {
        running.delete(scope);
    }
}

const submittingGroups = new Set<string>();
const restoringGroups = new Set<string>();
const pollingActiveGroups = new Set<string>();

function shopEditRecordSame(a: ShopEditRecord, b: ShopEditRecord) {
    return a.id === b.id && a.projectId === b.projectId && a.taskId === b.taskId && a.state === b.state && a.error === b.error;
}

function adoptShopExecutions(scope: string, projects: EcommerceProject[]) {
    if (state.scope !== scope || getActiveUserScope() !== scope || !projects.length) return;
    const hidden = state.removed;
    setRecords(scope, (current) => {
        let next: ShopEditRecord[] | null = null;
        const list = () => {
            if (!next) next = [...current];
            return next;
        };
        for (const project of projects) {
            const run = projectDraft(project).execution;
            if (run?.kind !== "shop-edit" || !Array.isArray(run.clientState)) continue;
            const sources = run.clientState as ShopEditRecord[];
            for (const source of sources) {
                if (!source?.id || hidden.has(source.id)) continue;
                const job = run.jobs?.find((item) => item.key === source.id);
                const working = next ?? current;
                const position = working.findIndex((item) => item.id === source.id);
                const existing = position >= 0 ? working[position] : source;
                const record: ShopEditRecord = {
                    ...existing,
                    projectId: project.id,
                    taskId: job?.taskId || existing.taskId,
                    state: job?.taskId ? "submitted" : run.status === "failed" ? "failed" : "waiting",
                    error: job?.taskId ? undefined : run.error,
                };
                if (position >= 0) {
                    if (!shopEditRecordSame(working[position], record)) {
                        list()[position] = record;
                    }
                } else {
                    list().unshift(record);
                }
            }
        }
        return next ?? current;
    });
}

function adoptShopExecution(scope: string, project: EcommerceProject) {
    adoptShopExecutions(scope, [project]);
}

async function restoreShopExecutions(scope: string, force = true) {
    if (restoringGroups.has(scope) || getActiveUserScope() !== scope) return;
    const now = Date.now();
    if (!force && now - (lastFullSyncAt.get(scope) || 0) < FULL_SYNC_COOLDOWN_MS) return;
    restoringGroups.add(scope);
    try {
        const projects = await listEcommerceProjects();
        if (getActiveUserScope() !== scope) return;
        lastFullSyncAt.set(scope, Date.now());
        adoptShopExecutions(scope, projects);
    } catch {
        /* Keep existing cards while offline. */
    } finally {
        restoringGroups.delete(scope);
    }
}

function shopSubmissionFailed(scope: string, group: string, error: unknown) {
    const text = error instanceof Error ? error.message : "提交未完成，输入已保留";
    setRecords(scope, (list) => list.map((record) => (record.group === group && !record.projectId ? { ...record, state: isTerminalDetailRequestError(error) ? "failed" : "submitting", error: text } : record)));
}

// 历史记录保留输入供手动重试，只有仍在发件箱里的请求可以自动重放。
async function resumeShopExecution(scope: string, group: string) {
    if (submittingGroups.has(group) || getActiveUserScope() !== scope) return;
    submittingGroups.add(group);
    try {
        const project = await retryStoredDetailRequest(scope, group);
        if (project) adoptShopExecution(scope, project);
        else setRecords(scope, (list) => list.map((record) => (record.group === group && !record.projectId && record.state !== "failed" ? { ...record, state: "failed", error: "提交回执已失效，请核对历史记录后手动重试" } : record)));
    } catch (error) {
        shopSubmissionFailed(scope, group, error);
    } finally {
        submittingGroups.delete(group);
    }
}

async function pollActiveShopExecutions(scope: string, projectIds: string[]) {
    if (!projectIds.length || pollingActiveGroups.has(scope) || getActiveUserScope() !== scope) return;
    pollingActiveGroups.add(scope);
    try {
        const settled = await Promise.allSettled(projectIds.map((id) => getEcommerceProject(id)));
        if (getActiveUserScope() !== scope) return;
        const projects = settled.filter((item): item is PromiseFulfilledResult<EcommerceProject> => item.status === "fulfilled").map((item) => item.value);
        if (projects.length) adoptShopExecutions(scope, projects);
    } finally {
        pollingActiveGroups.delete(scope);
    }
}

async function submitShopExecution(ctx: ShopRunContext, records: ShopEditRecord[]) {
    const group = records[0]?.group;
    if (!group || submittingGroups.has(group) || getActiveUserScope() !== ctx.scope) return;
    submittingGroups.add(group);
    try {
        let request = records[0].executionRequest;
        if (!request) {
            request = {
                id: group,
                kind: "shop-edit",
                title: records[0].text.slice(0, 40) || SHOP_EDIT_LABEL[records[0].kind],
                clientState: records,
                jobs: records.map((record) => {
                    const profile = modelCapabilityConfigFor(ctx.config, record.model).image;
                    if (!profile) throw new Error("图片模型不可用");
                    const logicalModelId = logicalModelIDForConfig({ ...ctx.config, model: record.model });
                    return {
                        key: record.id,
                        request: {
                            kind: "image",
                            model: modelOptionName(record.model),
                            ...(logicalModelId ? { logicalModelId } : { channelId: resolveModelChannel(ctx.config, record.model).id }),
                            prompt: profile.references.promptMaxChars ? record.prompt.slice(0, profile.references.promptMaxChars) : record.prompt,
                            parameters: commerceImageParameters(profile, record.ratio, record.resolution),
                            references: record.submitRefs.map((resourceId) => ({ resourceId, kind: "image", role: "reference" })),
                        },
                    };
                }),
            };
            setRecords(ctx.scope, (list) => list.map((record) => (record.group === group ? { ...record, executionRequest: request, state: "submitting" } : record)));
            await save(ctx.scope);
        }
        const project = await sendDetailRequest(ctx.scope, request);
        adoptShopExecution(ctx.scope, project);
    } catch (error) {
        shopSubmissionFailed(ctx.scope, group, error);
    } finally {
        submittingGroups.delete(group);
    }
}

/** 立即显示记录，再将完整一批保存到服务器；后续执行不依赖页面。 */
export function submitShopEdits(ctx: ShopRunContext, options: { model: string; modelLabel: string; ratio: string; resolution: string; canvasProjectId?: string; workspace?: string }, specs: ShopEditSpec[]) {
    const group = createClientUUID();
    const createdAt = new Date().toISOString();
    const records: ShopEditRecord[] = specs.map((spec, index) => ({
        id: createClientUUID(),
        group,
        index,
        createdAt,
        model: options.model,
        modelLabel: options.modelLabel,
        canvasProjectId: options.canvasProjectId,
        workspace: options.workspace || "image",
        ratio: editSize(ctx.config, options.model, options.ratio, spec.width, spec.height),
        resolution: options.resolution,
        state: "waiting",
        ...spec,
    }));
    setRecords(ctx.scope, (list) => [...[...records].reverse(), ...list]);
    void submitShopExecution(ctx, records);
    return records;
}

export async function retryShopEdit(ctx: ShopRunContext, id: string) {
    const record = state.records.find((item) => item.id === id);
    if (record?.taskId) {
        const task = await retryGenerationTask(record.taskId);
        patchRecord(ctx.scope, id, { state: "submitted", error: undefined });
        setTask(ctx.scope, task);
        return;
    }
    if (record?.projectId) {
        const project = await retryEcommerceExecution(record.projectId);
        adoptShopExecution(ctx.scope, project);
        return;
    }
    if (record?.executionRequest) {
        setRecords(ctx.scope, (list) => list.map((item) => (item.group === record.group ? { ...item, state: "submitting", error: undefined } : item)));
        await submitShopExecution(
            ctx,
            state.records.filter((item) => item.group === record.group),
        );
        return;
    }
    patchRecord(ctx.scope, id, { state: "waiting", taskId: undefined, error: undefined });
    void pump(ctx);
}

/** 本机加工（裁剪、加噪点）：上传成片后记成一条已完成的记录。 */
export async function addLocalShopEdit(scope: string, kind: "crop" | "noise", blob: Blob, source: { baseResourceId: string; text: string; width: number; height: number; modelLabel?: string }) {
    const resource = await uploadResourceFile(blob, "image", { fileName: `${kind}-${Date.now()}.png` });
    const record: ShopEditRecord = {
        id: createClientUUID(),
        group: createClientUUID(),
        index: 0,
        kind,
        createdAt: new Date().toISOString(),
        text: source.text,
        prompt: "",
        model: "",
        modelLabel: source.modelLabel || "本机加工",
        ratio: `${source.width}:${source.height}`,
        resolution: "",
        references: [source.baseResourceId],
        submitRefs: [],
        baseResourceId: source.baseResourceId,
        resourceId: resource.id,
        state: "done",
        width: source.width,
        height: source.height,
    };
    setRecords(scope, (list) => [record, ...list]);
    return record;
}

async function localImageSize(file: Blob) {
    try {
        const bitmap = await createImageBitmap(file);
        const size = { width: bitmap.width, height: bitmap.height };
        bitmap.close();
        return size.width > 0 && size.height > 0 ? size : null;
    } catch {
        return null;
    }
}

/** 本地上传 / 粘贴的图片记成一条「本地上传」记录，供对照台和作品区直接使用。 */
export async function addUploadedShopImage(scope: string, file: File) {
    const [resource, size] = await Promise.all([uploadResourceFile(file, "image", { fileName: file.name || `pasted-${Date.now()}.png` }), localImageSize(file)]);
    const record: ShopEditRecord = {
        id: createClientUUID(),
        group: createClientUUID(),
        index: 0,
        kind: "upload",
        createdAt: new Date().toISOString(),
        text: file.name || "粘贴图片",
        prompt: "",
        model: "",
        modelLabel: "本地上传",
        ratio: size ? `${size.width}:${size.height}` : "",
        resolution: "",
        references: [],
        submitRefs: [],
        resourceId: resource.id,
        state: "done",
        ...(size ? { width: size.width, height: size.height } : {}),
    };
    setRecords(scope, (list) => [record, ...list]);
    return record;
}

// ---------- 对话生图草稿 ----------

export type ChatRef = { id: string; resourceId: string; previewUrl: string; name: string; error?: string };
export type ChatDraft = { text: string; refs: ChatRef[]; count: number };

const CHAT_KEY = "shop-chat-draft:";
const chats = new Map<string, ChatDraft>();
function currentChat(draftKey = getActiveUserScope()) {
    const scope = draftKey;
    if (chats.has(scope)) return chats.get(scope)!;
    let chat: ChatDraft = { text: "", refs: [], count: 1 };
    try {
        const saved = JSON.parse(window.localStorage.getItem(CHAT_KEY + scope) || "null") as ChatDraft | null;
        if (saved && typeof saved.text === "string")
            chat = { text: saved.text, count: Math.max(1, Math.min(8, Number(saved.count) || 1)), refs: (saved.refs || []).filter((ref) => ref.resourceId).map((ref) => ({ ...ref, previewUrl: resourceVariantUrl(ref.resourceId, "thumbnail") })) };
    } catch {
        /* A stored draft must never cross account boundaries. */
    }
    chats.set(scope, chat);
    return chat;
}
const chatListeners = new Set<() => void>();

function revokeBlobUrl(url: string | undefined) {
    if (url && url.startsWith("blob:")) {
        try {
            URL.revokeObjectURL(url);
        } catch {
            // 忽略非浏览器环境或已释放地址。
        }
    }
}

export function updateChatDraft(updater: (draft: ChatDraft) => ChatDraft, draftKey = getActiveUserScope()) {
    const previous = currentChat(draftKey);
    const chat = updater(previous);
    const keptUrls = new Set(chat.refs.map((ref) => ref.previewUrl));
    for (const ref of previous.refs) {
        if (!keptUrls.has(ref.previewUrl)) revokeBlobUrl(ref.previewUrl);
    }
    chats.set(draftKey, chat);
    try {
        window.localStorage.setItem(CHAT_KEY + draftKey, JSON.stringify({ ...chat, refs: chat.refs.filter((ref) => ref.resourceId) }));
    } catch {
        // 存储不可用时只在内存里保留。
    }
    chatListeners.forEach((listener) => listener());
}

export function useChatDraft(draftKey = getActiveUserScope()) {
    return useSyncExternalStore(
        (listener) => {
            chatListeners.add(listener);
            return () => chatListeners.delete(listener);
        },
        () => currentChat(draftKey),
    );
}

export const CHAT_MAX_REFS = 6;

export function addChatResources(picked: Array<{ resourceId: string; name?: string }>, draftKey = getActiveUserScope()) {
    updateChatDraft((draft) => {
        const room = Math.max(0, CHAT_MAX_REFS - draft.refs.length);
        const next = picked
            .filter((item) => item.resourceId && !draft.refs.some((ref) => ref.resourceId === item.resourceId))
            .slice(0, room)
            .map((item) => ({ id: createClientUUID(), resourceId: item.resourceId, name: item.name || "参考图", previewUrl: resourceVariantUrl(item.resourceId, "thumbnail") }));
        return { ...draft, refs: [...draft.refs, ...next] };
    }, draftKey);
}

export async function addChatFiles(files: File[], draftKey = getActiveUserScope()) {
    const scope = getActiveUserScope();
    const room = Math.max(0, CHAT_MAX_REFS - currentChat(draftKey).refs.length);
    const images = files.filter((file) => file.type.startsWith("image/")).slice(0, room);
    await Promise.all(
        images.map(async (file) => {
            const id = createClientUUID();
            const previewUrl = URL.createObjectURL(file);
            updateChatDraft((draft) => ({ ...draft, refs: [...draft.refs, { id, resourceId: "", previewUrl, name: file.name }] }), draftKey);
            try {
                const resource = await uploadResourceFile(file, "image");
                if (getActiveUserScope() !== scope) {
                    revokeBlobUrl(previewUrl);
                    return;
                }
                const stillPresent = currentChat(draftKey).refs.some((ref) => ref.id === id);
                if (!stillPresent) {
                    revokeBlobUrl(previewUrl);
                    return;
                }
                updateChatDraft(
                    (draft) => ({
                        ...draft,
                        refs: draft.refs.map((ref) => (ref.id === id ? { ...ref, resourceId: resource.id, previewUrl: resourceVariantUrl(resource.id, "thumbnail") } : ref)),
                    }),
                    draftKey,
                );
            } catch (cause) {
                if (getActiveUserScope() !== scope) {
                    revokeBlobUrl(previewUrl);
                    return;
                }
                updateChatDraft((draft) => ({ ...draft, refs: draft.refs.map((ref) => (ref.id === id ? { ...ref, error: cause instanceof Error ? cause.message : "上传失败" } : ref)) }), draftKey);
            }
        }),
    );
    return files.length - images.length;
}

export function removeChatRef(id: string, draftKey = getActiveUserScope()) {
    updateChatDraft((draft) => ({ ...draft, refs: draft.refs.filter((ref) => ref.id !== id) }), draftKey);
}

// ---------- 报价 ----------

/** 单张图片的服务端报价（积分）。null 表示暂时无法报价。 */
export function useImageQuote(config: AiConfig, model: string, size: string, resolution: string, refs: number) {
    const request = useMemo(
        () =>
            systemModelQuoteRequest(config, model, "image", {
                capability: "image",
                input: { textCount: 1, imageCount: refs, referenceImageCount: refs, videoCount: 0, audioCount: 0, characterCount: 0 },
                imageSize: size,
                options: { size, imageResolution: resolution, count: 1 },
            }),
        [config, model, refs, resolution, size],
    );
    const requestKey = JSON.stringify(request) || "";
    const [quote, setQuote] = useState<{ requestKey: string; value: number | null; loading: boolean }>({ requestKey: "", value: null, loading: false });
    useEffect(() => {
        if (!request) {
            setQuote({ requestKey, value: null, loading: false });
            return;
        }
        const controller = new AbortController();
        setQuote({ requestKey, value: null, loading: true });
        const timer = window.setTimeout(() => {
            void quoteModel(request, controller.signal)
                .then((result) => !controller.signal.aborted && setQuote({ requestKey, value: result.quote.amountMicrocredits / 1_000_000, loading: false }))
                .catch(() => !controller.signal.aborted && setQuote({ requestKey, value: null, loading: false }));
        }, 250);
        return () => {
            controller.abort();
            window.clearTimeout(timer);
        };
    }, [request, requestKey]);
    return quote.requestKey === requestKey ? quote : { value: null, loading: Boolean(request) };
}

// ---------- 收藏 ----------

/**
 * 收藏记在服务端：给这张图在资产库里的那条素材打上「收藏」标签，随账号走，换电脑也在。
 * 本机 localStorage 只做秒开缓存，进入页面后以服务端为准。
 */
const FAV_KEY = "shop-favorites:";
const FAV_TAG = "收藏";
const FAV_SYNC_TTL_MS = 60_000;
const FAV_MAX_PAGES = 500;
let favorites: { scope: string; ids: Set<string> } = { scope: "", ids: new Set() };
const favListeners = new Set<() => void>();
const favLastSyncedAt = new Map<string, number>();
const favSyncVersion = new Map<string, number>();
const favInFlight = new Map<string, Promise<void>>();
// 记录同步进行中用户的本地收藏切换，防止较早发出的同步响应覆盖最新状态。
const favPendingOverrides = new Map<string, Map<string, boolean>>();

function setFavorites(scope: string, ids: Set<string>) {
    favorites = { scope, ids };
    try {
        window.localStorage.setItem(FAV_KEY + scope, JSON.stringify([...ids].slice(-3000)));
    } catch {
        // 缓存写不进去不影响服务端收藏。
    }
    favListeners.forEach((listener) => listener());
}

function reloadFavoritesFromStorage(scope: string) {
    if (!scope || favorites.scope !== scope) return;
    let ids: string[] = [];
    try {
        ids = JSON.parse(window.localStorage.getItem(FAV_KEY + scope) || "[]") as string[];
    } catch {
        return;
    }
    favorites = { scope, ids: new Set(Array.isArray(ids) ? ids : []) };
    favListeners.forEach((listener) => listener());
}

function favoritesFor(scope: string) {
    if (favorites.scope !== scope) {
        let ids: string[] = [];
        try {
            ids = JSON.parse(window.localStorage.getItem(FAV_KEY + scope) || "[]") as string[];
        } catch {
            ids = [];
        }
        favorites = { scope, ids: new Set(Array.isArray(ids) ? ids : []) };
    }
    return favorites;
}

function recordFavoriteOverride(scope: string, resourceId: string, on: boolean) {
    let overrides = favPendingOverrides.get(scope);
    if (!overrides) {
        overrides = new Map();
        favPendingOverrides.set(scope, overrides);
    }
    overrides.set(resourceId, on);
}

function clearFavoriteOverride(scope: string, resourceId: string) {
    favPendingOverrides.get(scope)?.delete(resourceId);
}

function assetResourceId(asset: Asset) {
    const key = (asset.data as { storageKey?: string } | undefined)?.storageKey;
    return resourceIdFromStorageKey(key) || "";
}

/** 从服务端读回全部带「收藏」标签的素材；保留同步期间的本地待提交切换，防止旧结果覆盖新修改。 */
async function syncFavorites(scope: string, force = false) {
    if (!scope || scope === "guest") return;
    if (!force && Date.now() - (favLastSyncedAt.get(scope) || 0) < FAV_SYNC_TTL_MS) return;
    const existing = favInFlight.get(scope);
    if (existing) return existing;
    const version = (favSyncVersion.get(scope) || 0) + 1;
    favSyncVersion.set(scope, version);
    const work = (async () => {
        try {
            const ids = new Set<string>();
            for (let page = 1; page <= FAV_MAX_PAGES; page++) {
                if (getActiveUserScope() !== scope || favSyncVersion.get(scope) !== version) return;
                const result = await loadAssetLibraryPage({ page, pageSize: 100, status: "active", query: FAV_TAG });
                if (getActiveUserScope() !== scope || favSyncVersion.get(scope) !== version) return;
                result.assets
                    .filter((asset) => asset.tags?.includes(FAV_TAG))
                    .forEach((asset) => {
                        const id = assetResourceId(asset);
                        if (id) ids.add(id);
                    });
                if (!result.hasMore) break;
            }
            if (getActiveUserScope() !== scope || favSyncVersion.get(scope) !== version) return;
            const overrides = favPendingOverrides.get(scope);
            if (overrides) {
                for (const [resourceId, on] of overrides) {
                    if (on) ids.add(resourceId);
                    else ids.delete(resourceId);
                    if (!pendingFavorites.has(JSON.stringify([scope, resourceId]))) {
                        overrides.delete(resourceId);
                    }
                }
            }
            favLastSyncedAt.set(scope, Date.now());
            setFavorites(scope, ids);
        } catch {
            // 保持本地缓存，下次回到页面可重试同步。
        }
    })().finally(() => {
        if (favInFlight.get(scope) === work) favInFlight.delete(scope);
    });
    favInFlight.set(scope, work);
    return work;
}

/** 按图片资源找到它在资产库里的素材；成片登记进资产库后才有。 */
async function findAssetForResource(resourceId: string, assertScope: () => void) {
    assertScope();
    const local = useAssetStore.getState().assets.find((asset) => assetResourceId(asset) === resourceId);
    if (local) return local;
    const result = await loadAssetLibraryPage({ page: 1, pageSize: 20, status: "active", query: resourceId });
    assertScope();
    const remote = result.assets.find((asset) => assetResourceId(asset) === resourceId);
    if (!remote) return null;
    await loadAssetsForUse([remote.id]);
    assertScope();
    return useAssetStore.getState().assets.find((asset) => asset.id === remote.id) || null;
}

const pendingFavorites = new Map<string, Promise<boolean>>();

/** 同一作品保存完成前复用请求，避免连续点击的回滚覆盖后一次结果。 */
export function toggleShopFavorite(scope: string, resourceId: string): Promise<boolean> {
    const key = JSON.stringify([scope, resourceId]);
    const pending = pendingFavorites.get(key);
    if (pending) return pending;
    const operation = saveShopFavorite(scope, resourceId).finally(() => pendingFavorites.delete(key));
    pendingFavorites.set(key, operation);
    return operation;
}

/** 切换收藏：界面立即变化，后台写到服务端；写失败时恢复并抛出原因。 */
async function saveShopFavorite(scope: string, resourceId: string) {
    const isCurrentScope = () => Boolean(scope && scope !== "guest" && getActiveUserScope() === scope && useUserStore.getState().user?.id === scope);
    const assertScope = () => {
        if (!isCurrentScope()) throw new Error("账号已切换，请重新收藏作品");
    };
    assertScope();
    if (!resourceId) throw new Error("作品资源不存在，请刷新后重试");
    const before = favoritesFor(scope).ids;
    const on = !before.has(resourceId);
    const optimistic = new Set(before);
    if (on) optimistic.add(resourceId);
    else optimistic.delete(resourceId);
    recordFavoriteOverride(scope, resourceId, on);
    setFavorites(scope, optimistic);
    let changedAsset: Asset | null = null;
    try {
        const asset = await findAssetForResource(resourceId, assertScope);
        assertScope();
        if (!asset) throw new Error("这张图还没登记进资产库，稍后再收藏");
        changedAsset = asset;
        const tags = on ? [...new Set([...(asset.tags || []), FAV_TAG])] : (asset.tags || []).filter((tag) => tag !== FAV_TAG);
        useAssetStore.getState().updateAsset(asset.id, { tags });
        await flushAssetStorePersistence();
        assertScope();
        await saveRemoteUserDataNow([]);
        assertScope();
        void appQueryClient.invalidateQueries({ queryKey: ["asset-library"] });
        // 若没有并发同步在进行，立即清理临时覆盖；否则保留到当前同步合并完成后或下次同步。
        if (!favInFlight.has(scope)) clearFavoriteOverride(scope, resourceId);
        return on;
    } catch (cause) {
        clearFavoriteOverride(scope, resourceId);
        if (!isCurrentScope()) throw cause;
        if (changedAsset) {
            const assetId = changedAsset.id;
            const current = useAssetStore.getState().assets.find((asset) => asset.id === assetId);
            if (current) {
                const tags = (current.tags || []).filter((tag) => tag !== FAV_TAG);
                if (changedAsset.tags?.includes(FAV_TAG)) tags.push(FAV_TAG);
                useAssetStore.getState().updateAsset(current.id, { tags });
                await flushAssetStorePersistence().catch(() => undefined);
            }
        }
        const reverted = new Set(favoritesFor(scope).ids);
        if (on) reverted.delete(resourceId);
        else reverted.add(resourceId);
        setFavorites(scope, reverted);
        throw cause;
    }
}

export function useShopFavorites(scope: string) {
    useEffect(() => {
        if (!scope) return;
        void syncFavorites(scope, false);
        const onVisible = () => {
            if (document.visibilityState === "visible") void syncFavorites(scope, false);
        };
        const onStorage = (event: StorageEvent) => {
            if (event.key === FAV_KEY + scope) reloadFavoritesFromStorage(scope);
        };
        document.addEventListener("visibilitychange", onVisible);
        window.addEventListener("storage", onStorage);
        return () => {
            document.removeEventListener("visibilitychange", onVisible);
            window.removeEventListener("storage", onStorage);
        };
    }, [scope]);
    return useSyncExternalStore(
        (listener) => {
            favListeners.add(listener);
            return () => favListeners.delete(listener);
        },
        () => favoritesFor(scope).ids,
    );
}

/** 切换收藏并提示结果（成功 / 失败原因）。 */
export function favoriteWithNotice(message: { success: (text: string) => unknown; error: (text: string) => unknown }, scope: string, resourceId: string) {
    return toggleShopFavorite(scope, resourceId)
        .then((on) => message.success(on ? "已收藏，换电脑登录也能看到" : "已取消收藏"))
        .catch((cause: unknown) => message.error(cause instanceof Error ? cause.message : "收藏没保存成功，请稍后重试"));
}
