import { imageQualityLabel } from "@/lib/image-quality";
import type { ChannelModel, ChannelModelPriceTier } from "@/services/api/wallet";
import { priceCurrencyUnit } from "@/services/api/user-groups";
import { AdminStatusBadge } from "./admin-ui";
import { formatModelMarkup, formatModelPrice, modelPriceFields } from "./channel-model-pricing";

export function ChannelModelCostSummary({ item }: { item: ChannelModel }) {
    const tiers = item.priceTiers?.filter((tier) => tier.enabled) || [];
    if (!tiers.length) return <AdminStatusBadge label="无已启用规格" tone="warning" />;
    const renderTier = (tier: ChannelModelPriceTier) => (
        <div className="admin-model-cost-tier" key={tier.id}>
            <div className="admin-model-cost-spec">{specificationLabel(tier)}</div>
            <div className="admin-model-cost-value">{priceLabel(tier, item.capability, item.priceCurrency)}</div>
        </div>
    );
    return (
        <div className="admin-model-cost-summary">
            {tiers.slice(0, 3).map(renderTier)}
            {tiers.length > 3 ? (
                <details className="admin-model-cost-more">
                    <summary>其余 {tiers.length - 3} 个规格价格</summary>
                    {tiers.slice(3).map(renderTier)}
                </details>
            ) : null}
        </div>
    );
}

function priceLabel(tier: ChannelModelPriceTier, capability: ChannelModel["capability"], currency?: ChannelModel["priceCurrency"]) {
    const saleUnit = priceCurrencyUnit(currency);
    if (tier.billingMode === "token" && tier.imageTokenPricing) {
        const pricing = tier.imageTokenPricing;
        return (
            <div>
                <div>
                    文本入 {formatModelPrice(pricing.textInputPriceMicrocredits)} / 图片入 {formatModelPrice(pricing.imageInputPriceMicrocredits)} {saleUnit} / 百万
                </div>
                <div>
                    文本出 {formatModelPrice(pricing.textOutputPriceMicrocredits)} / 图片出 {formatModelPrice(pricing.imageOutputPriceMicrocredits)} {saleUnit} / 百万
                </div>
                {pricing.cachedTextInputPriceMicrocredits > 0 || pricing.cachedImageInputPriceMicrocredits > 0 ? (
                    <div>
                        缓存：文本 {formatModelPrice(pricing.cachedTextInputPriceMicrocredits)} / 图片 {formatModelPrice(pricing.cachedImageInputPriceMicrocredits)} {saleUnit} / 百万
                    </div>
                ) : null}
                <span className="admin-model-cost-unit">按实际 Token 用量结算 · {tier.costPricing?.configured ? "已配置独立成本" : "未配置成本"}</span>
            </div>
        );
    }
    if (tier.billingMode === "image_usage" && tier.imagePricing) {
        const pricing = tier.imagePricing;
        return (
            <div>
                <div>
                    输入 {formatModelPrice(pricing.inputPriceMicrocredits)} {saleUnit} / 张{pricing.freeInputImages ? `（前 ${pricing.freeInputImages} 张免费）` : ""}
                </div>
                {pricing.outputTiers.map((output, index) => (
                    <div key={index}>
                        输出 {output.maxPixels ? `≤ ${output.maxPixels.toLocaleString()} 像素` : "不限像素"}：{formatModelPrice(output.unitPriceMicrocredits)} {saleUnit} / 张
                    </div>
                ))}
                <span className="admin-model-cost-unit">按实际用量结算 · {tier.costPricing?.configured ? "已配置独立成本" : "未配置成本"}</span>
            </div>
        );
    }
    return modelPriceFields(tier, capability).map(({ key, label, unit }) => {
        const cost = tier.costPricing?.configured ? tier.costPricing[key] : undefined;
        const sale = tier.priceConfigured ? tier[key] : undefined;
        return (
            <div key={key}>
                <span>
                    {label ? `${label} ` : ""}
                    {tier.costPricing?.configured ? formatModelPrice(cost) : "未配置成本"} / {tier.priceConfigured ? formatModelPrice(sale) : "未配置售价"}
                </span>
                {/* 货币计价时售价与积分成本单位不同，加价率依赖分组兑换比例，不在这里推算。 */}
                <span className="admin-model-cost-unit">{saleUnit === "积分" ? `积分 / ${unit} · 加价 ${formatModelMarkup(cost, sale)}` : `成本积分 / 售价 ${saleUnit} · 每${unit}`}</span>
            </div>
        );
    });
}

export function specificationLabel(tier: ChannelModelPriceTier) {
    const selector = tier.selector || {};
    const specific = (value?: string) => (value && value !== "*" ? value : "");
    const operation = specific(selector.operation);
    const resolution = specific(selector.vquality) || specific(tier.resolution);
    const duration = specific(selector.videoSeconds) || (tier.videoSeconds ? String(tier.videoSeconds) : "");
    const operations: Record<string, string> = {
        text_to_image: "文生图",
        image_to_image: "图生图",
        layered_generation: "分层生成",
        layer_decomposition: "拆分已有图",
        text_to_video: "文生视频",
        image_to_video: "图生视频",
        video_to_video: "视频生视频",
        text_generation: "文本生成",
    };
    return (
        [
            operation ? operations[operation] || operation : "",
            imageQualityLabel(specific(selector.quality)),
            imageQualityLabel(specific(selector.resolution)),
            specific(selector.size),
            resolution.toUpperCase(),
            duration ? `${duration} 秒` : "",
            specific(selector.imageCount) ? `${selector.imageCount} 张参考图` : "",
            selector.videoGenerateAudio === "true" ? "有声" : selector.videoGenerateAudio === "false" ? "无声" : "",
        ]
            .filter(Boolean)
            .join(" / ") || "默认规格"
    );
}
