import { useSkillLibraryAccess } from "@/lib/skill-access";
import { lazy, Suspense, useEffect, useState, type ReactNode } from "react";
import { Button, Checkbox, Input } from "antd";
import { ArrowLeft, BookMarked, Check, ChevronRight, Cpu, Gauge, LockKeyhole, Search, ShieldCheck, Sparkles, UserRound, Wrench, Blocks, CirclePlay, X } from "lucide-react";

import { AGENT_AVATAR_PRESETS } from "@/lib/canvas/agent-appearance";
import { ModelPicker } from "@/components/model-picker";
import { ThinkingLevelSlider } from "@/components/thinking-level-slider";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { LEGACY_TEXT_THINKING_CONFIG, resolveThinkingLevel, thinkingLevelsFor } from "@/lib/text-thinking";
import { Switch } from "@/components/ui/base/switch";
import type { CanvasTheme } from "@/lib/canvas-theme";
import AgentMemoryPane from "@/components/settings/agent-memory-pane";
import { useAppearancePreferencesStore, usePersonalAppearancePreferences } from "@/stores/use-appearance-preferences-store";
import { useUserStore } from "@/stores/use-user-store";
import type { AgentPermissionMode, AgentProfileLayer, AgentProfileScope, AgentProfileView, AgentReasoningMode } from "@/services/api/agent";
import type { Skill, SkillAgentMode } from "@/services/api/skills";
import type { AiConfig } from "@/stores/use-config-store";

const MCPManager = lazy(() => import("@/components/mcp/mcp-manager"));
const PersonalAvatarDialog = lazy(() => import("@/components/settings/personal-avatar-dialog").then((module) => ({ default: module.PersonalAvatarDialog })));

/** 对话固定的技能上限；与技能商店弹窗一致，后端另有含点名在内的 16 个硬上限。 */
export const AGENT_PINNED_SKILL_LIMIT = 8;

export type AgentContextKey = "canvas" | "resources" | "generation_history" | "skills" | "project";
export type SettingsSection = "home" | "profile" | "memories" | "skills" | "mcp" | "context" | "budget" | "appearance";
export type AgentMCPSettingsTab = "connections" | "market";

type AgentSettingsProps = {
    theme: CanvasTheme;
    config: AiConfig;
    selectedModel: string;
    permissionMode: AgentPermissionMode;
    reasoningMode: AgentReasoningMode;
    onReasoningModeChange: (value: AgentReasoningMode) => void;
    profileView: AgentProfileView | null;
    profileLoading: boolean;
    profileSaving: boolean;
    profileError?: string;
    projectId?: string;
    /** 空字符串表示当前未绑定画布。 */
    canvasId: string;
    onReloadProfile: () => Promise<void>;
    onSaveProfile: (input: { scope: AgentProfileScope; projectId?: string; canvasId?: string; content: string; revision: number }) => Promise<AgentProfileView>;
    contextScope: AgentContextKey[];
    nodeCount: number | null;
    installedSkills: Skill[];
    marketSkills: Skill[];
    selectedSkillIds: string[];
    skillSearch: string;
    skillsLoading: boolean;
    skillHasMore: boolean;
    maxCredits: string;
    maxGenerationTasks: string;
    maxVideoSeconds: string;
    onBack: () => void;
    /** 从 Agent 输入框的连接器入口直接打开指定设置页。 */
    initialSection?: SettingsSection;
    initialMcpTab?: AgentMCPSettingsTab;
    /** 设置页也能直接收起 Agent，不必先返回对话。 */
    onCollapse?: () => void;
    onModelChange: (model: string) => void;
    onPermissionChange: (mode: AgentPermissionMode) => void;
    onContextToggle: (value: AgentContextKey) => void;
    onSkillSearch: (value: string) => void;
    onSkillToggle: (skillId: string) => void;
    onSkillInstall: (skill: Skill) => Promise<void>;
    /** 切换已安装技能能否被 Agent 自动发现；失败时由调用方提示并保留原状态。 */
    onSkillAgentModeChange: (skill: Skill, mode: SkillAgentMode) => Promise<void>;
    onOpenSkillRecommendations: () => void;
    onLoadMoreSkills: () => Promise<void>;
    onMaxCreditsChange: (value: string) => void;
    onMaxGenerationTasksChange: (value: string) => void;
    onMaxVideoSecondsChange: (value: string) => void;
};

// 颜色走状态语义 token，明暗主题和皮肤自动适配；short 是输入框权限胶囊上的两字名。
const permissionOptions: Array<{ value: AgentPermissionMode; label: string; short: string; description: string; icon: typeof ShieldCheck; color: string }> = [
    { value: "read_only", label: "只读", short: "只读", description: "只分析和建议", icon: LockKeyhole, color: "var(--status-loading)" },
    { value: "request_approval", label: "请求审批", short: "审批", description: "写入和生成前确认", icon: ShieldCheck, color: "var(--status-warning)" },
    { value: "auto", label: "自动执行", short: "自动", description: "自动执行画布编辑；收费媒体生成仍需确认", icon: CirclePlay, color: "var(--status-success)" },
];

const contextOptions: Array<{ value: AgentContextKey; label: string; description: string }> = [{ value: "canvas", label: "画布节点目录", description: "每次请求只带节点 id、类型和标题；正文按页读取，不含媒体或未同步修改" }];

export function CanvasCloudAgentSettings(props: AgentSettingsProps) {
    const canUseSkills = useSkillLibraryAccess();
    const [selectedSection, setSection] = useState<SettingsSection>(props.initialSection || "home");
    const section = !canUseSkills && selectedSection === "skills" ? "home" : selectedSection;
    const [skillTab, setSkillTab] = useState<"installed" | "market">("installed");
    const [mcpTab, setMcpTab] = useState<AgentMCPSettingsTab>(props.initialMcpTab || "connections");
    const { theme } = props;
    const title = section === "home" ? "Agent 设置" : sectionTitle(section);
    const goHome = () => setSection("home");

    useEffect(() => {
        if (props.initialSection) setSection(props.initialSection);
        if (props.initialMcpTab) setMcpTab(props.initialMcpTab);
    }, [props.initialMcpTab, props.initialSection]);

    return (
        <div className="canvas-agent-settings flex min-h-0 min-w-0 flex-1 flex-col" style={{ background: theme.node.panel }}>
            <header data-agent-drag-handle className="agent-panel-header flex shrink-0 items-center gap-2">
                <Button type="text" shape="circle" icon={<ArrowLeft className="size-4" />} onClick={section === "home" ? props.onBack : goHome} aria-label={section === "home" ? "返回对话" : "返回设置"} />
                <div className="min-w-0 flex-1">
                    <div className="text-sm font-semibold">{title}</div>
                    <div className="mt-0.5 text-[var(--fs-label)] opacity-40">{section === "home" ? "只影响下一次新运行" : sectionSubtitle(section)}</div>
                </div>
                {section !== "home" ? (
                    <span className="rounded-full px-2 py-1 text-[var(--fs-label)] opacity-50" style={{ background: theme.node.fill }}>
                        {section === "skills" ? `${props.selectedSkillIds.length} 已固定` : "当前 Agent"}
                    </span>
                ) : null}
                {props.onCollapse ? <Button type="text" shape="circle" icon={<X className="size-4" />} onClick={props.onCollapse} aria-label="收起 Agent" title="收起" /> : null}
            </header>

            {section === "home" ? <SettingsHome props={props} theme={theme} onOpen={setSection} /> : null}
            {section === "profile" ? <ProfileWorkspace props={props} theme={theme} /> : null}
            {section === "memories" ? <MemoriesWorkspace /> : null}
            {section === "skills" ? <SkillsWorkspace props={props} theme={theme} tab={skillTab} onTabChange={setSkillTab} /> : null}
            {section === "mcp" ? <McpWorkspace tab={mcpTab} onTabChange={setMcpTab} /> : null}
            {section === "context" ? <ContextWorkspace props={props} theme={theme} /> : null}
            {section === "budget" ? <BudgetWorkspace props={props} theme={theme} /> : null}
            {section === "appearance" ? <AppearanceWorkspace theme={theme} /> : null}
        </div>
    );
}

function SettingsHome({ props, theme, onOpen }: { props: AgentSettingsProps; theme: CanvasTheme; onOpen: (section: SettingsSection) => void }) {
    const canUseSkills = useSkillLibraryAccess();
    const thinking = modelCapabilityConfigFor(props.config, props.selectedModel).text?.thinking || LEGACY_TEXT_THINKING_CONFIG;
    const prefs = usePersonalAppearancePreferences();
    const avatarSummary = prefs.avatar === "site" ? "跟随站点" : prefs.avatar === "classic" ? "默认小人" : prefs.avatar === "orb" ? "动态球" : prefs.avatar.startsWith("preset:") ? "内置卡通形象" : "自定义形象";
    return (
        <div className="canvas-agent-settings-scroll thin-scrollbar min-h-0 flex-1 space-y-6 overflow-y-auto p-4">
            <section>
                <ThinkingLevelSlider levels={thinkingLevelsFor(thinking)} value={props.reasoningMode} resolvedLevel={resolveThinkingLevel(thinking, props.reasoningMode)} onChange={props.onReasoningModeChange} />
            </section>
            <section>
                <SettingLabel label="对话模型" hint="新运行生效" />
                <div className="min-w-0 rounded-xl px-2 py-2" style={{ background: theme.node.fill }}>
                    <ModelPicker
                        config={props.config}
                        value={props.selectedModel}
                        capability="text"
                        onChange={props.onModelChange}
                        variant="creation"
                        fullWidth
                        showSelectedPrice
                        showOptionPrices
                        placeholder="选择文本模型"
                        className="!border-0 !bg-transparent !shadow-none"
                        popoverClassName="agent-model-picker-popover"
                    />
                </div>
            </section>
            <section>
                <SettingLabel label="执行权限" hint="新运行生效" />
                <div className="canvas-agent-permissions">
                    {permissionOptions.map((option) => {
                        const Icon = option.icon;
                        const active = option.value === props.permissionMode;
                        return (
                            <button
                                key={option.value}
                                type="button"
                                className="flex min-w-0 flex-col gap-2 rounded-xl p-3 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/30"
                                style={{ background: theme.node.fill, color: theme.node.text, boxShadow: active ? `inset 0 0 0 1px ${theme.node.muted}` : "none" }}
                                onClick={() => props.onPermissionChange(option.value)}
                                aria-pressed={active}
                            >
                                <span className="flex w-full items-center gap-2 text-xs font-medium">
                                    <Icon className="size-3.5 shrink-0" style={{ color: option.color }} />
                                    <span>{option.label}</span>
                                    {active ? <Check className="ml-auto size-3 shrink-0" /> : null}
                                </span>
                                <span className="text-[var(--fs-label)] leading-4" style={{ color: theme.node.muted }}>
                                    {option.description}
                                </span>
                            </button>
                        );
                    })}
                </div>
                <p className="mt-2 text-xs leading-5" style={{ color: theme.node.muted }}>
                    默认逐项审批。自动模式可修改已授权的画布内容；图片、视频始终先创建草稿，再经独立审批才提交生成任务。
                </p>
            </section>
            <section>
                <SettingLabel label="助手形象" hint="仅影响你的界面" />
                <div className="space-y-1">
                    <SettingRow theme={theme} icon={<UserRound className="size-4" />} title="Agent 小人" summary={`${avatarSummary} · 可切换默认、动态球、内置卡通或自定义`} onClick={() => onOpen("appearance")} />
                </div>
            </section>
            <section>
                <SettingLabel label="能力与范围" />
                <div className="space-y-1">
                    <SettingRow theme={theme} icon={<Cpu className="size-4" />} title="上下文" summary={props.nodeCount === null ? "未绑定画布" : `${props.nodeCount} 个节点 · ${props.contextScope.length} 个范围`} onClick={() => onOpen("context")} />
                    <SettingRow theme={theme} icon={<BookMarked className="size-4" />} title="长期偏好" summary={profileSummary(props.profileView)} onClick={() => onOpen("profile")} />
                    <SettingRow theme={theme} icon={<BookMarked className="size-4" />} title="个人记忆" summary="Agent 在对话中自己记住和改写，可随时撤销；只属于你" onClick={() => onOpen("memories")} />
                    {canUseSkills && <SettingRow theme={theme} icon={<Blocks className="size-4" />} title="Skills · 用户技能库" summary={skillsSummary(props.installedSkills, props.selectedSkillIds)} onClick={() => onOpen("skills")} />}
                    <SettingRow theme={theme} icon={<Wrench className="size-4" />} title="工具与连接" summary="个人与平台 MCP、工具授权和连接市场" onClick={() => onOpen("mcp")} />
                    <SettingRow theme={theme} icon={<Gauge className="size-4" />} title="预算" summary={`每轮最多 ${props.maxCredits || "未设置"} 积分 · 固定计价模型`} onClick={() => onOpen("budget")} />
                </div>
            </section>
        </div>
    );
}

function MemoriesWorkspace() {
    return (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden p-4">
            <AgentMemoryPane compact />
        </div>
    );
}

function SkillsWorkspace({ props, theme, tab, onTabChange }: { props: AgentSettingsProps; theme: CanvasTheme; tab: "installed" | "market"; onTabChange: (tab: "installed" | "market") => void }) {
    const [modeSavingId, setModeSavingId] = useState("");
    const query = props.skillSearch.trim().toLocaleLowerCase();
    const source = tab === "installed" ? props.installedSkills.filter((skill) => `${skill.skillName} ${skill.description || ""}`.toLocaleLowerCase().includes(query)) : props.marketSkills;
    const pinLimitReached = props.selectedSkillIds.length >= AGENT_PINNED_SKILL_LIMIT;
    const changeMode = async (skill: Skill, auto: boolean) => {
        if (modeSavingId) return;
        setModeSavingId(skill.skillId);
        try {
            await props.onSkillAgentModeChange(skill, auto ? "auto" : "manual");
        } finally {
            setModeSavingId("");
        }
    };
    return (
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            <div className="shrink-0 px-4 pt-4">
                <div className="flex gap-1 rounded-xl p-1" style={{ background: theme.node.fill }}>
                    <TabButton theme={theme} active={tab === "installed"} label={`已安装 ${props.installedSkills.length}`} onClick={() => onTabChange("installed")} />
                    <TabButton theme={theme} active={tab === "market"} label="Skill 市场" onClick={() => onTabChange("market")} />
                </div>
                <button
                    type="button"
                    className="canvas-agent-setting-row mt-3 flex w-full min-w-0 items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-colors focus-visible:outline focus-visible:outline-2"
                    style={{ background: theme.node.fill }}
                    onClick={props.onOpenSkillRecommendations}
                >
                    <Sparkles className="size-4 shrink-0" style={{ color: theme.accent.primary }} aria-hidden="true" />
                    <span className="min-w-0 flex-1">
                        <span className="block text-xs font-medium">按行业安装推荐技能</span>
                        <span className="mt-0.5 block text-[var(--fs-label)] leading-4" style={{ color: theme.node.muted }}>
                            短剧影视、电商营销、创意设计等行业的常用技能
                        </span>
                    </span>
                    <ChevronRight className="size-4 shrink-0" style={{ color: theme.node.muted }} aria-hidden="true" />
                </button>
                <Input
                    prefix={<Search className="size-4" style={{ color: theme.node.muted }} />}
                    value={props.skillSearch}
                    onChange={(event) => props.onSkillSearch(event.target.value)}
                    placeholder={tab === "market" ? "搜索 Skill 市场" : "筛选已安装 Skill"}
                    aria-label="搜索 Skills"
                    className="mt-3 !h-10 !rounded-xl"
                />
                <p className="mt-3 text-xs leading-5" style={{ color: theme.node.muted }}>
                    {tab === "market" ? "装好后 Agent 会在任务需要时自己查找并使用。" : `开启「自动」的技能，Agent 会按任务自己查找；勾选「固定」会在本对话优先使用，最多 ${AGENT_PINNED_SKILL_LIMIT} 个。`}
                </p>
            </div>
            <div className="canvas-agent-settings-scroll thin-scrollbar min-h-0 min-w-0 flex-1 space-y-1 overflow-y-auto p-4 pt-2">
                {props.skillsLoading && !source.length ? (
                    <div className="py-8 text-center text-xs" style={{ color: theme.node.muted }}>
                        正在读取技能…
                    </div>
                ) : null}
                {source.map((skill) => {
                    const pinned = props.selectedSkillIds.includes(skill.skillId);
                    return (
                        <SkillRow
                            key={skill.skillId}
                            skill={skill}
                            theme={theme}
                            pinned={pinned}
                            pinDisabled={!pinned && pinLimitReached}
                            installed={skill.isAdded}
                            installedView={tab === "installed"}
                            modeSaving={modeSavingId === skill.skillId}
                            modeDisabled={Boolean(modeSavingId) && modeSavingId !== skill.skillId}
                            onTogglePin={() => props.onSkillToggle(skill.skillId)}
                            onModeChange={(auto) => void changeMode(skill, auto)}
                            onInstall={() => void props.onSkillInstall(skill)}
                        />
                    );
                })}
                {!props.skillsLoading && !source.length ? (
                    <div className="py-10 text-center text-xs" style={{ color: theme.node.muted }}>
                        {tab === "installed" && !query ? "还没有安装技能，可以先按行业安装推荐技能" : "没有匹配结果，试试其他关键词"}
                    </div>
                ) : null}
                {tab === "market" && props.skillHasMore ? (
                    <button type="button" className="my-3 w-full rounded-xl py-2 text-xs" style={{ background: theme.node.fill, color: theme.node.text }} onClick={() => void props.onLoadMoreSkills()} disabled={props.skillsLoading}>
                        {props.skillsLoading ? "加载中…" : "加载更多"}
                    </button>
                ) : null}
            </div>
        </div>
    );
}

function skillsSummary(installed: Skill[], pinnedIds: string[]) {
    if (!installed.length) return "还没有安装技能 · 可按行业安装推荐";
    const auto = installed.filter((skill) => skill.agentMode !== "manual").length;
    return `${installed.length} 个已安装 · ${auto} 个可自动使用${pinnedIds.length ? ` · 固定 ${pinnedIds.length} 个` : ""}`;
}

type ProfileDraft = Pick<AgentProfileLayer, "content" | "revision" | "hash"> & { dirty: boolean };

function ProfileWorkspace({ props, theme }: { props: AgentSettingsProps; theme: CanvasTheme }) {
    const [scope, setScope] = useState<AgentProfileScope>("user");
    const [drafts, setDrafts] = useState<Record<string, ProfileDraft>>({});
    const [error, setError] = useState("");
    const layer = profileLayer(props.profileView, scope, props.projectId, props.canvasId);
    const draftKey = profileDraftKey(scope, props.projectId, props.canvasId);
    const serverDraft: ProfileDraft = { content: layer.content, revision: layer.revision, hash: layer.hash, dirty: false };
    const draft = drafts[draftKey] || serverDraft;
    const profileUnavailable = props.profileLoading || !props.profileView || Boolean(props.profileError);

    useEffect(() => {
        setDrafts((current) => {
            const existing = current[draftKey];
            if (existing?.dirty) return current;
            if (existing && existing.revision === layer.revision && existing.hash === layer.hash && existing.content === layer.content) return current;
            return { ...current, [draftKey]: { content: layer.content, revision: layer.revision, hash: layer.hash, dirty: false } };
        });
        setError("");
    }, [draftKey, layer.content, layer.hash, layer.revision]);

    const updateDraft = (content: string) => {
        setDrafts((current) => {
            const base = current[draftKey] || serverDraft;
            return { ...current, [draftKey]: { ...base, content, dirty: true } };
        });
    };

    const save = async () => {
        setError("");
        try {
            const result = await props.onSaveProfile({
                scope,
                projectId: scope === "project" ? props.projectId : undefined,
                canvasId: scope === "canvas" ? props.canvasId : undefined,
                content: draft.content,
                revision: draft.revision,
            });
            const savedLayer = profileLayer(result, scope, props.projectId, props.canvasId);
            setDrafts((current) => ({
                ...current,
                [draftKey]: { content: savedLayer.content, revision: savedLayer.revision, hash: savedLayer.hash, dirty: false },
            }));
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : String(cause));
        }
    };

    const disabled = profileUnavailable || props.profileSaving || (scope === "project" && !props.projectId) || (scope === "canvas" && !props.canvasId);
    return (
        <div className="canvas-agent-settings-scroll thin-scrollbar min-h-0 flex-1 overflow-y-auto p-4">
            <div className="rounded-xl p-4" style={{ background: theme.node.fill }}>
                <div className="text-sm font-semibold">长期偏好文档</div>
                <p className="mt-2 text-xs leading-5" style={{ color: theme.node.muted }}>
                    这里定义 Agent 的长期工作习惯、语气和输出结构。它不会增加工具、节点、预算或审批权限；安全契约始终由服务端代码控制。
                </p>
            </div>
            <div className="mt-4 flex gap-1 rounded-xl p-1" style={{ background: theme.node.fill }}>
                <TabButton theme={theme} active={scope === "user"} label="用户" onClick={() => setScope("user")} />
                <TabButton theme={theme} active={scope === "project"} label="项目" onClick={() => setScope("project")} />
                {props.canvasId ? <TabButton theme={theme} active={scope === "canvas"} label="画布" onClick={() => setScope("canvas")} /> : null}
            </div>
            {scope === "project" && !props.projectId ? (
                <p className="mt-3 text-xs leading-5" style={{ color: theme.node.muted }}>
                    当前未进入关联项目的画布，项目偏好暂不可用。
                </p>
            ) : null}
            {props.profileLoading ? (
                <p className="mt-4 text-xs" style={{ color: theme.node.muted }}>
                    正在读取偏好快照…
                </p>
            ) : null}
            {props.profileError ? <ProfileError message={props.profileError} onRetry={props.onReloadProfile} theme={theme} /> : null}
            <label className="mt-4 block">
                <span className="flex items-center justify-between text-xs font-semibold">
                    <span>{scopeLabel(scope)}</span>
                    <span className="text-[var(--fs-label)] font-normal opacity-40">
                        修订 {draft.revision}
                        {draft.dirty ? " · 未保存" : ""}
                    </span>
                </span>
                <Input.TextArea
                    value={draft.content}
                    onChange={(event) => updateDraft(event.target.value)}
                    disabled={disabled}
                    maxLength={12000}
                    showCount
                    autoSize={{ minRows: 10, maxRows: 20 }}
                    placeholder="例如：每次先给结论，再列出将改动的镜头；提示词同时给中文和英文。"
                    className="mt-2 !rounded-xl"
                    style={{ background: theme.node.fill }}
                />
            </label>
            <div className="mt-3 flex items-center justify-between gap-3">
                <span className="text-[var(--fs-label)] leading-4 opacity-45">保存后只影响下一次新运行。正在运行的 Agent 会固定原快照。</span>
                <Button type="primary" onClick={() => void save()} loading={props.profileSaving} disabled={disabled || !draft.dirty}>
                    保存
                </Button>
            </div>
            {error ? (
                <div className="mt-3 rounded-lg px-3 py-2 text-xs" style={{ background: "color-mix(in srgb, var(--status-error) 12%, transparent)", color: "var(--status-error)" }}>
                    {error}
                </div>
            ) : null}
        </div>
    );
}

function profileDraftKey(scope: AgentProfileScope, projectId: string | undefined, canvasId: string) {
    if (scope === "project") return `project:${projectId || "unbound"}`;
    if (scope === "canvas") return `canvas:${canvasId}`;
    return "user";
}

function profileLayer(view: AgentProfileView | null, scope: AgentProfileScope, projectId: string | undefined, canvasId: string): AgentProfileLayer {
    return view?.layers.find((item) => item.scope === scope) || { scope, projectId: scope === "project" ? projectId : undefined, canvasId: scope === "canvas" ? canvasId : undefined, content: "", revision: 0, hash: "" };
}

function profileSummary(view: AgentProfileView | null) {
    const count = view?.layers.filter((layer) => layer.content.trim()).length || 0;
    return count ? `${count} 层已配置 · 仅影响行为偏好` : "未配置 · 仅影响行为偏好";
}

function scopeLabel(scope: AgentProfileScope) {
    return scope === "user" ? "用户偏好" : scope === "project" ? "项目偏好" : "当前画布偏好";
}

function ProfileError({ message, onRetry, theme }: { message: string; onRetry: () => Promise<void>; theme: CanvasTheme }) {
    return (
        <div className="mt-3 rounded-lg px-3 py-2 text-xs" style={{ background: "color-mix(in srgb, var(--status-warning) 12%, transparent)", color: theme.node.text }}>
            <div>{message}</div>
            <button type="button" className="mt-2 underline" onClick={() => void onRetry()}>
                重新读取
            </button>
        </div>
    );
}

type SkillRowProps = {
    skill: Skill;
    theme: CanvasTheme;
    pinned: boolean;
    pinDisabled: boolean;
    installed: boolean;
    /** 已安装页显示「固定」和「自动」；市场页只显示安装按钮。 */
    installedView: boolean;
    modeSaving: boolean;
    modeDisabled: boolean;
    onTogglePin: () => void;
    onModeChange: (auto: boolean) => void;
    onInstall: () => void;
};

function SkillRow({ skill, theme, pinned, pinDisabled, installed, installedView, modeSaving, modeDisabled, onTogglePin, onModeChange, onInstall }: SkillRowProps) {
    const auto = skill.agentMode !== "manual";
    return (
        <div className="canvas-agent-skill-row flex min-w-0 items-start gap-3 rounded-xl p-3 transition-colors">
            {installedView ? null : (
                <span className="grid size-8 shrink-0 place-items-center rounded-lg" style={{ background: theme.node.fill, color: theme.node.muted }}>
                    <Blocks className="size-4" />
                </span>
            )}
            <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-baseline gap-2">
                    <span className="min-w-0 flex-1 break-words text-[var(--fs-ui)] font-medium [overflow-wrap:anywhere]">{skill.skillName}</span>
                    {skill.version ? (
                        <span className="shrink-0 text-[var(--fs-label)]" style={{ color: theme.node.muted }}>
                            v{skill.version}
                        </span>
                    ) : null}
                </div>
                <p className="mt-1 line-clamp-2 text-xs leading-5 [overflow-wrap:anywhere]" style={{ color: theme.node.muted }} title={skill.description || undefined}>
                    {skill.description || "暂无技能说明"}
                </p>
                {installedView ? (
                    <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2 text-xs" style={{ color: theme.node.muted }}>
                        <span className="inline-flex items-center gap-2">
                            <Switch size="sm" checked={auto} loading={modeSaving} disabled={modeDisabled} onChange={onModeChange} aria-label={`允许 Agent 自动使用 ${skill.skillName}`} />
                            <span aria-hidden="true">{auto ? "自动" : "仅手动"}</span>
                        </span>
                        <Checkbox checked={pinned} disabled={pinDisabled} onChange={onTogglePin} aria-label={`在本对话固定 ${skill.skillName}`}>
                            <span className="text-xs" style={{ color: theme.node.muted }} title={pinDisabled ? `最多固定 ${AGENT_PINNED_SKILL_LIMIT} 个技能` : undefined}>
                                固定
                            </span>
                        </Checkbox>
                    </div>
                ) : null}
            </div>
            {!installedView ? (
                <Button size="small" type="text" className="!shrink-0 !px-2" disabled={installed} onClick={onInstall}>
                    {installed ? "已安装" : "添加"}
                </Button>
            ) : null}
        </div>
    );
}

function McpWorkspace({ tab, onTabChange }: { tab: AgentMCPSettingsTab; onTabChange: (tab: AgentMCPSettingsTab) => void }) {
    return (
        <div className="canvas-agent-settings-scroll flex min-h-0 flex-1 flex-col overflow-hidden p-4">
            <Suspense
                fallback={
                    <p className="text-caption text-muted-foreground" role="status">
                        正在加载 MCP 设置…
                    </p>
                }
            >
                <MCPManager initialTab={tab} onTabChange={onTabChange} />
            </Suspense>
        </div>
    );
}

function ContextWorkspace({ props, theme }: { props: AgentSettingsProps; theme: CanvasTheme }) {
    return (
        <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto px-5 py-5">
            <div className="rounded-xl p-4" style={{ background: theme.node.fill }}>
                <div className="text-sm font-semibold">Agent 可以读取什么</div>
                <div className="mt-1 text-[var(--fs-label)] opacity-45">只影响本次新运行的上下文范围</div>
            </div>
            <div className="mt-4 space-y-1">
                {contextOptions.map((option) => {
                    const active = props.contextScope.includes(option.value);
                    return (
                        <button
                            key={option.value}
                            type="button"
                            className="flex w-full items-center gap-3 rounded-lg px-3 py-3 text-left"
                            style={{ background: active ? theme.accent.primarySoft : theme.node.fill }}
                            onClick={() => props.onContextToggle(option.value)}
                            aria-pressed={active}
                        >
                            <span className="grid size-5 shrink-0 place-items-center rounded" style={{ background: active ? theme.accent.primary : theme.node.panel, color: active ? theme.accent.onPrimary : theme.node.muted }}>
                                {active ? <Check className="size-3" /> : null}
                            </span>
                            <span className="min-w-0 flex-1">
                                <span className="block text-xs font-medium">{option.label}</span>
                                <span className="mt-0.5 block text-[var(--fs-label)] opacity-45">{option.description}</span>
                            </span>
                        </button>
                    );
                })}
            </div>
        </div>
    );
}

function AppearanceWorkspace({ theme }: { theme: CanvasTheme }) {
    const userId = useUserStore((state) => state.user?.id);
    const prefs = usePersonalAppearancePreferences();
    const [avatarDialogOpen, setAvatarDialogOpen] = useState(false);
    const options: Array<{ value: "site" | "classic" | "orb" | "custom"; title: string; description: string }> = [
        { value: "site", title: "跟随站点", description: "使用后台配置的站点 Agent 形象" },
        { value: "classic", title: "默认小人", description: "内置的 3D 小人，带完整状态动画" },
        { value: "orb", title: "动态球", description: "轻量的主题动态球，占用最低" },
        { value: "custom", title: "自定义", description: "上传自己的动画包或 Live2D 模型" },
    ];
    const choose = (value: "site" | "classic" | "orb" | "custom" | `preset:${string}`) => {
        if (!userId) return;
        if (value === "custom" && !prefs.customAvatar) {
            setAvatarDialogOpen(true);
            return;
        }
        useAppearancePreferencesStore.getState().update(userId, { avatar: value });
    };
    return (
        <div className="canvas-agent-settings-scroll thin-scrollbar min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
            <p className="text-xs leading-5" style={{ color: theme.node.muted }}>
                只改变你看到的 Agent 形象，不影响其他成员。站点形象由管理员在「站点及外观」统一配置。
            </p>
            <div>
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-wide" style={{ color: theme.node.muted }}>
                    内置卡通形象
                </div>
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                    {AGENT_AVATAR_PRESETS.map((preset) => {
                        const value = `preset:${preset.id}` as const;
                        const active = prefs.avatar === value;
                        return (
                            <button
                                key={preset.id}
                                type="button"
                                className="relative flex min-h-32 flex-col items-center gap-2 rounded-xl p-2 text-center transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/30"
                                style={{ background: theme.node.fill, color: theme.node.text, boxShadow: active ? `inset 0 0 0 2px ${preset.accent}` : "none" }}
                                onClick={() => choose(value)}
                                aria-pressed={active}
                            >
                                <img src={preset.image} alt="" className="size-20 object-contain" draggable={false} />
                                <span className="text-xs font-semibold">{preset.label}</span>
                                <span className="line-clamp-1 text-[10px]" style={{ color: theme.node.muted }}>
                                    {preset.description}
                                </span>
                                {active ? <Check className="absolute right-2 top-2 size-3.5" style={{ color: preset.accent }} /> : null}
                            </button>
                        );
                    })}
                </div>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
                {options.map((option) => {
                    const active = prefs.avatar === option.value;
                    return (
                        <button
                            key={option.value}
                            type="button"
                            className="relative flex min-h-20 flex-col gap-2 rounded-xl p-3 text-left transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/30"
                            style={{ background: theme.node.fill, color: theme.node.text, boxShadow: active ? `inset 0 0 0 1px ${theme.accent.primary}` : "none" }}
                            onClick={() => choose(option.value)}
                            aria-pressed={active}
                        >
                            <span className="flex w-full items-center gap-2 text-xs font-semibold">
                                <UserRound className="size-4 shrink-0" style={{ color: active ? theme.accent.primary : theme.node.muted }} />
                                <span>{option.title}</span>
                                {active ? <Check className="ml-auto size-3.5 shrink-0" style={{ color: theme.accent.primary }} /> : null}
                            </span>
                            <span className="text-[var(--fs-label)] leading-4" style={{ color: theme.node.muted }}>
                                {option.description}
                            </span>
                            {option.value === "custom" && prefs.customAvatar ? (
                                <span className="text-[var(--fs-micro)]" style={{ color: theme.accent.primary }}>
                                    已上传 · 点击切换
                                </span>
                            ) : null}
                        </button>
                    );
                })}
            </div>
            <div className="flex flex-wrap gap-2">
                <Button onClick={() => setAvatarDialogOpen(true)} disabled={!userId}>
                    {prefs.customAvatar ? "更换自定义形象" : "上传自定义形象"}
                </Button>
                {prefs.avatar === "custom" ? (
                    <Button
                        onClick={() => {
                            if (userId) useAppearancePreferencesStore.getState().update(userId, { avatar: "site" });
                        }}
                    >
                        恢复跟随站点
                    </Button>
                ) : null}
            </div>
            {avatarDialogOpen && userId ? (
                <Suspense fallback={null}>
                    <PersonalAvatarDialog key={userId} userId={userId} onClose={() => setAvatarDialogOpen(false)} />
                </Suspense>
            ) : null}
        </div>
    );
}

function BudgetWorkspace({ props, theme }: { props: AgentSettingsProps; theme: CanvasTheme }) {
    return (
        <div className="thin-scrollbar min-h-0 flex-1 space-y-5 overflow-y-auto px-5 py-5">
            <div className="rounded-xl p-4" style={{ background: theme.node.fill }}>
                <div className="text-sm font-semibold">本轮累计预算</div>
                <p className="mt-2 text-xs opacity-60">积分预算用于费用保护；生成任务和视频秒数填 0 表示不设该项上限。模型循环由预算和运行状态控制，不再用固定次数截断。</p>
            </div>
            <BudgetInput label="积分上限" hint="必填且大于 0；所有步骤累计" value={props.maxCredits} onChange={props.onMaxCreditsChange} theme={theme} />
            <BudgetInput label="生成任务上限" hint="0 表示不限；只读模式不执行生成" value={props.maxGenerationTasks} onChange={props.onMaxGenerationTasksChange} theme={theme} />
            <BudgetInput label="视频秒数上限" hint="0 表示不限；按请求时长累计" value={props.maxVideoSeconds} onChange={props.onMaxVideoSecondsChange} theme={theme} />
        </div>
    );
}

function SettingRow({ theme, icon, title, summary, onClick }: { theme: CanvasTheme; icon: ReactNode; title: string; summary: string; onClick: () => void }) {
    return (
        <button type="button" className="canvas-agent-setting-row flex w-full min-w-0 items-center gap-3 rounded-xl p-3 text-left transition-colors focus-visible:outline focus-visible:outline-2" onClick={onClick}>
            <span className="grid size-9 shrink-0 place-items-center rounded-xl" style={{ background: theme.node.fill, color: theme.node.muted }}>
                {icon}
            </span>
            <span className="min-w-0 flex-1">
                <span className="block text-[var(--fs-ui)] font-medium">{title}</span>
                <span className="mt-1 block text-xs leading-5" style={{ color: theme.node.muted }}>
                    {summary}
                </span>
            </span>
            <ChevronRight className="size-4 shrink-0" style={{ color: theme.node.muted }} />
        </button>
    );
}
function TabButton({ active, label, onClick, theme }: { active: boolean; label: string; onClick: () => void; theme: CanvasTheme }) {
    return (
        <button
            type="button"
            aria-pressed={active}
            className="min-w-0 flex-1 rounded-lg px-2 py-2 text-xs font-medium transition-colors focus-visible:outline focus-visible:outline-2"
            style={{ background: active ? theme.toolbar.itemHover : "transparent", color: active ? theme.node.text : theme.node.muted }}
            onClick={onClick}
        >
            {label}
        </button>
    );
}
function SettingLabel({ label, hint }: { label: string; hint?: string }) {
    return (
        <div className="mb-2 flex items-center justify-between text-xs font-semibold">
            <span>{label}</span>
            {hint ? <span className="text-[var(--fs-label)] font-normal opacity-40">{hint}</span> : null}
        </div>
    );
}
function BudgetInput({ label, hint, value, onChange, theme }: { label: string; hint: string; value: string; onChange: (value: string) => void; theme: CanvasTheme }) {
    return (
        <label className="block">
            <span className="flex items-center justify-between text-xs font-medium">
                <span>{label}</span>
                <span className="text-[var(--fs-label)] opacity-40">{hint}</span>
            </span>
            <Input size="large" value={value} onChange={(event) => onChange(event.target.value.replace(/[^0-9]/g, ""))} inputMode="numeric" className="mt-2 !rounded-lg" style={{ background: theme.node.fill }} />
        </label>
    );
}
function sectionTitle(section: SettingsSection) {
    return section === "profile" ? "长期偏好" : section === "memories" ? "个人记忆" : section === "skills" ? "Skills" : section === "mcp" ? "MCP 与工具" : section === "context" ? "上下文" : section === "appearance" ? "助手形象" : "预算";
}
function sectionSubtitle(section: SettingsSection) {
    return section === "profile"
        ? "用户、项目和画布的长期行为偏好"
        : section === "memories"
          ? "只属于你；Agent 自动整理，可撤销"
          : section === "skills"
            ? "已安装的技能 Agent 会按任务自动选用"
            : section === "mcp"
              ? "安装 MCP、配置参数并授权工具"
              : section === "context"
                ? "控制 Agent 能读取的范围"
                : section === "appearance"
                  ? "只改变你看到的助手形象"
                  : "控制本轮积分与生成消耗";
}

export function agentPermissionLabel(mode: AgentPermissionMode) {
    return permissionOptions.find((option) => option.value === mode)?.label || "请求审批";
}
export function agentPermissionShortLabel(mode: AgentPermissionMode) {
    return permissionOptions.find((option) => option.value === mode)?.short || "审批";
}
export function agentPermissionVisual(mode: AgentPermissionMode) {
    const option = permissionOptions.find((item) => item.value === mode) || permissionOptions[0];
    return { color: option.color, soft: `color-mix(in srgb, ${option.color} 12%, transparent)`, icon: option.icon };
}
export function agentPermissionMenuItems(mode: AgentPermissionMode, onChange: (mode: AgentPermissionMode) => void) {
    return permissionOptions.map((option) => ({
        key: option.value,
        label: <span>{option.label}</span>,
        icon: mode === option.value ? <Check className="size-3.5" style={{ color: option.color }} /> : <option.icon className="size-3.5" style={{ color: option.color }} />,
        onClick: () => onChange(option.value),
    }));
}
