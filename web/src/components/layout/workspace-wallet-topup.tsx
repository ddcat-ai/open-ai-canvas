import { Check, Crown, Gift, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { formatCredits } from "@/constant/credits";
import { formatPaymentAmount, type TopupProduct } from "@/services/api/payments";
import "./workspace-wallet-topup.css";

export function MembershipCard({ product, selected, onSelect }: { product: TopupProduct; selected: boolean; onSelect: () => void }) {
    const { t } = useTranslation();
    return (
        <button type="button" className="wallet-membership-card" data-plan={product.id} aria-pressed={selected} disabled={!product.canPurchase} onClick={onSelect}>
            <span className="wallet-membership-heading">
                <span className="wallet-membership-emblem" aria-hidden="true">
                    <Crown />
                </span>
                <strong>{product.name}</strong>
                <span className="wallet-membership-choice" aria-hidden="true">
                    {selected && <Check />}
                </span>
            </span>
            <span className="wallet-membership-rate">
                <b>{formatPaymentAmount(product.amountFen, product.currency)}</b>
                <span>/ {t("membership.duration", { days: product.membershipDays })}</span>
            </span>
            <span className="wallet-membership-benefits">
                <span>
                    <ShieldCheck aria-hidden="true" />
                    {t("membership.access", { group: product.membershipGroup })}
                </span>
                {product.creditsMicrocredits > 0 && (
                    <span>
                        <Gift aria-hidden="true" />
                        {t("membership.cardBonus", { credits: formatCredits(product.creditsMicrocredits, 6) })}
                    </span>
                )}
            </span>
        </button>
    );
}
