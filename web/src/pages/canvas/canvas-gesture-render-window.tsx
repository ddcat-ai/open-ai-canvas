import { useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";

import { observeCanvasGestureActive, subscribeCanvasGraphicsViewportPreview } from "@/lib/canvas/canvas-live-viewport";
import { canvasNodeRenderPadding } from "@/lib/canvas/canvas-render-budget";
import { inCanvasPaintOrder } from "@/lib/canvas/canvas-node-stack-order";
import type { CanvasSpatialBounds } from "@/lib/canvas/canvas-spatial-index";
import type { CanvasViewportSize } from "@/lib/canvas/canvas-viewport";
import type { CanvasConnection, CanvasDisplayConnection, CanvasNodeData, ViewportTransform } from "@/types/canvas";

type Preview = { nodes: CanvasNodeData[]; connections: CanvasDisplayConnection[] };
type Query = (view: CanvasSpatialBounds, bounds: CanvasSpatialBounds, scale: number) => Preview;
const EMPTY: Preview = { nodes: [], connections: [] };

function screenBounds(view: ViewportTransform, size: CanvasViewportSize, padding: number): CanvasSpatialBounds {
    return { left: (-view.x - padding) / view.k, top: (-view.y - padding) / view.k, right: (size.width - view.x + padding) / view.k, bottom: (size.height - view.y + padding) / view.k };
}

export function CanvasGestureRenderWindow({
    containerRef,
    viewport,
    size,
    query,
    connections,
    sourceConnections,
    filterConnections,
    children,
}: {
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    size: CanvasViewportSize;
    query: Query;
    connections: CanvasDisplayConnection[];
    sourceConnections: CanvasConnection[];
    filterConnections: (entries: CanvasDisplayConnection[]) => CanvasDisplayConnection[];
    children: (nodes: CanvasNodeData[], connections: CanvasDisplayConnection[]) => ReactNode;
}) {
    const [snapshot, setSnapshot] = useState<{ query: Query; viewport: ViewportTransform; preview: Preview } | null>(null);
    const latest = useRef<ViewportTransform | null>(null);
    const preview = snapshot?.query === query && snapshot.viewport === viewport ? snapshot.preview : EMPTY;
    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const padding = canvasNodeRenderPadding(false);
        let covered = screenBounds(viewport, size, padding);
        let previous = EMPTY;
        const update = (next: ViewportTransform) => {
            if (container.dataset.canvasViewportInteracting !== "true") return;
            latest.current = next;
            const view = screenBounds(next, size, 0);
            if (view.left >= covered.left && view.top >= covered.top && view.right <= covered.right && view.bottom <= covered.bottom) return;
            covered = screenBounds(next, size, padding);
            const result = query(view, covered, next.k);
            if (
                result.nodes.length === previous.nodes.length &&
                result.connections.length === previous.connections.length &&
                result.nodes.every((node, index) => node === previous.nodes[index]) &&
                result.connections.every((entry, index) => entry.connection === previous.connections[index].connection)
            )
                return;
            previous = result;
            setSnapshot({ query, viewport, preview: result });
        };
        const stopPreview = subscribeCanvasGraphicsViewportPreview(container, update);
        if (latest.current) update(latest.current);
        const stopGesture = observeCanvasGestureActive(container.ownerDocument, () => {
            if (container.dataset.canvasViewportInteracting) return;
            latest.current = null;
            covered = screenBounds(viewport, size, padding);
            previous = EMPTY;
            setSnapshot(null);
        });
        return () => {
            stopPreview();
            stopGesture();
        };
    }, [containerRef, query, size, viewport]);
    const connectionRank = useMemo(() => new Map(sourceConnections.map(({ id }, i) => [id, i])), [sourceConnections]);
    const visibleConnections = useMemo(() => {
        if (!preview.connections.length) return filterConnections(connections);
        return filterConnections(inCanvasPaintOrder([...connections, ...preview.connections], connectionRank, (entry) => entry.connection.id));
    }, [connectionRank, connections, filterConnections, preview.connections]);
    return children(preview.nodes, visibleConnections);
}
