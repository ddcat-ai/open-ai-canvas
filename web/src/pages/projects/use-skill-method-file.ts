import { useQuery } from "@tanstack/react-query";
import { isWritingMethodFile } from "@/lib/skills/skill-method-files";
import { SKILL_TEXT_LIMIT_BYTES } from "@/lib/skills/skill-workbench-model";
import { getSkillFile, listSkillFiles } from "@/services/api/skills";
import { useUserStore } from "@/stores/use-user-store";

export function useSkillMethodFile(open: boolean, skillId: string, path: string) {
    const userId = useUserStore((state) => state.user?.id);
    const filesQuery = useQuery({ queryKey: ["skills", userId, skillId, "files"], queryFn: () => listSkillFiles(skillId), enabled: open && Boolean(skillId), staleTime: 60_000 });
    const files = (filesQuery.data?.files || []).filter(isWritingMethodFile);
    const file = files.find((entry) => entry.path === path);
    const largeFile = Boolean(file && file.size > SKILL_TEXT_LIMIT_BYTES);
    const fileQuery = useQuery({ queryKey: ["skills", userId, skillId, "file", path], queryFn: () => getSkillFile(skillId, path), enabled: open && Boolean(file) && !largeFile, staleTime: 60_000 });
    const content = fileQuery.data?.file.content || "";
    const preview = fileQuery.error?.message || (fileQuery.isLoading ? "正在读取…" : content);
    const canReference = Boolean(file && (largeFile || content.trim()) && !filesQuery.isError && !fileQuery.isError);
    return { filesQuery, files, largeFile, content, preview, canReference };
}
