import { useEffect, useState, useMemo } from "react";
import { systemModelQuoteRequest } from "@/lib/model-pricing";
import { quoteModel } from "@/services/api/logical-models";
import type { AiConfig } from "@/stores/use-config-store";
export function nearestRatio(width: number | undefined, height: number | undefined, values: string[], fallback: string) {
    if (!width || !height) return fallback;
    const target = width / height;
    let best = fallback;
    let bestDiff = Infinity;
    for (const value of values) {
        const match = /^(\d+(?:\.\d+)?)\s*[:x×]\s*(\d+(?:\.\d+)?)$/i.exec(value);
        if (!match) continue;
        const diff = Math.abs(Math.log(Number(match[1]) / Number(match[2]) / target));
        if (diff < bestDiff) {
            bestDiff = diff;
            best = value;
        }
    }
    return best;
}
export function useImageQuote(config: AiConfig, model: string, size: string, resolution: string, refs: number) {
    const request = useMemo(
        () =>
            systemModelQuoteRequest(config, model, "image", {
                capability: "image",
                input: { textCount: 1, imageCount: refs, referenceImageCount: refs, videoCount: 0, audioCount: 0, characterCount: 0 },
                imageSize: size,
                options: { size, imageResolution: resolution, count: 1 },
            }),
        [config, model, refs, resolution, size],
    );
    const requestKey = JSON.stringify(request) || "";
    const [quote, setQuote] = useState<{ requestKey: string; value: number | null; loading: boolean }>({ requestKey: "", value: null, loading: false });
    useEffect(() => {
        if (!request) {
            setQuote({ requestKey, value: null, loading: false });
            return;
        }
        const controller = new AbortController();
        setQuote({ requestKey, value: null, loading: true });
        const timer = window.setTimeout(() => {
            void quoteModel(request, controller.signal)
                .then((result) => !controller.signal.aborted && setQuote({ requestKey, value: result.quote.amountMicrocredits / 1_000_000, loading: false }))
                .catch(() => !controller.signal.aborted && setQuote({ requestKey, value: null, loading: false }));
        }, 250);
        return () => {
            controller.abort();
            window.clearTimeout(timer);
        };
    }, [request, requestKey]);
    return quote.requestKey === requestKey ? quote : { value: null, loading: Boolean(request) };
}
