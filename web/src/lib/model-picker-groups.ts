import type { DisplayModelGroup } from "@/lib/model-selection";
import { compareDisplayMembers, displayGroupComparator } from "./model-display-order";
import { modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";

export type ModelPickerGroup = {
    key: string;
    label: string;
    icon: string;
    scope: string;
    kind: "product" | "channel";
    models: DisplayModelGroup[];
};

export { isDirectSystemModel } from "@/lib/model-selection";

export function modelChannelLabel(config: AiConfig, value: string) {
    const channel = resolveModelChannel(config, value);
    const key = modelOptionName(value);
    const cost = channel.modelCosts?.find((item) => item.model === key);
    return cost?.channelLabel?.trim() || channel.name?.trim() || "未命名渠道";
}

export function groupModelsForPicker(config: AiConfig, options: string[]): ModelPickerGroup[] {
    const members = options.map((value) => {
        const channel = resolveModelChannel(config, value);
        const key = modelOptionName(value);
        const cost = channel.modelCosts?.find((item) => item.model === key);
        return {
            value,
            category: cost?.category?.trim() || "未分类",
            name: cost?.displayName?.trim() || key,
            icon: cost?.icon || "",
            system: channel.scope === "system",
            order: cost?.sortOrder ?? 0,
            id: cost?.channelModelId ?? value,
        };
    });
    members.sort((left, right) => compareDisplayMembers(left.order, right.order, left.id, right.id));
    const groups = new Map<string, ModelPickerGroup>();
    const modelGroups = new Map<string, DisplayModelGroup>();
    for (const { value, category, name, icon, system } of members) {
        const scope = system ? "平台服务" : "我的模型";
        let group = groups.get(category);
        if (!group) {
            group = {
                key: category,
                label: category,
                icon,
                scope,
                kind: system ? "product" : "channel",
                models: [],
            };
            groups.set(category, group);
        } else if (group.scope !== scope) {
            group.scope = "";
            group.kind = "channel";
        }

        const modelKey = JSON.stringify([category, name]);
        let modelGroup = modelGroups.get(modelKey);
        if (!modelGroup) {
            modelGroup = { key: modelKey, label: name, models: [] };
            modelGroups.set(modelKey, modelGroup);
            group.models.push(modelGroup);
        }
        modelGroup.models.push(value);
    }

    const compareGroups = displayGroupComparator(config.displayGroupOrder ?? []);
    return [...groups.values()].sort((left, right) => compareGroups(left.label, right.label));
}
