import localforage from "localforage";
import type { StateStorage } from "zustand/middleware";

import { assertCurrentUserSession, captureUserSession, isUserScopedPersistenceSuppressed, scopedStorageKey } from "@/lib/user-scope";

localforage.config({
    name: "yingce",
    storeName: "app_state",
});

// localforage 需要 localStorage / indexedDB 等浏览器存储驱动；测试进程等环境可能只有 window 而无存储 API，
// 此时直接跳过读写，避免 localforage 内部回退并输出 "No available storage method found"。
function browserStorageAvailable(): boolean {
    if (typeof window === "undefined") return false;
    return typeof window.localStorage !== "undefined" || typeof window.indexedDB !== "undefined";
}

/**
 * IndexedDB 打开/升级会被同源旧标签页的挂起连接阻塞，等待没有超时；
 * 页面恢复本地进度时会一直 await，表现为打开页面后整页卡死。
 * 本地缓存只是降级数据，超时后按“没有缓存”继续，服务端项目仍会加载。
 */
const LOCAL_CACHE_TIMEOUT_MS = 3000;

function withCacheTimeout<T>(operation: Promise<T>, fallback: T): Promise<T> {
    return Promise.race([
        operation,
        new Promise<T>((resolve) => {
            setTimeout(() => resolve(fallback), LOCAL_CACHE_TIMEOUT_MS);
        }),
    ]);
}

export function localForageStorageForScope(scope?: string): StateStorage {
    const keyFor = (name: string) => scopedStorageKey(name, scope);
    return {
        getItem: async (name) => {
            if (!browserStorageAvailable()) return null;
            const session = captureUserSession(true);
            const value = await withCacheTimeout(localforage.getItem<string>(scopedStorageKey(name, scope ?? session.scope)), null);
            assertCurrentUserSession(session, true);
            return value || null;
        },
        setItem: async (name, value) => {
            if (!browserStorageAvailable()) return;
            if (isUserScopedPersistenceSuppressed()) return;
            await withCacheTimeout(localforage.setItem(keyFor(name), value), undefined).catch(() => undefined);
        },
        removeItem: async (name) => {
            if (!browserStorageAvailable()) return;
            if (isUserScopedPersistenceSuppressed()) return;
            await withCacheTimeout(localforage.removeItem(keyFor(name)), undefined).catch(() => undefined);
        },
    };
}

/** Submission receipts must reach disk before an idempotent paid request can start. */
export function submissionStorageForScope(scope: string) {
    function key(name: string) {
        const session = captureUserSession(true);
        if (session.scope !== scope || isUserScopedPersistenceSuppressed()) throw new Error("账号已切换，请重新打开创作");
        return scopedStorageKey(name, scope);
    }
    return {
        getItem: (name: string) => localforage.getItem<string>(key(name)),
        setItem: (name: string, value: string) => localforage.setItem(key(name), value),
        removeItem: (name: string) => localforage.removeItem(key(name)),
    };
}

/** 写入后还要更新索引或清除恢复凭据，必须先确认本次写入已完成。 */
export async function saveRequiredLocalItem(scope: string, name: string, value: string) {
    const session = captureUserSession(true);
    const saved = await withCacheTimeout(
        submissionStorageForScope(scope)
            .setItem(name, value)
            .then(() => true),
        false,
    );
    assertCurrentUserSession(session, true);
    if (!saved) throw new Error("本机保存超时，请检查浏览器存储后重试");
}

export const localForageStorage: StateStorage = localForageStorageForScope();
