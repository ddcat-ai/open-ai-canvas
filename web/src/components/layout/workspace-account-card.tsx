import { Button } from "antd";
import { ArrowUpRight, Coins, Gem, Gift, LogOut, RefreshCw, Settings, Share2, ShieldCheck } from "lucide-react";
import { Link } from "react-router";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { useWorkspaceLogout } from "@/hooks/use-workspace-logout";
import { useSubscriptionQuota } from "@/hooks/use-subscription-quota";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { formatCredits } from "@/constant/credits";
import { useUserStore } from "@/stores/use-user-store";
import { UserAvatar } from "./user-avatar";
import { UserGroupAvatarRing, UserGroupBadge } from "./user-group-badge";
import "./workspace-account-card.css";

/** 同一账户卡片用于顶部和侧栏；余额与退出均复用真实服务。 */
export function WorkspaceAccountCard({ onWallet, onNavigate }: { onWallet: () => void; onNavigate: () => void }) {
    const user = useUserStore((state) => state.user);
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const subscriptionsEnabled = useUserStore((state) => state.features.subscriptionsEnabled);
    const referralAvailable = useUserStore((state) => state.referralAvailable);
    const { availableMicrocredits, refreshing, refresh } = useWalletBalance(user?.id, creditsEnabled);
    const { subscription, planCredits } = useSubscriptionQuota(user?.id, subscriptionsEnabled);
    const { handleLogout, loggingOut } = useWorkspaceLogout();
    if (!user) return null;
    return <section className="workspace-account-card" aria-label="我的账户">
        <header className="workspace-account-card-identity">
            <UserGroupAvatarRing><UserAvatar user={user} className="workspace-account-card-avatar" /></UserGroupAvatarRing>
            <div><strong className="workspace-account-card-name"><span>{user.displayName || user.username}</span><UserGroupBadge /></strong><span>@{user.username}</span></div>
            <em>{user.role === "admin" ? "管理员" : "创作者"}</em>
        </header>
        {creditsEnabled ? <div className="workspace-account-card-wallet">
            <div className="workspace-account-card-balance"><span><Coins />可用积分</span><strong>{availableMicrocredits === null ? "—" : (availableMicrocredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 2 })}</strong></div>
            {availableMicrocredits === null ? <Button size="small" loading={refreshing} icon={<RefreshCw />} onClick={() => void refresh()}>刷新余额</Button> : <button type="button" onClick={onWallet}>充值 / 兑换<ArrowUpRight /></button>}
        </div> : null}
        {subscriptionsEnabled ? <button type="button" className="workspace-account-card-plan" onClick={() => { onNavigate(); openWorkspaceWallet({ tab: "plans" }); }}>
            <Gem /><span><strong>{subscription?.planName || "订阅套餐"}</strong><small>{subscription ? `剩余 ${formatCredits(planCredits)} 套餐积分 · ${new Date(subscription.expireAt).toLocaleDateString("zh-CN")} 到期` : "查看套餐与权益"}</small></span><ArrowUpRight />
        </button> : null}
        <nav className="workspace-account-card-actions" aria-label="账户操作">
            <Link to="/settings?section=profile" onClick={onNavigate}><Settings /><span>账户与设置</span><ArrowUpRight /></Link>
            <Link to="/invite" onClick={onNavigate}><Gift /><span>邀请与奖励</span><ArrowUpRight /></Link>
            {referralAvailable ? <Link to="/referral" onClick={onNavigate}><Share2 /><span>推广中心</span><ArrowUpRight /></Link> : null}
            {user.role === "admin" ? <Link to="/admin" onClick={onNavigate}><ShieldCheck /><span>管理员后台</span><ArrowUpRight /></Link> : null}
            <Button danger type="text" icon={<LogOut />} loading={loggingOut} onClick={() => void handleLogout()}>退出登录</Button>
        </nav>
    </section>;
}
