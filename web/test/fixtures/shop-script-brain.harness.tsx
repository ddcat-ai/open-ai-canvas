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
mock.module("motion/react", () => ({ AnimatePresence: ({ children }: any) => children, useReducedMotion: () => true, motion: { div: motionElement("div") } }));
mock.module("../../src/components/ui/base/select", () => ({ Select: () => null }));
mock.module("../../src/components/ui/reference-prompt-textarea", () => ({
    ReferencePromptTextarea: ({ materials, containerClassName, onChange, ...props }: any) => <textarea {...props} onChange={(event) => onChange(event.target.value)} />,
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

test("编辑中切脚本、切步骤和重写先保护未保存文案", async () => {
    props = { ...base(scripts()), view: 2 };
    await render();
    await click("编辑");
    const editor = document.querySelector("textarea");
    expect(editor).not.toBeNull();
    await click("脚本 2");
    expect(props.p.setSelectedId).not.toHaveBeenCalled();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(document.querySelector("textarea")).toBe(editor);
    await click("看懂商品");
    expect(props.setView).not.toHaveBeenCalled();
    expect(confirm).toHaveBeenCalledTimes(2);
    await click("重新写");
    expect(props.p.run).not.toHaveBeenCalled();
    expect(confirm).toHaveBeenCalledTimes(3);
    await act(async () => confirm.mock.calls[2][0].onOk());
    expect(props.p.run).toHaveBeenCalledWith("script", expect.objectContaining({ mode: "studio" }));
    expect(document.querySelector("textarea")).toBeNull();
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
    await click("完成");
    expect(props.p.saveScript).toHaveBeenCalledTimes(1);
    expect(document.querySelector<HTMLTextAreaElement>("textarea")!.disabled).toBe(true);
    expect(button("脚本 2").disabled).toBe(true);
    expect(button("重新写").disabled).toBe(true);
    expect(document.querySelector<HTMLButtonElement>('[aria-label="关闭"]')!.disabled).toBe(true);
    await act(async () => dom.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Escape" })));
    expect(props.onClose).not.toHaveBeenCalled();
    await act(async () => complete(false));
    expect(document.querySelector("textarea")).not.toBeNull();
    expect(button("完成").disabled).toBe(false);
});
