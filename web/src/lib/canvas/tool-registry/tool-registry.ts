import { ScanSearch, Shapes } from "lucide-react";
import { createElement } from "react";

import type { FloatingDockCommand, FloatingDockEntry, FloatingDockSwitch } from "@/components/ui/aceternity/floating-dock";
import { ART_CRITIQUE_NODE_TYPE } from "@/lib/art-critique/contracts";
import { listCreatableNodeDefinitions } from "@/lib/canvas/node-registry";

import type { AddNodeMenuCommand, AddNodeMenuContext, NodeToolbarGroup, ToolCategory, ToolContext, ToolDefinition, ToolbarId, ToolbarPrefs } from "./tool-definition";

/** 模块级注册表 */
const registry = new Map<ToolbarId, ToolDefinition[]>();
const addNodeMenuRegistry: AddNodeMenuCommand[] = [];

/** 批量注册工具到指定工具栏 */
export function registerToolbarTools(tools: ToolDefinition[]) {
    for (const tool of tools) {
        const list = registry.get(tool.toolbar) ?? [];
        const index = list.findIndex((registered) => registered.id === tool.id);
        if (index >= 0) list[index] = tool;
        else list.push(tool);
        registry.set(tool.toolbar, list);
    }
}

/** 注册添加节点菜单命令 */
export function registerAddNodeMenuCommands(commands: AddNodeMenuCommand[]) {
    for (const command of commands) {
        const index = addNodeMenuRegistry.findIndex((registered) => registered.id === command.id);
        if (index >= 0) addNodeMenuRegistry[index] = command;
        else addNodeMenuRegistry.push(command);
    }
}

/** 获取某工具栏全部已注册工具（按 defaultOrder 升序） */
export function getToolbarTools(toolbar: ToolbarId): ToolDefinition[] {
    const tools = registry.get(toolbar) ?? [];
    return [...tools].sort((a, b) => a.defaultOrder - b.defaultOrder);
}

/** 获取添加节点菜单全部命令（按 defaultOrder 升序） */
export function getAddNodeMenuCommands(): AddNodeMenuCommand[] {
    return [...addNodeMenuRegistry].sort((a, b) => a.defaultOrder - b.defaultOrder);
}

/**
 * 将已注册的插件画布节点转换为添加菜单命令。
 * 这部分按需生成，避免远程/延迟加载的插件必须在工具定义模块初始化前完成注册。
 */
function getPluginNodeMenuCommands(): AddNodeMenuCommand[] {
    return listCreatableNodeDefinitions()
        .filter((definition) => Boolean(definition.plugin))
        .map((definition, index) => {
            const pluginId = definition.plugin!.pluginId;
            const FallbackIcon = definition.type === ART_CRITIQUE_NODE_TYPE ? ScanSearch : Shapes;
            return {
                id: definition.type,
                label: definition.label,
                icon: definition.icon || createElement(FallbackIcon, { "aria-hidden": true }),
                section: "node",
                defaultOrder: 1000 + index,
                applicable: (ctx: AddNodeMenuContext) => !ctx.enabledPluginIds || ctx.enabledPluginIds.has(pluginId),
                run: (ctx: AddNodeMenuContext) => ctx.handlers.onAddExtensionNode(definition.type),
            };
        });
}

/** 默认偏好：全部工具按 defaultOrder 排列；defaultVisible 为 false 的进入 hidden */
export function defaultToolbarPrefs(toolbar: ToolbarId): ToolbarPrefs {
    const tools = getToolbarTools(toolbar);
    return {
        order: tools.map((tool) => tool.id),
        hidden: tools.filter((tool) => !tool.defaultVisible).map((tool) => tool.id),
    };
}

/**
 * 解析工具栏条目——核心函数
 *
 * 流程：过滤 applicable → 应用用户排序 → 过滤用户隐藏 → 生成 FloatingDockEntry（含 separator 分组）
 */
export function resolveToolbarEntries(toolbar: ToolbarId, ctx: ToolContext, prefs: ToolbarPrefs | null): FloatingDockEntry[] {
    const tools = resolveToolbarTools(toolbar, ctx, prefs);
    return buildEntriesWithSeparators(tools, ctx);
}

export function resolveMainToolbarLayout(ctx: ToolContext, prefs: ToolbarPrefs | null, quickCommandLimit = 4) {
    const dock: FloatingDockEntry[] = [];
    const more: FloatingDockCommand[] = [];
    const destructive: FloatingDockCommand[] = [];
    let quickCommands = 0;
    let previousGroup: string | undefined;
    for (const tool of resolveToolbarTools("main", ctx, prefs)) {
        const entry = toolToEntry(tool, ctx);
        if (entry.kind !== "switch") {
            if (entry.danger) {
                destructive.push(entry);
                continue;
            }
            if (quickCommands >= quickCommandLimit) {
                more.push(entry);
                continue;
            }
            quickCommands++;
        }
        const group = entry.kind === "switch" ? "mode" : tool.category === "history" ? "history" : "action";
        if (previousGroup && group !== previousGroup) dock.push({ kind: "separator", id: `before-${entry.id}` });
        dock.push(entry);
        previousGroup = group;
    }
    return { dock, more, destructive };
}

/**
 * 解析工具栏工具——返回过滤排序后的 ToolDefinition[]（不含 separator）。
 * 供需要后处理工具列表的场景使用（如节点悬停工具栏合并图片工具）。
 */
export function resolveToolbarTools(toolbar: ToolbarId, ctx: ToolContext, prefs: ToolbarPrefs | null): ToolDefinition[] {
    const allTools = getToolbarTools(toolbar);
    const applicableTools = allTools.filter((tool) => !tool.applicable || tool.applicable(ctx));
    const effectivePrefs = prefs ?? defaultToolbarPrefs(toolbar);
    const hiddenSet = new Set(effectivePrefs.hidden);
    const visibleTools = applicableTools.filter((tool) => !hiddenSet.has(tool.id));
    const orderIndex = new Map(effectivePrefs.order.map((id, index) => [id, index]));
    return [...visibleTools].sort((a, b) => {
        const ai = orderIndex.has(a.id) ? orderIndex.get(a.id)! : Number.MAX_SAFE_INTEGER;
        const bi = orderIndex.has(b.id) ? orderIndex.get(b.id)! : Number.MAX_SAFE_INTEGER;
        if (ai !== bi) return ai - bi;
        return a.defaultOrder - b.defaultOrder;
    });
}

/** 将节点工具定义解析为唯一的 Dock 展示层级和排序。 */
export function resolveNodeToolbarPlacement(tool: ToolDefinition, ctx: ToolContext): { group: NodeToolbarGroup; order: number } {
    const placement = tool.nodeToolbar;
    return {
        group: typeof placement?.group === "function" ? placement.group(ctx) : placement?.group || "more",
        order: typeof placement?.order === "function" ? placement.order(ctx) : (placement?.order ?? tool.defaultOrder),
    };
}

/** 解析添加节点菜单命令——合并插件节点后按 applicable 过滤并排序。 */
export function resolveAddNodeMenuCommands(ctx: AddNodeMenuContext): AddNodeMenuCommand[] {
    return [...getAddNodeMenuCommands(), ...getPluginNodeMenuCommands()].filter((command) => !command.applicable || command.applicable(ctx)).sort((a, b) => a.defaultOrder - b.defaultOrder);
}

/**
 * 将工具列表转为 FloatingDockEntry，按 category 边界自动插入 separator。
 * danger 类工具会被包裹在 is-danger-group 容器中实现视觉隔离。
 */
function buildEntriesWithSeparators(tools: ToolDefinition[], ctx: ToolContext): FloatingDockEntry[] {
    const entries: FloatingDockEntry[] = [];
    let prevCategory: ToolCategory | null = null;
    let separatorIndex = 0;
    for (const tool of tools) {
        if (prevCategory !== null && prevCategory !== tool.category) {
            entries.push({ kind: "separator", id: `sep-${tool.toolbar}-${separatorIndex}` });
            separatorIndex += 1;
        }
        entries.push(toolToEntry(tool, ctx));
        prevCategory = tool.category;
    }
    return entries;
}

function toolToEntry(tool: ToolDefinition, ctx: ToolContext): FloatingDockCommand | FloatingDockSwitch {
    if (tool.switchGroup) {
        return {
            kind: "switch",
            id: tool.id,
            label: resolveText(tool.label, ctx),
            value: tool.switchGroup.value(ctx),
            options: tool.switchGroup.options,
            onChange: (value) => tool.switchGroup?.onChange(ctx, value),
        };
    }
    return {
        kind: "command",
        id: tool.id,
        label: resolveText(tool.label, ctx),
        displayLabel: tool.displayLabel ? resolveText(tool.displayLabel, ctx) : undefined,
        icon: resolveIcon(tool.icon, ctx),
        active: tool.active?.(ctx),
        disabled: tool.disabled?.(ctx),
        danger: tool.danger,
        expands: tool.expands,
        onClick: (event) => tool.run(ctx, event),
    };
}

function resolveText(value: string | ((ctx: ToolContext) => string), ctx: ToolContext): string {
    return typeof value === "function" ? value(ctx) : value;
}

function resolveIcon(value: ToolDefinition["icon"], ctx: ToolContext) {
    return typeof value === "function" ? value(ctx) : value;
}
