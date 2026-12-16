import { afterAll, afterEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { ComponentProps } from "react";

const dom = new Window({ url: "https://shop.example.test/shop/script" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true }))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const { act, createElement } = await import("react");
const { createRoot } = await import("react-dom/client");
const confirm = mock();
mock.module("antd", () => ({ App: { useApp: () => ({ modal: { confirm } }) } }));
const motionElement =
    (tag: string) =>
    ({ initial, animate, exit, transition, ...props }: any) =>
        createElement(tag, props);
mock.module("motion/react", () => ({ AnimatePresence: ({ children }: any) => children, useReducedMotion: () => true, motion: { div: motionElement("div"), section: motionElement("section") } }));
mock.module("../../src/components/ui/base/select", () => ({ Select: () => null }));
mock.module("../../src/components/ui/reference-prompt-textarea", () => ({
    ReferencePromptTextarea: ({ materials, containerClassName, highlightLabels, onChange, ...props }: any) => <textarea {...props} onChange={(event) => onChange(event.target.value)} />,
}));
mock.module("../../src/pages/ecommerce/video/video-editors", () => ({ formatClock: (ms: number) => String(ms) }));
mock.module("../../src/pages/ecommerce/video/viral-script-panel", () => ({
    creditsLabel: String,
    ScriptBody: ({ script }: any) => <p>{script.title}</p>,
    useViralMedia: () => ({ images: [], voices: [] }),
    useScriptCreditsQuote: () => ({ credits: 20 }),
}));
mock.module("../../src/pages/shop/script/script-spec", () => ({ DurationTrack: () => null, ScriptModelButton: () => null, ScriptSpecButton: () => null }));
mock.module("../../src/pages/shop/script/script-progress", () => ({ ScriptProgress: () => <p>正在分析素材</p> }));
mock.module("../../src/pages/shop/script/script-creative-direction", () => ({ ScriptCreativeDirection: () => null }));
const { ScriptBrainModal } = await import("../../src/pages/shop/script/script-brain");
const { SCRIPT_FORMATS } = await import("../../src/pages/shop/script-formats");
const { DEFAULT_VIRAL_OPTIONS } = await import("../../src/pages/ecommerce/video/viral-plan-model");
type Props = ComponentProps<typeof ScriptBrainModal>;
let root: ReturnType<typeof createRoot> | undefined;
let host: HTMLDivElement;
let props: Props;

afterEach(async () => {
    if (root) await act(async () => root!.unmount());
    root = undefined;
    host?.remove();
    confirm.mockClear();
});
afterAll(() => dom.happyDOM.abort());

async function render(overrides: Partial<Props> = {}) {
    props = { ...props, ...overrides };
    if (!root) {
        host = document.createElement("div");
        document.body.append(host);
        root = createRoot(host);
    }
    await act(async () => root!.render(<ScriptBrainModal {...props} />));
}
function plan(overrides: Record<string, unknown> = {}): Props["p"] {
    return {
        options: DEFAULT_VIRAL_OPTIONS,
        analysis: null,
        selected: null,
        batches: [],
        scripts: [],
        images: [],
        voices: [],
        missing: "",
        fresh: false,
        running: false,
        recognizing: false,
        scriptRunning: false,
        error: "识别服务暂时不可用",
        project: null,
        run: mock(async () => true),
        setSelectedId: mock(),
        saveScript: mock(async () => true),
        ...overrides,
    } as unknown as Props["p"];
}
function base(p = plan()): Props {
    return { open: true, onClose: mock(), state: { publicConfig: { viralRecognizeCredits: 2, viralScriptCredits: 3 } } as Props["state"], p, format: SCRIPT_FORMATS[0], view: 1, setView: mock(), onGenerate: mock() };
}
function button(label: string) {
    const element = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.trim().includes(label));
    expect(element, `button ${label}`).toBeDefined();
    return element!;
}
async function click(label: string) {
    await act(async () => button(label).click());
}
function scripts() {
    const make = (id: string) => ({ id, title: id, hook: "商品展示", seconds: 15, overview: [], sceneLighting: [], alignment: [], forbidden: [], shots: [{ start: 0, end: 15, visual: "展示商品", camera: "固定", voiceover: "", sound: "环境声" }] });
    const first = make("第一批脚本一");
    const second = make("第一批脚本二");
    const latest = make("第二批脚本");
    return plan({
        error: "",
        fresh: true,
        selected: first,
        scripts: [first, second, latest],
        batches: [
            { id: "first", scripts: [first, second] },
            { id: "latest", scripts: [latest] },
        ],
    });
}

for (const format of SCRIPT_FORMATS) {
    test(`${format.label}识别失败后可以原地重试并保留创作类型`, async () => {
        props = { ...base(), format };
        await render();
        expect(document.body.textContent).not.toContain("等待识别");
        expect(button("重新识别").disabled).toBe(false);
        await click("重新识别");
        expect(props.p.run).toHaveBeenCalledWith("recognize", { mode: "studio", format: format.id === "free" ? "" : format.id, scene: format.scene });
    });
}

test("缺少素材时保留错误并阻止重试，运行时不出现重试入口", async () => {
    props = base(plan({ missing: "请上传商品素材" }));
    await render();
    expect(button("重新识别").disabled).toBe(true);
    expect(document.body.textContent).toContain("识别服务暂时不可用");
    await render({ p: plan({ running: true, recognizing: true }) });
    expect(document.body.textContent).toContain("正在分析素材");
    expect(document.body.textContent).not.toContain("重新识别");
});

test("历史脚本的页签使用所在批次并保持选中项", async () => {
    props = { ...base(scripts()), view: 2 };
    await render();
    const tabs = document.querySelectorAll<HTMLButtonElement>(".ss-script-tabs button");
    expect(tabs).toHaveLength(2);
    expect(tabs[0].dataset.active).toBe("true");
    await act(async () => tabs[1].click());
    expect(props.p.setSelectedId).toHaveBeenCalledWith("第一批脚本二");
});

test("写脚本期间可查看识别结果但不能改变正在使用的设定", async () => {
    const p = plan({ error: "", analysis: { materials: [] }, running: true, scriptRunning: true, patch: mock(), seconds: 15, max: 60 });
    props = base(p);
    await render();
    expect(document.querySelector<HTMLFieldSetElement>("fieldset.ss-result")!.disabled).toBe(true);
    expect(document.querySelector("fieldset.ss-result .ss-product-card h4")?.textContent).toBe("AI 看懂的商品");
    await render({ p: { ...p, running: false, scriptRunning: false } });
    expect(document.querySelector<HTMLFieldSetElement>("fieldset.ss-result")!.disabled).toBe(false);
});

test("联网开关默认关闭，可开启，未配置时显示原因", async () => {
    const patch = mock();
    const p = plan({ error: "", analysis: { materials: [] }, fresh: true, patch, seconds: 15, max: 60 });
    props = base(p);
    await render();
    const toggle = () => document.querySelector<HTMLButtonElement>('button[aria-label="联网搜索"]')!;
    expect(toggle().disabled).toBe(true);
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    await render({ state: { ...props.state, publicConfig: { ...props.state.publicConfig, viralWebSearchReady: true } } as Props["state"] });
    expect(toggle().disabled).toBe(false);
    await act(async () => toggle().click());
    expect(patch).toHaveBeenCalledWith({ webSearch: true });
    await render({ p: { ...p, options: { ...p.options, webSearch: true } } });
    expect(toggle().getAttribute("aria-checked")).toBe("true");
    await act(async () => toggle().click());
    expect(patch).toHaveBeenCalledWith({ webSearch: false });
});

async function changeNote(from: string, to: string) {
    const input = document.querySelector<HTMLTextAreaElement>(".ss-note textarea")!;
    expect(input.value).toContain(from);
    const set = Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!;
    await act(async () => {
        set.call(input, input.value.replace(from, to));
        input.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    return input;
}

test("编辑整篇脚本时不显示切换、重写和生成，切步骤或关闭前保护未保存文案", async () => {
    props = { ...base(scripts()), view: 2 };
    await render();
    await click("编辑");
    const editor = await changeNote("展示商品", "打开礼盒");
    expect(document.querySelectorAll("textarea")).toHaveLength(1);
    expect(document.querySelector(".ss-script-tabs")).toBeNull();
    expect(document.querySelector(".ss-brain-foot")!.textContent).not.toMatch(/重新写|生成/);
    await click("看懂商品");
    expect(props.setView).not.toHaveBeenCalled();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(document.querySelector("textarea")).toBe(editor);
    await act(async () => document.querySelector<HTMLButtonElement>('[aria-label="关闭"]')!.click());
    expect(props.onClose).not.toHaveBeenCalled();
    expect(confirm).toHaveBeenCalledTimes(2);
    await act(async () => confirm.mock.calls[1][0].onOk());
    expect(props.onClose).toHaveBeenCalledTimes(1);
    expect(props.p.run).not.toHaveBeenCalled();
    expect(props.p.saveScript).not.toHaveBeenCalled();
});

test("保存未完成时禁止切换、关闭和重写，保存失败保留文案", async () => {
    let complete!: (value: boolean) => void;
    props = { ...base(scripts()), view: 2 };
    props.p.saveScript = mock(
        () =>
            new Promise<boolean>((resolve) => {
                complete = resolve;
            }),
    );
    await render();
    await click("编辑");
    const editor = await changeNote("展示商品", "打开礼盒");
    await click("保存");
    expect(props.p.saveScript).toHaveBeenCalledTimes(1);
    expect(editor.readOnly).toBe(true);
    expect(button("看懂商品").disabled).toBe(true);
    expect(button("取消").disabled).toBe(true);
    expect(document.querySelector<HTMLButtonElement>('[aria-label="关闭"]')!.disabled).toBe(true);
    await act(async () => dom.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Escape" })));
    expect(props.onClose).not.toHaveBeenCalled();
    await act(async () => complete(false));
    expect(document.querySelector("textarea")).toBe(editor);
    expect(editor.value).toContain("打开礼盒");
    expect(button("保存").disabled).toBe(false);
});

test("剧情可用一页正文编辑，取消不写入，保存同步首镜开场", async () => {
    const story = { id: "s", title: "雨后", opening: "开门", plot: "0–3秒 开门\n3–15秒 沏茶", seconds: 15, assets: [], choices: {} };
    const saveStory = mock(async () => true);
    const p = plan({ error: "", storyReady: true, story, saveStory, fresh: true, analysis: { materials: [] } });
    props = { ...base(p), state: { workspace: "script" } as Props["state"], format: SCRIPT_FORMATS.find((item) => item.id === "free")!, view: 2 };
    await render();
    await click("编辑剧情");
    await changeNote("开门", "开窗");
    await click("取消");
    expect(saveStory).not.toHaveBeenCalled();
    await click("编辑剧情");
    await changeNote("开门", "开窗");
    await click("保存");
    expect(saveStory).toHaveBeenCalledWith(story, { title: "雨后", opening: "开窗", plot: "0–3秒 开窗\n3–15秒 沏茶" });
    expect(document.querySelector(".ss-note")).toBeNull();
    expect(p.run).not.toHaveBeenCalled();
});

test("灵犀中枢第 4 步分镜失败后展示错误提示并保留重写入口，不再出现空白页", async () => {
    const freeFormat = SCRIPT_FORMATS.find((item) => item.id === "free")!;
    const p = plan({
        error: "",
        analysis: { materials: [] },
        fresh: true,
        storyReady: true,
        story: { id: "story-47", title: "静音反转", opening: "0–3秒", plot: "完整剧情", seconds: 47, assets: [] },
        options: { ...DEFAULT_VIRAL_OPTIONS, studioFlow: true, studioStoryId: "story-47" },
        project: { id: "proj-47", status: "failed", error: "脚本生成失败：全片结构规划未通过", parameters: { viral: { stage: "script" } } },
    });
    props = {
        ...base(p),
        state: { workspace: "script", publicConfig: { viralRecognizeCredits: 2, viralScriptCredits: 0.5 } } as Props["state"],
        format: freeFormat,
        view: 4,
    };
    await render();
    const alert = document.querySelector<HTMLElement>('[role="alert"]');
    expect(alert).not.toBeNull();
    expect(alert!.textContent).toContain("本次分镜生成失败，可沿用当前剧情和资产重写分镜。");
    expect(button("重新写分镜").disabled).toBe(false);

    // When a model switch clears the selected script with no error, show guidance instead of blank.
    await render({
        p: {
            ...p,
            scriptModelIssue: "请按当前剧情生成分镜",
            project: { id: "proj-47", status: "analyzed", error: "", parameters: { viral: { stage: "script" } } },
        } as Props["p"],
    });
    expect(document.querySelector('[role="alert"]')).toBeNull();
    expect(document.body.textContent).toContain("请按当前剧情生成分镜");
});

test("灵犀中枢第 1 步与第 2 步回显已选创作模板并支持移除", async () => {
    const freeFormat = SCRIPT_FORMATS.find((item) => item.id === "free")!;
    const patch = mock();
    const studioCatalog = {
        creatives: [{ id: "ancient-drama", label: "古风名人短剧", category: "抖音爆款", note: "历史人物短剧", guidance: "以古风名人穿越开场" }],
        skills: [],
        hooks: [{ id: "contrast", label: "反差开场", category: "Hook", note: "", guidance: "" }],
        styles: [],
    };
    const p = plan({
        error: "",
        analysis: { materials: [] },
        fresh: true,
        patch,
        seconds: 15,
        max: 60,
        storyReady: true,
        story: { id: "story-1", title: "古风短剧", opening: "0–3秒", plot: "完整剧情", seconds: 15, choices: { template: "ancient-drama", hook: "contrast" }, assets: [] },
        options: { ...DEFAULT_VIRAL_OPTIONS, studioFlow: true, supplement: "以古风名人穿越开场", studioChoices: { template: "ancient-drama", hook: "contrast" } },
    });
    props = {
        ...base(p),
        state: { workspace: "script", publicConfig: { viralRecognizeCredits: 2, viralScriptCredits: 0.5 } } as Props["state"],
        format: freeFormat,
        view: 1,
        studioCatalog,
    };
    await render();
    expect(document.body.textContent).toContain("模板：古风名人短剧");
    expect(document.body.textContent).toContain("Hook：反差开场");
    const removeBtn = document.querySelector<HTMLButtonElement>('button[aria-label="移除模板 古风名人短剧"]')!;
    expect(removeBtn).not.toBeNull();
    await act(async () => removeBtn.click());
    expect(patch).toHaveBeenCalledWith({ studioChoices: { template: undefined, hook: "contrast" }, supplement: "" });

    await render({ view: 2 });
    expect(document.body.textContent).toContain("模板：古风名人短剧");
    expect(document.body.textContent).toContain("Hook：反差开场");
});

test("灵犀中枢第 2 步展示黄金三秒与产品最佳出场策略分析", async () => {
    const freeFormat = SCRIPT_FORMATS.find((item) => item.id === "free")!;
    const patch = mock();
    const run = mock(async () => true);
    const p = plan({
        error: "",
        analysis: { materials: [], studioChoices: { template: "ancient-figure" } },
        fresh: false,
        patch,
        run,
        storyReady: true,
        story: {
            id: "story-timing",
            title: "雨夜破鼓阵",
            opening: "0–3秒雨夜鼓声压境，不提前暴露耳机。",
            plot: "0–3秒起势，12–16秒耳机登场破局。",
            timingPlan: {
                trendInsights: "近期抖音抽象反差短剧偏好前 3 秒纯冲突停滑。",
                golden3sStrategy: "前 3 秒以鼓阵压迫和快切反差抓人，暂不露品。",
                productEntryWindow: "12–16秒（鼓阵压迫顶点破局节点）",
                productEntryReason: "45秒剧情片先完成悬念铺垫再露品，完播与转化更平衡。",
            },
            seconds: 45,
            choices: { template: "retro-wuxia" },
            webSearch: true,
            webResearch: {
                status: "found",
                queries: ["抖音 头戴式耳机 爆款 短视频 黄金三秒 剧情 带货", "抖音 邵氏武侠片 抽象 短剧 反转 黄金三秒 分镜 开头"],
                sources: [{ title: "抖音爆款抽象分镜拆解", url: "https://example.com/a", publishTime: "2026-12-10T00:00:00Z", site: "抖音观察" }],
            },
            assets: [],
        },
        options: { ...DEFAULT_VIRAL_OPTIONS, studioFlow: true, webSearch: true, studioChoices: { template: "retro-wuxia" }, studioStoryId: "story-timing" },
    });
    props = {
        ...base(p),
        state: { workspace: "script", publicConfig: { viralRecognizeCredits: 2, viralScriptCredits: 0.5, viralWebSearchReady: true } } as Props["state"],
        format: freeFormat,
        view: 1,
    };
    await render();
    expect(document.body.textContent).toContain("自动分析产品最佳出场时段");
    expect(document.body.textContent).toContain("已选创作模板或选项已更新，点击下方「重新识别」同步创作方向");

    await render({ view: 2, p: { ...p, fresh: true } });
    expect(document.body.textContent).toContain("爆款节奏与出场策略");
    expect(document.body.textContent).toContain("产品最佳出场：12–16秒（鼓阵压迫顶点破局节点）");
    expect(document.body.textContent).toContain("前 3 秒以鼓阵压迫和快切反差抓人，暂不露品。");
    expect(document.body.textContent).toContain("45秒剧情片先完成悬念铺垫再露品，完播与转化更平衡。");
    expect(document.body.textContent).toContain("近期爆款联网参考 · 1 条");
    expect(document.body.textContent).toContain("抖音 邵氏武侠片 抽象 短剧 反转 黄金三秒 分镜 开头");

    // When story ran without webSearch, Step 2 offers one-click Douyin web-search rewrite,
    // and Step 1 recommends enabling webSearch for Douyin viral templates.
    const douyinCatalog = {
        creatives: [{ id: "retro-wuxia", label: "邵氏武侠片", category: "抖音爆款", note: "", guidance: "" }],
        skills: [],
        hooks: [],
        styles: [],
    };
    await render({
        view: 1,
        studioCatalog: douyinCatalog,
        p: {
            ...p,
            fresh: true,
            analysis: { materials: [], studioChoices: { template: "retro-wuxia" } },
            options: { ...p.options, webSearch: false, studioChoices: { template: "retro-wuxia" } },
        },
    });
    expect(document.body.textContent).toContain("推荐开启");

    await render({
        view: 2,
        studioCatalog: douyinCatalog,
        p: {
            ...p,
            fresh: true,
            story: { ...p.story!, webSearch: false, webResearch: undefined },
            options: { ...p.options, webSearch: false },
        },
    });
    await click("开启抖音联网分析重写");
    expect(patch).toHaveBeenCalledWith({ webSearch: true });
    expect(run).toHaveBeenCalledWith("story", expect.objectContaining({ webSearch: true }));

    // Step 2 supports picking product entrance timing preset + one-line story tweak.
    await click("后段反转 15s+");
    const revisionInput = document.querySelector<HTMLInputElement>('input[aria-label="一句话微调剧情"]')!;
    expect(revisionInput).not.toBeNull();
    await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!;
        setter.call(revisionInput, "前3秒再抽象一点");
        revisionInput.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    await click("按调整重写");
    expect(patch).toHaveBeenCalledWith({ productEntryPace: "late" });
    expect(run).toHaveBeenCalledWith("story", expect.objectContaining({ productEntryPace: "late", storyRevision: "前3秒再抽象一点" }));
});
