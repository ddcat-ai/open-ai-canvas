import { afterEach, expect, test } from "bun:test";
import { apiClient } from "@/services/api/request";
import { listCommerceSkillOptions } from "@/services/api/commerce-skills";
import { emptyEcommerceDraft, normalizeEcommerceReferenceGroups, saveEcommerceProject, type EcommerceProject } from "@/services/api/ecommerce";
import { useUserStore } from "@/stores/use-user-store";

const original = apiClient.request;
afterEach(() => {
    apiClient.request = original;
    useUserStore.setState({ hydrated: false, user: null });
});

test("ordinary planning reads only business options and saves selection IDs", async () => {
    useUserStore.setState({ hydrated: true, user: { id: "member", username: "member", displayName: "Member", role: "user", status: "active" } });
    const requests: { url?: string; data?: unknown }[] = [];
    const option = { skillId: "installed", skillName: "Creative method", versionId: "v1", contentHash: "hash" };
    apiClient.request = (async (config) => {
        requests.push({ url: config.url, data: config.data });
        return { data: { code: 0, data: config.method === "get" ? { skills: [option] } : {}, msg: "ok" }, status: 200, headers: {} };
    }) as typeof apiClient.request;
    expect(await listCommerceSkillOptions()).toEqual({ skills: [option] });
    const draft = { ...emptyEcommerceDraft(), skillIds: [option.skillId] };
    expect(normalizeEcommerceReferenceGroups(draft).skillIds).toEqual(["installed"]);
    await saveEcommerceProject({ id: "owned-project", revision: 1, name: "Product" } as EcommerceProject, draft, null);
    expect(requests.map((request) => request.url)).toEqual(["/ecommerce/skills/options", "/ecommerce/projects/owned-project"]);
    expect((requests[1].data as { draft: { skillIds: string[] } }).draft.skillIds).toEqual(["installed"]);
});
