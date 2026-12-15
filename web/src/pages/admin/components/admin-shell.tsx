import { ConfigProvider, Dropdown } from "antd";
import type { MenuProps } from "antd";
import {
    Activity,
    ArrowLeft,
    BarChart3,
    BellRing,
    Banknote,
    BookMarked,
    Bot,
    ChevronDown,
    CloudUpload,
    Coins,
    CreditCard,
    Crown,
    Database,
    FileClock,
    Gem,
    HardDrive,
    Home,
    Inbox,
    Infinity as InfinityIcon,
    KeyRound,
    Layers3,
    LayoutGrid,
    LibraryBig,
    LogIn,
    MailSearch,
    Mail,
    Megaphone,
    MessageSquareText,
    Moon,
    MousePointerClick,
    Paintbrush,
    Palette,
    PanelLeftClose,
    PanelLeftOpen,
    PersonStanding,
    PlugZap,
    RadioTower,
    Clapperboard,
    ListChecks,
    RefreshCw,
    Rows3,
    Settings2,
    Shapes,
    ShieldAlert,
    ShieldCheck,
    Sparkles,
    Sun,
    TicketCheck,
    ToggleLeft,
    UsersRound,
    Video,
    Wand2,
} from "lucide-react";
import { createContext, Suspense, useContext, useEffect, useState, type ReactNode } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router";

import { AppChangelogButton } from "@/components/layout/app-changelog-modal";
import { BrandLogoFrame } from "@/components/brand/brand-logo";
import { publishWorkspaceSidebarCollapsed, readWorkspaceSidebarCollapsed, subscribeWorkspaceSidebarCollapsed } from "@/components/layout/workspace-sidebar-state";
import { AppFeedbackProvider } from "@/components/layout/app-feedback";
import { cn } from "@/lib/utils";
import { useThemeStore } from "@/stores/use-theme-store";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { getIsolatedAdminAntTheme } from "../theme/admin-ant-theme";
import { AdminTooltip } from "../ui/controls";
import { AdminGlobalSearch } from "./admin-global-search";
import type { AdminSearchEntry } from "../lib/navigation-search";
import { AdminDensityProvider, useAdminDensity } from "./admin-density";
import "@/styles/admin-ui.css";
import "../theme/admin-tokens.css";
import "../theme/admin-chrome.css";

type AdminNavigationItem = {
    path: string;
    label: string;
    /** 折叠侧栏图标下方的两字名称，与用户端折叠导航保持一致。 */
    shortLabel: string;
    keywords?: string;
    icon: ReactNode;
    requireFeature?: "frontendModelsEnabled";
};

type AdminNavigationGroup = { key: string; label: string; items: AdminNavigationItem[] };

// 一个页面一个入口，按管理员的工作对象分组：先看运行状况，再处理用户与钱，再管模型供给，最后是低频的平台配置。
const AdminSearchEntriesContext = createContext<readonly AdminSearchEntry[]>([]);

const adminNavigation: AdminNavigationGroup[] = [
    {
        key: "overview",
        label: "运营监控",
        items: [
            { path: "/admin", keywords: "统计 仪表盘 收入 使用量 dashboard analytics", label: "运行总览", shortLabel: "总览", icon: <BarChart3 className="size-4" /> },
            { path: "/admin/traffic", keywords: "访问 访客 页面 操作 流量 traffic", label: "访问统计", shortLabel: "访问", icon: <MousePointerClick className="size-4" /> },
            { path: "/admin/logs", keywords: "请求 日志 错误 调用 计费 退款", label: "请求明细", shortLabel: "请求", icon: <FileClock className="size-4" /> },
            { path: "/admin/login-logs", keywords: "登录 记录 IP 安全", label: "登录日志", shortLabel: "登录", icon: <LogIn className="size-4" /> },
            { path: "/admin/email-logs", keywords: "邮件 发送 记录 验证码", label: "邮件记录", shortLabel: "邮件", icon: <MailSearch className="size-4" /> },
            { path: "/admin/settings/system-performance", keywords: "性能 监控 CPU 内存 缓存 队列", label: "系统性能", shortLabel: "性能", icon: <Activity className="size-4" /> },
        ],
    },
    {
        key: "users",
        label: "用户与运营",
        items: [
            { path: "/admin/users", keywords: "账号 用户 权限 封禁 会员", label: "用户管理", shortLabel: "用户", icon: <UsersRound className="size-4" /> },
            { path: "/admin/user-groups", keywords: "用户组 分组 VIP 权益", label: "用户分组", shortLabel: "分组", icon: <Crown className="size-4" /> },
            { path: "/admin/credit-operations", keywords: "积分 余额 调整 流水", label: "积分运营", shortLabel: "积分", icon: <Coins className="size-4" /> },
            { path: "/admin/payments", keywords: "支付 充值 订单 商品 支付宝 微信", label: "支付充值", shortLabel: "支付", icon: <CreditCard className="size-4" /> },
            { path: "/admin/redemption-codes", keywords: "兑换码 兑换 充值", label: "兑换码", shortLabel: "兑换", icon: <TicketCheck className="size-4" /> },
            { path: "/admin/subscriptions", keywords: "订阅 套餐 会员 权益 周期 额度", label: "订阅套餐", shortLabel: "订阅", icon: <Gem className="size-4" /> },
            { path: "/admin/invites", keywords: "邀请 记录 奖励 佣金 拉新", label: "邀请记录", shortLabel: "邀请", icon: <UsersRound className="size-4" /> },
            { path: "/admin/settings/invite", keywords: "邀请 设置 奖励 规则 佣金", label: "邀请设置", shortLabel: "邀请设置", icon: <Settings2 className="size-4" /> },
            { path: "/admin/withdrawals", keywords: "提现 审核 打款 余额 佣金", label: "提现审核", shortLabel: "提现", icon: <Banknote className="size-4" /> },
            { path: "/admin/announcements", keywords: "公告 通知 系统", label: "系统公告", shortLabel: "公告", icon: <BellRing className="size-4" /> },
            { path: "/admin/banner-announcements", keywords: "通知 横幅 公告", label: "入驻通知", shortLabel: "通知", icon: <Megaphone className="size-4" /> },
            { path: "/admin/feedbacks", keywords: "反馈 用户 建议 问题", label: "用户反馈", shortLabel: "反馈", icon: <Inbox className="size-4" /> },
            { path: "/admin/agent-lessons", keywords: "Agent 经验 教训", label: "Agent 经验", shortLabel: "经验", icon: <BookMarked className="size-4" /> },
        ],
    },
    {
        key: "models",
        label: "模型与渠道",
        items: [
            { path: "/admin/channels", keywords: "渠道 模型 API Key 密钥 上游 定价 协议", label: "渠道与模型", shortLabel: "渠道", icon: <RadioTower className="size-4" /> },
            { path: "/admin/request-protocols", keywords: "请求协议 接口 供应商 映射 声明式 插件 版本", label: "请求协议", shortLabel: "协议", icon: <PlugZap className="size-4" /> },
            { path: "/admin/settings/native-video-protocols", keywords: "原生视频 视频拆解 协议 能力 URL Base64 音轨 多模态", label: "视频输入能力", shortLabel: "视频能力", icon: <Video className="size-4" /> },
            { path: "/admin/models", keywords: "前台模型 逻辑模型 能力", label: "前台模型", shortLabel: "模型", icon: <Layers3 className="size-4" />, requireFeature: "frontendModelsEnabled" },
        ],
    },
    {
        key: "creation",
        label: "创作与扩展",
        items: [
            { path: "/admin/workbench-tools", keywords: "工作台 工具 首页", label: "工作台工具", shortLabel: "工具", icon: <Shapes className="size-4" /> },
            { path: "/admin/prompt-templates", keywords: "提示词 模板 分镜 prompt", label: "提示词模板", shortLabel: "模板", icon: <MessageSquareText className="size-4" /> },
            { path: "/admin/garment-library", label: "服装库", shortLabel: "服装", icon: <PersonStanding className="size-4" /> },
            { path: "/admin/pose-library", keywords: "姿势 动作 pose", label: "姿势库", shortLabel: "姿势", icon: <PersonStanding className="size-4" /> },
            { path: "/admin/settings/drawing-engine", keywords: "绘图 画板 引擎", label: "绘图工具", shortLabel: "绘图", icon: <Paintbrush className="size-4" /> },
            { path: "/admin/plugins", keywords: "插件 扩展 协议 plugin", label: "插件管理", shortLabel: "插件", icon: <PlugZap className="size-4" /> },
            { path: "/admin/mcp", keywords: "MCP 工具 连接 市场 Agent", label: "MCP 管理", shortLabel: "MCP", icon: <PlugZap className="size-4" /> },
            { path: "/admin/skills", keywords: "技能 skill", label: "技能管理", shortLabel: "技能", icon: <Wand2 className="size-4" /> },
            { path: "/admin/skill-curation", keywords: "技能 分类 推荐", label: "技能分类", shortLabel: "分类", icon: <Sparkles className="size-4" /> },
            { path: "/admin/resources", keywords: "资源 文件 素材 存储 清理", label: "存储资源", shortLabel: "资源", icon: <Database className="size-4" /> },
            { path: "/admin/official-assets", keywords: "官方 素材 角色卡 预设 公共资产", label: "官方素材库", shortLabel: "素材", icon: <LibraryBig className="size-4" /> },
            { path: "/admin/discover-canvases", keywords: "发现 广场 画布 模板 复刻 一键同款", label: "发现画布管理", shortLabel: "发现", icon: <LayoutGrid className="size-4" /> },
            { path: "/admin/official-asset-recommendations", keywords: "素材 推荐 审核 角色卡 退回 发布", label: "素材推荐审核", shortLabel: "审核", icon: <Inbox className="size-4" /> },
        ],
    },
    {
        key: "ecommerce-agent",
        label: "电商 Agent",
        items: [
            { path: "/admin/ecommerce/agent", keywords: "电商 Agent 模型 配置", label: "电商 Agent 配置", shortLabel: "配置", icon: <Bot className="size-4" /> },
            { path: "/admin/ecommerce/douyin", keywords: "抖音 热榜 榜单", label: "爆款视频采集", shortLabel: "榜单", icon: <Database className="size-4" /> },
            { path: "/admin/ecommerce/services", keywords: "抖音 采集 SandBase 火山引擎 豆包 Brave API Key 搜索 联网 连通性 测试", label: "电商服务密钥", shortLabel: "密钥", icon: <KeyRound className="size-4" /> },
            { path: "/admin/template-reviews", keywords: "电商 视频 作品 模板 发布 举报 上架", label: "作品与模板审核", shortLabel: "审核", icon: <Inbox className="size-4" /> },
            { path: "/admin/ecommerce/workflows", keywords: "画布 工作流 模板 投稿 审核", label: "电商工作流", shortLabel: "流程", icon: <ListChecks className="size-4" /> },
            { path: "/admin/ecommerce/clip", keywords: "剪辑 知识库 规则 计价 计费 语音识别 Whisper ASR 字幕", label: "智能剪辑设置", shortLabel: "剪辑", icon: <Clapperboard className="size-4" /> },
            { path: "/admin/ecommerce/features", label: "功能开放", shortLabel: "功能", icon: <Settings2 className="size-4" /> },
            { path: "/admin/ecommerce/library", keywords: "电商 知识 技能 品类", label: "知识与技能", shortLabel: "知识", icon: <Database className="size-4" /> },
        ],
    },
    {
        key: "ecommerce-video-agent",
        label: "电商视频 Agent",
        items: [
            { path: "/admin/video-agent/overview", label: "运行总览", shortLabel: "总览", icon: <BarChart3 className="size-4" /> },
            { path: "/admin/video-agent/features", keywords: "爆款视频 AI 爆款解析 原片 积分 价格", label: "功能开放", shortLabel: "功能", icon: <ToggleLeft className="size-4" /> },
            { path: "/admin/video-agent/models", label: "分析与声音模型", shortLabel: "模型", icon: <RadioTower className="size-4" /> },
            { path: "/admin/video-agent/video-models", label: "视频生成模型", shortLabel: "视频", icon: <Clapperboard className="size-4" /> },
            { path: "/admin/video-agent/knowledge", label: "模型知识库", shortLabel: "知识", icon: <Database className="size-4" /> },
            { path: "/admin/video-agent/tasks", label: "任务管理", shortLabel: "任务", icon: <ListChecks className="size-4" /> },
        ],
    },
    {
        key: "settings",
        label: "系统设置",
        items: [
            { path: "/admin/settings/appearance", keywords: "站点 外观 品牌 主题 Logo 皮肤", label: "站点及外观", shortLabel: "外观", icon: <Palette className="size-4" /> },
            { path: "/admin/settings/features", keywords: "功能 开关 特性", label: "功能开关", shortLabel: "功能", icon: <ToggleLeft className="size-4" /> },
            { path: "/admin/settings/access", keywords: "登录 注册 验证码 认证", label: "登录与注册", shortLabel: "注册", icon: <ShieldCheck className="size-4" /> },
            { path: "/admin/settings/email", keywords: "邮件 SMTP 发送 邮箱", label: "邮件设置", shortLabel: "邮件", icon: <Mail className="size-4" /> },
            { path: "/admin/settings/sms", keywords: "短信 短信服务 验证码 签名 模板 阿里云 腾讯云 手机号 认证策略", label: "短信服务", shortLabel: "短信", icon: <MessageSquareText className="size-4" /> },
            { path: "/admin/settings/storage", keywords: "存储 OSS S3 对象存储 上传", label: "存储设置", shortLabel: "存储", icon: <HardDrive className="size-4" /> },
            { path: "/admin/settings/database-backup", keywords: "数据库 备份 定时 恢复 密钥", label: "数据库备份", shortLabel: "备份", icon: <Database className="size-4" /> },
            { path: "/admin/settings/runtime-policy", keywords: "资源 策略 限流 并发 任务 worker", label: "资源配置", shortLabel: "资源", icon: <Settings2 className="size-4" /> },
            { path: "/admin/settings/ark-private-assets", keywords: "方舟 素材库 火山", label: "方舟素材库", shortLabel: "素材", icon: <CloudUpload className="size-4" /> },
            { path: "/admin/settings/third-party", keywords: "第三方 渠道 密钥 LibTV", label: "第三方设置", shortLabel: "三方", icon: <KeyRound className="size-4" /> },
            { path: "/admin/settings/response-interception", keywords: "模型 响应 拦截 回写 改写", label: "模型响应拦截", shortLabel: "拦截", icon: <ShieldAlert className="size-4" /> },
            { path: "/admin/settings/system-update", keywords: "系统 更新 版本 升级", label: "系统更新", shortLabel: "更新", icon: <RefreshCw className="size-4" /> },
        ],
    },
];

function isAdminNavigationPath(pathname: string, navigationPath: string) {
    if (navigationPath === "/admin") {
        return pathname === navigationPath;
    }
    return pathname === navigationPath || pathname.startsWith(`${navigationPath}/`);
}

function findAdminNavigation(pathname: string) {
    for (const group of adminNavigation) {
        const item = group.items.find((candidate) => isAdminNavigationPath(pathname, candidate.path));
        if (item) return { group, item };
    }
    return undefined;
}

function visibleNavigationGroups(features: Partial<Record<"frontendModelsEnabled", boolean>>) {
    return adminNavigation.map((group) => ({ ...group, items: group.items.filter((item) => !item.requireFeature || features[item.requireFeature]) })).filter((group) => group.items.length > 0);
}

const expandedGroupsStorageKey = "admin-nav-expanded-groups-v2";

function readExpandedGroups(currentGroupKey?: string): Set<string> {
    const fallback = new Set(currentGroupKey ? [currentGroupKey] : []);
    if (typeof window === "undefined") return fallback;
    try {
        const saved = JSON.parse(window.localStorage.getItem(expandedGroupsStorageKey) || "null") as string[] | null;
        return Array.isArray(saved) ? new Set(saved) : fallback;
    } catch {
        return fallback;
    }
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
    const searchEntries = visibleNavigationGroups(features).flatMap((group) => group.items.map((item) => ({ path: item.path, label: item.label, group: group.label, keywords: item.keywords })));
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
                <main id="admin-root" data-admin-root data-admin-density={density} className="admin-shell flex h-full min-h-0 overflow-hidden">
                    <aside className={cn("admin-sidebar hidden shrink-0 flex-col overflow-hidden lg:flex", collapsed && "is-collapsed")}>
                        <div className="admin-sidebar-identity shrink-0">
                            <AdminTooltip title={collapsed ? (appearance.updates?.enabled ? "查看更新公告" : "查看更新日志") : undefined} placement="right">
                                <AppChangelogButton
                                    className={cn("admin-sidebar-brand-button", collapsed && "is-collapsed")}
                                    icon={<BrandLogoFrame className="admin-sidebar-brand-mark grid shrink-0 place-items-center bg-foreground text-background" logoClassName="size-5 object-contain" alt="" fallback={<InfinityIcon className="size-4" />} />}
                                    label={appearance.brandName}
                                    showLabel={!collapsed}
                                    showVersion={!collapsed}
                                    labelClassName="admin-sidebar-brand-title"
                                    versionClassName="admin-sidebar-brand-version"
                                />
                            </AdminTooltip>
                        </div>
                        <AdminNavigation collapsed={collapsed} />
                        <div className={cn("admin-sidebar-footer shrink-0", collapsed && "is-collapsed")}>
                            <div className="admin-sidebar-footer-row">
                                <AdminTooltip title={collapsed ? "返回创作台" : undefined} placement="right">
                                    <NavLink to="/" aria-label={collapsed ? "返回创作台" : undefined} className={cn("admin-nav-link", collapsed && "is-collapsed")}>
                                        <Home className="size-4" strokeWidth={1.6} />
                                        {collapsed ? <span className="admin-nav-short-label">返回</span> : <span>返回创作台</span>}
                                    </NavLink>
                                </AdminTooltip>
                                {!collapsed ? (
                                    <button type="button" className="admin-sidebar-collapse-toggle" onClick={toggleCollapsed} aria-label="收起侧栏" title="收起侧栏" aria-expanded={!collapsed}>
                                        <PanelLeftClose className="size-4" strokeWidth={1.7} />
                                    </button>
                                ) : null}
                            </div>
                            {collapsed ? (
                                <button type="button" className="admin-sidebar-collapse-toggle is-collapsed" onClick={toggleCollapsed} aria-label="展开侧栏" title="展开侧栏">
                                    <PanelLeftOpen className="size-4" strokeWidth={1.7} />
                                </button>
                            ) : null}
                        </div>
                    </aside>
                    <section className="relative flex min-w-0 flex-1 flex-col overflow-hidden">
                        <MobileAdminNavigation />
                        <AdminSearchEntriesContext.Provider value={searchEntries}>
                            <Suspense
                                fallback={
                                    <div className="p-8 text-sm" role="status">
                                        正在加载管理页面…
                                    </div>
                                }
                            >
                                <Outlet />
                            </Suspense>
                        </AdminSearchEntriesContext.Provider>
                    </section>
                </main>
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
    const current = findAdminNavigation(location.pathname);
    const searchEntries = useContext(AdminSearchEntriesContext);

    return (
        <div className={cn("admin-page-root", scroll && "admin-page-root-scrollable", className)}>
            <div className={cn("admin-page-frame", scroll && "admin-page-frame-scrollable")}>
                <header className="admin-page-header flex shrink-0 flex-col lg:flex-row lg:items-center lg:justify-between">
                    <div className="flex min-w-0 items-center gap-2">
                        {back ? (
                            <AdminTooltip title={back.label}>
                                <button type="button" className="admin-icon-button shrink-0" aria-label={back.label} onClick={back.onClick}>
                                    <ArrowLeft className="size-4" />
                                </button>
                            </AdminTooltip>
                        ) : null}
                        <div className="admin-page-title-block min-w-0">
                            <nav className="admin-page-location" aria-label="当前位置">
                                <span className="admin-page-location-section">{current?.group.label ?? "管理后台"}</span>
                                <span className="admin-page-location-separator" aria-hidden="true">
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
                                <h1 className="admin-page-title truncate">{title}</h1>
                            </nav>
                            {description ? <p className="admin-page-description">{description}</p> : null}
                        </div>
                    </div>
                    <div className="admin-page-actions flex shrink-0 flex-wrap items-center">
                        {actions}
                        <AdminDensityButton />
                        <AdminThemeButton />
                        {searchEntries.length ? <AdminGlobalSearch entries={searchEntries} /> : null}
                    </div>
                </header>
                {children}
            </div>
        </div>
    );
}

function AdminDensityButton() {
    const { density, toggleDensity } = useAdminDensity();
    return (
        <AdminTooltip title={density === "compact" ? "切换为舒适行距" : "切换为紧凑行距"}>
            <button type="button" className="admin-density-toggle" onClick={toggleDensity} aria-label="紧凑表格行距" aria-pressed={density === "compact"}>
                <Rows3 className="size-4" aria-hidden="true" />
                <span className="admin-density-label">{density === "compact" ? "紧凑" : "舒适"}</span>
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
    // 与桌面侧栏同一规则按前缀匹配；当前页可能因功能关闭而不在菜单里但仍可直达。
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
    const currentGroupKey = findAdminNavigation(location.pathname)?.group.key;
    const [expandedGroups, setExpandedGroups] = useState(() => readExpandedGroups(currentGroupKey));

    // 进入某个分组的页面时自动展开该组，避免当前页藏在折叠分组里。
    useEffect(() => {
        if (!currentGroupKey) return;
        setExpandedGroups((current) => (current.has(currentGroupKey) ? current : new Set([...current, currentGroupKey])));
    }, [currentGroupKey]);

    useEffect(() => {
        window.localStorage.setItem(expandedGroupsStorageKey, JSON.stringify([...expandedGroups]));
    }, [expandedGroups]);

    const toggleGroup = (key: string) =>
        setExpandedGroups((current) => {
            const next = new Set(current);
            if (next.has(key)) next.delete(key);
            else next.add(key);
            return next;
        });

    const renderItem = (item: AdminNavigationItem) => {
        const active = isAdminNavigationPath(location.pathname, item.path);
        return (
            <AdminTooltip key={item.path} delay={100} title={collapsed ? item.label : undefined} placement="right">
                <NavLink to={item.path} end={item.path === "/admin"} aria-label={collapsed ? item.label : undefined} aria-current={active ? "page" : undefined} className={cn("admin-nav-link", collapsed && "is-collapsed", active && "is-active")}>
                    {item.icon}
                    {collapsed ? <span className="admin-nav-short-label">{item.shortLabel}</span> : <span className="truncate">{item.label}</span>}
                </NavLink>
            </AdminTooltip>
        );
    };

    return (
        <nav className={cn("admin-sidebar-nav thin-scrollbar flex-1 overflow-y-auto", !collapsed && "is-tree")} aria-label="管理后台菜单">
            {groups.map((group) => {
                if (collapsed) {
                    return (
                        <div key={group.key} className="admin-nav-group">
                            <div className="admin-nav-collapsed-separator" />
                            <div className="admin-nav-group-items is-collapsed">{group.items.map(renderItem)}</div>
                        </div>
                    );
                }
                const expanded = expandedGroups.has(group.key);
                const panelId = `admin-nav-group-${group.key}`;
                return (
                    <div key={group.key} className={cn("admin-nav-group", group.key === currentGroupKey && "is-current")}>
                        <button type="button" className="admin-nav-group-toggle" aria-expanded={expanded} aria-controls={panelId} onClick={() => toggleGroup(group.key)}>
                            <span>{group.label}</span>
                            <ChevronDown className={cn("admin-nav-group-chevron size-3.5", !expanded && "is-collapsed")} aria-hidden="true" />
                        </button>
                        {expanded ? (
                            <div id={panelId} className="admin-nav-group-items">
                                {group.items.map(renderItem)}
                            </div>
                        ) : null}
                    </div>
                );
            })}
        </nav>
    );
}
