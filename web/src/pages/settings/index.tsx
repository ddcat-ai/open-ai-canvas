import { App, Button } from "antd";
import { ArrowLeft, Boxes, Bug, Cloud, Inbox, MessageSquareText, RadioTower, ShieldCheck, SlidersHorizontal, UserRound, Workflow, BookMarked, ReceiptText, Coins } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useMemo, useRef, type ReactNode } from "react";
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
import { ArkAssetsPane } from "./ark-assets-pane";
import { PreferencesPane } from "./preferences-pane";
import { arkPortraitOverviewQueryKey, getArkPortraitOverview } from "@/services/api/ark-portraits";
import { workspaceTeamId } from "@/lib/workspace-routes";
import { AccountBillingPane, AccountCreditsPane } from "./account-finance";
import { getUserOSSSetting, type UserOSSSetting } from "@/services/api/resources";
import "./settings-page.css";

type ConfigSectionKey = "billing" | "credits" | "profile" | "channels" | "models" | "runninghub" | "preferences" | "prompts" | "agent-memory" | "storage" | "ark-assets" | "diagnostics" | "feedbacks";
type ConfigSectionGroup = "general" | "creation" | "integrations" | "support";

const configSections: Array<{ key: ConfigSectionKey; group: ConfigSectionGroup; icon: ReactNode }> = [
    { key: "profile", group: "general", icon: <UserRound className="size-4" /> },
    { key: "billing", group: "general", icon: <ReceiptText className="size-4" /> },
    { key: "credits", group: "general", icon: <Coins className="size-4" /> },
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
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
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
    const arkOverviewQuery = useQuery({ queryKey: arkPortraitOverviewQueryKey, queryFn: ({ signal }) => getArkPortraitOverview(signal), enabled: Boolean(userId), staleTime: 60_000 });
    const arkAssetsVisible = arkOverviewQuery.data ? arkOverviewQuery.data.enabled : requestedSection === "ark-assets";
    const sections = useMemo(
        () =>
            configSections.filter(({ key }) => {
                if (key === "storage") return storageVisible;
                if (key === "channels") return customChannelsEnabled;
                if (key === "runninghub") return runningHubPluginEnabled;
                if (key === "ark-assets") return arkAssetsVisible;
                if (key === "credits") return creditsEnabled && !workspaceTeamId;
                if (key === "billing") return !workspaceTeamId;
                return true;
            }),
        [storageVisible, customChannelsEnabled, runningHubPluginEnabled, arkAssetsVisible, creditsEnabled],
    );
    const activeSection = sections.find(({ key }) => key === requestedSection) ?? sections.find(({ key }) => key === (requestedSection === "channels" ? "models" : "profile"))!;
    const activeTab = activeSection.key;
    const label = (key: ConfigSectionKey) => t(key === "credits" || key === "billing" ? `account.settings.accountCenter.${key}` : `settings.sections.${key}.label`);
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
            if (!window.matchMedia("(max-width: 860px)").matches) return;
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
    }, [activeTab, sections]);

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
        setSearchParams(next, { replace: shouldPromptContinue });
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
        billing: userId ? <AccountBillingPane key={userId} userId={userId} /> : null,
        credits: userId ? <AccountCreditsPane key={userId} userId={userId} /> : null,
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
        "ark-assets": (
            <SettingsPane>
                <ArkAssetsPane />
            </SettingsPane>
        ),
        feedbacks: (
            <SettingsPane>
                <FeedbackInboxPane />
            </SettingsPane>
        ),
    };

    return (
        <main className="settings-page account-center-page app-user-workspace app-workspace-scroll">
            <div className="account-center-shell">
                <header className="account-center-header">
                    <h1>{t("account.settings.accountCenter.title")}</h1>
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
                </header>
                <div className="account-center-layout">
                    <nav ref={navigationRef} className="account-sidebar-nav" aria-label={t("settings.nav")}>
                        {sections
                            .filter(({ group }) => group === "general" || group === "creation")
                            .map(({ key, icon }) => (
                                <button key={key} type="button" onClick={() => selectSection(key)} className="account-nav-item" aria-current={activeTab === key ? "page" : undefined}>
                                    {icon}
                                    <span>{label(key)}</span>
                                </button>
                            ))}
                    </nav>
                    <section className="account-section-content" aria-labelledby="account-section-title">
                        <h2 id="account-section-title" className="account-page-section-title">
                            {activeSection.icon}
                            {label(activeTab)}
                        </h2>
                        <div className="account-section-surface">{panes[activeTab]}</div>
                    </section>
                </div>
            </div>
        </main>
    );
}

function SettingsPane({ children, fill = false }: { children: ReactNode; fill?: boolean }) {
    return <div className={fill ? "settings-pane h-full" : "settings-pane"}>{children}</div>;
}
