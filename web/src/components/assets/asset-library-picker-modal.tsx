import { App, Button, Dropdown, Popconfirm } from "antd";
import { useTranslation } from "react-i18next";
import { AppModal } from "@/components/ui/product/app-modal";
import { Kbd } from "@/components/ui/base/kbd";
import { Check, ChevronDown, Download, FileText, FolderOpen, HardDrive, Image as ImageIcon, Info, LibraryBig, LoaderCircle, Music2, Puzzle, RotateCcw, Search, Trash2, Upload, UserRound, Video, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useUserStore } from "@/stores/use-user-store";
import { workspaceTeamId } from "@/lib/workspace-routes";

import { AssetMediaPreview } from "@/components/asset-media-preview";
import { AudioPlayButton, AudioWaveArt, CharacterAssetCover } from "@/components/assets/asset-rich-cover";
import { AssetLibraryCard } from "@/components/assets/asset-library-card";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { PaginationBar } from "@/components/layout/workspace-page";
import { cn } from "@/lib/utils";
import { assetCategoryLabel } from "@/lib/asset-category";
import { translate } from "@/i18n";
import { deduplicateDownloadFileNames, formatAssetBatchDownloadNotice, resolveAssetMediaDownload, type AssetDownloadCandidate } from "@/lib/asset-media-download";
import { getActiveUserScope } from "@/lib/user-scope";
import type { ExternalAssetPickerReference } from "@/lib/plugins/plugin-types";
import { downloadBrowserMediaBatch } from "@/services/browser-download";
import { flushAssetStorePersistence, useAssetStore, type Asset } from "@/stores/use-asset-store";
import { listProjectAssetsPage, type ProjectAsset } from "@/services/api/projects";
import { deleteAssetsWithRemoteSync, loadAssetLibraryPage, loadAssetsForUse, localSavedRemotePendingMessage, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { fetchOfficialAssets, importOfficialAssetToProject, type OfficialAsset } from "@/services/api/official-assets";

import "./asset-library-picker-modal.css";

export type AssetPickerMediaKind = "image" | "video" | "audio" | "entity" | "text";

export const ASSET_PICKER_MEDIA_KIND_LABELS: Record<AssetPickerMediaKind, string> = {
    get image() {
        return translate("library.picker.kind.image");
    },
    get video() {
        return translate("library.picker.kind.video");
    },
    get audio() {
        return translate("library.picker.kind.audio");
    },
    get entity() {
        return "角色卡";
    },
    get text() {
        return translate("library.picker.kind.text");
    },
};

const DEFAULT_MEDIA_KINDS: AssetPickerMediaKind[] = ["image", "video", "audio"];
const PICKER_SKELETON_CARDS = 8;

export function officialAssetMediaKind(remoteKind?: string, mediaKind: AssetPickerMediaKind | "all" = "all"): "image" | "video" | undefined {
    if (remoteKind === "image" || remoteKind === "video") return remoteKind;
    if (remoteKind) return undefined;
    return mediaKind === "image" || mediaKind === "video" ? mediaKind : undefined;
}

export type AssetLibraryPickerItem = {
    id: string;
    title: string;
    category: string;
    archived?: boolean;
    kindLabel: string;
    /** 媒体类型筛选依据；缺省时按本地素材或插件素材的 kind 推断。 */
    mediaKind?: AssetPickerMediaKind;
    asset?: Asset;
    /** 已确认存在于服务端的素材 ID；本机未同步条目不能用本机 ID 建立项目关联。 */
    remoteAssetId?: string;
    imageUrl?: string;
    imageStorageKey?: string;
    imageFit?: "cover" | "contain";
    description?: string;
    searchText?: string;
    disabledReason?: string;
    folderId?: string;
    external?: ExternalAssetPickerReference;
    officialAsset?: OfficialAsset;
};

export function officialAssetToPickerItem(asset: OfficialAsset): AssetLibraryPickerItem {
    const kindLabel = asset.mediaType === "video" ? "视频" : asset.mediaType === "audio" ? "音频" : asset.mediaType === "entity" ? "角色卡" : "图片";
    return {
        id: `official:${asset.id}`,
        title: asset.title,
        category: asset.category || "other",
        kindLabel,
        mediaKind: asset.mediaType,
        imageStorageKey: asset.coverStorageKey,
        description: asset.description,
        searchText: asset.tags.join(" "),
        officialAsset: asset,
    };
}

export type AssetLibraryPickerFolder = {
    id: string;
    parentId?: string;
    name: string;
};

/** 列表与来源角标共用筛选，远端失败降级时仍保留分类、类型和文件夹边界。 */
export function filterPickerItems(items: AssetLibraryPickerItem[], category: string, folderId: string, keyword: string, mediaKind?: string) {
    const query = keyword.trim().toLowerCase();
    return items.filter((item) => {
        if (category === "archived" ? !item.archived : item.archived || (category !== "all" && item.category !== category)) return false;
        if (mediaKind && mediaKind !== "all" && pickerItemMediaKind(item) !== mediaKind) return false;
        if (folderId !== "all" && (item.folderId || "") !== folderId) return false;
        return !query || [item.title, item.searchText || "", item.description || ""].join(" ").toLowerCase().includes(query);
    });
}

type AssetPickerSurfaceTone = "light" | "dark";

function cssColorLuminance(value: string): number | undefined {
    const match = value.match(/rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/i);
    if (!match) return undefined;
    const channels = match
        .slice(1, 4)
        .map((channel) => Number(channel) / 255)
        .map((channel) => (channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4));
    return channels[0] * 0.2126 + channels[1] * 0.7152 + channels[2] * 0.0722;
}

function useAssetPickerSurfaceTone(open: boolean): AssetPickerSurfaceTone {
    const [tone, setTone] = useState<AssetPickerSurfaceTone>("light");

    useEffect(() => {
        if (!open) return;
        const update = () => {
            const viewport = document.querySelector<HTMLElement>("[data-canvas-viewport]");
            const computed = viewport ? getComputedStyle(viewport) : getComputedStyle(document.documentElement);
            const luminance = cssColorLuminance(computed.backgroundColor);
            if (luminance !== undefined && computed.backgroundColor !== "rgba(0, 0, 0, 0)") {
                setTone(luminance < 0.42 ? "dark" : "light");
                return;
            }
            setTone(document.documentElement.classList.contains("dark") ? "dark" : "light");
        };
        update();
        const observer = new MutationObserver(update);
        observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-theme", "style"] });
        const viewport = document.querySelector<HTMLElement>("[data-canvas-viewport]");
        if (viewport) observer.observe(viewport, { attributes: true, attributeFilter: ["class", "style"] });
        window.addEventListener("resize", update);
        return () => {
            observer.disconnect();
            window.removeEventListener("resize", update);
        };
    }, [open]);

    return tone;
}

type Props = {
    remoteLibrary?: boolean;
    /** 按项目分页读取图片，复用服务端搜索与分类，不加载全项目媒体。 */
    projectId?: string;
    remoteKind?: string;
    /** 保留调用方提供的本地项目（例如画布图片），并与远端素材库结果合并展示。 */
    includeLocalItemsWithRemote?: boolean;
    /** 远端素材库里的角色卡是否展示并可选（插入画布时会作为角色卡节点）。 */
    allowCharacters?: boolean;
    /** 仅支持个人素材 ID 的入口不能接收官方素材的直接引用。 */
    allowOfficial?: boolean;
    /** 调用方能处理 onConfirm 的 pickedItems 时设为 true：远端分页里不在本地缓存的素材也可选。 */
    acceptRemoteItems?: boolean;
    /** 远端条目不依赖本地缓存，仍需按调用方当前能力校验。 */
    remoteItemDisabledReason?: (asset: Asset) => string | undefined;
    /** 左侧「媒体类型」筛选项；只有一种类型或已由 remoteKind 固定时不展示该分组。 */
    mediaKinds?: AssetPickerMediaKind[];
    open: boolean;
    items: AssetLibraryPickerItem[];
    categoryLabels: Record<string, string>;
    initialCategory?: string;
    initialFolderId?: string;
    folders?: AssetLibraryPickerFolder[];
    initialSelectedIds?: Iterable<string>;
    multiple?: boolean;
    title?: string;
    eyebrow?: string;
    confirmLabel?: (count: number) => string;
    emptyTitle?: string;
    emptyDescription?: string;
    footerNote?: string;
    /** 快速选择模式支持拖入文件与快捷键确认，标题下方说明确认后将执行的操作。 */
    quickPick?: { nextStep: string; dropLabel: string };
    loading?: boolean;
    pagination?: { current: number; pageSize: number; total: number; onChange: (page: number, pageSize: number) => void };
    folderActionLabel?: string;
    folderActionSource?: "local" | "all";
    upload?: {
        accept: string;
        description: string;
        onUpload: (files: FileList) => Promise<string[]>;
        external?: {
            accept: string;
            description: string;
            onUpload: (files: FileList, folderId?: string) => Promise<AssetLibraryPickerItem[]>;
        };
    };
    onClose: () => void;
    /** pickedItems 包含远端分页里选中的条目（它们不在调用方传入的 items 里）。 */
    onConfirm: (ids: string[], pickedItems?: AssetLibraryPickerItem[]) => Promise<void> | void;
    onFolderAction?: (folderId: string) => Promise<void> | void;
};

export function AssetLibraryPickerModal({
    remoteLibrary = false,
    projectId,
    remoteKind,
    includeLocalItemsWithRemote = false,
    allowCharacters = false,
    allowOfficial = true,
    acceptRemoteItems = false,
    remoteItemDisabledReason,
    mediaKinds = DEFAULT_MEDIA_KINDS,
    open,
    items,
    categoryLabels,
    initialCategory = "all",
    initialFolderId = "all",
    folders = [],
    initialSelectedIds,
    multiple = true,
    title = translate("library.picker.title"),
    eyebrow = translate("library.picker.eyebrow"),
    confirmLabel = (count) => (count ? translate("library.picker.confirmWithCount", { count }) : translate("library.picker.confirm")),
    emptyTitle = translate("library.picker.emptyTitle"),
    emptyDescription = translate("library.picker.emptyDescription"),
    footerNote,
    quickPick,
    loading = false,
    pagination,
    folderActionLabel = translate("library.picker.folderAction"),
    folderActionSource = "all",
    upload,
    onClose,
    onConfirm,
    onFolderAction,
}: Props) {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const [category, setCategory] = useState(initialCategory);
    const [mediaKind, setMediaKind] = useState<AssetPickerMediaKind | "all">("all");
    const [folderId, setFolderId] = useState(initialFolderId);
    const [source, setSource] = useState<"local" | "plugin" | "official">("local");
    const [sourceMenuOpen, setSourceMenuOpen] = useState(false);
    const [keyword, setKeyword] = useState("");
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [uploadedItems, setUploadedItems] = useState<AssetLibraryPickerItem[]>([]);
    const [working, setWorking] = useState(false);
    const [downloading, setDownloading] = useState(false);
    const [uploadingCount, setUploadingCount] = useState(0);
    const [draggingFile, setDraggingFile] = useState(false);
    const [error, setError] = useState("");
    const surfaceTone = useAssetPickerSurfaceTone(open);
    const userId = useUserStore((state) => state.user?.id);
    const sessionHydrated = useUserStore((state) => state.hydrated);
    const [remotePage, setRemotePage] = useState(1);
    const [remotePageSize, setRemotePageSize] = useState(40);
    const [remoteKeyword, setRemoteKeyword] = useState("");
    const [officialPage, setOfficialPage] = useState(1);
    const [officialPageSize, setOfficialPageSize] = useState(40);
    const [importedPickerItems, setImportedPickerItems] = useState<AssetLibraryPickerItem[]>([]);
    const [importedOfficialIds, setImportedOfficialIds] = useState<Set<string>>(new Set());
    const [importingOfficialId, setImportingOfficialId] = useState("");
    // 两个来源同时读取，角标不能随当前选中的来源切换统计口径。
    const remoteEnabled = (remoteLibrary || Boolean(projectId)) && Boolean(userId);
    const officialMediaKind = officialAssetMediaKind(remoteKind, mediaKind);
    const officialAvailable = allowOfficial && (!remoteKind || Boolean(officialMediaKind));
    const officialEnabled = open && Boolean(userId) && sessionHydrated && officialAvailable;
    useEffect(() => {
        const timer = window.setTimeout(() => setRemoteKeyword(keyword.trim()), 250);
        return () => window.clearTimeout(timer);
    }, [keyword]);
    useEffect(() => setRemotePage(1), [category, mediaKind, remoteKeyword, open]);
    useEffect(() => setOfficialPage(1), [category, mediaKind, remoteKeyword, open]);
    const officialQuery = useQuery({
        queryKey: ["official-assets-picker", userId, officialPage, officialPageSize, category, officialMediaKind, remoteKeyword],
        queryFn: ({ signal }) =>
            fetchOfficialAssets(
                {
                    page: officialPage,
                    pageSize: officialPageSize,
                    q: remoteKeyword || undefined,
                    mediaType: officialMediaKind,
                    category: category === "all" || category === "archived" ? undefined : (category as "character" | "environment" | "prop" | "material" | "other"),
                },
                signal,
            ),
        enabled: officialEnabled,
        placeholderData: (previous, previousQuery) => {
            if (previousQuery?.queryKey[1] !== userId) return undefined;
            return keepPreviousData(previous);
        },
    });
    // remoteKind 是调用方写死的能力约束；媒体类型筛选只在没有该约束时参与服务端查询。
    const remoteQueryKind = remoteKind || (mediaKind === "all" ? undefined : mediaKind);
    const remoteQuery = useQuery({
        queryKey: projectId ? ["project-asset-picker", projectId, userId, remotePage, remotePageSize, category, remoteKeyword] : ["asset-picker", userId, remotePage, remotePageSize, category, remoteKeyword, remoteQueryKind],
        queryFn: async ({ signal }) => {
            if (projectId) {
                const page = await listProjectAssetsPage(
                    projectId,
                    {
                        page: remotePage,
                        pageSize: remotePageSize,
                        mediaType: "image",
                        category: category === "all" ? undefined : category,
                        query: remoteKeyword,
                    },
                    signal,
                );
                return { source: "project" as const, ...page };
            }
            const page = await loadAssetLibraryPage({
                page: remotePage,
                pageSize: remotePageSize,
                kind: remoteQueryKind,
                category: category === "all" || category === "archived" || category === remoteQueryKind ? undefined : category,
                status: category === "archived" ? "archived" : "active",
                query: remoteKeyword,
                signal,
            });
            return { source: "library" as const, ...page };
        },
        enabled: remoteEnabled && open && sessionHydrated,
        // 切分类/翻页时保留上一页，避免加载间隙退回本地数据源、左侧分类被重置（点"角色"闪一下又跳回全部）。
        placeholderData: (previous, previousQuery) => {
            if (projectId && (previousQuery?.queryKey[0] !== "project-asset-picker" || previousQuery.queryKey[1] !== projectId || previousQuery.queryKey[2] !== userId)) return undefined;
            return keepPreviousData(previous);
        },
    });
    // 调用方的 items 只是本地缓存，不代表可插入集合（分页结果大多不在缓存里）。能接收 pickedItems 的
    // 调用方（acceptRemoteItems）允许直接选远端条目；其余调用方保持"不在 items 里就不可选"的旧约束。
    const remoteItems = useMemo<AssetLibraryPickerItem[]>(() => {
        if (remoteQuery.data?.source === "project") return remoteQuery.data.assets.map(projectImageToPickerItem);
        return (remoteQuery.data?.assets || [])
            .filter((asset) => asset.kind !== "model" && (asset.kind !== "entity" || (allowCharacters && asset.category === "character")))
            .map((asset) =>
                remoteAssetToPickerItem(
                    asset,
                    items.find((item) => item.id === asset.id),
                    acceptRemoteItems,
                    remoteItemDisabledReason?.(asset),
                ),
            );
    }, [acceptRemoteItems, allowCharacters, remoteItemDisabledReason, remoteQuery.data, items]);
    const uploadInputRef = useRef<HTMLInputElement>(null);
    const gridWrapRef = useRef<HTMLDivElement>(null);
    const pickedRemoteRef = useRef(new Map<string, AssetLibraryPickerItem>());
    const initialSelectedIdsRef = useRef(initialSelectedIds);
    const itemsRef = useRef(items);
    initialSelectedIdsRef.current = initialSelectedIds;
    const allItems = useMemo(() => {
        const known = new Set(items.map((item) => item.id));
        return [...items, ...uploadedItems.filter((item) => !known.has(item.id)), ...importedPickerItems.filter((item) => !known.has(item.id))];
    }, [importedPickerItems, items, uploadedItems]);
    itemsRef.current = allItems;
    const localItems = useMemo(() => allItems.filter((item) => !item.external), [allItems]);
    // 服务端成功返回空结果也具有权威性，不能用其他分类的缓存覆盖空搜索。
    const remoteTotal = remoteQuery.data?.total ?? 0;
    const remoteReady = remoteEnabled && remoteQuery.isSuccess;
    const useRemoteItems = source === "local" && remoteReady;
    const effectivePagination = useRemoteItems
        ? {
              current: remotePage,
              pageSize: remotePageSize,
              total: remoteTotal,
              onChange: (page: number, pageSize: number) => {
                  setRemotePage(page);
                  setRemotePageSize(pageSize);
              },
          }
        : pagination;
    const pluginItems = useMemo(() => allItems.filter((item) => Boolean(item.external)), [allItems]);
    const hasPluginSource = useMemo(() => Object.keys(categoryLabels).some((value) => value.startsWith("external:")) || pluginItems.some((item) => item.category.startsWith("external:")), [categoryLabels, pluginItems]);
    // 媒体类型在分类之前收窄数据源，让左侧分类计数、网格和分页始终描述同一批素材。
    const sourceItems = useMemo(() => {
        const base =
            source === "official"
                ? importedPickerItems
                : source === "plugin"
                  ? pluginItems
                  : useRemoteItems
                    ? includeLocalItemsWithRemote
                        ? [...remoteItems, ...localItems.filter((local) => !remoteItems.some((remote) => remote.id === local.id))]
                        : remoteItems
                    : localItems;
        const kind = remoteKind || mediaKind;
        if (kind === "all") return base;
        return base.filter((item) => pickerItemMediaKind(item) === kind);
    }, [includeLocalItemsWithRemote, importedPickerItems, localItems, mediaKind, remoteKind, pluginItems, useRemoteItems, remoteItems, source]);
    const activeSourceItems = useMemo(() => sourceItems.filter((item) => !item.archived), [sourceItems]);
    const archivedItems = useMemo(() => sourceItems.filter((item) => item.archived), [sourceItems]);
    const mediaKindOptions = useMemo(() => (remoteKind ? [] : Array.from(new Set(mediaKinds))), [mediaKinds, remoteKind]);
    const sourceFolders = source === "plugin" ? folders : [];
    const showCategories = source === "local" || !sourceFolders.length;
    const normalCategories = useMemo(
        () =>
            useRemoteItems
                ? Object.keys(categoryLabels).filter((value) => value !== "archived" && !value.startsWith("external:"))
                : source === "official"
                  ? ["all", ...Object.keys(officialQuery.data?.categoryCounts || {})]
                  : ["all", ...Array.from(new Set(activeSourceItems.map((item) => item.category || "other"))).filter((value) => value !== "all")],
        [activeSourceItems, categoryLabels, officialQuery.data, source, useRemoteItems],
    );
    const archivedCount = archivedItems.length;
    const isRecycleBin = category === "archived";

    const visibleItems = useMemo(() => {
        return filterPickerItems(sourceItems, category, folderId, useRemoteItems ? "" : keyword);
    }, [category, folderId, keyword, sourceItems, useRemoteItems]);
    const selectedIds = useMemo(
        () =>
            Array.from(selected).filter((id) => {
                const item = allItems.find((entry) => entry.id === id);
                return !item?.disabledReason;
            }),
        [allItems, selected],
    );
    const archivedSelectedIds = useMemo(() => selectedIds.filter((id) => allItems.find((item) => item.id === id)?.archived), [allItems, selectedIds]);

    useEffect(() => {
        if (!open) return;

        setFolderId(initialFolderId);
        setCategory(initialCategory);
        setMediaKind("all");
        setSource("local");
        setKeyword("");
        setUploadedItems([]);
        pickedRemoteRef.current.clear();
        const selectableIds = new Set(itemsRef.current.filter((item) => !item.disabledReason).map((item) => item.id));
        setSelected(new Set(Array.from(initialSelectedIdsRef.current || []).filter((id) => selectableIds.has(id))));
        setWorking(false);
        setUploadingCount(0);
        setDraggingFile(false);
        setError("");
    }, [initialCategory, initialFolderId, open]);

    useEffect(() => {
        if (category === "all" || category === "archived" || normalCategories.includes(category)) return;
        // 远端分页还在加载时分类列表是临时的，不能据此把用户刚点的分类改回"全部"。
        if (remoteEnabled && (remoteQuery.isFetching || !remoteQuery.isSuccess)) return;
        setCategory("all");
    }, [normalCategories, category, remoteEnabled, remoteQuery.isFetching, remoteQuery.isSuccess]);

    useEffect(() => {
        if (source === "official" && !officialAvailable) {
            setSource("local");
            return;
        }
        if (hasPluginSource || source === "local" || source === "official") return;
        setSource("local");
    }, [hasPluginSource, officialAvailable, source]);

    useEffect(() => {
        if (mediaKind === "all" || mediaKindOptions.includes(mediaKind)) return;
        setMediaKind("all");
    }, [mediaKind, mediaKindOptions]);

    const selectSource = (nextSource: "local" | "plugin" | "official") => {
        if (nextSource === "plugin" && !hasPluginSource) return;
        if (nextSource === "official" && !officialAvailable) return;
        setSource(nextSource);
        setCategory("all");
        setFolderId("all");
        setError("");
    };

    const handleOfficialImport = async (item: OfficialAsset) => {
        if (importingOfficialId || working) return;
        setImportingOfficialId(item.id);
        setError("");
        try {
            if (!projectId) {
                const pickerItem = officialAssetToPickerItem(item);
                setImportedPickerItems((current) => [...current.filter((entry) => entry.officialAsset?.id !== item.id), pickerItem]);
                setImportedOfficialIds((current) => new Set(current).add(item.id));
                setSelected((current) => new Set(multiple ? [...current, pickerItem.id] : [pickerItem.id]));
                message.success("已选择官方素材，将直接引用到画布");
                return;
            }
            const result = await importOfficialAssetToProject(item.id, projectId);
            await loadAssetsForUse([result.asset.id], { refresh: true });
            const asset = useAssetStore.getState().assets.find((entry) => entry.id === result.asset.id);
            if (!asset) throw new Error("官方素材已导入，但本地素材记录尚未可用");
            const pickerItem: AssetLibraryPickerItem = {
                id: asset.id,
                title: asset.title,
                category: asset.category || item.category,
                kindLabel: item.mediaType === "video" ? "视频" : "图片",
                asset,
                description: asset.note || item.description,
                searchText: item.tags.join(" "),
            };
            setImportedPickerItems((current) => [...current.filter((entry) => entry.id !== pickerItem.id), pickerItem]);
            setImportedOfficialIds((current) => new Set(current).add(item.id));
            setSelected((current) => new Set(multiple ? [...current, pickerItem.id] : [pickerItem.id]));
            if (remoteEnabled) void remoteQuery.refetch();
            message.success(result.alreadyImported ? "官方素材已在素材库中" : projectId ? "已加入当前项目" : "已加入素材库");
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "导入官方素材失败");
        } finally {
            setImportingOfficialId("");
        }
    };

    const toggle = (item: AssetLibraryPickerItem) => {
        if (item.disabledReason || working) return;
        // 远端分页条目翻页后就不在列表里了；选中时记下来，确认时仍能转成插入内容。
        if (item.remoteAssetId || !allItems.some((known) => known.id === item.id)) pickedRemoteRef.current.set(item.id, item);
        setError("");
        setSelected((current) => {
            if (!multiple) return current.has(item.id) ? new Set() : new Set([item.id]);
            const next = new Set(current);
            if (next.has(item.id)) next.delete(item.id);
            else next.add(item.id);
            return next;
        });
    };

    const confirm = async () => {
        if (!selectedIds.length || working) return;
        setWorking(true);
        setError("");
        try {
            const known = new Map(allItems.map((item) => [item.id, item]));
            for (const item of pickedRemoteRef.current.values()) known.set(item.id, item);
            await onConfirm(selectedIds, [...known.values()]);
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : t("library.picker.actionFailed"));
        } finally {
            setWorking(false);
        }
    };

    const handleRestoreSelected = async () => {
        if (!archivedSelectedIds.length) return;
        setWorking(true);
        try {
            for (const id of archivedSelectedIds) {
                useAssetStore.getState().updateAsset(id, { status: "confirmed" });
            }
            await flushAssetStorePersistence();
            await saveRemoteUserDataNow([]);
            setSelected(new Set());
            message.success(t("library.picker.restored", { count: archivedSelectedIds.length }));
            setCategory("all");
        } catch (error) {
            message.warning(localSavedRemotePendingMessage(t("library.picker.restoredLocal"), error));
        } finally {
            setWorking(false);
            if (remoteEnabled) void remoteQuery.refetch();
        }
    };

    const handleDeleteSelected = async () => {
        if (!archivedSelectedIds.length) return;
        setWorking(true);
        try {
            await deleteAssetsWithRemoteSync(archivedSelectedIds);
            setSelected(new Set());
            message.success(t("library.picker.deleted", { count: archivedSelectedIds.length }));
        } catch (err) {
            message.error(err instanceof Error ? err.message : t("library.picker.deleteFailed"));
        } finally {
            setWorking(false);
        }
    };

    const handleEmptyRecycleBin = async () => {
        const toDelete = archivedItems;
        if (!toDelete.length) return;
        setWorking(true);
        try {
            await deleteAssetsWithRemoteSync(toDelete.map((item) => item.id));
            setSelected(new Set());
            message.success(remoteEnabled ? t("library.picker.deletedPage", { count: toDelete.length }) : t("library.picker.deletedRecycleBin", { count: toDelete.length }));
            setCategory("all");
        } catch (err) {
            message.error(err instanceof Error ? err.message : t("library.picker.emptyRecycleBinFailed"));
        } finally {
            setWorking(false);
        }
    };

    const handleUpload = async (files: FileList | null) => {
        if (!files?.length || working || (source === "local" && !upload) || (source === "plugin" && !upload?.external)) return;
        setWorking(true);
        setError("");
        setUploadingCount(files.length);
        try {
            if (source === "plugin") {
                const uploaded = await upload!.external!.onUpload(files, folderId === "all" ? undefined : folderId);
                setUploadedItems((current) => [...current, ...uploaded]);
                const ids = uploaded.map((item) => item.id);
                if (ids.length) setSelected((current) => new Set(multiple ? [...current, ...ids] : ids.slice(-1)));
            } else {
                const ids = await upload!.onUpload(files);
                if (ids.length) setSelected((current) => new Set(multiple ? [...current, ...ids] : ids.slice(-1)));
                // 上传可能已写入服务端，但分页查询仍缓存着上传前的空结果。
                if (ids.length && remoteEnabled) await remoteQuery.refetch();
            }
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : t("library.picker.uploadFailed"));
        } finally {
            if (uploadInputRef.current) uploadInputRef.current.value = "";
            setWorking(false);
            setUploadingCount(0);
        }
    };

    const runFolderAction = async () => {
        if (!onFolderAction || folderId === "all" || working) return;
        setWorking(true);
        setError("");
        try {
            await onFolderAction(folderId);
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : t("library.picker.folderActionFailed"));
        } finally {
            setWorking(false);
        }
    };

    // 远端模式下列表是分页的，按当前页数会把"角色 4"之类的数字算错；未叠加类型筛选时用服务端分类计数。
    const remoteCategoryCounts = useRemoteItems && !projectId && mediaKind === "all" && !remoteKind ? remoteQuery.data?.categoryCounts : undefined;
    const countFor = (value: string) => {
        if (source === "official") {
            const counts = officialQuery.data?.categoryCounts || {};
            return value === "all" ? (officialQuery.data?.total ?? 0) : counts[value] || 0;
        }
        if (remoteCategoryCounts) return value === "all" ? Object.values(remoteCategoryCounts).reduce((sum, count) => sum + count, 0) : remoteCategoryCounts[value] || 0;
        return value === "all" ? activeSourceItems.length : activeSourceItems.filter((item) => item.category === value).length;
    };
    const activeUpload = isRecycleBin || source === "official" ? undefined : source === "plugin" ? upload?.external : upload;
    const quick = quickPick && !isRecycleBin ? quickPick : undefined;
    const uploading = uploadingCount > 0;
    const refreshing = useRemoteItems && remoteQuery.isFetching;
    // 已选条目可能来自之前的分页或刚上传的素材，托盘按 ID 在所有已知来源里找回缩略图。
    const itemById = new Map<string, AssetLibraryPickerItem>();
    for (const item of [...pickedRemoteRef.current.values(), ...remoteItems, ...allItems]) itemById.set(item.id, item);
    const trayItems = selectedIds.map((id) => itemById.get(id)).filter((item): item is AssetLibraryPickerItem => Boolean(item));
    const downloadScopeIdentity = `${userId || ""}|${source}|${projectId || ""}`;
    const activeDownloadScopeRef = useRef("");
    const downloadBatchRef = useRef(0);
    useEffect(() => {
        activeDownloadScopeRef.current = open ? downloadScopeIdentity : "";
        if (!open) setDownloading(false);
        return () => {
            activeDownloadScopeRef.current = "";
            downloadBatchRef.current += 1;
        };
    }, [open, downloadScopeIdentity]);

    const pickerDownloadCandidate = (item: AssetLibraryPickerItem): AssetDownloadCandidate => {
        const useItemImageSource = !item.asset || item.asset.kind === "image" || item.asset.kind === "entity";
        return {
            title: item.title,
            mediaType: item.mediaKind,
            storageKey: useItemImageSource ? item.imageStorageKey : undefined,
            url: useItemImageSource ? item.imageUrl : undefined,
            asset: item.asset,
            external: item.external,
        };
    };
    const downloadableTrayDownloads = trayItems.map((item) => resolveAssetMediaDownload(pickerDownloadCandidate(item))).filter((entry): entry is NonNullable<typeof entry> => Boolean(entry));
    const downloadableSelectedCount = downloadableTrayDownloads.length;
    const downloadSelected = async () => {
        if (working || downloading || !trayItems.length) return;
        if (!downloadableTrayDownloads.length) {
            message.warning("所选素材没有可下载的媒体文件");
            return;
        }
        const scope = getActiveUserScope();
        const batchId = ++downloadBatchRef.current;
        const isCurrent = () => batchId === downloadBatchRef.current && activeDownloadScopeRef.current === downloadScopeIdentity && scope === getActiveUserScope();
        const skipped = trayItems.length - downloadableTrayDownloads.length;
        setDownloading(true);
        setError("");
        try {
            const result = await downloadBrowserMediaBatch(deduplicateDownloadFileNames(downloadableTrayDownloads), isCurrent);
            if (result.cancelled || !isCurrent()) return;
            const notice = formatAssetBatchDownloadNotice({ started: result.started, failures: result.failures, skipped });
            if (notice.level === "error") setError(notice.text);
            message[notice.level]?.(notice.text);
        } catch (cause) {
            if (isCurrent()) {
                const text = cause instanceof Error ? cause.message : "下载失败，请重试";
                setError(text);
                message.error?.(text);
            }
        } finally {
            if (batchId === downloadBatchRef.current) setDownloading(false);
        }
    };

    const totalCount = effectivePagination ? effectivePagination.total : visibleItems.length;
    const localSourceCount = remoteEnabled && !remoteQuery.isError ? (remoteQuery.isPlaceholderData || !remoteQuery.data ? "…" : remoteQuery.data.total) : filterPickerItems(localItems, category, folderId, keyword, remoteKind || mediaKind).length;
    const officialSourceCount = officialQuery.isPlaceholderData || !officialQuery.data ? "…" : officialQuery.data.total;
    const footerHint = source === "local" && remoteEnabled && remoteQuery.isError ? t("library.picker.remoteUnavailable") : footerNote;
    // 已按分类筛选时卡片上的分类都一样，只在混合列表里显示。
    const showCardCategory = category === "all" || isRecycleBin;
    const currentPage = effectivePagination?.current;
    useEffect(() => {
        gridWrapRef.current?.scrollTo({ top: 0 });
    }, [currentPage]);

    return (
        <AppModal
            centered
            open={open}
            aria-label={quick ? title : undefined}
            footer={null}
            title={null}
            destroyOnHidden
            closable={!working}
            mask={{ closable: !working }}
            keyboard={!working}
            onCancel={() => {
                if (!working) onClose();
            }}
            className="workspace-modal workspace-modal-wide asset-library-picker-modal"
            flush
        >
            <div
                className={cn("asset-picker-shell", quick && "asset-picker-quick")}
                data-asset-picker-surface={surfaceTone}
                data-canvas-no-zoom
                onKeyDown={(event) => {
                    if (!quick || working || !selectedIds.length || event.defaultPrevented || event.repeat || event.nativeEvent.isComposing) return;
                    if (event.key !== "Enter" || !(event.metaKey || event.ctrlKey) || event.altKey || event.shiftKey) return;
                    const target = event.target;
                    if (!(target instanceof HTMLElement) || !event.currentTarget.contains(target) || target.isContentEditable || target.closest("input, textarea, select, [role=combobox]")) return;
                    event.preventDefault();
                    event.stopPropagation();
                    void confirm();
                }}
                onDragOver={(event) => {
                    if (!quickPick || !event.dataTransfer.types.includes("Files")) return;
                    event.preventDefault();
                    event.stopPropagation();
                    const allowed = Boolean(activeUpload) && !working;
                    event.dataTransfer.dropEffect = allowed ? "copy" : "none";
                    setDraggingFile(allowed);
                }}
                onDragLeave={(event) => {
                    if (draggingFile && !(event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget))) setDraggingFile(false);
                }}
                onDrop={(event) => {
                    if (!quickPick || !event.dataTransfer.types.includes("Files")) return;
                    event.preventDefault();
                    event.stopPropagation();
                    setDraggingFile(false);
                    if (activeUpload) void handleUpload(event.dataTransfer.files);
                }}
            >
                {quick && draggingFile && (
                    <div className="asset-picker-drop" role="status">
                        <Upload aria-hidden />
                        {quick.dropLabel}
                    </div>
                )}
                <header className="asset-picker-toolbar">
                    <span className="asset-picker-heading-icon" aria-hidden="true">
                        {isRecycleBin ? <Trash2 /> : quick && remoteKind === "video" ? <Video /> : quick && remoteKind === "image" ? <ImageIcon /> : <FolderOpen />}
                    </span>
                    <div className="asset-picker-heading">
                        <div className="asset-picker-heading-copy">
                            {!quick && <span>{eyebrow}</span>}
                            <strong className="asset-picker-title">{isRecycleBin ? t("library.picker.recycleBin") : title}</strong>
                            {quick && <span>{quick.nextStep}</span>}
                        </div>
                    </div>
                    <label className="asset-picker-search">
                        <Search aria-hidden />
                        <input value={keyword} onChange={(event) => setKeyword(event.target.value)} placeholder={t("library.picker.searchPlaceholder")} aria-label={t("library.picker.search")} />
                    </label>
                </header>
                <div className="asset-picker-body">
                    <nav className="asset-picker-categories" aria-label={t("library.picker.categories")}>
                        {!projectId && !workspaceTeamId ? (
                            <div className="asset-picker-source-tabs" role="tablist" aria-label="素材来源">
                                <button type="button" role="tab" aria-selected={source === "local"} className={cn("asset-picker-source-tab", source === "local" && "is-active")} onClick={() => selectSource("local")}>
                                    <HardDrive aria-hidden="true" />
                                    <span>{t("library.picker.sourceLocal")}</span>
                                    <em>{localSourceCount}</em>
                                </button>
                                {officialAvailable ? (
                                    <button type="button" role="tab" aria-selected={source === "official"} className={cn("asset-picker-source-tab", source === "official" && "is-active")} onClick={() => selectSource("official")}>
                                        <LibraryBig aria-hidden="true" />
                                        <span>官方素材</span>
                                        <em>{officialSourceCount}</em>
                                    </button>
                                ) : null}
                                {hasPluginSource ? (
                                    <Dropdown
                                        trigger={["click"]}
                                        placement="bottomLeft"
                                        rootClassName="asset-picker-source-dropdown"
                                        onOpenChange={setSourceMenuOpen}
                                        menu={{
                                            selectedKeys: source === "plugin" ? [source] : [],
                                            items: [
                                                {
                                                    key: "plugin",
                                                    icon: <Puzzle aria-hidden="true" />,
                                                    label: (
                                                        <span className="asset-picker-source-menu-label">
                                                            <span>{t("library.picker.sourcePlugin")}</span>
                                                            <em>{pluginItems.length}</em>
                                                        </span>
                                                    ),
                                                },
                                            ],
                                            onClick: ({ key }) => {
                                                if (key === "plugin") selectSource("plugin");
                                            },
                                        }}
                                    >
                                        <button type="button" className={cn("asset-picker-source-tab asset-picker-source-tab-secondary", source === "plugin" && "is-active")} aria-haspopup="menu" aria-expanded={sourceMenuOpen}>
                                            <Puzzle aria-hidden="true" />
                                            <span>{t("library.picker.sourcePlugin")}</span>
                                            <ChevronDown aria-hidden="true" />
                                        </button>
                                    </Dropdown>
                                ) : null}
                            </div>
                        ) : null}
                        {mediaKindOptions.length > 1 && !isRecycleBin ? (
                            <>
                                <span className="asset-picker-nav-label">{t("library.picker.mediaKind")}</span>
                                {(["all", ...mediaKindOptions] as const).map((value) => (
                                    <button key={value} type="button" className={cn("assets-filter-item", mediaKind === value && "is-active")} aria-pressed={mediaKind === value} onClick={() => setMediaKind(value)}>
                                        <span className="assets-filter-item-label">{value === "all" ? t("library.picker.allKinds") : ASSET_PICKER_MEDIA_KIND_LABELS[value]}</span>
                                    </button>
                                ))}
                            </>
                        ) : null}
                        {sourceFolders.length ? (
                            <>
                                <span className="asset-picker-nav-label">{t("library.picker.folders")}</span>
                                <button type="button" className={cn("assets-filter-item", folderId === "all" && "is-active")} aria-pressed={folderId === "all"} onClick={() => setFolderId("all")}>
                                    <span className="assets-filter-item-label">{t("library.picker.allFolders")}</span>
                                    <span className="assets-filter-count">{sourceItems.length}</span>
                                </button>
                                {renderPickerFolders(sourceFolders, activeSourceItems, folderId, setFolderId)}
                            </>
                        ) : null}
                        {showCategories ? (
                            <>
                                <span className="asset-picker-nav-label">{t("library.picker.category")}</span>
                                {normalCategories.map((value) => (
                                    <button key={value} type="button" className={cn("assets-filter-item", category === value && "is-active")} aria-pressed={category === value} onClick={() => setCategory(value)}>
                                        <span className="assets-filter-item-label">{categoryLabels[value] || (value === "all" ? t("library.picker.allAssets") : t("library.picker.other"))}</span>
                                        {!projectId ? <span className="assets-filter-count">{countFor(value)}</span> : null}
                                    </button>
                                ))}
                                {!projectId && (archivedCount > 0 || remoteEnabled) ? (
                                    <div className="asset-picker-recycle">
                                        <button type="button" className={cn("assets-filter-item", category === "archived" && "is-active")} aria-pressed={category === "archived"} onClick={() => setCategory("archived")}>
                                            <span className="assets-filter-item-label flex items-center gap-2">
                                                <Trash2 className="size-3.5" />
                                                <span>{t("library.picker.recycleBin")}</span>
                                            </span>
                                            <span className="assets-filter-count">{archivedCount}</span>
                                        </button>
                                    </div>
                                ) : null}
                            </>
                        ) : null}
                    </nav>
                    <div className="asset-picker-main">
                        <div ref={gridWrapRef} className="asset-picker-grid-wrap" data-canvas-wheel-scroll>
                            {source === "official" && officialQuery.isError ? (
                                <div className="asset-picker-empty" role="alert">
                                    <LibraryBig />
                                    <strong>官方素材读取失败</strong>
                                    <span>{officialQuery.error instanceof Error ? officialQuery.error.message : "管理员可能暂时停用了官方素材库，请稍后重试。"}</span>
                                    <Button onClick={() => void officialQuery.refetch()}>重试</Button>
                                </div>
                            ) : source === "official" && officialQuery.isFetching ? (
                                <div className="asset-picker-empty">
                                    <LoaderCircle className="animate-spin" />
                                    <strong>正在读取官方素材</strong>
                                    <span>官方图片和视频会按页加载。</span>
                                </div>
                            ) : source === "official" && officialQuery.data?.items?.length ? (
                                <div className="asset-picker-grid">
                                    {officialQuery.data.items.map((item) => {
                                        const imported = importedOfficialIds.has(item.id) ? importedPickerItems.find((entry) => entry.officialAsset?.id === item.id || (entry.asset?.metadata?.officialAssetId || entry.id) === item.id) : undefined;
                                        return imported ? (
                                            <PickerCard key={item.id} item={imported} selected={selected.has(imported.id)} onToggle={() => toggle(imported)} />
                                        ) : (
                                            <OfficialPickerCard key={item.id} item={item} importing={importingOfficialId === item.id} onImport={() => void handleOfficialImport(item)} projectId={projectId} />
                                        );
                                    })}
                                </div>
                            ) : source === "official" ? (
                                <div className="asset-picker-empty">
                                    <LibraryBig />
                                    <strong>{emptyTitle}</strong>
                                    <span>{emptyDescription}</span>
                                </div>
                            ) : source === "local" && remoteEnabled && remoteQuery.isError && !localItems.length ? (
                                <div className="asset-picker-empty" role="alert">
                                    <FolderOpen />
                                    <strong>{t("library.picker.loadFailedTitle")}</strong>
                                    <span>{t("library.picker.loadFailedDescription")}</span>
                                    <Button onClick={() => void remoteQuery.refetch()}>{t("common.retry")}</Button>
                                </div>
                            ) : loading || (source === "local" && remoteEnabled && remoteQuery.isPending) || (refreshing && !visibleItems.length) ? (
                                // 首次读取或切换后还没有可显示的条目：骨架卡片占位，不再整块换成转圈。
                                <div className="asset-picker-grid" aria-busy="true" aria-label={t("library.picker.loadingTitle")}>
                                    {Array.from({ length: PICKER_SKELETON_CARDS }, (_, index) => (
                                        <PickerCardSkeleton key={index} />
                                    ))}
                                </div>
                            ) : visibleItems.length ? (
                                // 翻页、切分类时保留上一屏并调暗，新数据到达后替换，不闪空白。
                                <div className="asset-picker-grid" data-refreshing={refreshing || undefined} aria-busy={refreshing || undefined}>
                                    {visibleItems.map((item) => (
                                        <PickerCard key={item.id} item={item} categoryLabel={showCardCategory ? categoryLabels[item.category] : undefined} selected={selected.has(item.id)} onToggle={() => toggle(item)} />
                                    ))}
                                </div>
                            ) : (
                                <div className="asset-picker-empty">
                                    <FolderOpen />
                                    <strong>{isRecycleBin ? t("library.picker.recycleBinEmpty") : emptyTitle}</strong>
                                    <span>{isRecycleBin ? t("library.picker.recycleBinDescription") : activeUpload && !quick ? t("library.picker.emptyUploadDescription") : emptyDescription}</span>
                                </div>
                            )}
                        </div>
                        {source === "official" ? (
                            <PaginationBar
                                alwaysShow
                                className="asset-picker-pagination"
                                current={officialPage}
                                pageSize={officialPageSize}
                                total={officialQuery.data?.total ?? 0}
                                itemLabel={t("library.picker.itemUnit")}
                                pageSizeOptions={[20, 40, 80]}
                                onChange={(nextPage, nextPageSize) => {
                                    setOfficialPage(nextPage);
                                    setOfficialPageSize(nextPageSize);
                                }}
                            />
                        ) : effectivePagination ? (
                            <PaginationBar
                                alwaysShow
                                className="asset-picker-pagination"
                                current={effectivePagination.current}
                                pageSize={effectivePagination.pageSize}
                                total={effectivePagination.total}
                                itemLabel={t("library.picker.itemUnit")}
                                pageSizeOptions={[20, 40, 80]}
                                onChange={effectivePagination.onChange}
                            />
                        ) : null}
                    </div>
                </div>
                <footer className="asset-picker-footer">
                    {activeUpload ? (
                        <>
                            <input ref={uploadInputRef} type="file" hidden accept={activeUpload.accept} multiple={multiple} onChange={(event) => void handleUpload(event.target.files)} />
                            <button type="button" className="asset-picker-upload" onClick={() => uploadInputRef.current?.click()} disabled={working} aria-busy={uploading} title={uploading ? undefined : activeUpload.description}>
                                {uploading ? <LoaderCircle className="animate-spin" /> : <Upload />}
                                <span>
                                    <strong>{uploading ? t("library.picker.uploading", { count: uploadingCount }) : t("library.picker.upload")}</strong>
                                    <small>{uploading ? t("library.picker.uploadingHint") : activeUpload.description}</small>
                                </span>
                            </button>
                        </>
                    ) : null}
                    <div className="asset-picker-tray" role="group" aria-label={t("library.picker.count", { selected: selectedIds.length, total: totalCount })}>
                        {trayItems.length ? (
                            trayItems.map((item) => (
                                <button
                                    key={item.id}
                                    type="button"
                                    className="asset-picker-tray-item"
                                    title={item.title}
                                    aria-label={item.title}
                                    disabled={working}
                                    onClick={() =>
                                        setSelected((current) => {
                                            const next = new Set(current);
                                            next.delete(item.id);
                                            return next;
                                        })
                                    }
                                >
                                    <PickerThumb item={item} />
                                    <span className="asset-picker-tray-remove" aria-hidden="true">
                                        <X />
                                    </span>
                                </button>
                            ))
                        ) : footerHint ? (
                            <span className="asset-picker-footer-note">{footerHint}</span>
                        ) : null}
                    </div>
                    <span className="asset-picker-count" aria-live={quick ? "polite" : undefined}>
                        {t("library.picker.count", { selected: selectedIds.length, total: totalCount })}
                    </span>
                    {error ? (
                        <span className="asset-picker-footer-error" role="alert">
                            {error}
                        </span>
                    ) : null}
                    <div className="asset-picker-actions">
                        {isRecycleBin ? (
                            <>
                                <Popconfirm
                                    title={remoteEnabled ? t("library.picker.confirmDeletePage") : t("library.picker.confirmEmptyRecycleBin")}
                                    description={t("library.picker.deleteDescription")}
                                    onConfirm={handleEmptyRecycleBin}
                                    okText={t("common.delete")}
                                    okButtonProps={{ danger: true }}
                                    cancelText={t("common.cancel")}
                                >
                                    <Button type="text" danger disabled={working || !archivedCount}>
                                        {remoteEnabled ? t("library.picker.deletePage") : t("library.picker.emptyRecycleBin")}
                                    </Button>
                                </Popconfirm>
                                <Popconfirm title={t("library.picker.confirmDeleteSelected")} onConfirm={handleDeleteSelected} okText={t("common.delete")} okButtonProps={{ danger: true }} cancelText={t("common.cancel")}>
                                    <Button type="text" danger disabled={working || !archivedSelectedIds.length}>
                                        {t("library.picker.deletePermanently")}
                                    </Button>
                                </Popconfirm>
                                <Button type="text" onClick={onClose} disabled={working}>
                                    {t("common.close")}
                                </Button>
                                <Button type="primary" icon={<RotateCcw className="size-3.5" />} disabled={working || !archivedSelectedIds.length} loading={working} onClick={handleRestoreSelected}>
                                    {archivedSelectedIds.length ? t("library.picker.restoreSelectedWithCount", { count: archivedSelectedIds.length }) : t("library.picker.restoreSelected")}
                                </Button>
                            </>
                        ) : (
                            <>
                                {onFolderAction && folderId !== "all" && (folderActionSource !== "local" || source === "local") ? (
                                    <Button type="text" icon={<FolderOpen />} disabled={working || downloading} onClick={() => void runFolderAction()}>
                                        {folderActionLabel}
                                    </Button>
                                ) : null}
                                {selectedIds.length > 0 ? (
                                    <Button
                                        type="text"
                                        icon={<Download className="size-3.5" />}
                                        loading={downloading}
                                        disabled={working || downloading || !downloadableSelectedCount}
                                        title={downloadableSelectedCount ? (downloadableSelectedCount === trayItems.length ? `下载已选 ${downloadableSelectedCount} 项素材` : `下载其中可下载的 ${downloadableSelectedCount} 项素材`) : "所选素材暂不支持下载"}
                                        onClick={() => void downloadSelected()}
                                    >
                                        下载{downloadableSelectedCount > 1 ? `（${downloadableSelectedCount}）` : ""}
                                    </Button>
                                ) : null}
                                <Button type="text" onClick={onClose} disabled={working}>
                                    {t("common.cancel")}
                                </Button>
                                <Button type="primary" icon={<Check />} disabled={working || !selectedIds.length} loading={working && !uploading} aria-keyshortcuts={quick ? "Control+Enter Meta+Enter" : undefined} onClick={() => void confirm()}>
                                    {confirmLabel(selectedIds.length)}
                                    {quick && <Kbd aria-hidden>{typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ ↵" : "Ctrl ↵"}</Kbd>}
                                </Button>
                            </>
                        )}
                    </div>
                </footer>
            </div>
        </AppModal>
    );
}

export function remoteAssetToPickerItem(asset: Asset, known: AssetLibraryPickerItem | undefined, acceptRemoteItems: boolean, disabledReason?: string): AssetLibraryPickerItem {
    return {
        id: asset.id,
        title: asset.title,
        category: asset.category || "other",
        archived: asset.status === "archived",
        kindLabel: translate(
            asset.kind === "image"
                ? "library.picker.kind.image"
                : asset.kind === "video"
                  ? "library.picker.kind.video"
                  : asset.kind === "audio"
                    ? "library.picker.kind.audio"
                    : asset.kind === "entity"
                      ? "library.picker.kind.character"
                      : "library.picker.kind.text",
        ),
        searchText: (asset.tags ?? []).join(" "),
        ...known,
        disabledReason: known?.disabledReason || (!known && !acceptRemoteItems ? translate("library.picker.notApplicable") : disabledReason),
        asset,
        remoteAssetId: asset.id,
    };
}

function projectImageToPickerItem(asset: ProjectAsset): AssetLibraryPickerItem {
    return {
        id: asset.id,
        remoteAssetId: asset.id,
        title: asset.title,
        category: asset.category,
        kindLabel: translate("library.picker.kind.image"),
        mediaKind: "image",
        imageStorageKey: asset.storageKey,
        disabledReason: asset.status === "archived" ? "此素材已归档，请先在素材库恢复" : asset.mediaType !== "image" || !asset.storageKey ? "此素材没有可引用的图片" : undefined,
    };
}

// 角色卡、3D 模型等非媒体条目没有媒体类型，媒体筛选生效时不参与匹配。
export function pickerItemMediaKind(item: AssetLibraryPickerItem): AssetPickerMediaKind | undefined {
    if (item.mediaKind) return item.mediaKind;
    const kind = item.external?.item.kind || item.asset?.kind;
    return kind === "image" || kind === "video" || kind === "audio" || kind === "text" ? kind : undefined;
}

function OfficialPickerCard({ item, importing, onImport, projectId }: { item: OfficialAsset; importing: boolean; onImport: () => void; projectId?: string }) {
    return (
        <AssetLibraryCard className="asset-picker-card relative">
            <div className="assets-cover asset-picker-card-media">
                <CachedResourceImage eager storageKey={item.coverStorageKey} alt={item.title} decoding="async" fallback={<div className="assets-cover-fallback">{item.mediaType === "video" ? <Video /> : <ImageIcon />}</div>} />
                <span className="assets-cover-vignette" aria-hidden="true" />
                <span className="assets-cover-badges">
                    <span className="assets-cover-badge is-kind">官方{item.mediaType === "video" ? "视频" : "图片"}</span>
                </span>
            </div>
            <div className="asset-picker-card-copy">
                <strong>{item.title}</strong>
                <span>
                    {assetCategoryLabel(item.category)}
                    {item.sourceName ? ` · ${item.sourceName}` : ""}
                </span>
                {item.licenseNote || item.usageNote ? (
                    <span className="flex items-center gap-1">
                        <Info className="size-3" />
                        {item.licenseNote || item.usageNote}
                    </span>
                ) : null}
            </div>
            <div className="flex gap-2 px-3 pb-3">
                <Button type="primary" size="small" loading={importing} onClick={onImport}>
                    {projectId ? "加入当前项目" : "加入素材库"}
                </Button>
            </div>
        </AssetLibraryCard>
    );
}

type PickerMediaState = "loading" | "loaded" | "error";

function PickerCard({ item, categoryLabel, selected, onToggle }: { item: AssetLibraryPickerItem; categoryLabel?: string; selected: boolean; onToggle: () => void }) {
    const { t } = useTranslation();
    const disabled = Boolean(item.disabledReason);
    const hasImage = Boolean(item.imageUrl || item.imageStorageKey);
    const drawnCover = item.asset?.kind === "entity" || (item.asset?.kind === "audio" && !hasImage);
    // 图片和视频首帧到达前显示扫光，到达后淡入；角色卡和波形是本地绘制的封面，不需要等待。
    // 没有可加载媒体时组件直接渲染占位图标，CSS 会按占位元素关闭扫光。
    const [mediaState, setMediaState] = useState<PickerMediaState>(drawnCover ? "loaded" : "loading");
    const markLoaded = () => setMediaState("loaded");
    const markFailed = () => setMediaState("error");
    const fallback = <span className="asset-picker-card-fallback">{kindIcon(item)}</span>;
    const meta = item.description || categoryLabel;
    return (
        <AssetLibraryCard selected={selected} className={cn("asset-picker-card", disabled && "is-disabled")}>
            <button type="button" className="asset-picker-card-action" onClick={onToggle} disabled={disabled} aria-pressed={selected} title={item.disabledReason || item.title}>
                <span className="asset-picker-card-media" data-state={mediaState}>
                    {item.officialAsset ? (
                        <CachedResourceImage eager storageKey={item.officialAsset.coverStorageKey} alt={item.title} fallback={fallback} loadingFallback={null} onLoad={markLoaded} onError={markFailed} />
                    ) : item.asset?.kind === "entity" ? (
                        <CharacterAssetCover asset={item.asset} />
                    ) : item.asset?.kind === "audio" && !hasImage ? (
                        <AudioWaveArt seed={item.asset.id} />
                    ) : hasImage ? (
                        <CachedResourceImage
                            eager
                            storageKey={item.imageStorageKey}
                            src={item.imageUrl}
                            alt={item.title}
                            loading="lazy"
                            decoding="async"
                            className={item.imageFit === "contain" ? "is-contain" : undefined}
                            fallback={fallback}
                            loadingFallback={null}
                            onLoad={markLoaded}
                            onError={markFailed}
                        />
                    ) : (
                        <AssetMediaPreview asset={item.asset} alt={item.title} fallback={fallback} loadingFallback={null} onLoad={markLoaded} onError={markFailed} />
                    )}
                    <span className="asset-picker-card-kind" aria-hidden="true">
                        {kindIcon(item)}
                        <span>{item.kindLabel}</span>
                    </span>
                    <span className="asset-picker-card-check" aria-hidden="true">
                        <Check strokeWidth={3} />
                    </span>
                    {item.disabledReason ? <span className="asset-picker-card-lock">{item.disabledReason}</span> : null}
                </span>
                <span className="asset-picker-card-copy">
                    <strong>{item.title || t("library.picker.untitled")}</strong>
                    {meta ? <span>{meta}</span> : null}
                </span>
            </button>
            {item.asset?.kind === "audio" && !disabled ? (
                // 与封面同尺寸的覆盖层：试听按钮落在封面左下角，又不嵌套在选择按钮里。
                <span className="asset-picker-card-overlay">
                    <AudioPlayButton asset={item.asset} className="pointer-events-auto absolute bottom-2 left-2 !size-8" />
                </span>
            ) : null}
        </AssetLibraryCard>
    );
}

function PickerCardSkeleton() {
    return (
        <div className="asset-picker-card is-skeleton" aria-hidden="true">
            <span className="asset-picker-card-media" data-state="loading" />
            <span className="asset-picker-card-copy">
                <span className="asset-picker-skeleton-line" />
                <span className="asset-picker-skeleton-line is-sm" />
            </span>
        </div>
    );
}

/** 底部已选托盘的小缩略图：只取静态封面，视频和音频没有封面时显示类型图标。 */
function PickerThumb({ item }: { item: AssetLibraryPickerItem }) {
    const asset = item.asset;
    const src = item.imageUrl || asset?.coverUrl || (asset?.kind === "image" ? asset.data.dataUrl : "") || "";
    const storageKey = item.imageStorageKey || (asset?.kind === "image" ? asset.data.storageKey : asset?.kind === "entity" ? asset.data.coverStorageKey : undefined);
    const fallback = <span className="asset-picker-tray-fallback">{kindIcon(item)}</span>;
    if (!src && !storageKey) return fallback;
    return <CachedResourceImage storageKey={storageKey} src={src} alt="" loading="lazy" decoding="async" draggable={false} fallback={fallback} loadingFallback={null} />;
}

function renderPickerFolders(folders: AssetLibraryPickerFolder[], items: AssetLibraryPickerItem[], selectedId: string, onSelect: (folderId: string) => void, parentId = "", depth = 0, visited: ReadonlySet<string> = new Set()): ReactNode {
    if (depth >= 8) return null;
    return folders
        .filter((folder) => (folder.parentId || "") === parentId && !visited.has(folder.id))
        .map((folder) => {
            const nextVisited = new Set(visited).add(folder.id);
            return (
                <span key={folder.id} className="contents">
                    <button
                        type="button"
                        className={cn("assets-filter-item", selectedId === folder.id && "is-active")}
                        aria-pressed={selectedId === folder.id}
                        onClick={() => onSelect(folder.id)}
                        style={{ paddingLeft: `calc(var(--space-3) + ${depth} * var(--space-3))` }}
                    >
                        <span className="assets-filter-item-label" title={folder.name}>
                            {folder.name}
                        </span>
                        <span className="assets-filter-count">{items.filter((item) => item.folderId === folder.id).length}</span>
                    </button>
                    {renderPickerFolders(folders, items, selectedId, onSelect, folder.id, depth + 1, nextVisited)}
                </span>
            );
        });
}

// 优先按素材类型选图标；kindLabel 已随界面语言翻译，只为未带类型的调用方保留中文标签兜底。
function kindIcon(item: AssetLibraryPickerItem): ReactNode {
    const kind = item.asset?.kind || item.external?.item.kind || item.mediaKind;
    if (kind === "entity") return <UserRound />;
    if (kind === "video") return <Video />;
    if (kind === "audio") return <Music2 />;
    if (kind === "text") return <FileText />;
    if (kind) return <ImageIcon />;
    const label = item.kindLabel;
    if (label.includes("角色")) return <UserRound />;
    if (label.includes("视频")) return <Video />;
    if (label.includes("音频")) return <Music2 />;
    if (label.includes("文本")) return <FileText />;
    return <ImageIcon />;
}
