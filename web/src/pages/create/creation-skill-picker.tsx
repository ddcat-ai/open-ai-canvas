import { useCallback, useEffect, useRef, useState } from "react";
import { App } from "antd";
import { Blocks, X } from "lucide-react";

import { CanvasAgentSkillLibraryModal } from "@/components/canvas/canvas-agent-skill-library-modal";
import { AGENT_PINNED_SKILL_LIMIT } from "@/components/canvas/canvas-cloud-agent-settings";
import { curationQuery, useSkillCuration } from "@/components/skills/skill-curation-browser";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { canvasThemes } from "@/lib/canvas-theme";
import { addSkill, listAddedSkills, listSkillLibraryCategories, listSkills, type Skill, type SkillCategory, type SkillLibraryCategory } from "@/services/api/skills";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { useUserStore } from "@/stores/use-user-store";

export function CreationSelectedSkillsBar({
    skills,
    disabled,
    onRemove,
    onOpen,
}: {
    skills: Skill[];
    disabled?: boolean;
    onRemove: (skillId: string) => void;
    onOpen?: () => void;
}) {
    if (!skills.length) return null;
    return (
        <div className="flex flex-wrap items-center gap-1.5 px-3 pt-2.5 pb-0.5" role="list" aria-label="已挂载技能">
            {skills.map((skill) => (
                <span
                    key={skill.skillId}
                    role="listitem"
                    title={skill.description || skill.skillName}
                    className="inline-flex max-w-56 items-center gap-1 rounded-full border border-blue-500/25 bg-blue-500/10 px-2.5 py-0.5 text-xs font-medium text-blue-600 dark:text-blue-300"
                >
                    <Blocks className="size-3 shrink-0" aria-hidden="true" />
                    <button type="button" className="truncate text-left hover:underline" disabled={disabled} onClick={onOpen}>
                        {skill.skillName}
                    </button>
                    <button
                        type="button"
                        className="ml-0.5 inline-flex size-3.5 shrink-0 items-center justify-center rounded-full opacity-70 hover:bg-blue-500/20 hover:opacity-100 disabled:pointer-events-none"
                        disabled={disabled}
                        aria-label={`移除技能 ${skill.skillName}`}
                        onClick={() => onRemove(skill.skillId)}
                    >
                        <X className="size-2.5" aria-hidden="true" />
                    </button>
                </span>
            ))}
        </div>
    );
}

export function CreationSkillModal({
    open,
    installedSkills,
    selectedSkillIds,
    onClose,
    onToggle,
    onInstalledSkillsChange,
}: {
    open: boolean;
    installedSkills: Skill[];
    selectedSkillIds: string[];
    onClose: () => void;
    onToggle: (skillId: string) => void;
    onInstalledSkillsChange: (skills: Skill[]) => void;
}) {
    const { message } = App.useApp();
    const userId = useUserStore((state) => state.user?.id);
    const theme = canvasThemes[useActiveTheme()];
    const curationState = useSkillCuration(open);
    const [platformCategory, setPlatformCategory] = useState("");
    const [category, setCategory] = useState("all");
    const [search, setSearch] = useState("");
    const debouncedSearch = useDebouncedValue(search.trim(), 250);
    const [marketSkills, setMarketSkills] = useState<Skill[]>([]);
    const [categories, setCategories] = useState<SkillCategory[]>([]);
    const [libraryCategories, setLibraryCategories] = useState<SkillLibraryCategory[]>([]);
    const [page, setPage] = useState(1);
    const [hasMore, setHasMore] = useState(false);
    const [loading, setLoading] = useState(false);
    const requestKeyRef = useRef("");

    useEffect(() => {
        if (curationState.curation?.enabled) setCategory("all");
    }, [curationState.curation?.enabled]);

    useEffect(() => {
        if (!open || !userId) return;
        let active = true;
        void Promise.all([listAddedSkills(), listSkillLibraryCategories()])
            .then(([added, libCats]) => {
                if (!active) return;
                onInstalledSkillsChange(added.skills);
                setLibraryCategories(libCats.categories);
            })
            .catch(() => {
                // Keep existing list on transient error
            });
        return () => {
            active = false;
        };
    }, [open, userId, onInstalledSkillsChange]);

    useEffect(() => {
        if (!open || !userId) return;
        const key = JSON.stringify([userId, category, debouncedSearch, platformCategory, curationState.curation?.revision, curationState.curation?.enabled]);
        requestKeyRef.current = key;
        let active = true;
        setLoading(true);
        void listSkills({
            scope: "public",
            page: 1,
            pageSize: 30,
            search: debouncedSearch || undefined,
            tag: !curationState.curation?.enabled && category !== "all" ? category : undefined,
            ...(curationState.curation?.enabled ? curationQuery(curationState.curation, platformCategory) : {}),
        })
            .then((result) => {
                if (!active || requestKeyRef.current !== key) return;
                setMarketSkills(result.skills);
                setCategories(result.categories);
                setPage(result.page);
                setHasMore(result.hasMore);
            })
            .catch(() => {
                if (active && requestKeyRef.current === key) {
                    setMarketSkills([]);
                    setHasMore(false);
                }
            })
            .finally(() => {
                if (active && requestKeyRef.current === key) setLoading(false);
            });
        return () => {
            active = false;
        };
    }, [open, userId, category, debouncedSearch, platformCategory, curationState.curation?.revision, curationState.curation?.enabled]);

    const handleLoadMore = useCallback(async () => {
        if (loading || !hasMore || !userId) return;
        const key = requestKeyRef.current;
        setLoading(true);
        try {
            const result = await listSkills({
                scope: "public",
                page: page + 1,
                pageSize: 30,
                search: debouncedSearch || undefined,
                tag: !curationState.curation?.enabled && category !== "all" ? category : undefined,
                ...(curationState.curation?.enabled ? curationQuery(curationState.curation, platformCategory) : {}),
            });
            if (requestKeyRef.current !== key) return;
            setMarketSkills((current) => [...current, ...result.skills.filter((skill) => !current.some((item) => item.skillId === skill.skillId))]);
            setCategories(result.categories);
            setPage(result.page);
            setHasMore(result.hasMore);
        } catch {
            void message.error("加载更多技能失败，请重试");
        } finally {
            if (requestKeyRef.current === key) setLoading(false);
        }
    }, [category, curationState.curation?.enabled, debouncedSearch, hasMore, loading, message, page, platformCategory, userId]);

    const handleInstall = useCallback(
        async (skill: Skill) => {
            await addSkill(skill.skillId);
            const [added, libCats] = await Promise.all([listAddedSkills(), listSkillLibraryCategories().catch(() => ({ categories: libraryCategories }))]);
            onInstalledSkillsChange(added.skills);
            setLibraryCategories(libCats.categories);
            setMarketSkills((current) => current.map((item) => (item.skillId === skill.skillId ? { ...item, isAdded: true, addedCount: (item.addedCount || 0) + 1 } : item)));
            if (!selectedSkillIds.includes(skill.skillId) && selectedSkillIds.length < AGENT_PINNED_SKILL_LIMIT) {
                onToggle(skill.skillId);
            }
            void message.success(`已安装并挂载「${skill.skillName}」`);
        },
        [libraryCategories, message, onInstalledSkillsChange, onToggle, selectedSkillIds],
    );

    return (
        <CanvasAgentSkillLibraryModal
            curationState={curationState}
            platformCategory={platformCategory}
            onPlatformCategoryChange={setPlatformCategory}
            open={open}
            theme={theme}
            installedSkills={installedSkills.filter((skill) => skill.isAdded)}
            marketSkills={marketSkills}
            selectedSkillIds={selectedSkillIds}
            categories={categories}
            libraryCategories={libraryCategories}
            category={category}
            search={search}
            loading={loading}
            hasMore={hasMore}
            onClose={onClose}
            onCategoryChange={setCategory}
            onSearch={setSearch}
            onToggle={onToggle}
            onInstall={handleInstall}
            onLoadMore={handleLoadMore}
        />
    );
}
