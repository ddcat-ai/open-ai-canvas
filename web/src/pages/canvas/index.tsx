import { workspaceTeamId } from "@/lib/workspace-routes";
import { useCloudCanvasRoute } from "@/components/canvas/cloud-canvas-workspace";
import { migrateCanvasNodeModel } from "@/lib/canvas/migrate-canvas-node-model";
import { lazy, startTransition, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";
import { infiniteQueryOptions, keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { App, Button, Dropdown, Modal } from "antd";
import { Select } from "@/components/ui/base/select";
import { ArrowDownAZ, Clock3, Download, FileUp, History, ListFilter, LoaderCircle, Plus, SlidersHorizontal } from "lucide-react";
import { ListSearchInput } from "@/components/ui/base/list-search-input";

import { CollectionGrid, PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { CollectionToolbar } from "@/components/layout/collection-toolbar";
import { WorkspaceErrorState, WorkspaceLoadingState, WorkspaceNoResultsState, WorkspaceState } from "@/components/layout/workspace-state";

import { readZip } from "@/lib/zip";
import { setMediaBlob } from "@/services/file-storage";
import { setImageBlob } from "@/services/image-storage";
import { CanvasFolderCard } from "@/components/canvas/canvas-folder-card";
import { CanvasHistoryDrawer } from "@/components/canvas/canvas-history-drawer";
import type { CanvasExportFile } from "@/types/canvas-export";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { canvasDraftNavigationState, flushCanvasStorePersistence, useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useCanvasUiStore } from "@/stores/canvas/use-canvas-ui-store";
import { useCanvasTransferStore } from "@/stores/canvas/use-canvas-transfer-store";
import { useCanvasExport } from "@/components/canvas/use-canvas-export";
import { resetGenerationTaskMetadata } from "@/lib/canvas/canvas-task-state";
import { saveCanvasDrawing, type CanvasDrawingRenderDraft } from "@/lib/canvas/canvas-drawing-storage";
import { hasRemoteUserDataSyncSession, loadCanvasProjectForEditing, saveRemoteUserDataNow, scheduleRemoteUserDataSync } from "@/services/user-data-sync";
import { listRemoteCanvasProjectsPage, type CanvasLibrarySummary } from "@/services/api/user-data";
import { useUserStore } from "@/stores/use-user-store";
import { listProjects } from "@/services/api/projects";
import { loadCanvasProjectPage } from "@/lib/workspace-route-modules";
import { resourceFileUrl, resourceStorageKey, uploadResourceFile } from "@/services/api/resources";
import { primeResourceBlobCache } from "@/services/resource-blob-cache";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";
import { ensureCanvasNodeAsset } from "@/services/project-asset-sync";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { trackSiteTrafficAction } from "@/services/site-traffic";

const CanvasDeleteProjectsDialog = lazy(() => import("@/components/canvas/canvas-delete-projects-dialog").then((module) => ({ default: module.CanvasDeleteProjectsDialog })));
// 画布网格最多五列。先挂载一行，再通过原来的滚动哨兵补齐可视区域。
const CANVAS_ROW_SIZE = 5;

export function canvasLibraryQueryOptions(userId: string | undefined, projectFilter = "all", sort = "updated", debouncedKeyword = "") {
    return infiniteQueryOptions({
        queryKey: ["canvas-library", userId, projectFilter, sort, debouncedKeyword],
        queryFn: ({ pageParam, signal }) => listRemoteCanvasProjectsPage({ page: pageParam, pageSize: 40, projectId: projectFilter, sort, query: debouncedKeyword, signal }),
        initialPageParam: 1,
        getNextPageParam: (last) => (last.hasMore ? last.page + 1 : undefined),
        staleTime: 60_000,
        gcTime: 10 * 60 * 1000,
        refetchOnWindowFocus: false,
    });
}

export default function CanvasPage() {
    const { message } = App.useApp();
    const { exporting, exportProjects, canTransfer, transferHint } = useCanvasExport();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const navigate = useNavigate();
    const { isCommerce, libraryPath } = useCloudCanvasRoute();
    const { state } = useLocation();
    const [searchParams] = useSearchParams();
    const inputRef = useRef<HTMLInputElement>(null);
    const autoOpenRef = useRef(false);
    const [keyword, setKeyword] = useState("");
    const [sort, setSort] = useState<"updated" | "name" | "nodes">("updated");
    const [projectFilter, setProjectFilter] = useState("all");
    const loadMoreRef = useRef<HTMLDivElement>(null);
    const [openingProjectId, setOpeningProjectId] = useState("");
    const openingProjectIdRef = useRef("");
    const hydrated = useCanvasStore((state) => state.hydrated);
    const localProjects = useCanvasStore((state) => state.projects);
    const userId = useUserStore((state) => state.user?.id);
    const returning = Boolean(state?.fromCanvasEditor) && !isCommerce && !workspaceTeamId;
    const [loadedProjectCount, setLoadedProjectCount] = useState(returning && userId ? CANVAS_ROW_SIZE : 50);
    const sessionHydrated = useUserStore((state) => state.hydrated);
    const [debouncedKeyword, setDebouncedKeyword] = useState("");
    useEffect(() => {
        const timer = window.setTimeout(() => setDebouncedKeyword(keyword.trim()), 250);
        return () => window.clearTimeout(timer);
    }, [keyword]);
    const libraryQuery = useInfiniteQuery({
        ...canvasLibraryQueryOptions(userId, projectFilter, sort, debouncedKeyword),
        placeholderData: (previousData, previousQuery) => (sessionHydrated && previousQuery?.queryKey[1] === userId ? keepPreviousData(previousData) : undefined),
        enabled: Boolean(userId) && sessionHydrated,
    });
    const localSummaries = useMemo<CanvasLibrarySummary[]>(() => {
        if (userId) return [];
        const list = localProjects.map((project) => ({
            ...project,
            nodeCount: project.nodes.length,
            previewNodes: project.nodes.filter((node) => node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Video).slice(0, 4),
        }));
        list.sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime());
        return list;
    }, [localProjects, userId]);
    const projects = useMemo<CanvasLibrarySummary[]>(() => {
        // 登录后的列表由服务端筛选和分页，本机缓存不能冒充查询结果。
        if (userId) return sessionHydrated ? (libraryQuery.data?.pages.flatMap((page) => page.projects) ?? []) : [];
        return sessionHydrated && hydrated ? localSummaries : [];
    }, [libraryQuery.data, localSummaries, userId, sessionHydrated, hydrated]);
    const totalProjects = userId ? (libraryQuery.data?.pages[0]?.total ?? 0) : projects.length;
    const importProject = useCanvasStore((state) => state.importProject);
    const selectedIds = useCanvasUiStore((state) => state.selectedProjectIds);
    const deleteDialogOpen = useCanvasUiStore((state) => state.deleteProjectIds.length > 0);
    const setDeleteIds = useCanvasUiStore((state) => state.setDeleteProjectIds);
    const updateProject = useCanvasStore((state) => state.updateProject);
    // undefined 表示从未打开，首屏不构建历史时间线。打开过后保留筛选和关闭动画。
    const [historyOpen, setHistoryOpen] = useState<boolean>();
    const [associationOpen, setAssociationOpen] = useState<boolean>();
    const [associationProjectId, setAssociationProjectId] = useState("");
    const projectQuery = useQuery({ queryKey: ["projects"], queryFn: () => listProjects(), enabled: !workspaceTeamId });

    const mode = searchParams.get("mode");
    const agentMode = mode === "new" || mode === "recent" || mode === "choose";
    const handoffMode = mode === "handoff";
    const forwardedQuery = agentMode || handoffMode || searchParams.get("agent") === "1" ? `?${searchParams.toString()}` : "";
    const preloadProject = useCallback(() => {
        void loadCanvasProjectPage().catch(() => undefined);
    }, []);
    const enterProject = useCallback(
        (id: string) => {
            if (openingProjectIdRef.current) return;
            openingProjectIdRef.current = id;
            setOpeningProjectId(id);
            preloadProject();
            window.requestAnimationFrame(() => navigate(`${libraryPath}/${encodeURIComponent(id)}${forwardedQuery}`, { state: canvasDraftNavigationState(id) }));
        },
        [forwardedQuery, libraryPath, navigate, preloadProject],
    );
    const createAndEnter = () => {
        trackSiteTrafficAction("new_canvas");
        const id = useCanvasStore.getState().createDraftProject(`自由画布 ${projects.length + 1}`);
        enterProject(id);
    };
    const filteredProjects = useMemo(() => {
        if (userId) return projects;
        const query = keyword.trim().toLowerCase();
        const scoped = projects.filter((project) => projectFilter === "all" || (projectFilter === "independent" ? !project.projectId : project.projectId === projectFilter));
        const values = query ? scoped.filter((project) => project.title.toLowerCase().includes(query)) : [...scoped];
        values.sort((a, b) => (sort === "name" ? a.title.localeCompare(b.title, "zh-CN") : sort === "nodes" ? b.nodeCount - a.nodeCount : new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime()));
        return values;
    }, [keyword, projectFilter, projects, sort, userId]);
    const projectNames = useMemo(() => new Map((projectQuery.data?.projects || []).map(({ project }) => [project.id, project.name])), [projectQuery.data]);
    // 滚动只增加需要挂载的卡片数，已展示的行复用原组件和事件处理函数。
    const cards = useMemo(
        () =>
            filteredProjects.map((project) => (
                <CanvasFolderCard
                    key={project.id}
                    project={project}
                    projectName={project.projectId ? projectNames.get(project.projectId) || "未同步项目" : undefined}
                    onClick={() => enterProject(project.id)}
                    onPrefetch={preloadProject}
                    opening={openingProjectId === project.id}
                />
            )),
        [filteredProjects, projectNames, enterProject, preloadProject, openingProjectId],
    );
    const visibleCards = userId && !returning ? cards : cards.slice(0, loadedProjectCount);
    const hasRenderableProjects = visibleCards.length > 0;
    const hasMoreCards = visibleCards.length < cards.length;
    const hasMore = hasMoreCards || Boolean(userId && libraryQuery.hasNextPage);
    const selectedProjects = projects.filter((project) => selectedIds.includes(project.id));
    const projectFilterLabel = projectFilter === "all" ? "全部画布" : projectFilter === "independent" ? "自由画布" : projectNames.get(projectFilter) || "项目画布";
    const sortLabel = sort === "name" ? "按名称" : sort === "nodes" ? "按节点" : "最近更新";
    const projectFilterItems = useMemo(() => [{ key: "all", label: "全部画布" }, { key: "independent", label: "自由画布" }, ...(projectQuery.data?.projects || []).map(({ project }) => ({ key: project.id, label: project.name }))], [projectQuery.data]);
    const sortItems = [
        { key: "updated", label: "最近更新", icon: <Clock3 className="size-3.5" /> },
        { key: "name", label: "按名称", icon: <ArrowDownAZ className="size-3.5" /> },
        { key: "nodes", label: "按节点数量", icon: <ListFilter className="size-3.5" /> },
    ];
    useEffect(() => {
        if (!userId) setLoadedProjectCount(50);
    }, [userId, keyword, projectFilter, sort]);
    useEffect(() => {
        const node = loadMoreRef.current;
        if (!node || !hasMore) return;
        const observer = new IntersectionObserver(
            ([entry]) => {
                if (!entry?.isIntersecting) return;
                if (hasMoreCards) {
                    startTransition(() => setLoadedProjectCount((count) => count + (userId ? CANVAS_ROW_SIZE : 50)));
                } else if (userId) {
                    if (!libraryQuery.isFetchingNextPage && !libraryQuery.isFetchNextPageError) void libraryQuery.fetchNextPage();
                }
            },
            { root: returning ? node.closest(".app-workspace-scroll") : null, rootMargin: "600px" },
        );
        observer.observe(node);
        return () => observer.disconnect();
    }, [returning, visibleCards.length, hasMoreCards, hasMore, userId, libraryQuery.fetchNextPage, libraryQuery.isFetchingNextPage, libraryQuery.isFetchNextPageError]);
    const associateSelected = async (nextProjectId = associationProjectId) => {
        const projectId = nextProjectId || undefined;
        try {
            for (const id of selectedIds) await loadCanvasProjectForEditing(id);
            selectedIds.forEach((id) => updateProject(id, { projectId }));
            await saveRemoteUserDataNow(selectedIds);
            message.success(projectId ? "已加入项目" : "已移出项目，画布仍保留");
            setAssociationOpen(false);
        } catch (error) {
            message.error(error instanceof Error ? `画布关系保存失败：${error.message}` : "画布关系保存失败");
        }
    };
    const exportSelected = async () => {
        await exportProjects(async () => {
            const selected = [];
            for (const id of selectedIds) {
                const project = await loadCanvasProjectForEditing(id);
                if (!project) throw new Error("画布不存在，无法导出");
                selected.push(project);
            }
            return selected;
        }, `${brandName}画布-${selectedIds.length}个画布`);
    };
    const importCanvas = async (file?: File) => {
        if (file) useCanvasTransferStore.getState().openImport({ file });
        if (inputRef.current) inputRef.current.value = "";
    };

    useEffect(() => {
        if (!hydrated || !sessionHydrated || (userId && !libraryQuery.isSuccess) || autoOpenRef.current || (mode !== "new" && mode !== "recent" && mode !== "handoff")) return;
        autoOpenRef.current = true;
        if (mode === "recent" && projects[0]?.id) {
            enterProject(projects[0].id);
            return;
        }
        const id = useCanvasStore.getState().createDraftProject(`自由画布 ${projects.length + 1}`);
        enterProject(id);
    }, [hydrated, message, mode, projects, sessionHydrated, userId, libraryQuery.isSuccess]);

    if (hydrated && !libraryQuery.isError && (mode === "new" || mode === "recent" || mode === "handoff")) return <main className="flex h-full items-center justify-center bg-background text-sm text-stone-500">正在打开画布...</main>;

    return (
        <WorkspacePage className={returning ? "studio-collection-page [&_.canvas-collection-card]:!animate-none [&_.canvas-collection-card_img]:!animate-none" : "studio-collection-page"}>
            <div className="studio-band">
                <PageHeader
                    title={isCommerce ? "电商云画布" : "自由画布"}
                    description={isCommerce ? "当前账号的云画布，与创作模式共用。" : "把镜头、素材和想法留在同一张画布里。"}
                    meta={<span className="app-projects-header-meta">{totalProjects} 个</span>}
                    actions={
                        <div className="collection-header-actions">
                            {isCommerce && (
                                <Link to="/shop/canvas" className="self-center text-sm hover:underline">
                                    返回电商画布首页
                                </Link>
                            )}
                            <Button type="primary" disabled={!hydrated} icon={<Plus />} onClick={createAndEnter}>
                                新建画布
                            </Button>
                            <Button disabled={!hydrated || !canTransfer} title={transferHint} icon={<FileUp />} onClick={() => useCanvasTransferStore.getState().openImport({})}>
                                导入
                            </Button>
                        </div>
                    }
                />

                <CollectionToolbar
                    label="画布浏览工具"
                    active={Boolean(keyword || projectFilter !== "all" || sort !== "updated")}
                    onReset={() => {
                        setKeyword("");
                        setProjectFilter("all");
                        setSort("updated");
                    }}
                    trailing={
                        <Button type="text" icon={<History />} onClick={() => setHistoryOpen(true)}>
                            创作历史
                        </Button>
                    }
                >
                    <ListSearchInput value={keyword} placeholder="搜索画布" aria-label="搜索画布" onValueChange={setKeyword} />
                    {!workspaceTeamId && (
                        <Dropdown trigger={["click"]} placement="bottomLeft" menu={{ items: projectFilterItems, selectedKeys: [projectFilter], onClick: ({ key }) => setProjectFilter(String(key)) }}>
                            <Button icon={<SlidersHorizontal />} aria-label="按所属项目筛选">
                                {projectFilterLabel}
                            </Button>
                        </Dropdown>
                    )}
                    <Dropdown trigger={["click"]} placement="bottomLeft" menu={{ items: sortItems, selectedKeys: [sort], onClick: ({ key }) => setSort(key as typeof sort) }}>
                        <Button icon={sort === "updated" ? <Clock3 /> : sort === "name" ? <ArrowDownAZ /> : <ListFilter />} aria-label="画布排序">
                            {sortLabel}
                        </Button>
                    </Dropdown>
                </CollectionToolbar>
            </div>

            <div className="collection-content">
                {selectedIds.length ? (
                    <div className="collection-selection-bar">
                        <strong className="mr-auto font-medium">已选 {selectedIds.length} 个画布</strong>
                        {!workspaceTeamId && (
                            <Button
                                size="small"
                                disabled={!hydrated || projectQuery.isLoading}
                                onClick={() => {
                                    setAssociationProjectId(selectedProjects[0]?.projectId || "");
                                    setAssociationOpen(true);
                                }}
                            >
                                加入项目
                            </Button>
                        )}
                        {selectedProjects.some((project) => project.projectId) ? (
                            <Button
                                size="small"
                                disabled={!hydrated}
                                onClick={() => {
                                    setAssociationProjectId("");
                                    void associateSelected("");
                                }}
                            >
                                移出项目
                            </Button>
                        ) : null}
                        <Button size="small" disabled={!hydrated || !canTransfer} title={transferHint} loading={exporting} icon={<Download className="size-3.5" />} onClick={() => void exportSelected()}>
                            导出
                        </Button>
                        <Button size="small" danger disabled={!hydrated} onClick={() => setDeleteIds(selectedIds)}>
                            删除
                        </Button>
                    </div>
                ) : null}

                {userId && libraryQuery.isError && !hasRenderableProjects ? (
                    <WorkspaceErrorState compact title="画布列表读取失败" description={libraryQuery.error instanceof Error ? libraryQuery.error.message : "请检查网络后重试。"} actionLabel="重试" onRetry={() => void libraryQuery.refetch()} />
                ) : !hydrated || (userId && libraryQuery.isPending && !hasRenderableProjects) ? (
                    <WorkspaceLoadingState label="正在恢复画布" detail="读取本地缓存与账号同步状态" />
                ) : hasRenderableProjects ? (
                    <>
                        <CollectionGrid className={`canvas-collection-grid${libraryQuery.isFetching && !libraryQuery.isPlaceholderData ? " is-stale" : ""}`}>
                            {visibleCards}
                        </CollectionGrid>
                        {libraryQuery.isError ? (
                            <p role="status" className="mt-3 text-center text-xs text-foreground/55">
                                {libraryQuery.error instanceof Error ? libraryQuery.error.message : "正在显示上次缓存的画布列表"}
                            </p>
                        ) : null}
                    </>
                ) : keyword || projectFilter !== "all" ? (
                    <WorkspaceNoResultsState
                        icon="canvas"
                        query={keyword}
                        onClear={() => {
                            setKeyword("");
                            setProjectFilter("all");
                        }}
                    />
                ) : (
                    <WorkspaceState
                        icon="canvas"
                        title="让第一个想法落在画布上"
                        description="图片、分镜和灵感，都可以在这里自由组织。"
                        action={
                            <Button type="primary" icon={<Plus />} disabled={!hydrated} title={hydrated ? undefined : "正在恢复本地画布，完成后可新建"} onClick={createAndEnter}>
                                新建画布
                            </Button>
                        }
                    />
                )}
                {/* 无限滚动哨兵：只在加载中显示安静的 spinner、失败时给重试；全部加载后不再输出总数文案。 */}
                {hydrated && hasRenderableProjects && (hasMore || libraryQuery.isFetchNextPageError) ? (
                    <div ref={loadMoreRef} className="library-load-more" aria-live="polite" aria-busy={libraryQuery.isFetchingNextPage}>
                        {libraryQuery.isFetchNextPageError ? (
                            <Button onClick={() => void libraryQuery.fetchNextPage()}>加载失败，重试</Button>
                        ) : libraryQuery.isFetchingNextPage ? (
                            <LoaderCircle className="size-4 animate-spin" role="img" aria-label="正在加载更多画布" />
                        ) : null}
                    </div>
                ) : null}
            </div>

            <input ref={inputRef} type="file" accept="application/zip,.zip" className="hidden" onChange={(event) => void importCanvas(event.target.files?.[0])} />
            {associationOpen !== undefined ? (
                <Modal
                    title="加入项目"
                    open={associationOpen}
                    okText="保存关联"
                    cancelText="取消"
                    okButtonProps={{ disabled: !associationProjectId, loading: projectQuery.isFetching }}
                    onCancel={() => setAssociationOpen(false)}
                    onOk={() => void associateSelected()}
                >
                    <p className="mb-3 text-sm text-foreground/60">选中的画布会保留原有节点和本地媒体，只增加项目关联。</p>
                    <Select
                        className="w-full"
                        value={associationProjectId || undefined}
                        placeholder="选择项目"
                        options={(projectQuery.data?.projects || []).map((item) => ({ label: item.project.name, value: item.project.id }))}
                        onChange={setAssociationProjectId}
                    />
                </Modal>
            ) : null}
            {historyOpen !== undefined ? <CanvasHistoryDrawer open={historyOpen} onClose={() => setHistoryOpen(false)} onOpenProject={enterProject} /> : null}
            {deleteDialogOpen ? (
                <Suspense fallback={null}>
                    <CanvasDeleteProjectsDialog />
                </Suspense>
            ) : null}
        </WorkspacePage>
    );
}
