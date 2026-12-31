import { useLayoutEffect, type RefObject } from "react";
import { canvasConnectionGlareStyle, canvasConnectionTilt } from "@/lib/canvas/canvas-connection-tilt";

/** Track captured connection pointers without re-rendering the node's media. */
export function useCanvasConnectionTilt(nodeRef: RefObject<HTMLDivElement | null>, shellRef: RefObject<HTMLDivElement | null>, initial: ReturnType<typeof canvasConnectionTilt>) {
    const active = Boolean(initial);
    const { rotateX = 0, rotateY = 0, glareX = "50%", glareY = "50%" } = initial || {};

    useLayoutEffect(() => {
        const node = nodeRef.current;
        const shell = shellRef.current;
        if (!node || !shell || !active) return;
        const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
        const writesReduced = () => reducedMotion.matches || Boolean(node.closest(".no-motion"));
        let frame: number | null = null;
        let pointer: { x: number; y: number } | null = null;
        const write = (tilt: NonNullable<typeof initial>) => {
            shell.style.setProperty("--connection-tilt-x", `${tilt.rotateX}deg`);
            shell.style.setProperty("--connection-tilt-y", `${tilt.rotateY}deg`);
            shell.style.setProperty("--connection-glare-x", tilt.glareX);
            shell.style.setProperty("--connection-glare-y", tilt.glareY);
        };
        const clear = () => {
            shell.style.removeProperty("--connection-tilt-x");
            shell.style.removeProperty("--connection-tilt-y");
            shell.style.removeProperty("--connection-glare-x");
            shell.style.removeProperty("--connection-glare-y");
        };
        const update = () => {
            frame = null;
            if (!pointer) return;
            // Measure the flat outer node: measuring the rotating shell feeds its
            // transformed bounds back into the next angle and causes edge jitter.
            const rect = node.getBoundingClientRect();
            const tilt = canvasConnectionTilt({ position: { x: rect.left, y: rect.top }, width: rect.width, height: rect.height }, pointer);
            const glare = canvasConnectionGlareStyle({ position: { x: rect.left, y: rect.top }, width: rect.width, height: rect.height }, pointer);
            if (tilt && glare) {
                shell.style.setProperty("--connection-tilt-x", writesReduced() ? "0deg" : `${tilt.rotateX}deg`);
                shell.style.setProperty("--connection-tilt-y", writesReduced() ? "0deg" : `${tilt.rotateY}deg`);
                shell.style.setProperty("--connection-glare-x", glare.glareX);
                shell.style.setProperty("--connection-glare-y", glare.glareY);
            } else clear();
        };
        const syncMotionPreference = () => {
            if (pointer) {
                if (frame !== null) window.cancelAnimationFrame(frame);
                frame = null;
                update();
                return;
            }
            if (writesReduced()) {
                shell.style.setProperty("--connection-glare-x", glareX);
                shell.style.setProperty("--connection-glare-y", glareY);
                shell.style.setProperty("--connection-tilt-x", "0deg");
                shell.style.setProperty("--connection-tilt-y", "0deg");
            } else write({ rotateX, rotateY, glareX, glareY });
        };
        syncMotionPreference();
        const move = (event: PointerEvent) => {
            if (!event.isPrimary) return;
            pointer = { x: event.clientX, y: event.clientY };
            if (writesReduced()) {
                if (frame !== null) window.cancelAnimationFrame(frame);
                frame = null;
                update();
                return;
            }
            if (frame === null) frame = window.requestAnimationFrame(update);
        };
        window.addEventListener("pointermove", move, { passive: true });
        reducedMotion.addEventListener("change", syncMotionPreference);
        return () => {
            window.removeEventListener("pointermove", move);
            reducedMotion.removeEventListener("change", syncMotionPreference);
            if (frame !== null) window.cancelAnimationFrame(frame);
            clear();
        };
    }, [nodeRef, shellRef, active, rotateX, rotateY, glareX, glareY]);
}
