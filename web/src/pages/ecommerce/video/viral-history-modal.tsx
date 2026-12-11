import { ArrowUpRight, Clapperboard, FolderOpen, Trash2, X } from "lucide-react";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { resourceFileUrl, resourceVariantUrl } from "@/services/api/resources";
import type { VideoReplicationProjectSummary } from "@/services/api/video-replication";

/** 封面：先用项目里的商品图，图片加载失败或没有图片时退到成片画面（取第 1 秒，避开开头黑场）。 */
function ViralCover({ item }: { item: VideoReplicationProjectSummary }) {
    const [imageFailed, setImageFailed] = useState(false);
    const [videoFailed, setVideoFailed] = useState(false);
    if (item.coverResourceId && !imageFailed) {
        return <img src={resourceVariantUrl(item.coverResourceId, "thumbnail")} alt={`${item.title}封面`} loading="lazy" decoding="async" onError={() => setImageFailed(true)} />;
    }
    if (item.coverVideoResourceId && !videoFailed) {
        return <video src={`${resourceFileUrl(item.coverVideoResourceId)}#t=1`} muted playsInline preload="metadata" aria-label={`${item.title}封面`} onError={() => setVideoFailed(true)} />;
    }
    return (
        <span className="vp-history-cover-empty">
            <Clapperboard size={26} strokeWidth={1.5} aria-hidden />
            <span>{item.title}</span>
        </span>
    );
}

export function ViralHistoryModal({
    open,
    projects,
    loading,
    error,
    activeId,
    busy,
    onClose,
    onOpen,
    onDelete,
}: {
    open: boolean;
    projects: VideoReplicationProjectSummary[];
    loading: boolean;
    error: string;
    activeId?: string;
    busy: boolean;
    onClose: () => void;
    onOpen: (item: VideoReplicationProjectSummary) => void;
    onDelete: (item: VideoReplicationProjectSummary) => void;
}) {
    return (
        <AppModal
            flush
            open={open}
            onCancel={onClose}
            footer={null}
            title={null}
            closable={false}
            centered
            width="min(1120px, calc(100vw - 32px))"
            rootClassName="ecommerce-history-root"
            className="ecommerce-history-modal"
            transitionName="ecommerce-history-motion"
            maskTransitionName="ecommerce-history-mask"
            aria-label="历史项目"
        >
            <section className="ecommerce-history" aria-label="我的视频策划">
                <header className="ecommerce-history-heading">
                    <div className="ecommerce-history-emblem">
                        <FolderOpen size={23} strokeWidth={1.55} />
                    </div>
                    <div className="ecommerce-history-heading-copy">
                        <span>COMMERCE / VIDEO PLANS</span>
                        <h2>我的视频策划</h2>
                        <p>选择一个策划，继续上次的创作。</p>
                    </div>
                    <button type="button" className="ecommerce-history-close" aria-label="关闭历史项目" onClick={onClose}>
                        <X size={19} />
                    </button>
                </header>
                <div className="ecommerce-history-controls">
                    <div className="ecommerce-history-actions">
                        <span className="ecommerce-history-count">
                            <strong>{projects.length}</strong> 个策划
                        </span>
                    </div>
                </div>
                <div className="ecommerce-history-scroll" data-canvas-wheel-scroll>
                    {loading ? (
                        <div className="ecommerce-history-message" role="status">
                            <span className="ecommerce-history-loader" />
                            正在加载历史项目…
                        </div>
                    ) : error ? (
                        <div className="ecommerce-history-message" role="alert">
                            <strong>项目加载失败</strong>
                            <span>{error}</span>
                        </div>
                    ) : projects.length ? (
                        <div className="ecommerce-history-list">
                            {projects.map((item, index) => {
                                const date = new Date(item.updatedAt);
                                const updated = Number.isNaN(date.getTime()) ? "" : date.toLocaleDateString("zh-CN", { month: "2-digit", day: "2-digit" });
                                const active = activeId === item.id;
                                return (
                                    <div className="ecommerce-project-tile" key={item.id}>
                                        <button
                                            type="button"
                                            className="ecommerce-project-card"
                                            style={{ animationDelay: `${Math.min(index, 11) * 32}ms` }}
                                            aria-current={active ? "true" : undefined}
                                            aria-label={`打开策划：${item.title}`}
                                            disabled={busy || active}
                                            onClick={() => onOpen(item)}
                                        >
                                            <span className="ecommerce-project-cover vp-history-cover">
                                                <ViralCover item={item} />
                                            </span>
                                            <span className="ecommerce-project-card-body">
                                                <span className="ecommerce-project-title" title={item.title}>
                                                    {item.title.replace(/^爆款策划\s*·\s*/, "") || item.title}
                                                </span>
                                                <span className="ecommerce-project-meta">
                                                    <span className="ecommerce-project-status">{item.status === "analyzing" ? "进行中" : item.status === "failed" ? "待处理" : active ? "当前项目" : "已保存"}</span>
                                                    {updated ? <time dateTime={item.updatedAt}>{updated}</time> : null}
                                                </span>
                                            </span>
                                            <ArrowUpRight className="ecommerce-project-open-icon" size={17} aria-hidden="true" />
                                        </button>
                                        <button type="button" className="ecommerce-project-delete" aria-label={`删除策划：${item.title}`} title="删除项目" disabled={busy || item.status === "analyzing"} onClick={() => onDelete(item)}>
                                            <Trash2 size={15} strokeWidth={1.8} />
                                        </button>
                                    </div>
                                );
                            })}
                        </div>
                    ) : (
                        <div className="ecommerce-history-message">
                            <FolderOpen size={32} strokeWidth={1.3} />
                            <strong>还没有历史策划</strong>
                            <span>开始策划后，项目会显示在这里。</span>
                        </div>
                    )}
                </div>
            </section>
        </AppModal>
    );
}
