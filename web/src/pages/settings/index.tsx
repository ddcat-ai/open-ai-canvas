import { App, Button } from "antd";
import { ArrowLeft, Boxes, Bug, Cloud, Inbox, MessageSquareText, RadioTower, ShieldCheck, SlidersHorizontal, UserRound, Workflow, BookMarked } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";

import { UserOSSSettingsForm } from "@/components/layout/user-oss-settings-form";
import { secretKeyProtocolIds, useUserProtocolCatalog } from "@/hooks/use-user-protocol-catalog";
import { refreshSystemChannels } from "@/lib/user-session";
import { useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { ChannelSettingsPane, channelValidationError, focusInvalidChannelField, isChannelReady } from "./channel-settings-pane";
import { ModelDefaultGrid } from "./model-default-grid";
import { PromptPreferencesPane } from "./prompt-preferences-pane";
import DiagnosticsPanel from "./diagnostics-panel";
import AgentMemoryPane from "./agent-memory-pane";
const RunningHubSettingsPane = lazy(() => import("./runninghub-settings-pane").then((module) => ({ default: module.RunningHubSettingsPane })));
import { RUNNINGHUB_PLUGIN_ID } from "@/lib/plugins/builtin/workflows";
import { usePluginStore } from "@/stores/use-plugin-store";
import { ProfilePane } from "./profile-pane";
import { FeedbackInboxPane } from "./feedback-inbox-pane";
import { PreferencesPane } from "./preferences-pane";
import { loadArkAssetsPane, loadArkPortraits, type ArkPortraits } from "@/lib/workspace-ark";
import { getUserOSSSetting, type UserOSSSetting } from "@/services/api/resources";
import "./settings-page.css";

// 部署档位模块开关，由 vite.config.ts 的 define 注入（生成器见 backend/cmd/deploy-profile）。
// 必须是构建期常量：方舟域关闭时设置页不出现该分栏，也不发起方舟概览请求。
declare const __M_ARK__: boolean;

/** 方舟素材库分栏属方舟域：核心侧只在档位开启时装配，域关闭时这个位置整个不存在。 */
const ArkAssetsPane = __M_ARK__ ? lazy(() => loadArkAssetsPane().then((module) => ({ default: module.ArkAssetsPane }))) : null;
// 方舟概览的查询键取自域内模块：域模块没装载前用不到真实键，此时查询也是关着的。
const ARK_OVERVIEW_PENDING_KEY = ["ark-portraits", "pending", "settings"] as const;

type ConfigSectionKey = "profile" | "channels" | "models" | "runninghub" | "preferences" | "prompts" | "agent-memory" | "storage" | "ark-assets" | "diagnostics" | "feedbacks";
type ConfigSectionGroup = "general" | "creation" | "integrations" | "support";

const configSectionGroups: ConfigSectionGroup[] = ["general", "creation", "integrations", "support"];

/**
 * 分类按用途分组：账户与通用 → 创作 → 渠道与存储 → 帮助与反馈。
 * 分组名在 settings.groups.<group>，分类名称与说明在 settings.sections.<key>。
 */
const configSections: Array<{ key: ConfigSectionKey; group: ConfigSectionGroup; icon: ReactNode }> = [
    { key: "profile", group: "general", icon: <UserRound className="size-4" /> },
    { key: "preferences", group: "general", icon: <SlidersHorizontal className="size-4" /> },
    { key: "models", group: "creation", icon: <Boxes className="size-4" /> },
    { key: "prompts", group: "creation", icon: <MessageSquareText className="size-4" /> },
    { key: "agent-memory", group: "creation", icon: <BookMarked className="size-4" /> },
    { key: "channels", group: "integrations", icon: <RadioTower className="size-4" /> },
    { key: "runninghub", group: "integrations", icon: <Workflow className="size-4" /> },
    { key: "storage", group: "integrations", icon: <Cloud className="size-4" /> },
    { key: "ark-assets", group: "integrations", icon: <ShieldCheck className="size-4" /> },
    { key: "feedbacks", group: "support", icon: <Inbox className="size-4" /> },
    { key: "diagnostics", group: "support", icon: <Bug className="size-4" /> },
];

export default function SettingsPage() {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [searchParams, setSearchParams] = useSearchParams();
    const requestedSection = searchParams.get("section");
    const customChannelsEnabled = useUserStore((state) => state.features.customChannelsEnabled);
    const runtimeStatuses = usePluginStore((state) => state.runtimeStatuses);
    const runningHubPluginEnabled = runtimeStatuses[RUNNINGHUB_PLUGIN_ID] === "enabled";
    const navigationRef = useRef<HTMLElement>(null);
    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const shouldPromptContinue = searchParams.get("continue") === "1";
    const userId = useUserStore((state) => state.user?.id);
    const userChannels = config.channels.filter((channel) => channel.scope !== "system");
    const protocolCatalog = useUserProtocolCatalog(customChannelsEnabled);
    const secretKeyProtocols = useMemo(() => secretKeyProtocolIds(protocolCatalog), [protocolCatalog]);
    const userOSSQueryKey = ["user-oss-setting", userId] as const;
    const userOSSQuery = useQuery({
        queryKey: userOSSQueryKey,
        queryFn: async ({ signal }) => (await getUserOSSSetting(signal)).setting,
        enabled: Boolean(userId),
        staleTime: 0,
        gcTime: 0,
        refetchOnWindowFocus: true,
        refetchInterval: 30_000,
    });
    const storageSetting = userOSSQuery.data?.allowUserS3 === true ? userOSSQuery.data : undefined;
    const storageVisible = Boolean(storageSetting);
    // 方舟素材库只在管理员开放后显示；读取中或读取失败时，仅在链接直达该分类时保留入口，由分类内展示加载与重试。
    // 域客户端按部署档位装载：档位关闭时整段不请求，分类入口也不出现。
    const [arkPortraits, setArkPortraits] = useState<ArkPortraits | null>(null);
    useEffect(() => {
        if (!__M_ARK__) return;
        let active = true;
        void loadArkPortraits()
            .then((module) => {
                if (active) setArkPortraits(module);
            })
            .catch(() => undefined);
        return () => {
            active = false;
        };
    }, []);
    const arkOverviewQuery = useQuery({
        queryKey: arkPortraits?.arkPortraitOverviewQueryKey ?? ARK_OVERVIEW_PENDING_KEY,
        queryFn: ({ signal }) => {
            if (!arkPortraits) throw new Error("当前部署未启用方舟，认证概览不可用");
            return arkPortraits.getArkPortraitOverview(signal);
        },
        enabled: Boolean(arkPortraits) && Boolean(userId),
        staleTime: 60_000,
    });
    const arkAssetsVisible = __M_ARK__ && (arkOverviewQuery.data ? arkOverviewQuery.data.enabled : requestedSection === "ark-assets");
    const visibleConfigSections = useMemo(
        () =>
            (customChannelsEnabled ? configSections : configSections.filter((section) => section.key !== "channels"))
                .filter((section) => section.key !== "runninghub" || runningHubPluginEnabled)
                .filter((section) => section.key !== "ark-assets" || arkAssetsVisible)
                .filter((section) => section.key !== "storage" || storageVisible),
        [arkAssetsVisible, customChannelsEnabled, runningHubPluginEnabled, storageVisible],
    );

    const fallbackSection = requestedSection === "channels" && !customChannelsEnabled ? "models" : "profile";
    const activeTab = visibleConfigSections.find((section) => section.key === requestedSection)?.key ?? fallbackSection;

    useEffect(() => {
        if (requestedSection !== "storage" || !userOSSQuery.isSuccess || storageVisible) return;
        const next = new URLSearchParams(searchParams);
        next.set("section", "profile");
        setSearchParams(next, { replace: true });
    }, [requestedSection, searchParams, setSearchParams, storageVisible, userOSSQuery.isSuccess]);

    useEffect(() => {
        const navigation = navigationRef.current;
        if (!navigation) return;
        const revealCurrent = () => {
            if (!window.matchMedia("(max-width: 767px)").matches) return;
            const current = navigation.querySelector<HTMLElement>("[aria-current=page]");
            if (!current) return;
            const bounds = navigation.getBoundingClientRect();
            const item = current.getBoundingClientRect();
            if (item.left < bounds.left) navigation.scrollLeft += item.left - bounds.left;
            else if (item.right > bounds.right) navigation.scrollLeft += item.right - bounds.right;
        };
        revealCurrent();
        const observer = new ResizeObserver(revealCurrent);
        observer.observe(navigation);
        return () => observer.disconnect();
    }, [activeTab, visibleConfigSections]);

    useEffect(() => {
        if (!userId) return;
        let cancelled = false;
        void refreshSystemChannels().catch((error) => {
            if (!cancelled) message.warning(error instanceof Error ? t("account.settings.systemRefreshFailedWith", { error: error.message }) : t("account.settings.systemRefreshFailed"));
        });
        return () => {
            cancelled = true;
        };
    }, [message, t, userId]);

    const selectSection = (section: ConfigSectionKey) => {
        if (section === "runninghub" && !runningHubPluginEnabled) return;
        const next = new URLSearchParams(searchParams);
        next.set("section", section);
        setSearchParams(next, { replace: true });
    };

    const applySavedStorage = (setting: UserOSSSetting) => {
        const query = { queryKey: userOSSQueryKey, exact: true };
        // 个人配置保存期间，管理员可能已关闭权限。
        queryClient.setQueriesData<UserOSSSetting>(query, (current) => (current?.allowUserS3 === true ? setting : current));
        void queryClient.invalidateQueries(query);
    };

    const finishConfig = () => {
        const invalidChannel = customChannelsEnabled ? userChannels.find((channel) => channelValidationError(channel, secretKeyProtocols)) : undefined;
        if (invalidChannel) {
            selectSection("channels");
            message.warning(t("account.settings.channelError", { name: invalidChannel.name || t("account.settings.channels.unnamed"), error: channelValidationError(invalidChannel, secretKeyProtocols) }));
            focusInvalidChannelField(invalidChannel, secretKeyProtocols);
            return;
        }
        const workflowReady = Boolean(runningHubPluginEnabled && config.runningHub.enabled && config.runningHub.workflowId.trim() && config.runningHub.baseUrl.trim() && config.runningHub.apiKey.trim());
        if (!effectiveConfig.channels.some((channel) => isChannelReady(channel, secretKeyProtocols)) && !workflowReady) {
            selectSection(customChannelsEnabled ? "channels" : "models");
            message.error(customChannelsEnabled ? (shouldPromptContinue ? t("account.settings.needChannel") : t("account.settings.noChannel")) : t("account.settings.noSystemModel"));
            return;
        }
        message.success(t("account.settings.saved"));
        navigate(-1);
    };

    const panes: Record<ConfigSectionKey, ReactNode> = {
        profile: (
            <SettingsPane>
                <ProfilePane key={userId} />
            </SettingsPane>
        ),
        channels: (
            <SettingsPane>
                <ChannelSettingsPane onOpenModels={() => selectSection("models")} onOpenRunningHub={runningHubPluginEnabled ? () => selectSection("runninghub") : undefined} />
            </SettingsPane>
        ),
        models: (
            <SettingsPane>
                <div className="settings-pane-header">
                    <div className="min-w-0">
                        <h2>{t("settings.sections.models.label")}</h2>
                        <p>{t("account.settings.modelsDescription")}</p>
                    </div>
                </div>
                <div className="settings-section">
                    <ModelDefaultGrid config={effectiveConfig} onChange={(key, model) => updateConfig(key, model)} />
                </div>
            </SettingsPane>
        ),
        runninghub: runningHubPluginEnabled ? (
            <SettingsPane>
                <Suspense fallback={<span role="status">正在加载工作流配置…</span>}>
                    <RunningHubSettingsPane />
                </Suspense>
            </SettingsPane>
        ) : null,
        preferences: (
            <SettingsPane>
                <PreferencesPane />
            </SettingsPane>
        ),
        prompts: (
            <SettingsPane fill>
                <PromptPreferencesPane />
            </SettingsPane>
        ),
        "agent-memory": (
            <SettingsPane>
                <div className="settings-pane-header">
                    <div className="min-w-0">
                        <h2>{t("settings.sections.agent-memory.label")}</h2>
                        <p>{t("account.settings.agentMemoryDescription")}</p>
                    </div>
                </div>
                <div className="settings-section">
                    <AgentMemoryPane />
                </div>
            </SettingsPane>
        ),
        diagnostics: (
            <SettingsPane>
                <DiagnosticsPanel taskId={searchParams.get("taskId") || undefined} projectId={searchParams.get("projectId") || undefined} />
            </SettingsPane>
        ),
        storage: storageSetting ? (
            <SettingsPane>
                <div className="settings-section">
                    <UserOSSSettingsForm key={userId} setting={storageSetting} onSaved={applySavedStorage} />
                </div>
            </SettingsPane>
        ) : null,
        "ark-assets": ArkAssetsPane ? (
            <SettingsPane>
                <Suspense fallback={<span role="status">正在加载方舟素材库…</span>}>
                    <ArkAssetsPane />
                </Suspense>
            </SettingsPane>
        ) : null,
        feedbacks: (
            <SettingsPane>
                <FeedbackInboxPane />
            </SettingsPane>
        ),
    };

    return (
        <main className="settings-page app-workspace-page app-user-workspace flex h-full min-h-0 flex-col text-foreground">
            {shouldPromptContinue ? (
                <div className="settings-topbar shrink-0">
                    <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
                        <Button icon={<ArrowLeft className="size-4" />} onClick={() => navigate(-1)}>
                            {t("settings.back")}
                        </Button>
                        <Button type="primary" onClick={finishConfig}>
                            {t("settings.saveAndBack")}
                        </Button>
                    </div>
                </div>
            ) : null}
            <div className="settings-library-frame flex min-h-0 flex-1 flex-col md:flex-row">
                <aside className="settings-nav-panel w-full shrink-0 md:w-[200px]">
                    <nav ref={navigationRef} className="thin-scrollbar flex gap-1 overflow-x-auto p-2 md:block md:p-2" aria-label={t("settings.nav")}>
                        {configSectionGroups.map((group) => {
                            const items = visibleConfigSections.filter((section) => section.group === group);
                            if (!items.length) return null;
                            return (
                                <div key={group} className="settings-nav-group contents md:block md:space-y-1" role="group" aria-labelledby={`settings-nav-group-${group}`}>
                                    <p id={`settings-nav-group-${group}`} className="settings-nav-group-label hidden md:block">
                                        {t(`settings.groups.${group}`)}
                                    </p>
                                    {items.map((item) => {
                                        const selected = item.key === activeTab;
                                        return (
                                            <button
                                                key={item.key}
                                                type="button"
                                                className={`settings-nav-item flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-left text-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:h-auto md:w-full md:items-start md:gap-3 md:py-2 ${selected ? "is-active" : "text-foreground/58 hover:bg-muted/55 hover:text-foreground"}`}
                                                onClick={() => selectSection(item.key)}
                                                aria-current={selected ? "page" : undefined}
                                            >
                                                <span className={`shrink-0 md:mt-0.5 ${selected ? "text-[var(--workspace-accent)]" : ""}`}>{item.icon}</span>
                                                <span className="min-w-0">
                                                    <span className="block whitespace-nowrap text-sm font-medium">{t(`settings.sections.${item.key}.label`)}</span>
                                                    <span className="mt-1 hidden text-[var(--fs-label)] leading-4 text-current opacity-65 md:block">{t(`settings.sections.${item.key}.description`)}</span>
                                                </span>
                                            </button>
                                        );
                                    })}
                                </div>
                            );
                        })}
                    </nav>
                </aside>
                <section className="settings-content flex min-h-0 min-w-0 flex-1 flex-col">
                    <div className="app-workspace-scroll min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-4 md:px-6 md:py-5">
                        <div className={`settings-pane-root ${activeTab === "prompts" ? "h-full w-full" : "mx-auto w-full max-w-none"}`}>{panes[activeTab]}</div>
                    </div>
                </section>
            </div>
        </main>
    );
}

function SettingsPane({ children, fill = false }: { children: ReactNode; fill?: boolean }) {
    return <div className={fill ? "settings-pane h-full" : "settings-pane"}>{children}</div>;
}
