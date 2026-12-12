import { useEffect, useRef } from "react";
import { getActiveUserScope } from "@/lib/user-scope";
import { paintDetailJoin } from "@/pages/ecommerce/detail-seam";
import { getResourceBlob, resourceStorageKey } from "@/services/api/resources";

const MAX_JOIN_BLOB_CACHE = 24;
const joinBlobCache = new Map<string, Promise<Blob | null>>();

function loadCorsDetailBlob(resourceId: string): Promise<Blob | null> {
    if (!resourceId) return Promise.resolve(null);
    const key = `${getActiveUserScope()}:${resourceId}`;
    const cached = joinBlobCache.get(key);
    if (cached) {
        joinBlobCache.delete(key);
        joinBlobCache.set(key, cached);
        return cached;
    }
    const request = (async () => {
        const storageKey = resourceStorageKey(resourceId);
        try {
            const thumb = await getResourceBlob(storageKey, "browser-process", "thumbnail");
            if (thumb) return thumb;
        } catch {
            // Fall through to authenticated same-origin proxy bytes when CDN/thumbnail lacks CORS.
        }
        try {
            return await getResourceBlob(storageKey, "ecommerce-export");
        } catch {
            return null;
        }
    })().then((blob) => {
        if (!blob && joinBlobCache.get(key) === request) joinBlobCache.delete(key);
        return blob;
    });
    joinBlobCache.set(key, request);
    if (joinBlobCache.size > MAX_JOIN_BLOB_CACHE) {
        const oldest = joinBlobCache.keys().next().value;
        if (oldest !== undefined) joinBlobCache.delete(oldest);
    }
    return request;
}

// Use the images already loaded by the editor; the overlay occupies no layout
// space and leaves the original coordinate system intact for OCR and edits.
// When a cross-origin CDN/OSS redirect taints the canvas, transparently fetch
// CORS-safe bytes so every workbench seam still renders smoothly.
export function DetailJoinPreview({ above, below }: { above: string; below: string }) {
    const ref = useRef<HTMLCanvasElement>(null);
    useEffect(() => {
        const canvas = ref.current;
        const section = canvas?.parentElement;
        const a = section?.previousElementSibling?.querySelector("img");
        const b = section?.querySelector("img");
        if (!canvas || !a || !b) return;
        let cancelled = false;
        let paintSeq = 0;

        const paintFromBlobs = async (seq: number, targetWidth: number) => {
            const [blobA, blobB] = await Promise.all([loadCorsDetailBlob(above), loadCorsDetailBlob(below)]);
            if (cancelled || seq !== paintSeq || !blobA || !blobB) return;
            let bmpA: ImageBitmap | null = null;
            let bmpB: ImageBitmap | null = null;
            try {
                [bmpA, bmpB] = await Promise.all([createImageBitmap(blobA), createImageBitmap(blobB)]);
                if (cancelled || seq !== paintSeq) return;
                const width = Math.min(1200, Math.max(targetWidth, bmpA.width, bmpB.width));
                canvas.hidden = !paintDetailJoin(canvas, bmpA, bmpB, width);
            } finally {
                bmpA?.close();
                bmpB?.close();
            }
        };

        canvas.hidden = true;
        const paint = () => {
            if (!a.complete || !b.complete || !a.naturalWidth || !b.naturalWidth) return;
            const seq = ++paintSeq;
            const width = Math.min(1200, Math.max(a.naturalWidth, b.naturalWidth));
            try {
                canvas.hidden = !paintDetailJoin(canvas, a, b, width);
            } catch (error) {
                if (!(error instanceof DOMException && error.name === "SecurityError")) throw error;
                void paintFromBlobs(seq, width).catch(() => {
                    if (!cancelled && seq === paintSeq) canvas.hidden = true;
                });
            }
        };
        paint();
        a.addEventListener("load", paint);
        b.addEventListener("load", paint);
        return () => {
            cancelled = true;
            paintSeq++;
            a.removeEventListener("load", paint);
            b.removeEventListener("load", paint);
        };
    }, [above, below]);
    return <canvas className="sdwb-join" aria-hidden="true" hidden ref={ref} />;
}
