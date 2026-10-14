import { Popover } from "antd";
import { CircleHelp } from "lucide-react";

import { type BenefitSummaryItem } from "@/lib/subscription-display";

// 权益问号（积分中心套餐卡与 /prices 共用）：点击弹出说明气泡；
// 可用范围项展示渠道/模型清单（过长滚动，不拉长气泡），不限制时显示固定文案。

export function BenefitHelpMark({ item }: { item: BenefitSummaryItem }) {
    const content = item.key === "scope" ? scopePopoverContent(item) : item.help;
    if (!content) return null;
    return (
        <Popover
            trigger="click"
            placement="top"
            title={item.label}
            content={<div className="workspace-wallet-plan-help-body">{content}</div>}
            overlayClassName="workspace-wallet-plan-help"
        >
            <button
                type="button"
                className="workspace-wallet-plan-help-mark"
                aria-label={`${item.label}说明`}
                onClick={(event) => event.stopPropagation()}
            >
                <CircleHelp aria-hidden />
            </button>
        </Popover>
    );
}

function scopePopoverContent(item: BenefitSummaryItem) {
    if (item.scopeNames === "all") {
        return <p className="workspace-wallet-plan-help-text">支持所有渠道和模型，可自行前往模型页查看。</p>;
    }
    const names = item.scopeNames ?? { channels: [], models: [] };
    if (names.channels.length === 0 && names.models.length === 0) {
        return <p className="workspace-wallet-plan-help-text">所选范围暂无可用渠道或模型，请联系管理员确认套餐配置。</p>;
    }
    return (
        <div className="workspace-wallet-plan-help-scroll">
            {names.channels.length > 0 ? (
                <div className="workspace-wallet-plan-help-group">
                    <span>可用渠道（{names.channels.length}）</span>
                    <ul>
                        {names.channels.map((name) => <li key={name}>{name}</li>)}
                    </ul>
                </div>
            ) : null}
            {names.models.length > 0 ? (
                <div className="workspace-wallet-plan-help-group">
                    <span>可用模型（{names.models.length}）</span>
                    <ul>
                        {names.models.map((name) => <li key={name}>{name}</li>)}
                    </ul>
                </div>
            ) : null}
        </div>
    );
}
