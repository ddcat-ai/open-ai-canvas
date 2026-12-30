import { Suspense, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { WorkspaceState } from "@/components/layout/workspace-state";

// 画布纸面与顶栏是独立层叠上下文。加载态与工作台都挂在外层，避免全屏控件被顶栏截获。
export function CanvasFullscreenLayer({ title, description, children }: { title: string; description: string; children: ReactNode }) {
    const layer = useRef<HTMLDivElement>(null);
    const [previous] = useState(() => document.activeElement);
    useLayoutEffect(() => {
        if (!layer.current?.contains(document.activeElement)) layer.current?.focus({ preventScroll: true });
        return () => {
            queueMicrotask(() => {
                if (document.activeElement !== document.body) return;
                const target = previous instanceof HTMLElement && previous.isConnected && previous !== document.body ? previous : document.getElementById("canvas-main");
                target?.focus({ preventScroll: true });
            });
        };
    }, [previous]);
    return createPortal(
        <div
            ref={layer}
            tabIndex={-1}
            role="dialog"
            aria-modal="true"
            aria-label={title}
            data-canvas-no-zoom
            data-canvas-wheel-scroll
            data-canvas-fullscreen
            className="fixed inset-0 z-[var(--z-dialog)] overflow-hidden bg-background text-foreground outline-none"
        >
            <Suspense
                fallback={
                    <div className="grid size-full place-items-center px-5">
                        <WorkspaceState icon="loading" title={`正在加载${title}`} description={description} />
                    </div>
                }
            >
                {children}
            </Suspense>
        </div>,
        document.body,
    );
}
