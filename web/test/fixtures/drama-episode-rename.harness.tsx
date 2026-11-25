import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaEpisodeRow, DramaSegment, DramaSettings, DramaSummary } from "../../src/services/api/drama";
import type { EpisodeRewriteTarget } from "../../src/pages/projects/studio/episode-rewrite-modal";

const dom = new Window({ url: "http://localhost/projects/p1/e/ep1" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    CustomEvent: dom.CustomEvent,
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
    ResizeObserver: class {
        observe() {}
        unobserve() {}
        disconnect() {}
    },
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const originalHeight = Object.getOwnPropertyDescriptor(dom.HTMLElement.prototype, "offsetHeight");
const originalWidth = Object.getOwnPropertyDescriptor(dom.HTMLElement.prototype, "offsetWidth");
Object.defineProperties(dom.HTMLElement.prototype, {
    offsetHeight: {
        configurable: true,
        get() {
            return this.classList.contains("drama-rail-list") ? 480 : 0;
        },
    },
    offsetWidth: {
        configurable: true,
        get() {
            return this.classList.contains("drama-rail-list") ? 300 : 0;
        },
    },
});

const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider, useQuery } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const { ApiError, http } = await import("../../src/services/api/request");
const { getDrama, getDramaEpisode } = await import("../../src/services/api/drama");
const { dramaKeys } = await import("../../src/lib/drama/drama-query-keys");
const { EpisodeRail } = await import("../../src/pages/projects/studio/episode-rail");
const { EpisodeRenameModal } = await import("../../src/pages/projects/studio/episode-rename-modal");
const { EpisodeRewriteModal } = await import("../../src/pages/projects/studio/episode-rewrite-modal");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { createModelChannel, defaultConfig, normalizeConfigSnapshot, useConfigStore } = await import("../../src/stores/use-config-store");
const { useModelCatalogStore } = await import("../../src/stores/use-model-catalog-store");

const promptModel = { channelId: "studio", modelKey: "writer", label: "项目提示词模型" };
const defaultModel = { channelId: "studio", modelKey: "base", label: "项目默认模型" };
const inheritedSkill = { skillId: "dialogue", skillName: "对白写作", path: "SKILL.md" };

let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let client: InstanceType<typeof QueryClient>;
let episodes: DramaEpisodeRow[];
let patch: ReturnType<typeof spyOn<typeof http, "patch">>;
let failure: Error | undefined;
let pendingSave: Promise<void> | undefined;
let selected: string[];
let inserted: string[];
let deleted: string[];
let revision: number;
let pausedWithQueuedVideo: boolean;

beforeEach(() => {
    episodes = ["第一章 零悟性", "第二章 入门"].map((title, index) => ({
        id: `ep${index + 1}`,
        number: index + 1,
        title,
        synopsis: "原剧情简介",
        stage: "review",
        sourceFormat: "novel",
        error: "",
        shotCount: 3,
        durationMs: 45_000,
        approved: false,
        mediaReleased: false,
        awaitingMedia: false,
        finalStale: false,
        stats: { segments: 1, promptReady: 1, videoReady: 0, videoGenerated: 0, failed: 0 },
    }));
    failure = undefined;
    pendingSave = undefined;
    revision = 14;
    pausedWithQueuedVideo = false;
    selected = [];
    inserted = [];
    deleted = [];
    dom.localStorage.clear();
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    spyOn(http, "get").mockImplementation(async (path) => {
        if (path === "/dramas/p1") {
            return {
                project: { id: "p1" },
                production: { status: pausedWithQueuedVideo ? "paused" : "running", settings: { reviewMode: "auto", mediaMode: "auto", models: { text: defaultModel, promptText: promptModel }, scriptSkill: inheritedSkill, promptSkill: inheritedSkill } },
                episodes,
                inbox: [],
                inboxCount: 0,
                inboxFailureCount: 0,
                inboxRetryCounts: { images: 0, videos: 0 },
                jobCounts: {},
            } as never;
        }
        if (path === "/dramas/p1/episodes/ep2") return { episode: { ...episodes[1], revision }, shots: [{}, {}, {}], segments: [{ videoStatus: pausedWithQueuedVideo ? "queued" : "" }] } as never;
        if (path === "/dramas/models") return { options: { text: [defaultModel, promptModel].map((choice) => ({ choice })) } } as never;
        throw new Error(`Unexpected request: ${path}`);
    });
    patch = spyOn(http, "patch").mockImplementation(async (path, body) => {
        if (pendingSave) await pendingSave;
        if (failure) throw failure;
        const id = path.split("/").at(-1);
        const { title } = body as { title: string };
        episodes = episodes.map((episode) => (episode.id === id ? { ...episode, title } : episode));
        return { episode: episodes.find((episode) => episode.id === id) } as never;
    });
});

afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    client.clear();
    mock.restore();
});

afterAll(() => {
    if (originalHeight) Object.defineProperty(dom.HTMLElement.prototype, "offsetHeight", originalHeight);
    if (originalWidth) Object.defineProperty(dom.HTMLElement.prototype, "offsetWidth", originalWidth);
    for (const [key, value] of globals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
    dom.happyDOM.abort();
});

function Studio() {
    const summary = useQuery({ queryKey: dramaKeys.summary("p1"), queryFn: ({ signal }) => getDrama("p1", signal) });
    const detail = useQuery({ queryKey: dramaKeys.episode("p1", "ep2"), queryFn: ({ signal }) => getDramaEpisode("p1", "ep2", signal) });
    const [renaming, setRenaming] = useState<DramaEpisodeRow | null>(null);
    const [rewriting, setRewriting] = useState<EpisodeRewriteTarget | null>(null);
    return (
        <>
            <EpisodeRail
                episodes={summary.data?.episodes || []}
                currentId="ep1"
                planning={false}
                onSelect={(id) => selected.push(id)}
                onAdd={() => {}}
                onRename={setRenaming}
                onRewrite={(episode, scope) => setRewriting({ episode, scope })}
                onInsert={(episode, position) => inserted.push(`${episode.id}:${position}`)}
                onDelete={(episode) => deleted.push(episode.id)}
            />
            <output aria-label="第二集详情名称">{detail.data?.episode.title}</output>
            {renaming ? <EpisodeRenameModal projectId="p1" episode={renaming} onClose={() => setRenaming(null)} /> : null}
            {rewriting && summary.data ? (
                <EpisodeRewriteModal projectId="p1" target={rewriting} settings={summary.data.production.settings} paused={summary.data.production.status === "paused"} onClose={() => setRewriting(null)} onQueued={() => setRewriting(null)} />
            ) : null}
        </>
    );
}

async function settle() {
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 20));
    });
}

async function mount() {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <Studio />
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        ),
    );
    await settle();
}

function button(text: string) {
    const found = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "").includes(text.replace(/\s/g, "")));
    expect(found).toBeDefined();
    return found!;
}

function titleInput() {
    return document.querySelector<HTMLInputElement>('input[aria-label="分集名称"]')!;
}

async function enterTitle(title: string) {
    await act(async () => {
        const input = titleInput();
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(input, title);
        input.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
}

async function openMenu(number: number) {
    const more = document.querySelector<HTMLButtonElement>(`button[aria-label="第 ${number} 集更多操作"]`);
    expect(more).not.toBeNull();
    await act(async () => more!.click());
    await settle();
}

async function chooseMenu(text: string) {
    const item = [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((element) => !element.closest(".ant-dropdown-hidden") && element.textContent?.includes(text));
    expect(item).toBeDefined();
    await act(async () => item!.click());
    await settle();
}

test("卡片更多菜单可改非当前集名称，仅保存标题并刷新列表和详情", async () => {
    await mount();
    await openMenu(2);
    await chooseMenu("修改名称");
    expect(titleInput().value).toBe("第二章 入门");
    expect(titleInput().maxLength).toBe(60);
    expect(selected).toEqual([]);
    await enterTitle("  第二章 新的开始  ");
    let finishSave!: () => void;
    pendingSave = new Promise((resolve) => {
        finishSave = resolve;
    });
    await act(async () => button("保存名称").click());
    await settle();
    expect(patch).toHaveBeenCalledWith("/dramas/p1/episodes/ep2", { title: "第二章 新的开始" });
    expect(titleInput().disabled).toBe(true);
    expect(button("保存名称").disabled).toBe(true);
    await act(async () => button("保存名称").click());
    expect(patch).toHaveBeenCalledTimes(1);
    expect(episodes[1].title).toBe("第二章 入门");
    await act(async () => finishSave());
    await settle();
    expect(titleInput()).toBeNull();
    expect(document.querySelector('.drama-ep-title[title="第二章 新的开始"]')).not.toBeNull();
    expect(document.querySelector('[aria-label="第二集详情名称"]')!.textContent).toBe("第二章 新的开始");
    expect(episodes[0].title).toBe("第一章 零悟性");
    expect(episodes[1].synopsis).toBe("原剧情简介");
    expect(selected).toEqual([]);
});

test("非当前集只重写提示词，项目步骤模型可切换，失败保留选择并按本集新版本重试", async () => {
    pausedWithQueuedVideo = true;
    useUserStore.setState({ user: { id: "member", username: "member", displayName: "成员", role: "user", status: "active" }, hydrated: true });
    const channel = createModelChannel({
        id: "studio",
        name: "制作模型",
        scope: "system",
        models: ["base", "writer"],
        modelCosts: [defaultModel, promptModel].map((model) => ({ model: model.modelKey, displayName: model.label, channelLabel: `${model.label}线路`, capability: "text", unitPriceMicrocredits: 0 })),
    });
    useModelCatalogStore.setState({ status: "ready" });
    useConfigStore.setState({ config: normalizeConfigSnapshot({ config: { ...defaultConfig, channels: [channel] } }).config });
    const post = spyOn(http, "post")
        .mockImplementationOnce(async () => {
            revision++;
            throw new ApiError("本集已更新，请核对后重试", { status: 409 });
        })
        .mockImplementation(async () => ({ episode: { ...episodes[1], revision: revision + 1 }, shots: [], segments: [] }) as never);
    await mount();
    await openMenu(2);
    await chooseMenu("仅重写本集视频提示词");
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(dialog.textContent).toContain("第 2 集");
    expect(dialog.textContent).toContain("保留分镜与手写稿");
    expect(dialog.textContent).toContain("提交重写会撤出本集尚未派发的旧视频任务");
    expect(dialog.textContent).not.toContain("分镜拆分");
    expect(dialog.textContent).toContain(promptModel.label);
    expect(dialog.textContent).toContain(inheritedSkill.skillName);
    await act(async () => dialog.querySelector<HTMLButtonElement>('button[aria-label="不使用技能"]')!.click());
    await act(async () => dialog.querySelector<HTMLButtonElement>(".drama-model-picker button, button.drama-model-picker")!.click());
    await settle();
    const menu = document.querySelector<HTMLElement>(".canvas-model-picker-menu")!;
    await act(async () => menu.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }) as unknown as KeyboardEvent));
    const menuOption = (label: string) => [...menu.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.includes(label))!;
    await act(async () => menuOption(defaultModel.label).click());
    await act(async () => menuOption(`${defaultModel.label}线路`).click());
    expect(post).not.toHaveBeenCalled();
    await act(async () => button("确认重写").click());
    await settle();
    const payload = { scope: "prompts", revision: 14, prompt: { model: { ...defaultModel }, skill: null } };
    expect(post).toHaveBeenNthCalledWith(1, "/dramas/p1/episodes/ep2/rewrite", payload);
    expect(dialog.querySelector('[role="alert"]')?.textContent).toContain("本集已更新");
    await act(async () => button("确认重写").click());
    await settle();
    expect(post).toHaveBeenNthCalledWith(2, "/dramas/p1/episodes/ep2/rewrite", { ...payload, revision: 15 });
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(selected).toEqual([]);
});

test("重做分镜列出两个步骤和替换范围，继承各自模型与技能", async () => {
    useUserStore.setState({ user: { id: "member", username: "member", displayName: "成员", role: "user", status: "active" }, hydrated: true });
    const post = spyOn(http, "post").mockImplementation(async () => ({ episode: { ...episodes[1], revision: 15 }, shots: [], segments: [] }) as never);
    await mount();
    await openMenu(2);
    await chooseMenu("重做分镜及视频提示词");
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect([...dialog.querySelectorAll("legend")].map((item) => item.textContent)).toEqual(["分镜拆分", "视频提示词"]);
    expect(dialog.textContent).toContain("新分镜成功后会替换本集镜头、剧情段及段内编辑");
    await act(async () => button("取消").click());
    expect(post).not.toHaveBeenCalled();
    await openMenu(2);
    await chooseMenu("重做分镜及视频提示词");
    await act(async () => button("确认重写").click());
    await settle();
    expect(post).toHaveBeenCalledWith("/dramas/p1/episodes/ep2/rewrite", { scope: "storyboard_and_prompts", revision: 14, script: { model: defaultModel, skill: inheritedSkill }, prompt: { model: promptModel, skill: inheritedSkill } });
});

test("暂停的自动制作作品可在实际分镜页确认第二集新稿", async () => {
    const { default: DramaStudioPage } = await import("../../src/pages/projects/detail");
    const { MemoryRouter, Route, Routes } = await import("react-router");
    const episode = { ...episodes[1], rewriteReviewRequired: true, revision: 14 };
    const segment: DramaSegment = {
        id: "seg2",
        revision: 4,
        index: 0,
        title: "对话",
        shotIds: ["shot2"],
        durationMs: 5000,
        videoPrompt: "第二集重写稿",
        generated: "第二集重写稿",
        custom: false,
        promptStatus: "ready",
        videoModel: { logicalModelId: "video", label: "视频模型" },
        videoStatus: "",
        referenceMode: "auto",
        audioReferenceMode: "auto",
        request: { operation: "text_to_video", seconds: 5, maxVideoSeconds: 15, aspectRatio: "9:16", generateAudio: true, firstFramePending: false, references: [], referenceCapacity: 5, modelMaxImages: 5, header: "" },
    };
    const detail = { episode, shots: [{ id: "shot2", segmentIndex: 0, position: 0, durationMs: 5000, castIds: [], dialogue: "", action: "抬手" }], segments: [segment], chapters: [], jobs: [] };
    spyOn(http, "get").mockImplementation(async (path) => {
        switch (path) {
            case "/dramas/p1":
                return {
                    project: { id: "p1", name: "本集重写" },
                    production: { status: "paused", settings: { reviewMode: "auto", mediaMode: "auto", models: {}, assets: {}, storyboard: {}, aspectRatio: "9:16" }, planDone: true, chapterCount: 2, spentMicrocredits: 0, budgetMicrocredits: 0 },
                    episodes: [episodes[0], episode],
                    jobCounts: {},
                    inbox: [],
                    inboxCount: 0,
                    inboxFailureCount: 0,
                    inboxRetryCounts: { images: 0, videos: 0 },
                } as never;
            case "/dramas/p1/episodes/ep2":
                return detail as never;
            case "/dramas/p1/cast":
                return { cast: [] } as never;
            case "/dramas/p1/jobs":
                return { jobs: [] } as never;
            case "/dramas/models":
                return { options: { text: [], image: [], video: [] } } as never;
            default:
                throw new Error(`Unexpected request: ${path}`);
        }
    });
    const post = spyOn(http, "post").mockImplementation(async () => detail as never);
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <MemoryRouter initialEntries={["/projects/p1/e/ep2"]}>
                            <Routes>
                                <Route path="/projects/:projectId/e/:episodeId" element={<DramaStudioPage />} />
                            </Routes>
                        </MemoryRouter>
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        ),
    );
    const deadline = Date.now() + 3_000;
    while (!host.textContent?.includes("本集重写稿已就绪") && Date.now() < deadline) await settle();
    expect(host.textContent).toContain("本集重写稿已就绪");
    const actions = host.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="制作操作"] button');
    expect(actions.length).toBeGreaterThan(0);
    for (const action of actions) expect(action.textContent?.replace(/\s/g, "")).toMatch(/\p{Script=Han}{2}/u);
    expect(host.querySelector('button[aria-label="制作设置"]')?.textContent?.trim()).toContain("设置");
    expect(post).not.toHaveBeenCalled();
    await act(async () => button("确认本集新稿").click());
    await settle();
    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith("/dramas/p1/episodes/ep2/approve");
});

test("顶栏已知渠道图标直接显示，缺少本地映射的逻辑模型按需读取目录", async () => {
    const { StudioModelMenu } = await import("../../src/pages/projects/studio/studio-model-menu");
    const summary = await getDrama("p1");
    const previousConfig = useConfigStore.getState().config;
    const channel = createModelChannel({
        id: defaultModel.channelId,
        name: "制作渠道",
        scope: "system",
        models: [defaultModel.modelKey],
        modelCosts: [{ model: defaultModel.modelKey, displayName: defaultModel.label, capability: "text", icon: "Gemini", unitPriceMicrocredits: 0 }],
    });
    useConfigStore.setState({ config: normalizeConfigSnapshot({ config: { ...defaultConfig, channels: [channel] } }).config });
    const show = async (text: DramaSettings["models"]["text"]) => {
        const settings = { ...summary.production.settings, models: { ...summary.production.settings.models, text } };
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <StudioModelMenu projectId="p1" summary={{ ...summary, production: { ...summary.production, settings } }} onChanged={mock(() => {})} />
                </QueryClientProvider>,
            ),
        );
        await settle();
    };
    try {
        await show(defaultModel);
        expect(host.querySelector(`button[aria-label="制作模型：${defaultModel.label}"]`)?.getAttribute("aria-expanded")).toBe("false");
        expect(http.get).not.toHaveBeenCalledWith("/dramas/models");
        await show({ logicalModelId: "director-text", label: "导演专用文字模型" });
        expect(host.querySelector('button[aria-label="制作模型：导演专用文字模型"]')?.getAttribute("aria-expanded")).toBe("false");
        expect(http.get).toHaveBeenCalledWith("/dramas/models");
    } finally {
        await act(async () => useConfigStore.setState({ config: previousConfig }));
    }
});

test("顶栏恢复角色图默认模型时保留其他设置，并阻止旧草稿覆盖新版", async () => {
    const { StudioModelMenu } = await import("../../src/pages/projects/studio/studio-model-menu");
    useUserStore.setState({ user: { id: "member", username: "member", displayName: "成员", role: "user", status: "active" }, hydrated: true });
    const summary = await getDrama("p1");
    const image = { logicalModelId: "image-base", label: "默认图片模型" };
    const characterImage = { logicalModelId: "image-character", label: "角色参考模型" };
    const video = { logicalModelId: "video-base", label: "当前视频模型" };
    const models = { ...summary.production.settings.models, image, characterImage, video };
    const settings: DramaSettings = {
        ...summary.production.settings,
        models,
        aspectRatio: "9:16",
        concurrency: 12,
        assets: { mode: "custom", characterPrompt: "人物", scenePrompt: "场景", characterRatio: "16:9" },
    };
    const initial = { ...summary, production: { ...summary.production, revision: 14, settings } };
    const updated = { ...initial, production: { ...initial.production, revision: 15, settings: { ...settings, concurrency: 2 } } };
    const changed = mock(() => {});
    const renderMenu = async (value: DramaSummary) => {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <ConfigProvider theme={{ token: { motion: false } }}>
                        <App>
                            <StudioModelMenu projectId="p1" summary={value} onChanged={changed} />
                        </App>
                    </ConfigProvider>
                </QueryClientProvider>,
            ),
        );
    };
    client.setQueryData(["drama-models"], { defaults: models, options: { text: [{ choice: defaultModel }], image: [image, characterImage].map((choice) => ({ choice })), video: [{ choice: video, tailFrameChain: true }] } });
    const editCharacter = async () => {
        await act(async () => host.querySelector<HTMLButtonElement>(`button[aria-label="制作模型：${defaultModel.label}"]`)!.click());
        await settle();
        await act(async () => document.querySelector<HTMLButtonElement>('button[aria-label="角色图片模型跟随默认"]')!.click());
    };
    await renderMenu(initial);
    await editCharacter();
    await renderMenu(updated);
    await act(async () => button("保存").click());
    expect(patch).not.toHaveBeenCalled();
    await act(async () => button("取消").click());
    await settle();

    patch.mockImplementationOnce(async (_path, body) => ({ ...updated, production: { ...updated.production, revision: 16, settings: (body as { settings: DramaSettings }).settings } }) as never);
    await editCharacter();
    await act(async () => button("保存").click());
    await settle();
    expect(patch).toHaveBeenCalledTimes(1);
    const [path, payload] = patch.mock.calls[0] as [string, { settings: DramaSettings; expectedRevision: number }];
    expect(path).toBe("/dramas/p1/settings");
    expect(payload.expectedRevision).toBe(15);
    const { characterImage: cleared, ...remainingModels } = payload.settings.models;
    expect(cleared || {}).toEqual({});
    expect({ ...remainingModels, characterImage }).toEqual(models);
    expect({ ...payload.settings, models }).toEqual(updated.production.settings);
    expect(client.getQueryData<DramaSummary>(dramaKeys.summary("p1"))?.production.revision).toBe(16);
    expect(changed).toHaveBeenCalledTimes(1);
});

test("卡片铅笔保存失败保留输入和原名称，原位重试成功", async () => {
    await mount();
    const pencil = document.querySelector<HTMLButtonElement>('button[aria-label="修改第 1 集名称"]');
    expect(pencil).not.toBeNull();
    await act(async () => pencil!.click());
    expect(selected).toEqual([]);
    await enterTitle("第一章 新悟性");
    failure = new Error("名称保存暂时失败");
    await act(async () => button("保存名称").click());
    await settle();
    expect(titleInput().value).toBe("第一章 新悟性");
    expect(button("保存名称").disabled).toBe(false);
    expect(document.body.textContent).toContain("名称保存暂时失败");
    expect(episodes[0].title).toBe("第一章 零悟性");
    failure = undefined;
    await act(async () => button("保存名称").click());
    await settle();
    expect(patch).toHaveBeenCalledTimes(2);
    expect(titleInput()).toBeNull();
    expect(document.querySelector('.drama-ep-title[title="第一章 新悟性"]')).not.toBeNull();
});

test("空白、未修改与取消不写入，插入和删除菜单保持原目标", async () => {
    await mount();
    await openMenu(1);
    await chooseMenu("修改名称");
    expect(button("保存名称").disabled).toBe(true);
    await enterTitle("  ");
    expect(button("保存名称").disabled).toBe(true);
    await enterTitle("尚未保存的标题");
    await act(async () => button("取消").click());
    expect(titleInput()).toBeNull();
    expect(patch).not.toHaveBeenCalled();
    await openMenu(2);
    await chooseMenu("在前面插入一集");
    await openMenu(2);
    await chooseMenu("在后面插入一集");
    await openMenu(2);
    await chooseMenu("删除本集");
    expect(inserted).toEqual(["ep2:before", "ep2:after"]);
    expect(deleted).toEqual(["ep2"]);
    expect(selected).toEqual([]);
});
