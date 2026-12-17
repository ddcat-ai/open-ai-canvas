import { Popover } from "antd";
import { ChevronRight, ChevronsUpDown, CircleUserRound, Clock3, ImagePlay, PanelLeftClose, PanelLeftOpen, Store, UsersRound, Video, Wallet, FileText } from "lucide-react";
import { LayoutGroup, motion, useReducedMotion } from "motion/react";
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ComponentType, type CSSProperties } from "react";
import { Link, useLocation, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";

import { AuthLoginLink } from "@/components/auth/auth-login-link";
import { BrandLogoFrame } from "@/components/brand/brand-logo";
import { UserAvatar } from "@/components/layout/user-avatar";
import { UserGroupAvatarRing } from "@/components/layout/user-group-badge";
import { Kbd } from "@/components/ui/base/kbd";
import { navigationTools, type NavigationToolSlug } from "@/constant/navigation-tools";
import { useWorkspaceLogout } from "@/hooks/use-workspace-logout";
import { aceternityMotion } from "@/lib/aceternity-motion";
import { cn } from "@/lib/utils";
import { deployModuleEnabled } from "@/lib/deploy-modules";
import { preloadWorkspaceRoute } from "@/lib/workspace-route-modules";
import type { WidgetAvailability } from "@/lib/widget-registry";
import { sidebarEntryVisible, type AgentRuntimeView } from "@/lib/agent-runtime";
import { loadAgentRuntimes } from "@/services/api/agent-runtime";
import { useUserStore, useWidgets, type FeatureAvailability } from "@/stores/use-user-store";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { WorkspaceAccountCard } from "./workspace-account-card";
import { WorkspaceSidebarCheckin } from "./workspace-sidebar-checkin";
import { WorkspaceSidebarStorageMeter } from "./workspace-sidebar-storage-meter";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { trackSiteTrafficAction } from "@/lib/workspace-traffic";
import { loadTeamSpaceSwitcher } from "@/lib/space-domain";
import { WorkspaceSidebarHistory } from "./workspace-sidebar-history";
import { teamIdFromPath } from "@/lib/workspace-routes";
import "./workspace-sidebar-history.css";

// 团队空间切换器属团队域：核心侧的入口在 @/lib/space-domain（那里才有档位常量，
// 动态 import 必须待在带档位常量的文件里，摇树才删得掉）。
const TeamSpaceSwitcherComponent = lazy(() => loadTeamSpaceSwitcher().then((module) => ({ default: module.TeamSpaceSwitcher })));

// 侧栏条目的显隐是三个闸串联：编译期档位 AND 运行期功能开关 AND 执行 Agent 配置（D-27）。
// 三个闸各取自既有标记（档位常量、feature_availability、Agent 配置表），不另设第二套开关来源；
// 档位这一闸统一读 @/lib/deploy-modules（由生成物 deploy-modules.generated.ts 派生）。

/**
 * 侧栏条目与执行 Agent 的对应关系。
 *
 * 短剧制作与电商 Agent 都由内置执行体 Dramagon 驱动：管理员把它停用或让它不可用时，
 * 这两个入口不再出现；其他条目不依赖执行 Agent，不受这一闸影响。
 */
const NAV_AGENT_KEYS = {
    projects: "dramagon",
    ecommerce: "dramagon",
} as const;

export type WorkspaceNavItem = {
    id: string;
    title: string;
    collapsedTitle?: string;
    icon?: ComponentType<{ className?: string; strokeWidth?: number }>;
    to?: string;
    shortcut?: string;
    badge?: string | number;
    action?: "search" | "logout";
    children?: WorkspaceNavItem[];
};

type WorkspaceNavGroup = {
    heading?: string;
    items: WorkspaceNavItem[];
};

// 收起侧栏时只显示短名称。
const COLLAPSED_TITLE_KEYS: Record<string, string> = {
    home: "nav.collapsed.home",
    projects: "nav.collapsed.projects",
    canvas: "nav.collapsed.canvas",
    assets: "nav.collapsed.assets",
    skills: "nav.collapsed.skills",
    plugins: "nav.collapsed.plugins",
    tasks: "nav.collapsed.tasks",
};

function toolItem(slug: NavigationToolSlug, to: string, t: TFunction): WorkspaceNavItem {
    const tool = navigationTools.find((item) => item.slug === slug);
    return { id: slug, title: tool ? t(tool.labelKey) : slug, icon: tool?.icon, to };
}

function buildNav(features: FeatureAvailability, widgets: WidgetAvailability, t: TFunction, canUseSkills: boolean, agentRuntimes: AgentRuntimeView[] | null): { groups: WorkspaceNavGroup[]; footer: WorkspaceNavItem[] } {
    const groups: WorkspaceNavGroup[] = [
        {
            items: [
                { ...toolItem("create", "/", t), id: "home", title: t("nav.sidebar.home") },
                { ...toolItem("assets", "/assets", t), title: t("nav.sidebar.assets") },
                { ...toolItem("canvas", "/canvas", t), title: t("nav.sidebar.canvas") },
                ...(sidebarEntryVisible({ moduleEnabled: deployModuleEnabled("teams"), featureEnabled: features.teamsEnabled }) ? [{ id: "teams", title: "公司与团队", collapsedTitle: "团队", icon: UsersRound, to: "/teams" }] : []),
                ...(sidebarEntryVisible({ moduleEnabled: deployModuleEnabled("drama"), featureEnabled: features.shortDramaEnabled, agentKey: NAV_AGENT_KEYS.projects, runtimes: agentRuntimes })
                    ? [{ ...toolItem("projects", "/projects", t), title: t("nav.sidebar.projects") }]
                    : []),
                ...(sidebarEntryVisible({ moduleEnabled: deployModuleEnabled("ecommerce"), featureEnabled: features.ecommerceEnabled, agentKey: NAV_AGENT_KEYS.ecommerce, runtimes: agentRuntimes })
                    ? [{ id: "ecommerce", title: t("nav.sidebar.ecommerce"), icon: Store, to: "/ecommerce" }]
                    : []),
            ],
        },
        {
            heading: t("nav.sidebar.headingTools"),
            items: [
                ...(sidebarEntryVisible({ moduleEnabled: deployModuleEnabled("workbench"), featureEnabled: features.imageWorkbenchEnabled }) ? [{ id: "toolbox-image", title: t("nav.sidebar.toolboxImage"), icon: ImagePlay, to: "/toolbox/image" }] : []),
                ...(sidebarEntryVisible({ moduleEnabled: deployModuleEnabled("workbench"), featureEnabled: features.videoWorkbenchEnabled }) ? [{ id: "toolbox-video", title: t("nav.sidebar.toolboxVideo"), icon: Video, to: "/toolbox/video" }] : []),
                ...(canUseSkills ? [{ ...toolItem("skills", "/skills", t), title: t("nav.sidebar.skills") }] : []),
                ...(features.pluginCenterEnabled ? [{ ...toolItem("plugins", "/plugins", t), title: t("nav.sidebar.plugins") }] : []),
                ...(widgets["tasks-entry"] ? [{ id: "tasks", title: t("nav.sidebar.history"), icon: Clock3, to: "/tasks" }] : []),
            ],
        },
    ];

    // 管理、设置和退出登录不再占据参考站式侧栏底部，而是通过用户卡片菜单进入。
    // 路由和写操作仍保留，避免把用户端导航变成无法访问的装饰。
    return { groups, footer: [] };
}

function WorkspaceSidebarProfile({ collapsed, user }: { collapsed: boolean; user: NonNullable<ReturnType<typeof useUserStore.getState>["user"]> | null }) {
    const [menuOpen, setMenuOpen] = useState(false);
    const { t } = useTranslation();
    const profileName = user?.displayName || user?.username || t("shell.guest");
    const profileMeta = user?.email || (user ? `@${user.username}` : "");
    const teamId = teamIdFromPath(useLocation().pathname);

    if (!user) {
        return (
            <AuthLoginLink className={cn("app-workspace-sidebar-profile", collapsed && "is-collapsed")} aria-label={t("shell.login")} title={t("shell.login")}>
                <span className="app-workspace-sidebar-profile-avatar">
                    <CircleUserRound aria-hidden />
                </span>
                {!collapsed ? <span>{t("shell.guest")}</span> : null}
            </AuthLoginLink>
        );
    }

    const content = (
        <WorkspaceAccountCard
            onNavigate={() => setMenuOpen(false)}
            onWallet={() => {
                setMenuOpen(false);
                openWorkspaceWallet();
            }}
        />
    );

    return (
        <div className={cn("app-workspace-sidebar-account", collapsed && "is-collapsed")}>
            {!teamId ? <WorkspaceSidebarCheckin collapsed={collapsed} /> : null}
            {!teamId ? <WorkspaceSidebarStorageMeter collapsed={collapsed} /> : null}
            <div className={cn("app-workspace-sidebar-profile-row", collapsed && "is-collapsed")}>
                <Popover open={menuOpen} onOpenChange={setMenuOpen} trigger="click" placement="topLeft" arrow={false} rootClassName="workspace-account-popover" content={content}>
                    <button type="button" className={cn("app-workspace-sidebar-profile", collapsed && "is-collapsed")} aria-label={t("shell.openAccountMenu")} title={profileName}>
                        <UserGroupAvatarRing>
                            <UserAvatar user={user} className="app-workspace-sidebar-profile-avatar" />
                        </UserGroupAvatarRing>
                        {!collapsed ? (
                            <span className="app-workspace-sidebar-profile-copy">
                                <strong>{profileName}</strong>
                                <span>{profileMeta}</span>
                            </span>
                        ) : null}
                        {!collapsed ? <ChevronsUpDown className="app-workspace-sidebar-profile-toggle" aria-hidden /> : null}
                    </button>
                </Popover>
            </div>
        </div>
    );
}

function WorkspaceSwitcher({ collapsed, onNavigate, onExpand, onCollapse }: { collapsed: boolean; onNavigate: () => void; onExpand: () => void; onCollapse: () => void }) {
    const appearance = useAppearanceStore((state) => state.appearance);
    const { t } = useTranslation();
    const user = useUserStore((state) => state.user);
    const teamsEnabled = useUserStore((state) => state.features.teamsEnabled);
    // 团队空间入口：编译期档位 AND 运行期开关（D-27）。档位没装团队域时不渲染切换器，
    // 否则点它会跳到未注册的 /teams。
    const teamsAvailable = deployModuleEnabled("teams") && teamsEnabled;
    // 未上传自定义 Logo 时用内置取景框字形（与欢迎页、登录框、加载页同一个 /logo.svg），放在墨色实底方块里；
    // 自定义 Logo 的配色不可预知，改用中性浅底方块承托。
    const mark = (
        <BrandLogoFrame
            className={cn("app-workspace-brand-mark grid shrink-0 place-items-center", !appearance.logoConfigured && "is-builtin")}
            logoClassName="size-5 object-contain"
            alt=""
            fallback={<span className="app-workspace-brand-glyph" aria-hidden />}
        />
    );
    const brandLink = (
        <Link to="/" onClick={onNavigate} className="app-workspace-sidebar-brand-button group" aria-label={t("shell.brandHome", { brand: appearance.brandName })}>
            {mark}
            {!collapsed ? <span className="app-workspace-sidebar-brand-wordmark truncate">{appearance.brandName}</span> : null}
        </Link>
    );
    return (
        <div className={cn("app-workspace-sidebar-brand-row relative shrink-0", collapsed && "is-collapsed")}>
            {user && teamsAvailable && !collapsed ? (
                // 切换器属团队域，按档位动态装载：品牌入口先顶上，切换器到位后再换过来。
                <Suspense fallback={brandLink}>
                    <TeamSpaceSwitcherComponent collapsed={false} onNavigate={onNavigate} />
                </Suspense>
            ) : (
                brandLink
            )}

            <button
                type="button"
                className="product-icon-button app-workspace-brand-toggle"
                aria-label={t(collapsed ? "shell.expandSidebarMenu" : "shell.collapseSidebar")}
                title={t(collapsed ? "shell.expandSidebarMenu" : "shell.collapseSidebar")}
                onClick={collapsed ? onExpand : onCollapse}
            >
                {collapsed ? <PanelLeftOpen className="size-4" strokeWidth={1.65} aria-hidden /> : <PanelLeftClose className="size-4" strokeWidth={1.65} aria-hidden />}
            </button>
        </div>
    );
}

function NavItem({
    item,
    activeId,
    onSelect,
    onOpenSearch,
    onLogout,
    level = 0,
    collapsed = false,
}: {
    item: WorkspaceNavItem;
    activeId: string;
    onSelect: (id: string) => void;
    onOpenSearch: () => void;
    onLogout: () => void;
    level?: number;
    collapsed?: boolean;
}) {
    const { t } = useTranslation();
    const isActive = activeId === item.id || (item.id === "settings" && activeId.startsWith("settings:"));
    const hasChildren = Boolean(item.children?.length);
    const [isOpen, setIsOpen] = useState(false);
    const reducedMotion = useReducedMotion();

    // 激活分支自动展开（如设置分区子项），保证当前位置可见。
    useEffect(() => {
        if (isActive && hasChildren) setIsOpen(true);
    }, [isActive, hasChildren]);

    const Icon = item.icon;
    const rowStyle = !collapsed && level ? ({ paddingLeft: `${level * 12 + 8}px` } as CSSProperties) : undefined;

    const collapsedTitle = item.collapsedTitle ?? (COLLAPSED_TITLE_KEYS[item.id] ? t(COLLAPSED_TITLE_KEYS[item.id]) : item.title.slice(0, 2));
    const rowContent = (
        <>
            <span className="app-workspace-nav-main flex min-w-0 items-center gap-2">
                {Icon ? (
                    <span className="app-workspace-nav-icon" aria-hidden>
                        <Icon className="size-4 shrink-0" strokeWidth={1.65} />
                    </span>
                ) : (
                    <span className="size-1.5 shrink-0 rounded-full bg-current opacity-40" aria-hidden />
                )}
                <span className="app-workspace-nav-title truncate">{collapsed ? collapsedTitle : item.title}</span>
            </span>
            <span className="app-workspace-nav-meta flex shrink-0 items-center gap-2">
                {item.shortcut ? <Kbd className="hidden group-hover:inline-flex">{item.shortcut}</Kbd> : null}
                {item.badge !== undefined ? <span className="flex min-w-5 items-center justify-center rounded-full bg-primary/10 px-2 py-0.5 text-[var(--fs-tiny)] font-medium tabular-nums text-primary">{item.badge}</span> : null}
                {hasChildren ? <ChevronRight className={cn("size-3.5 shrink-0 text-foreground/40 transition-transform duration-200", isOpen && "rotate-90")} strokeWidth={2} /> : null}
            </span>
        </>
    );

    const rowClassName = cn(
        "app-workspace-nav-link group relative isolate flex min-h-11 w-full items-center justify-between gap-2 rounded-[var(--r-md)] px-3 py-2 text-[var(--fs-body)] transition-[color,transform] duration-200 select-none",
        collapsed && "is-collapsed",
        isActive ? "is-active font-medium" : "text-foreground/62 hover:bg-surface-hover hover:text-foreground",
    );
    const activePill = isActive ? <motion.span layoutId="workspace-nav-active-pill" className="app-workspace-nav-active-pill" aria-hidden transition={reducedMotion ? { duration: 0 } : aceternityMotion.spring.dock} /> : null;

    const handleClick = () => {
        if (item.action === "search") {
            onOpenSearch();
            return;
        }
        if (item.action === "logout") {
            onLogout();
            return;
        }
        if (hasChildren) {
            setIsOpen((open) => !open);
            return;
        }
        if (item.to === "/" || item.to === "/create") trackSiteTrafficAction("open_create");
        if (item.to === "/ecommerce") trackSiteTrafficAction("open_ecommerce");
        onSelect(item.id);
    };

    // 局部 const：闭包内 TS 保留窄化，供 preload 回调使用。
    const linkTo = item.to;

    return (
        <div className="flex w-full flex-col">
            {linkTo ? (
                <Link
                    to={linkTo}
                    viewTransition
                    aria-current={isActive ? "page" : undefined}
                    className={rowClassName}
                    data-nav-id={item.id}
                    style={rowStyle}
                    aria-label={collapsed ? item.title : undefined}
                    title={collapsed ? item.title : undefined}
                    onClick={handleClick}
                    onFocus={() => preloadWorkspaceRoute(linkTo)}
                    onPointerDown={() => preloadWorkspaceRoute(linkTo)}
                    onPointerEnter={() => preloadWorkspaceRoute(linkTo)}
                >
                    {activePill}
                    {rowContent}
                </Link>
            ) : (
                <button
                    type="button"
                    className={rowClassName}
                    data-nav-id={item.id}
                    style={rowStyle}
                    aria-label={collapsed ? item.title : undefined}
                    title={collapsed ? item.title : undefined}
                    onClick={handleClick}
                    aria-expanded={hasChildren ? isOpen : undefined}
                >
                    {activePill}
                    {rowContent}
                </button>
            )}

            {hasChildren && !collapsed ? (
                <div className={cn("grid transition-[grid-template-rows,opacity] duration-200 ease-in-out", isOpen ? "grid-rows-[1fr] opacity-100" : "grid-rows-[0fr] opacity-0")}>
                    <div className="relative flex min-h-0 flex-col gap-0.5 overflow-hidden pt-0.5">
                        {item.children!.map((child) => (
                            <NavItem key={child.id} item={child} activeId={activeId} onSelect={onSelect} onOpenSearch={onOpenSearch} onLogout={onLogout} level={level + 1} collapsed={false} />
                        ))}
                    </div>
                </div>
            ) : null}
        </div>
    );
}

function NavGroup({ group, activeId, onNavigate, onOpenSearch, onLogout, collapsed }: { group: WorkspaceNavGroup; activeId: string; onNavigate: () => void; onOpenSearch: () => void; onLogout: () => void; collapsed: boolean }) {
    const hasActive = group.items.some((item) => item.id === activeId || (item.id === "settings" && activeId.startsWith("settings:")));
    const [isOpen, setIsOpen] = useState(true);

    // 激活项所在分组自动展开，保证当前位置可见。
    useEffect(() => {
        if (hasActive) setIsOpen(true);
    }, [hasActive]);

    const content = (
        <div className="flex flex-col gap-0.5">
            {group.items.map((item) => (
                <NavItem key={item.id} item={item} activeId={activeId} onSelect={onNavigate} onOpenSearch={onOpenSearch} onLogout={onLogout} collapsed={collapsed} />
            ))}
        </div>
    );

    // 无标题分组（核心导航入口）常驻展示，不做折叠。
    if (!group.heading || collapsed) {
        return (
            <div className="app-workspace-nav-group flex shrink-0 flex-col" data-nav-group-heading={group.heading || ""}>
                {content}
            </div>
        );
    }

    return (
        <div className="app-workspace-nav-group flex shrink-0 flex-col" data-nav-group-heading={group.heading}>
            <button type="button" onClick={() => setIsOpen((open) => !open)} aria-expanded={isOpen} className="app-workspace-nav-group-toggle select-none">
                <span className="app-workspace-nav-group-label">{group.heading}</span>
                <ChevronRight className={cn("size-3.5 shrink-0 text-foreground/35 transition-transform duration-200", isOpen && "rotate-90")} strokeWidth={2} />
            </button>
            {isOpen ? <div className="min-h-0 pt-1">{content}</div> : null}
        </div>
    );
}

// 菜单项 id 与实际路由不一定同名：/toolbox/image 和 /toolbox/video 共用 toolbox 前缀，
// 只取首段会让两者都匹配不到任何菜单项，侧栏因此没有高亮。
export function workspaceNavActiveId(pathname: string, section?: string | null) {
    const segments = pathname.split("/").filter(Boolean);
    if (segments[0] === "toolbox" && segments[1]) return `toolbox-${segments[1]}`;
    const slug = segments[0] || "home";
    if (slug === "create") return "home";
    return slug === "settings" && section ? `settings:${section}` : slug;
}

export function WorkspaceSidebarNav({ collapsed, onNavigate, onOpenSearch, onExpand, onCollapse }: { collapsed: boolean; onNavigate: () => void; onOpenSearch: () => void; onExpand: () => void; onCollapse: () => void }) {
    const { pathname } = useLocation();
    const [searchParams] = useSearchParams();
    const features = useUserStore((state) => state.features);
    const widgets = useWidgets();
    const user = useUserStore((state) => state.user);
    const { handleLogout } = useWorkspaceLogout();
    const { t, i18n } = useTranslation();
    const canUseSkills = useSkillLibraryAccess();
    // 执行 Agent 配置（第三闸）：读不到时按今天的行为显示（普通用户没有管理台权限）。
    const [agentRuntimes, setAgentRuntimes] = useState<AgentRuntimeView[] | null>(null);
    useEffect(() => {
        // 未登录时不拉：登录后账号变了再拉一次，别把「未登录」当成「读不到配置」。
        if (!user?.id) return;
        let active = true;
        void loadAgentRuntimes()
            .then((runtimes) => {
                if (active) setAgentRuntimes(runtimes);
            })
            .catch(() => {
                if (active) setAgentRuntimes(null);
            });
        return () => {
            active = false;
        };
    }, [user?.id]);
    const personalNav = useMemo(() => buildNav(features, widgets, t, canUseSkills, agentRuntimes), [features, widgets, t, i18n.language, canUseSkills, agentRuntimes]);
    // 团队空间：编译期档位 AND 运行期开关（D-27）。档位没装团队域时不进团队空间视图。
    const teamsAvailable = deployModuleEnabled("teams") && features.teamsEnabled;
    const teamId = teamsAvailable ? teamIdFromPath(pathname) : undefined;
    const base = teamId ? `/teams/${encodeURIComponent(teamId)}` : "";
    const { groups, footer } = teamId
        ? {
              groups: [
                  {
                      items: [
                          ...personalNav.groups[0].items
                              .filter((item) => item.id === "canvas" || item.id === "assets" || (widgets["credits-balance"] && item.id === "home"))
                              .map((item) => ({ ...item, to: `${base}${item.id === "home" ? "/create" : item.to}` })),
                          { id: "team-members", title: "成员与邀请", icon: UsersRound, to: `${base}/members` },
                          ...(widgets["credits-balance"] ? [{ id: "team-wallet", title: "团队积分", icon: Wallet, to: `${base}/wallet` }] : []),
                      ],
                  },
              ],
              footer: [],
          }
        : personalNav;
    const section = pathname.slice(base.length).split("/")[1];
    const activeId = teamId && (section === "members" || section === "wallet") ? `team-${section}` : pathname === "/teams" ? "teams" : workspaceNavActiveId(pathname.slice(base.length) || "/canvas", searchParams.get("section"));

    const scrollRef = useRef<HTMLDivElement>(null);
    const sectionsRef = useRef<HTMLDivElement>(null);
    const [scrollState, setScrollState] = useState({ hasTopFade: false, hasBottomFade: false });
    const handleScroll = () => {
        const element = scrollRef.current;
        if (!element) return;
        const { scrollTop, scrollHeight, clientHeight } = element;
        const next = {
            hasTopFade: scrollTop > 0,
            hasBottomFade: scrollTop + clientHeight < scrollHeight - 1,
        };
        setScrollState((previous) => (previous.hasTopFade === next.hasTopFade && previous.hasBottomFade === next.hasBottomFade ? previous : next));
    };
    useEffect(() => {
        handleScroll();
        if (typeof ResizeObserver === "undefined") return;
        const observer = new ResizeObserver(handleScroll);
        if (scrollRef.current) observer.observe(scrollRef.current);
        if (sectionsRef.current) observer.observe(sectionsRef.current);
        return () => observer.disconnect();
    }, []);

    return (
        <div className={cn("app-workspace-sidebar-nav flex h-full shrink-0 flex-col", collapsed && "is-collapsed")}>
            <WorkspaceSwitcher collapsed={collapsed} onNavigate={onNavigate} onExpand={onExpand} onCollapse={onCollapse} />

            <LayoutGroup id="workspace-sidebar-nav">
                <div
                    ref={scrollRef}
                    onScroll={handleScroll}
                    className={cn(
                        "app-workspace-sidebar-scroll-area flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-2.5 pb-3 pt-2",
                        collapsed && "is-collapsed",
                        scrollState.hasTopFade && "has-top-fade",
                        scrollState.hasBottomFade && "has-bottom-fade",
                    )}
                >
                    <div ref={sectionsRef} className="app-workspace-sidebar-sections">
                        <nav className="app-workspace-sidebar-navigation" aria-label={t("nav.sections.create")}>
                            {groups.map((group, index) => (
                                <NavGroup key={index} group={group} activeId={activeId} onNavigate={onNavigate} onOpenSearch={onOpenSearch} onLogout={() => void handleLogout()} collapsed={collapsed} />
                            ))}
                        </nav>
                        {!collapsed && user && !teamId ? <WorkspaceSidebarHistory key={user.id} userId={user.id} onNavigate={onNavigate} /> : null}
                    </div>
                </div>
            </LayoutGroup>

            <div className="app-workspace-sidebar-footer shrink-0 px-3 py-3">
                <WorkspaceSidebarProfile collapsed={collapsed} user={user} />
                {footer.length ? (
                    <div className="mt-2 flex flex-col gap-0.5">
                        {footer.map((item) => (
                            <NavItem key={item.id} item={item} activeId={activeId} onSelect={onNavigate} onOpenSearch={onOpenSearch} onLogout={() => void handleLogout()} collapsed={collapsed} />
                        ))}
                    </div>
                ) : null}
            </div>
        </div>
    );
}
