import { useEffect, useState } from "react";
import { quoteModel, type LogicalModelQuote, type ModelQuoteRequest } from "@/services/api/logical-models";
import { useUserStore } from "@/stores/use-user-store";

// 附件时长或模型变化的首帧就要丢弃旧报价，避免用前一次请求的金额覆盖本地预估。
export function useCurrentModelQuote(request: ModelQuoteRequest | undefined, enabled: boolean) {
    const userId = useUserStore((state) => state.user?.id);
    const key = enabled && request ? JSON.stringify([userId, request]) : undefined;
    const [result, setResult] = useState<{ key: string; quote: LogicalModelQuote }>();
    useEffect(() => {
        setResult(undefined);
        if (!key || !request) return;
        const controller = new AbortController();
        quoteModel(request, controller.signal)
            .then(({ quote }) => {
                if (!controller.signal.aborted) setResult({ key, quote });
            })
            .catch(() => {
                if (!controller.signal.aborted) setResult(undefined);
            });
        return () => controller.abort();
        // 请求对象由画布逐帧重建，key 已包含完整的报价参数。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [key]);
    return result && result.key === key ? result.quote : undefined;
}
