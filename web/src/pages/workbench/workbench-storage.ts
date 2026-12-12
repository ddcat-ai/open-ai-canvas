import type { WorkbenchKind } from "@/services/api/workbench";

export type WorkbenchSavedPrompt = {
    id: string;
    title: string;
    prompt: string;
    createdAt: string;
};

const STORAGE_PREFIX = "yingce:workbench:v1";
const MAX_SAVED_PROMPTS = 50;
const STARTER_SLOT_PREFIX = "__starter_";

function userScope(userId?: string) {
    const normalized = userId?.trim();
    return normalized || "guest";
}

function readStorage(key: string): string | null {
    try {
        if (typeof window === "undefined" || !window.localStorage) return null;
        return window.localStorage.getItem(key);
    } catch {
        return null;
    }
}

function writeStorage(key: string, value: string): void {
    try {
        if (typeof window === "undefined" || !window.localStorage) return;
        window.localStorage.setItem(key, value);
    } catch {
        // 浏览器禁用本地存储或测试环境无存储时不阻塞创作流程。
    }
}

function readJsonArray<T>(key: string): T[] {
    const raw = readStorage(key);
    if (!raw) return [];
    try {
        const parsed: unknown = JSON.parse(raw);
        return Array.isArray(parsed) ? (parsed as T[]) : [];
    } catch {
        return [];
    }
}

function savedPromptsKey(userId: string | undefined, kind: WorkbenchKind) {
    return `${STORAGE_PREFIX}:${userScope(userId)}:prompts:${kind}`;
}

function favoritesKey(userId: string | undefined, kind: WorkbenchKind) {
    return `${STORAGE_PREFIX}:${userScope(userId)}:favorites:${kind}`;
}

function queueCollapsedKey(userId: string | undefined) {
    return `${STORAGE_PREFIX}:${userScope(userId)}:queue-collapsed`;
}

export function isStarterSlotKey(slotKey?: string) {
    return Boolean(slotKey && slotKey.startsWith(STARTER_SLOT_PREFIX));
}

function defaultPromptTitle(prompt: string) {
    const singleLine = prompt.replace(/\s+/g, " ").trim();
    return singleLine.length > 18 ? `${singleLine.slice(0, 18)}…` : singleLine || "常用提示词";
}

export function loadSavedPrompts(userId: string | undefined, kind: WorkbenchKind): WorkbenchSavedPrompt[] {
    return readJsonArray<WorkbenchSavedPrompt>(savedPromptsKey(userId, kind)).filter((item) => item && typeof item.id === "string" && typeof item.prompt === "string" && item.prompt.trim().length > 0);
}

export function saveWorkbenchPrompt(userId: string | undefined, kind: WorkbenchKind, input: { title?: string; prompt: string }): WorkbenchSavedPrompt[] {
    const prompt = input.prompt.trim();
    if (!prompt) return loadSavedPrompts(userId, kind);
    const title = input.title?.trim() || defaultPromptTitle(prompt);
    const current = loadSavedPrompts(userId, kind).filter((item) => item.prompt.trim() !== prompt);
    const entry: WorkbenchSavedPrompt = {
        id: `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`,
        title,
        prompt,
        createdAt: new Date().toISOString(),
    };
    const next = [entry, ...current].slice(0, MAX_SAVED_PROMPTS);
    writeStorage(savedPromptsKey(userId, kind), JSON.stringify(next));
    return next;
}

export function deleteWorkbenchPrompt(userId: string | undefined, kind: WorkbenchKind, id: string): WorkbenchSavedPrompt[] {
    const next = loadSavedPrompts(userId, kind).filter((item) => item.id !== id);
    writeStorage(savedPromptsKey(userId, kind), JSON.stringify(next));
    return next;
}

export function loadFavoriteBatchKeys(userId: string | undefined, kind: WorkbenchKind): string[] {
    return readJsonArray<string>(favoritesKey(userId, kind)).filter((item) => typeof item === "string" && item.length > 0);
}

export function toggleFavoriteBatchKey(userId: string | undefined, kind: WorkbenchKind, batchKey: string): string[] {
    const current = loadFavoriteBatchKeys(userId, kind);
    const exists = current.includes(batchKey);
    const next = exists ? current.filter((key) => key !== batchKey) : [batchKey, ...current];
    writeStorage(favoritesKey(userId, kind), JSON.stringify(next));
    return next;
}

export function removeFavoriteBatchKey(userId: string | undefined, kind: WorkbenchKind, batchKey: string): string[] {
    const next = loadFavoriteBatchKeys(userId, kind).filter((key) => key !== batchKey);
    writeStorage(favoritesKey(userId, kind), JSON.stringify(next));
    return next;
}

export function loadQueueCollapsed(userId: string | undefined): boolean | undefined {
    const value = readStorage(queueCollapsedKey(userId));
    return value === "1" ? true : value === "0" ? false : undefined;
}

export function saveQueueCollapsed(userId: string | undefined, collapsed: boolean): void {
    writeStorage(queueCollapsedKey(userId), collapsed ? "1" : "0");
}
