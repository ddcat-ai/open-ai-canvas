import { HotChoice } from "./hot-controls";
import { Clock3 } from "lucide-react";
import { useState, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { HotStudio, HotPlayer } from "./hot-studio";
import { ArrowUpRight, Clapperboard, Sparkles, ChartSpline } from "lucide-react";
import { LineChart, Line, XAxis, YAxis, Tooltip, ResponsiveContainer, CartesianGrid } from "recharts";
import { boards, hotApi, type HotVideo, type HotPoint } from "@/services/api/douyin";

const metrics = { plays: "播放量", likes: "点赞数", rate: "点赞率", fans: "作者粉丝" };
const format = (n: number | null, rate = false) => (n == null ? "—" : rate ? (100 * n).toFixed(2) + "%" : n.toLocaleString("zh-CN"));
const when = (s: number, full = false) => new Date(s * 1000).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", month: "2-digit", day: "2-digit", ...(full ? { hour: "2-digit", minute: "2-digit", hour12: false } : {}) });
function Trends({ points, v }: { points: HotPoint[]; v: HotVideo }) {
    const trend = useQuery({ queryKey: ["hot-trend", v.item_id], queryFn: ({ signal }) => hotApi.trend(v, signal), retry: false, staleTime: 86400000 });

    const [period, setPeriod] = useState(7),
        [hour, setHour] = useState(true),
        [metric, setMetric] = useState<keyof typeof metrics>("likes");
    const history = metric === "likes" && trend.data?.length ? trend.data.map((p) => ({ ...p, plays: null, rate: null, fans: null })) : null;
    const series = history || points;
    const end = series.at(-1)?.at || Math.floor(Date.now() / 1000);
    const start = end - period * 86400;
    const groups = new Map<number, HotPoint>(),
        step = hour ? 3600 : 86400;
    for (const point of series) {
        if (point.at >= start && point.at <= end && point[metric] != null) groups.set(Math.floor((point.at + 28800) / step), point);
    }
    const data = [...groups.values()];
    return (
        <section className="dy-panel dh-trends">
            <div className="dh-bar">
                <h2>
                    <ChartSpline size={19} />
                    基础分析
                </h2>
                <div className="dh-pills">
                    <HotChoice name="趋势粒度" icon={Clock3} value={hour ? 0 : 1} choices={["按小时", "按天"]} onChange={(n) => setHour(n === 0)} />
                    {[1, 3, 7, 30, 90].map((n) => (
                        <button key={n} aria-pressed={period === n} onClick={() => setPeriod(n)}>
                            {n === 1 ? "24小时" : n + "天"}
                        </button>
                    ))}
                </div>
            </div>
            <div className="dh-bar">
                <div className="dh-pills">
                    {(Object.keys(metrics) as (keyof typeof metrics)[]).map((k) => (
                        <button key={k} aria-pressed={metric === k} onClick={() => setMetric(k)}>
                            {metrics[k]}
                        </button>
                    ))}
                </div>
                <small>
                    {history ? "点赞趋势 · " : "采集记录 · "}
                    {when(start, true)} 至 {when(end, true)}
                </small>
            </div>
            {trend.isPending && metric === "likes" ? (
                <div className="hs-load" role="status">
                    正在加载小时趋势…
                </div>
            ) : data.length ? (
                <div className="dh-chart">
                    <ResponsiveContainer width="100%" height="100%">
                        <LineChart data={data} margin={{ top: 14, right: 27, bottom: 6, left: 2 }}>
                            <CartesianGrid stroke="var(--ms-border)" strokeDasharray="4 5" vertical={false} />
                            <XAxis dataKey="at" type="number" domain={[start, end]} tickFormatter={(v) => when(v, period <= 3 && hour)} minTickGap={36} stroke="var(--ms-muted)" tickLine={false} tick={{ fontSize: 11 }} />
                            <YAxis
                                width={64}
                                tickFormatter={(v) => (metric === "rate" ? (v * 100).toFixed(1) + "%" : v.toLocaleString("zh-CN", { notation: "compact" }))}
                                tick={{ fontSize: 11 }}
                                stroke="var(--ms-muted)"
                                axisLine={false}
                                tickLine={false}
                            />
                            <Tooltip
                                labelFormatter={(v) => when(Number(v), true)}
                                formatter={(v) => [format(Number(v), metric === "rate"), metrics[metric]]}
                                contentStyle={{ background: "var(--ms-surface)", border: "1px solid var(--ms-border)", borderRadius: 10 }}
                            />
                            <Line dataKey={metric} type="linear" stroke="var(--ms-accent-strong)" strokeWidth={2.5} dot={data.length > 32 ? false : { r: 3, fill: "var(--ms-surface)" }} activeDot={{ r: 5 }} isAnimationActive={false} />
                        </LineChart>
                    </ResponsiveContainer>
                </div>
            ) : (
                <div className="dy-state">所选时段暂无采集记录</div>
            )}
            <small>
                {metric === "likes" && trend.isError ? "小时数据暂不可用，显示站内采集记录。" : ""}
                {data.length === 1 ? "只有一个采样点，后续同步后可对比变化。" : "每个时段取最后一次实测值，未采集时段不补值。"} 北京时间 · {data.length} 个采样点
            </small>
        </section>
    );
}
export function HotDetail({ item: v, points }: { item: HotVideo; points: HotPoint[] }) {
    const [mode, setMode] = useState<"ai" | "remix" | null>(null);
    const player = useRef<HTMLVideoElement>(null);
    const link = "https://www.douyin.com/video/" + v.item_id;
    const open = (kind: "ai" | "remix") => {
        player.current?.pause();
        setMode(kind);
    };
    return (
        <div className="dy-detail">
            <aside className="dh-player">
                <HotPlayer v={v} player={player} />
            </aside>
            <div className="dh-right">
                <section className="dy-panel dh-info">
                    <div className="dh-bar">
                        <span className="dh-rank">
                            {boards[v.board]}榜 · 第 {v.rank} 名
                        </span>
                        <a href={link} target="_blank" rel="noreferrer">
                            抖音原作 <ArrowUpRight size={15} />
                        </a>
                    </div>
                    <h2>{v.item_title || "未提供标题"}</h2>
                    <div className="dh-author">
                        {v.avatar_url && <img src={v.avatar_url} referrerPolicy="no-referrer" alt="" />}
                        <b>{v.nick_name}</b>
                        <small>{v.publish_time ? new Date(v.publish_time * 1000).toLocaleString("zh-CN") + " 发布" : "发布时间未知"}</small>
                        <small>
                            {v.industry} {v.tag}
                        </small>
                    </div>
                    <div className="dh-metrics">
                        {[
                            ["播放量", format(v.play_cnt)],
                            ["点赞数", format(v.like_cnt)],
                            ["点赞率", format(v.like_rate, true)],
                            ["作者粉丝", format(v.fans_cnt)],
                        ].map(([k, n]) => (
                            <div key={k}>
                                <small>{k}</small>
                                <strong>{n}</strong>
                            </div>
                        ))}
                    </div>
                    <div className="dh-bar">
                        <small>{when(v.collected, true)} 采集 · 暂无评论、转发及成交数据</small>
                        <div className="dh-actions">
                            <button onClick={() => open("remix")}>
                                <Clapperboard size={16} />
                                爆款复刻
                            </button>
                            <button className="dy-action" onClick={() => open("ai")}>
                                <Sparkles size={16} />
                                AI 爆款解析
                            </button>
                        </div>
                    </div>
                </section>
                <HotStudio mode={mode} close={() => setMode(null)} v={v} />
                <Trends v={v} points={points?.length ? points : [{ at: v.collected, plays: v.play_cnt, likes: v.like_cnt, fans: v.fans_cnt, rate: v.like_rate }]} />
            </div>
        </div>
    );
}
