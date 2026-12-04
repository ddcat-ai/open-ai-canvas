import { useEffect, useState } from "react";
import { quoteModel, type LogicalModelQuote, type ModelQuoteRequest } from "@/services/api/logical-models";
import { schedulePriceRefresh } from "./model-price-boundary";

export function useModelQuote(request: ModelQuoteRequest | undefined, userId?: string) {
    const key = request && userId ? JSON.stringify([userId, request]) : "";
    const [state, setState] = useState<{ key: string; quote?: LogicalModelQuote }>({ key: "" });
    useEffect(() => {
        if (!key) return;
        const [, currentRequest] = JSON.parse(key) as [string, ModelQuoteRequest];
        const controller = new AbortController();
        let cancelRefresh: (() => void) | undefined;
        const load = async () => {
            setState({ key });
            try {
                const { quote } = await quoteModel(currentRequest, controller.signal);
                if (controller.signal.aborted) return;
                setState({ key, quote });
                cancelRefresh = schedulePriceRefresh(quote.nextPriceChangeAt, load);
            } catch {
                // The server quote is unavailable. A later selection requests it again.
            }
        };
        void load();
        return () => {
            controller.abort();
            cancelRefresh?.();
        };
    }, [key]);
    return key && state.key === key ? state.quote : undefined;
}
