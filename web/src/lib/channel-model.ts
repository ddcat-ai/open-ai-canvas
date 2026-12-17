// 渠道模型选项值的编码与解析：渠道 ID 与模型名用 "::" 组合成一个选择值。
//
// 这份编码规则是纯函数、无依赖，所以放在 lib 层：执行 Agent 的模型范围判定
// （lib/agent-runtime.ts）与配置目录（stores/config-model-options.ts）必须用同一份
// 规则，不能各写一个分隔符——两处一旦漂移，范围过滤就会静默失配。

export const CHANNEL_MODEL_SEPARATOR = "::";

export function encodeChannelModel(channelId: string, model: string) {
    return `${channelId}${CHANNEL_MODEL_SEPARATOR}${model.trim()}`;
}

export function isChannelModelValue(value: string) {
    return value.includes(CHANNEL_MODEL_SEPARATOR);
}

export function decodeChannelModel(value: string) {
    const index = value.indexOf(CHANNEL_MODEL_SEPARATOR);
    if (index < 0) return null;
    return { channelId: value.slice(0, index), model: value.slice(index + CHANNEL_MODEL_SEPARATOR.length) };
}

export function modelOptionName(value: string) {
    return decodeChannelModel(value)?.model || value;
}
