import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Alert, Button, Input } from "antd";
import { Check, LoaderCircle, Plus, Search, Users, Blocks } from "lucide-react";
import { useTranslation } from "react-i18next";
import { currentLocale } from "@/i18n";

import { AppModal } from "@/components/ui/product/app-modal";
import type { CanvasTheme } from "@/lib/canvas-theme";
import type { Skill, SkillCategory, SkillLibraryCategory } from "@/services/api/skills";
import { curationIcon, matchesCuration, effectiveCurationRoot, type useSkillCuration } from "@/components/skills/skill-curation-browser";
import { AGENT_PINNED_SKILL_LIMIT } from "./canvas-cloud-agent-settings";

type SkillLibraryTab = "enabled" | "installed" | "market";

type CanvasAgentSkillLibraryModalProps = {
    curationState: ReturnType<typeof useSkillCuration>;
    platformCategory: string;
    onPlatformCategoryChange: (value: string) => void;
    open: boolean;
    theme: CanvasTheme;
    installedSkills: Skill[];
    marketSkills: Skill[];
    selectedSkillIds: string[];
    categories: SkillCategory[];
    libraryCategories: SkillLibraryCategory[];
    category: string;
    search: string;
    loading: boolean;
    hasMore: boolean;
    presets?: ReactNode;
    onClose: () => void;
    onCategoryChange: (value: string) => void;
    onSearch: (value: string) => void;
    onToggle: (skillId: string) => void;
    onInstall: (skill: Skill) => Promise<void>;
    onLoadMore: () => Promise<void>;
    /** 安装/加入属于管理员写操作；普通登录用户只能浏览与固定已加入技能。 */
    canManage: boolean;
};

export function CanvasAgentSkillLibraryModal({
    curationState,
    platformCategory,
    onPlatformCategoryChange,
    open,
    theme,
    installedSkills,
    marketSkills,
    selectedSkillIds,
    categories,
    libraryCategories,
    category,
    search,
    loading,
    hasMore,
    presets,
    onClose,
    onCategoryChange,
    onSearch,
    onToggle,
    onInstall,
    onLoadMore,
    canManage,
}: CanvasAgentSkillLibraryModalProps) {
    const { t } = useTranslation();
    const [tab, setTab] = useState<SkillLibraryTab>(canManage ? "market" : "installed");
    const [libraryCategoryId, setLibraryCategoryId] = useState("all");
    const listRef = useRef<HTMLDivElement>(null);
    const loadMoreRef = useRef<HTMLDivElement>(null);
    const wasOpenRef = useRef(false);
    const selectedCount = selectedSkillIds.length;

    useEffect(() => {
        if (open && !wasOpenRef.current) {
            setTab(canManage ? "market" : "installed");
            setLibraryCategoryId("all");
            onCategoryChange("all");
        }
        wasOpenRef.current = open;
    }, [canManage, onCategoryChange, open]);

    useEffect(() => {
        listRef.current?.scrollTo({ top: 0 });
    }, [category, libraryCategoryId, search, tab]);

    useEffect(() => {
        const data = curationState.curation;
        const valid = platformCategory.startsWith("root:") ? data?.roots?.some((root) => root.id === platformCategory.slice(5)) : data?.categories.some((item) => item.id === platformCategory);
        if ((!data?.enabled || (platformCategory && platformCategory !== "__uncategorized__" && !valid)) && platformCategory) onPlatformCategoryChange("");
    }, [curationState.curation, onPlatformCategoryChange, platformCategory]);

    const librarySource = useMemo(() => (tab === "enabled" ? installedSkills.filter((skill) => selectedSkillIds.includes(skill.skillId)) : installedSkills), [installedSkills, selectedSkillIds, tab]);

    const libraryCategoryCounts = useMemo(() => {
        const counts = new Map<string, number>();
        librarySource.forEach((skill) => {
            const categoryId = skill.libraryCategoryId || "__uncategorized__";
            counts.set(categoryId, (counts.get(categoryId) || 0) + 1);
        });
        return counts;
    }, [librarySource]);

    const visibleSkills = useMemo(() => {
        const keyword = search.trim().toLocaleLowerCase("zh-CN");
        const source = tab === "market" ? marketSkills : librarySource;
        return source.filter((skill) => {
            if (!matchesCuration(skill, curationState.curation, platformCategory)) return false;
            if (tab === "market" && category !== "all" && skill.tag !== category) return false;
            if (tab !== "market") {
                if (libraryCategoryId === "__uncategorized__" && skill.libraryCategoryId) return false;
                if (libraryCategoryId !== "all" && libraryCategoryId !== "__uncategorized__" && skill.libraryCategoryId !== libraryCategoryId) return false;
            }
            if (!keyword) return true;
            return `${skill.skillName} ${skill.description || ""} ${skill.instruction || ""} ${skill.extraInfo || ""} ${skill.effectiveUser?.name || ""} ${categories.find((item) => item.value === skill.tag)?.label || ""}`
                .toLocaleLowerCase("zh-CN")
                .includes(keyword);
        });
    }, [categories, category, libraryCategoryId, librarySource, marketSkills, search, tab, curationState.curation, platformCategory]);

    useEffect(() => {
        const target = loadMoreRef.current;
        if (tab !== "market" || !target || !hasMore || loading || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) void onLoadMore();
            },
            { root: listRef.current, rootMargin: "180px 0px" },
        );
        observer.observe(target);
        return () => observer.disconnect();
    }, [hasMore, loading, onLoadMore, tab, visibleSkills.length]);

    const categoryItems = useMemo(() => {
        const unique = new Map<string, SkillCategory>();
        categories.forEach((item) => {
            if (item.value && item.value !== "all" && item.label) unique.set(item.value, item);
        });
        return [...unique.values()];
    }, [categories]);

    const marketplaceCategoryTotal = useMemo(() => categoryItems.reduce((total, item) => total + (item.count || 0), 0), [categoryItems]);

    const emptyText = tab === "enabled" ? (selectedCount === 0 ? t("canvasA.skillLibrary.emptyPinned") : t("canvasA.skillLibrary.noPinnedMatch")) : tab === "installed" ? t("canvasA.skillLibrary.noInstalledMatch") : t("canvasA.skillLibrary.noMarketMatch");

    const changeTab = (value: SkillLibraryTab) => {
        setTab(value);
        setLibraryCategoryId("all");
        onCategoryChange("all");
        onPlatformCategoryChange("");
    };

    const selectMarketplaceCategory = (value: string) => {
        setTab("market");
        setLibraryCategoryId("all");
        onCategoryChange(value);
    };

    const selectLibraryCategory = (value: string) => {
        setTab((current) => (current === "enabled" ? "enabled" : "installed"));
        setLibraryCategoryId(value);
        onCategoryChange("all");
    };

    return (
        <AppModal
            rootClassName="canvas-agent-skill-library-modal"
            open={open}
            title={null}
            footer={null}
            centered
            width="min(1180px, 66vw)"
            closable={false}
            modalRender={(modal) => (
                <div className="canvas-agent-skill-library-frame">
                    <button type="button" className="canvas-agent-skill-library-close" aria-label={t("canvasA.skillLibrary.close")} onClick={onClose}>
                        <kbd>ESC</kbd>
                        <span>{t("common.close")}</span>
                    </button>
                    {modal}
                </div>
            )}
            onCancel={onClose}
            flush
        >
            <section className="canvas-agent-skill-library-shell" style={{ color: theme.node.text, background: theme.node.panel }} data-canvas-no-zoom data-canvas-wheel-scroll aria-label={t("canvasA.skillLibrary.label")}>
                <aside className="canvas-agent-skill-library-sidebar">
                    <Input
                        allowClear
                        prefix={<Search className="size-4" style={{ color: theme.node.muted }} aria-hidden="true" />}
                        value={search}
                        onChange={(event) => onSearch(event.target.value)}
                        placeholder={t("canvasA.skillLibrary.searchPlaceholder")}
                        aria-label={t("canvasA.skillLibrary.searchLabel")}
                        className="canvas-agent-skill-library-search"
                    />
                    <nav className="canvas-agent-skill-library-categories thin-scrollbar" aria-label={t("canvasA.skillLibrary.navLabel")}>
                        {curationState.error ? <Alert type="warning" title={curationState.error} action={<Button onClick={curationState.retry}>{t("common.retry")}</Button>} /> : null}
                        {curationState.curation?.enabled ? (
                            <div className="canvas-agent-skill-library-category-group" role="group" aria-label={t("canvasA.skillLibrary.platformCategories")}>
                                <div className="canvas-agent-skill-library-category-heading">{t("canvasA.skillLibrary.platformCategories")}</div>
                                <SkillTab active={!platformCategory} label={t("canvasA.skillLibrary.allCategories")} onClick={() => onPlatformCategoryChange("")} />
                                <SkillTab active={platformCategory === "__uncategorized__"} label={t("canvasA.skillLibrary.unsubdivided")} onClick={() => onPlatformCategoryChange("__uncategorized__")} />
                                {(curationState.curation.roots || []).map((root) => {
                                    const Icon = curationIcon(root.iconKey);
                                    const children = curationState.curation?.categories.filter((item) => item.rootTag === root.id) || [];
                                    return (
                                        <div key={root.id} className="canvas-agent-skill-library-platform-branch">
                                            <SkillTab active={platformCategory === `root:${root.id}`} icon={<Icon className="size-4" aria-hidden="true" />} label={root.name} onClick={() => onPlatformCategoryChange(`root:${root.id}`)} />
                                            {children.map((item) => (
                                                <SkillTab key={item.id} active={platformCategory === item.id} label={item.name} onClick={() => onPlatformCategoryChange(item.id)} />
                                            ))}
                                        </div>
                                    );
                                })}
                                {(curationState.curation.categories || [])
                                    .filter((item) => !(curationState.curation?.roots || []).some((root) => root.id === item.rootTag))
                                    .map((item) => (
                                        <SkillTab key={item.id} active={platformCategory === item.id} label={item.name} onClick={() => onPlatformCategoryChange(item.id)} />
                                    ))}
                            </div>
                        ) : null}
                        <div className="canvas-agent-skill-library-category-group">
                            <div className="canvas-agent-skill-library-category-heading">{t("canvasA.skillLibrary.myCategories")}</div>
                            <SkillTab active={tab !== "market" && libraryCategoryId === "all"} label={t("canvasA.skillLibrary.allCategories")} count={librarySource.length} onClick={() => selectLibraryCategory("all")} />
                            <SkillTab
                                active={tab !== "market" && libraryCategoryId === "__uncategorized__"}
                                label={t("canvasA.skillLibrary.uncategorized")}
                                count={libraryCategoryCounts.get("__uncategorized__") || 0}
                                onClick={() => selectLibraryCategory("__uncategorized__")}
                            />
                            {libraryCategories.map((item) => (
                                <SkillTab key={item.id} active={tab !== "market" && libraryCategoryId === item.id} label={item.name} count={libraryCategoryCounts.get(item.id) || 0} onClick={() => selectLibraryCategory(item.id)} />
                            ))}
                        </div>

                        {canManage ? (
                            <div className="canvas-agent-skill-library-category-group">
                                <div className="canvas-agent-skill-library-category-heading">{t("canvasA.skillLibrary.marketCategories")}</div>
                                <SkillTab active={tab === "market" && category === "all"} label={t("canvasA.skillLibrary.allSkills")} count={marketplaceCategoryTotal} onClick={() => changeTab("market")} />
                                {!curationState.curation?.enabled &&
                                    categoryItems.map((item) => <SkillTab key={item.value} active={tab === "market" && category === item.value} label={item.label} count={item.count} onClick={() => selectMarketplaceCategory(item.value)} />)}
                            </div>
                        ) : null}
                    </nav>
                </aside>

                <div className="canvas-agent-skill-library-content">
                    <header className="canvas-agent-skill-library-header">
                        <h2>{t("canvasA.skillLibrary.title")}</h2>
                        <button type="button" className="canvas-agent-skill-library-count" onClick={() => changeTab("enabled")} aria-label={t("canvasA.skillLibrary.pinnedCountLabel", { count: selectedCount, limit: AGENT_PINNED_SKILL_LIMIT })}>
                            {t("canvasA.skillLibrary.pinned")} <strong>{selectedCount}</strong>
                            <span> / {AGENT_PINNED_SKILL_LIMIT}</span>
                        </button>
                    </header>

                    {presets}

                    <div ref={listRef} className="canvas-agent-skill-library-list thin-scrollbar" aria-label={t("canvasA.skillLibrary.list")} aria-busy={loading}>
                        {visibleSkills.map((skill) => (
                            <SkillLibraryCard
                                key={skill.skillId}
                                skill={skill}
                                rootLabel={curationState.curation?.enabled ? curationState.curation.roots?.find((root) => root.id === effectiveCurationRoot(skill, curationState.curation!))?.name : undefined}
                                theme={theme}
                                categories={categories}
                                selected={selectedSkillIds.includes(skill.skillId)}
                                canSelect={selectedCount < AGENT_PINNED_SKILL_LIMIT || selectedSkillIds.includes(skill.skillId)}
                                canManage={canManage}
                                onToggle={() => onToggle(skill.skillId)}
                                onInstall={() => onInstall(skill)}
                            />
                        ))}
                        {loading && visibleSkills.length === 0 ? (
                            <div className="canvas-agent-skill-library-state" style={{ color: theme.node.muted }}>
                                <LoaderCircle className="size-5 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                                {t("canvasA.skillLibrary.loading")}
                            </div>
                        ) : null}
                        {!loading && visibleSkills.length === 0 ? (
                            <div className="canvas-agent-skill-library-state" style={{ color: theme.node.muted }}>
                                <Blocks className="size-6" aria-hidden="true" />
                                <span>{emptyText}</span>
                                {tab !== "market" && canManage ? (
                                    <Button size="small" onClick={() => changeTab("market")}>
                                        {t("canvasA.skillLibrary.browseMarket")}
                                    </Button>
                                ) : null}
                            </div>
                        ) : null}
                        {tab === "market" && hasMore ? <div ref={loadMoreRef} className="col-span-full h-px" aria-hidden="true" /> : null}
                    </div>

                    <footer className="canvas-agent-skill-library-footer" style={{ color: theme.node.muted, borderColor: theme.node.stroke }}>
                        <span>
                            {tab === "enabled"
                                ? t("canvasA.skillLibrary.footerPinned", { count: visibleSkills.length })
                                : tab === "installed"
                                  ? t("canvasA.skillLibrary.footerInstalled", { count: visibleSkills.length })
                                  : t("canvasA.skillLibrary.footerMarket", { count: marketSkills.length })}
                        </span>
                        {tab === "market" && hasMore ? (
                            <Button size="small" disabled={loading} loading={loading} onClick={() => void onLoadMore()}>
                                {loading ? t("canvasA.skillLibrary.loadingShort") : t("canvasA.toolPicker.loadMore")}
                            </Button>
                        ) : (
                            <span>{tab === "market" ? t("canvasA.skillLibrary.allLoaded") : t("canvasA.skillLibrary.pinLimit", { limit: AGENT_PINNED_SKILL_LIMIT })}</span>
                        )}
                    </footer>
                </div>
            </section>
        </AppModal>
    );
}

function SkillTab({ active, icon, label, count, onClick }: { active: boolean; icon?: ReactNode; label: string; count?: number; onClick: () => void }) {
    return (
        <button type="button" aria-pressed={active} className={`canvas-agent-skill-library-tab${icon ? " has-icon" : ""}${active ? " is-active" : ""}`} onClick={onClick}>
            {icon}
            {label}
            {typeof count === "number" ? <span>{count}</span> : null}
        </button>
    );
}

function SkillLibraryCard({
    skill,
    rootLabel,
    theme,
    categories,
    selected,
    canSelect,
    canManage,
    onToggle,
    onInstall,
}: {
    skill: Skill;
    rootLabel?: string;
    theme: CanvasTheme;
    categories: SkillCategory[];
    selected: boolean;
    canSelect: boolean;
    canManage: boolean;
    onToggle: () => void;
    onInstall: () => Promise<void>;
}) {
    const { t } = useTranslation();
    const [installing, setInstalling] = useState(false);
    const [coverFailed, setCoverFailed] = useState(false);
    const cover = skill.showcaseMedia?.find((item) => item.type === "image" && item.showcaseUrl) || skill.showcaseMedia?.find((item) => item.showcaseUrl);
    const coverUrl = cover?.showcaseUrl;
    const hasCover = Boolean(coverUrl && !coverFailed);
    const categoryLabel = rootLabel || categories.find((item) => item.value === skill.tag)?.label || t("canvasA.skillLibrary.other");
    const author = skill.effectiveUser?.name || t("canvasA.skillLibrary.defaultAuthor");
    const addedCount = formatSkillCount(skill.addedCount || 0);

    useEffect(() => setCoverFailed(false), [coverUrl]);

    const install = async () => {
        if (installing) return;
        setInstalling(true);
        try {
            await onInstall();
        } finally {
            setInstalling(false);
        }
    };

    return (
        <article className={`canvas-agent-skill-card ${hasCover ? "" : "is-text-only"} ${selected ? "is-selected" : ""}`}>
            {hasCover ? (
                <div className="canvas-agent-skill-card-cover">
                    {cover?.type === "video" ? <video src={coverUrl} muted playsInline preload="metadata" onError={() => setCoverFailed(true)} /> : <img src={coverUrl} alt="" loading="lazy" onError={() => setCoverFailed(true)} />}
                    <span className="canvas-agent-skill-card-category">{categoryLabel}</span>
                    {selected ? (
                        <span className="canvas-agent-skill-card-selected" aria-label={t("canvasA.skillLibrary.pinnedHere")}>
                            <Check className="size-4" aria-hidden="true" />
                        </span>
                    ) : null}
                </div>
            ) : null}
            <div className={`canvas-agent-skill-card-body ${hasCover ? "" : "is-text-only"}`}>
                {!hasCover ? <span className="canvas-agent-skill-card-category is-inline">{categoryLabel}</span> : null}
                <div className="canvas-agent-skill-card-title-row">
                    <h3 title={skill.skillName}>{skill.skillName}</h3>
                    <div className="canvas-agent-skill-card-action">
                        {skill.isAdded ? (
                            <Button
                                size="small"
                                type="default"
                                className={selected ? "is-selected" : ""}
                                disabled={!canSelect}
                                aria-pressed={selected}
                                title={!canSelect ? t("canvasA.skillLibrary.pinLimitTitle", { limit: AGENT_PINNED_SKILL_LIMIT }) : t("canvasA.skillLibrary.pinHint")}
                                onClick={onToggle}
                            >
                                {selected ? t("canvasA.skillLibrary.pinned") : t("canvasA.skillLibrary.pin")}
                            </Button>
                        ) : canManage ? (
                            <Button size="small" icon={<Plus className="size-3.5" />} loading={installing} disabled={installing} onClick={() => void install()}>
                                {t("canvasA.skillLibrary.add")}
                            </Button>
                        ) : null}
                    </div>
                </div>
                <div className="canvas-agent-skill-card-meta" style={{ color: theme.node.muted }}>
                    <span className="min-w-0 truncate">{author}</span>
                    {skill.version ? (
                        <>
                            <span aria-hidden="true">·</span>
                            <span className="canvas-agent-skill-card-version">v{skill.version}</span>
                        </>
                    ) : null}
                    <span className="inline-flex shrink-0 items-center gap-1">
                        <Users className="size-3.5" aria-hidden="true" />
                        {addedCount}
                    </span>
                </div>
                <p title={skill.description || t("canvasA.skillLibrary.noDescription")}>{skill.description || t("canvasA.skillLibrary.noDescription")}</p>
            </div>
        </article>
    );
}

function formatSkillCount(value: number) {
    return new Intl.NumberFormat(currentLocale(), { notation: "compact", maximumFractionDigits: 1 }).format(value);
}
