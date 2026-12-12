import { useEffect, useMemo, useState } from "react";
import { Empty, Input, Spin } from "antd";
import { Check, Library, Search } from "lucide-react";

export type PromptLibraryCategory = {
    id: string;
    name: string;
    description: string;
    repository: string;
    license: string;
    count: number;
    file: string;
};

export type PromptLibraryItem = {
    id: string;
    title: string;
    prompt: string;
    coverUrl: string;
    tags: string[];
};

type PromptLibraryIndex = {
    version: number;
    updatedAt: string;
    categories: PromptLibraryCategory[];
};

const basePath = import.meta.env.BASE_URL.replace(/\/$/, "");
const ALL = "__all__";

function promptExcerpt(item: PromptLibraryItem) {
    const text = item.prompt.replace(/\s+/g, " ").trim();
    const type = text.match(/(?:^|[,，;；]\s*)(type|subject|style|instruction)\s*[:：]\s*([^,，;；]+)/i);
    if (type) return `${type[1]}: ${type[2]}`.slice(0, 120);
    return text.slice(0, 120);
}

export function PromptLibraryBrowser({
    mode = "page",
    onUse,
    usedId,
}: {
    mode?: "page" | "modal";
    onUse: (item: PromptLibraryItem, category: PromptLibraryCategory) => void;
    usedId?: string;
}) {
    const [index, setIndex] = useState<PromptLibraryIndex | null>(null);
    const [items, setItems] = useState<PromptLibraryItem[]>([]);
    const [categoryId, setCategoryId] = useState(ALL);
    const [tag, setTag] = useState(ALL);
    const [query, setQuery] = useState("");
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [visible, setVisible] = useState(60);

    useEffect(() => {
        let cancelled = false;
        setLoading(true);
        setError("");
        void fetch(`${basePath}/prompt-library/index.json`)
            .then((response) => {
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                return response.json() as Promise<PromptLibraryIndex>;
            })
            .then(async (value) => {
                const result = await Promise.all(
                    value.categories.map(async (category) => {
                        const response = await fetch(`${basePath}/prompt-library/${category.file}`);
                        if (!response.ok) return [] as PromptLibraryItem[];
                        const list = (await response.json()) as PromptLibraryItem[];
                        return Array.isArray(list) ? list : [];
                    }),
                );
                if (cancelled) return;
                setIndex(value);
                setItems(result.flat());
            })
            .catch((cause) => {
                if (!cancelled) setError(cause instanceof Error ? cause.message : "提示词库读取失败");
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, []);

    const categoryById = useMemo(() => new Map((index?.categories || []).map((category) => [category.id, category])), [index]);
    const itemCategory = (item: PromptLibraryItem) => {
        const prefix = (index?.categories || []).find((category) => item.id.startsWith(`${category.id}-`));
        return prefix || index?.categories[0];
    };
    const categoryItems = useMemo(() => (categoryId === ALL ? items : items.filter((item) => item.id.startsWith(`${categoryId}-`))), [categoryId, items]);
    const tags = useMemo(() => {
        const counts = new Map<string, number>();
        for (const item of categoryItems) for (const value of item.tags || []) counts.set(value, (counts.get(value) || 0) + 1);
        return Array.from(counts.entries())
            .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
            .slice(0, 36);
    }, [categoryItems]);
    const filtered = useMemo(() => {
        const keyword = query.trim().toLowerCase();
        return categoryItems.filter((item) => {
            if (tag !== ALL && !(item.tags || []).includes(tag)) return false;
            if (!keyword) return true;
            return `${item.title} ${item.prompt} ${(item.tags || []).join(" ")}`.toLowerCase().includes(keyword);
        });
    }, [categoryItems, query, tag]);
    const activeCategory = categoryId === ALL ? null : categoryById.get(categoryId);

    useEffect(() => {
        setVisible(60);
    }, [categoryId, query, tag]);

    return (
        <div className={`flex min-h-0 ${mode === "page" ? "h-full" : "h-[min(760px,calc(100dvh-120px))]"} flex-col overflow-hidden bg-background text-foreground md:flex-row`}>
            <aside className="thin-scrollbar flex shrink-0 gap-3 overflow-x-auto border-b border-border p-3 md:w-60 md:flex-col md:overflow-y-auto md:border-b-0 md:border-r">
                <div className="shrink-0">
                    <div className="mb-2 px-2 text-[11px] font-semibold uppercase tracking-wide text-foreground/35">分类</div>
                    <button type="button" onClick={() => { setCategoryId(ALL); setTag(ALL); }} className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-left text-xs ${categoryId === ALL ? "bg-foreground/[0.08] font-semibold" : "hover:bg-foreground/[0.04]"}`}>
                        <span>全部</span>
                        <span className="tabular-nums opacity-40">{items.length}</span>
                    </button>
                    {(index?.categories || []).map((category) => (
                        <button
                            key={category.id}
                            type="button"
                            onClick={() => { setCategoryId(category.id); setTag(ALL); }}
                            className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs ${category.id === categoryId ? "bg-foreground/[0.08] font-semibold" : "hover:bg-foreground/[0.04]"}`}
                            title={category.description}
                        >
                            <span className="truncate">{category.name}</span>
                            <span className="shrink-0 tabular-nums opacity-40">{category.count}</span>
                        </button>
                    ))}
                </div>
                <div className="min-w-40 shrink-0 border-l border-border pl-3 md:border-l-0 md:border-t md:pl-0 md:pt-3">
                    <div className="mb-2 px-2 text-[11px] font-semibold uppercase tracking-wide text-foreground/35">标签</div>
                    <button type="button" onClick={() => setTag(ALL)} className={`mb-0.5 block w-full rounded-lg px-2.5 py-1.5 text-left text-xs ${tag === ALL ? "bg-foreground/[0.08] font-semibold" : "hover:bg-foreground/[0.04]"}`}>全部</button>
                    {tags.map(([value, count]) => (
                        <button key={value} type="button" onClick={() => setTag(value)} className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs ${tag === value ? "bg-foreground/[0.08] font-semibold" : "hover:bg-foreground/[0.04]"}`}>
                            <span className="truncate">{value}</span>
                            <span className="shrink-0 tabular-nums opacity-35">{count}</span>
                        </button>
                    ))}
                </div>
            </aside>

            <section className="flex min-h-0 min-w-0 flex-1 flex-col">
                <header className="shrink-0 border-b border-border p-4">
                    <div className="flex flex-wrap items-end justify-between gap-3">
                        <div className="min-w-0">
                            <h1 className="m-0 flex items-center gap-2 text-lg font-semibold">
                                <Library className="size-5" />
                                提示词库
                            </h1>
                            <p className="mt-1 text-xs text-foreground/45">
                                {activeCategory?.description || "整理公开提示词库，按分类、标签与关键词查找，直接复制到画布节点。"}
                            </p>
                        </div>
                        <span className="text-xs tabular-nums text-foreground/40">{filtered.length} / {items.length}</span>
                    </div>
                    <Input
                        allowClear
                        size="large"
                        className="mt-3"
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        prefix={<Search className="size-4 text-foreground/35" />}
                        placeholder="搜索标题、描述或提示词"
                    />
                    <div className="mt-2 flex flex-wrap items-center gap-2 text-[11px] text-foreground/35">
                        <span className="rounded border border-border px-1.5 py-0.5">{activeCategory?.license || "CC BY 4.0"}</span>
                        {activeCategory?.repository ? <a className="hover:text-foreground" href={activeCategory.repository} target="_blank" rel="noreferrer">来源 GitHub</a> : <span>公开提示词库，按分类查看来源与授权</span>}
                        {tag !== ALL ? <button type="button" className="rounded-full border border-border px-2 py-0.5 hover:text-foreground" onClick={() => setTag(ALL)}>标签：{tag} ×</button> : null}
                    </div>
                </header>

                <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto p-4">
                    {loading ? <div className="grid h-full place-items-center"><Spin /></div> : null}
                    {!loading && error ? <Empty description={`读取失败：${error}`} /> : null}
                    {!loading && !error && !filtered.length ? <Empty description="没有找到匹配的提示词" className="py-16" /> : null}
                    {!loading && !error && filtered.length ? (
                        <>
                            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4 min-[1800px]:grid-cols-5">
                                {filtered.slice(0, visible).map((item) => {
                                const category = itemCategory(item);
                                return (
                                    <article key={item.id} className="group flex min-w-0 flex-col overflow-hidden rounded-xl border border-border bg-foreground/[0.02] transition hover:border-foreground/25">
                                        <div className="relative aspect-[4/3] overflow-hidden bg-foreground/[0.04]">
                                            {item.coverUrl ? (
                                                <img src={item.coverUrl} alt="" loading="lazy" className="size-full object-cover transition duration-300 group-hover:scale-[1.02]" onError={(event) => { event.currentTarget.style.display = "none"; }} />
                                            ) : null}
                                        </div>
                                        <div className="flex flex-1 flex-col p-3">
                                            <h3 className="m-0 line-clamp-2 text-sm font-semibold leading-5">{item.title}</h3>
                                            <p className="mt-1.5 line-clamp-2 text-[11px] leading-4 text-foreground/45">{promptExcerpt(item)}</p>
                                            <div className="mt-2 flex flex-wrap gap-1">
                                                {category ? <span className="rounded bg-foreground/[0.06] px-1.5 py-0.5 text-[10px] text-foreground/45">{category.name}</span> : null}
                                                {(item.tags || []).slice(0, 3).map((value) => <span key={value} className="rounded border border-border px-1.5 py-0.5 text-[10px] text-foreground/45">{value}</span>)}
                                            </div>
                                            <button
                                                type="button"
                                                onClick={() => onUse(item, category || { id: "", name: "提示词库", description: "", repository: "", license: "", count: 0, file: "" })}
                                                className="mt-3 inline-flex h-8 w-full items-center justify-center gap-1.5 rounded-lg border border-border bg-background text-xs font-medium transition hover:border-foreground/30 hover:bg-foreground/[0.04]"
                                            >
                                                {usedId === item.id ? <Check className="size-3.5" /> : null}
                                                使用
                                            </button>
                                        </div>
                                    </article>
                                );
                                })}
                            </div>
                            {visible < filtered.length ? (
                                <div className="mt-6 flex justify-center">
                                    <button type="button" onClick={() => setVisible((current) => current + 60)} className="rounded-lg border border-border px-4 py-2 text-xs font-medium hover:border-foreground/30 hover:bg-foreground/[0.04]">
                                        再显示 60 条（已显示 {Math.min(visible, filtered.length)} / {filtered.length}）
                                    </button>
                                </div>
                            ) : null}
                        </>
                    ) : null}
                </div>
            </section>
        </div>
    );
}
