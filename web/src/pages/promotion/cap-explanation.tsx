import { Alert, Descriptions } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatPromotionCredits, promotionDecimal, promotionSpec, type PromotionSummary } from "@/services/api/promotion";

export function PromotionCapExplanation({ row, month, onClose }: { row?: PromotionSummary; month?: string; onClose: () => void }) {
    const reason = !row
        ? ""
        : row.profitBasisPoints === 0
          ? "这组订单结算时适用的毛利分配上限为 0%，因此返利上限和计入收益均为 0 元。"
          : promotionDecimal(row.capLimitYuan) === "0"
            ? "这组订单的可分配毛利为 0，因此返利上限和计入收益均为 0 元。毛利为零或亏损的订单不产生推广返利。"
            : promotionDecimal(row.capReductionYuan) === "0"
              ? "按约定比例计算的返利刚好达到适用上限，本组收益没有被扣减。"
              : "按约定比例计算的返利超过了这组订单适用的分润上限，因此按上限计入收益，超出的部分不计入。";
    return (
        <AppModal title="为什么已达上限？" open={Boolean(row)} onCancel={onClose} onOk={onClose} okText="我知道了" cancelButtonProps={{ style: { display: "none" } }} width={620}>
            {row && (
                <div className="space-y-5">
                    <div>
                        <p className="font-semibold break-all">{row.model || "未记录模型"}</p>
                        <p className="mt-1 text-sm text-muted-foreground break-all">
                            {month} · {row.customerLabel} · {row.orderCount} 次调用
                        </p>
                    </div>
                    <Alert type="info" showIcon title="本组收益按上限计入" description={reason} />
                    <Descriptions
                        size="small"
                        column={1}
                        items={[
                            { key: "spec", label: "消费规格", children: promotionSpec(row.usageSpecJson) },
                            { key: "consumption", label: "实际消费", children: `${formatPromotionCredits(row.microcredits)} 积分（10 积分 = 1 元）` },
                            { key: "rate", label: "约定返利比例", children: `${row.rateBasisPoints / 100}%` },
                            { key: "nominal", label: "按比例可得", children: `¥${promotionDecimal(row.nominalYuan)}` },
                            { key: "limit", label: "本组上限合计", children: `¥${promotionDecimal(row.capLimitYuan)}` },
                            { key: "reduction", label: "超出上限未计入", children: `¥${promotionDecimal(row.capReductionYuan)}` },
                            { key: "earned", label: "实际计入收益", children: <strong>¥{promotionDecimal(row.commissionYuan)}</strong> },
                            { key: "rule", label: "本组适用规则", children: `每笔返利最高为该笔毛利的 ${row.profitBasisPoints / 100}%（历史规则 v${row.capPolicyVersion}）` },
                        ]}
                    />
                    <div className="space-y-2 border-t border-border pt-3 text-sm text-muted-foreground">
                        <p>毛利 = 实际消费金额 − 上游成本。每笔返利取“按约定比例计算的金额”和“该笔毛利上限”中较低的金额。</p>
                        <p>以上金额为这组 {row.orderCount} 次调用的合计，先逐笔计算上限，再汇总展示；规则以每笔订单结算时为准，后续调价不改变历史账单。退款调整在对应页签单独列示。</p>
                    </div>
                </div>
            )}
        </AppModal>
    );
}
