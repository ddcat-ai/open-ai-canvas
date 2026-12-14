import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { EcommerceVideoState } from "../../src/pages/ecommerce/video/use-ecommerce-video";
import type { ViralPlan } from "../../src/pages/ecommerce/video/use-viral-plan";
import type { MaterialSlot } from "../../src/pages/ecommerce/video/video-kinds";
import type { ScriptFormat } from "../../src/pages/shop/script-formats";

const dom = new Window({ url: "https://shop.example.test/shop/script" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const { act, createElement, forwardRef } = await import("react");
mock.module("../../src/pages/shop/script/library/studio-covers", () => ({ studioCover: () => "" }));
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const message = { error: mock(() => {}), warning: mock(() => {}), success: mock(() => {}) };
mock.module("antd", () => ({ App: { useApp: () => ({ message }) }, Input: (props: any) => createElement("input", props), Modal: () => null, Popover: ({ children }: any) => children, Switch: () => null, Tooltip: ({ children }: any) => children }));
const animated = new Map<string, unknown>();
mock.module("motion/react", () => ({
    AnimatePresence: ({ children }: any) => children,
    LayoutGroup: ({ children }: any) => children,
    useReducedMotion: () => true,
    motion: new Proxy(
        {},
        {
            get: (_, tag: string) => {
                if (!animated.has(tag))
                    animated.set(
                        tag,
                        forwardRef(({ layout, layoutId, initial, animate, exit, transition, whileTap, whileHover, children, ...props }: any, ref) => createElement(tag, { ...props, ref }, children)),
                    );
                return animated.get(tag);
            },
        },
    ),
}));
mock.module("../../src/components/ui/credit-star", () => ({ CreditStar: () => null }));
mock.module("../../src/pages/ecommerce/video/video-results", () => ({ EcommerceVideoResults: () => null }));
mock.module("../../src/pages/ecommerce/video/video-editors", () => ({ TrimVideoModal: () => null }));
mock.module("../../src/pages/ecommerce/video/reference-link-dialog", () => ({ referencePick: mock() }));
mock.module("../../src/pages/ecommerce/video/viral-reference-images", () => ({ viralReferenceItems: () => [] }));
mock.module("../../src/pages/ecommerce/video/viral-script-panel", () => ({
    creditsLabel: String,
    useCreditsQuote: () => ({ enabled: false }),
    useScriptCreditsQuote: () => ({ enabled: false }),
    useViralMedia: () => ({ images: [], voices: [] }),
    ViralPreviewModal: () => null,
}));
mock.module("../../src/pages/shop/script/script-brain", () => ({ BrainButtonLabel: () => "灵犀中枢", ScriptBrainModal: () => null }));
mock.module("../../src/pages/shop/script/script-spec", () => ({ ScriptPop: () => null, ScriptSpecButton: () => null, ScriptModelButton: () => null }));
mock.module("../../src/pages/shop/script/script-model-library", () => ({ ScriptModelLibrary: () => null }));
mock.module("../../src/pages/shop/shop-context", () => ({ useShopScope: () => "测试账号" }));
mock.module("../../src/pages/shop/shop-edits", () => ({ useShopFavorites: () => new Set(), favoriteWithNotice: async () => {} }));
const loadAssets = mock(async ({ kind }: { kind: string }) => ({
    assets: [1, 2].map((index) => ({ id: `${kind}-${index}`, kind, title: `${kind === "video" ? "视频" : "音频"}${index}`, data: { storageKey: `resource:${kind}-${index}`, durationMs: 4000 } })),
}));
mock.module("../../src/services/user-data-sync", () => ({ loadAssetLibraryPage: loadAssets }));
const presetFile = new File(["音频"], "预设音色.wav", { type: "audio/wav" });
mock.module("../../src/pages/ecommerce/video/voice-presets", () => ({
    VOICE_PRESETS: [{ id: "preset", name: "预设音色", description: "测试声音", durationMs: 4000 }],
    voicePresetUrl: () => "/test-voice.wav",
    voicePresetFile: async () => presetFile,
}));
const audioPlay = mock(async () => {});
const audioPause = mock(() => {});
Object.defineProperty(globalThis, "Audio", {
    configurable: true,
    value: class {
        play = audioPlay;
        pause = audioPause;
        onended = null;
        constructor(public src: string) {}
    },
});

const { ScriptComposer } = await import("../../src/pages/shop/script/script-composer");
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let client: InstanceType<typeof QueryClient>;
let state: EcommerceVideoState;
let plan: ViralPlan;
const addImageFiles = mock(async (_slot: MaterialSlot, files: File[]) => files.length);
const addPickedImages = mock((_slot: MaterialSlot, _items: Array<{ resourceId: string; name: string }>) => {});
const addVideoFile = mock(async (_file: File) => {});
const pickVideo = mock((_item: { resourceId: string; name: string }) => {});
const parseLink = mock(async () => {});
const pasteLink = mock(async () => {});

beforeEach(() => {
    for (const fn of [addImageFiles, addPickedImages, addVideoFile, pickVideo, parseLink, pasteLink, loadAssets, audioPlay, audioPause]) fn.mockClear();
    state = {
        selectedModel: "test-model",
        config: { channels: [{ id: "test", models: ["test-model"], modelCosts: [] }] },
        video: null,
        images: [],
        projects: [
            {
                title: "已完成作品",
                outputs: [
                    { resourceId: "work-ready", status: "succeeded" },
                    { resourceId: "work-failed", status: "failed" },
                ],
            },
        ],
        publicConfig: null,
        maxVoiceSeconds: 9,
        addImageFiles,
        addPickedImages,
        addVideoFile,
        pickVideo,
        removeImage: mock(() => {}),
        removeVideo: mock(() => {}),
        linkText: "测试分享链接",
        setLinkText: mock(() => {}),
        linkBusy: false,
        linkError: null,
        linkProgress: null,
        parseLink,
        pasteLink,
    } as unknown as EcommerceVideoState;
    plan = {
        running: false,
        error: "",
        analysis: null,
        fresh: false,
        selected: null,
        batches: [],
        scripts: [],
        exactSegments: [],
        images: [],
        productImages: [],
        planningReferences: [],
        voices: [],
        limit: 3,
        maxAudios: 2,
        options: { supplement: "" },
        patch: mock(() => {}),
        missing: "",
    } as unknown as ViralPlan;
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
});
afterAll(() => dom.happyDOM.abort());

async function render(formatId = "free") {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ScriptComposer state={state} p={plan} format={{ id: formatId, placeholder: "描述创作想法" } as ScriptFormat} />
            </QueryClientProvider>,
        ),
    );
}
function button(text: string, within: ParentNode = document) {
    const target = Array.from(within.querySelectorAll<HTMLButtonElement>("button")).find((node) => node.textContent?.trim() === text);
    expect(target, `找不到按钮：${text}`).toBeDefined();
    return target!;
}
async function click(text: string, within: ParentNode = document) {
    await act(async () => button(text, within).click());
}
function dialog(kind: "video" | "audio") {
    return document.querySelector<HTMLElement>(`[role="dialog"][aria-label="素材库 · 参考${kind === "video" ? "视频" : "音频"}"]`);
}
async function open(kind: "video" | "audio") {
    await click(kind === "video" ? "参考视频" : "参考音频", host);
    for (let attempt = 0; attempt < 20 && !dialog(kind)?.querySelector(kind === "video" ? ".sml-video" : ".sml-list .sml-audio"); attempt++)
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 10));
        });
    expect(dialog(kind)).not.toBeNull();
    return dialog(kind)!;
}
async function upload(kind: "video" | "audio", files: File[]) {
    const input = dialog(kind)!.querySelector<HTMLInputElement>('input[type="file"]')!;
    Object.defineProperty(input, "files", { value: files, configurable: true });
    await act(async () => input.dispatchEvent(new Event("change", { bubbles: true })));
}

test("两个入口先打开真实素材库，取消和关闭不改素材", async () => {
    await render();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(host.querySelectorAll('input[type="file"]')).toHaveLength(1);
    const video = await open("video");
    expect(video.textContent).toContain("我的作品");
    expect(video.textContent).toContain("只看收藏");
    expect(video.textContent).toContain("本地上传");
    expect(video.textContent).toContain("短视频解析");
    await click("取消", video);
    expect(dialog("video")).toBeNull();
    const audio = await open("audio");
    expect(audio.textContent).toContain("音频素材");
    expect(audio.textContent).toContain("录音");
    await act(async () => audio.querySelector<HTMLButtonElement>('[aria-label="关闭"]')!.click());
    expect(dialog("audio")).toBeNull();
    expect(addVideoFile).not.toHaveBeenCalled();
    expect(addImageFiles).not.toHaveBeenCalled();
    expect(pickVideo).not.toHaveBeenCalled();
    expect(addPickedImages).not.toHaveBeenCalled();
});

test("视频单选后确认填入，作品列表只包含已完成视频", async () => {
    await render();
    const video = await open("video");
    await click("我的作品", video);
    expect(video.querySelectorAll(".sml-video")).toHaveLength(1);
    await act(async () => video.querySelector<HTMLButtonElement>(".sml-video")!.click());
    await click("填入参考视频", video);
    expect(pickVideo).toHaveBeenCalledWith({ resourceId: "work-ready", name: "已完成作品" });
    expect(dialog("video")).toBeNull();
});

test("双击视频素材直接填入", async () => {
    await render();
    const video = await open("video");
    await act(async () => video.querySelector(".sml-video")!.dispatchEvent(new MouseEvent("dblclick", { bubbles: true })));
    expect(pickVideo).toHaveBeenCalledWith({ resourceId: "video-1", name: "视频1" });
    expect(dialog("video")).toBeNull();
});

test("视频本地上传复用原上传入口，每次最多一段", async () => {
    await render();
    await open("video");
    const first = new File(["视频"], "参考.mp4", { type: "video/mp4" });
    await upload("video", [first, new File(["视频"], "多余.mp4", { type: "video/mp4" })]);
    expect(addVideoFile).toHaveBeenCalledTimes(1);
    expect(addVideoFile).toHaveBeenCalledWith(first);
    expect(dialog("video")).toBeNull();
});

test("链接解析和粘贴沿用原回调，解析成功后收起素材库", async () => {
    await render();
    const video = await open("video");
    await click("短视频解析", video);
    await click("解析", video);
    await click("粘贴", video);
    expect(parseLink).toHaveBeenCalledTimes(1);
    expect(pasteLink).toHaveBeenCalledTimes(1);
    state = { ...state, video: { resourceId: "parsed-video", name: "解析视频", previewUrl: "/parsed.mp4", durationMs: 4000, width: 720, height: 1280 } };
    await render();
    expect(dialog("video")).toBeNull();
});

test("音频选择遵守剩余名额，并保留已有音频", async () => {
    plan = { ...plan, voices: [{ id: "existing", slot: "voice", category: "voice_audio", resourceId: "existing", name: "已有声音", previewUrl: "" }] };
    await render();
    const audio = await open("audio");
    expect(audio.textContent).toContain("已有声音");
    expect(audio.textContent).toContain("最多 1 段");
    const rows = audio.querySelectorAll<HTMLElement>(".sml-list .sml-audio");
    await act(async () => rows[0].click());
    await act(async () => rows[1].click());
    await click("填入参考音频", audio);
    expect(addPickedImages).toHaveBeenCalledWith(expect.objectContaining({ key: "voice", category: "voice_audio", media: "audio", max: 2 }), [{ resourceId: "audio-2", name: "音频2" }]);
    expect(state.removeImage).not.toHaveBeenCalled();
    expect(dialog("audio")).toBeNull();
});

test("音频本地上传沿用剧本音频槽，图片仍直接本地上传", async () => {
    await render();
    await open("audio");
    const file = new File(["音频"], "声音.wav", { type: "audio/wav" });
    await upload("audio", [file]);
    expect(addImageFiles).toHaveBeenCalledWith(expect.objectContaining({ key: "voice", max: 2, media: "audio" }), [file]);
    expect(dialog("audio")).toBeNull();
    const imageInput = host.querySelector<HTMLInputElement>('input[type="file"]')!;
    const imageClick = mock(() => {});
    imageInput.click = imageClick;
    await click("图片", host);
    expect(imageClick).toHaveBeenCalledTimes(1);
});

test("音频素材可以试听及填入预设，录音使用模型时长上限", async () => {
    await render();
    const audio = await open("audio");
    await click("录音", audio);
    expect(audio.textContent).toContain("最长 9 秒");
    await click("音频素材", audio);
    await act(async () => audio.querySelector<HTMLButtonElement>('[aria-label="试听"]')!.click());
    expect(audioPlay).toHaveBeenCalledTimes(1);
    await act(async () => audio.querySelector<HTMLElement>(".sml-list .sml-audio")!.click());
    await click("填入参考音频", audio);
    expect(addImageFiles).toHaveBeenCalledWith(expect.objectContaining({ media: "audio" }), [presetFile]);
    expect(audioPause).toHaveBeenCalled();
    expect(dialog("audio")).toBeNull();
});

test("运行中禁止打开素材库，不支持音频时不显示音频入口", async () => {
    plan = { ...plan, running: true };
    await render();
    expect(button("参考视频", host).disabled).toBe(true);
    expect(button("参考音频", host).disabled).toBe(true);
    await click("参考视频", host);
    expect(dialog("video")).toBeNull();
    plan = { ...plan, running: false, maxAudios: 0 };
    await render();
    expect(Array.from(host.querySelectorAll("button")).some((node) => node.textContent === "参考音频")).toBe(false);
});

test("场景创作保留商品图和模特图，音频参考打开同款弹窗", async () => {
    await render("talking-sell");
    expect(button("商品图", host)).toBeDefined();
    expect(button("模特图", host)).toBeDefined();
    expect(Array.from(host.querySelectorAll("button")).some((node) => node.textContent === "参考视频")).toBe(true);
    await click("音频参考", host);
    const audio = document.querySelector<HTMLElement>('[role="dialog"][aria-label="素材库 · 音频参考"]');
    expect(audio).not.toBeNull();
    expect(audio!.classList.contains("sml")).toBe(true);
    expect(audio!.textContent).toContain("填入音频参考");
    expect(audio!.textContent).toContain("音频素材");
    await click("取消", audio!);
    expect(document.querySelector('[role="dialog"]')).toBeNull();
});

test("从自由创作切到场景创作时保留视频素材库与已有素材", async () => {
    await render();
    await open("video");
    await render("talking-sell");
    expect(dialog("video")).not.toBeNull();
    await render();
    expect(dialog("video")).not.toBeNull();
    expect(state.removeVideo).not.toHaveBeenCalled();
    expect(pickVideo).not.toHaveBeenCalled();
});
