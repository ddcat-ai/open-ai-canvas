import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { LayoutTemplate, Lightbulb, Paintbrush, Search, Sparkles, X, Zap } from "lucide-react";
import { getStudioCatalog, type StudioCatalog, type StudioEntry } from "@/services/api/studio-catalog";
import type { ViralStudioChoices } from "@/services/api/viral-plan";
import { StudioChoicePanel, StudioCreativeCard, StudioCreativeFilters } from "./library/studio-library";
import { filterCreativeChoices } from "./library/studio-catalog";
import { StudioPopover } from "./library/studio-controls";
import "./library/studio.css";
import "./library/studio-library.css";
import "./script-studio.css";

export { applyStudioChoicePrompt } from "./script-studio-prompt";

export function useStudioCatalog(enabled: boolean) {
    return useQuery({ queryKey: ["studio-catalog"], queryFn: getStudioCatalog, enabled, staleTime: 60_000 });
}

const controls = [
    { kind: "hook", label: "Hook", icon: Zap, collection: "hooks" },
    { kind: "style", label: "风格", icon: Paintbrush, collection: "styles" },
    { kind: "creative", label: "创意", icon: Lightbulb, collection: "creatives" },
    { kind: "skill", label: "技能", icon: Sparkles, collection: "skills" },
] as const;
type Kind = (typeof controls)[number]["kind"];
const emptyEntries: StudioEntry[] = [];

export function StudioSelectedTemplate({ catalog, templateId, disabled, onRemove }: {
    catalog?: StudioCatalog; templateId?: string; disabled: boolean; onRemove: () => void;
}) {
    if (!templateId) return null;
    const template = catalog?.creatives.find((entry) => entry.id === templateId);
    if (!template) return null;
    return (
        <div className="ss-studio-selected" aria-label="已选创作模板">
            <span className="ss-studio-template-chip">
                <LayoutTemplate size={13} aria-hidden />
                <span>模板：{template.label}</span>
                <button type="button" aria-label={`移除模板 ${template.label}`} disabled={disabled} onClick={onRemove}>
                    <X size={12} aria-hidden />
                </button>
            </span>
        </div>
    );
}

export function StudioChoiceControls({ catalog, choices, onChange, disabled }: {
    catalog?: StudioCatalog; choices: ViralStudioChoices; onChange: (next: ViralStudioChoices, changed: Kind) => void; disabled: boolean;
}) {
    const [open, setOpen] = useState<Kind>();
    return <div className="ss-studio-choices" aria-label="视频创作选项">
        {controls.map(({ kind, label, collection, icon: Icon }) => {
            const options = (catalog?.[collection] || emptyEntries).filter((entry) => !entry.disabled);
            const selected = options.find((entry) => entry.id === choices[kind]);
            return <StudioPopover key={kind} label={label} detail={label} value={selected?.label} icon={<Icon size={15} aria-hidden />} wide="library"
                open={!disabled && open === kind} onOpen={(next) => setOpen(next && !disabled ? kind : undefined)}>
                <StudioChoicePanel kind={kind} label={label} options={options} selected={selected} onSelect={(choice) => {
                    onChange({ ...choices, [kind]: choice?.id }, kind);
                    setOpen(undefined);
                }} />
            </StudioPopover>;
        })}
    </div>;
}

const PAGE_SIZE = 16;
export function StudioTemplateGallery({ catalog, loading, failed, onRetry, selected, onSelect }: {
    catalog?: StudioCatalog; loading: boolean; failed: boolean; onRetry: () => void; selected?: string; onSelect: (id: string) => void;
}) {
    const entries = useMemo(() => (catalog?.creatives || emptyEntries).filter((item) => !item.disabled), [catalog?.creatives]);
    const [category, setCategory] = useState("全部");
    const [limit, setLimit] = useState(PAGE_SIZE);
    const [search, setSearch] = useState("");
    const query = search.trim().toLowerCase();
    const visible = useMemo(() => {
        const matches = filterCreativeChoices(entries, category);
        return query ? matches.filter((item) =>
            [item.label, item.category, item.note, ...(item.tags || [])].some((field) => field?.toLowerCase().includes(query)),
        ) : matches;
    }, [entries, category, query]);
    const results = useRef<HTMLDivElement>(null);
    const input = useRef<HTMLInputElement>(null);
    const next = useRef<HTMLButtonElement>(null);
    const resetList = () => {
        setLimit(PAGE_SIZE);
        if (results.current) results.current.scrollTop = 0;
    };
    const clearSearch = () => {
        setSearch("");
        resetList();
        input.current?.focus();
    };
    useEffect(() => {
        const target = next.current;
        if (!target || !results.current || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(([entry]) => {
            if (entry.isIntersecting) setLimit((previous) => previous + PAGE_SIZE);
        }, { root: results.current, rootMargin: "120px" });
        observer.observe(target);
        return () => observer.disconnect();
    }, [limit, visible.length, query, category]);
    return <section className="ss-studio-gallery" aria-label="视频创作模板">
        {entries.length > 0 ? <>
            <div className="ss-gallery-toolbar">
                <StudioCreativeFilters choices={entries} category={category} onChange={(value) => { setCategory(value); resetList(); }} />
                <div className="ss-gallery-search">
                    <Search size={15} aria-hidden />
                    <input ref={input} type="search" aria-label="搜索模板或类型" placeholder="搜索模板或类型" value={search}
                        onChange={(event) => { setSearch(event.target.value); resetList(); }}
                        onKeyDown={(event) => {
                            if (event.nativeEvent.isComposing) return;
                            if (event.key === "Enter") event.preventDefault();
                            if (event.key === "Escape" && search) {
                                event.preventDefault();
                                event.stopPropagation();
                                clearSearch();
                            }
                        }} />
                    {search && <button type="button" aria-label="清空搜索" onClick={clearSearch}><X size={14} aria-hidden /></button>}
                </div>
            </div>
            <div className="ss-gallery-results" ref={results} aria-label="模板列表" role="region" tabIndex={0}>
                {visible.length ? <div className="mk-directions">
                    {visible.slice(0, limit).map((item) => <StudioCreativeCard asTemplate key={item.id} item={item} selected={selected === item.id} onCopy={() => onSelect(item.id)} />)}
                </div> : <div className="ss-studio-gallery-empty" role="status">
                    没有匹配的模板
                    <button type="button" className="ss-ghost" onClick={() => { setCategory("全部"); clearSearch(); }}>重置筛选</button>
                </div>}
                {visible.length > limit && <button className="ss-ghost" type="button" ref={next} onClick={() => setLimit((previous) => previous + PAGE_SIZE)}>浏览更多模板</button>}
            </div>
        </> : <div className="ss-studio-gallery-empty" role="status">
            {loading ? "正在读取创作模板…" : failed ? "暂时无法读取创作模板" : "当前没有开放的创作模板"}
            {failed && <button type="button" className="ss-ghost" onClick={onRetry}>重新读取</button>}
        </div>}
    </section>;
}
