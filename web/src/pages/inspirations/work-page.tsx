import { useRef, useState } from "react";
import { App } from "antd";
import { useMutation, useQuery } from "@tanstack/react-query";
import { ArrowLeft, ChevronLeft, ChevronRight, Heart, Play, Share2, Workflow } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { getPlazaWork, remixPlazaWork, type PlazaWork } from "@/services/api/plaza";
import { FeedbackButton } from "@/components/feedback/topbar-feedback-button";
import { useInspirationStore } from "@/stores/use-inspiration-store";
import { useUserStore } from "@/stores/use-user-store";
import { usePublishedWorks, workFavoriteId, workPath } from "./published-works";
import "./work-page.css";

export default function PlazaWorkPage() {
    const { id = "" } = useParams();
    const detail = useQuery({ queryKey: ["plaza", "work", id], queryFn: ({ signal }) => getPlazaWork(id, signal), retry: false });
    if (!detail.data || detail.isError) {
        return (
            <main className="plaza-stage plaza-stage-status">
                <p role="status">{detail.isError ? detail.error.message : "正在打开作品…"}</p>
                <Link to="/create#creation-inspirations">返回灵感广场</Link>
            </main>
        );
    }
    return <WorkViewer key={id} work={detail.data} />;
}

function WorkViewer({ work }: { work: PlazaWork }) {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const { openAuth } = useAuthEntry();
    const user = useUserStore((state) => state.user);
    const favorite = useInspirationStore((state) => state.favorites.includes(workFavoriteId(work.id)));
    const toggleFavorite = useInspirationStore((state) => state.toggleFavorite);
    const [watching, setWatching] = useState(false);
    const [mediaError, setMediaError] = useState(false);
    const video = useRef<HTMLVideoElement>(null);
    const rail = useRef<HTMLDivElement>(null);
    const { data: works = [] } = usePublishedWorks();
    const remix = useMutation({
        mutationFn: () => remixPlazaWork(work.id),
        onSuccess: ({ projectId, focusNodeId }) => navigate(`/canvas/${encodeURIComponent(projectId)}${focusNodeId ? `?focusNode=${encodeURIComponent(focusNodeId)}` : ""}`),
        onError: (err) => message.error(err.message),
    });
    async function play() {
        setWatching(true);
        setMediaError(false);
        try {
            await video.current?.play();
        } catch {
            setMediaError(true);
        }
    }
    async function share() {
        try {
            await navigator.clipboard.writeText(window.location.href);
            message.success("作品链接已复制");
        } catch {
            message.error("复制失败，可以复制浏览器地址栏中的作品链接");
        }
    }
    const remixButton = work.remixEnabled && (
        <button type="button" className="plaza-remix" disabled={remix.isPending} onClick={() => (user ? remix.mutate() : openAuth({ next: workPath(work.id) }))}>
            <Workflow size={18} />
            {remix.isPending ? "正在创建画布…" : "一键同款"}
        </button>
    );
    return (
        <main className={`plaza-stage${watching ? " is-playing" : ""}`} aria-label={work.title}>
            {work.mediaType === "video" && <video ref={video} hidden={!watching} src={work.mediaUrl} poster={work.coverUrl} controls={watching} preload="none" playsInline onError={() => setMediaError(true)} />}
            {!watching && <img className={work.mediaType === "image" ? "plaza-artwork" : "plaza-poster"} src={work.mediaType === "image" ? work.mediaUrl : work.coverUrl} alt={work.title} onError={() => setMediaError(true)} />}
            {!watching && <div className="plaza-shade" aria-hidden="true" />}
            <header className="plaza-stage-header">
                <Link className="plaza-back" to="/create#creation-inspirations">
                    <ArrowLeft size={16} />
                    返回
                </Link>
                {!watching && <h1>{work.title}</h1>}
                {watching ? remixButton : work.description && <p>{work.description}</p>}
            </header>
            {mediaError && (
                <p role="alert" className="plaza-media-error">
                    作品媒体加载失败，请刷新页面后重试。
                </p>
            )}
            {!watching && (
                <div className="plaza-stage-bottom">
                    <div className="plaza-actions">
                        {work.mediaType === "video" && (
                            <button type="button" className="plaza-play" aria-label="播放成片" onClick={() => void play()}>
                                <Play size={20} fill="currentColor" />
                            </button>
                        )}
                        {remixButton}
                        <button type="button" aria-label={favorite ? "取消收藏" : "收藏作品"} aria-pressed={favorite} onClick={() => toggleFavorite(workFavoriteId(work.id))}>
                            <Heart size={18} fill={favorite ? "currentColor" : "none"} />
                        </button>
                        <button type="button" aria-label="复制作品链接" onClick={() => void share()}>
                            <Share2 size={18} />
                        </button>
                        <FeedbackButton />
                    </div>
                    {works.length > 1 && (
                        <nav className="plaza-rail" aria-label="切换作品">
                            <button type="button" aria-label="向左浏览作品" onClick={() => rail.current?.scrollBy({ left: -(rail.current.clientWidth * 0.7), behavior: "smooth" })}>
                                <ChevronLeft />
                            </button>
                            <div className="plaza-rail-items" ref={rail}>
                                {works.map((item) => (
                                    <Link key={item.id} to={workPath(item.id)} replace aria-current={item.id === work.id ? "page" : undefined}>
                                        <img src={item.coverUrl} alt="" loading="lazy" />
                                        <span>{item.title}</span>
                                    </Link>
                                ))}
                            </div>
                            <button type="button" aria-label="向右浏览作品" onClick={() => rail.current?.scrollBy({ left: rail.current.clientWidth * 0.7, behavior: "smooth" })}>
                                <ChevronRight />
                            </button>
                        </nav>
                    )}
                </div>
            )}
        </main>
    );
}
