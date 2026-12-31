import type { SkillPackageFile } from "@/services/api/skills";

export function isWritingMethodFile(file: SkillPackageFile) {
    return (file.kind === "markdown" || file.kind === "text") && !file.path.startsWith("scripts/tests/");
}
