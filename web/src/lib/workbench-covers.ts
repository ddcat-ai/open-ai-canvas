import catalog from "../../../backend/internal/workbench/seed/covers.json";

export const builtinWorkbenchCovers = catalog;
const coversByKey = new Map(catalog.map((cover) => [cover.key, cover]));

export function builtinWorkbenchCover(key?: string) {
    return key ? coversByKey.get(key) : undefined;
}

export function builtinWorkbenchCoverUrl(key: string) {
    return `/workbench-covers/${key}.webp`;
}
