import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { ImageOff } from "lucide-react";

import { getActiveUserScope } from "@/lib/user-scope";
import { getResourceAccess, resolveResourceAccessURL } from "@/services/api/resources";

const THUMBNAIL_RECHECK_LIMIT = 3;
const THUMBNAIL_RECHECK_INTERVAL_MS = 2000;

export type ObserveStoryboardCard = (card: HTMLElement, onVisible: (visible: boolean) => void) => () => void;

export function useStoryboardThumbnailVisibility(gridRef: RefObject<HTMLDivElement | null>) {
    const [cards] = useState(() => new Map<Element, (visible: boolean) => void>());
    const observerRef = useRef<IntersectionObserver | null>(null);
    const attachGrid = useCallback(
        (grid: HTMLDivElement | null) => {
            if (!grid) return;
            gridRef.current = grid;
            const observer =
                typeof IntersectionObserver === "undefined"
                    ? null
                    : new IntersectionObserver(
                          (entries) => {
                              for (const entry of entries) cards.get(entry.target)?.(entry.isIntersecting);
                          },
                          { root: grid.closest(".drama-scroll") },
                      );
            observerRef.current = observer;
            for (const card of cards.keys()) observer?.observe(card);
            return () => {
                observer?.disconnect();
                observerRef.current = null;
                gridRef.current = null;
            };
        },
        [cards, gridRef],
    );
    const observeCard = useCallback<ObserveStoryboardCard>(
        (card, onVisible) => {
            cards.set(card, onVisible);
            observerRef.current?.observe(card);
            return () => {
                cards.delete(card);
                observerRef.current?.unobserve(card);
            };
        },
        [cards],
    );
    return { attachGrid, observeCard };
}

export function StoryboardThumbnail({ resourceId, alt, visible }: { resourceId: string; alt: string; visible: boolean }) {
    const scope = getActiveUserScope();
    const identity = `${scope}:${resourceId}`;
    const [resolved, setResolved] = useState<{ identity: string; src: string }>();
    const settled = resolved?.identity === identity;

    useEffect(() => {
        if (!visible || settled) return;
        let active = true;
        let recheck: ReturnType<typeof setTimeout> | undefined;
        let originalSrc = "";
        const isCurrent = () => active && getActiveUserScope() === scope;
        const load = async (attempt: number) => {
            if (!isCurrent()) return;
            try {
                const access = await getResourceAccess(`resource:${resourceId}`, "display", "thumbnail", "", { forceRefresh: attempt > 0 });
                if (!isCurrent()) return;
                const src = resolveResourceAccessURL(access.url);
                const pending = access.fallbackReason === "thumbnail_processing" || access.fallbackReason === "thumbnail_queue_full";
                if (pending && attempt < THUMBNAIL_RECHECK_LIMIT) {
                    originalSrc = src;
                    const delay = Math.max(Date.parse(access.refreshAt) - Date.now(), THUMBNAIL_RECHECK_INTERVAL_MS * (attempt + 1));
                    recheck = setTimeout(() => void load(attempt + 1), delay);
                    return;
                }
                setResolved({ identity, src });
            } catch {
                if (isCurrent()) setResolved({ identity, src: originalSrc });
            }
        };
        void load(0);
        return () => {
            active = false;
            clearTimeout(recheck);
        };
    }, [identity, resourceId, scope, settled, visible]);

    if (!settled) return null;
    if (!resolved.src) {
        const label = alt ? `${alt}缩略图不可用` : "缩略图不可用";
        return (
            <span className="drama-sg-thumb-empty" role="img" aria-label={label} title={label}>
                <ImageOff className="size-3.5" aria-hidden />
            </span>
        );
    }
    return <img src={resolved.src} alt={alt} loading="lazy" decoding="async" draggable={false} onError={() => setResolved({ identity, src: "" })} />;
}
