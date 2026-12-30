import { memo, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { AudioLines, FileText, Image, ListChevronsUpDown, Pencil, ScrollText, Search, SlidersHorizontal, UserRound, Video, X } from "lucide-react";

import { CachedResourceImage } from "@/components/cached-resource-image";
import { CanvasVideoPreviewImage } from "@/components/canvas/canvas-video-preview-image";
import { WorkspaceNoResultsState, WorkspaceState } from "@/components/layout/workspace-state";
import { canvasNodeMaterialSummary, canvasNodeSearchContext, canvasNodeSearchTimes } from "@/lib/canvas/canvas-node-search";
import { canvasNodeCreatedAt, canvasNodeUpdatedAt } from "@/lib/canvas/canvas-node-timestamps";
import type { AiConfig } from "@/stores/use-config-store";
import { getNodeListLabel } from "@/lib/canvas/node-registry";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { currentLocale, translate } from "@/i18n";
import "./canvas-workspace-lists.css";

const PAGE_SIZE = 40;
const sortLabels = { canvas: "画布顺序", updated: "最近更新", created: "最近创建", name: "名称升序" };
type SortOrder = keyof typeof sortLabels;

function nodeKind(node: CanvasNodeData) {
    if (node.metadata?.characterAssetId || node.metadata?.characterDefinition) return "角色";
    return getNodeListLabel(node.type);
}

function sortNodes(nodes: CanvasNodeData[], order: SortOrder) {
    if (order === "name") {
        const collator = new Intl.Collator(currentLocale(), { numeric: true });
        return nodes.toSorted((a, b) => collator.compare(a.title || nodeKind(a), b.title || nodeKind(b)));
    }
    const time = order === "created" ? canvasNodeCreatedAt : canvasNodeUpdatedAt;
    return nodes
        .map((node) => ({ node, time: Date.parse(time(node) || "") || 0 }))
        .sort((a, b) => b.time - a.time)
        .map((item) => item.node);
}

export function CanvasWorkspaceNodeListPanel({
    nodes,
    config,
    results,
    query,
    deferredQuery,
    selectedNodeIds,
    onQueryChange,
    onFocus,
}: {
    nodes: CanvasNodeData[];
    config: AiConfig;
    results: CanvasNodeData[];
    query: string;
    deferredQuery: string;
    selectedNodeIds: Set<string>;
    onQueryChange: (value: string) => void;
    onFocus: (nodeId: string) => void;
}) {
    const { t } = useTranslation();
    const [searching, setSearching] = useState(Boolean(query));
    const [kind, setKind] = useState("");
    const [order, setOrder] = useState<SortOrder>("canvas");
    const searchButton = useRef<HTMLButtonElement>(null);
    const searchInput = useRef<HTMLInputElement>(null);
    const types = useMemo(() => Array.from(new Set(nodes.map(nodeKind))), [nodes]);
    const filter = types.includes(kind) ? kind : "";
    const keyword = deferredQuery.trim();
    const visible = useMemo(() => {
        // 空关键词的通用搜索只返回最近 40 项，侧栏要在全画布上筛选，再分批渲染。
        let items = keyword ? results : nodes;
        if (order === "canvas" && keyword) {
            const ids = new Set(results.map((node) => node.id));
            items = nodes.filter((node) => ids.has(node.id));
        }
        if (filter) items = items.filter((node) => nodeKind(node) === filter);
        return order === "canvas" || (keyword && order === "updated") ? items : sortNodes(items, order);
    }, [nodes, results, keyword, order, filter]);
    const closeSearch = () => {
        onQueryChange("");
        setSearching(false);
        searchButton.current?.focus();
    };
    const count = t("canvasC.nodeList.found", { count: visible.length.toLocaleString(currentLocale()) });
    return (
        <div className="canvas-workspace-lists">
            <header className="canvas-list-header">
                <h2 title={count}>{currentLocale().startsWith("zh") ? "节点列表" : t("canvasC.nodeList.title")}</h2>
                <button
                    className="canvas-list-icon"
                    type="button"
                    aria-label={t("canvasC.nodeList.searchLabel")}
                    title={t("canvasC.nodeList.searchLabel")}
                    aria-expanded={searching}
                    ref={searchButton}
                    onClick={() => (searching ? closeSearch() : setSearching(true))}
                >
                    <Search aria-hidden />
                </button>
                <label className="canvas-list-icon" data-active={Boolean(filter)} title={filter ? `筛选节点 · ${filter}` : "筛选节点"}>
                    <SlidersHorizontal aria-hidden />
                    <select aria-label="按节点类型筛选" value={filter} onChange={(event) => setKind(event.target.value)}>
                        <option value="">全部类型</option>
                        {types.map((type) => (
                            <option key={type} value={type}>
                                {type}
                            </option>
                        ))}
                    </select>
                </label>
                <label className="canvas-list-icon" data-active={order !== "canvas"} title={`排序 · ${sortLabels[order]}`}>
                    <ListChevronsUpDown aria-hidden />
                    <select aria-label="节点排序" value={order} onChange={(event) => setOrder(event.target.value as SortOrder)}>
                        {Object.entries(sortLabels).map(([value, label]) => (
                            <option key={value} value={value}>
                                {label}
                            </option>
                        ))}
                    </select>
                </label>
            </header>
            {searching ? (
                <div
                    className="canvas-list-search"
                    onKeyDown={(event) => {
                        if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
                        event.preventDefault();
                        event.stopPropagation();
                        closeSearch();
                    }}
                >
                    <Search aria-hidden size={14} />
                    <input ref={searchInput} autoFocus={!query} value={query} onChange={(event) => onQueryChange(event.target.value)} placeholder={t("canvasC.nodeList.searchPlaceholder")} aria-label={t("canvasC.nodeList.searchLabel")} />
                    <button
                        type="button"
                        className="canvas-list-icon"
                        onClick={() => {
                            if (!query) return closeSearch();
                            onQueryChange("");
                            searchInput.current?.focus();
                        }}
                        aria-label={query ? t("canvasC.nodeList.clearSearch") : "关闭搜索"}
                    >
                        <X aria-hidden />
                    </button>
                </div>
            ) : null}
            <span role="status" className={keyword || filter ? "canvas-list-summary" : "sr-only"}>
                {filter ? `${filter} · ` : ""}
                {count}
            </span>
            {visible.length ? (
                <NodeRows key={JSON.stringify([keyword, filter, order])} nodes={visible} config={config} selectedNodeIds={selectedNodeIds} onFocus={onFocus} />
            ) : (
                <div className="canvas-list-scroll">
                    {keyword || filter ? (
                        <WorkspaceNoResultsState
                            icon="canvas"
                            compact
                            query={keyword || filter}
                            title={t("canvasC.nodeList.emptyTitle")}
                            onClear={() => {
                                setKind("");
                                onQueryChange("");
                            }}
                        />
                    ) : (
                        <WorkspaceState icon="canvas" compact title="暂无节点" description="添加节点后，可以在这里搜索和定位。" />
                    )}
                </div>
            )}
        </div>
    );
}

function NodeRows({ nodes, config, selectedNodeIds, onFocus }: { nodes: CanvasNodeData[]; config: AiConfig; selectedNodeIds: Set<string>; onFocus: (id: string) => void }) {
    const { t } = useTranslation();
    const [limit, setLimit] = useState(PAGE_SIZE);
    const showMore = () => setLimit((value) => value + PAGE_SIZE);
    return (
        <div
            className="canvas-list-scroll thin-scrollbar"
            data-canvas-wheel-scroll
            onScroll={(event) => {
                const el = event.currentTarget;
                if (limit < nodes.length && el.scrollHeight - el.scrollTop - el.clientHeight < 96) showMore();
            }}
        >
            <ul className="canvas-node-index" aria-label={t("canvasC.nodeList.listLabel")}>
                {nodes.slice(0, limit).map((node) => (
                    <CanvasNodeListItem key={node.id} node={node} config={config} active={selectedNodeIds.has(node.id)} onSelect={onFocus} />
                ))}
            </ul>
            {limit < nodes.length ? (
                <button type="button" className="canvas-list-more" onClick={showMore}>
                    加载更多节点
                </button>
            ) : null}
        </div>
    );
}

const CanvasNodeListItem = memo(function CanvasNodeListItem({ node, config, active, onSelect }: { node: CanvasNodeData; config: AiConfig; active: boolean; onSelect: (id: string) => void }) {
    const times = canvasNodeSearchTimes(node);
    const materialSummary = canvasNodeMaterialSummary(node, config);
    const context = canvasNodeSearchContext(node);
    const name = node.title || node.metadata?.characterName || nodeKind(node);
    const details = [materialSummary, context && context !== name && context !== materialSummary ? context.slice(0, 180) : "", `更新于 ${fullTime(times.updatedAt)}`].filter(Boolean).join("\n");
    return (
        <li>
            <button type="button" className="canvas-node-index-row" aria-pressed={active} aria-description={details} title={`${name}\n${details}`} onClick={() => onSelect(node.id)}>
                <span className="canvas-node-index-thumb" aria-hidden>
                    <CanvasNodeListThumbnail node={node} />
                </span>
                <span className="truncate">{name}</span>
            </button>
        </li>
    );
});

function CanvasNodeListThumbnail({ node }: { node: CanvasNodeData }) {
    if (node.type === CanvasNodeType.Video) {
        return <CanvasVideoPreviewImage node={node} alt="" width={32} height={32} loading="lazy" decoding="async" className="size-full object-cover" fallback={<Video />} />;
    }
    const image = node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama || node.type === CanvasNodeType.ColorGrade;
    const cover = node.metadata?.drawingPreviewUrl || node.metadata?.characterCoverUrl || node.metadata?.folder?.themeCover;
    const mediaSource = cover || (image ? node.metadata?.content : undefined);
    const storageKey = image && !cover ? node.metadata?.storageKey : undefined;
    const Icon =
        node.metadata?.characterAssetId || node.metadata?.characterDefinition
            ? UserRound
            : image
              ? Image
              : node.type === CanvasNodeType.Audio
                ? AudioLines
                : node.type === CanvasNodeType.Drawing
                  ? Pencil
                  : node.type === CanvasNodeType.Script
                    ? ScrollText
                    : FileText;
    if (!mediaSource && !storageKey) return <Icon />;
    return <CachedResourceImage src={mediaSource} storageKey={storageKey} variant="thumbnail" alt="" width={32} height={32} loading="lazy" decoding="async" className="size-full object-cover" fallback={<Icon />} />;
}

function fullTime(value?: string) {
    if (!value) return translate("canvasC.nodeList.timeUnknown");
    return new Date(value).toLocaleString(currentLocale(), { hour12: false });
}
