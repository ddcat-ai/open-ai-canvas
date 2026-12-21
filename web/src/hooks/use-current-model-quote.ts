import { useEffect, useState } from "react";
import { quoteModel, type LogicalModelQuote, type ModelQuoteRequest } from "@/services/api/logical-models";
import type { ModelChannel } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

export function useQuoteAccountKey() {
    const userId = useUserStore((state) => state.user?.id);
    const group = useUserStore((state) => state.userGroup);
    return [userId, group?.code, group?.ratioBasisPoints, group?.membershipEndsAt];
}

// 附件时长或模型变化的首帧就要丢弃旧报价，避免用前一次请求的金额覆盖本地预估。
export function useCurrentModelQuote(request: ModelQuoteRequest | undefined, enabled: boolean, costs?: ModelChannel["modelCosts"]) {
    const account = useQuoteAccountKey();
    const price = enabled && request ? costs?.find((item) => (request.logicalModelID ? item.logicalModelId === request.logicalModelID : item.model === request.modelKey)) : undefined;
    // 目录刷新可能只更新单价或参考计费开关。仅比较当前模型的价格字段，避免无关配置触发询价。
    const key =
        enabled && request
            ? JSON.stringify([
                  account,
                  request,
                  price?.pricePolicy,
                  price?.billingMode,
                  price?.unitPriceMicrocredits,
                  price?.inputTokenPriceMicrocredits,
                  price?.outputTokenPriceMicrocredits,
                  price?.cachedTokenPriceMicrocredits,
                  price?.cacheWriteTokenPriceMicrocredits,
                  price?.referenceVideoBilling,
                  price?.logicalPriceTiers,
              ])
            : undefined;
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
