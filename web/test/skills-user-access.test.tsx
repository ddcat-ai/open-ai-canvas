import { afterAll, afterEach, beforeEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { Skill } from "@/services/api/skills";

const dom = new Window({ url: "https://skills.example.com/skills" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { MemoryRouter } = await import("react-router");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { apiClient } = await import("@/services/api/request");
const { updateAdminSkillInfo } = await import("@/services/api/admin-skills");
const { listSkillFiles } = await import("@/services/api/skills");
const { useUserStore } = await import("@/stores/use-user-store");
const { default: SkillsPage } = await import("@/pages/skills");
const { SkillEditorDrawer } = await import("@/pages/skills/skill-editor-drawer");
const { PromptSkillField } = await import("@/pages/projects/prompt-skill");

const skill: Skill = {
    skillId: "legacy-owned",
    skillName: "已有技能",
    description: "可继续使用的工作法",
    instruction: "# 工作法正文",
    versionId: "v1",
    version: "1",
    contentHash: "hash",
    fileCount: 1,
    totalBytes: 30,
    sourceType: "github",
    sourceUrl: "",
    sourceRef: "main",
    sourceSubdir: "",
    sourceCommit: "",
    syncStatus: "synced",
    autoUpdate: false,
    status: 1,
    markdownUrl: "",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
    source: 0,
    tag: "drama",
    sortWeight: 0,
    isPrivate: false,
    likeCount: 0,
    isLike: false,
    ownerUid: "member",
    effectiveUser: { name: "用户", avatarUrl: "", uid: "member" },
    originalSkillId: null,
    showcaseMedia: [],
    addedCount: 1,
    isTest: false,
    extraInfo: "",
    isAdded: true,
    isOwner: true,
};
const file = { path: "SKILL.md", kind: "markdown", mimeType: "text/markdown", size: 30, sha256: "hash" };
const cover = { type: "image", showcaseUri: "", showcaseUrl: "/skill-covers/shot-board.webp" } as const;
const clip = { type: "video", showcaseUri: "", showcaseUrl: "https://media.example.com/storyboard.mp4" } as const;
let root: ReturnType<typeof createRoot>;
let host: HTMLDivElement;
let request: ReturnType<typeof spyOn<typeof apiClient, "request">>;
let catalogSkill: Skill;

beforeEach(() => {
    catalogSkill = skill;
    useUserStore.setState({ hydrated: true, user: { id: "member", username: "member", displayName: "Member", role: "user", status: "active" } });
    request = spyOn(apiClient, "request").mockImplementation((async (config) => {
        let data: unknown;
        if (config.url?.startsWith("/skills?")) data = { skills: [catalogSkill], totalCount: 1, hasMore: false, nextOffset: 0, page: 1, pageSize: 20, categories: [] };
        else if (config.url === "/skills/added") data = { skills: [catalogSkill] };
        else if (config.url === "/skills/curation") data = { enabled: false, revision: 0, categories: [], assignments: [] };
        else if (config.url === "/skills/library-categories") data = { categories: [], totalCount: 1, uncategorizedCount: 1 };
        else if (config.url === "/skills/legacy-owned/files") data = { files: [file, { ...file, path: "references/h3-format.md" }, { ...file, path: "scripts/tests/case05_general_bad.md" }] };
        else if (config.url === "/skills/legacy-owned/file") data = { file: { file, content: "# 工作法正文", binary: false } };
        else if (config.url === "/skills/legacy-owned") data = { skill: catalogSkill };
        else if (config.method === "put" && config.url === "/admin/skills/legacy-owned") data = { skill: catalogSkill };
        else throw new Error(`Unexpected skill request: ${config.method} ${config.url}`);
        return { data: { code: 0, data, msg: "ok" }, status: 200, headers: {} };
    }) as typeof apiClient.request);
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    request.mockRestore();
    useUserStore.setState({ hydrated: false, user: null });
});
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, descriptor] of globals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test("普通用户能在真实技能页浏览正文，旧技能所有者也没有上传或编辑入口", async () => {
    await act(async () =>
        root.render(
            <MemoryRouter>
                <App>
                    <SkillsPage />
                </App>
            </MemoryRouter>,
        ),
    );
    expect(host.textContent).toContain("已有技能");
    expect(host.textContent).toContain("按行业推荐");
    expect(host.textContent).not.toContain("安装技能");
    expect(host.querySelector(".skill-tile-edit")).toBeNull();
    expect(host.querySelector(".skill-tile img")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('button[title="已有技能"]')!.click());
    const detail = document.querySelector(".skill-package-shell")!;
    expect(detail.textContent).toContain("工作法正文");
    expect(detail.querySelector('button[aria-label="放大查看技能展示图"]')).toBeNull();
    expect(detail.querySelector('button[aria-label="收藏"]')?.getAttribute("aria-pressed")).toBe("false");
    expect(detail.querySelector<HTMLButtonElement>('button[aria-label="我的技能"]')?.disabled).toBe(true);
    expect(detail.querySelector(".skill-package-actions")?.textContent).not.toContain("同步");
    expect(detail.querySelector(".skill-package-actions")?.textContent).not.toContain("技能信息");
    expect(detail.querySelector(".skill-package-actions")?.textContent).not.toContain("作者工作台");
    await act(async () => useUserStore.setState({ user: { ...useUserStore.getState().user!, role: "admin" } }));
    expect(host.textContent).toContain("安装技能");
    expect(host.querySelector(".skill-tile-edit")).not.toBeNull();
    for (const label of ["同步", "技能信息", "作者工作台"]) expect(detail.querySelector(`button[aria-label="${label}"]`)).not.toBeNull();
});

test("普通用户可更换短剧写作技能，编辑工作台只向管理员展示", async () => {
    const client = new QueryClient();
    await client.fetchQuery({ queryKey: ["skills", skill.skillId, "files"], queryFn: () => listSkillFiles(skill.skillId) });
    await act(async () =>
        root.render(
            <MemoryRouter>
                <QueryClientProvider client={client}>
                    <PromptSkillField value={{ skillId: skill.skillId, skillName: skill.skillName, path: "SKILL.md" }} onChange={() => {}} />
                </QueryClientProvider>
            </MemoryRouter>,
        ),
    );
    expect(host.textContent).toContain("已有技能");
    expect(host.textContent?.replace(/\s/g, "")).toContain("更换");
    expect(host.querySelector(".drama-pskill-edit")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>(".drama-pskill-current button")!.click());
    const methods = document.querySelector(".drama-skill-import-body")!;
    expect(methods.textContent).toContain("references/h3-format.md");
    expect(methods.textContent).not.toContain("case05_general_bad");
    await act(async () => useUserStore.setState({ user: { ...useUserStore.getState().user!, role: "admin" } }));
    expect(host.querySelector(".drama-pskill-edit")?.getAttribute("href")).toBe("/skills/legacy-owned/edit");
    client.clear();
});

test("精选技能定位到 GitHub 子目录，管理员能单独同步平台维护的技能", async () => {
    catalogSkill = {
        ...skill,
        source: 3,
        ownerUid: "yingce-system",
        isOwner: false,
        sourceUrl: "https://github.com/owner/skills",
        sourceSubdir: "skills/分镜",
        autoUpdate: true,
        lastCheckedAt: "2026-11-25T02:00:00Z",
        syncStatus: "failed",
        showcaseMedia: [clip],
    };
    await act(async () =>
        root.render(
            <MemoryRouter>
                <App>
                    <SkillsPage />
                </App>
            </MemoryRouter>,
        ),
    );
    expect(host.querySelector(".skill-tile img")).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('button[title="已有技能"]')!.click());
    const detail = document.querySelector(".skill-package-shell")!;
    expect(detail.querySelector("header img")).toBeNull();
    expect(detail.querySelector('button[aria-label="已加入"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(detail.querySelector(".skill-package-header a")?.getAttribute("href")).toBe(`https://github.com/owner/skills/tree/main/skills/${encodeURIComponent("分镜")}`);
    expect(detail.textContent).toContain("最近检查");
    expect(detail.textContent).toContain("同步失败，当前版本仍可使用");
    expect(detail.querySelector(".skill-package-actions")?.textContent).not.toContain("同步");
    await act(async () => useUserStore.setState({ user: { ...useUserStore.getState().user!, role: "admin" } }));
    expect(detail.querySelector(".skill-package-actions")?.textContent).toContain("同步");
    expect(detail.querySelector(".skill-package-actions")?.textContent).not.toContain("技能信息");
});

test("技能卡片和详情显示首张图片，封面加载失败时仍可打开并阅读技能", async () => {
    catalogSkill = { ...skill, ownerUid: "yingce-system", isOwner: false, isAdded: false, isLike: true, showcaseMedia: [clip, cover] };
    await act(async () =>
        root.render(
            <MemoryRouter>
                <App>
                    <SkillsPage />
                </App>
            </MemoryRouter>,
        ),
    );
    const card = host.querySelector(".skill-tile")!;
    const cardImage = card.querySelector("img")!;
    expect(cardImage.getAttribute("src")).toBe(cover.showcaseUrl);
    expect(cardImage.getAttribute("loading")).toBe("lazy");
    expect(card.querySelector('button[aria-label="放大查看技能展示图"]')).toBeNull();
    await act(async () => {
        cardImage.dispatchEvent(new Event("error"));
    });
    expect(card.querySelector("img")).toBeNull();
    expect(card.textContent).toContain(skill.description);
    await act(async () => card.querySelector<HTMLButtonElement>(".skill-tile-open")!.click());
    const detail = document.querySelector(".skill-package-shell")!;
    const detailImage = detail.querySelector("header img")!;
    expect(detailImage.getAttribute("src")).toBe(cover.showcaseUrl);
    expect(detail.querySelector('button[aria-label="已收藏"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(detail.querySelector('button[aria-label="加入技能"]')?.getAttribute("aria-pressed")).toBe("false");
    const zoom = detail.querySelector<HTMLButtonElement>('button[aria-label="放大查看技能展示图"]')!;
    expect(zoom.getAttribute("aria-haspopup")).toBe("dialog");
    await act(async () => {
        zoom.click();
        await import("@/components/canvas/canvas-image-preview");
    });
    const preview = document.querySelector(".canvas-image-preview-modal")!;
    expect(preview.querySelector('img[alt="技能展示图原图"]')?.getAttribute("src")).toBe(cover.showcaseUrl);
    await act(async () => preview.querySelector<HTMLButtonElement>("button.ant-modal-close")!.click());
    expect(document.querySelector(".canvas-image-preview-modal")).toBeNull();
    expect(detail.querySelector("main")?.textContent).toContain("工作法正文");
    await act(async () => {
        detailImage.dispatchEvent(new Event("error"));
    });
    expect(detail.querySelector("header img")).toBeNull();
    expect(detail.querySelector('button[aria-label="放大查看技能展示图"]')).toBeNull();
    expect(detail.querySelector("main")?.textContent).toContain("工作法正文");
    expect(detail.querySelector(".skill-package-actions")?.textContent).toContain("收藏");
});

test("管理员保存资料时保留原同源封面，其他媒体地址需要有效 HTTP(S) 链接", async () => {
    catalogSkill = { ...skill, showcaseMedia: [cover] };
    useUserStore.setState({ user: { ...useUserStore.getState().user!, role: "admin" } });
    await act(async () =>
        root.render(
            <App>
                <SkillEditorDrawer open skill={catalogSkill} admin={{ save: updateAdminSkillInfo }} onSaved={() => {}} onClose={() => {}} />
            </App>,
        ),
    );
    const drawer = document.querySelector(".admin-drawer-panel")!;
    const save = Array.from(drawer.querySelectorAll("button")).find((button) => button.textContent?.includes("保存技能"))!;
    const mediaInput = drawer.querySelector<HTMLInputElement>('input[placeholder="https://example.com/media"]')!;
    const submittedMedia = () => request.mock.calls.filter(([config]) => config.url === "/admin/skills/legacy-owned").map(([config]) => config.data.showcaseMedia);
    const enterUrl = async (value: string) => {
        await act(async () => {
            Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(mediaInput, value);
            mediaInput.dispatchEvent(new Event("input", { bubbles: true }));
        });
    };
    expect(mediaInput.value).toBe(cover.showcaseUrl);
    await act(async () => save.click());
    expect(submittedMedia()).toEqual([[cover]]);
    for (const url of ["/some-other-file", "ftp://media.example.com/video"]) {
        await enterUrl(url);
        await act(async () => save.click());
        expect(drawer.textContent).toContain("请输入有效的 HTTP(S) 媒体链接");
        expect(submittedMedia()).toHaveLength(1);
    }
    const external = "https://media.example.com/replacement.webp";
    await enterUrl(external);
    await act(async () => save.click());
    expect(submittedMedia()).toEqual([[cover], [{ ...cover, showcaseUrl: external }]]);
});
