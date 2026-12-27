import { useEffect, useRef, type PointerEvent as ReactPointerEvent } from "react";

export type CutDragPoint = { offset: number; delta: number; width: number; alt: boolean };
type CutDragActions = {
    preview: (point: CutDragPoint) => void;
    commit: (point: CutDragPoint) => void;
    clear: () => void;
};

export function useCutTrackDrag(disabled: boolean) {
    const cancel = useRef<(() => void) | null>(null);
    const suppressClick = useRef(false);
    useEffect(() => () => cancel.current?.(), [disabled]);

    function begin(event: ReactPointerEvent<HTMLElement>, lane: HTMLElement, actions: CutDragActions) {
        if (disabled || !event.isPrimary || event.button !== 0 || cancel.current) return;
        const target = event.currentTarget;
        const scroller = lane.closest<HTMLElement>(".cut-track-scroll")!;
        const viewport = scroller.getBoundingClientRect();
        const bounds = lane.getBoundingClientRect();
        const initialScroll = scroller.scrollLeft;
        const maxScroll = scroller.scrollWidth - scroller.clientWidth;
        const initialX = event.clientX;
        const pointerId = event.pointerId;
        let clientX = initialX;
        let alt = event.altKey;
        let moved = false;
        let frame: number | null = null;
        let lastFrameTime = 0;
        suppressClick.current = false;

        function point(): CutDragPoint {
            const scrollDelta = scroller.scrollLeft - initialScroll;
            return { offset: clientX - bounds.left + scrollDelta, delta: clientX - initialX + scrollDelta, width: bounds.width, alt };
        }
        function schedule() {
            if (moved && frame === null) frame = window.requestAnimationFrame(paint);
        }
        function paint(time: number) {
            frame = null;
            const edge = Math.min(48, viewport.width / 5);
            const left = Math.max(0, viewport.left + edge - clientX);
            const right = Math.max(0, clientX - viewport.right + edge);
            const velocity = edge ? Math.min(1, Math.max(-1, (right - left) / edge)) : 0;
            const elapsed = lastFrameTime ? Math.min(32, time - lastFrameTime) : 16;
            lastFrameTime = time;
            const nextScroll = Math.max(0, Math.min(maxScroll, scroller.scrollLeft + Math.round(velocity * elapsed)));
            if (nextScroll !== scroller.scrollLeft) {
                scroller.scrollLeft = nextScroll;
                schedule();
            }
            actions.preview(point());
        }
        function move(next: PointerEvent) {
            if (next.pointerId !== pointerId) return;
            clientX = next.clientX;
            alt = next.altKey;
            if (Math.abs(clientX - initialX) >= 4) moved = true;
            schedule();
        }
        function clean() {
            cancel.current = null;
            if (frame !== null) window.cancelAnimationFrame(frame);
            target.removeEventListener("pointermove", move);
            target.removeEventListener("pointerup", finish);
            target.removeEventListener("pointercancel", lost);
            target.removeEventListener("lostpointercapture", lost);
            scroller.removeEventListener("scroll", schedule);
            window.removeEventListener("blur", abort);
            window.removeEventListener("keydown", escape, true);
            if (target.hasPointerCapture(pointerId)) target.releasePointerCapture(pointerId);
            actions.clear();
        }
        function finish(next: PointerEvent) {
            if (next.pointerId !== pointerId) return;
            move(next);
            const finalPoint = point();
            suppressClick.current = moved;
            clean();
            if (moved) actions.commit(finalPoint);
        }
        function abort() {
            suppressClick.current = true;
            clean();
        }
        function lost(next: PointerEvent) {
            if (next.pointerId === pointerId) abort();
        }
        function escape(next: KeyboardEvent) {
            if (next.key !== "Escape") return;
            next.preventDefault();
            next.stopPropagation();
            abort();
        }
        target.setPointerCapture(pointerId);
        target.addEventListener("pointermove", move);
        target.addEventListener("pointerup", finish);
        target.addEventListener("pointercancel", lost);
        target.addEventListener("lostpointercapture", lost);
        scroller.addEventListener("scroll", schedule, { passive: true });
        window.addEventListener("blur", abort);
        window.addEventListener("keydown", escape, true);
        cancel.current = abort;
    }

    function allowClick(detail: number) {
        const allowed = detail === 0 || !suppressClick.current;
        suppressClick.current = false;
        return allowed;
    }
    return { begin, allowClick };
}

export function snapCutTime(value: number, min: number, max: number, anchors: number[], tolerance: number, length = 0) {
    const time = Math.round(Math.max(min, Math.min(max, value)));
    let nearest = time;
    let distance = tolerance;
    for (const anchor of anchors) {
        for (const candidate of length ? [anchor, anchor - length] : [anchor]) {
            const gap = Math.abs(time - candidate);
            if (candidate >= min && candidate <= max && gap < distance) {
                nearest = candidate;
                distance = gap;
            }
        }
    }
    return nearest;
}
