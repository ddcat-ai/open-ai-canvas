import { useQuery } from "@tanstack/react-query";
import { Clapperboard, Heart } from "lucide-react";
import { listPlazaWorks, type PlazaWork } from "@/services/api/plaza";
import { formatDuration } from "@/lib/image-utils";

export const workPath = (id: string) => `/works/${encodeURIComponent(id)}`;
export const workFavoriteId = (id: string) => `plaza:${id}`;

export function usePublishedWorks(enabled = true) {
    return useQuery({ queryKey: ["plaza", "published"], queryFn: ({ signal }) => listPlazaWorks(signal), enabled });
}

export function PublishedWorkCard({ work, spotlight, favorite, onFavorite }: { work: PlazaWork; spotlight: boolean; favorite: boolean; onFavorite: () => void }) {
    const duration = work.durationMs && work.durationMs > 0 ? formatDuration(work.durationMs) : "";
    return (
        <article className={spotlight ? "inspiration-spotlight" : "inspiration-card is-landscape"}>
            <a className={spotlight ? "inspiration-spotlight-open" : "inspiration-card-open"} href={workPath(work.id)} target="_blank" rel="noopener noreferrer" aria-label={`在新标签页查看作品：${work.title}`}>
                {spotlight ? (
                    <>
                        <img src={work.coverUrl} alt="" />
                        <span className="inspiration-spotlight-copy">
                            <span className="inspiration-spotlight-kicker">精选作品</span>
                            <strong>{work.title}</strong>
                            {duration && <span>{duration}</span>}
                        </span>
                    </>
                ) : (
                    <>
                        <span className="inspiration-card-cover has-ratio" style={{ aspectRatio: "16 / 9" }}>
                            <img src={work.coverUrl} alt="" loading="lazy" />
                            {work.mediaType === "video" && (
                                <span className="inspiration-video-mark">
                                    <Clapperboard aria-label="视频" />
                                    {duration}
                                </span>
                            )}
                        </span>
                        <span className="inspiration-card-body">
                            <strong className="inspiration-card-title">{work.title}</strong>
                        </span>
                    </>
                )}
            </a>
            <div className={`inspiration-card-actions${favorite ? " is-visible" : ""}`}>
                <button type="button" className="inspiration-card-action" aria-pressed={favorite} aria-label={`${favorite ? "取消收藏" : "收藏"}：${work.title}`} onClick={onFavorite}>
                    <Heart size={15} fill={favorite ? "currentColor" : "none"} />
                </button>
            </div>
        </article>
    );
}

export function PublishedWorkCredits({ works }: { works: PlazaWork[] }) {
    return works.map((work) => (
        <p key={work.id}>
            <strong>{work.title}</strong>　{work.author} · {work.sourcePlatform}
            {work.sourceUrl && (
                <>
                    　
                    <a href={work.sourceUrl} target="_blank" rel="noopener noreferrer">
                        查看原作
                    </a>
                </>
            )}
            {work.originalCredits?.map((credit, index) => (
                <span key={index}>
                    　原作署名 {credit.author} · {credit.sourcePlatform}{" "}
                    {credit.sourceUrl && (
                        <a href={credit.sourceUrl} target="_blank" rel="noopener noreferrer">
                            查看原作
                        </a>
                    )}
                </span>
            ))}
        </p>
    ));
}
