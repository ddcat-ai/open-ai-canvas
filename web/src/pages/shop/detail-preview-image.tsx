import { useEffect, useRef, useState, type ImgHTMLAttributes, type ReactNode } from "react";
import { resourceVariantUrl } from "@/services/api/resources";
import { prepareCanvasImage } from "@/services/canvas-image-loader";

type Props = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "srcSet"> & {
    resourceId: string;
    variant?: "thumbnail-small" | "thumbnail";
};

// Retain the card's grid space, but don't mount hundreds of invisible tooltips
// and action buttons while the initial history receipts are being restored.
export function DetailResultContent({ children }: { children: ReactNode }) {
    const ref = useRef<HTMLDivElement>(null);
    const [visible, setVisible] = useState(false);
    useEffect(() => {
        if (!ref.current || typeof IntersectionObserver === "undefined") {
            setVisible(true);
            return;
        }
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) {
                    setVisible(true);
                    observer.disconnect();
                }
            },
            { rootMargin: "120px" },
        );
        observer.observe(ref.current);
        return () => observer.disconnect();
    }, []);
    return (
        <div ref={ref} style={{ position: "absolute", inset: 0 }}>
            {visible ? children : null}
        </div>
    );
}

// Native lazy loading may fetch several screens of history ahead. Keep those
// requests out of the way of the images the user is actually looking at.
export function DetailPreviewImage({ resourceId, variant = "thumbnail-small", ...props }: Props) {
    const ref = useRef<HTMLImageElement>(null);
    const [visible, setVisible] = useState(false);
    const [fallbackFor, setFallbackFor] = useState("");
    const [preparedFor, setPreparedFor] = useState("");
    useEffect(() => {
        const image = ref.current;
        if (!image || typeof IntersectionObserver === "undefined") {
            setVisible(true);
            return;
        }
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) {
                    setVisible(true);
                    observer.disconnect();
                }
            },
            { rootMargin: "120px" },
        );
        observer.observe(image);
        return () => observer.disconnect();
    }, [resourceId]);
    useEffect(() => {
        if (!visible || variant !== "thumbnail") return;
        const controller = new AbortController();
        // Opening the workbench reuses the card's cached small preview at once.
        // Swap in the larger preview only after it has downloaded and decoded.
        void prepareCanvasImage(resourceVariantUrl(resourceId, "thumbnail"), controller.signal)
            .then(() => {
                if (!controller.signal.aborted) setPreparedFor(resourceId);
            })
            .catch(() => {
                /* Keep the small preview available on slow/error paths. */
            });
        return () => controller.abort();
    }, [resourceId, variant, visible]);
    const requested = fallbackFor === resourceId || (variant === "thumbnail" && preparedFor === resourceId) ? "thumbnail" : "thumbnail-small";
    return (
        <img
            {...props}
            ref={ref}
            src={visible ? resourceVariantUrl(resourceId, requested) : undefined}
            decoding="async"
            onError={(event) => {
                // A missing small derivative may retry the normal preview, never 4K.
                if (requested === "thumbnail-small") setFallbackFor(resourceId);
                else props.onError?.(event);
            }}
        />
    );
}
