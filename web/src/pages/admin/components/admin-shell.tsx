import { ConfigProvider, Dropdown } from "antd";
import type { MenuProps } from "antd";
import {
    Activity,
    ArrowLeft,
    BarChart3,
    BellRing,
    Bot,
    ChevronDown,
    Coins,
    CreditCard,
    FileClock,
    HardDrive,
    Home,
    Infinity as InfinityIcon,
    LibraryBig,
    Moon,
    Palette,
    PanelLeft,
    PlugZap,
    RadioTower,
    Rows3,
    Settings2,
    Shapes,
    ShieldCheck,
    Sun,
    UsersRound,
    Wand2,
} from "lucide-react";
import { createContext, Suspense, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router";

import { BrandLogoFrame } from "@/components/brand/brand-logo";
import { AppChangelogButton } from "@/components/layout/app-changelog-modal";
import { AppFeedbackProvider } from "@/components/layout/app-feedback";
import { publishWorkspaceSidebarCollapsed, readWorkspaceSidebarCollapsed, subscribeWorkspaceSidebarCollapsed } from "@/components/layout/workspace-sidebar-state";
import { preloadWhenIdle } from "@/lib/preloadable-lazy";
import { cn } from "@/lib/utils";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";
import { preloadAdminPath } from "../admin-page-loader";
import type { AdminSearchEntry } from "../lib/navigation-search";
import { getIsolatedAdminAntTheme } from "../theme/admin-ant-theme";
import { AdminTooltip } from "../ui/controls";
import { AdminDensityProvider, useAdminDensity } from "./admin-density";
import { AdminGlobalSearch } from "./admin-global-search";
import "@/styles/admin-ui.css";
import "../theme/admin-tokens.css";
import "../theme/admin-chrome.css";

type AdminFeatureFlag = "frontendModelsEnabled";

type AdminNavigationTab = {
    path: string;
    label: string;
    keywords?: string;
    exact?: boolean;
    requireFeature?: AdminFeatureFlag;
    /** 仅用于 ⌘K 全局检索和路由归属匹配，不在页内标签栏重复渲染（例如页面自带单层 Tabs） */
    searchOnly?: boolean;
};

type AdminNavigationItem = {
    path: string;
    label: string;
    shortLabel: string;
    keywords?: string;
    icon: ReactNode;
    requireFeature?: AdminFeatureFlag;
    tabs?: AdminNavigationTab[];
};

type AdminNavigationGroup = {
    key: string;
    label: string;
    items: AdminNavigationItem[];
};

const AdminSearchEntriesContext = createContext<readonly AdminSearchEntry[]>([]);
const AdminSidebarToggleContext = createContext<{ collapsed: boolean; toggle: () => void }>({ collapsed: false, toggle: () => {} });

/**
 * shadcn/ui dashboard-01 风格扁平导航：
 * 将原 44 个碎片化入口按业务职责合并为 17 个高内聚工作中心（5 个平铺分组，零手风琴折叠点击，一屏尽览）。
 * 被合并的兄弟页面通过页头下方的单层下划线视图栏（AdminHubTabs）零闪烁切换，原有 URL 100% 保持兼容。
 */
const adminNavigation: AdminNavigationGroup[] = [
    {
        key: "overview",
        label: "监控与审计",
        items: [
            {
                path: "/admin",
                label: "运行与监控",
                shortLabel: "总览",
                keywords: "统计 仪表盘 收入 使用量 访问 性能 dashboard analytics traffic",
                icon: <BarChart3 className="size-4" />,
                tabs: [
                    { path: "/admin", label: "运行总览", exact: true, keywords: "统计 仪表盘 收入 使用量 dashboard analytics" },
                    { path: "/admin/traffic", label: "访问统计", keywords: "访问 访客 页面 操作 流量 PV UV traffic" },
                    { path: "/admin/settings/system-performance", label: "系统性能", keywords: "性能 监控 CPU 内存 缓存 队列" },
                ],
            },
            {
                path: "/admin/logs",
                label: "请求明细",
                shortLabel: "请求",
                keywords: "请求 日志 错误 调用 计费 退款 排障",
                icon: <FileClock className="size-4" />,
            },
            {
                path: "/admin/login-logs",
                label: "安全与投递",
                shortLabel: "审计",
                keywords: "登录 记录 IP 安全 邮件 发送 验证码",
                icon: <Activity className="size-4" />,
                tabs: [
                    { path: "/admin/login-logs", label: "登录日志", keywords: "登录 记录 IP 安全 设备" },
                    { path: "/admin/email-logs", label: "邮件记录", keywords: "邮件 发送 记录 验证码 投递" },
                ],
            },
        ],
    },
    {
        key: "users",
        label: "用户与财务",
        items: [
            {
                path: "/admin/users",
                label: "用户与分组",
                shortLabel: "用户",
                keywords: "账号 用户 权限 封禁 密码 用户组 倍率 VIP 定价",
                icon: <UsersRound className="size-4" />,
                tabs: [
                    { path: "/admin/users", label: "用户列表", keywords: "账号 用户 权限 封禁 密码 添加用户" },
                    { path: "/admin/user-groups", label: "用户分组", keywords: "用户组 倍率 VIP 折扣 渠道可见范围" },
                ],
            },
            {
                path: "/admin/payments",
                label: "支付与兑换",
                shortLabel: "支付",
                keywords: "支付 充值 订单 商品 会员卡 兑换码 激活码 支付宝 微信 对账",
                icon: <CreditCard className="size-4" />,
                tabs: [
                    { path: "/admin/payments", label: "支付充值", searchOnly: true, keywords: "支付 充值 订单 商品 会员卡 对账" },
                    { path: "/admin/redemption-codes", label: "兑换码", searchOnly: true, keywords: "兑换码 激活码 批次 核销" },
                ],
            },
            {
                path: "/admin/credit-operations",
                label: "积分与推广",
                shortLabel: "积分",
                keywords: "积分 余额 账务 退款 调账 签到 推广 邀请 佣金 返佣",
                icon: <Coins className="size-4" />,
                tabs: [
                    { path: "/admin/credit-operations", label: "积分运营", keywords: "积分 余额 账务 退款 人工调账 注册赠送 签到" },
                    { path: "/admin/promotion", label: "推广中心", keywords: "推广 合作人 返利 月结 二级 分销 邀请 佣金 返佣" },
                ],
            },
        ],
    },
    {
        key: "models",
        label: "模型与 Agent",
        items: [
            {
                path: "/admin/channels",
                label: "模型与协议",
                shortLabel: "渠道",
                keywords: "渠道 模型 API Key 密钥 上游 定价 请求协议 逻辑模型",
                icon: <RadioTower className="size-4" />,
                tabs: [
                    { path: "/admin/channels", label: "渠道与模型", keywords: "渠道 模型 API Key 密钥 上游 定价" },
                    { path: "/admin/request-protocols", label: "请求协议", keywords: "请求协议 接口 供应商 映射 声明式 插件 版本" },
                    { path: "/admin/models", label: "前台模型", keywords: "前台模型 逻辑模型 能力 路由", requireFeature: "frontendModelsEnabled" },
                ],
            },
            {
                path: "/admin/skills",
                label: "技能与记忆",
                shortLabel: "技能",
                keywords: "技能 skill 分类 推荐 Agent 记忆 经验",
                icon: <Wand2 className="size-4" />,
                tabs: [
                    { path: "/admin/skills", label: "技能列表", keywords: "技能 skill 上架 下架 GitHub" },
                    { path: "/admin/skill-curation", label: "技能分类", keywords: "技能 分类 策展 推荐 归类" },
                    { path: "/admin/agent-lessons", label: "Agent 记忆", keywords: "Agent 记忆 经验 文件" },
                ],
            },
            {
                path: "/admin/plugins",
                label: "插件与 MCP",
                shortLabel: "插件",
                keywords: "插件 扩展 协议 plugin MCP 工具 连接 市场",
                icon: <PlugZap className="size-4" />,
                tabs: [
                    { path: "/admin/plugins", label: "插件管理", keywords: "插件 扩展 协议 上传 plugin" },
                    { path: "/admin/mcp", label: "MCP 服务", keywords: "MCP 工具 连接 市场 Agent" },
                ],
            },
            {
                path: "/admin/ecommerce/agent",
                label: "电商 Agent",
                shortLabel: "电商",
                keywords: "电商 Agent 模型 配置 知识 技能 品类 商拍",
                icon: <Bot className="size-4" />,
                tabs: [
                    { path: "/admin/ecommerce/agent", label: "模型与上线", keywords: "电商 Agent 上线 阶段模型 配置" },
                    { path: "/admin/ecommerce/library", label: "视觉知识库", exact: true, keywords: "电商 视觉 知识库 知识源" },
                    { path: "/admin/ecommerce/library/skills", label: "创作 Skills", keywords: "电商 创作 Skills 技能" },
                    { path: "/admin/ecommerce/library/categories", label: "行业品类", keywords: "电商 行业 品类" },
                ],
            },
        ],
    },
    {
        key: "content",
        label: "内容与运营",
        items: [
            {
                path: "/admin/workbench-tools",
                label: "工作台与模板",
                shortLabel: "工具",
                keywords: "工作台 工具 首页 素材解析 media-parse 提示词 模板 分镜 prompt",
                icon: <Shapes className="size-4" />,
                tabs: [
                    { path: "/admin/workbench-tools", label: "工作台工具", keywords: "工作台 生图 视频 工具 素材解析 media-parse" },
                    { path: "/admin/prompt-templates", label: "提示词模板", keywords: "提示词 模板 短剧 分镜 prompt" },
                ],
            },
            {
                path: "/admin/official-assets",
                label: "素材与广场",
                shortLabel: "素材",
                keywords: "官方 素材 角色卡 推荐 审核 发现 广场 画布 姿势 pose",
                icon: <LibraryBig className="size-4" />,
                tabs: [
                    { path: "/admin/official-assets", label: "官方素材库", keywords: "官方 素材 角色卡 预设 公共资产" },
                    { path: "/admin/official-asset-recommendations", label: "推荐审核", keywords: "素材 推荐 审核 角色卡 退回 发布" },
                    { path: "/admin/discover-canvases", label: "发现画布", keywords: "发现 广场 画布 模板 复刻 一键同款" },
                    { path: "/admin/pose-library", label: "姿势库", keywords: "姿势 动作 视角 同步 pose" },
                ],
            },
            {
                path: "/admin/announcements",
                label: "公告与反馈",
                shortLabel: "公告",
                keywords: "公告 更新 弹窗 通知 横幅 反馈 工单 建议 问题",
                icon: <BellRing className="size-4" />,
                tabs: [
                    { path: "/admin/announcements", label: "系统公告", keywords: "公告 更新 弹窗 发布" },
                    { path: "/admin/banner-announcements", label: "常驻通知", keywords: "常驻 通知 横幅 顶部" },
                    { path: "/admin/feedbacks", label: "用户反馈", keywords: "反馈 工单 建议 Bug 答复" },
                ],
            },
        ],
    },
    {
        key: "settings",
        label: "系统设置",
        items: [
            {
                path: "/admin/settings/appearance",
                label: "站点及外观",
                shortLabel: "外观",
                keywords: "站点 外观 品牌 主题 Logo 皮肤 欢迎页 更新公告 页脚 ICP",
                icon: <Palette className="size-4" />,
            },
            {
                path: "/admin/settings/features",
                label: "功能与认证",
                shortLabel: "认证",
                keywords: "功能 开关 开放 登录 注册 验证码 短信 邮件 SMTP 绘图 tldraw",
                icon: <ShieldCheck className="size-4" />,
                tabs: [
                    { path: "/admin/settings/features", label: "功能开放", keywords: "功能 开关 开放 模块" },
                    { path: "/admin/settings/access", label: "登录与注册", keywords: "登录 注册 认证 Linux.do 协议" },
                    { path: "/admin/settings/sms", label: "短信与验证码", keywords: "短信 阿里云 腾讯云 手机号 验证码" },
                    { path: "/admin/settings/email", label: "邮件服务", keywords: "邮件 SMTP 发信 邮箱 授权码" },
                    { path: "/admin/settings/drawing-engine", label: "绘图工具", keywords: "绘图 画板 Excalidraw tldraw" },
                ],
            },
            {
                path: "/admin/settings/storage",
                label: "存储与备份",
                shortLabel: "存储",
                keywords: "存储 OSS S3 对象存储 资源 文件 清理 方舟 火山 数据库 备份 恢复",
                icon: <HardDrive className="size-4" />,
                tabs: [
                    { path: "/admin/settings/storage", label: "存储服务", keywords: "存储 OSS S3 COS Kodo TOS 对象存储" },
                    { path: "/admin/resources", label: "存储资源", keywords: "资源 文件 素材 存储 容量 清理" },
                    { path: "/admin/settings/ark-private-assets", label: "方舟素材库", keywords: "方舟 素材库 火山 真人 虚拟" },
                    { path: "/admin/settings/database-backup", label: "数据库备份", keywords: "数据库 备份 定时 恢复 密钥" },
                ],
            },
            {
                path: "/admin/settings/runtime-policy",
                label: "策略与维护",
                shortLabel: "策略",
                keywords: "资源 策略 并发 限流 配额 worker 响应 拦截 敏感词 第三方 LibTV 系统 更新 升级",
                icon: <Settings2 className="size-4" />,
                tabs: [
                    { path: "/admin/settings/runtime-policy", label: "资源与策略", keywords: "资源 策略 并发 限流 配额 超时 worker" },
                    { path: "/admin/settings/response-interception", label: "响应拦截", keywords: "模型 响应 拦截 敏感词 错误替换" },
                    { path: "/admin/settings/third-party", label: "第三方参数", keywords: "第三方 参数 配置 密钥 LibTV" },
                    { path: "/admin/settings/system-update", label: "系统更新", keywords: "系统 更新 升级 版本 回退 部署" },
                ],
            },
        ],
    },
];

function isAdminNavigationPath(pathname: string, navigationPath: string, exact = false) {
    if (navigationPath === "/admin" || exact) {
        return pathname === navigationPath;
    }
    return pathname === navigationPath || pathname.startsWith(`${navigationPath}/`);
}

function matchNavigationItem(pathname: string, item: AdminNavigationItem): AdminNavigationTab | undefined {
    if (item.tabs?.length) {
        const orderedTabs = [...item.tabs].sort((left, right) => right.path.length - left.path.length);
        const matchedTab = orderedTabs.find((tab) => isAdminNavigationPath(pathname, tab.path, tab.exact));
        if (matchedTab) return matchedTab;
    }
    if (isAdminNavigationPath(pathname, item.path, item.path === "/admin")) {
        return { path: item.path, label: item.label };
    }
    return undefined;
}

function findAdminNavigation(pathname: string) {
    for (const group of adminNavigation) {
        for (const item of group.items) {
            const activeTab = matchNavigationItem(pathname, item);
            if (activeTab) return { group, item, activeTab };
        }
    }
    return undefined;
}

function visibleTabsForItem(item: AdminNavigationItem, features: Partial<Record<AdminFeatureFlag, boolean>>, pathname?: string) {
    if (!item.tabs?.length) return [];
    return item.tabs.filter((tab) => !tab.searchOnly && (!tab.requireFeature || features[tab.requireFeature] || (pathname ? isAdminNavigationPath(pathname, tab.path, tab.exact) : false)));
}

function visibleNavigationGroups(features: Partial<Record<AdminFeatureFlag, boolean>>) {
    return adminNavigation
        .map((group) => ({
            ...group,
            items: group.items.filter((item) => !item.requireFeature || features[item.requireFeature]),
        }))
        .filter((group) => group.items.length > 0);
}

function buildAdminSearchEntries(features: Partial<Record<AdminFeatureFlag, boolean>>): AdminSearchEntry[] {
    const seen = new Set<string>();
    const entries: AdminSearchEntry[] = [];
    for (const group of visibleNavigationGroups(features)) {
        for (const item of group.items) {
            if (!seen.has(item.path)) {
                seen.add(item.path);
                entries.push({ path: item.path, label: item.label, group: group.label, keywords: item.keywords });
            }
            for (const tab of item.tabs || []) {
                if (tab.requireFeature && !features[tab.requireFeature]) continue;
                if (seen.has(tab.path)) continue;
                seen.add(tab.path);
                entries.push({
                    path: tab.path,
                    label: tab.label,
                    group: `${group.label} · ${item.label}`,
                    keywords: [item.label, tab.keywords].filter(Boolean).join(" "),
                });
            }
        }
    }
    return entries;
}

function adminPopupContainer(node?: HTMLElement) {
    return document.getElementById("admin-root") || node?.closest("[data-admin-root]") || document.body;
}

export function AdminShell() {
    const userId = useUserStore((state) => state.user?.id);
    return (
        <AdminDensityProvider key={userId || "anonymous"} userId={userId}>
            <AdminShellLayout />
        </AdminDensityProvider>
    );
}

function AdminShellLayout() {
    const { density } = useAdminDensity();
    const features = useUserStore((state) => state.features);
    const searchEntries = useMemo(() => buildAdminSearchEntries(features), [features]);
    const appearance = useAppearanceStore((state) => state.appearance);
    const [collapsed, setCollapsed] = useState(readWorkspaceSidebarCollapsed);
    const dark = useThemeStore((state) => state.theme === "dark");

    useEffect(() => {
        document.body.classList.add("admin-overlays");
        return () => document.body.classList.remove("admin-overlays");
    }, []);

    useEffect(() => {
        return subscribeWorkspaceSidebarCollapsed(setCollapsed);
    }, []);

    const toggleCollapsed = () => {
        const next = !collapsed;
        setCollapsed(next);
        publishWorkspaceSidebarCollapsed(next);
    };

    return (
        <ConfigProvider theme={getIsolatedAdminAntTheme(dark, appearance.activeSkin)} getPopupContainer={(node) => adminPopupContainer(node)}>
            <AppFeedbackProvider>
                <AdminSidebarToggleContext.Provider value={{ collapsed, toggle: toggleCollapsed }}>
                    <main id="admin-root" data-admin-root data-admin-density={density} className="admin-shell flex h-full min-h-0 overflow-hidden">
                        {/* Left Sidebar (shadcn dashboard-01 / Sidebar-01 flat inset navigation) */}
                        <aside className={cn("admin-sidebar hidden shrink-0 flex-col overflow-hidden lg:flex", collapsed && "is-collapsed")}>
                            <div className="admin-sidebar-identity shrink-0">
                                <AdminTooltip title={collapsed ? (appearance.updates?.enabled ? "查看更新公告" : "查看更新日志") : undefined} placement="right">
                                    <AppChangelogButton
                                        className={cn("admin-sidebar-brand-button", collapsed && "is-collapsed")}
                                        icon={
                                            <BrandLogoFrame
                                                className="admin-sidebar-brand-mark grid shrink-0 place-items-center bg-foreground text-background"
                                                logoClassName="size-4 object-contain"
                                                alt=""
                                                fallback={<InfinityIcon className="size-3.5" />}
                                            />
                                        }
                                        label={appearance.brandName}
                                        showLabel={!collapsed}
                                        showVersion={!collapsed}
                                        labelClassName="admin-sidebar-brand-title"
                                        versionClassName="admin-sidebar-brand-version"
                                    />
                                </AdminTooltip>
                            </div>
                            {!collapsed && searchEntries.length ? (
                                <div className="admin-sidebar-search shrink-0">
                                    <AdminGlobalSearch entries={searchEntries} />
                                </div>
                            ) : null}
                            <AdminNavigation collapsed={collapsed} />
                            <div className={cn("admin-sidebar-footer shrink-0", collapsed && "is-collapsed")}>
                                <AdminTooltip title={collapsed ? "返回创作台" : undefined} placement="right">
                                    <NavLink to="/" aria-label={collapsed ? "返回创作台" : undefined} className={cn("admin-nav-link", collapsed && "is-collapsed")}>
                                        <Home className="size-4" strokeWidth={1.6} />
                                        {collapsed ? <span className="admin-nav-short-label">返回</span> : <span>返回创作台</span>}
                                    </NavLink>
                                </AdminTooltip>
                            </div>
                        </aside>

                        {/* Right Inset Stage (shadcn dashboard-01 rounded-xl inset card) */}
                        <section className="admin-inset-stage relative flex min-w-0 flex-1 flex-col overflow-hidden">
                            <MobileAdminNavigation />
                            <AdminSearchEntriesContext.Provider value={searchEntries}>
                                <Suspense
                                    fallback={
                                        <div className="p-8 text-sm text-[var(--admin-text-muted)]" role="status">
                                            正在加载管理页面…
                                        </div>
                                    }
                                >
                                    <Outlet />
                                </Suspense>
                            </AdminSearchEntriesContext.Provider>
                        </section>
                    </main>
                </AdminSidebarToggleContext.Provider>
            </AppFeedbackProvider>
        </ConfigProvider>
    );
}

export function AdminPageFrame({
    title,
    description,
    actions,
    back,
    scroll = false,
    className,
    children,
}: {
    title: string;
    description?: ReactNode;
    actions?: ReactNode;
    back?: { label: string; onClick: () => void };
    scroll?: boolean;
    className?: string;
    children: ReactNode;
}) {
    const location = useLocation();
    const features = useUserStore((state) => state.features);
    const current = findAdminNavigation(location.pathname);
    const { collapsed, toggle } = useContext(AdminSidebarToggleContext);
    const searchEntries = useContext(AdminSearchEntriesContext);
    const hubTabs = useMemo(() => (current && !back ? visibleTabsForItem(current.item, features, location.pathname) : []), [back, current, features, location.pathname]);
    const showHubTabs = hubTabs.length > 1;
    const headerTitle = showHubTabs && current ? current.item.label : title;

    useEffect(() => {
        if (!showHubTabs) return;
        const loaders = hubTabs.filter((tab) => tab.path !== location.pathname).map((tab) => () => preloadAdminPath(tab.path));
        if (loaders.length) preloadWhenIdle(loaders);
    }, [hubTabs, location.pathname, showHubTabs]);

    return (
        <div className={cn("admin-page-root", scroll && "admin-page-root-scrollable", className)}>
            {/* 单层 48px shadcn SiteHeader：侧栏折叠按钮 | 面包屑 / H1 标题 · 摘要  .........  页面操作 | 全局纯图标工具 */}
            <header className="admin-page-header flex shrink-0 items-center justify-between">
                <div className="admin-site-header-left flex min-w-0 items-center gap-2">
                    <AdminTooltip title={collapsed ? "展开侧栏" : "收起侧栏"} placement="bottom">
                        <button type="button" className="admin-icon-button hidden shrink-0 lg:grid" aria-label={collapsed ? "展开侧栏" : "收起侧栏"} aria-expanded={!collapsed} onClick={toggle}>
                            <PanelLeft className="size-4" aria-hidden="true" />
                        </button>
                    </AdminTooltip>
                    <span className="admin-topbar-divider hidden lg:inline-block" aria-hidden="true" />
                    {back ? (
                        <AdminTooltip title={back.label}>
                            <button type="button" className="admin-icon-button shrink-0" aria-label={back.label} onClick={back.onClick}>
                                <ArrowLeft className="size-4" />
                            </button>
                        </AdminTooltip>
                    ) : null}
                    <nav className="admin-page-location min-w-0" aria-label="当前位置">
                        <span className="admin-page-location-section hidden sm:inline">{current?.group.label ?? "管理后台"}</span>
                        <span className="admin-page-location-separator hidden sm:inline" aria-hidden="true">
                            /
                        </span>
                        {back && current ? (
                            <>
                                <Link to={current.item.path} className="admin-page-location-section is-link">
                                    {current.item.label}
                                </Link>
                                <span className="admin-page-location-separator" aria-hidden="true">
                                    /
                                </span>
                            </>
                        ) : null}
                        <h1 className="admin-page-title truncate">{headerTitle}</h1>
                    </nav>
                    {description ? (
                        <>
                            <span className="admin-header-dot hidden xl:inline-block" aria-hidden="true" />
                            <div className="admin-page-description hidden truncate xl:flex">{description}</div>
                        </>
                    ) : null}
                </div>

                <div className="admin-page-actions flex shrink-0 items-center">
                    {collapsed && searchEntries.length ? (
                        <div className="hidden lg:block">
                            <AdminGlobalSearch entries={searchEntries} />
                        </div>
                    ) : null}
                    {actions ? (
                        <>
                            <div className="admin-page-primary-actions flex items-center gap-2">{actions}</div>
                            <span className="admin-topbar-divider hidden lg:inline-block" aria-hidden="true" />
                        </>
                    ) : null}
                    <div className="admin-global-icon-group hidden items-center gap-0.5 lg:flex">
                        <AdminAgentButton />
                        <AdminDensityButton />
                        <AdminThemeButton />
                    </div>
                </div>
            </header>

            {showHubTabs ? (
                <div className="admin-hub-tabs-bar shrink-0">
                    <nav className="admin-underline-tabs" aria-label={`${headerTitle}子视图`}>
                        {hubTabs.map((tab) => {
                            const active = current?.activeTab.path === tab.path;
                            return (
                                <NavLink
                                    key={tab.path}
                                    to={tab.path}
                                    end={Boolean(tab.exact || tab.path === "/admin")}
                                    aria-current={active ? "page" : undefined}
                                    className={cn("admin-underline-tab", active && "is-active")}
                                    onMouseEnter={() => void preloadAdminPath(tab.path)}
                                    onFocus={() => void preloadAdminPath(tab.path)}
                                >
                                    {tab.label}
                                </NavLink>
                            );
                        })}
                    </nav>
                </div>
            ) : null}

            <div className={cn("admin-page-frame", scroll && "admin-page-frame-scrollable")}>{children}</div>
        </div>
    );
}

function AdminAgentButton() {
    return (
        <AdminTooltip title="AI 管理助手" placement="bottom">
            <button type="button" className="admin-icon-button shrink-0" aria-label="打开 AI 管理助手" onClick={() => useGlobalAgentStore.getState().openAgent()}>
                <Bot className="size-4" aria-hidden="true" />
            </button>
        </AdminTooltip>
    );
}

function AdminDensityButton() {
    const { density, toggleDensity } = useAdminDensity();
    return (
        <AdminTooltip title={density === "compact" ? "当前紧凑行距（点击切为舒适）" : "当前舒适行距（点击切为紧凑）"} placement="bottom">
            <button type="button" className="admin-icon-button shrink-0" onClick={toggleDensity} aria-label="紧凑表格行距" aria-pressed={density === "compact"}>
                <Rows3 className="size-4" aria-hidden="true" />
            </button>
        </AdminTooltip>
    );
}

function AdminThemeButton() {
    const theme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const dark = theme === "dark";

    return (
        <AdminTooltip title={dark ? "切换到浅色主题" : "切换到深色主题"} placement="bottom">
            <button type="button" className="admin-page-theme-toggle shrink-0" onClick={() => setTheme(dark ? "light" : "dark")} aria-label={dark ? "切换到浅色主题" : "切换到深色主题"}>
                {dark ? <Sun className="size-4" aria-hidden="true" /> : <Moon className="size-4" aria-hidden="true" />}
            </button>
        </AdminTooltip>
    );
}

function MobileAdminNavigation() {
    const features = useUserStore((state) => state.features);
    const location = useLocation();
    const visibleGroups = visibleNavigationGroups(features);
    const current = findAdminNavigation(location.pathname);
    const currentItem = current?.item;
    const menuItems: MenuProps["items"] = visibleGroups.map((group) => ({
        type: "group",
        key: `group-${group.key}`,
        label: group.label,
        children: group.items.map((item) => ({
            key: item.path,
            label: (
                <Link to={item.path} className="admin-mobile-navigation-menu-link">
                    {item.icon}
                    <span>{item.label}</span>
                </Link>
            ),
        })),
    }));

    return (
        <nav className="admin-mobile-navigation flex shrink-0 items-center justify-between gap-2 lg:hidden" aria-label="管理后台导航">
            <Dropdown menu={{ items: menuItems, selectable: true, selectedKeys: currentItem ? [currentItem.path] : [], className: "admin-mobile-navigation-menu" }} trigger={["click"]} placement="bottomLeft">
                <button type="button" className="admin-mobile-navigation-trigger" aria-label={`打开管理后台导航，当前页面${currentItem?.label || "未知"}`}>
                    <span className="admin-mobile-navigation-current-icon">{currentItem?.icon}</span>
                    <span className="min-w-0 text-left">
                        <span className="admin-mobile-navigation-eyebrow">管理后台</span>
                        <span className="admin-mobile-navigation-current-label">{currentItem?.label || "选择页面"}</span>
                    </span>
                    <ChevronDown className="size-3.5 shrink-0" aria-hidden="true" />
                </button>
            </Dropdown>
            <div className="flex shrink-0 items-center gap-1">
                <AdminThemeButton />
                <button type="button" className="admin-mobile-navigation-action admin-mobile-agent-entry" aria-label="打开 Agent 助手" title="打开 Agent 助手" onClick={() => useGlobalAgentStore.getState().openAgent()}>
                    <Bot className="size-4" />
                </button>
                <AdminTooltip title="返回创作台">
                    <Link to="/" className="admin-mobile-navigation-action" aria-label="返回创作台">
                        <Home className="size-4" aria-hidden="true" />
                    </Link>
                </AdminTooltip>
                <AppChangelogButton className="admin-mobile-navigation-action [&_svg]:size-4" />
            </div>
        </nav>
    );
}

function AdminNavigation({ collapsed }: { collapsed: boolean }) {
    const features = useUserStore((state) => state.features);
    const location = useLocation();
    const groups = visibleNavigationGroups(features);
    const current = findAdminNavigation(location.pathname);

    const renderItem = (item: AdminNavigationItem) => {
        const active = current?.item.path === item.path;
        return (
            <AdminTooltip key={item.path} delay={100} title={collapsed ? item.label : undefined} placement="right">
                <NavLink
                    to={item.path}
                    end={item.path === "/admin"}
                    aria-label={collapsed ? item.label : undefined}
                    aria-current={active ? "page" : undefined}
                    className={cn("admin-nav-link", collapsed && "is-collapsed", active && "is-active")}
                    onMouseEnter={() => void preloadAdminPath(item.path)}
                >
                    {item.icon}
                    {collapsed ? <span className="admin-nav-short-label">{item.shortLabel}</span> : <span className="truncate">{item.label}</span>}
                </NavLink>
            </AdminTooltip>
        );
    };

    return (
        <nav className="admin-sidebar-nav thin-scrollbar flex-1 overflow-y-auto" aria-label="管理后台菜单">
            {groups.map((group) => (
                <div key={group.key} className="admin-nav-group">
                    {collapsed ? <div className="admin-nav-collapsed-separator" /> : <div className="admin-nav-group-label">{group.label}</div>}
                    <div className={cn("admin-nav-group-items", collapsed && "is-collapsed")}>{group.items.map(renderItem)}</div>
                </div>
            ))}
        </nav>
    );
}
