import { LocateFixed, X } from "lucide-react";
import type { CanvasFitRegions } from "@/lib/canvas/canvas-content-fit";

import { CanvasOverlayLayerContainer } from "./canvas-overlay-layer";
import "./canvas-empty-viewport-notice.css";

export function CanvasArrangementNotice({ onKeep, onRestore }: { onKeep: () => void; onRestore: () => void }) {
    return (
        <CanvasOverlayLayerContainer
            overlayId="arrangement"
            fallbackZIndex="var(--z-panel)"
            className="canvas-arrangement-notice canvas-region-notice absolute left-1/2 top-[var(--canvas-inset-y)] -translate-x-1/2"
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className="canvas-empty-viewport-pill" role="status">
                <span>画布已整理</span>
                <button type="button" className="canvas-empty-viewport-return" onClick={onRestore}>
                    还原
                </button>
                <button type="button" className="canvas-empty-viewport-return" aria-keyshortcuts="Escape" onClick={onKeep}>
                    保留
                </button>
            </div>
        </CanvasOverlayLayerContainer>
    );
}

export function CanvasRegionNotice({ fit, onNavigate, onDismiss }: { fit: CanvasFitRegions; onNavigate: (fit: CanvasFitRegions, index: number) => void; onDismiss: () => void }) {
    const current = fit.regions[fit.active];
    return (
        <CanvasOverlayLayerContainer
            overlayId="fit-regions"
            fallbackZIndex="var(--z-panel)"
            className="canvas-region-notice absolute left-1/2 top-[var(--canvas-inset-y)] -translate-x-1/2"
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className="canvas-empty-viewport-pill" role="status" aria-live="polite">
                <span>{fit.active ? `已定位${current.label} ${current.count}/${fit.regions[0].count}` : "节点相距较远"}</span>
                {fit.regions.map(
                    (region, index) =>
                        index !== fit.active && (
                            <button type="button" key={region.label} className="canvas-empty-viewport-return" onClick={() => onNavigate(fit, index)}>
                                {region.label} {region.count}
                            </button>
                        ),
                )}
                <button type="button" aria-label="关闭分区提示" className="canvas-empty-viewport-close" onClick={onDismiss}>
                    <X size={14} />
                </button>
            </div>
        </CanvasOverlayLayerContainer>
    );
}

/** 空视图提醒浮层：复用画布 pill 样式，带返回最近节点与关闭。 */
export function CanvasEmptyViewportNotice({ onReturnToNearestNode, onDismiss }: { onReturnToNearestNode: () => void; onDismiss: () => void }) {
    return (
        <CanvasOverlayLayerContainer
            overlayId="empty-viewport-notice"
            fallbackZIndex="var(--z-panel)"
            className="canvas-empty-viewport-notice absolute left-1/2 top-[var(--canvas-inset-y)] -translate-x-1/2"
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className="canvas-empty-viewport-pill" role="status">
                <span>当前视图没有节点</span>
                <button type="button" className="canvas-empty-viewport-return" onClick={onReturnToNearestNode}>
                    <LocateFixed size={14} />
                    返回最近节点
                </button>
                <button type="button" className="canvas-empty-viewport-close" aria-label="关闭提醒" onClick={onDismiss}>
                    <X size={14} />
                </button>
            </div>
        </CanvasOverlayLayerContainer>
    );
}
