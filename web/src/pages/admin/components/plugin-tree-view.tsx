import { Boxes, ChevronDown, ChevronRight, Cpu, RadioTower } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import { Link } from "react-router";

import { DEPLOY_MODULES, DEPLOY_PLUGIN_TREE } from "@/lib/deploy-modules.generated";
import { cn } from "@/lib/utils";
import { Switch } from "@/pages/admin/ui/controls";
import { defaultFeatureAvailability, type FeatureAvailability } from "@/stores/use-user-store";
import { AdminStatusBadge, type AdminStatusTone } from "./admin-ui";

/**
 * 插件树视图（功能开放页的第三个视图）：节点 = 部署插件，能力是节点内的条目。
 *
 * 事实只有一处（03-01 落地）：
 *   - 树结构（节点 / 能力条目 / 依赖边）= 生成物 DEPLOY_PLUGIN_TREE；
 *   - 「本档位是否装载」= 同文件的 DEPLOY_MODULES（键 = 插件 id）。
 * 组件**不自己再算一遍依赖**，也不从别处取能力 → 开关的映射：那会变成第二份事实源。
 *
 * 行样式复用「功能开放」面板的 afp-row 词汇（同一页里只该有一种行的说法）：
 * 左侧信息 + 右侧「状态徽标 + 开关」，层级用 --afp-tree-depth 表达（前置在上）。
 *
 * 节点状态沿用功能开放面板的既有词汇（见 feature-availability-panel.tsx 的 rowState）：
 *   - notLoaded：本档位未装载（装配位为 false）——不摆开关，不可点；
 *   - assembly：装配型插件（没有运行期开关），随档位装载；
 *   - partial：依赖未满足（面板里「依赖没满足」是 partial，不是 blocked）；
 *   - on：已装配且可开关，开关位置由徽标说明。
 */
export type PluginTreeCapability = {
    readonly id: string;
    /** 绑定的运行期开关 key；没有就是装配型能力（只随档位装载）。 */
    readonly feature?: string;
};

export type PluginTreeNode = {
    readonly id: string;
    readonly kind: string;
    readonly name: string;
    readonly capabilities: readonly PluginTreeCapability[];
    readonly dependencies: readonly string[];
};

/** 节点状态：与功能开放面板同一套词汇，不另造。 */
export type PluginNodeState = "on" | "partial" | "notLoaded" | "assembly";

/** 运行期开关 key：features 里布尔的那部分（homeHallMode 是枚举，不是开关）。 */
export type RuntimeFlagKey = Exclude<
    {
        [K in keyof FeatureAvailability]: FeatureAvailability[K] extends boolean ? K : never;
    }[keyof FeatureAvailability],
    undefined
>;

/** 能力条目里的 feature 是不是一个运行期开关。判据取自 store 的默认值，不是手抄的名单。 */
export function isRuntimeFlag(value: string | undefined): value is RuntimeFlagKey {
    return typeof value === "string" && typeof defaultFeatureAvailability[value as keyof FeatureAvailability] === "boolean";
}

/** 插件提供的运行期开关（能力条目里带 feature 的那些）。 */
export function pluginRuntimeFlags(node: PluginTreeNode): RuntimeFlagKey[] {
    return node.capabilities.map((capability) => capability.feature).filter(isRuntimeFlag);
}

/** 插件是否「全开」：它提供的每个运行期开关都开着（装配型插件没有开关，视为满足）。 */
export function pluginFullyEnabled(node: PluginTreeNode, features: FeatureAvailability): boolean {
    const flags = pluginRuntimeFlags(node);
    if (!flags.length) return true;
    return flags.every((flag) => features[flag]);
}

/** 节点状态：装配位 → 依赖是否满足 → 可开关。 */
export function pluginNodeState(node: PluginTreeNode, byId: Map<string, PluginTreeNode>, modules: Readonly<Record<string, boolean>>, features: FeatureAvailability): PluginNodeState {
    // 核心插件（kind: core-plugin）随部署常驻：它不占档位模块位，所以不在档位模块表里——
    // 那不是「本档位未装载」。它的可切换性在运行期（每个执行体各自的启用配置）。
    if (node.kind !== "core-plugin" && !modules[node.id]) return "notLoaded";
    if (!pluginRuntimeFlags(node).length) return "assembly";
    for (const dependencyId of node.dependencies) {
        const dependency = byId.get(dependencyId);
        if (!dependency) continue;
        if (!modules[dependency.id]) return "partial";
        if (!pluginFullyEnabled(dependency, features)) return "partial";
    }
    return "on";
}

/** 节点的唯一状态标记（面板里「已开放 / 缺少依赖 / 本档位未装载 / 已关闭」那套词）。 */
export function pluginStateBadge(node: PluginTreeNode, state: PluginNodeState, features: FeatureAvailability): { label: string; tone: AdminStatusTone } {
    if (state === "notLoaded") return { label: "本档位未装载", tone: "neutral" };
    // 核心插件随部署常驻、不占档位模块位：不能说成「随档位装载」——
    // 那会引导管理员去改档位档案，而那条路会直接构建失败（登记核心插件 = 未知模块 key）。
    if (state === "assembly") return { label: node.kind === "core-plugin" ? "随部署常驻" : "随档位装载", tone: "neutral" };
    if (state === "partial") return { label: "缺少依赖", tone: "warning" };
    const flags = pluginRuntimeFlags(node);
    const opened = flags.filter((flag) => features[flag]).length;
    if (opened === flags.length) return { label: "已开放", tone: "success" };
    if (opened === 0) return { label: "已关闭", tone: "neutral" };
    return { label: "部分开放", tone: "neutral" };
}

/**
 * 依赖树的建法：**前置（基石）在上，被依赖的（应用插件）缩进在下**。
 *
 * 依赖边的语义是「A 依赖 B 提供的某些能力」⇒ B 是基石，A 是建立在 B 之上的应用插件。
 * 方向与「功能开放」页的依赖树同向（那边也是前置在上、被依赖的缩进在下）——
 * 两页画同一条边时方向必须一致，否则管理员在两页之间来回看会得到相反的结论。
 *
 * 一个插件可能依赖多个前置，但树里一个节点只能有一个父：
 * 优先选「被更多插件依赖」的那个前置当父（共享前置上升为父），
 * 其余前置由 extraRequired 标出来（行内「也需 X」），与功能开放页同一套做法。
 */
export type PluginTreeLink = {
    node: PluginTreeNode;
    /** 没被承载在父节点上的其余前置（行内标「也需 X」）。 */
    extraRequired: string[];
};

export function buildPluginTree(nodes: readonly PluginTreeNode[]): {
    roots: PluginTreeLink[];
    childrenOf: Map<string, PluginTreeLink[]>;
} {
    const byId = new Map(nodes.map((node) => [node.id, node]));
    // 每个前置被多少插件依赖 ⇒ 谁是「共享前置」。
    const dependentCount = new Map<string, number>();
    for (const node of nodes) {
        for (const dependency of node.dependencies) {
            dependentCount.set(dependency, (dependentCount.get(dependency) ?? 0) + 1);
        }
    }
    // 挑父：被依赖得最多的那个前置优先；并列时按 dependencies 里的先后。
    const parentOf = new Map<string, string>();
    const extraRequiredOf = new Map<string, string[]>();
    for (const node of nodes) {
        const prerequisites = node.dependencies.filter((id) => byId.has(id));
        if (!prerequisites.length) continue;
        const parent = [...prerequisites].sort((a, b) => (dependentCount.get(b) ?? 0) - (dependentCount.get(a) ?? 0) || node.dependencies.indexOf(a) - node.dependencies.indexOf(b))[0];
        parentOf.set(node.id, parent);
        const extra = prerequisites.filter((id) => id !== parent);
        if (extra.length) extraRequiredOf.set(node.id, extra);
    }
    const childrenOf = new Map<string, PluginTreeLink[]>();
    for (const node of nodes) {
        const parent = parentOf.get(node.id);
        if (!parent) continue;
        const link: PluginTreeLink = { node, extraRequired: (extraRequiredOf.get(node.id) ?? []).map((id) => byId.get(id)?.name ?? id) };
        childrenOf.set(parent, [...(childrenOf.get(parent) ?? []), link]);
    }
    const roots = nodes.filter((node) => !parentOf.has(node.id)).map((node) => ({ node, extraRequired: [] }));
    return { roots, childrenOf };
}

/** 展平后的一行：与「功能开放」依赖视图同一套读法——一行一节点，层级用 depth 表达。 */
export type PluginTreeRow = {
    node: PluginTreeNode;
    /** 树层级：0 是根（没有前置依赖的基石插件）。 */
    depth: number;
    /** 没被承载在父节点上的其余前置（行内标「也需 X」）。 */
    extraRequired: string[];
    /** 依赖它的插件（子节点）的名字：折叠时行内仍要看得见。 */
    childNames: string[];
};

/**
 * 把插件树展平成一行一节点的列表。
 *
 * `isExpanded` 决定要不要往下走：收起来的节点只留自己那一行（后代整段收起），
 * 与「功能开放」依赖视图的行语义一致（那里也是一行一个功能，靠层级缩进表达关系）。
 */
export function flattenPluginTree(nodes: readonly PluginTreeNode[], isExpanded?: (id: string) => boolean): PluginTreeRow[] {
    const { roots, childrenOf } = buildPluginTree(nodes);
    const rows: PluginTreeRow[] = [];
    const walk = (link: PluginTreeLink, depth: number) => {
        const children = childrenOf.get(link.node.id) ?? [];
        rows.push({ node: link.node, depth, extraRequired: link.extraRequired, childNames: children.map((child) => child.node.name) });
        if (isExpanded && !isExpanded(link.node.id)) return;
        for (const child of children) walk(child, depth + 1);
    };
    for (const root of roots) walk(root, 0);
    return rows;
}

const KIND_LABELS: Record<string, string> = { feature: "业务插件", "core-plugin": "核心插件" };

/**
 * 一个候选执行体在插件树里的读模型：编译期事实（生成物里的候选清单）与运行期状态
 * （既有执行体清单）由页面合成，树组件只负责渲染。
 */
/**
 * 插件树里「Agent 执行体」这一组的读模型：**只带插件视图要显示的事实**。
 *
 * 边界（03-R3）：逐个执行体的「还差什么 / 下一步」是 Agent 运行时页的正文，
 * 插件视图不复制那份表格（同一配置不出现两个入口）；这里只回答
 * 「默认执行体是谁 / 这一组怎么去配置」。候选清单本身仍来自生成物。
 */
export type ExecutionBodyRow = {
    key: string;
    displayName: string;
    /** 内置执行体 / 适配 CLI。 */
    type: string;
    /** ready = 已接入生产路径；pending = 候选，适配器尚未接入。 */
    integration: string;
    /** 当前默认执行体（默认值的唯一来源是生成物里的 defaultExecutionBody）。 */
    isDefault: boolean;
};

/** 生成物里的候选执行体（编译期事实：候选清单的唯一来源）。 */
export type ExecutionBodyCandidate = (typeof DEPLOY_PLUGIN_TREE.executionBodies)[number];

/**
 * 候选执行体合成成插件树里的读模型。
 *
 * join 规则写死（不留给实现者临场判断）：
 *   - 候选集合 = 生成物里的清单（前端不另抄一份）；
 *   - 「已接入生产路径」按候选自己的 integration 字段计数（编译期事实）；
 *   - 默认执行体读生成物的 defaultExecutionBody（页面不写死 "pi"）。
 */
export function buildExecutionBodyRows(candidates: readonly ExecutionBodyCandidate[], defaultKey: string): ExecutionBodyRow[] {
    return candidates.map((candidate) => ({
        key: candidate.key,
        displayName: candidate.displayName,
        type: candidate.type,
        integration: candidate.integration,
        isDefault: candidate.key === defaultKey,
    }));
}

/** 默认候选（生成物 ⇒ 读模型）：组件自己合成，不要求调用方再传一遍。 */
const defaultExecutionBodies = buildExecutionBodyRows(DEPLOY_PLUGIN_TREE.executionBodies, DEPLOY_PLUGIN_TREE.defaultExecutionBody);

export function PluginTreeView({
    nodes = DEPLOY_PLUGIN_TREE.nodes,
    modules = DEPLOY_MODULES,
    features,
    featureTitles,
    selectedId,
    onSelect,
    onTogglePlugin,
    savingId,
    busy = false,
    executionBodies = defaultExecutionBodies,
}: {
    nodes?: readonly PluginTreeNode[];
    modules?: Readonly<Record<string, boolean>>;
    features: FeatureAvailability;
    /**
     * 运行期开关的中文名（flag key → 名称）。
     *
     * 由调用方注入（功能开放面板是开关文案的事实源）：组件自己不另抄一份，
     * 也不反向 import 面板（那会形成循环依赖）。
     */
    featureTitles: ReadonlyMap<string, string>;
    selectedId?: string;
    onSelect?: (node: PluginTreeNode) => void;
    /** 插件总开关：一次改掉该插件提供的全部能力开关（含嵌套子行那种）。 */
    onTogglePlugin?: (node: PluginTreeNode, enabled: boolean) => void;
    /** 正在保存的插件 id（总开关的转圈态）。 */
    savingId?: string;
    /** 正在写：所有开关先禁用，避免并发写同一批 flag。 */
    busy?: boolean;
    /** 候选执行体（生成物里的候选清单 + 默认执行体）。 */
    executionBodies?: readonly ExecutionBodyRow[];
}) {
    const byId = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set());
    const rows = useMemo(() => flattenPluginTree(nodes, (id) => !collapsed.has(id)), [nodes, collapsed]);
    // 候选执行体挂在核心插件节点下（核心插件随部署常驻，不占档位模块位）。
    const corePluginId = useMemo(() => nodes.find((node) => node.kind === "core-plugin")?.id, [nodes]);

    const toggle = (id: string) => {
        setCollapsed((previous) => {
            const next = new Set(previous);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    };

    return (
        <div className="flex flex-col">
            {rows.map((row) => (
                <Fragment key={row.node.id}>
                    <div className="afp-tree">
                        <PluginTreeRow
                            row={row}
                            byId={byId}
                            modules={modules}
                            features={features}
                            featureTitles={featureTitles}
                            selected={selectedId === row.node.id}
                            onSelect={onSelect}
                            onTogglePlugin={onTogglePlugin}
                            savingId={savingId}
                            busy={busy}
                            expanded={!collapsed.has(row.node.id)}
                            onToggleExpanded={() => toggle(row.node.id)}
                            hasExecutionBodies={row.node.id === corePluginId && executionBodies.length > 0}
                            executionBodySummary={row.node.id === corePluginId ? executionBodies : undefined}
                        />
                    </div>
                    {/* 执行体摘要紧跟它所属的核心插件节点（不飘到列表末尾）。 */}
                    {row.node.id === corePluginId && !collapsed.has(row.node.id) && executionBodies.length ? (
                        <div className="afp-tree">
                            <ExecutionBodyGroup rows={executionBodies} />
                        </div>
                    ) : null}
                </Fragment>
            ))}
        </div>
    );
}

function PluginTreeRow({
    row,
    byId,
    modules,
    features,
    featureTitles,
    selected,
    onSelect,
    onTogglePlugin,
    savingId,
    busy,
    expanded,
    onToggleExpanded,
    hasExecutionBodies,
    executionBodySummary,
}: {
    row: PluginTreeRow;
    byId: Map<string, PluginTreeNode>;
    modules: Readonly<Record<string, boolean>>;
    features: FeatureAvailability;
    featureTitles: ReadonlyMap<string, string>;
    selected: boolean;
    onSelect?: (node: PluginTreeNode) => void;
    onTogglePlugin?: (node: PluginTreeNode, enabled: boolean) => void;
    savingId?: string;
    busy: boolean;
    expanded: boolean;
    onToggleExpanded: () => void;
    hasExecutionBodies: boolean;
    executionBodySummary?: readonly ExecutionBodyRow[];
}) {
    const { node, depth, extraRequired, childNames } = row;
    const state = pluginNodeState(node, byId, modules, features);
    const badge = pluginStateBadge(node, state, features);
    const flags = pluginRuntimeFlags(node);
    // 开关只在「这一行真的能改」时才摆：本档位未装载 / 装配型插件改了也不生效，
    // 摆一个点不动的开关只会让人反复试。
    const switchable = state !== "notLoaded" && flags.length > 0;
    const enabled = switchable && flags.every((flag) => features[flag]);
    const defaultBody = executionBodySummary?.find((item) => item.isDefault);
    // 这个插件在「功能开放」里对应哪几项能力（那边的行标题是开关文案的事实源）。
    // 与插件同名的能力不重复写一遍（电商 Agent 的能力也叫电商 Agent，写两遍只是噪声）。
    const capabilityTitles = node.capabilities
        .map((capability) => (capability.feature ? featureTitles.get(capability.feature) : undefined))
        .filter((title): title is string => Boolean(title) && title !== node.name);
    const collapsible = childNames.length > 0 || hasExecutionBodies;

    return (
        <article className={cn("afp-row", depth > 0 && "is-tree-child", selected && "is-selected")} style={depth > 0 ? ({ "--afp-tree-depth": depth } as React.CSSProperties) : undefined}>
            {collapsible ? (
                <button type="button" className="afp-row-toggle" aria-expanded={expanded} aria-label={`${node.name} 的依赖`} onClick={onToggleExpanded}>
                    {expanded ? <ChevronDown className="size-4" aria-hidden="true" /> : <ChevronRight className="size-4" aria-hidden="true" />}
                </button>
            ) : (
                <span className="afp-row-toggle" aria-hidden="true" />
            )}
            <button type="button" className="afp-row-main afp-row-open" onClick={() => onSelect?.(node)} aria-label={`${node.name}：查看说明与依赖`}>
                {depth > 0 ? <span className="afp-row-rail" aria-hidden="true" /> : null}
                <span className="afp-row-icon">{node.kind === "core-plugin" ? <Cpu className="size-3.5" aria-hidden="true" /> : <Boxes className="size-3.5" aria-hidden="true" />}</span>
                <span className="afp-row-copy">
                    <span className="afp-row-title">
                        <strong>{node.name}</strong>
                        {/* 类型只在「与默认不同」时标出：核心插件与业务插件的差别在行为上真实存在
                            （随部署常驻 vs 随档位装载），逐行都写一遍「业务插件」只是重复噪声。 */}
                        {node.kind !== "feature" ? <span className="afp-type-label">{KIND_LABELS[node.kind] ?? node.kind}</span> : null}
                    </span>
                    {/* 次级行 = 这个插件在「功能开放」里对应哪几项能力（那边是开关文案的事实源）。
                        两处用同一套叫法，管理员才知道两处说的是不是同一件事。 */}
                    {capabilityTitles.length ? <span className="afp-dep-label">{capabilityTitles.join("、")}</span> : null}
                    {/* 多个前置时，其余前置在行内标出（与功能开放页同一套做法）。 */}
                    {extraRequired.length ? <span className="afp-dep-label">也需 {extraRequired.join("、")}</span> : null}
                    {/* 折叠时依赖信息仍留在行内：窄屏退化成列表也不丢依赖。
                        措辞与树的方向一致：这一行是基石，缩进在下面的是依赖它的插件。 */}
                    {!expanded && childNames.length ? <span className="afp-dep-label">被 {childNames.join("、")} 依赖</span> : null}
                    {/* 折叠时执行体摘要仍留在行内。 */}
                    {!expanded && hasExecutionBodies && defaultBody ? (
                        <span className="afp-dep-label">
                            {executionBodySummary?.length} 个候选执行体，当前默认 {defaultBody.displayName}
                        </span>
                    ) : null}
                </span>
            </button>
            {/* 徽标与开关成组（不再推到屏幕最右缘）。 */}
            <div className="afp-row-control">
                <AdminStatusBadge label={badge.label} tone={badge.tone} />
                {switchable ? <Switch checked={enabled} loading={savingId === node.id} disabled={busy} onChange={(checked) => onTogglePlugin?.(node, checked)} aria-label={`${node.name} 的全部能力总开关`} /> : null}
            </div>
        </article>
    );
}

/**
 * 执行体分组：插件树里这一组 core plugin 的**摘要**，不是执行体表格的副本。
 *
 * 边界（03-R3）：逐个执行体的「还差什么 / 下一步」与启停配置是 Agent 运行时页的正文，
 * 这里只回答三个问题——默认执行体是谁、有哪些候选可切换、去哪儿配置。
 * 这样三个页面各说各的：功能开放说能力、插件视图说插件、Agent 运行时说执行体。
 */
function ExecutionBodyGroup({ rows }: { rows: readonly ExecutionBodyRow[] }) {
    const defaultBody = rows.find((row) => row.isDefault);
    const readyCount = rows.filter((row) => row.integration === "ready").length;
    return (
        <article className="afp-row is-tree-child" style={{ "--afp-tree-depth": 1 } as React.CSSProperties}>
            <div className="afp-row-main afp-row-plain">
                <span className="afp-row-icon">
                    <RadioTower className="size-3.5" aria-hidden="true" />
                </span>
                <span className="afp-row-copy">
                    <span className="afp-row-title">
                        <strong>候选执行体</strong>
                        <span className="afp-location">{rows.length} 个</span>
                    </span>
                    <p>
                        当前默认：{defaultBody ? `${defaultBody.displayName}（${defaultBody.key}）` : "未指定"} · 候选 {rows.map((row) => row.displayName).join("、")}（{readyCount} 个已接入生产路径） ·{" "}
                        {/* 配置入口只有既有执行体管理页那一个（同一配置不出现两个入口）。 */}
                        <Link to="/admin/agent-runtimes" className="afp-link">
                            在「Agent 运行时」页配置执行体
                        </Link>
                    </p>
                </span>
            </div>
        </article>
    );
}
