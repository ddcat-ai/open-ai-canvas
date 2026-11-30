import { BadgeCheck, Route } from "lucide-react";

import { protocolUpstreamKind, protocolUpstreamLabels, type ProtocolUpstreamKind } from "@/lib/plugins/protocol-upstream";

export function ProtocolUpstreamTag({ kind }: { kind?: ProtocolUpstreamKind }) {
    const upstream = protocolUpstreamKind(kind);
    const official = upstream === "official";
    const Icon = official ? BadgeCheck : Route;
    return (
        <span
            title={official ? "对接模型厂商的官方接口" : "第三方、兼容或尚未确认的接口"}
            className={`inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-sm px-1.5 py-0.5 text-[var(--fs-micro)] font-medium ${official ? "bg-status-success/10" : "bg-status-loading/10"}`}
        >
            <Icon aria-hidden="true" className={`size-3.5 ${official ? "text-status-success" : "text-status-loading"}`} />
            {protocolUpstreamLabels[upstream]}
        </span>
    );
}
