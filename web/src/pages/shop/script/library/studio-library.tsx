import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, Check, ChevronLeft, ChevronRight, Copy, Search, Star } from "lucide-react";
import { creativeCategories, filterCreativeChoices, inStudioCategory, type StudioChoice } from "./studio-catalog";
import { studioCover } from "./studio-covers";
import { scopedLocalStorage } from "@/lib/user-scope";

type ChoiceKind = "skill" | "creative" | "hook" | "style";
const pageSize = 24;
const favoritesKey = "studio:favorite-skills";

function readFavorites(): string[] {
    try {
        const saved: unknown = JSON.parse(scopedLocalStorage.getItem(favoritesKey) || "[]");
        return Array.isArray(saved) ? [...new Set(saved.filter((id): id is string => typeof id === "string"))] : [];
    } catch {
        return [];
    }
}

function studioBackdrop(id: string) {
    const src = studioCover(id);
    return src ? `url("${src}")` : undefined;
}

export function StudioCover({ id, eager = false }: { id: string; eager?: boolean }) {
    const src = studioCover(id);
    return src ? <img src={src} alt="" loading={eager ? "eager" : "lazy"} decoding="async" draggable={false} /> : null;
}

export function StudioCreativeFilters({ category, onChange, choices }: { category: string; onChange: (category: string) => void; choices: readonly StudioChoice[] }) {
    const categories = useMemo(() => {
        const available = new Set(choices.flatMap((item) => [item.category, ...(item.tags || [])]));
        return [...new Set(["全部", ...creativeCategories.filter((name) => available.has(name)), ...available])];
    }, [choices]);
    const track = useRef<HTMLDivElement>(null);
    const [edges, setEdges] = useState({ left: false, right: false });
    const updateEdges = () => {
        const row = track.current;
        if (!row) return;
        const left = row.scrollLeft > 1;
        const right = row.scrollLeft + row.clientWidth < row.scrollWidth - 1;
        setEdges((previous) => (previous.left === left && previous.right === right ? previous : { left, right }));
    };
    useEffect(() => {
        const row = track.current;
        if (!row) return;
        const observer = new ResizeObserver(updateEdges);
        observer.observe(row);
        row.querySelectorAll("button").forEach((button) => observer.observe(button));
        return () => observer.disconnect();
    }, [categories]);

    const slide = (direction: number) => {
        const row = track.current;
        if (!row) return;
        const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
        row.scrollBy({ left: direction * row.clientWidth * 0.65, behavior: reduceMotion ? "auto" : "smooth" });
    };

    return (
        <div className="mk-explore-filter-bar" data-scrollable={edges.left || edges.right || undefined}>
            <div className="mk-explore-filters" ref={track} onScroll={updateEdges} role="group" aria-label="创意分类">
                {categories.map((item) => (
                    <button key={item} type="button" aria-pressed={category === item} onClick={() => onChange(item)}>
                        {item}
                    </button>
                ))}
            </div>
            <div className="mk-explore-filter-arrows" role="group" aria-label="浏览更多创意分类">
                <button type="button" aria-label="向左浏览创意分类" disabled={!edges.left} onClick={() => slide(-1)}>
                    <ChevronLeft size={16} aria-hidden />
                </button>
                <button type="button" aria-label="向右浏览创意分类" disabled={!edges.right} onClick={() => slide(1)}>
                    <ChevronRight size={16} aria-hidden />
                </button>
            </div>
        </div>
    );
}

export function StudioChoicePanel<T extends StudioChoice>({ kind, label, options, selected, onSelect }: { kind: ChoiceKind; label: string; options: readonly T[]; selected?: T; onSelect: (choice?: T) => void }) {
    const [search, setSearch] = useState("");
    const [category, setCategory] = useState("全部");
    const [favorites, setFavorites] = useState(() => (kind === "skill" ? readFavorites() : []));
    const [previewId, setPreviewId] = useState<string>();
    const [limit, setLimit] = useState(pageSize);
    const resultsRef = useRef<HTMLDivElement>(null);
    const moreRef = useRef<HTMLButtonElement>(null);
    const categories = useMemo(() => ["全部", ...(kind === "skill" ? ["收藏"] : []), ...new Set(options.flatMap((option) => [option.category, ...(option.tags || [])]))], [kind, options]);
    const query = search.trim().toLowerCase();
    const visible = useMemo(() => {
        const byCategory = kind === "creative" ? filterCreativeChoices(options, category) : options.filter((option) => (category === "收藏" ? favorites.includes(option.id) : inStudioCategory(option, category)));
        return query ? byCategory.filter((option) => [option.label, option.note, option.category, ...(option.tags || [])].some((value) => value.toLowerCase().includes(query))) : byCategory;
    }, [category, favorites, kind, options, query]);
    const toggleFavorite = (id: string) => {
        const next = favorites.includes(id) ? favorites.filter((saved) => saved !== id) : [...favorites, id];
        setFavorites(next);
        try {
            scopedLocalStorage.setItem(favoritesKey, JSON.stringify(next));
        } catch {
            /* Current selection stays usable. */
        }
    };
    const preview = visible.find((option) => option.id === previewId) || visible.find((option) => option.id === selected?.id) || visible[0];
    const pickCategory = (value: string) => {
        setCategory(value);
        setLimit(pageSize);
        resultsRef.current?.scrollTo({ top: 0 });
    };
    useEffect(() => {
        if (!moreRef.current || !resultsRef.current || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) setLimit((count) => count + pageSize);
            },
            { root: resultsRef.current, rootMargin: "120px 0px" },
        );
        observer.observe(moreRef.current);
        return () => observer.disconnect();
    }, [limit, visible.length]);

    return (
        <div className="mk-library-panel" data-kind={kind}>
            <div className="mk-library-head">
                <label className="mk-library-search">
                    <Search size={17} strokeWidth={1.75} aria-hidden />
                    <input
                        type="search"
                        value={search}
                        onChange={(event) => {
                            setSearch(event.target.value);
                            setLimit(pageSize);
                            resultsRef.current?.scrollTo({ top: 0 });
                        }}
                        placeholder={"搜索" + label}
                        aria-label={"搜索" + label}
                    />
                </label>
                {selected && (
                    <button type="button" className="mk-library-reset" onClick={() => onSelect()}>
                        清除选择
                    </button>
                )}
                <button
                    type="button"
                    className="mk-library-reset"
                    onClick={() => {
                        setSearch("");
                        pickCategory("全部");
                    }}
                    disabled={!search && category === "全部"}
                >
                    全部 <ArrowRight size={14} aria-hidden />
                </button>
            </div>
            <div className="mk-library-body">
                <div className="mk-library-categories" role="group" aria-label={label + "分类"}>
                    {categories.map((name) => (
                        <button key={name} type="button" aria-pressed={name === category} onClick={() => pickCategory(name)}>
                            <span aria-hidden="true">{name === category ? <Check size={14} /> : "·"}</span>
                            {name === "全部" && kind !== "skill" ? "全部分类" : name}
                        </button>
                    ))}
                </div>
                <div className="mk-library-results" ref={resultsRef} aria-label={label + "结果"}>
                    {!visible.length ? (
                        <p className="mk-panel-empty">{category === "收藏" && !query ? "暂无收藏。在技能列表点星标即可收藏。" : "没有匹配的" + label + "，试试其他关键词。"}</p>
                    ) : kind === "skill" ? (
                        <div className="mk-library-skill-list">
                            {visible.map((item, index) => (
                                <div key={item.id} className="mk-skill-row">
                                    <button
                                        className="mk-skill-select"
                                        type="button"
                                        aria-pressed={item.id === selected?.id}
                                        data-preview={item.id === preview?.id || undefined}
                                        onMouseEnter={() => setPreviewId(item.id)}
                                        onFocus={() => setPreviewId(item.id)}
                                        onClick={() => onSelect(item)}
                                    >
                                        <StudioCover id={item.id} eager={index < 6} />
                                        <span>
                                            <strong>{item.label}</strong>
                                            <small>{item.category}</small>
                                        </span>
                                        <ChevronRight size={16} aria-hidden />
                                    </button>
                                    <button type="button" className="mk-skill-star" aria-pressed={favorites.includes(item.id)} aria-label={"收藏 " + item.label} onClick={() => toggleFavorite(item.id)}>
                                        <Star size={15} aria-hidden fill={favorites.includes(item.id) ? "currentColor" : "none"} />
                                    </button>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div className="mk-library-grid">
                            {visible.slice(0, limit).map((item, index) => (
                                <button key={item.id} type="button" aria-pressed={item.id === selected?.id} onClick={() => onSelect(item)} title={item.label}>
                                    <span className="mk-library-image" style={{ backgroundImage: studioBackdrop(item.id) }}>
                                        <StudioCover id={item.id} eager={kind !== "style" || index < 6} />
                                    </span>
                                    <span className="mk-library-title">
                                        <strong>{item.label}</strong>
                                        {item.id === selected?.id ? <Check size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
                                    </span>
                                </button>
                            ))}
                        </div>
                    )}
                    {visible.length > limit && (
                        <button ref={moreRef} type="button" className="mk-library-more" onClick={() => setLimit((count) => count + pageSize)}>
                            查看更多{label}
                        </button>
                    )}
                </div>
                {kind === "skill" && preview && (
                    <aside className="mk-skill-preview" aria-label="技能预览">
                        <div className="mk-skill-preview-image">
                            <StudioCover id={preview.id} eager />
                        </div>
                        <strong>{preview.label}</strong>
                        <p>{preview.note}</p>
                        <div className="mk-skill-preview-footer">
                            <span>{preview.category}</span>
                            <button type="button" onClick={() => onSelect(preview)}>
                                使用技能 <ArrowRight size={15} aria-hidden />
                            </button>
                        </div>
                    </aside>
                )}
            </div>
        </div>
    );
}

export function StudioCreativeCard({ item, selected, onCopy, asTemplate = false }: { item: StudioChoice; selected: boolean; onCopy: () => void; asTemplate?: boolean }) {
    return (
        <article className="mk-story-card" aria-label={item.label} data-selected={selected || undefined}>
            <div className="mk-story-media" data-single={item.coverLayout === "single" || undefined}>
                {(item.coverLayout === "single" ? [1] : [1, 2, 3]).map((part) => (
                    <span key={part} style={item.coverLayout === "single" ? { backgroundImage: studioBackdrop(item.id) } : undefined}>
                        <StudioCover id={part === 1 ? item.id : item.id + "-" + part} />
                    </span>
                ))}
                <button type="button" className="mk-story-copy" aria-label={(asTemplate ? "选择模板 " : "复制创意 ") + item.label} onClick={onCopy}>
                    {selected ? <Check size={15} aria-hidden /> : <Copy size={14} aria-hidden />}
                    {selected ? "已选" : asTemplate ? "使用" : "复制"}
                </button>
            </div>
            <button type="button" className="mk-story-caption" aria-label={(asTemplate ? "使用模板 " : "使用创意 ") + item.label} aria-pressed={selected} onClick={onCopy}>
                <span>
                    <strong>{item.label}</strong>
                    <small>{item.note}</small>
                </span>
                <ChevronRight size={17} aria-hidden />
            </button>
        </article>
    );
}
