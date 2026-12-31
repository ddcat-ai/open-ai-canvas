import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Input, InputNumber, Select, Spin, Switch } from "antd";
import type { ColumnsType } from "antd/es/table";
import { Coins, ExternalLink, Gauge, Globe, Plug, RefreshCw, Save, Search } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router";

import { matchPlatform, parseCredits, platformIcon } from "@/lib/media-parse";
import { AdminDataTable, AdminStatTile, AdminStatusBadge, AdminTableEmpty, PaginationBar, SettingsSectionCard } from "@/pages/admin/components/admin-ui";
import { AdminFieldTag, AdminRecordCell } from "@/pages/admin/ui/record";
import { getParseHistory, getParserAdmin, mediaParseQuery, saveParserAdmin, testParserConnection, type ParseHistory, type ParseSettings, type ParserAdmin, type PlatformRule } from "@/services/api/media-parse";

type ParseHistoryEntry = ParseHistory["items"][number];
import { useUserStore } from "@/stores/use-user-store";

const limits = [
    ["timeoutSeconds", "请求超时（秒）", 3, 120],
    ["perMinute", "每人每分钟次数", 1, 6000],
    ["perDay", "每人每天次数", 1, 1000000],
    ["qps", "全站每秒请求数", 1, 1000],
    ["concurrency", "每人同时解析数", 1, 100],
] as const;

const states = [
    { value: "enabled", label: "已开放" },
    { value: "maintenance", label: "维护中" },
    { value: "disabled", label: "已关闭" },
];

const logStatusMeta: Record<ParseHistoryEntry["status"], { label: string; tone: "info" | "success" | "error" }> = {
    pending: { label: "处理中", tone: "info" },
    success: { label: "成功", tone: "success" },
    failed: { label: "失败", tone: "error" },
};

export function MediaParsePanel() {
    const [data, setData] = useState<ParserAdmin>();
    const [error, setError] = useState("");
    useEffect(() => {
        let current = true;
        void getParserAdmin()
            .then((d) => {
                if (current) setData(d);
            })
            .catch((e: Error) => {
                if (current) setError(e.message);
            });
        return () => {
            current = false;
        };
    }, []);
    if (error) return <p role="alert">{error}</p>;
    if (!data)
        return (
            <div className="flex min-h-40 items-center justify-center">
                <Spin />
            </div>
        );
    return <ParserControls initial={data} />;
}

function ParserControls({ initial }: { initial: ParserAdmin }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [settings, setSettings] = useState(initial.settings);
    const [apiKey, setKey] = useState("");
    const [clearKey, setClearKey] = useState(false);
    const [stored, setStored] = useState(initial.hasKey);
    const [busy, setBusy] = useState<"test" | "save" | null>(null);
    const [tab, setTab] = useState<"connection" | "platforms" | "logs">("connection");
    const [filter, setFilter] = useState("");
    const [state, setState] = useState("");
    const [pending, setPending] = useState(false);
    const [incomplete, setIncomplete] = useState<string[]>([]);

    const update = (patch: Partial<ParseSettings>) => {
        setSettings((prev) => ({ ...prev, ...patch }));
        setPending(true);
    };
    const numeric = (field: keyof ParseSettings, val: number | null) => {
        setIncomplete((current) => (val === null ? [...new Set([...current, field])] : current.filter((item) => item !== field)));
        if (val !== null) update({ [field]: val });
    };
    const ruleChange = (id: string, patch: Partial<PlatformRule>) => update({ rules: settings.rules.map((r) => (r.id === id ? { ...r, ...patch } : r)) });

    async function execute(action: "test" | "save") {
        setBusy(action);
        try {
            if (action === "test") {
                await testParserConnection(settings.endpoint);
                message.success("服务健康检查通过。密钥和各平台需用实际链接验证。");
                return;
            }
            await saveParserAdmin(settings, apiKey, clearKey);
            setStored(!clearKey && (stored || !!apiKey.trim()));
            setKey("");
            setClearKey(false);
            setPending(false);
            void client.invalidateQueries({ queryKey: mediaParseQuery.queryKey });
            message.success("素材解析设置已保存");
        } catch (e) {
            message.error((e as Error).message);
        } finally {
            setBusy(null);
        }
    }

    const filtered = initial.platforms.filter((p) => {
        if (!matchPlatform(p, filter)) return false;
        if (!state) return true;
        return settings.rules.some((r) => r.id === p.id && r.state === state);
    });

    return (
        <div className="admin-media-parse-root">
            {/* 次级下划线标签栏（避免与顶部分段胶囊叠压）+ 与卡片同宽对齐的保存动作 */}
            <div className="admin-media-parse-bar">
                <div className="admin-underline-tabs" role="tablist" aria-label="素材解析配置分类">
                    <button type="button" role="tab" aria-selected={tab === "connection"} className={`admin-underline-tab ${tab === "connection" ? "is-active" : ""}`} onClick={() => setTab("connection")}>
                        <span>接入与计费</span>
                    </button>
                    <button type="button" role="tab" aria-selected={tab === "platforms"} className={`admin-underline-tab ${tab === "platforms" ? "is-active" : ""}`} onClick={() => setTab("platforms")}>
                        <span>平台管理</span>
                        <span className="admin-sub-tab-count">{initial.platforms.length}</span>
                    </button>
                    <button type="button" role="tab" aria-selected={tab === "logs"} className={`admin-underline-tab ${tab === "logs" ? "is-active" : ""}`} onClick={() => setTab("logs")}>
                        <span>解析记录</span>
                    </button>
                </div>

                {tab !== "logs" ? (
                    <div className="flex items-center gap-2">
                        {pending ? <AdminStatusBadge label="有未保存更改" tone="warning" /> : null}
                        {settings.enabled && !pending ? (
                            <Link to="/toolbox/media-parse" className="admin-media-parse-link">
                                <ExternalLink className="size-3.5" aria-hidden="true" />
                                <span>前台入口</span>
                            </Link>
                        ) : null}
                        <Button type="primary" icon={<Save className="size-3.5" />} disabled={busy !== null || !!incomplete.length} loading={busy === "save"} onClick={() => void execute("save")}>
                            保存设置
                        </Button>
                    </div>
                ) : null}
            </div>

            {/* 1. 接入与计费：受控最大宽度 + shadcn SettingsSectionCard */}
            <fieldset disabled={!!busy} className="admin-settings-stack admin-media-parse-settings border-0 p-0" style={{ display: tab === "connection" ? "flex" : "none" }}>
                <SettingsSectionCard
                    icon={<Plug className="size-4" />}
                    title="1. 服务接入与显示入口"
                    description="配置 media-parser 服务地址（调用 /api/v1/parse）；文件由用户设备直接下载，不写入素材库。"
                    status={settings.enabled ? { label: "已启用", color: "success" } : { label: "未启用" }}
                >
                    <div className="admin-media-parse-form">
                        <div className="admin-media-parse-switches">
                            <label className="admin-media-parse-switch-row">
                                <div className="min-w-0">
                                    <strong>启用素材解析</strong>
                                    <span>向个人工作区开放多平台媒体解析能力</span>
                                </div>
                                <Switch size="small" checked={settings.enabled} onChange={(enabled) => update({ enabled })} />
                            </label>
                            <label className="admin-media-parse-switch-row">
                                <div className="min-w-0">
                                    <strong>首页显示入口</strong>
                                    <span>在创作首页快捷卡片区显示素材解析入口</span>
                                </div>
                                <Switch size="small" checked={settings.home} onChange={(home) => update({ home })} />
                            </label>
                        </div>

                        <div className="admin-media-parse-fields">
                            <div className="admin-media-parse-field">
                                <label htmlFor="media-parser-endpoint">API 服务地址</label>
                                <div className="flex items-center gap-2">
                                    <Input id="media-parser-endpoint" value={settings.endpoint} placeholder="https://parser.example.com" maxLength={2048} onChange={(e) => update({ endpoint: e.target.value })} />
                                    <Button loading={busy === "test"} disabled={!settings.endpoint || !!busy} onClick={() => void execute("test")}>
                                        测试连接
                                    </Button>
                                </div>
                                <p>内网服务需将主机名加入 CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS；测试连接仅检查服务健康状态。</p>
                            </div>

                            <div className="admin-media-parse-field">
                                <label htmlFor="media-parser-key">API Key</label>
                                <div className="flex flex-wrap items-center gap-2">
                                    <Input.Password
                                        id="media-parser-key"
                                        className="flex-1"
                                        value={apiKey}
                                        autoComplete="new-password"
                                        maxLength={4096}
                                        disabled={clearKey}
                                        placeholder={stored ? "已加密保存，留空保持原值" : "纯 API 模式可留空"}
                                        onChange={(e) => {
                                            setKey(e.target.value);
                                            setPending(true);
                                        }}
                                    />
                                    {stored ? (
                                        <Checkbox
                                            checked={clearKey}
                                            onChange={(e) => {
                                                setClearKey(e.target.checked);
                                                setKey("");
                                                setPending(true);
                                            }}
                                        >
                                            清除密钥
                                        </Checkbox>
                                    ) : null}
                                </div>
                            </div>
                        </div>
                    </div>
                </SettingsSectionCard>

                <SettingsSectionCard
                    icon={<Coins className="size-4" />}
                    title="2. 积分计费策略"
                    description="按成功解析次数扣费；解析失败或仅返回试听片段时自动退回预留积分。"
                    status={settings.billing && initial.creditsEnabled ? { label: `${parseCredits(settings.priceMicrocredits)} 积分/次`, color: "blue" } : { label: "免费" }}
                >
                    <div className="admin-media-parse-form">
                        <div className="admin-media-parse-billing-row">
                            <label className="flex items-center gap-2 text-[13px] font-medium">
                                <Switch size="small" checked={settings.billing} onChange={(billing) => update({ billing })} />
                                <span>开启按次收费</span>
                            </label>
                            <div className="flex items-center gap-2">
                                <span className="text-xs text-[var(--admin-text-muted)]">单次价格</span>
                                <InputNumber
                                    style={{ width: 120 }}
                                    min={0}
                                    max={1000000}
                                    step={0.1}
                                    disabled={!settings.billing}
                                    value={incomplete.includes("priceMicrocredits") ? null : Number((settings.priceMicrocredits / 1000000).toFixed(6))}
                                    onChange={(v) => numeric("priceMicrocredits", v == null ? null : Math.round(v * 1000000))}
                                />
                                <span className="text-xs text-[var(--admin-text-muted)]">积分</span>
                            </div>
                        </div>
                        <p className="m-0 text-xs text-[var(--admin-text-muted)]">
                            {!initial.creditsEnabled
                                ? "全局积分开关已关闭，当前所有解析免费。"
                                : settings.billing && settings.priceMicrocredits
                                  ? `每次解析成功收取 ${parseCredits(settings.priceMicrocredits)} 积分；失败或仅试听片段时自动退回。`
                                  : "当前按免费模式运行。"}
                        </p>
                    </div>
                </SettingsSectionCard>

                <SettingsSectionCard icon={<Gauge className="size-4" />} title="3. 频控与超时限制" description="保护上游解析服务稳定性；每日配额按服务器时间统计全部已受理请求。">
                    <div className="admin-media-parse-form">
                        <div className="admin-media-parse-limits-grid">
                            {limits.map(([id, label, min, max]) => (
                                <label key={id} className="admin-media-parse-limit-cell">
                                    <span>{label}</span>
                                    <InputNumber className="w-full" value={incomplete.includes(id) ? null : settings[id]} min={min} max={max} precision={0} onChange={(v) => numeric(id, v)} />
                                </label>
                            ))}
                        </div>
                    </div>
                </SettingsSectionCard>
            </fieldset>

            {/* 2. 平台管理 */}
            {tab === "platforms" ? (
                <SettingsSectionCard icon={<Globe className="size-4" />} title="支持平台目录与排序" description="数字越小越靠前；默认在前台展示前 8 个开放的热门平台。维护中显示提示，关闭则隐藏。">
                    <div className="admin-media-parse-form">
                        <div className="admin-list-toolbar" style={{ marginBottom: 4 }}>
                            <div className="admin-list-toolbar-main">
                                <Input style={{ width: 240 }} prefix={<Search className="size-3.5 text-[var(--admin-text-muted)]" />} placeholder="搜索平台名称…" allowClear value={filter} onChange={(e) => setFilter(e.target.value)} />
                                <Select style={{ width: 128 }} aria-label="筛选开放状态" value={state} onChange={setState} options={[{ value: "", label: "全部状态" }, ...states]} />
                            </div>
                            <div className="admin-list-toolbar-actions">
                                <span className="text-xs text-[var(--admin-text-muted)] tabular-nums">匹配 {filtered.length} 个平台</span>
                                {filter || state ? (
                                    <Button
                                        type="text"
                                        size="small"
                                        onClick={() => {
                                            setFilter("");
                                            setState("");
                                        }}
                                    >
                                        重置
                                    </Button>
                                ) : null}
                            </div>
                        </div>

                        {filtered.length === 0 ? (
                            <AdminTableEmpty filtered title="未找到匹配的平台" description="请更换关键词或重置状态筛选。" />
                        ) : (
                            <div className="admin-media-parse-platform-grid">
                                {filtered.map((platform) => {
                                    const rule = settings.rules.find((r) => r.id === platform.id);
                                    if (!rule) return null;
                                    return (
                                        <div className="admin-media-parse-platform-card" key={platform.id}>
                                            <img alt="" width="28" height="28" className="size-7 rounded-md" src={platformIcon(platform.id)} />
                                            <strong className="min-w-16 flex-1 truncate text-[13px] font-medium">{platform.name}</strong>
                                            <Select size="small" style={{ width: 92 }} value={rule.state} aria-label={`${platform.name}状态`} disabled={!!busy} options={states} onChange={(value) => ruleChange(platform.id, { state: value })} />
                                            <Checkbox checked={rule.featured} disabled={!!busy} onChange={(e) => ruleChange(platform.id, { featured: e.target.checked })}>
                                                热门
                                            </Checkbox>
                                            <InputNumber
                                                size="small"
                                                aria-label={`${platform.name}排序`}
                                                disabled={!!busy}
                                                style={{ width: 68 }}
                                                value={rule.sort}
                                                min={0}
                                                max={9999}
                                                precision={0}
                                                onChange={(value) => ruleChange(platform.id, { sort: value ?? 0 })}
                                            />
                                        </div>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                </SettingsSectionCard>
            ) : null}

            {/* 3. 解析记录：统一 AdminStatTile + AdminDataTable */}
            {tab === "logs" ? <ParseLogs platforms={initial.platforms.map((p) => p.name)} /> : null}
        </div>
    );
}

function ParseLogs({ platforms }: { platforms: string[] }) {
    const userId = useUserStore((s) => s.user?.id);
    const [userInput, setUserInput] = useState("");
    const [filters, setFilters] = useState({ page: 1, user: "", platform: "", status: "" });
    const logs = useQuery({ queryKey: ["admin-media-parse-history", userId, filters], queryFn: ({ signal }) => getParseHistory(filters, signal), retry: false });
    const data = logs.data;
    const hasFilters = Boolean(filters.user || filters.platform || filters.status);

    const columns: ColumnsType<ParseHistoryEntry> = [
        {
            title: "解析时间",
            dataIndex: "createdAt",
            width: 168,
            render: (value: string) => <span className="text-xs tabular-nums text-[var(--admin-text-secondary)]">{new Date(value).toLocaleString()}</span>,
        },
        {
            title: "用户",
            dataIndex: "username",
            width: 180,
            render: (_, log) => <AdminRecordCell primary={log.username || "—"} secondary={log.userId} />,
        },
        {
            title: "平台",
            dataIndex: "platform",
            width: 120,
            align: "center",
            render: (value: string) => <AdminFieldTag>{value}</AdminFieldTag>,
        },
        {
            title: "解析内容",
            dataIndex: "media",
            ellipsis: true,
            render: (value: string) => value || "—",
        },
        {
            title: "结果",
            dataIndex: "status",
            width: 100,
            align: "center",
            render: (status: ParseHistoryEntry["status"]) => {
                const meta = logStatusMeta[status] ?? { label: status, tone: "neutral" as const };
                return <AdminStatusBadge label={meta.label} tone={meta.tone} />;
            },
        },
        {
            title: "积分",
            dataIndex: "chargedMicrocredits",
            width: 90,
            align: "center",
            render: (val: number) => <span className="tabular-nums">{parseCredits(val)}</span>,
        },
        {
            title: "耗时",
            dataIndex: "elapsedMs",
            width: 90,
            align: "center",
            render: (val: number) => <span className="tabular-nums text-[var(--admin-text-muted)]">{val} ms</span>,
        },
        {
            title: "失败原因",
            dataIndex: "failure",
            width: 200,
            ellipsis: true,
            render: (value: string) => <span className="text-xs text-[var(--admin-text-muted)]">{value || "—"}</span>,
        },
    ];

    return (
        <div className="flex flex-col gap-3">
            {data ? (
                <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                    <AdminStatTile label="今日解析" value={data.today} />
                    <AdminStatTile label="成功次数" value={data.succeeded} />
                    <AdminStatTile label="成功率" value={data.today ? `${((data.succeeded / data.today) * 100).toFixed(1)}%` : "—"} />
                    <AdminStatTile label="消耗积分" value={parseCredits(data.credits)} />
                </div>
            ) : null}

            <AdminDataTable
                toolbar={
                    <Input
                        style={{ width: 220 }}
                        prefix={<Search className="size-3.5 text-[var(--admin-text-muted)]" />}
                        placeholder="用户名或用户 ID（回车搜索）"
                        allowClear
                        value={userInput}
                        onChange={(e) => {
                            const next = e.target.value;
                            setUserInput(next);
                            if (!next) setFilters((prev) => ({ ...prev, user: "", page: 1 }));
                        }}
                        onPressEnter={() => setFilters((prev) => ({ ...prev, user: userInput.trim(), page: 1 }))}
                    />
                }
                toolbarFilters={
                    <>
                        <Select
                            showSearch
                            aria-label="筛选平台"
                            value={filters.platform}
                            style={{ width: 140 }}
                            onChange={(platform) => setFilters((prev) => ({ ...prev, page: 1, platform }))}
                            options={[{ value: "", label: "全部平台" }, ...platforms.map((value) => ({ label: value, value }))]}
                        />
                        <Select
                            aria-label="筛选结果"
                            value={filters.status}
                            style={{ width: 120 }}
                            onChange={(status) => setFilters((prev) => ({ ...prev, page: 1, status }))}
                            options={[
                                { label: "全部结果", value: "" },
                                { label: "成功", value: "success" },
                                { label: "处理中", value: "pending" },
                                { label: "失败", value: "failed" },
                            ]}
                        />
                    </>
                }
                toolbarActive={hasFilters}
                onReset={() => {
                    setUserInput("");
                    setFilters({ page: 1, user: "", platform: "", status: "" });
                }}
                trailing={
                    <Button icon={<RefreshCw className="size-3.5" />} loading={logs.isFetching} onClick={() => void logs.refetch()}>
                        刷新
                    </Button>
                }
                table={{
                    className: "app-data-table",
                    rowKey: "id",
                    loading: logs.isLoading,
                    pagination: false,
                    columns,
                    dataSource: data?.items ?? [],
                    scroll: { x: 960 },
                }}
                empty={logs.isError ? <AdminTableEmpty title="解析记录加载失败" description={logs.error.message} /> : <AdminTableEmpty filtered={hasFilters} title="暂无解析记录" />}
                footer={data && data.total > 20 ? <PaginationBar current={filters.page} pageSize={20} total={data.total} onChange={(page) => setFilters((prev) => ({ ...prev, page }))} /> : undefined}
            />
        </div>
    );
}
