import { useCallback, useEffect, useState } from "react";
import { App } from "antd";
import { Copy, Heart, LayoutGrid } from "lucide-react";

import { PaginationBar } from "@/components/layout/workspace-page";
import { WorkspaceErrorState, WorkspaceLoadingState, WorkspaceState } from "@/components/layout/workspace-state";
import { ListSearchInput } from "@/components/ui/base/list-search-input";
import { Select } from "@/components/ui/base/select";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { listPublicDiscoverCanvases, toggleDiscoverCanvasLike, type DiscoverCanvasItem, type DiscoverCanvasPage, type DiscoverSortKey } from "@/services/api/discover";
import { useUserStore } from "@/stores/use-user-store";
import { DiscoverPreviewModal } from "./discover-preview-modal";
import "./discover.css";

const SORT_OPTIONS: { label: string; value: DiscoverSortKey }[] = [
    { label: "推荐排序", value: "recommend" },
    { label: "最多复刻", value: "clones" },
    { label: "最多点赞", value: "likes" },
    { label: "最新发布", value: "latest" },
];

export function DiscoverHall() {
    const { message } = App.useApp();
    const { openAuth } = useAuthEntry();

    const [pageData, setPageData] = useState<DiscoverCanvasPage | null>(null);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const [category, setCategory] = useState("all");
    const [sort, setSort] = useState<DiscoverSortKey>("recommend");
    const [search, setSearch] = useState("");
    const debouncedSearch = useDebouncedValue(search, 250);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [reloadTick, setReloadTick] = useState(0);
    const [previewItem, setPreviewItem] = useState<DiscoverCanvasItem | null>(null);

    const load = useCallback(
        (signal?: AbortSignal) => {
            setLoading(true);
            setLoadError("");
            return listPublicDiscoverCanvases(
                {
                    page,
                    pageSize,
                    category,
                    q: debouncedSearch,
                    sort,
                },
                signal,
            )
                .then((data) => {
                    if (signal?.aborted) return;
                    setPageData(data);
                })
                .catch((error) => {
                    if (signal?.aborted) return;
                    setLoadError(error instanceof Error ? error.message : "加载发现广场失败");
                })
                .finally(() => {
                    if (!signal?.aborted) setLoading(false);
                });
        },
        [category, debouncedSearch, page, pageSize, sort],
    );

    useEffect(() => {
        const controller = new AbortController();
        void load(controller.signal);
        return () => controller.abort();
    }, [load, reloadTick]);

    const updateItemInPage = (next: DiscoverCanvasItem) => {
        setPageData((prev) =>
            prev
                ? {
                      ...prev,
                      items: prev.items.map((item) => (item.id === next.id ? next : item)),
                  }
                : prev,
        );
    };

    const handleCardLike = async (item: DiscoverCanvasItem) => {
        if (!useUserStore.getState().user) {
            openAuth({ preferDialog: true });
            return;
        }
        try {
            const res = await toggleDiscoverCanvasLike(item.id);
            updateItemInPage({ ...item, liked: res.liked, likeCount: res.likeCount });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "点赞失败");
        }
    };

    const categories = pageData?.categories || [];
    const items = pageData?.items || [];

    return (
        <section id="creation-discover" className="discover-hall" aria-labelledby="discover-hall-title">
            <header className="discover-hall-header">
                <div className="discover-hall-lead">
                    <h2 id="discover-hall-title">发现广场</h2>
                    <span className="discover-hall-subtitle">同行都在用的影视 / 电商画布模板 · 点击可只读预览并一键同款</span>
                </div>
                <div className="discover-hall-actions">
                    <ListSearchInput
                        placeholder="搜索画布标题或标签…"
                        aria-label="搜索发现画布"
                        value={search}
                        onValueChange={(value) => {
                            setSearch(value);
                            setPage(1);
                        }}
                        className="discover-hall-search"
                    />
                    <Select
                        options={SORT_OPTIONS}
                        value={sort}
                        onChange={(value) => {
                            setSort(value as DiscoverSortKey);
                            setPage(1);
                        }}
                        ariaLabel="发现广场排序"
                    />
                </div>
            </header>

            {categories.length > 0 ? (
                <div className="discover-hall-categories" role="tablist" aria-label="画布分类筛选">
                    <button
                        type="button"
                        role="tab"
                        aria-selected={category === "all"}
                        className={`discover-cat-chip${category === "all" ? " is-active" : ""}`}
                        onClick={() => {
                            setCategory("all");
                            setPage(1);
                        }}
                    >
                        全部
                    </button>
                    {categories.map((cat) => (
                        <button
                            key={cat.category}
                            type="button"
                            role="tab"
                            aria-selected={category === cat.category}
                            className={`discover-cat-chip${category === cat.category ? " is-active" : ""}`}
                            onClick={() => {
                                setCategory(cat.category);
                                setPage(1);
                            }}
                        >
                            {cat.category} ({cat.count})
                        </button>
                    ))}
                </div>
            ) : null}

            {loading && !pageData ? (
                <WorkspaceLoadingState label="正在加载发现广场…" />
            ) : loadError ? (
                <WorkspaceErrorState title="发现广场加载失败" description={loadError} onRetry={() => setReloadTick((tick) => tick + 1)} />
            ) : items.length === 0 ? (
                <WorkspaceState
                    icon="empty"
                    title={debouncedSearch || category !== "all" ? "没有匹配的画布模板" : "发现广场暂未上架画布"}
                    description={debouncedSearch || category !== "all" ? "试试切换分类或清空搜索词" : "管理员可在后台「发现画布管理」或画布内一键上架精选模板"}
                />
            ) : (
                <>
                    <div className="discover-hall-grid">
                        {items.map((item) => (
                            <article key={item.id} className="discover-card">
                                <button type="button" className="discover-card-cover-btn" onClick={() => setPreviewItem(item)} aria-label={`预览画布 ${item.title}`}>
                                    {item.coverUrl ? (
                                        <img src={item.coverUrl} alt={item.title} className="discover-card-cover" loading="lazy" />
                                    ) : (
                                        <div className="discover-card-fallback">
                                            <LayoutGrid className="size-7 opacity-45" />
                                            <span>{item.nodeCount} 个节点</span>
                                        </div>
                                    )}
                                    <div className="discover-card-top-badges">
                                        {item.category ? <span className="discover-card-badge">{item.category}</span> : <span />}
                                        <span className="discover-card-badge">{item.nodeCount} 节点</span>
                                    </div>
                                </button>
                                <div className="discover-card-overlay">
                                    <button type="button" className="discover-card-title-btn" onClick={() => setPreviewItem(item)} title={item.title}>
                                        {item.title}
                                    </button>
                                    <div className="discover-card-footer">
                                        <span className="discover-card-stats">
                                            <span className="inline-flex items-center gap-1" title="同款复刻次数">
                                                <Copy className="size-3" aria-hidden="true" />
                                                {item.cloneCount}
                                            </span>
                                        </span>
                                        <button type="button" className="discover-card-like-btn" aria-label={item.liked ? "取消点赞" : "点赞"} onClick={() => void handleCardLike(item)}>
                                            <Heart className={`size-3 ${item.liked ? "fill-current text-rose-400" : ""}`} aria-hidden="true" />
                                            <span>{item.likeCount}</span>
                                        </button>
                                    </div>
                                </div>
                            </article>
                        ))}
                    </div>

                    {(pageData?.total ?? 0) > pageSize ? (
                        <div className="discover-hall-pagination">
                            <PaginationBar
                                current={page}
                                pageSize={pageSize}
                                total={pageData?.total ?? 0}
                                onChange={(nextPage, nextPageSize) => {
                                    setPage(nextPage);
                                    if (nextPageSize !== pageSize) setPageSize(nextPageSize);
                                }}
                            />
                        </div>
                    ) : null}
                </>
            )}

            <DiscoverPreviewModal item={previewItem} open={Boolean(previewItem)} onClose={() => setPreviewItem(null)} onItemUpdated={updateItemInPage} />
        </section>
    );
}

export default DiscoverHall;
