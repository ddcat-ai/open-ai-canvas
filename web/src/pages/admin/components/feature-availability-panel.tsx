import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { App, Button, Skeleton } from "antd";
import { Switch } from "@/pages/admin/ui/controls";
import { AdminDrawer } from "@/pages/admin/ui/overlays";
import { AlertTriangle, ArrowUpRight, Boxes, Clapperboard, Coins, CornerDownRight, History, ImageIcon, LayoutGrid, MonitorCog, PlugZap, Quote, RadioTower, RefreshCw, ShieldCheck, ShoppingBag, SlidersHorizontal, Video, Wallet } from "lucide-react";

import { Link } from "react-router";

import { cn } from "@/lib/utils";
import { deployModuleEnabled, type DeployModuleKey } from "@/lib/deploy-modules";
import { DEPLOY_CAPABILITY_OWNERS, DEPLOY_MODULES, DEPLOY_PLUGIN_TREE } from "@/lib/deploy-modules.generated";
import { InspirationFeedRow } from "@/lib/deploy-gated-modules";
import { getAdminFeatureAvailability, updateAdminFeatureAvailability } from "@/services/api/auth";
import { useUserStore, type FeatureAvailability, type HomeHallMode } from "@/stores/use-user-store";
import { AdminStatusBadge } from "./admin-ui";
import { PluginTreeDrawer } from "./plugin-tree-drawer";
import { PluginTreeView, pluginRuntimeFlags, type PluginTreeCapability, type PluginTreeNode } from "./plugin-tree-view";
import "./feature-availability-panel.css";

type FeatureKey =
    | "shortDramaEnabled"
    | "taskCenterEnabled"
    | "creditsEnabled"
    | "teamsEnabled"
    | "customChannelsEnabled"
    | "inspirationSourcesVisible"
    | "frontendModelsEnabled"
    | "pluginCenterEnabled"
    | "systemPluginsVisibleToUsers"
    | "imageWorkbenchEnabled"
    | "videoWorkbenchEnabled"
    | "ecommerceEnabled"
    | "ecommerceVideoEnabled";

/** 跨分组的依赖：开关本身可以打开，但缺少这一项时功能只部分可用。 */
type FeatureRequirement = { key: FeatureKey; effect: string };

export type FeatureRow = {
    key: FeatureKey;
    title: string;
    /** 前台用户在哪里看到它，让管理员把开关和真实入口对上。 */
    location: string;
    description: string;
    icon: ReactNode;
    requires?: FeatureRequirement[];
    /** 只在上级开启时才有意义的子开关，渲染在上级下方。 */
    children?: FeatureRow[];
    link?: { to: string; label: string };
};

/**
 * 这一行属于哪个部署档位域（= 哪个插件拥有这个能力）。
 *
 * 归属**不在这里手写**：清单的 `contributes.capabilities[].feature` 是唯一声明处，
 * 生成器把它导出成 DEPLOY_CAPABILITY_OWNERS（见 deploy-modules.generated.ts），
 * 这里直接读那份映射。手写第二份就是两份事实源，改一处忘另一处就会漂
 * （意图基准 D-03：插件清单是唯一事实源）。
 *
 * 读不到归属的能力 = 核心能力（不属于任何插件），例如积分计费、插件中心。
 */
export function featureRowModule(row: FeatureRow): DeployModuleKey | undefined {
    const owner = DEPLOY_CAPABILITY_OWNERS[row.key as keyof typeof DEPLOY_CAPABILITY_OWNERS];
    return owner as DeployModuleKey | undefined;
}

type FeatureGroup = {
    id: string;
    title: string;
    /** 短类型名：依赖视图里没有分组标题，靠它标出「这是哪一类功能」。 */
    typeLabel: string;
    description: string;
    icon: ReactNode;
    rows: FeatureRow[];
};

const editableFeatureKeys: FeatureKey[] = [
    "shortDramaEnabled",
    "taskCenterEnabled",
    "creditsEnabled",
    "teamsEnabled",
    "customChannelsEnabled",
    "inspirationSourcesVisible",
    "imageWorkbenchEnabled",
    "videoWorkbenchEnabled",
    "ecommerceEnabled",
    "ecommerceVideoEnabled",
    "frontendModelsEnabled",
    "pluginCenterEnabled",
    "systemPluginsVisibleToUsers",
];

export const featureGroups: FeatureGroup[] = [
    {
        id: "creation",
        title: "创作功能",
        typeLabel: "创作",
        description: "决定前台侧栏出现哪些创作入口",
        icon: <MonitorCog className="size-3.5" aria-hidden="true" />,
        rows: [
            {
                key: "teamsEnabled",
                title: "团队空间",
                location: "工作台 · 空间切换",
                description: "开放公司、小组、成员邀请与素材共享。关闭后保留成员、积分和作品，重新开启即可继续使用。",
                icon: <Boxes className="size-3.5" aria-hidden="true" />,
                requires: [{ key: "creditsEnabled", effect: "空间积分和收费生成不可用" }],
            },
            {
                key: "shortDramaEnabled",
                title: "短剧创作",
                location: "侧栏 · 短剧制作",
                description: "关闭后隐藏入口，已有项目保留。",
                icon: <Clapperboard className="size-3.5" aria-hidden="true" />,
            },
            {
                key: "imageWorkbenchEnabled",
                title: "图片生成",
                location: "侧栏 · 图片生成",
                description: "电商 Agent 生成商品图也需要开启。关闭后历史作品保留。",
                icon: <ImageIcon className="size-3.5" aria-hidden="true" />,
            },
            {
                key: "videoWorkbenchEnabled",
                title: "视频生成",
                location: "侧栏 · 视频生成",
                description: "商品视频也需要开启。关闭后历史作品保留。",
                icon: <Video className="size-3.5" aria-hidden="true" />,
            },
            {
                key: "ecommerceEnabled",
                title: "电商 Agent",
                location: "侧栏 · 电商 Agent",
                description: "关闭后隐藏入口且不能新建商品创作，已有项目和作品保留。",
                icon: <ShoppingBag className="size-3.5" aria-hidden="true" />,
                requires: [{ key: "imageWorkbenchEnabled", effect: "用户不能生成商品图" }],
                link: { to: "/admin/ecommerce/agent", label: "电商 Agent 配置" },
                children: [
                    {
                        key: "ecommerceVideoEnabled",
                        title: "商品视频",
                        location: "电商 Agent 内",
                        description: "从商品图片制作视频。",
                        icon: <Clapperboard className="size-3.5" aria-hidden="true" />,
                        requires: [{ key: "videoWorkbenchEnabled", effect: "商品视频不能生成" }],
                    },
                ],
            },
        ],
    },
    {
        id: "tools",
        title: "插件与记录",
        typeLabel: "工具",
        description: "插件调用和创作历史页",
        icon: <PlugZap className="size-3.5" aria-hidden="true" />,
        rows: [
            {
                key: "pluginCenterEnabled",
                title: "插件中心",
                location: "侧栏 · 插件",
                description: "关闭后隐藏入口，用户不能调用插件。",
                icon: <PlugZap className="size-3.5" aria-hidden="true" />,
                children: [
                    {
                        key: "systemPluginsVisibleToUsers",
                        title: "系统插件可见",
                        location: "插件中心内",
                        description: "向普通用户展示系统协议插件和管理员上传的插件。",
                        icon: <ShieldCheck className="size-3.5" aria-hidden="true" />,
                    },
                ],
            },
            {
                key: "taskCenterEnabled",
                title: "任务中心",
                location: "侧栏 · 创作历史",
                description: "关闭只隐藏记录页，不会停止生成任务。",
                icon: <History className="size-3.5" aria-hidden="true" />,
            },
        ],
    },
    {
        id: "models",
        title: "模型与计费",
        typeLabel: "计费",
        description: "用户选模型的来源，以及生成是否扣积分",
        icon: <Wallet className="size-3.5" aria-hidden="true" />,
        rows: [
            {
                key: "customChannelsEnabled",
                title: "自定义渠道",
                location: "设置 · 渠道",
                description: "允许用户添加自己的模型渠道和 API Key。",
                icon: <RadioTower className="size-3.5" aria-hidden="true" />,
            },
            {
                key: "creditsEnabled",
                title: "积分计费",
                location: "账户菜单 · 积分",
                description: "关闭后新任务不再扣积分，已有余额和流水保留。",
                icon: <Coins className="size-3.5" aria-hidden="true" />,
            },
        ],
    },
    {
        id: "assist",
        title: "页面辅助",
        typeLabel: "辅助",
        description: "不影响生成能力的页面元素",
        icon: <SlidersHorizontal className="size-3.5" aria-hidden="true" />,
        rows: [
            {
                key: "inspirationSourcesVisible",
                title: "素材来源署名",
                location: "创作首页 · 灵感",
                description: "显示灵感素材的来源说明和来源筛选。",
                icon: <Quote className="size-3.5" aria-hidden="true" />,
            },
        ],
    },
];

/** 展平后的全部功能行（含子开关）——组合测试要穷举的就是这张表。 */
export const allFeatureRows = featureGroups.flatMap((group) => group.rows.flatMap((row) => [row, ...(row.children || [])]));
const featureByKey = new Map(allFeatureRows.map((item) => [item.key, item]));
const parentByKey = new Map(allFeatureRows.flatMap((row) => (row.children || []).map((child) => [child.key, row.key] as const)));
/** 每个功能属于哪一组（类型标签的来源）。 */
const groupByRowKey = new Map(allFeatureRows.map((row) => [row.key, featureGroups.find((group) => groupRows(group).includes(row))!]));

/**
 * flag key → 功能的中文名（**功能开关文案的事实源**）。
 *
 * 插件树视图与它的抽屉都从这里取名，不另抄一份：
 * 同一个能力在「依赖 / 分组 / 插件」三个视图里必须叫同一个名字，
 * 否则管理员分不清两处是不是在说同一件事。
 */
export const featureTitleByKey = new Map(allFeatureRows.map((row) => [row.key as string, row.title]));

/**
 * 插件视图用的节点表：生成物（插件清单是唯一事实源），前端不另抄一份。
 *
 * 插件视图是「功能开放」的第三个看法，不是另一个页面的数据源——
 * 同一批开关，换一个分组维度看而已。
 */
const pluginNodes: readonly PluginTreeNode[] = DEPLOY_PLUGIN_TREE.nodes;

/** 档位里业务插件的装载情况（核心插件随部署常驻，不占档位模块位）。 */
const pluginModuleCount = Object.keys(DEPLOY_MODULES).length;
const loadedPluginCount = Object.values(DEPLOY_MODULES).filter(Boolean).length;

/** 一个开关归哪个插件（派生值，不手写第二份）。 */
function ownerPluginOf(key: string): string | undefined {
    return (DEPLOY_CAPABILITY_OWNERS as Record<string, string | undefined>)[key];
}

/** 依赖视图的一行：功能 + 它在树里的位置 + 还有哪些依赖没被这行承载。 */
export type DependencyNode = {
    row: FeatureRow;
    /** 树层级：0 是根（无前置依赖的功能）。 */
    depth: number;
    /** 承载它的前置功能（它 require 的那个，或它的父开关）。 */
    parentKey?: FeatureKey;
    /** 它还依赖、但没体现在树层级上的前置功能（多前置时只挂一个，其余在这里标出）。 */
    extraRequired: FeatureKey[];
};

/**
 * 功能清单的三种看法（同一批开关）：
 * - dependency：按依赖关系排成树（前置在上）；
 * - group：按类型分组平铺；
 * - plugin：按部署插件排成树（基石在上、插件节点带整组热开关）。
 */
export type FeatureView = "dependency" | "group" | "plugin";

/**
 * 按依赖关系把功能排成树：前置在上、被依赖的缩进在下。
 *
 * 树只承载一条边（同一功能不重复出现）：
 *   - 子开关固定挂在自己的父开关下（子开关是开关层级，优先于依赖）；
 *   - 其余功能挂在它 require 的某个前置下 —— 优先选**被多个功能共享**的前置，
 *     让共享前置浮到上层（否则同一个前置会散落在多处）；
 *   - 没被树层级承载的其余前置，进 extraRequired，在行内标出（「也需 视频生成」）。
 * 依赖关系全部来自各功能自己声明的 requires / children，这里不另立一份表。
 */
export function buildDependencyTree(rows: FeatureRow[]): DependencyNode[] {
    const requirementsOf = new Map<FeatureKey, FeatureKey[]>();
    const dependentsOf = new Map<FeatureKey, FeatureKey[]>();
    for (const row of rows) {
        const reqs = (row.requires || []).map((requirement) => requirement.key);
        requirementsOf.set(row.key, reqs);
        for (const req of reqs) dependentsOf.set(req, [...(dependentsOf.get(req) || []), row.key]);
    }

    const parentOf = new Map<FeatureKey, FeatureKey>();
    // ① 子开关固定挂父开关。
    for (const row of rows) {
        for (const child of row.children || []) parentOf.set(child.key, row.key);
    }
    // ② 其余功能挂到某个前置下：优先选共享前置（被更多功能依赖的那个）。
    for (const row of rows) {
        if (parentOf.has(row.key)) continue;
        const reqs = requirementsOf.get(row.key) || [];
        if (!reqs.length) continue;
        const host = [...reqs].sort((a, b) => (dependentsOf.get(b) || []).length - (dependentsOf.get(a) || []).length || reqs.indexOf(a) - reqs.indexOf(b))[0];
        parentOf.set(row.key, host);
    }

    // ③ 从根出发深度优先展开（子节点由 walk 递归带出）；extraRequired = 没被祖先链承载的前置。
    const nodes: DependencyNode[] = [];
    // 每个父的子节点（来自 children 声明，或来自依赖关系）。
    const childrenOf = new Map<FeatureKey, FeatureRow[]>();
    for (const row of rows) {
        for (const child of row.children || []) childrenOf.set(child.key, childrenOf.get(child.key) || []);
        const parent = parentOf.get(row.key);
        if (parent) childrenOf.set(parent, [...(childrenOf.get(parent) || []), row]);
    }
    const walk = (row: FeatureRow, depth: number, ancestors: FeatureKey[]) => {
        const reqs = requirementsOf.get(row.key) || [];
        const extra = reqs.filter((req) => !ancestors.includes(req) && req !== parentOf.get(row.key));
        nodes.push({ row, depth, parentKey: parentOf.get(row.key), extraRequired: extra });
        const chain = [...ancestors, row.key];
        for (const child of childrenOf.get(row.key) || []) walk(child, depth + 1, chain);
    };
    for (const row of rows) {
        if (parentOf.has(row.key)) continue;
        walk(row, 0, []);
    }
    return nodes;
}

export type RowState = "on" | "off" | "partial" | "blocked" | "notLoaded";

/**
 * 功能卡片里的「配置」链接：只在目标页面真的装载时才给。
 *
 * 本档位未装载的域，它的配置页连同路由一起不在产物里（路由表里被档位常量保护），
 * 这时给链接就是死链——点进去落到「页面不存在」。
 */
export function featureRowLink(row: FeatureRow, state: RowState) {
    if (!row.link || state === "notLoaded") return null;
    return (
        <Link to={row.link.to} className="afp-link">
            {row.link.label}
            <ArrowUpRight className="size-3" aria-hidden="true" />
        </Link>
    );
}

/**
 * 行状态。档位判定可注入（默认读编译期档位常量）——
 * 组合测试要模拟「某域没装载」的档位，才能验 notLoaded 与运行期开关是两套正交的闸。
 */
export function rowState(features: FeatureAvailability, row: FeatureRow, moduleEnabled: (key: DeployModuleKey) => boolean = deployModuleEnabled): RowState {
    // 本档位没装载的域不是运行期开关：管理员改不动，也不该显示成「已开放」。
    const owner = featureRowModule(row);
    if (owner && !moduleEnabled(owner)) return "notLoaded";
    const parent = parentByKey.get(row.key);
    if (parent && !features[parent]) return "blocked";
    if (!features[row.key]) return "off";
    return unmetRequirements(features, row).length ? "partial" : "on";
}

export function unmetRequirements(features: FeatureAvailability, row: FeatureRow) {
    return (row.requires || []).filter((requirement) => !features[requirement.key]);
}

function groupRows(group: FeatureGroup) {
    return group.rows.flatMap((row) => [row, ...(row.children || [])]);
}

function rowDomId(key: FeatureKey) {
    return `admin-feature-${key}`;
}

/** 依赖提示里的名称可点：滚到对应开关并聚焦，修改仍只在那一行完成。 */
function focusFeatureRow(key: FeatureKey) {
    const row = document.getElementById(rowDomId(key));
    if (!row) return;
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    row.scrollIntoView({ block: "center", behavior: reduceMotion ? "auto" : "smooth" });
    row.querySelector<HTMLButtonElement>("button[role='switch']")?.focus({ preventScroll: true });
}

/** 面板上报给页头的状态摘要：页头据此渲染「计数 + 刷新」，窄屏顶部不再堆说明行。 */
export type FeatureAvailabilityStatus = {
    openCount: number;
    total: number;
    partialCount: number;
    saving: boolean;
    refreshing: boolean;
    refresh: () => void;
};

/**
 * 正在写的那一笔。
 *
 * 三种形态只有一个出口（见 commitFeatures）：单项开关、整组开关、首页模式。
 * 形态记在这里是为了让界面知道「转圈的是哪一行」，不是为了多开几条写路径。
 */
type PendingSave = { kind: "feature"; key: FeatureKey } | { kind: "plugin"; id: string } | { kind: "homeHallMode" };

export default function FeatureAvailabilityPanel({ onStatusChange, view = "group" }: { onStatusChange?: (status: FeatureAvailabilityStatus) => void; view?: FeatureView }) {
    const { message, modal } = App.useApp();
    const setGlobalFeatures = useUserStore((state) => state.setFeatures);
    const [savedFeatures, setSavedFeatures] = useState<FeatureAvailability | null>(null);
    const [draftFeatures, setDraftFeatures] = useState<FeatureAvailability | null>(null);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [pending, setPending] = useState<PendingSave | null>(null);
    const [loadError, setLoadError] = useState("");
    const [saveError, setSaveError] = useState("");
    const [detailRow, setDetailRow] = useState<FeatureRow | null>(null);
    const [selectedPluginId, setSelectedPluginId] = useState("");
    const requestVersionRef = useRef(0);
    const saving = pending !== null;

    const load = useCallback(
        async (initial = false, announce = false) => {
            const requestVersion = ++requestVersionRef.current;
            if (initial) setLoading(true);
            else setRefreshing(true);
            setLoadError("");
            try {
                const result = await getAdminFeatureAvailability();
                const value = parseFeatureAvailability(result.features);
                if (requestVersion !== requestVersionRef.current) return;
                setSavedFeatures(value);
                setDraftFeatures(value);
                setGlobalFeatures(value);
                setSaveError("");
                if (announce) message.success("已重新读取当前功能状态");
            } catch (error) {
                if (requestVersion !== requestVersionRef.current) return;
                const errorMessage = error instanceof Error ? error.message : "读取功能开放配置失败";
                setLoadError(errorMessage);
                if (!initial) message.error(errorMessage);
            } finally {
                if (requestVersion === requestVersionRef.current) {
                    setLoading(false);
                    setRefreshing(false);
                }
            }
        },
        [message, setGlobalFeatures],
    );

    useEffect(() => {
        void load(true);
        return () => {
            requestVersionRef.current += 1;
        };
    }, [load]);

    /**
     * 写开关的唯一出口：一次 PATCH 落库 + 回显校验 + 回写共享状态 + 失败回滚。
     *
     * 单项开关、整组（插件）开关、首页模式都走它 ——
     * 同一批 flag、同一接口、同一次回显校验，页面里不该出现第二条写路径。
     */
    const commitFeatures = async (expected: FeatureAvailability, pendingSave: PendingSave, describe: () => string) => {
        const previous = savedFeatures;
        setDraftFeatures(expected);
        setPending(pendingSave);
        setSaveError("");
        try {
            const result = await updateAdminFeatureAvailability(toEditablePayload(expected));
            const value = parseFeatureAvailability(result.features);
            if (!sameEditableFeatures(value, expected)) throw new Error("服务端返回的功能状态与本次保存内容不一致，请重新读取后核对");
            setSavedFeatures(value);
            setDraftFeatures(value);
            setGlobalFeatures(value);
            message.success(describe());
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "保存功能开放配置失败";
            setDraftFeatures(previous);
            setSaveError(`${errorMessage}。已恢复修改前状态。`);
            message.error(errorMessage);
        } finally {
            setPending(null);
        }
    };

    const setFeature = (key: FeatureKey, enabled: boolean) => {
        if (!savedFeatures || saving || savedFeatures[key] === enabled) return;
        const expected = { ...savedFeatures, [key]: enabled };
        void commitFeatures(expected, { kind: "feature", key }, () => {
            const title = key === "frontendModelsEnabled" ? "模型来源" : featureByKey.get(key)?.title || "功能";
            return key === "frontendModelsEnabled" ? `${title}已切换为${enabled ? "前台模型目录" : "系统渠道"}` : `${title}已${enabled ? "开启" : "关闭"}，前台立即生效`;
        });
    };

    /**
     * 整组开关：一次改掉该插件提供的全部能力开关（含商品视频这种嵌套子行）。
     * 写的是同一批 flag，走同一个出口（commitFeatures）——整组开关不另立一条写路径。
     */
    const setPluginFlags = (node: PluginTreeNode, enabled: boolean) => {
        if (!savedFeatures || saving) return;
        const flags = pluginRuntimeFlags(node);
        if (!flags.length) return;
        if (flags.every((flag) => savedFeatures[flag] === enabled)) return;
        const expected = { ...savedFeatures };
        for (const flag of flags) expected[flag] = enabled;
        void commitFeatures(expected, { kind: "plugin", id: node.id }, () => `${node.name}的 ${flags.length} 项能力已${enabled ? "开启" : "关闭"}，前台立即生效`);
    };

    const requestFeatureChange = (key: FeatureKey, enabled: boolean) => {
        if (!savedFeatures || saving || savedFeatures[key] === enabled) return;
        if (key === "creditsEnabled" && !enabled) {
            modal.confirm({
                title: "关闭用户积分功能？",
                content: "保存后新创建的任务和系统渠道请求将不再扣减积分；已经冻结的计费订单仍按原规则结算，已有余额和流水继续保留。",
                okText: "确认关闭",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: () => setFeature(key, false),
            });
            return;
        }
        if (key === "frontendModelsEnabled" && !enabled) {
            modal.confirm({
                title: "关闭前台模型功能？",
                content: "关闭后用户将直接使用系统渠道中配置的模型。已有前台模型配置会保留，后台侧栏不再显示该入口，仍可从本页“配置前台模型”继续编辑；重新开启后即可继续使用。",
                okText: "确认关闭",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: () => setFeature(key, false),
            });
            return;
        }
        setFeature(key, enabled);
    };

    // 状态摘要上报给页头（页头 actions 槽位渲染）：窄屏时顶部只留标题 + 计数 + 刷新，
    // 「切换即保存」这类解释性文案不再单独占一行（知识库《专注界面元素草图》：
    // 每状态只呈现该状态该有的元素）。
    // hook 必须无条件调用：这个 effect 要排在下面两个提前 return 之前，
    // 否则加载态渲染的 hook 数量与就绪态不一致（React error #310）。
    const reportedOpenCount = draftFeatures ? allFeatureRows.filter((row) => rowState(draftFeatures, row) === "on" || rowState(draftFeatures, row) === "partial").length : 0;
    const reportedPartialCount = draftFeatures ? allFeatureRows.filter((row) => rowState(draftFeatures, row) === "partial").length : 0;
    useEffect(() => {
        onStatusChange?.({
            openCount: reportedOpenCount,
            total: allFeatureRows.length,
            partialCount: reportedPartialCount,
            saving,
            refreshing,
            refresh: () => void load(false, true),
        });
    }, [onStatusChange, reportedOpenCount, reportedPartialCount, saving, refreshing, load]);
    const setHomeHallMode = (mode: HomeHallMode) => {
        if (!savedFeatures || saving || savedFeatures.homeHallMode === mode) return;
        const expected: FeatureAvailability = { ...savedFeatures, homeHallMode: mode };
        const label = mode === "discover" ? "发现广场" : mode === "both" ? "双 Tab 并存" : "灵感大厅";
        void commitFeatures(expected, { kind: "homeHallMode" }, () => `首页模式已切换为「${label}」，前台立即生效`);
    };

    /**
     * 插件抽屉里的单项能力开关：改的还是功能开放那一批 flag。
     * 它落到同一个 requestFeatureChange（含积分 / 模型来源的二次确认），不另立通道。
     */
    const requestCapabilityChange = (node: PluginTreeNode, capability: PluginTreeCapability, enabled: boolean) => {
        const flag = capability.feature;
        if (!flag || !editableFeatureKeys.includes(flag as FeatureKey)) return;
        requestFeatureChange(flag as FeatureKey, enabled);
    };

    if (loading && !draftFeatures) {
        return (
            <div className="admin-settings-stack admin-feature-availability afp" aria-label="正在读取功能开放配置" role="status">
                <div className="afp-loading-bar">
                    <Skeleton active title={{ width: 180 }} paragraph={false} />
                </div>
                {Array.from({ length: 3 }).map((_, index) => (
                    <div key={index} className="afp-group is-loading">
                        <Skeleton active title={{ width: 120 }} paragraph={{ rows: 3 }} />
                    </div>
                ))}
            </div>
        );
    }

    if (!draftFeatures || !savedFeatures) {
        return (
            <div className="admin-settings-stack admin-feature-availability afp">
                <div className="admin-feature-load-error" role="alert">
                    <span className="admin-feature-load-error-icon">
                        <AlertTriangle className="size-5" aria-hidden="true" />
                    </span>
                    <div>
                        <h2>无法读取功能开放配置</h2>
                        <p>{loadError || "当前没有可显示的配置，请稍后重试。"}</p>
                    </div>
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => void load(true)}>
                        重新读取
                    </Button>
                </div>
            </div>
        );
    }

    const states = allFeatureRows.map((row) => rowState(draftFeatures, row));
    // 未装载（本档位没这个模块）与已关闭是两种语义，都不计入「已开放」。
    const openCount = states.filter((state) => state === "on" || state === "partial").length;
    const partialCount = states.filter((state) => state === "partial").length;
    // 依赖视图的树：从各功能自己声明的 requires / children 推导，不另立依赖表。
    const dependencyTree = buildDependencyTree(allFeatureRows);
    // 正在写的那一笔：行内转圈与开关禁用都读它（单项开关 / 整组开关 / 首页模式共用同一个出口）。
    const savingKey = pending?.kind === "feature" ? pending.key : pending?.kind === "homeHallMode" ? "homeHallMode" : null;
    // 插件视图的回执：整组开关转圈的是插件 id，单项开关转圈的是拥有它的那个插件。
    const savingPluginId = pending?.kind === "plugin" ? pending.id : pending?.kind === "feature" ? ownerPluginOf(pending.key) : undefined;
    const pluginById = new Map(pluginNodes.map((node) => [node.id, node] as const));
    const selectedPlugin = selectedPluginId ? (pluginById.get(selectedPluginId) ?? null) : null;

    return (
        <div className="admin-settings-stack admin-feature-availability afp">
            {loadError || saveError ? (
                <div className="admin-feature-inline-alert" role="alert">
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <span>{saveError || `${loadError}。页面仍显示上一次成功读取的状态。`}</span>
                </div>
            ) : null}

            {view === "plugin" ? (
                // 插件视图：同一批开关的第三种看法——按部署插件排成树（基石在上），
                // 节点带整组热开关。写的是同一批 flag、同一接口、同一次回显校验。
                <section className="afp-group" aria-label="按部署插件排列的功能">
                    <header className="afp-group-header">
                        <span className="afp-group-icon">
                            <Boxes className="size-3.5" aria-hidden="true" />
                        </span>
                        <div className="afp-group-copy">
                            <h2 title="同一个功能的另一种看法：按部署插件分组，插件节点带整组热开关">部署插件</h2>
                        </div>
                        <AdminStatusBadge label={`${loadedPluginCount} / ${pluginModuleCount} 个业务插件本档位已装载`} tone="neutral" />
                    </header>
                    <div className="afp-list">
                        <PluginTreeView
                            nodes={pluginNodes}
                            features={draftFeatures}
                            featureTitles={featureTitleByKey}
                            selectedId={selectedPluginId}
                            onSelect={(node) => setSelectedPluginId(node.id)}
                            onTogglePlugin={setPluginFlags}
                            savingId={savingPluginId}
                            busy={saving}
                        />
                    </div>
                </section>
            ) : view === "dependency" ? (
                // 依赖视图：按依赖关系排成树（前置在上、被依赖的缩进在下），行内标出类型。
                <section className="afp-group" aria-label="按依赖关系排列的功能">
                    <div className="afp-list">
                        {dependencyTree.map((node) => (
                            <FeatureRowView key={node.row.key} row={node.row} draft={draftFeatures} savingKey={savingKey} onChange={requestFeatureChange} onOpenDetail={setDetailRow} view={view} depth={node.depth} extraRequired={node.extraRequired} />
                        ))}
                    </div>
                </section>
            ) : (
                <>
                    {featureGroups.map((group) => {
                        const rows = groupRows(group);
                        // 未装载的域不算已开放（它不属于本档位的功能集合）。
                        const enabled = rows.filter((row) => {
                            const state = rowState(draftFeatures, row);
                            return draftFeatures[row.key] && state !== "blocked" && state !== "notLoaded";
                        }).length;
                        return (
                            <section key={group.id} className="afp-group" aria-labelledby={`afp-group-${group.id}`}>
                                <header className="afp-group-header">
                                    <span className="afp-group-icon">{group.icon}</span>
                                    <div className="afp-group-copy">
                                        <h2 id={`afp-group-${group.id}`} title={group.description}>
                                            {group.title}
                                        </h2>
                                    </div>
                                    <AdminStatusBadge label={`${enabled} / ${rows.length} 已开放`} tone={enabled === rows.length ? "success" : "neutral"} />
                                </header>
                                <div className="afp-list">
                                    {group.id === "models" ? <ModelSourceRow draft={draftFeatures} saving={saving} onChange={requestFeatureChange} /> : null}
                                    {group.rows.map((row) => (
                                        <div key={row.key} className="afp-tree">
                                            <FeatureRowView row={row} draft={draftFeatures} savingKey={savingKey === "homeHallMode" ? null : savingKey} onChange={requestFeatureChange} onOpenDetail={setDetailRow} view={view} />
                                            {row.children?.map((child) => (
                                                <FeatureRowView key={child.key} row={child} draft={draftFeatures} savingKey={savingKey === "homeHallMode" ? null : savingKey} onChange={requestFeatureChange} onOpenDetail={setDetailRow} view={view} nested />
                                            ))}
                                        </div>
                                    ))}
                                    {group.id === "assist" ? (
                                        <>
                                            <HomeHallModeRow draft={draftFeatures} saving={saving} onChange={setHomeHallMode} />
                                            {InspirationFeedRow ? <InspirationFeedRow /> : null}
                                        </>
                                    ) : null}
                                </div>
                            </section>
                        );
                    })}
                </>
            )}

            <FeatureDetailDrawer row={detailRow} draft={draftFeatures} open={Boolean(detailRow)} onClose={() => setDetailRow(null)} />
            {/* 插件详情抽屉：只在插件视图里开（点插件节点进来）。 */}
            <PluginTreeDrawer
                node={selectedPlugin}
                nodes={pluginNodes}
                modules={DEPLOY_MODULES}
                features={draftFeatures}
                featureTitles={featureTitleByKey}
                open={Boolean(selectedPlugin)}
                onClose={() => setSelectedPluginId("")}
                onToggleCapability={requestCapabilityChange}
                savingId={savingPluginId}
                busy={saving}
            />
        </div>
    );
}

function FeatureRowView({
    row,
    draft,
    savingKey,
    onChange,
    onOpenDetail,
    view,
    depth = 0,
    extraRequired = [],
    nested = false,
}: {
    row: FeatureRow;
    draft: FeatureAvailability;
    savingKey: FeatureKey | "homeHallMode" | null;
    onChange: (key: FeatureKey, enabled: boolean) => void;
    onOpenDetail: (row: FeatureRow) => void;
    view: FeatureView;
    /** 依赖视图里的层级（0 = 根）。 */
    depth?: number;
    /** 依赖视图里没被层级承载的其余前置依赖。 */
    extraRequired?: FeatureKey[];
    nested?: boolean;
}) {
    const state = rowState(draft, row);
    const parentKey = parentByKey.get(row.key);
    const parentTitle = parentKey ? featureByKey.get(parentKey)?.title : "";
    const missing = state === "partial" ? unmetRequirements(draft, row) : [];
    const badge =
        state === "on" ? (
            <AdminStatusBadge label="已开放" tone="success" />
        ) : state === "partial" ? (
            <AdminStatusBadge label="缺少依赖" tone="warning" />
        ) : state === "blocked" ? (
            <AdminStatusBadge label={`需先开启${parentTitle}`} tone="neutral" />
        ) : state === "notLoaded" ? (
            <AdminStatusBadge label="本档位未装载" tone="neutral" />
        ) : (
            <AdminStatusBadge label="已关闭" tone="neutral" />
        );
    // 开关只在「这一行真的能改」时才摆：本档位未装载 / 上级未开启的行改了也不生效，
    // 摆一个点不动的开关只会让人反复试。
    const switchable = state !== "blocked" && state !== "notLoaded";
    const group = groupByRowKey.get(row.key);
    const requiredKeys = (row.requires || []).map((requirement) => requirement.key);

    return (
        <article
            id={rowDomId(row.key)}
            className={cn("afp-row", nested && "is-nested", view === "dependency" && depth > 0 && "is-tree-child", state === "off" && "is-off", state === "blocked" && "is-blocked")}
            style={view === "dependency" && depth > 0 ? ({ "--afp-tree-depth": depth } as React.CSSProperties) : undefined}
        >
            <button type="button" className="afp-row-main afp-row-open" onClick={() => onOpenDetail(row)} aria-label={`${row.title}：查看说明`}>
                {nested ? <CornerDownRight className="afp-row-branch size-4" aria-hidden="true" /> : null}
                {view === "dependency" && depth > 0 ? <span className="afp-row-rail" aria-hidden="true" /> : null}
                <span className="afp-row-icon">{row.icon}</span>
                <span className="afp-row-copy">
                    <span className="afp-row-title">
                        <strong>{row.title}</strong>
                        <span className="afp-location">{row.location}</span>
                        {view === "dependency" && group ? <span className="afp-type-label">{group.typeLabel}</span> : null}
                    </span>
                    {view === "group" && requiredKeys.length ? (
                        <span className="afp-dep-label">
                            依赖
                            {requiredKeys.map((key) => (
                                <button key={key} type="button" className={cn("afp-dep-chip", draft[key] ? "is-on" : "is-off")} onClick={() => focusFeatureRow(key)}>
                                    {featureByKey.get(key)?.title}
                                </button>
                            ))}
                        </span>
                    ) : null}
                    {view === "dependency" && extraRequired.length ? (
                        <span className="afp-dep-label">
                            也需
                            {extraRequired.map((key) => (
                                <button key={key} type="button" className={cn("afp-dep-chip", draft[key] ? "is-on" : "is-off")} onClick={() => focusFeatureRow(key)}>
                                    {featureByKey.get(key)?.title}
                                </button>
                            ))}
                        </span>
                    ) : null}
                </span>
            </button>
            <div className="afp-row-control">
                {badge}
                {switchable ? (
                    <Switch
                        // 上级关闭时子开关不生效，按关闭显示；保存的值不变，上级重新开启后恢复。
                        checked={draft[row.key]}
                        loading={savingKey === row.key}
                        disabled={savingKey !== null}
                        onChange={(checked) => onChange(row.key, checked)}
                        aria-label={`${row.title}，切换后立即保存`}
                    />
                ) : null}
            </div>
        </article>
    );
}

/** 行详情抽屉：说明、依赖明细与配置链接都收在这里，行内只留扫读信息。 */
function FeatureDetailDrawer({ row, draft, open, onClose }: { row: FeatureRow | null; draft: FeatureAvailability; open: boolean; onClose: () => void }) {
    if (!row) return null;
    const state = rowState(draft, row);
    const parentKey = parentByKey.get(row.key);
    const parentTitle = parentKey ? featureByKey.get(parentKey)?.title : "";
    const missing = state === "partial" ? unmetRequirements(draft, row) : [];

    return (
        <AdminDrawer open={open} onClose={onClose} title={row.title} extra="改动即时保存">
            <div className="afp-detail">
                <div className="afp-detail-head">
                    <AdminStatusBadge
                        label={state === "on" ? "已开放" : state === "partial" ? "缺少依赖" : state === "blocked" ? `需先开启${parentTitle}` : state === "notLoaded" ? "本档位未装载" : "已关闭"}
                        tone={state === "on" ? "success" : state === "partial" ? "warning" : "neutral"}
                    />
                    <span className="afp-location">{row.location}</span>
                </div>
                <p className="afp-detail-desc">{row.description}</p>
                {featureRowLink(row, state)}
                {state === "notLoaded" ? (
                    <p className="afp-row-warning">
                        <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>本档位未装载该模块，需换部署档位才能开放</span>
                    </p>
                ) : null}
                {missing.map((requirement) => (
                    <p key={requirement.key} className="afp-row-warning">
                        <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>
                            <button type="button" className="afp-dep-link" onClick={() => focusFeatureRow(requirement.key)}>
                                {featureByKey.get(requirement.key)?.title}
                            </button>
                            未开启，{requirement.effect}
                        </span>
                    </p>
                ))}
            </div>
        </AdminDrawer>
    );
}

function ModelSourceRow({ draft, saving, onChange }: { draft: FeatureAvailability; saving: boolean; onChange: (key: FeatureKey, enabled: boolean) => void }) {
    const options = [
        { value: false, label: "系统渠道" },
        { value: true, label: "前台模型目录" },
    ];
    return (
        <article id={rowDomId("frontendModelsEnabled")} className="afp-row">
            <div className="afp-row-main afp-row-plain">
                <span className="afp-row-icon">
                    <Boxes className="size-3.5" aria-hidden="true" />
                </span>
                <span className="afp-row-copy">
                    <span className="afp-row-title">
                        <strong>模型来源</strong>
                        <span className="afp-location">所有模型选择器</span>
                    </span>
                </span>
            </div>
            <div className="afp-row-control">
                <div className="afp-source" role="radiogroup" aria-label="选择用户模型来源">
                    {options.map((option) => (
                        <button
                            key={option.label}
                            type="button"
                            role="radio"
                            aria-checked={draft.frontendModelsEnabled === option.value}
                            disabled={saving}
                            className={cn(draft.frontendModelsEnabled === option.value && "is-selected")}
                            onClick={() => onChange("frontendModelsEnabled", option.value)}
                        >
                            {option.label}
                        </button>
                    ))}
                </div>
                <Link to="/admin/models" className="afp-link">
                    配置前台模型
                    <ArrowUpRight className="size-3" aria-hidden="true" />
                </Link>
            </div>
        </article>
    );
}

function HomeHallModeRow({ draft, saving, onChange }: { draft: FeatureAvailability; saving: boolean; onChange: (mode: HomeHallMode) => void }) {
    const options: Array<{ value: HomeHallMode; label: string }> = [
        { value: "inspirations", label: "灵感大厅" },
        { value: "discover", label: "发现广场" },
        { value: "both", label: "双 Tab 并存" },
    ];
    const modeHint =
        draft.homeHallMode === "discover"
            ? "首页下半区展示「发现广场」，支持只读预览画布节点与一键同款深拷贝。"
            : draft.homeHallMode === "both"
              ? "首页同时提供「发现广场」与「灵感大厅」两个 Tab，供用户自由切换。"
              : "首页下半区展示老版「灵感大厅」（内置目录 + GitHub 同步提示词）。";

    return (
        <article id="admin-feature-homeHallMode" className="afp-row">
            <div className="afp-row-main">
                <span className="afp-row-icon">
                    <LayoutGrid className="size-4" aria-hidden="true" />
                </span>
                <div className="afp-row-copy">
                    <div className="afp-row-title">
                        <strong>首页灵感 / 发现模式</strong>
                        <span className="afp-location">创作首页 · 下半区</span>
                    </div>
                    <p>
                        {modeHint}
                        <Link to="/admin/discover-canvases" className="afp-link">
                            管理发现画布
                            <ArrowUpRight className="size-3" aria-hidden="true" />
                        </Link>
                    </p>
                </div>
            </div>
            <div className="afp-row-control">
                <div className="afp-source" role="radiogroup" aria-label="选择首页灵感与发现板块模式">
                    {options.map((option) => (
                        <button key={option.value} type="button" role="radio" aria-checked={draft.homeHallMode === option.value} disabled={saving} className={cn(draft.homeHallMode === option.value && "is-selected")} onClick={() => onChange(option.value)}>
                            {option.label}
                        </button>
                    ))}
                </div>
            </div>
        </article>
    );
}

function toEditablePayload(features: FeatureAvailability) {
    return {
        shortDramaEnabled: features.shortDramaEnabled,
        taskCenterEnabled: features.taskCenterEnabled,
        creditsEnabled: features.creditsEnabled,
        teamsEnabled: features.teamsEnabled,
        customChannelsEnabled: features.customChannelsEnabled,
        inspirationSourcesVisible: features.inspirationSourcesVisible,
        imageWorkbenchEnabled: features.imageWorkbenchEnabled,
        videoWorkbenchEnabled: features.videoWorkbenchEnabled,
        ecommerceEnabled: features.ecommerceEnabled,
        ecommerceVideoEnabled: features.ecommerceVideoEnabled,
        frontendModelsEnabled: features.frontendModelsEnabled,
        pluginCenterEnabled: features.pluginCenterEnabled,
        systemPluginsVisibleToUsers: features.systemPluginsVisibleToUsers,
        homeHallMode: features.homeHallMode,
    };
}

function sameEditableFeatures(left: FeatureAvailability, right: FeatureAvailability) {
    return editableFeatureKeys.every((key) => left[key] === right[key]) && left.homeHallMode === right.homeHallMode;
}

function normalizeHomeHallMode(value: unknown): HomeHallMode {
    return value === "discover" || value === "both" ? value : "inspirations";
}

function parseFeatureAvailability(value: unknown): FeatureAvailability {
    if (!value || typeof value !== "object") throw new Error("功能开放配置响应格式无效");
    const record = value as Record<string, unknown>;
    for (const key of editableFeatureKeys) {
        if (typeof record[key] !== "boolean") throw new Error("功能开放配置响应缺少有效开关状态");
    }
    return {
        welcomeEnabled: record.welcomeEnabled as boolean,
        shortDramaEnabled: record.shortDramaEnabled as boolean,
        taskCenterEnabled: record.taskCenterEnabled as boolean,
        creditsEnabled: record.creditsEnabled as boolean,
        teamsEnabled: record.teamsEnabled as boolean,
        customChannelsEnabled: record.customChannelsEnabled as boolean,
        inspirationSourcesVisible: record.inspirationSourcesVisible as boolean,
        imageWorkbenchEnabled: record.imageWorkbenchEnabled as boolean,
        videoWorkbenchEnabled: record.videoWorkbenchEnabled as boolean,
        ecommerceEnabled: record.ecommerceEnabled as boolean,
        ecommerceVideoEnabled: record.ecommerceVideoEnabled as boolean,
        frontendModelsEnabled: record.frontendModelsEnabled as boolean,
        pluginCenterEnabled: record.pluginCenterEnabled as boolean,
        systemPluginsVisibleToUsers: record.systemPluginsVisibleToUsers as boolean,
        homeHallMode: normalizeHomeHallMode(record.homeHallMode),
        configured: typeof record.configured === "boolean" ? record.configured : undefined,
        updatedBy: typeof record.updatedBy === "string" ? record.updatedBy : undefined,
        updatedAt: typeof record.updatedAt === "string" ? record.updatedAt : undefined,
    };
}
