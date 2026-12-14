import { useState, useEffect, useRef } from "react";
import { Link, useSearchParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Search, ChartNoAxesColumnIncreasing, ShoppingBag, Flame, ImageOff } from "lucide-react";
import { boards, subjects, hotApi, type HotVideo } from "@/services/api/douyin";
import "./shop-hot.css";

import { HotDetail } from "./hot-detail";
import { HotFilters, hotResults } from "./hot-filters";
import "./hot-center.css";
function date(v: number | null) {
    return v ? new Date(v * 1000).toLocaleString("zh-CN", { hour12: false }) : "暂无时间";
}
function count(v: number | null) {
    return v == null ? "—" : v.toLocaleString("zh-CN", { notation: "compact", maximumFractionDigits: 1 });
}
function Picture({ src, avatar = false }: { src: string; avatar?: boolean }) {
    const [failed, setFailed] = useState("");
    return (
        <span className={avatar ? "dy-avatar" : "dy-cover"}>
            {src && failed !== src ? <img referrerPolicy="no-referrer" loading="lazy" alt={avatar ? "作者头像" : "视频封面"} src={src} onError={() => setFailed(src)} /> : <ImageOff size={avatar ? 14 : 24} />}
        </span>
    );
}
function Info({ v }: { v: HotVideo }) {
    return (
        <div className="dy-info">
            <h3 title={v.item_title}>{v.item_title || "未提供标题"}</h3>
            <div className="dy-line">
                <Picture src={v.avatar_url} avatar />
                <span>{v.nick_name || "未知作者"}</span>
                <small>{count(v.fans_cnt)} 粉丝</small>
            </div>
            <dl>
                {[
                    ["播放", count(v.play_cnt)],
                    ["点赞", count(v.like_cnt)],
                    ["点赞率", v.like_rate == null ? "—" : (v.like_rate * 100).toFixed(2) + "%"],
                ].map(([name, value]) => (
                    <div key={name}>
                        <dt>{name}</dt>
                        <dd>{value}</dd>
                    </div>
                ))}
            </dl>
            <small>{date(v.publish_time)} 发布</small>
        </div>
    );
}
export default function ShopHot() {
    const [params, set] = useSearchParams();
    const board = Number(params.get("board")) || 1006,
        commerce = board >= 1006,
        id = params.get("id") || "",
        q = params.get("q") || "";
    const source = Number(params.get("source")) || board;
    const [query, setQuery] = useState(q.trim());
    useEffect(() => {
        const t = setTimeout(() => setQuery(q.trim()), 220);
        return () => clearTimeout(t);
    }, [q]);
    const codes =
        commerce && board !== 1009
            ? Object.keys(subjects)
                  .filter((k) => params.getAll("cat").includes(subjects[Number(k)]))
                  .join(",")
            : "";
    const library = !!(query || codes);
    function href(change: Record<string, string>) {
        const next = new URLSearchParams(params);
        for (const [k, v] of Object.entries(change)) {
            if (v) next.set(k, v);
            else next.delete(k);
        }
        return "?" + next.toString();
    }
    function filter(change: Record<string, string>) {
        set(href({ page: "", ...change }), { replace: true });
    }
    const list = useQuery({ queryKey: ["douyin", board, query, codes], queryFn: ({ signal }) => (library ? hotApi.library(query, codes, signal) : hotApi.list(board, signal)), enabled: !id, retry: false, staleTime: 30000 });
    const filtered = hotResults(list.data?.items || [], params);
    const key = params.toString();
    const [slice, setSlice] = useState({ key, size: 24 });
    const size = slice.key === key ? slice.size : 24;
    const visible = filtered.slice(0, size);
    const marker = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const el = marker.current;
        if (!el) return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries[0]?.isIntersecting) setSlice({ key, size: size + 24 });
            },
            { rootMargin: "0px 0px 640px" },
        );
        observer.observe(el);
        return () => observer.disconnect();
    }, [key, size, filtered.length, list.isFetching, query]);
    function select(cats: string[]) {
        const next = new URLSearchParams(params);
        next.delete("page");
        next.delete("cat");
        for (const name of cats) next.append("cat", name);
        set(next, { replace: true });
    }
    const detail = useQuery({ queryKey: ["douyin-detail", source, id], queryFn: ({ signal }) => hotApi.detail(source, id, signal), enabled: !!id, retry: false });
    const current = id ? detail : list,
        v = detail.data?.item;
    return (
        <div className="sp-page" key={id || "list"}>
            <main className="dy">
                {id ? (
                    <Link className="dy-back" to={href({ id: "", source: "" })}>
                        <ArrowLeft size={16} /> 返回{library ? "搜索与筛选结果" : boards[board] + "榜"}
                    </Link>
                ) : (
                    <>
                        <header>
                            <div>
                                <h1>
                                    <ChartNoAxesColumnIncreasing />
                                    抖音爆款视频中心
                                </h1>
                                <small>SandBase 榜单快照 {list.data?.collected ? " · " + date(list.data.collected) + " 采集" : ""}</small>
                            </div>
                            <label className="dy-search">
                                <Search size={17} />
                                <input type="search" maxLength={80} value={q} placeholder="全库搜索商品、话题或作者" onChange={(e) => filter({ q: e.target.value, cat: "" })} />
                            </label>
                        </header>
                        <div className="dh-box">
                            <nav aria-label="视频榜单">
                                <button aria-pressed={commerce && !query} onClick={() => (!commerce || query) && filter({ board: "1006", cat: "", q: "" })}>
                                    <ShoppingBag size={16} />
                                    带货视频榜
                                </button>
                                <button aria-pressed={!commerce && !query} onClick={() => (commerce || query) && filter({ board: "1001", cat: "", q: "" })}>
                                    <Flame size={16} />
                                    热门视频榜
                                </button>
                            </nav>
                            <div className="dh-row">
                                <strong>榜单类型</strong>
                                <div className="dh-pills">
                                    {Object.entries(boards)
                                        .filter(([code]) => Number(code) < 1100 && Number(code) >= 1006 === commerce)
                                        .map(([code, name]) => (
                                            <button key={code} aria-pressed={!library && board === Number(code)} onClick={() => filter({ board: code, cat: "", q: "" })}>
                                                {name}
                                            </button>
                                        ))}
                                </div>
                            </div>
                            <HotFilters params={params} change={filter} select={select} reset={() => set({ board: String(board) }, { replace: true })} total={filtered.length} board={board} />
                        </div>
                    </>
                )}
                {current.isPending || (!id && q.trim() !== query) ? (
                    <div role="status" className="dy-state">
                        正在读取榜单…
                    </div>
                ) : current.isError ? (
                    <div className="dy-state" role="alert">
                        {current.error.message} <button onClick={() => void current.refetch()}>重试</button>
                    </div>
                ) : id && v && detail.data ? (
                    <HotDetail key={id} {...detail.data} />
                ) : (
                    list.data && (
                        <>
                            {!visible.length ? (
                                <div className="dy-state">{library || list.data.collected ? "没有匹配的视频，请调整筛选条件" : "当前榜单尚未采集，请联系管理员同步"}</div>
                            ) : (
                                <div className="dy-grid">
                                    {visible.map((item) => (
                                        <Link key={item.item_id} to={href({ id: item.item_id, source: String(item.board) })} className="dy-card">
                                            <div className="dy-art">
                                                <Picture src={item.item_cover_url} />
                                                <b>#{item.rank}</b>
                                                <span>{boards[item.board]}</span>
                                                {item.playable && item.item_duration > 0 && (
                                                    <em>
                                                        ▶ {Math.floor(item.item_duration / 60000)}:{String(Math.floor(item.item_duration / 1000) % 60).padStart(2, "0")}
                                                    </em>
                                                )}
                                            </div>
                                            <Info v={item} />
                                        </Link>
                                    ))}
                                </div>
                            )}
                            {size < filtered.length && <div ref={marker} className="dy-marker" aria-hidden="true" />}
                        </>
                    )
                )}
            </main>
        </div>
    );
}
