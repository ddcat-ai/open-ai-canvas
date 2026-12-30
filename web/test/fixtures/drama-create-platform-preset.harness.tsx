import { afterAll, afterEach, beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CreateDramaInput, DramaDraft, DramaModels } from "@/services/api/drama";
import type { DramaRecommendedSettingsPreset } from "@/services/api/drama-settings-presets";

const dom = new Window({ url: "http://localhost/projects/new" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
    HTMLInputElement: dom.HTMLInputElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { MemoryRouter, Route, Routes } = await import("react-router");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const { default: DramaCreatePage } = await import("@/pages/projects/create");
const { DEFAULT_STORYBOARD } = await import("@/lib/drama/storyboard");
const { apiClient } = await import("@/services/api/request");
const { useUserStore } = await import("@/stores/use-user-store");

const sourceText = "第一章 归家\n灯还亮着。小周问，你还在等我？店主说，坐。";
const recommended: DramaRecommendedSettingsPreset = {
    id: "dialogue",
    name: "对白驱动",
    description: "按现场对白和动作定节奏。",
    settings: {
        episodeSeconds: 80,
        novelDialogueMode: "adapted",
        episodeMode: "chapter",
        chaptersPerEpisode: 1,
        reviewMode: "every",
        mediaMode: "manual",
        videoContinuity: "scene_tail",
        soundMode: "on_set",
        storyboard: { ...DEFAULT_STORYBOARD, cameraMotion: 3 },
        bibleSkill: { skillId: "zen-drama-assets", skillName: "Zen 资产", path: "SKILL.md" },
        scriptSkill: { skillId: "zen-drama-storyboard", skillName: "Zen 调度", path: "SKILL.md" },
    },
};
const models: DramaModels = { text: { logicalModelId: "account-text" }, image: { logicalModelId: "account-image" }, video: { logicalModelId: "account-video" } };
const draft: DramaDraft = {
    projectId: "draft-one",
    name: "旧项目",
    sourceFormat: "novel",
    selectedChapters: [0],
    chapterCount: 1,
    form: { sourceText },
    budgetMicrocredits: 32_000_000,
    settings: {
        ...recommended.settings,
        aspectRatio: "16:9",
        language: "粤语",
        styleName: "",
        stylePrompt: "",
        assets: { mode: "custom", characterPrompt: "按时代服饰", scenePrompt: "场景参考", characterRatio: "4:3" },
        episodeSeconds: 56,
        novelDialogueMode: "verbatim",
        episodeMode: "auto",
        scriptSkill: undefined,
        worldNotes: "只使用自然光",
        storyboard: { ...DEFAULT_STORYBOARD, cameraMotion: 8 },
        models: { ...models, text: { logicalModelId: "saved-text" } },
        concurrency: 2,
        referenceLimit: 4,
    },
};
const recommendedPath = "/dramas/settings-presets/recommended";
const fetched: string[] = [];
const submitted: CreateDramaInput[] = [];
let failReading: boolean;
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let client: InstanceType<typeof QueryClient>;

beforeEach(() => {
    failReading = false;
    fetched.length = submitted.length = 0;
    host = document.createElement("div");
    document.body.appendChild(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    useUserStore.setState({ user: { id: "member", username: "member", displayName: "成员", role: "user", status: "active" }, hydrated: true });
    apiClient.defaults.adapter = async (request) => {
        const respond = (data: unknown) => ({ status: 200, statusText: "OK", headers: {}, config: request, data: { code: 0, data, msg: "" } });
        const path = request.url ?? "";
        fetched.push(path);
        if (path === recommendedPath) {
            if (failReading) throw new Error("推荐读取失败");
            return respond(recommended);
        }
        if (path === "/dramas/models") return respond({ defaults: models, options: { text: [], image: [], video: [{ choice: models.video, label: "账号视频", tailFrameChain: true, videoRatios: ["9:16", "16:9"] }] } });
        if (path === "/dramas/asset-schemes") return respond({ schemes: [{ mode: "fourview", name: "四视图", ratio: "4:3", characterPrompt: "人物设定" }], scenePrompt: "场景参考", propPrompt: "道具参考" });
        if (path === "/skills/recommendations") return respond({ industries: [] });
        if (path === "/dramas/estimate") return respond({ episodes: 1, shots: 12, maxMicrocredits: 10_000_000 });
        if (path === "/dramas/draft-one/draft" && request.method === "get") return respond(draft);
        if (path === "/dramas" || path === "/dramas/draft-one/draft") {
            submitted.push(JSON.parse(request.data));
            return respond({ project: { id: "draft-one" }, production: {}, episodes: [] });
        }
        throw new Error(`Unexpected request ${request.method} ${path}`);
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
});
afterAll(() => dom.happyDOM.abort());

async function settle() {
    await act(async () => void (await Bun.sleep(20)));
}

async function openPage(editDraft = false, withSource = true) {
    const entry = editDraft ? "/projects/new?draft=draft-one" : { pathname: "/projects/new", state: withSource ? { prefill: { sourceFormat: "novel", text: sourceText, name: "新短剧" } } : null };
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <MemoryRouter initialEntries={[entry]}>
                            <Routes>
                                <Route path="/projects/new" element={<DramaCreatePage />} />
                                <Route path="/projects/:id" element={<div>制作台</div>} />
                            </Routes>
                        </MemoryRouter>
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        ),
    );
    await settle();
    await settle();
}

async function click(label: string) {
    const button = Array.from(host.querySelectorAll("button")).find((item) => item.textContent?.trim().startsWith(label));
    expect(button).toBeDefined();
    expect(button!.disabled).toBe(false);
    await act(async () => button!.click());
    await settle();
}

test("新建显示推荐来源，报价后允许改审阅方式，后台重新读取推荐保留编辑", async () => {
    await openPage();
    expect(host.textContent).toContain(recommended.name);
    expect(host.querySelector('input[aria-label="预算上限"]')?.getAttribute("value")).toBe("10");
    await click("先看样片");
    const script = Array.from(host.querySelectorAll(".drama-pskill-current")).find((field) => field.textContent?.includes("Zen 调度"));
    const clear = script?.querySelector<HTMLButtonElement>('button[aria-label="不使用技能"]');
    expect(clear).toBeDefined();
    await act(async () => clear!.click());
    await act(async () => {
        await client.invalidateQueries({ queryKey: ["drama-recommended-settings-preset"] });
    });
    await click("开始制作第 1 集样片");
    expect(submitted).toHaveLength(1);
    expect(submitted[0]).toMatchObject({ settings: { ...recommended.settings, scriptSkill: null, mediaMode: "auto", reviewMode: "sample", models }, budgetMicrocredits: 10_000_000 });
});

test("旧草稿的分镜、预算、单独模型和显式留空技能随提交保留", async () => {
    failReading = true;
    await openPage(true);
    expect(host.textContent).toContain("编辑草稿");
    expect(fetched).not.toContain(recommendedPath);
    await click("保存为草稿");
    expect(submitted[0]).toMatchObject({
        settings: { episodeSeconds: 56, novelDialogueMode: "verbatim", episodeMode: "auto", storyboard: draft.settings.storyboard, models: draft.settings.models, worldNotes: draft.settings.worldNotes, referenceLimit: 4, concurrency: 2 },
        budgetMicrocredits: draft.budgetMicrocredits,
    });
    expect(submitted[0].settings?.scriptSkill).toBeUndefined();
});

test("首次读取推荐失败可以重试，空白入口也显示推荐名称", async () => {
    failReading = true;
    await openPage(false, false);
    expect(host.textContent).toContain("平台推荐方案暂时不可用");
    failReading = false;
    await click("重新读取");
    expect(host.textContent).toContain(`平台推荐 · ${recommended.name}`);
    expect(fetched.filter((path) => path === recommendedPath)).toHaveLength(2);
});

test("导入页可用键盘切换素材类型，焦点与分镜导入选项同步且不提交", async () => {
    await openPage(false, false);
    const formats = dom.document.querySelector('[role="radiogroup"][aria-label="素材类型"]');
    const selected = () => formats?.querySelector('[role="radio"][aria-checked="true"]');
    expect(selected()?.textContent).toBe("小说原文");
    await act(async () => {
        selected()!.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "End", bubbles: true, cancelable: true }));
    });
    expect(selected()?.textContent).toBe("分镜");
    expect(dom.document.activeElement).toBe(selected());
    expect(host.textContent).toContain("直通保真导入");
    expect(submitted).toHaveLength(0);
});
