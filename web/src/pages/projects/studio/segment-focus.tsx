import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

const SegmentFocusContext = createContext<{ focused?: number; setFocused: (index: number) => void } | null>(null);

export function StudioSegmentFocus({ episodeId, openIndex, className, children }: { episodeId: string; openIndex?: number; className?: string; children: ReactNode }) {
    const [inspected, setInspected] = useState<{ episodeId: string; index: number }>();
    const setFocused = useCallback((index: number) => setInspected((current) => (current?.episodeId === episodeId && current.index === index ? current : { episodeId, index })), [episodeId]);
    useEffect(() => {
        if (openIndex !== undefined) setFocused(openIndex);
    }, [openIndex, setFocused]);

    const focused = openIndex ?? (inspected?.episodeId === episodeId ? inspected.index : undefined);
    const focus = useMemo(() => ({ focused, setFocused }), [focused, setFocused]);
    return (
        <SegmentFocusContext.Provider value={focus}>
            <div className={className}>{children}</div>
        </SegmentFocusContext.Provider>
    );
}

export function useStudioSegmentFocus() {
    const focus = useContext(SegmentFocusContext);
    if (!focus) throw new Error("剧情段聚焦需要短剧制作台上下文");
    return focus;
}
