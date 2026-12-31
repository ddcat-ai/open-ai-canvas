import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { CANVAS_EMPTY_VIEWPORT_NOTICE_DELAY_MS, isCanvasViewportEmpty, nearestCanvasNodeToViewport, nextCanvasEmptyViewportNoticeState, type CanvasEmptyViewportNoticeState } from "@/lib/canvas/canvas-empty-viewport";
import type { CanvasViewportSize } from "@/lib/canvas/canvas-viewport";
import type { CanvasNodeData, ViewportTransform } from "@/types/canvas";

type UseCanvasEmptyViewportNoticeOptions = {
    enabled: boolean;
    nodes: CanvasNodeData[];
    viewport: ViewportTransform;
    size: CanvasViewportSize;
    onReturnToNode: (nodeId: string) => void;
};

/**
 * 当前视图看不到任何节点时，停留 0.2 秒后提醒并提供返回最近节点。
 * 视口状态在平移/缩放停下后才提交，快速路过空区不会触发；
 * 视图内出现节点立即收起；手动关闭后本次空视图不再弹。
 */
export function useCanvasEmptyViewportNotice({ enabled, nodes, viewport, size, onReturnToNode }: UseCanvasEmptyViewportNoticeOptions) {
    const [state, setState] = useState<CanvasEmptyViewportNoticeState>("hidden");
    const stateRef = useRef(state);
    stateRef.current = state;

    const empty = enabled && isCanvasViewportEmpty(nodes, viewport, size);
    const nearestNode = useMemo(() => (empty ? nearestCanvasNodeToViewport(nodes, viewport, size) : null), [empty, nodes, size, viewport]);

    useEffect(() => {
        if (!empty) {
            setState((current) => nextCanvasEmptyViewportNoticeState(current, false, false));
            return;
        }
        setState((current) => nextCanvasEmptyViewportNoticeState(current, true, false));
        if (stateRef.current === "shown" || stateRef.current === "dismissed") return;
        const timer = setTimeout(() => {
            setState((current) => nextCanvasEmptyViewportNoticeState(current, true, true));
        }, CANVAS_EMPTY_VIEWPORT_NOTICE_DELAY_MS);
        return () => clearTimeout(timer);
    }, [empty, viewport]);

    const dismiss = useCallback(() => setState("dismissed"), []);
    const returnToNearestNode = useCallback(() => {
        if (!nearestNode) return;
        setState("hidden");
        onReturnToNode(nearestNode.id);
    }, [nearestNode, onReturnToNode]);

    return { visible: state === "shown" && Boolean(nearestNode), dismiss, returnToNearestNode };
}
