import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Button, Input } from "antd";
import { Search } from "lucide-react";

import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { listSkills, type Skill } from "@/services/api/skills";
import { useUserStore } from "@/stores/use-user-store";

export type SkillChoice = Pick<Skill, "skillId" | "skillName">;

export function SkillLibraryColumn({ open, selectedId, onSelect }: { open: boolean; selectedId: string; onSelect: (skill: SkillChoice) => void }) {
    const userId = useUserStore((state) => state.user?.id);
    const [keyword, setKeyword] = useState("");
    const search = useDebouncedValue(keyword.trim(), 250);
    const catalog = useInfiniteQuery({
        queryKey: ["skills", "available", userId, search],
        queryFn: ({ pageParam, signal }) => listSkills({ scope: "available", search, page: pageParam, pageSize: 20 }, signal),
        initialPageParam: 1,
        getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.page + 1 : undefined),
        enabled: open,
        staleTime: 30_000,
    });
    const skills = catalog.data?.pages.flatMap((page) => page.skills) || [];
    return (
        <aside>
            <Input size="small" prefix={<Search className="size-3.5" />} allowClear placeholder="搜索技能库" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
            <div className="drama-skill-import-list thin-scrollbar">
                {skills.map((skill) => (
                    <button key={skill.skillId} type="button" aria-pressed={skill.skillId === selectedId} onClick={() => onSelect(skill)}>
                        <strong>{skill.skillName}</strong>
                        <span>{skill.description}</span>
                    </button>
                ))}
                {catalog.isLoading && <div className="drama-skill-import-empty">正在读取技能库…</div>}
                {catalog.isSuccess && !skills.length && <div className="drama-skill-import-empty">{search ? "没有匹配的技能" : "技能库暂无可用技能"}</div>}
                {catalog.isError && (
                    <div role="alert" className="drama-skill-import-empty">
                        {catalog.error.message}
                    </div>
                )}
                {catalog.isError && !catalog.isFetchNextPageError && <Button onClick={() => catalog.refetch()}>重新读取</Button>}
                {catalog.hasNextPage && (
                    <Button size="small" loading={catalog.isFetchingNextPage} onClick={() => catalog.fetchNextPage()}>
                        {catalog.isFetchNextPageError ? "重新加载这一页" : "加载更多技能"}
                    </Button>
                )}
            </div>
        </aside>
    );
}
