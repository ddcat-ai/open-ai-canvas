import { afterAll, afterEach, beforeEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaAssetSettings, DramaSkillRef } from "@/services/api/drama";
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
const { App, ConfigProvider } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { apiClient } = await import("@/services/api/request");
const { updateAdminSkillInfo } = await import("@/services/api/admin-skills");
const { listSkillFiles } = await import("@/services/api/skills");
const { useUserStore } = await import("@/stores/use-user-store");
const { default: SkillsPage } = await import("@/pages/skills");
const { SkillEditorDrawer } = await import("@/pages/skills/skill-editor-drawer");
const { PromptSkillField } = await import("@/pages/projects/prompt-skill");
const { DramaTextSteps } = await import("@/pages/projects/step-settings");
const { AssetSchemePicker } = await import("@/pages/projects/asset-scheme");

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
const workflow = { skillId: "yingce-short-drama-workflow", skillName: "影策短剧制作工作流" };
const presetMethods = {
    bible: { skillId: "zen-drama-assets", skillName: "ZenStory 资产", path: "SKILL.md" },
    script: { ...workflow, path: "references/studio-storyboard.md" },
    prompt: { ...workflow, path: "references/studio-segment-prompt.md" },
};
let root: ReturnType<typeof createRoot>;
let host: HTMLDivElement;
let request: ReturnType<typeof spyOn<typeof apiClient, "request">>;
let catalogSkill: Skill;

beforeEach(() => {
    catalogSkill = skill;
    useUserStore.setState({ hydrated: true, user: { id: "member", username: "member", displayName: "Member", role: "user", status: "active" } });
    request = spyOn(apiClient, "request").mockImplementation((async (config) => {
        let data: unknown;
        if (config.url?.startsWith("/skills?")) {
            const params = new URLSearchParams(config.url.split("?")[1]);
            const firstPage = params.get("scope") === "available" ? Array.from({ length: 20 }, (_, index) => ({ ...skill, skillId: `other-${index}`, skillName: `库内技能${index}` })) : [];
            const rows = [...firstPage, catalogSkill].filter((item) => item.skillName.includes(params.get("search") || ""));
            const page = Number(params.get("page") || 1);
            const pageSize = Number(params.get("pageSize") || 20);
            const hasMore = page * pageSize < rows.length;
            data = { skills: rows.slice((page - 1) * pageSize, page * pageSize), totalCount: rows.length, hasMore, nextOffset: hasMore ? page * pageSize : 0, page, pageSize, categories: [] };
        } else if (config.url === "/dramas/settings-presets/recommended") data = { id: "dialogue-driven", name: "自然叙事 · 智能分段", settings: Object.fromEntries(Object.entries(presetMethods).map(([step, method]) => [`${step}Skill`, method])) };
        else if (config.url === "/skills/recommendations") data = { industries: [] };
        else if (config.url === "/dramas/models") data = { options: { text: [], image: [], video: [] } };
        else if (config.url === "/skills/added") data = { skills: [catalogSkill] };
        else if (config.url === "/skills/curation") data = { enabled: false, revision: 0, categories: [], assignments: [] };
        else if (config.url === "/skills/library-categories") data = { categories: [], totalCount: 1, uncategorizedCount: 1 };
        else if (config.url === "/skills/legacy-owned/files") data = { files: [file, { ...file, path: "references/h3-format.md" }, { ...file, path: "references/long-guide.md", size: 600_000 }, { ...file, path: "scripts/tests/case05_general_bad.md" }] };
        else if (config.url === "/skills/legacy-owned/file") data = { file: { file, content: config.params?.path === "references/h3-format.md" ? "字".repeat(3999) : "# 工作法正文", binary: false } };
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

async function openCatalogSkill() {
    await act(async () => host.querySelector<HTMLButtonElement>(".skill-tile-open")!.click());
}

async function becomeAdmin() {
    await act(async () => useUserStore.setState({ user: { ...useUserStore.getState().user!, role: "admin" } }));
}

test("普通用户可打开无封面的技能描述，管理员可浏览正文并管理自有技能", async () => {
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
    await openCatalogSkill();
    const description = document.querySelector(".skill-description-modal")!;
    expect(description.querySelector("h2")?.textContent).toBe(skill.skillName);
    expect(description.querySelector(".skill-description-modal-copy")?.textContent).toBe(skill.description);
    expect(description.querySelector(".skill-tile-glyph")?.textContent?.trim()).toBe("已");
    expect(description.querySelector('button[aria-label="放大查看技能展示图"]')).toBeNull();
    expect(document.querySelector(".skill-package-shell")).toBeNull();
    expect(request.mock.calls.some(([config]) => config.url?.startsWith(`/skills/${skill.skillId}`))).toBe(false);
    await act(async () => description.querySelector<HTMLButtonElement>(".skill-description-modal-close")!.click());
    await becomeAdmin();
    expect(host.textContent).toContain("安装技能");
    expect(host.querySelector(".skill-tile-edit")).not.toBeNull();
    await openCatalogSkill();
    const detail = document.querySelector(".skill-package-shell")!;
    expect(detail.querySelector("main")?.textContent).toContain("工作法正文");
    expect(detail.querySelector('button[aria-label="收藏"]')?.getAttribute("aria-pressed")).toBe("false");
    expect(detail.querySelector<HTMLButtonElement>('button[aria-label="我的技能"]')?.disabled).toBe(true);
    for (const label of ["同步", "技能信息", "作者工作台"]) expect(detail.querySelector(`button[aria-label="${label}"]`)).not.toBeNull();
});

test("普通用户可更换短剧写作技能，编辑工作台只向管理员展示", async () => {
    const client = new QueryClient();
    await client.fetchQuery({ queryKey: ["skills", "member", skill.skillId, "files"], queryFn: () => listSkillFiles(skill.skillId) });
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

const pickerButton = (label: string) => Array.from(document.querySelectorAll<HTMLButtonElement>(".drama-skill-import button")).find((item) => item.textContent?.includes(label));

async function clickPicker(label: string) {
    const button = pickerButton(label);
    expect(button?.disabled).toBe(false);
    await act(async () => button!.click());
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
}

test("短剧从技能库下一页直接选用未添加的公开大手册", async () => {
    catalogSkill = { ...skill, isOwner: false, isAdded: false, ownerUid: "admin", skillName: "公开导演手册" };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let selection: DramaSkillRef | undefined;
    await act(async () =>
        root.render(
            <MemoryRouter>
                <QueryClientProvider client={client}>
                    <PromptSkillField
                        step="script"
                        onChange={(choice) => {
                            selection = choice;
                        }}
                    />
                </QueryClientProvider>
            </MemoryRouter>,
        ),
    );
    await act(async () => host.querySelector<HTMLButtonElement>(".drama-pskill-current button")!.click());
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(document.querySelector('input[placeholder="搜索技能库"]')).not.toBeNull();
    expect(document.querySelector(".drama-skill-import-head")?.textContent).toContain("按用量计费");
    await clickPicker("加载更多技能");
    await clickPicker(catalogSkill.skillName);
    await clickPicker("references/long-guide.md");
    expect(document.querySelector(".drama-skill-import-content")?.textContent).toContain("可直接选用");
    await clickPicker("使用这个文件");
    expect(selection).toEqual({ skillId: catalogSkill.skillId, skillName: catalogSkill.skillName, path: "references/long-guide.md" });
    expect(request.mock.calls.some(([config]) => config.url?.includes("scope=available") && config.url.includes("page=2"))).toBe(true);
    expect(request.mock.calls.some(([config]) => config.url?.includes("/added") || config.method !== "get")).toBe(false);
    client.clear();
});

test("导演预设使用内置分集和资产技能，并分别采用分镜与视频子文件", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let selection: Partial<Record<string, DramaSkillRef>> | undefined;
    await act(async () =>
        root.render(
            <MemoryRouter>
                <QueryClientProvider client={client}>
                    <DramaTextSteps
                        onModelsChange={() => {}}
                        skills={{ plan: { skillId: "laoli-script-adaptation", skillName: "六阶段", path: "SKILL.md" } }}
                        onSkillChange={() => {}}
                        onDirectorPreset={(preset) => {
                            selection = preset;
                        }}
                        textThinking={{}}
                        onThinkingChange={() => {}}
                    />
                </QueryClientProvider>
            </MemoryRouter>,
        ),
    );
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const apply = Array.from(host.querySelectorAll("button")).find((button) => button.textContent?.includes("应用短剧导演预设"));
    expect(apply?.disabled).toBe(false);
    await act(async () => {
        apply!.click();
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(selection?.plan).toBeUndefined();
    expect(selection).toEqual(presetMethods);
    expect(request.mock.calls.some(([config]) => config.url === "/dramas/settings-presets/recommended")).toBe(true);
    expect(request.mock.calls.some(([config]) => config.url === "/skills/added" || config.method !== "get")).toBe(false);
    client.clear();
});

test("参考图模板从全库搜索文件，大文件给出原文入口，超长选段保留原提示词", async () => {
    catalogSkill = { ...skill, isOwner: false, isAdded: false, skillName: "公开资产卡" };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const value: DramaAssetSettings = { mode: "portrait", characterRatio: "1:1", characterPrompt: "旧角色提示词", scenePrompt: "场景", propPrompt: "道具" };
    client.setQueryData(["drama-asset-schemes"], { schemes: [{ mode: "portrait", name: "肖像", characterPrompt: value.characterPrompt, ratio: "1:1" }], scenePrompt: "场景", propPrompt: "道具" });
    let imported: DramaAssetSettings | undefined;
    await act(async () =>
        root.render(
            <MemoryRouter>
                <App>
                    <QueryClientProvider client={client}>
                        <AssetSchemePicker
                            value={value}
                            onChange={(next) => {
                                imported = next;
                            }}
                        />
                    </QueryClientProvider>
                </App>
            </MemoryRouter>,
        ),
    );
    await act(async () =>
        Array.from(host.querySelectorAll("button"))
            .find((button) => button.textContent?.trim() === "从技能导入")!
            .click(),
    );
    const search = document.querySelector<HTMLInputElement>('input[placeholder="搜索技能库"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(search, catalogSkill.skillName);
        search.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 300));
    });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await clickPicker(catalogSkill.skillName);
    await clickPicker("references/long-guide.md");
    expect(pickerButton("导入整份文件")?.disabled).toBe(true);
    expect(pickerButton("导入选中内容")?.disabled).toBe(true);
    expect(document.querySelector(".drama-skill-import-caption a")?.getAttribute("href")).toContain("/file/raw?path=references%2Flong-guide.md");
    await clickPicker("references/h3-format.md");
    await clickPicker("导入整份文件");
    expect(imported).toBeUndefined();
    expect(document.body.textContent).toContain("请在原文中选择较短的段落");
    await clickPicker("SKILL.md");
    await clickPicker("导入整份文件");
    expect(imported?.sourceSkillId).toBe(catalogSkill.skillId);
    expect(imported?.characterPrompt).toContain("{{角色名称}}");
    expect(request.mock.calls.some(([config]) => config.url === "/skills/added" || config.method !== "get")).toBe(false);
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
    await openCatalogSkill();
    const description = document.querySelector(".skill-description-modal")!;
    expect(description.textContent).toContain(skill.description);
    expect(description.querySelector("img, video, button[aria-label=同步]")).toBeNull();
    await act(async () => description.querySelector<HTMLButtonElement>(".skill-description-modal-close")!.click());
    await becomeAdmin();
    await openCatalogSkill();
    const detail = document.querySelector(".skill-package-shell")!;
    expect(detail.querySelector("header img")).toBeNull();
    expect(detail.querySelector('button[aria-label="已加入"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(detail.querySelector(".skill-package-header a")?.getAttribute("href")).toBe(`https://github.com/owner/skills/tree/main/skills/${encodeURIComponent("分镜")}`);
    expect(detail.textContent).toContain("最近检查");
    expect(detail.textContent).toContain("同步失败，当前版本仍可使用");
    expect(detail.querySelector('.skill-package-actions button[aria-label="同步"]')).not.toBeNull();
    expect(detail.querySelector('.skill-package-actions button[aria-label="技能信息"]')).toBeNull();
});

test("技能描述和详情显示首张图片，封面加载失败时仍可打开并阅读技能", async () => {
    catalogSkill = { ...skill, ownerUid: "yingce-system", isOwner: false, isAdded: false, isLike: true, showcaseMedia: [clip, cover] };
    await act(async () =>
        root.render(
            <MemoryRouter>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <SkillsPage />
                    </App>
                </ConfigProvider>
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
    await openCatalogSkill();
    const description = document.querySelector(".skill-description-modal")!;
    const descriptionImage = description.querySelector("img")!;
    expect(descriptionImage.getAttribute("src")).toBe(cover.showcaseUrl);
    await import("@/components/canvas/canvas-image-preview");
    const zoom = description.querySelector<HTMLButtonElement>('button[aria-label="放大查看技能展示图"]')!;
    expect(zoom.getAttribute("aria-haspopup")).toBe("dialog");
    await act(async () => zoom.click());
    const preview = document.querySelector(".canvas-image-preview-modal")!;
    expect(preview.querySelector('img[alt="技能展示图原图"]')?.getAttribute("src")).toBe(cover.showcaseUrl);
    await act(async () => preview.querySelector<HTMLButtonElement>("button.ant-modal-close")!.click());
    expect(document.querySelector(".canvas-image-preview-modal")).toBeNull();
    await act(async () => descriptionImage.dispatchEvent(new Event("error")));
    expect(description.querySelector('button[aria-label="放大查看技能展示图"]')).toBeNull();
    expect(description.querySelector(".skill-description-modal-copy")?.textContent).toBe(skill.description);
    await act(async () => description.querySelector<HTMLButtonElement>(".skill-description-modal-close")!.click());
    await becomeAdmin();
    await openCatalogSkill();
    const detail = document.querySelector(".skill-package-shell")!;
    const detailImage = detail.querySelector("header img")!;
    expect(detailImage.getAttribute("src")).toBe(cover.showcaseUrl);
    expect(detail.querySelector('button[aria-label="放大查看技能展示图"]')?.getAttribute("aria-haspopup")).toBe("dialog");
    expect(detail.querySelector('button[aria-label="已收藏"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(detail.querySelector('button[aria-label="加入技能"]')?.getAttribute("aria-pressed")).toBe("false");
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
