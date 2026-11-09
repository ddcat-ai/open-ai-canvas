import { ArrowLeft, Coins, Gem, Zap } from "lucide-react";
import { useNavigate } from "react-router";

import { WorkspaceWalletModal } from "@/components/layout/workspace-wallet-modal";
import { formatCredits } from "@/constant/credits";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { useUserStore } from "@/stores/use-user-store";
import "./credits-market-page.css";

/** 独立积分超市页：只有积分充值与订阅套餐两个入口，购买仍复用积分中心收银链路。 */
export function CreditsMarketPage() {
    const navigate = useNavigate();
    const user = useUserStore((state) => state.user);
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const { availableMicrocredits } = useWalletBalance(user?.id, creditsEnabled);
    const balance = availableMicrocredits === null ? "--" : formatCredits(availableMicrocredits, 2);

    return (
        <main className="credits-market-page">
            <div className="credits-market-page-bar">
                <button type="button" className="credits-market-back" onClick={() => navigate("/")}>
                    <ArrowLeft aria-hidden="true" />
                    返回
                </button>
                <span className="credits-market-page-title">
                    <Gem aria-hidden="true" />
                    积分超市
                </span>
                <span className="credits-market-page-balance" title={`可用积分 ${balance}`}>
                    <Zap aria-hidden="true" />
                    {balance}
                </span>
            </div>

            <section className="credits-market-hero" aria-labelledby="credits-market-title">
                <span className="credits-market-eyebrow">CREDITS MARKET</span>
                <h1 id="credits-market-title">积分超市</h1>
                <p>为创作补充积分，或选择订阅套餐与存储空间。</p>
                <div className="credits-market-hero-meta">
                    <span><Coins aria-hidden="true" />1 积分 = 1 元</span>
                    <span>积分永久有效，不清零</span>
                </div>
            </section>

            <section className="credits-market-body">
                {creditsEnabled ? (
                    <WorkspaceWalletModal open onClose={() => navigate("/")} marketMode standalone initialTab="topup" />
                ) : (
                    <div className="credits-market-disabled">当前账号未开放积分功能。</div>
                )}
            </section>
        </main>
    );
}
