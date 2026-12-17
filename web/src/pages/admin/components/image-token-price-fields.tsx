import { Button, Form, InputNumber, type FormInstance } from "antd";
import type { ChannelModelFormValues } from "./channel-model-editor-form";
import { openAIGptImage26OfficialPricing } from "@/lib/image-token-pricing";

export function ImageTokenPriceFields({ index, form, unit, cost = false }: { index: number; form: FormInstance<ChannelModelFormValues>; unit: string; cost?: boolean }) {
    const key = cost ? "costImageTokenPricing" : "imageTokenPricing";
    const gridClass = cost ? "admin-price-tier-cost-grid admin-price-tier-cost-token-grid" : "admin-price-tier-token-grid";
    return (
        <>
            <div className={gridClass}>
                <Form.Item className="mb-0" name={[index, key, "textInputPrice"]} label={`文本输入 ${unit} / 百万 Token`} rules={[{ required: true, message: "请输入文本输入单价，免费请填 0" }]}>
                    <InputNumber className="w-full" min={0} max={1_000_000} precision={6} step={0.1} />
                </Form.Item>
                <Form.Item
                    className="mb-0"
                    name={[index, key, "imageInputPrice"]}
                    label={`图片输入 ${unit} / 百万 Token`}
                    tooltip="参考图、编辑源图与蒙版等输入图片消耗的 Token（input_tokens_details.image_tokens）。"
                    rules={[{ required: true, message: "请输入图片输入单价，免费请填 0" }]}
                >
                    <InputNumber className="w-full" min={0} max={1_000_000} precision={6} step={0.1} />
                </Form.Item>
                <Form.Item
                    className="mb-0"
                    name={[index, key, "textOutputPrice"]}
                    label={`文本输出 ${unit} / 百万 Token`}
                    tooltip="模型输出的辅助或规划文本 Token（output_tokens_details.text_tokens）。历史 gpt-image-1.5 为 10 USD / 百万；不单独计费请填 0。"
                    rules={[{ required: true, message: "请输入文本输出单价，免费请填 0" }]}
                >
                    <InputNumber className="w-full" min={0} max={1_000_000} precision={6} step={0.1} />
                </Form.Item>
                <Form.Item
                    className="mb-0"
                    name={[index, key, "imageOutputPrice"]}
                    label={`图片输出 ${unit} / 百万 Token`}
                    tooltip="生成图片消耗的 Token（output_tokens_details.image_tokens）；未返回 output_tokens_details 时按总 output_tokens 计费。"
                    rules={[{ required: true, message: "请输入图片输出单价，免费请填 0" }]}
                >
                    <InputNumber className="w-full" min={0} max={1_000_000} precision={6} step={0.1} />
                </Form.Item>
                <Form.Item
                    className="mb-0"
                    name={[index, key, "cachedTextInputPrice"]}
                    label={`缓存文本输入 ${unit} / 百万（可选）`}
                    tooltip="OpenAI 独立 Images API 不适用缓存折扣，仅 Responses API 或返回缓存明细的网关会触发。留空或填 0 表示 0。"
                    initialValue={0}
                >
                    <InputNumber className="w-full" min={0} max={1_000_000} precision={6} step={0.1} placeholder="0" />
                </Form.Item>
                <Form.Item
                    className="mb-0"
                    name={[index, key, "cachedImageInputPrice"]}
                    label={`缓存图片输入 ${unit} / 百万（可选）`}
                    tooltip="OpenAI 独立 Images API 不适用缓存折扣，仅 Responses API 或返回缓存明细的网关会触发。留空或填 0 表示 0。"
                    initialValue={0}
                >
                    <InputNumber className="w-full" min={0} max={1_000_000} precision={6} step={0.1} placeholder="0" />
                </Form.Item>
            </div>
            {!cost ? (
                <div className="admin-price-tier-helper col-span-full" role="note">
                    <strong>OpenAI 图片 Token 计费</strong>
                    <span>
                        提交时按提示词、参考图张数、画质/尺寸和数量保守估算并预留积分，完成后按上游返回的真实 <code>usage</code> 明细多退少补；缺失用量或明细冲突时进入待核对。缓存输入价仅在 Responses API 或返回缓存明细的网关生效。
                    </span>
                    {unit === "USD" ? (
                        <div>
                            <Button onClick={() => form.setFieldValue(["priceTiers", index, key], openAIGptImage26OfficialPricing())}>填入 GPT Image 2.6 官方公开价</Button>
                            <span className="ml-2 text-xs text-muted-foreground">文本输出单价留空，请按官方账单核实后填写（历史 gpt-image-1.5 为 10 USD/百万，不计费填 0）。</span>
                        </div>
                    ) : null}
                </div>
            ) : null}
        </>
    );
}
