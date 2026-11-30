import { ChoiceBrowser } from "./choice-browser";
import { ProtocolUpstreamTag } from "./protocol-upstream-tag";
import type { ModelProtocolDefinition, ProtocolCapability } from "@/lib/model-protocols";
import { protocolUpstreamKind, protocolUpstreamLabels } from "@/lib/plugins/protocol-upstream";

export function ModelProtocolBrowser({
    capability,
    protocols,
    ...props
}: {
    capability?: ProtocolCapability;
    protocols: ModelProtocolDefinition[];
    value?: string;
    onChange?: (value: string) => void;
    loading?: boolean;
    error?: string;
    disabled?: boolean;
    id?: string;
}) {
    const options = protocols
        .filter((protocol) => (!capability || protocol.capability === capability) && protocol.enabled !== false)
        .map((protocol) => ({
            value: protocol.value,
            label: protocol.label,
            badge: <ProtocolUpstreamTag kind={protocol.upstreamKind} />,
            subtitle: protocol.create,
            vendor: protocol.vendor,
            searchText: [protocol.value, protocol.version, protocolUpstreamLabels[protocolUpstreamKind(protocol.upstreamKind)]].filter(Boolean).join(" "),
            details: [
                ...(protocol.version ? [{ label: "当前安装版本", value: protocol.version }] : []),
                { label: "请求", value: <code>{protocol.create}</code> },
                { label: "请求体", value: protocol.contentType },
                { label: "响应", value: protocol.poll ? "异步轮询" : "同步响应" },
                { label: "来源", value: protocol.media },
                ...(protocol.imageParameters ? [{ label: "图片参数", value: protocol.imageParameters.map((p) => p.label).join("、") }] : []),
            ],
        }));

    return <ChoiceBrowser key={capability || "all"} {...props} label="调用协议" placeholder="搜索协议名称、厂商或请求路径" options={options} />;
}
