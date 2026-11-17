import { afterAll, afterEach, beforeEach, describe, expect, spyOn, test } from "bun:test";
import { act, createElement } from "react";
import { Window } from "happy-dom";
import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router";
import { RequireAuth } from "@/components/auth/require-auth";
import { RequireSkillAdmin } from "@/components/auth/require-skill-admin";
import { canManageSkills, canViewSkills } from "@/lib/skill-access";
import { useUserStore, type LocalUser } from "@/stores/use-user-store";
import { apiClient } from "@/services/api/request";
import {
    addSkill,
    createSkill,
    deleteSkill,
    getSkill,
    installGitHubSkill,
    installSkillRecommendations,
    invalidateAddedSkillsCache,
    likeSkill,
    listAddedSkills,
    listSkillLibraryCategories,
    listSkillPresets,
    listSkillRecommendations,
    listSkills,
    removeSkill,
    saveSkillFiles,
    setSkillAgentMode,
    setSkillLibraryCategory,
    syncSkill,
    updateSkill,
    withSkillManageAccess,
    withSkillViewAccess,
} from "@/services/api/skills";
import { getSkillCuration } from "@/services/api/skill-curation";
import { ensureDefaultCanvasAgentSkill, DEFAULT_CANVAS_AGENT_SKILL_ID } from "@/services/skill-defaults";
import { skillRuntime } from "@/services/skill-runtime";
import { getEcommerceSkillPrompt } from "@/services/api/ecommerce";
import { createAgentRun, sendAgentMessage } from "@/services/api/agent";
import { createDrama } from "@/services/api/drama";
import { createSkillLibraryCategory } from "@/services/api/skills";

const dom = new Window({ url: "https://skills.example.com/skills" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, Event: dom.Event, IS_REACT_ACT_ENVIRONMENT: true })) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, descriptor] of globals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

const admin: LocalUser = { id: "skills-access-admin", username: "admin", displayName: "Admin", role: "admin", status: "active" };
const member: LocalUser = { id: "skills-access-member", username: "member", displayName: "Member", role: "user", status: "active" };
const envelope = (data: unknown) => ({ data: { code: 0, data, msg: "ok" }, status: 200, headers: {} });
const baseSkill = {
    skillId: "skill-1",
    skillName: "技能",
    description: "简介",
    versionId: "v1",
    version: "1",
    contentHash: "hash",
    fileCount: 1,
    totalBytes: 8,
    sourceType: "markdown",
    sourceUrl: "",
    sourceRef: "",
    sourceSubdir: "",
    sourceCommit: "",
    syncStatus: "synced",
    autoUpdate: false,
    status: 1,
    markdownUrl: "",
    createdAt: "",
    updatedAt: "",
    source: 1,
    tag: "creative",
    sortWeight: 0,
    isPrivate: false,
    likeCount: 0,
    isLike: false,
    ownerUid: "owner",
    effectiveUser: { name: "Owner", avatarUrl: "", uid: "owner" },
    originalSkillId: null,
    showcaseMedia: [],
    addedCount: 0,
    isTest: false,
    extraInfo: "",
    isAdded: false,
    isOwner: false,
};

function readEnvelope(url: string): unknown {
    if (url.includes("/skills/added")) return { skills: [] };
    if (url.includes("/skills/library-categories")) return { categories: [], totalCount: 0, uncategorizedCount: 0 };
    if (url.includes("/skills/recommendations")) return { industries: [], installedTotal: 0 };
    if (url.includes("/skills/presets")) return { presets: [] };
    if (url.includes("/skills/curation")) return { enabled: false, revision: 1, categories: [], assignments: [] };
    if (url.includes("/skills/")) return { skill: { ...baseSkill } };
    return { skills: [], totalCount: 0, hasMore: false, nextOffset: 0, page: 1, pageSize: 20, categories: [] };
}

beforeEach(() => {
    useUserStore.setState({ hydrated: true, user: admin });
    invalidateAddedSkillsCache();
});
afterEach(() => {
    useUserStore.setState({ hydrated: false, user: null });
    invalidateAddedSkillsCache();
});

describe("skill view/manage access split", () => {
    test("canViewSkills requires a logged-in user while canManageSkills requires an administrator", () => {
        expect(canViewSkills({ hydrated: false, user: admin })).toBe(false);
        expect(canViewSkills({ hydrated: true, user: null })).toBe(false);
        expect(canViewSkills({ hydrated: true, user: member })).toBe(true);
        expect(canViewSkills({ hydrated: true, user: admin })).toBe(true);
        expect(canManageSkills({ hydrated: true, user: member })).toBe(false);
        expect(canManageSkills({ hydrated: true, user: admin })).toBe(true);
        expect(canManageSkills({ hydrated: false, user: admin })).toBe(false);
    });

    test("read wrappers allow ordinary users and reject anonymous sessions without a request", async () => {
        const request = spyOn(apiClient, "request").mockImplementation((async () => envelope({ skills: [] })) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            await expect(withSkillViewAccess(() => Promise.resolve("ok"))).resolves.toBe("ok");
            useUserStore.setState({ hydrated: true, user: null });
            await expect(withSkillViewAccess(() => Promise.resolve("ok"))).rejects.toMatchObject({ status: 401 });
            await expect(withSkillManageAccess(() => Promise.resolve("ok"))).rejects.toMatchObject({ status: 403 });
            expect(request).not.toHaveBeenCalled();
        } finally {
            request.mockRestore();
        }
    });
});

describe("administrator workspace guard", () => {
    test("blocks ordinary users from the skill edit workbench and allows administrators", async () => {
        let mounts = 0;
        const PrivilegedPage = () => {
            mounts += 1;
            return createElement("div", null, "PRIVATE SKILL");
        };
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        try {
            useUserStore.setState({ hydrated: false, user: admin });
            await act(async () => root.render(createElement(MemoryRouter, { initialEntries: ["/skills/private/edit"] }, createElement(RequireSkillAdmin, { children: createElement(PrivilegedPage) }))));
            expect(mounts).toBe(0);
            await act(async () => useUserStore.setState({ hydrated: true, user: member }));
            expect(host.textContent).toContain("技能管理仅供管理员操作");
            expect(mounts).toBe(0);
            await act(async () => useUserStore.setState({ user: admin }));
            expect(host.textContent).toContain("PRIVATE SKILL");
            expect(mounts).toBe(1);
            await act(async () => useUserStore.setState({ user: member }));
            expect(host.textContent).not.toContain("PRIVATE SKILL");
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });

    test("the /skills route wrapper only requires a login", async () => {
        let mounts = 0;
        const SkillsProxy = () => {
            mounts += 1;
            return createElement("div", null, "SKILL LIBRARY");
        };
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            await act(async () => root.render(createElement(MemoryRouter, { initialEntries: ["/skills"] }, createElement(RequireAuth, { children: createElement(SkillsProxy) }))));
            expect(host.textContent).toContain("SKILL LIBRARY");
            expect(mounts).toBe(1);
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });
});

describe("ordinary users can browse and use skills", () => {
    test("read APIs issue requests instead of being blocked before the backend", async () => {
        const calls: string[] = [];
        const request = spyOn(apiClient, "request").mockImplementation((async (config) => {
            calls.push(`${config.method}:${config.url}`);
            return envelope(readEnvelope(String(config.url)));
        }) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            await listSkills({ scope: "public" });
            await listAddedSkills();
            await getSkill(baseSkill.skillId);
            await listSkillLibraryCategories();
            await listSkillPresets();
            await listSkillRecommendations();
            await getSkillCuration();
            expect(calls.length).toBeGreaterThanOrEqual(7);
        } finally {
            request.mockRestore();
        }
    });

    test("writes are pre-blocked for ordinary users and still call the backend for administrators", async () => {
        const request = spyOn(apiClient, "request").mockImplementation((async (config) => {
            if (String(config.url).includes("/skills/") && config.method !== "put") return envelope({ skill: { ...baseSkill, isAdded: true } });
            return envelope({ skill: { ...baseSkill, isAdded: true }, deleted: true, changed: true, files: [] });
        }) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            const writes = [
                () => addSkill("skill-1"),
                () => removeSkill("skill-1"),
                () => installGitHubSkill({ url: "https://github.com/example/skill" }),
                () => createSkill({ skillName: "x", description: "x", instruction: "# x", tag: "creative", isPrivate: false, markdownUrl: "", showcaseMedia: [], extraInfo: "" }),
                () => updateSkill("skill-1", { skillName: "x", description: "x", instruction: "# x", tag: "creative", isPrivate: false, markdownUrl: "", showcaseMedia: [], extraInfo: "" }),
                () => deleteSkill("skill-1"),
                () => syncSkill("skill-1"),
                () => saveSkillFiles("skill-1", { baseVersionId: "v1", operations: [] }),
                () => createSkillLibraryCategory({ name: "分类" }),
                () => setSkillLibraryCategory("skill-1", ""),
                () => installSkillRecommendations("drama", []),
            ];
            for (const write of writes) await expect(write()).rejects.toMatchObject({ status: 403 });
            expect(request).not.toHaveBeenCalled();
            // 收藏与 Agent 使用方式是用户自己的「使用」偏好，登录即可。
            useUserStore.setState({ user: admin });
            await likeSkill("skill-1");
            await setSkillAgentMode("skill-1", "manual");
            await addSkill("skill-1");
            expect(request).toHaveBeenCalled();
        } finally {
            request.mockRestore();
        }
    });

    test("skill runtime loads installed skill files for ordinary users", async () => {
        const calls: string[] = [];
        const request = spyOn(apiClient, "request").mockImplementation((async (config) => {
            calls.push(String(config.url));
            if (String(config.url).includes("/files")) return envelope({ files: [{ path: "SKILL.md", kind: "markdown", mimeType: "text/markdown", size: 10, sha256: "sha" }] });
            if (String(config.url).includes("/file")) return envelope({ file: { file: { path: "SKILL.md", kind: "markdown", mimeType: "text/markdown", size: 10, sha256: "sha" }, content: "# 方法\n\n按步骤执行", binary: false } });
            return envelope({});
        }) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            const result = await skillRuntime.prepare({
                profile: "creation",
                prompt: "使用 @[skill:skill-1] 创作",
                skills: [{ ...baseSkill, isAdded: true } as never],
                selectedSkillIds: ["skill-1"],
            });
            expect(calls.length).toBeGreaterThan(0);
            expect(result.prompt).toContain("按步骤执行");
            expect(result.selectedSkills.map((item) => item.skillId)).toEqual(["skill-1"]);
        } finally {
            request.mockRestore();
        }
    });

    test("ordinary ecommerce planner prompt reads installed skill bodies", async () => {
        const request = spyOn(apiClient, "request").mockImplementation((async () => envelope({ prompt: "技能正文" })) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            await expect(getEcommerceSkillPrompt(["skill-1"])).resolves.toBe("技能正文");
            expect(request).toHaveBeenCalledTimes(1);
        } finally {
            request.mockRestore();
        }
    });

    test("ordinary agent and drama requests keep skill refs for backend ownership checks", async () => {
        let body: unknown;
        const request = spyOn(apiClient, "request").mockImplementation((async (config) => {
            body = config.data;
            return envelope({ run: {}, project: {} });
        }) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: member });
            const input = { canvasId: "", prompt: "正常对话", idempotencyKey: "permission-test", pinnedSkillIds: ["skill-1"], contextScope: ["canvas", "skills"] as never[] };
            await createAgentRun(input);
            expect(body).toMatchObject({ pinnedSkillIds: ["skill-1"], contextScope: ["canvas", "skills"] });
            await sendAgentMessage("run-1", input);
            expect(body).toMatchObject({ pinnedSkillIds: ["skill-1"] });
            await createDrama({
                name: "普通短剧",
                chapters: [],
                settings: { promptSkill: { skillId: "skill-1", path: "SKILL.md" }, bibleSkill: { skillId: "skill-1", path: "SKILL.md" } },
                budgetMicrocredits: 0,
                start: false,
            });
            expect((body as { settings?: { promptSkill?: { skillId?: string } } }).settings?.promptSkill?.skillId).toBe("skill-1");
        } finally {
            request.mockRestore();
        }
    });

    test("default skill bootstrap never installs for ordinary users but does for administrators", async () => {
        let adds = 0;
        const dependencies = {
            listAdded: async () => ({ skills: [] as never[] }),
            get: async () => ({ skill: { ...baseSkill, skillId: DEFAULT_CANVAS_AGENT_SKILL_ID, isAdded: false } as never }),
            add: async () => {
                adds += 1;
                return { skill: { ...baseSkill, skillId: DEFAULT_CANVAS_AGENT_SKILL_ID, isAdded: true } as never };
            },
        };
        useUserStore.setState({ hydrated: true, user: member });
        await ensureDefaultCanvasAgentSkill(dependencies);
        expect(adds).toBe(0);
        useUserStore.setState({ hydrated: true, user: admin });
        await ensureDefaultCanvasAgentSkill(dependencies);
        expect(adds).toBe(1);
    });

    test("an account switch discards in-flight and cached skill catalogs", async () => {
        let resolveOld!: (value: unknown) => void;
        let reads = 0;
        const request = spyOn(apiClient, "request").mockImplementation((() => {
            reads += 1;
            return reads === 1
                ? new Promise((resolve) => {
                      resolveOld = resolve;
                  })
                : Promise.resolve(envelope({ skills: [{ skillId: "fresh" }] }));
        }) as typeof apiClient.request);
        try {
            useUserStore.setState({ hydrated: true, user: admin });
            const pending = listAddedSkills();
            useUserStore.setState({ user: member });
            resolveOld(envelope({ skills: [{ skillId: "other-account" }] }));
            expect(await pending).toEqual({ skills: [] });
            const fresh = await listAddedSkills();
            expect(reads).toBe(2);
            expect(fresh.skills.map((skill) => skill.skillId)).toEqual(["fresh"]);
        } finally {
            request.mockRestore();
        }
    });
});
