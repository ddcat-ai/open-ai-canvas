import { Navigate, useSearchParams } from "react-router";

/**
 * 保留 /bridge/pair 深链兼容桌面客户端与 CLI：直接跳转到 /bridge 并自动弹出配对弹窗。
 */
export default function BridgePairPage() {
    const [searchParams] = useSearchParams();
    const rawCode = (searchParams.get("code") || "").trim();
    const target = rawCode ? `/bridge?pair=${encodeURIComponent(rawCode)}` : "/bridge?pair=1";

    return <Navigate to={target} replace />;
}
