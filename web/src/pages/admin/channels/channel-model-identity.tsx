import { ModelIcon } from "@/components/model-picker";
import { AdminFieldTag, AdminRecordCell } from "@/pages/admin/ui/record";
import { ChannelModel } from "@/services/api/admin-channels";

const capabilityNames = { text: "文本", image: "图片", video: "视频", audio: "音频", "": "待配置" };

export function ChannelModelIdentity({ item }: { item: ChannelModel }) {
    const name = item.displayName || item.modelKey;
    const identifiers = [item.category || "未分类", name !== item.modelKey && item.modelKey, item.providerModelKey && item.providerModelKey !== item.modelKey && `上游 ${item.providerModelKey}`, item.channelLabel && `渠道展示名 ${item.channelLabel}`]
        .filter(Boolean)
        .join(" · ");
    return (
        <div className="flex min-w-0 items-center gap-2">
            <span className="admin-channel-model-icon">
                <ModelIcon model={item.modelKey} icon={item.icon} />
            </span>
            <AdminRecordCell
                primary={
                    <span className="flex min-w-0 items-center gap-1.5">
                        <AdminFieldTag>{capabilityNames[item.capability]}</AdminFieldTag>
                        <span className="truncate" title={name}>
                            {name}
                        </span>
                    </span>
                }
                secondary={
                    identifiers && (
                        <span className="font-mono" title={identifiers}>
                            {identifiers}
                        </span>
                    )
                }
            />
        </div>
    );
}
