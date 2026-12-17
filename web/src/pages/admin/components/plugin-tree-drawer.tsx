import { AlertTriangle } from "lucide-react";

import { Switch } from "@/pages/admin/ui/controls";
import { AdminDrawer } from "@/pages/admin/ui/overlays";
import type { FeatureAvailability } from "@/stores/use-user-store";
import { AdminStatusBadge } from "./admin-ui";
import { pluginNodeState, pluginRuntimeFlags, pluginStateBadge, isRuntimeFlag, type PluginNodeState, type PluginTreeCapability, type PluginTreeNode } from "./plugin-tree-view";

/**
 * 插件详情抽屉：说明、这个插件提供什么能力、它依赖哪些插件（依赖插件的能力开关也在这里）。
 *
 * 抽屉里的能力清单来自树常量（插件清单是唯一事实源）；开关的中文名由调用方注入
 * （功能开放面板是运行期开关文案的事实源），不在这里另抄一份文案。
 */
export function PluginTreeDrawer({
    node,
    nodes,
    modules,
    features,
    featureTitles,
    open,
    onClose,
    onToggleCapability,
    savingId,
    busy = false,
}: {
    node: PluginTreeNode | null;
    nodes: readonly PluginTreeNode[];
    modules: Readonly<Record<string, boolean>>;
    features: FeatureAvailability;
    /** 运行期开关的中文名（flag key → 名称）：由功能开放面板注入。 */
    featureTitles: ReadonlyMap<string, string>;
    open: boolean;
    onClose: () => void;
    /** 单个能力的开关：改的就是既有功能开放 flag，不另立状态。 */
    onToggleCapability?: (node: PluginTreeNode, capability: PluginTreeCapability, enabled: boolean) => void;
    savingId?: string;
    /** 正在写：所有开关先禁用，避免并发写同一批 flag。 */
    busy?: boolean;
}) {
    if (!node) return null;
    const byId = new Map(nodes.map((item) => [item.id, item]));
    const state = pluginNodeState(node, byId, modules, features);
    const badge = pluginStateBadge(node, state, features);
    const dependencies = node.dependencies.map((id) => byId.get(id)).filter((item): item is PluginTreeNode => Boolean(item));

    return (
        <AdminDrawer open={open} onClose={onClose} title={node.name} extra="改动即时保存">
            <div className="flex flex-col gap-3">
                <div className="flex flex-wrap items-center gap-2">
                    <AdminStatusBadge label={badge.label} tone={badge.tone} />
                    <span className="text-xs text-[var(--admin-text-muted)]">{node.kind === "core-plugin" ? "核心插件" : "业务插件"}</span>
                </div>

                {/* 未装载 / 前置依赖未满足各有一条明确的警示行，说明段就不重复讲同一件事。 */}
                {state === "notLoaded" ? (
                    <p className="flex items-start gap-1.5 text-xs" style={{ color: "var(--admin-status-warning)" }}>
                        <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>本档位未装载该插件，运行期开关对它不适用。</span>
                    </p>
                ) : null}
                {state === "partial" ? (
                    <p className="flex items-start gap-1.5 text-xs" style={{ color: "var(--admin-status-warning)" }}>
                        <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>前置依赖未满足：{dependencies.map((item) => item.name).join("、") || "依赖插件"}。前置打开之后，本插件的能力才真正可用。</span>
                    </p>
                ) : null}
                {state !== "notLoaded" && state !== "partial" ? <p className="text-xs leading-relaxed text-[var(--admin-text-secondary)]">{explainPlugin(node, state, dependencies)}</p> : null}

                <section className="flex flex-col gap-1.5" aria-label="该插件提供的能力">
                    <h3 className="text-xs font-semibold text-[var(--admin-text)]">提供的能力</h3>
                    {node.capabilities.length ? (
                        node.capabilities.map((capability) => (
                            <CapabilityRow key={capability.id} node={node} capability={capability} features={features} featureTitles={featureTitles} onToggle={onToggleCapability} savingId={savingId} busy={busy} disabled={state === "notLoaded"} />
                        ))
                    ) : (
                        <p className="text-xs text-[var(--admin-text-muted)]">清单里没有声明能力。</p>
                    )}
                </section>

                <section className="flex flex-col gap-1.5" aria-label="该插件的前置依赖">
                    <h3 className="text-xs font-semibold text-[var(--admin-text)]">前置依赖</h3>
                    {dependencies.length ? (
                        dependencies.map((dependency) => {
                            const dependencyState = pluginNodeState(dependency, byId, modules, features);
                            const dependencyBadge = pluginStateBadge(dependency, dependencyState, features);
                            return (
                                <div key={dependency.id} className="flex flex-col gap-1 rounded-md border p-2" style={{ borderColor: "var(--admin-border)" }}>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <strong className="text-sm">{dependency.name}</strong>
                                        <AdminStatusBadge label={dependencyBadge.label} tone={dependencyBadge.tone} />
                                    </div>
                                    {dependency.capabilities.map((capability) => (
                                        <CapabilityRow
                                            key={capability.id}
                                            node={dependency}
                                            capability={capability}
                                            features={features}
                                            featureTitles={featureTitles}
                                            onToggle={onToggleCapability}
                                            savingId={savingId}
                                            busy={busy}
                                            disabled={dependencyState === "notLoaded"}
                                        />
                                    ))}
                                </div>
                            );
                        })
                    ) : (
                        <p className="text-xs text-[var(--admin-text-muted)]">没有依赖其它插件。</p>
                    )}
                </section>
            </div>
        </AdminDrawer>
    );
}

function CapabilityRow({
    node,
    capability,
    features,
    featureTitles,
    onToggle,
    savingId,
    busy = false,
    disabled = false,
}: {
    node: PluginTreeNode;
    capability: PluginTreeCapability;
    features: FeatureAvailability;
    featureTitles: ReadonlyMap<string, string>;
    onToggle?: (node: PluginTreeNode, capability: PluginTreeCapability, enabled: boolean) => void;
    savingId?: string;
    busy?: boolean;
    /** 本档位没装载这个插件：开关不可用（与功能开放面板对未装载行不摆开关同一约定）。 */
    disabled?: boolean;
}) {
    const flag = capability.feature;
    // 装配型能力没有运行期开关：只说明它是什么，不摆一个点了没用的开关。
    if (!isRuntimeFlag(flag)) {
        return (
            <div className="flex items-center gap-2">
                <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate text-sm">{capability.id}</span>
                    <span className="truncate text-xs text-[var(--admin-text-muted)]">装配型能力（没有运行期开关）</span>
                </span>
            </div>
        );
    }
    const opened = features[flag];
    const title = featureTitles.get(flag) ?? flag;
    return (
        <div className="flex items-center gap-2">
            <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-sm">{title}</span>
                <span className="truncate text-xs text-[var(--admin-text-muted)]">{flag}</span>
            </span>
            <AdminStatusBadge label={opened ? "已开放" : "已关闭"} tone={opened ? "success" : "neutral"} />
            {/* 未装载的插件：开关禁用，且回调也不触发——点了不产生任何写请求。 */}
            <Switch
                checked={opened}
                loading={savingId === node.id}
                disabled={disabled || busy}
                onChange={(checked) => {
                    if (disabled) return;
                    onToggle?.(node, capability, checked);
                }}
                aria-label={`${title} 开关`}
            />
        </div>
    );
}

/** 插件状态说明（树节点的徽标与这里的说明用同一套说法）。 */
export function explainPlugin(node: PluginTreeNode, state: PluginNodeState, dependencies: readonly PluginTreeNode[]): string {
    if (state === "notLoaded") return "本档位没有装载这个插件：它随部署档位决定是否参与构建，档位不变时这里开不了也关不了。";
    // 核心插件随部署常驻：不占档位模块位，改档位档案关不掉它（登记它会直接构建失败）。
    if (node.kind === "core-plugin") return "核心插件：随部署常驻，不占档位模块位（档位档案里登记它会直接构建失败，所以改部署档位关不掉它）。它的可切换性在运行期——每个执行体各自的启用配置，在「Agent 运行时」页配置。";
    if (state === "assembly") return "装配型插件：没有运行期开关，只随部署档位装载。要关掉它得改部署档位并重新部署。";
    if (state === "partial") return `前置依赖未满足：${dependencies.map((item) => item.name).join("、") || "依赖插件"}。前置打开之后这里才真正可用。`;
    return "运行期开关：树上的总开关一次改掉本插件提供的全部能力，这里可以逐项调整。关掉后前台入口与能力一起消失，不必重新部署。";
}
