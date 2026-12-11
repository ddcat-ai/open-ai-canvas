import type { StateStorage } from "zustand/middleware";

import { localForageStorageForScope } from "@/lib/localforage-storage";
import { projectDraft, type EcommerceProject } from "@/services/api/ecommerce";

const KEY = "shop-detail-projects-v1";
const LIMIT = 100;

function retainedProjects(projects: EcommerceProject[]) {
    let completed = 0;
    return projects
        .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt))
        .filter((project) => {
            const status = projectDraft(project).execution?.status || project.status;
            return ["queued", "running", "planning", "submitting", "awaiting_confirmation"].includes(status) || completed++ < LIMIT;
        });
}

/** Result metadata only; generated image bytes stay in the browser's media cache. */
export function createDetailProjectCache(storageFor: (scope: string) => StateStorage = localForageStorageForScope) {
    const scopes = new Map<string, { projects: EcommerceProject[] | null; writes: Promise<unknown>; loading?: Promise<EcommerceProject[] | null> }>();
    const entryFor = (scope: string) => {
        let entry = scopes.get(scope);
        if (!entry) {
            entry = { projects: null, writes: Promise.resolve() };
            scopes.set(scope, entry);
        }
        return entry;
    };
    const read = (scope: string) => entryFor(scope).projects;
    const remember = (scope: string, incoming: EcommerceProject[], replace = false) => {
        const entry = entryFor(scope);
        const previous = new Map((entry.projects || []).map((project) => [project.id, project]));
        const next = replace ? new Map<string, EcommerceProject>() : new Map(previous);
        for (const project of incoming) {
            const saved = next.get(project.id) || previous.get(project.id);
            next.set(project.id, saved && saved.revision > project.revision ? saved : project);
        }
        // Keep the server list in memory; bound only completed history on disk.
        // Newer completed work must never evict an active run.
        entry.projects = [...next.values()].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt));
        const serialized = JSON.stringify(retainedProjects([...entry.projects]));
        entry.writes = entry.writes.catch(() => undefined).then(() => storageFor(scope).setItem(KEY, serialized));
        // Passive caching is best-effort; an explicit flush must report failure
        // so the outbox retains its recoverable submission until saved.
        void entry.writes.catch(() => undefined);
        return entry.projects;
    };
    return {
        read,
        remember,
        load(scope: string) {
            const entry = entryFor(scope);
            if (entry.projects !== null) return Promise.resolve(entry.projects);
            entry.loading ??= (async () => {
                try {
                    const raw = await storageFor(scope).getItem(KEY);
                    const saved: unknown = raw ? JSON.parse(raw) : null;
                    // A server response, local deletion or live update wins over a late disk read.
                    if (entry.projects === null && Array.isArray(saved)) {
                        entry.projects = retainedProjects(
                            saved.filter((project): project is EcommerceProject => project && typeof project.id === "string" && typeof project.draftJson === "string" && typeof project.planJson === "string" && typeof project.revision === "number"),
                        );
                    }
                } catch {
                    // Server loading remains available when browser storage is unavailable.
                }
                return entry.projects;
            })();
            return entry.loading;
        },
        forget(scope: string, ids: string[]) {
            return remember(
                scope,
                (read(scope) || []).filter((project) => !ids.includes(project.id)),
                true,
            );
        },
        async flush(scope: string) {
            await entryFor(scope).writes;
        },
    };
}

export const detailProjectCache = createDetailProjectCache();
