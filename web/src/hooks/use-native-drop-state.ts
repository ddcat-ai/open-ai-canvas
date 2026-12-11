import { useCallback, useEffect, useRef, useState } from "react";

// Native drags can end outside the document without a drop or dragend event.
export function useNativeDropState<T = boolean>(onReset?: () => void, inactive = false as T) {
    const [active, setActive] = useState<T>(inactive);
    const activeRef = useRef<T>(inactive);
    const resetRef = useRef(onReset);
    resetRef.current = onReset;
    const timeout = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
    const setDropActive = useCallback(
        function update(value: T) {
            activeRef.current = value;
            clearTimeout(timeout.current);
            setActive(value);
            if (Object.is(value, inactive)) {
                resetRef.current?.();
            } else {
                timeout.current = setTimeout(() => update(inactive), 1500);
            }
        },
        [inactive],
    );

    useEffect(() => {
        const reset = () => {
            if (!Object.is(activeRef.current, inactive)) setDropActive(inactive);
        };
        const renew = () => {
            if (Object.is(activeRef.current, inactive)) return;
            clearTimeout(timeout.current);
            timeout.current = setTimeout(reset, 1500);
        };
        const leave = (event: DragEvent) => {
            if (!event.relatedTarget && (event.clientX <= 0 || event.clientY <= 0 || event.clientX >= window.innerWidth || event.clientY >= window.innerHeight)) reset();
        };
        const escape = (event: KeyboardEvent) => {
            if (event.key === "Escape") reset();
        };
        const hide = () => {
            if (document.hidden) reset();
        };
        // Capture observes drops even when an editor or reference chip consumes them.
        const endEvents = ["drop", "dragend", "pointerdown", "pointerup", "blur", "pagehide"] as const;
        for (const type of endEvents) window.addEventListener(type, reset, true);
        window.addEventListener("dragover", renew, true);
        window.addEventListener("dragleave", leave, true);
        window.addEventListener("keydown", escape, true);
        document.addEventListener("visibilitychange", hide);
        return () => {
            clearTimeout(timeout.current);
            for (const type of endEvents) window.removeEventListener(type, reset, true);
            window.removeEventListener("dragover", renew, true);
            window.removeEventListener("dragleave", leave, true);
            window.removeEventListener("keydown", escape, true);
            document.removeEventListener("visibilitychange", hide);
        };
    }, [inactive, setDropActive]);

    return [active, setDropActive] as const;
}
