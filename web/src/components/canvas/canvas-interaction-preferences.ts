import { createContext, useCallback, useMemo, useState } from "react";
import { getActiveUserScope, scopedLocalStorage } from "@/lib/user-scope";
import type { CanvasDotSpacing } from "@/lib/canvas/canvas-live-viewport";
import type { CanvasZoomProfile } from "@/lib/canvas/canvas-wheel";

type Preferences = { dotSpacing: CanvasDotSpacing; zoomProfile: CanvasZoomProfile; snapToGrid: boolean };
const key = "yingce:canvas-interaction";
const defaults: Preferences = { dotSpacing: "adaptive", zoomProfile: "auto", snapToGrid: true };

export function readInteractionPreferences(): Preferences {
    try {
        const stored = JSON.parse(scopedLocalStorage.getItem(key) || "null");
        return {
            dotSpacing: stored?.dotSpacing === "sparse" ? "sparse" : "adaptive",
            zoomProfile: stored?.zoomProfile === "sensitive" || stored?.zoomProfile === "standard" ? stored.zoomProfile : "auto",
            snapToGrid: stored?.snapToGrid !== false,
        };
    } catch {
        return defaults;
    }
}

export function useCanvasInteractionPreferences(scope: string) {
    const [snapshot, setSnapshot] = useState(() => ({ scope, values: readInteractionPreferences() }));
    const values = useMemo(() => (snapshot.scope === scope ? snapshot.values : readInteractionPreferences()), [snapshot, scope]);
    const update = useCallback(
        (patch: Partial<Preferences>) => {
            if (scope !== getActiveUserScope()) return;
            const next = { ...values, ...patch };
            setSnapshot({ scope, values: next });
            try {
                scopedLocalStorage.setItem(key, JSON.stringify(next));
            } catch {
                // 存储不可用时仍可在本画布调整，不写入共享的项目数据。
            }
        },
        [scope, values],
    );
    return useMemo(() => ({ ...values, update }), [values, update]);
}

export const CanvasInteractionContext = createContext<ReturnType<typeof useCanvasInteractionPreferences> | null>(null);
