import { useEffect, type ReactNode } from "react";
import { useEcommerceVideo, type EcommerceVideoState } from "@/pages/ecommerce/video/use-ecommerce-video";

export function ShopScriptAccess({ workspace, children }: { workspace: "home" | "script"; children: (state: EcommerceVideoState) => ReactNode }) {
    const state = useEcommerceVideo({ draftNamespace: workspace });
    const allowed = Boolean(state.publicConfig) && !state.disabledKinds.includes("viral");
    useEffect(() => {
        if (allowed && state.feature !== "viral") state.setFeature("viral");
    }, [allowed, state.feature, state.setFeature]);
    if (!state.publicConfig && state.publicConfigError)
        return (
            <p role="alert">
                {state.publicConfigError}{" "}
                <button type="button" onClick={() => void state.refreshPublicConfig()}>
                    重试
                </button>
            </p>
        );
    if (state.publicConfig && !allowed) return <p role="status">剧本创作暂未开放</p>;
    if (!allowed || state.feature !== "viral") return <p role="status">正在读取剧本创作配置…</p>;
    return children(state);
}
