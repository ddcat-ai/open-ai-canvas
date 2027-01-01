import { useMemo, useRef, useState } from "react";
import { App, Button, Modal } from "antd";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { LoaderCircle, Maximize2, Plus, RefreshCw, Search, X } from "lucide-react";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { WorkspaceForbiddenState, WorkspaceNoResultsState, WorkspaceState } from "@/components/layout/workspace-state";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { ASSET_CATEGORY_LABELS, ASSET_CATEGORY_OPTIONS, defaultAssetCategoryForKind, type AssetCategory } from "@/lib/asset-category";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { ApiError } from "@/services/api/request";
import { resourceStorageLabel } from "@/lib/canvas/resource-storage-status";
import { loadAssetLibraryPage } from "@/services/user-data-sync";
import { fetchOfficialAssetReference, fetchOfficialAssets, type OfficialAsset } from "@/services/api/official-assets";
import { resolveMediaUrl } from "@/services/file-storage";
import { resourceFileUrl } from "@/services/api/resources";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { CanvasCharacterReferenceModal } from "./canvas-character-reference-modal";
import { useUserStore } from "@/stores/use-user-store";
import { useAssetStore, type Asset, type AssetKind } from "@/stores/use-asset-store";
import { CANVAS_LIBRARY_ASSET_DND_TYPE, CANVAS_OFFICIAL_ASSET_DND_TYPE } from "@/lib/canvas/canvas-library-drag";
import { assetPickerItemsToInsertPayloads, assetPickerSelectionToInsertPayloads, officialAssetToInsertPayload, type InsertAssetPayload } from "./asset-picker-modal";
import { CanvasWorkspacePersonalAssetPreview, personalAssetIcon } from "./canvas-workspace-personal-asset-preview";
import { CanvasWorkspaceVideoThumbnail } from "./canvas-workspace-video-thumbnail";

import "./canvas-workspace-lists.css";

const kinds = { all: "全部类型", entity: "角色卡", image: "图片", video: "视频", audio: "音频", text: "文本", model: "模型" };

async function insertPayloads(asset: Asset | OfficialAsset): Promise<InsertAssetPayload[]> {
    if ("mediaType" in asset) {
        // 通用官方选择器的媒体分支只处理图片和视频，音频必须使用引用返回的真实资源键。
        if (asset.mediaType !== "audio") return [await officialAssetToInsertPayload(asset)];
        const ref = await fetchOfficialAssetReference(asset.id);
        if (ref.mediaType !== "audio" || !ref.storageKey) throw new Error("音频资源不可用");
        return [{ kind: "audio", url: "", title: ref.title || asset.title, storageKey: ref.storageKey, officialAssetId: ref.officialAssetId, durationMs: asset.durationMs, bytes: asset.size }];
    }
    const item = { id: asset.id, title: asset.title, category: asset.category || defaultAssetCategoryForKind(asset.kind), kindLabel: kinds[asset.kind], asset };
    return asset.kind === "entity" ? assetPickerSelectionToInsertPayloads([asset.id], [item]) : assetPickerItemsToInsertPayloads([asset.id], [item]);
}

function AssetThumbnail({ asset }: { asset: Asset | OfficialAsset }) {
    if ("mediaType" in asset) {
        if (asset.mediaType === "video") return <CanvasWorkspaceVideoThumbnail coverStorageKey={asset.coverStorageKey} videoStorageKey={asset.coverStorageKey} />;
        const Icon = personalAssetIcon(asset.mediaType);
        return asset.coverStorageKey ? <CachedResourceImage storageKey={asset.coverStorageKey} variant="thumbnail" alt="" className="size-full object-cover" fallback={<Icon />} /> : <Icon />;
    }
    if (asset.kind === "video") return <CanvasWorkspaceVideoThumbnail cover={asset.coverUrl && asset.coverUrl !== asset.data.url ? asset.coverUrl : undefined} videoStorageKey={asset.data.storageKey} videoUrl={asset.data.url} />;
    const Icon = personalAssetIcon(asset.kind);
    const storageKey = asset.kind === "entity" ? asset.data.coverStorageKey : asset.kind === "image" ? asset.data.storageKey : undefined;
    const cover = asset.coverUrl || (asset.kind === "image" ? asset.data.dataUrl : "");
    return cover || storageKey ? <CachedResourceImage src={cover} storageKey={storageKey} variant="thumbnail" alt="" className="size-full object-cover" fallback={<Icon />} /> : <Icon />;
}

function OfficialAssetPreview({ asset, onClose }: { asset: OfficialAsset | null; onClose: () => void }) {
    const userId = useUserStore((state) => state.user?.id);
    const reference = useQuery({
        queryKey: ["canvas-official-asset-preview", userId, asset?.id],
        queryFn: () => fetchOfficialAssetReference(asset!.id),
        enabled: Boolean(asset),
    });
    const media = useQuery({
        queryKey: ["canvas-official-asset-preview-media", userId, asset?.id, reference.data?.storageKey],
        queryFn: () => resolveMediaUrl(reference.data!.storageKey, ""),
        enabled: Boolean(asset && reference.data?.storageKey && (asset.mediaType === "video" || asset.mediaType === "audio")),
    });
    const playable = asset?.mediaType === "video" || asset?.mediaType === "audio";
    const loading = reference.isLoading || (playable && Boolean(reference.data?.storageKey) && media.isLoading);
    const character = reference.data?.character;
    const images = character?.representations || [];
    const cover =
        images.find((item) => item.role === "turnaround_sheet" && item.resourceId) ||
        images.find((item) => item.role === "primary" && item.resourceId) ||
        images.find((item) => item.role === "front" && item.resourceId) ||
        images.find((item) => item.resourceId);
    const characterNode: CanvasNodeData | null =
        asset?.mediaType === "entity" && character
            ? {
                  id: `official-preview-${asset.id}`,
                  type: CanvasNodeType.Text,
                  title: reference.data?.title || asset.title,
                  position: { x: 0, y: 0 },
                  width: 0,
                  height: 0,
                  metadata: {
                      officialAssetId: asset.id,
                      characterName: reference.data?.title || asset.title,
                      characterDefinition: character.definition,
                      characterCoverUrl: cover?.resourceId ? resourceFileUrl(cover.resourceId) : asset.coverStorageKey,
                      characterVoiceName: character.voice?.profile?.name,
                      characterVoiceSampleResourceId: character.voice?.profile?.sampleResourceId,
                  },
              }
            : null;
    if (characterNode) return <CanvasCharacterReferenceModal node={characterNode} open onClose={onClose} />;
    return (
        <Modal open={Boolean(asset)} title={asset?.title || "素材预览"} footer={null} onCancel={onClose} destroyOnHidden>
            {asset && loading ? <p role="status">正在加载素材…</p> : null}
            {asset && (reference.isError || media.isError || (playable && media.isSuccess && !media.data)) ? <p role="alert">无法加载素材，请检查文件是否可访问。</p> : null}
            {asset && reference.data && asset.mediaType === "entity" && !character ? <p role="alert">角色卡资料不完整，无法预览详情。</p> : null}
            {asset && reference.data && asset.mediaType === "image" ? (
                <div className="flex min-h-32 justify-center">
                    <CachedResourceImage
                        src={reference.data.storageKey || asset.coverStorageKey}
                        storageKey={reference.data.storageKey || asset.coverStorageKey}
                        alt={asset.title}
                        eager
                        className="max-h-[65vh] max-w-full object-contain"
                        fallback={<p role="alert">图片资源不可用</p>}
                    />
                </div>
            ) : null}
            {asset && media.data && asset.mediaType === "video" ? <video aria-label={asset.title} controls playsInline preload="metadata" src={media.data} className="max-h-[65vh] max-w-full" /> : null}
            {asset && media.data && asset.mediaType === "audio" ? <audio aria-label={asset.title} controls preload="metadata" src={media.data} className="w-full" /> : null}
            {asset && reference.data && !loading && !reference.data.storageKey && asset.mediaType !== "entity" ? <p role="alert">素材资源不可用</p> : null}
        </Modal>
    );
}

type AssetPanelProps = { onInsert: (payloads: InsertAssetPayload[]) => Promise<unknown>; onManage: () => void; onProjectAssets?: () => void; onOpenCharacters?: () => void };

export function CanvasWorkspaceAssetPanel(props: AssetPanelProps) {
    const userId = useUserStore((state) => state.user?.id);
    const hydrated = useUserStore((state) => state.hydrated);
    if (!hydrated || !userId)
        return (
            <div className="canvas-workspace-lists">
                <header className="canvas-list-header">
                    <h2>素材广场</h2>
                </header>
                {hydrated ? (
                    <WorkspaceForbiddenState compact title="请登录后查看素材" description="登录后可以预览并插入素材。" />
                ) : (
                    <p className="canvas-list-summary" role="status">
                        正在加载资产…
                    </p>
                )}
            </div>
        );
    return <AssetGallery key={userId} {...props} userId={userId} />;
}

function AssetGallery({ onInsert, onManage, onProjectAssets, onOpenCharacters, userId }: AssetPanelProps & { userId: string }) {
    const { message } = App.useApp();
    const [category, setCategory] = useState<AssetCategory>("character");
    const [source, setSource] = useState<"personal" | "official">("personal");
    const [kind, setKind] = useState<"all" | AssetKind>("all");
    const [searching, setSearching] = useState(false);
    const searchButton = useRef<HTMLButtonElement>(null);
    const [input, setInput] = useState("");
    const search = useDebouncedValue(input.trim(), 250);
    const [preview, setPreview] = useState<Asset | OfficialAsset | null>(null);
    const [inserting, setInserting] = useState<string | null>(null);
    const personal = source === "personal";
    const closeSearch = () => {
        setInput("");
        setKind("all");
        setSearching(false);
        searchButton.current?.focus();
    };
    const query = useInfiniteQuery({
        queryKey: ["canvas-workspace-assets", userId, category, kind, search],
        initialPageParam: 1,
        queryFn: ({ signal, pageParam }) => loadAssetLibraryPage({ page: pageParam, pageSize: 40, category, kind: kind === "all" ? undefined : kind, status: "active", query: search, signal }),
        getNextPageParam: (page, pages) => (pages.reduce((count, item) => count + item.assets.length, 0) < page.total ? pages.length + 1 : undefined),
        enabled: personal,
        retry: false,
    });
    const officialQuery = useInfiniteQuery({
        queryKey: ["canvas-workspace-official-assets", userId, category, kind, search],
        initialPageParam: 1,
        queryFn: ({ signal, pageParam }) =>
            fetchOfficialAssets(
                {
                    page: pageParam,
                    pageSize: 40,
                    q: search || undefined,
                    mediaType: kind === "text" || kind === "model" ? "all" : kind,
                    category,
                },
                signal,
            ),
        getNextPageParam: (page) => (page.hasMore ? page.page + 1 : undefined),
        enabled: !personal,
        retry: false,
    });
    const active = personal ? query : officialQuery;
    const denied = active.error instanceof ApiError && (active.error.status === 401 || active.error.status === 403 || active.error.code === 401 || active.error.code === 403 || active.error.reason === "forbidden" || active.error.reason === "unauthorized");
    const offline = personal && !denied && !query.data && (query.isError || query.isPaused);
    const local = useAssetStore((state) => (offline && state.hydrated ? state.assets : undefined));
    const assets = useMemo<(Asset | OfficialAsset)[]>(() => {
        if (denied) return [];
        if (!personal) return officialQuery.data?.pages.flatMap((page) => page.items) || [];
        if (!offline) return query.data?.pages.flatMap((page) => page.assets) || [];
        const term = search.toLocaleLowerCase();
        return (
            local?.filter(
                (asset) =>
                    asset.status !== "archived" &&
                    (asset.category || defaultAssetCategoryForKind(asset.kind)) === category &&
                    (kind === "all" || kind === asset.kind) &&
                    (!term || [asset.title, ...(asset.tags || [])].some((text) => text.toLocaleLowerCase().includes(term))),
            ) || []
        );
    }, [denied, personal, officialQuery.data, offline, query.data, local, search, category, kind]);
    const insert = async (asset: Asset | OfficialAsset) => {
        if (inserting || denied) return;
        setInserting(asset.id);
        try {
            const session = captureUserSession();
            const payloads = await insertPayloads(asset);
            assertCurrentUserSession(session);
            await onInsert(payloads);
            if ("mediaType" in asset) message.success("官方素材已直接引用到画布");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "插入素材失败");
        } finally {
            setInserting(null);
        }
    };
    const filtered = Boolean(search) || kind !== "all";
    const createCharacter = personal && category === "character" && !filtered && !denied ? onOpenCharacters : undefined;
    const refresh = () => void active.refetch();
    const total = offline ? assets.length : active.data?.pages[0]?.total;
    return (
        <div className="canvas-workspace-lists">
            <header className="canvas-list-header">
                <h2>素材广场</h2>
            </header>
            <div
                role="group"
                aria-label="素材分类"
                className="canvas-gallery-categories"
                data-canvas-wheel-scroll
                onWheel={(event) => {
                    if (!event.deltaX && !event.shiftKey) event.currentTarget.scrollLeft += event.deltaY;
                }}
            >
                {ASSET_CATEGORY_OPTIONS.map(({ value, label }) => (
                    <button
                        key={value}
                        type="button"
                        aria-pressed={value === category}
                        onClick={(event) => {
                            setCategory(value);
                            event.currentTarget.scrollIntoView({ block: "nearest", inline: "nearest" });
                            if (value === "ark") setSource("personal");
                        }}
                    >
                        {label}
                    </button>
                ))}
            </div>
            <div role="group" aria-label="资产来源" className="canvas-gallery-sources">
                <button className="canvas-gallery-source" type="button" aria-pressed={personal} onClick={() => setSource("personal")}>
                    我的
                </button>
                {category !== "ark" ? (
                    <button
                        className="canvas-gallery-source"
                        type="button"
                        aria-pressed={!personal}
                        onClick={() => {
                            if (kind === "text" || kind === "model") setKind("all");
                            setSource("official");
                        }}
                    >
                        官方{ASSET_CATEGORY_LABELS[category]}
                    </button>
                ) : null}
                <button className="canvas-list-icon" ref={searchButton} type="button" title="搜索和筛选素材" aria-label="搜索和筛选素材" aria-expanded={searching} onClick={() => (searching ? closeSearch() : setSearching(true))}>
                    <Search aria-hidden />
                </button>
                <button className="canvas-gallery-expand" type="button" onClick={onManage} title="管理素材" aria-label="展开素材库，管理素材">
                    <Maximize2 aria-hidden />
                    <span>展开</span>
                </button>
            </div>
            <div key={`${source}-${category}`} className="canvas-list-scroll thin-scrollbar" data-canvas-wheel-scroll>
                {searching ? (
                    <div
                        onKeyDown={(event) => {
                            if (event.key === "Escape" && !event.nativeEvent.isComposing) {
                                event.preventDefault();
                                event.stopPropagation();
                                closeSearch();
                            }
                        }}
                    >
                        <div className="canvas-list-search">
                            <Search size={14} aria-hidden />
                            <input autoFocus aria-label="搜索资产名称或标签" placeholder="搜索名称或标签" value={input} onChange={(event) => setInput(event.target.value)} />
                            <button className="canvas-list-icon" type="button" aria-label={input ? "清除搜索" : "关闭搜索"} onClick={() => (input ? setInput("") : closeSearch())}>
                                <X aria-hidden />
                            </button>
                        </div>
                        <div className="canvas-gallery-links">
                            <select aria-label="素材类型" value={kind} onChange={(e) => setKind(e.target.value as typeof kind)}>
                                {Object.entries(kinds)
                                    .filter(([value]) => personal || (value !== "text" && value !== "model"))
                                    .map(([value, label]) => (
                                        <option key={value} value={value}>
                                            {label}
                                        </option>
                                    ))}
                            </select>
                            <button type="button" onClick={refresh} disabled={active.isFetching} aria-label="刷新资产" title="刷新资产">
                                <RefreshCw size={14} aria-hidden />
                            </button>
                            {onProjectAssets ? (
                                <button type="button" onClick={onProjectAssets}>
                                    项目素材
                                </button>
                            ) : null}
                        </div>
                    </div>
                ) : null}
                {active.isError || active.isPaused ? (
                    <div role="alert" className="mb-3 text-xs">
                        {active.error?.message || "连接中断，素材库暂时不可用。"}
                        {offline && assets.length ? " 正在显示本地缓存。" : null}
                        <Button size="small" loading={active.isFetching} onClick={refresh}>
                            重试
                        </Button>
                    </div>
                ) : active.isPending ? (
                    <p className="canvas-list-summary" role="status">
                        正在加载资产…
                    </p>
                ) : (
                    <span className={searching ? "canvas-list-summary block" : "sr-only"} role="status">
                        共 {total} 项
                    </span>
                )}
                <div className="canvas-gallery-grid">
                    {createCharacter ? (
                        <button className="canvas-gallery-preview" type="button" onClick={createCharacter}>
                            <span className="canvas-gallery-cover">
                                <span className="canvas-gallery-create">
                                    <Plus aria-hidden size={18} />
                                </span>
                            </span>
                            <span className="canvas-gallery-caption">创建角色</span>
                        </button>
                    ) : null}
                    {assets.map((asset) => {
                        const media = "mediaType" in asset ? asset.mediaType : asset.kind;
                        const insertable = media !== "model";
                        const info = [kinds[media], "mediaType" in asset ? "官方素材" : "storageKey" in asset.data ? resourceStorageLabel(asset.data.storageKey) : undefined, asset.tags?.[0]].filter(Boolean).join(" · ");
                        return (
                            <div className="canvas-gallery-tile" key={`${source}:${asset.id}`}>
                                <button
                                    type="button"
                                    className="canvas-gallery-preview active:cursor-grabbing"
                                    aria-label={`预览素材：${asset.title}`}
                                    aria-description={info}
                                    title={`${asset.title}\n${info}`}
                                    draggable={insertable}
                                    onDragStart={(event) => {
                                        event.dataTransfer.effectAllowed = "copy";
                                        if ("mediaType" in asset) {
                                            event.dataTransfer.setData(CANVAS_OFFICIAL_ASSET_DND_TYPE, JSON.stringify(asset));
                                        } else {
                                            event.dataTransfer.setData(CANVAS_LIBRARY_ASSET_DND_TYPE, asset.id);
                                        }
                                    }}
                                    onClick={() => setPreview(asset)}
                                >
                                    <span className="canvas-gallery-cover" aria-hidden>
                                        <AssetThumbnail asset={asset} />
                                    </span>
                                    <span className="canvas-gallery-caption">{asset.title}</span>
                                </button>
                                <button
                                    type="button"
                                    className="canvas-gallery-insert"
                                    aria-label={`插入画布：${asset.title}`}
                                    title={insertable ? "插入画布" : "此类型请在素材库中查看"}
                                    disabled={!insertable || Boolean(inserting)}
                                    aria-busy={inserting === asset.id}
                                    onClick={() => void insert(asset)}
                                >
                                    {inserting === asset.id ? <LoaderCircle size={16} className="motion-safe:animate-spin" aria-hidden /> : <Plus size={16} aria-hidden />}
                                </button>
                            </div>
                        );
                    })}
                </div>
                {active.isSuccess && !createCharacter && !assets.length ? (
                    filtered ? (
                        <WorkspaceNoResultsState
                            icon="canvas"
                            compact
                            query={search || kinds[kind]}
                            onClear={() => {
                                setKind("all");
                                setInput("");
                            }}
                        />
                    ) : (
                        <WorkspaceState icon="canvas" compact title="暂无素材" description="可以查看其他分类。" />
                    )
                ) : null}
                {active.hasNextPage && !denied ? (
                    <Button block loading={active.isFetchingNextPage} onClick={() => void (personal ? query.fetchNextPage() : officialQuery.fetchNextPage())}>
                        加载更多
                    </Button>
                ) : null}
            </div>
            {!denied && preview ? "mediaType" in preview ? <OfficialAssetPreview asset={preview} onClose={() => setPreview(null)} /> : <CanvasWorkspacePersonalAssetPreview asset={preview} onClose={() => setPreview(null)} /> : null}
        </div>
    );
}
