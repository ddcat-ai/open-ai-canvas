export type ProtocolUpstreamKind = "official" | "relay";

export function protocolUpstreamKind(kind?: ProtocolUpstreamKind): ProtocolUpstreamKind {
    return kind === "official" ? "official" : "relay";
}

export const protocolUpstreamLabels = { official: "官方", relay: "中转" } as const;
