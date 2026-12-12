import { Button, Input } from "antd";
import { Check, Search, X } from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { WorkspaceNoResultsState } from "@/components/layout/workspace-state";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { cn } from "@/lib/utils";
import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";

import { filterWorkbenchTools, sortWorkbenchTools, toolMatchesFacet, WORKBENCH_SCENE_FACETS, workbenchPageCategories, workbenchSceneTone, workbenchToolSubtitle, workbenchUseCase } from "./workbench-presets";
import { WorkbenchTemplateCover } from "./workbench-template-cover";

export function sceneRequirement(tool: WorkbenchTool) {
    const required = tool.inputContract?.slots.filter((slot) => slot.required || slot.minCount > 0) || [];
    if (required.length) return `需添加 ${required.map((slot) => `${slot.name}${slot.minCount > 1 ? ` ×${slot.minCount}` : ""}`).join("、")}`;
    if (tool.inputContract?.slots.length) return "素材可选";
    return "只需描述";
}

export function WorkbenchSceneGrid({
    kind,
    freeCreation,
    tools,
    loading,
    error,
    selectedId,
    initialCategory = "all",
    embedded = false,
    onRetry,
    onClose,
    onChoose,
}: {
    kind: WorkbenchKind;
    freeCreation?: WorkbenchTool;
    tools: WorkbenchTool[];
    loading: boolean;
    error: string;
    selectedId?: string;
    initialCategory?: string;
    embedded?: boolean;
    onRetry: () => void;
    onClose?: () => void;
    onChoose: (tool: WorkbenchTool | null) => void;
}) {
    const [query, setQuery] = useState("");
    const [category, setCategory] = useState(initialCategory);
    const [facetKey, setFacetKey] = useState("");
    const results = useRef<HTMLDivElement>(null);
    const categories = useMemo(() => [{ value: "all", label: "全部" }, ...workbenchPageCategories(tools)], [tools]);
    const facets = WORKBENCH_SCENE_FACETS[kind];
    const showFacets = category === "ecommerce";
    const facet = showFacets ? facets.find((item) => item.key === facetKey) : undefined;
    const filtered = useMemo(() => sortWorkbenchTools(filterWorkbenchTools(tools, category, query, facet)), [category, facet, query, tools]);
    const counts = useMemo(() => new Map(categories.map((item) => [item.value, filterWorkbenchTools(tools, item.value, "").length])), [categories, tools]);
    const visibleFacets = useMemo(() => facets.filter((item) => filterWorkbenchTools(tools, category, "").some((tool) => toolMatchesFacet(tool, item))), [category, facets, tools]);

    useEffect(() => {
        if (embedded) return;
        const selected = tools.find((tool) => tool.id === selectedId);
        setCategory(selected ? workbenchUseCase(selected) : initialCategory);
        setFacetKey("");
        setQuery("");
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [embedded, initialCategory, selectedId]);

    useLayoutEffect(() => {
        if (results.current) results.current.scrollTop = 0;
    }, [category, facetKey, query]);

    return (
        <div className={cn("wb-library", embedded && "is-embedded")}>
            <header className="wb-library-head">
                <div className="wb-library-title">
                    <h2>{embedded ? "创作模板" : "选择模板"}</h2>
                    <p>选好模板后，可以修改描述并添加所需素材。</p>
                </div>
                <Input
                    className="wb-library-search"
                    aria-label="搜索模板"
                    prefix={<Search className="size-4" />}
                    allowClear
                    value={query}
                    onChange={(event) => setQuery(event.target.value)}
                    placeholder={kind === "image" ? "搜索模板，如 换背景、封面" : "搜索模板，如 轻动作、场景"}
                />
                {!embedded && onClose ? (
                    <button type="button" className="wb-icon-button" data-icon-only aria-label="关闭" onClick={onClose}>
                        <X />
                    </button>
                ) : null}
            </header>
            <div className="wb-library-body">
                <nav className="wb-library-rail" aria-label="模板用途">
                    {categories.map((item) => (
                        <button
                            key={item.value}
                            type="button"
                            aria-pressed={category === item.value}
                            className={cn("wb-rail-item", category === item.value && "is-active")}
                            onClick={() => {
                                setCategory(item.value);
                                setFacetKey("");
                            }}
                        >
                            <span>{item.label}</span>
                            <small>{counts.get(item.value) || 0}</small>
                        </button>
                    ))}
                </nav>
                <div className="wb-library-main" ref={results}>
                    {showFacets && visibleFacets.length ? (
                        <div className="wb-library-facets" role="group" aria-label="电商场景细分">
                            <button type="button" className="wb-chip" aria-pressed={!facet} onClick={() => setFacetKey("")}>
                                不限
                            </button>
                            {visibleFacets.map((item) => (
                                <button key={item.key} type="button" className="wb-chip" aria-pressed={facet?.key === item.key} onClick={() => setFacetKey(facet?.key === item.key ? "" : item.key)}>
                                    {item.label}
                                </button>
                            ))}
                        </div>
                    ) : null}
                    {error ? (
                        <div className="wb-inline-error" role="alert">
                            <span>{error}</span>
                            <Button size="small" onClick={onRetry}>
                                重试
                            </Button>
                        </div>
                    ) : loading ? (
                        <div className="wb-library-grid" aria-busy="true">
                            {Array.from({ length: 8 }, (_, index) => (
                                <span key={index} className="wb-scene-card is-skeleton" />
                            ))}
                        </div>
                    ) : (
                        <div className="wb-library-grid">
                            {category === "all" && !query.trim() && !facet ? (
                                <button type="button" className={cn("wb-scene-card", !selectedId && "is-selected")} aria-pressed={!selectedId} onClick={() => onChoose(null)}>
                                    <div className="wb-scene-card-cover" data-tone="creative" aria-hidden>
                                        <WorkbenchTemplateCover tool={freeCreation ?? null} kind={kind} />
                                        {!selectedId ? (
                                            <span className="wb-scene-card-check">
                                                <Check />
                                            </span>
                                        ) : null}
                                    </div>
                                    <span className="wb-scene-card-copy">
                                        <strong>自由创作</strong>
                                        <small>从一句话开始，也可以添加参考素材</small>
                                    </span>
                                    <span className="wb-scene-card-meta">只需描述</span>
                                </button>
                            ) : null}
                            {filtered.map((tool) => {
                                const selected = tool.id === selectedId;
                                const subtitle = workbenchToolSubtitle(tool);
                                return (
                                    <button key={tool.id} type="button" className={cn("wb-scene-card", selected && "is-selected")} aria-pressed={selected} title={`${tool.name}\n${subtitle}`} onClick={() => onChoose(tool)}>
                                        <div className="wb-scene-card-cover" data-tone={workbenchSceneTone(tool, kind)} aria-hidden>
                                            <WorkbenchTemplateCover tool={tool} kind={kind} />
                                            {selected ? (
                                                <span className="wb-scene-card-check">
                                                    <Check />
                                                </span>
                                            ) : null}
                                        </div>
                                        <span className="wb-scene-card-copy">
                                            <strong>{tool.name}</strong>
                                            <small>{subtitle}</small>
                                        </span>
                                        <span className="wb-scene-card-meta">
                                            {sceneRequirement(tool)}
                                            {tool.presets.length ? ` · ${tool.presets.length} 个模板` : ""}
                                        </span>
                                    </button>
                                );
                            })}
                        </div>
                    )}
                    {!loading && !error && !filtered.length && (query.trim() || facet || category !== "all") ? (
                        <WorkspaceNoResultsState
                            compact
                            query={query}
                            onClear={() => {
                                setQuery("");
                                setFacetKey("");
                                setCategory("all");
                            }}
                        />
                    ) : null}
                </div>
            </div>
        </div>
    );
}

export function SceneLibraryModal({
    open,
    freeCreation,
    kind,
    tools,
    loading,
    error,
    selectedId,
    initialCategory,
    onRetry,
    onClose,
    onChoose,
}: {
    open: boolean;
    freeCreation?: WorkbenchTool;
    kind: WorkbenchKind;
    tools: WorkbenchTool[];
    loading: boolean;
    error: string;
    selectedId?: string;
    initialCategory?: string;
    onRetry: () => void;
    onClose: () => void;
    onChoose: (tool: WorkbenchTool | null) => void;
}) {
    return (
        <AppModal open={open} flush footer={null} closable={false} width="min(1120px, calc(100vw - 32px))" onCancel={onClose} className="wb-library-modal" title={null}>
            {open ? <WorkbenchSceneGrid kind={kind} freeCreation={freeCreation} tools={tools} loading={loading} error={error} selectedId={selectedId} initialCategory={initialCategory} onRetry={onRetry} onClose={onClose} onChoose={onChoose} /> : null}
        </AppModal>
    );
}
