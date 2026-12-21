import { App, Button, Checkbox, Input, InputNumber, Pagination, Select, Spin, Switch, Tabs } from "antd";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { getParserAdmin, getParseHistory, mediaParseQuery, saveParserAdmin, testParserConnection, type ParseSettings, type ParserAdmin, type PlatformRule } from "@/services/api/media-parse";
import { matchPlatform, platformIcon, parseCredits } from "@/lib/media-parse";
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
const section = "grid gap-4 rounded-xl border border-border p-4 sm:p-5";
const row = "flex flex-wrap items-center gap-3";
const logStatus = { pending: "处理中", success: "成功", failed: "失败" };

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
    if (!data) return <Spin />;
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
    const [tab, setTab] = useState("connection");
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
    const filtered = initial.platforms.filter((p) => matchPlatform(p, filter));
    return (
        <div className="grid min-w-0 max-w-6xl gap-4 pb-6">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <Tabs
                    activeKey={tab}
                    onChange={setTab}
                    items={[
                        { key: "connection", label: "接入与计费" },
                        { key: "platforms", label: "平台管理 (" + initial.platforms.length + ")" },
                        { key: "logs", label: "解析记录" },
                    ]}
                />
                <div className={row}>
                    {pending && <span className="text-xs text-muted-foreground">有未保存的修改</span>}
                    <Button type="primary" disabled={busy !== null || !!incomplete.length} loading={busy === "save"} onClick={() => void execute("save")}>
                        保存设置
                    </Button>
                </div>
            </div>
            <fieldset disabled={!!busy} className="grid min-w-0 gap-4 border-0 p-0" style={{ display: tab === "connection" ? "grid" : "none" }}>
                <section className={section}>
                    <div className={row}>
                        <label className={row}>
                            <Switch checked={settings.enabled} onChange={(enabled) => update({ enabled })} />
                            启用素材解析
                        </label>
                        <label className={row}>
                            <Switch checked={settings.home} onChange={(home) => update({ home })} />
                            首页显示入口
                        </label>
                        {settings.enabled && !pending && (
                            <Link to="/toolbox/media-parse" className="text-primary">
                                打开工具
                            </Link>
                        )}
                    </div>
                    <div className="text-sm text-muted-foreground">填写 media-parser 服务地址，系统使用 /api/v1/parse。文件由用户设备从来源平台下载，不写入素材库。</div>
                    <div className={row}>
                        <label htmlFor="media-parser-endpoint">API 地址</label>
                        <Input id="media-parser-endpoint" className="min-w-40 flex-1" value={settings.endpoint} placeholder="https://parser.example.com" maxLength={2048} onChange={(e) => update({ endpoint: e.target.value })} />
                        <Button loading={busy === "test"} disabled={!settings.endpoint || !!busy} onClick={() => void execute("test")}>
                            测试连接
                        </Button>
                    </div>
                    <div className={row}>
                        <label htmlFor="media-parser-key">API Key</label>
                        <Input.Password
                            id="media-parser-key"
                            className="min-w-40 flex-1"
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
                        {stored && (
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
                        )}
                    </div>
                    <p className="text-xs text-muted-foreground">内网服务需将主机名加入 CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS。测试连接仅检查服务状态。</p>
                </section>
                <section className={section}>
                    <h3 className="font-semibold">积分设置</h3>
                    <div className={row}>
                        <label className={row}>
                            <Switch checked={settings.billing} onChange={(billing) => update({ billing })} />
                            按次收费
                        </label>
                        <label className={row}>
                            单次解析价格
                            <InputNumber
                                min={0}
                                max={1000000}
                                precision={6}
                                step={0.1}
                                disabled={!settings.billing}
                                value={incomplete.includes("priceMicrocredits") ? null : settings.priceMicrocredits / 1000000}
                                onChange={(v) => numeric("priceMicrocredits", v == null ? null : Math.round(v * 1000000))}
                            />
                            积分
                        </label>
                    </div>
                    <p className="text-sm text-muted-foreground">
                        {!initial.creditsEnabled
                            ? "全局积分开关已关闭，当前免费。"
                            : settings.billing && settings.priceMicrocredits
                              ? "每次解析成功收取 " + parseCredits(settings.priceMicrocredits) + " 积分。失败或只有试听片段时退回预留积分。"
                              : "当前免费。"}
                    </p>
                </section>
                <section className={section}>
                    <h3 className="font-semibold">使用限制</h3>
                    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                        {limits.map(([id, label, min, max]) => (
                            <label key={id} className="grid gap-2 text-sm">
                                {label}
                                <InputNumber className="w-full" value={incomplete.includes(id) ? null : settings[id]} min={min} max={max} precision={0} onChange={(v) => numeric(id, v)} />
                            </label>
                        ))}
                    </div>
                    <p className="text-xs text-muted-foreground">每日按服务器时间统计已受理请求，包含解析失败的请求。</p>
                </section>
            </fieldset>
            {tab === "platforms" && (
                <section className={section}>
                    <div className={row}>
                        <Input.Search className="max-w-xs" placeholder="搜索平台名称" allowClear value={filter} onChange={(e) => setFilter(e.target.value)} />
                        <Select aria-label="筛选开放状态" value={state} onChange={setState} options={[{ value: "", label: "全部状态" }, ...states]} />
                    </div>
                    <p className="text-sm text-muted-foreground">数字越小越靠前。默认展示前 8 个开放的热门平台。维护中的平台会显示提示，关闭的平台会隐藏。</p>
                    <div className="grid gap-2 xl:grid-cols-2">
                        {filtered.map((platform) => {
                            const rule = settings.rules.find((r) => r.id === platform.id);
                            if (!rule || (state && rule.state !== state)) return null;
                            return (
                                <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-3" key={platform.id}>
                                    <img alt="" width="30" height="30" className="size-8 rounded-lg" src={platformIcon(platform.id)} />
                                    <strong className="min-w-20 flex-1 text-sm">{platform.name}</strong>
                                    <Select value={rule.state} aria-label={platform.name + "状态"} disabled={!!busy} options={states} onChange={(value) => ruleChange(platform.id, { state: value })} />
                                    <Checkbox checked={rule.featured} disabled={!!busy} onChange={(e) => ruleChange(platform.id, { featured: e.target.checked })}>
                                        热门
                                    </Checkbox>
                                    <label className="flex items-center gap-1 text-xs">
                                        排序
                                        <InputNumber aria-label={platform.name + "排序"} disabled={!!busy} className="w-20" value={rule.sort} min={0} max={9999} precision={0} onChange={(value) => ruleChange(platform.id, { sort: value ?? 0 })} />
                                    </label>
                                </div>
                            );
                        })}
                    </div>
                    {!filtered.some((p) => !state || settings.rules.some((r) => r.id === p.id && r.state === state)) && <p>未找到匹配的平台</p>}
                </section>
            )}
            {tab === "logs" && <ParseLogs platforms={initial.platforms.map((p) => p.name)} />}
        </div>
    );
}
function ParseLogs({ platforms }: { platforms: string[] }) {
    const userId = useUserStore((s) => s.user?.id);
    const [filters, setFilters] = useState({ page: 1, user: "", platform: "", status: "" });
    const logs = useQuery({ queryKey: ["admin-media-parse-history", userId, filters], queryFn: ({ signal }) => getParseHistory(filters, signal), retry: false });
    const data = logs.data;
    return (
        <section className={section}>
            {data && (
                <div className="grid gap-4 sm:grid-cols-4">
                    {[
                        ["今日解析", data.today],
                        ["成功", data.succeeded],
                        ["成功率", data.today ? ((data.succeeded / data.today) * 100).toFixed(1) + "%" : "—"],
                        ["消耗积分", parseCredits(data.credits)],
                    ].map(([label, value]) => (
                        <div className="grid gap-1 rounded-xl bg-muted p-4" key={label}>
                            <span className="text-sm text-muted-foreground">{label}</span>
                            <strong className="text-xl tabular-nums">{value}</strong>
                        </div>
                    ))}
                </div>
            )}
            <div className={row}>
                <Input.Search className="max-w-64" placeholder="用户名或用户 ID" allowClear onSearch={(user) => setFilters({ ...filters, user, page: 1 })} />
                <Select
                    showSearch
                    aria-label="筛选平台"
                    value={filters.platform}
                    className="w-36"
                    onChange={(platform) => setFilters({ ...filters, page: 1, platform })}
                    options={[{ value: "", label: "全部平台" }, ...platforms.map((value) => ({ label: value, value }))]}
                />
                <Select
                    aria-label="筛选结果"
                    value={filters.status}
                    onChange={(status) => setFilters({ ...filters, page: 1, status })}
                    options={[{ label: "全部结果", value: "" }, ...Object.entries(logStatus).map(([value, label]) => ({ label, value }))]}
                />
                <Button loading={logs.isFetching} onClick={() => void logs.refetch()}>
                    刷新
                </Button>
            </div>
            {logs.isLoading ? (
                <Spin />
            ) : logs.isError ? (
                <p role="alert">{logs.error.message}</p>
            ) : !data?.items?.length ? (
                <p>暂无解析记录</p>
            ) : (
                <>
                    <div className="overflow-x-auto">
                        <table className="w-full min-w-[850px] text-left text-sm">
                            <thead>
                                <tr>
                                    {["解析时间", "用户", "平台", "内容", "结果", "积分", "耗时", "失败原因"].map((name) => (
                                        <th key={name} className="px-2 py-3">
                                            {name}
                                        </th>
                                    ))}
                                </tr>
                            </thead>
                            <tbody>
                                {data.items.map((log) => (
                                    <tr key={log.id} className="border-t border-border">
                                        {[
                                            new Date(log.createdAt).toLocaleString(),
                                            <div key="user">
                                                {log.username}
                                                <div className="text-xs text-muted-foreground">{log.userId}</div>
                                            </div>,
                                            log.platform,
                                            log.media || "—",
                                            logStatus[log.status],
                                            parseCredits(log.chargedMicrocredits),
                                            log.elapsedMs + " ms",
                                            log.failure || "—",
                                        ].map((val, i) => (
                                            <td key={i} className="px-2 py-3">
                                                {val}
                                            </td>
                                        ))}
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                    <Pagination current={filters.page} total={data.total} pageSize={20} showSizeChanger={false} onChange={(page) => setFilters({ ...filters, page })} />
                </>
            )}
        </section>
    );
}
