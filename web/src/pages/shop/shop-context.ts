import { createContext, useContext, useCallback, useMemo, useSyncExternalStore } from "react";

import { isTryOnFunction, TRYON_FUNCTIONS, type TryOnFunction } from "@/pages/ecommerce/tryon/tryon-kinds";
import type { TryOnMarket } from "@/pages/ecommerce/tryon/tryon-runtime";
import { getActiveUserScope } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
import { commerceDraftKey } from "@/lib/commerce-workspace";

/** 电商模式的生图功能：批量换装的各个功能，加上「对话生图」（一句话 + 可选参考图直接出图）。 */
export type ShopFn = TryOnFunction | "chat";

const FN_STORAGE = "ecs-tryon-function";
const LAST_TRYON = "ecs-tryon-last";
const listeners = new Set<() => void>();
const canvasFunctions = new Map<string, { mode: ShopFn; last: TryOnFunction }>();

function canvasFunction(key: string) {
    if (!canvasFunctions.has(key)) {
        const mode = readStored(`${FN_STORAGE}:${key}`);
        const last = readStored(`${LAST_TRYON}:${key}`);
        canvasFunctions.set(key, { mode: mode === "chat" || isTryOnFunction(mode) ? mode : "chat", last: isTryOnFunction(last) ? last : "outfit" });
    }
    return canvasFunctions.get(key)!;
}

function readStored(key: string) {
    try {
        return window.sessionStorage.getItem(key);
    } catch {
        return null;
    }
}

function writeStored(key: string, value: string) {
    try {
        window.sessionStorage.setItem(key, value);
    } catch {
        // 存储不可用时只在内存里记住。
    }
}

export function setShopFunction(fn: ShopFn, canvasKey = getActiveUserScope()) {
    if (canvasKey) {
        const previous = canvasFunction(canvasKey);
        canvasFunctions.set(canvasKey, { mode: fn, last: fn === "chat" ? previous.last : fn });
        writeStored(`${FN_STORAGE}:${canvasKey}`, fn);
        if (fn !== "chat") writeStored(`${LAST_TRYON}:${canvasKey}`, fn);
        listeners.forEach((listener) => listener());
        return;
    }
}

const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
};

export const SHOP_MARKET: TryOnMarket = { platform: "taobao", platformLabel: "淘宝", region: "", language: "zh-CN", languageLabel: "简体中文" };

export function useShopScope() {
    return useUserStore((state) => state.user?.id) || getActiveUserScope();
}

export function useAllowedTryOn() {
    const isAdmin = useUserStore((state) => state.user?.role === "admin");
    const switches = useUserStore((state) => state.features.ecommerceTryOnFunctions);
    return useMemo(() => TRYON_FUNCTIONS.map((item) => item.id).filter((id) => isAdmin || switches?.[id] !== false), [isAdmin, switches]);
}

/**
 * 当前选中的生图功能。mode 是界面上选中的功能（可能是对话生图）；
 * fn 始终是一个换装功能，给批量换装草稿使用。后台关掉的功能自动退回第一个可用功能。
 */
export function useShopFunction() {
    const allowed = useAllowedTryOn();
    const draftKey = useShopDraftKey();
    const canvasKey = draftKey;
    const picked = useSyncExternalStore(subscribe, () => (canvasFunction(canvasKey).mode));
    const last = useSyncExternalStore(subscribe, () => (canvasFunction(canvasKey).last));
    const fn: TryOnFunction = allowed.includes(last) ? last : allowed[0] || "outfit";
    const mode: ShopFn = picked === "chat" || !allowed.length ? "chat" : allowed.includes(picked) ? picked : fn;
    const pick = useCallback((next: ShopFn) => (next === "chat" || allowed.includes(next)) && setShopFunction(next, canvasKey), [allowed, canvasKey]);
    return { fn, mode, chat: mode === "chat", allowed, pick };
}

export const ShopDraftContext = createContext<string | undefined>(undefined);
export const ShopWorkspaceContext = createContext("image");
export function useShopWorkspace() {
    const workspace = useContext(ShopWorkspaceContext);
    const project = useContext(ShopDraftContext);
    return project ? `canvas:${project}` : workspace;
}
export function useShopDraftKey() {
    const scope = useShopScope();
    return commerceDraftKey(scope, useShopWorkspace());
}
