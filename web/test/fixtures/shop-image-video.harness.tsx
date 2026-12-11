import { afterAll, afterEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import { act, useState, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { createMemoryRouter, RouterProvider } from "react-router";

const dom = new Window({ url: "https://commerce.example.com/shop/image?media=video" });
// Happy DOM 的原生动画取消会抛未处理拒绝；动效由真实浏览器验收。
Reflect.deleteProperty(dom.Element.prototype, "animate");
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const key of ["window", "document", "navigator", "HTMLElement", "SVGElement", "Element", "Node", "Event", "MouseEvent", "ResizeObserver", "requestAnimationFrame", "cancelAnimationFrame", "IS_REACT_ACT_ENVIRONMENT"]) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    const value = key === "IS_REACT_ACT_ENVIRONMENT" ? true : key === "window" ? dom : Reflect.get(dom, key);
    Object.defineProperty(globalThis, key, { configurable: true, value: typeof value === "function" && key.endsWith("AnimationFrame") ? value.bind(dom) : value });
}

const { replaceKindConfig } = await import("@/pages/ecommerce/video/video-kinds");
const namespaces = new Set<string>();
let mountCount = 0;
mock.module("@/pages/ecommerce/video/use-ecommerce-video", () => ({
    useEcommerceVideo: ({ draftNamespace }: { draftNamespace: string }) => {
        namespaces.add(draftNamespace);
        const [kind, setKind] = useState<"product" | "clothing" | "model">(() => {
            mountCount++;
            return "product";
        });
        const [feature, setFeature] = useState("replace");
        const [notes, setNotes] = useState("");
        return {
            kind,
            setKind,
            feature,
            setFeature,
            notes,
            setNotes,
            kindConfig: replaceKindConfig(kind),
            disabledKinds: ["background"],
            projects: [
                { id: "replace-result", parameters: {} },
                { id: "script-result", parameters: { viralSource: "script" } },
            ],
            submitting: false,
        };
    },
}));
mock.module("@/stores/use-user-store", () => ({ useUserStore: (select: (state: unknown) => unknown) => select({ user: { id: "video-user" } }) }));
mock.module("@/pages/ecommerce/video/video-results", () => ({
    EcommerceVideoResults: ({ state }: { state: { projects: Array<{ id: string }> } }) => <div data-testid="results">{state.projects.map((project) => project.id).join(",")}</div>,
}));
mock.module("@/pages/shop/shop-video-pending", () => ({ ShopVideoPending: () => null }));
let setGenerationPrompt: (value: string) => void;
mock.module("@/pages/shop/shop-video-generation", () => ({
    ShopVideoGeneration: ({ active, kindPicker }: { active: boolean; kindPicker: ReactNode }) => {
        const [prompt, setPrompt] = useState("");
        setGenerationPrompt = setPrompt;
        return active ? (
            <ShopCreationPortal>
                {kindPicker}
                <textarea aria-label="普通视频提示词" value={prompt} onChange={(event) => setPrompt(event.target.value)} />
            </ShopCreationPortal>
        ) : null;
    },
}));
let setReplicationNotes: (value: string) => void;
mock.module("@/pages/shop/shop-video-composer", () => ({
    ShopVideoComposer: ({ state, toolbarStart }: { state: { notes: string; setNotes: (value: string) => void; kindConfig: { slots: Array<{ category: string }> } }; toolbarStart: ReactNode }) => {
        setReplicationNotes = state.setNotes;
        return (
            <div>
                <textarea aria-label="补充说明" value={state.notes} onChange={(event) => state.setNotes(event.target.value)} />
                <div data-testid="slots">{state.kindConfig.slots.map((slot) => slot.category).join(",")}</div>
                {toolbarStart}
            </div>
        );
    },
}));

const { ShopImageVideo } = await import("@/pages/shop/shop-image-video");
const { ShopCreationDock, ShopCreationPortal } = await import("@/pages/shop/shop-creation-dock");
let root: Root | null = null;
let container: HTMLDivElement;
let changeActive: (active: boolean) => void;

async function mount(active: boolean) {
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
    function Harness() {
        const [visible, setVisible] = useState(active);
        changeActive = setVisible;
        return (
            <ShopCreationDock mode="video">
                <ShopImageVideo active={visible} />
            </ShopCreationDock>
        );
    }
    const router = createMemoryRouter([{ path: "/shop/image", element: <Harness /> }], { initialEntries: ["/shop/image?media=video"] });
    await act(async () => root!.render(<RouterProvider router={router} />));
}

async function openKindPicker() {
    await act(async () => container.querySelector<HTMLButtonElement>('button[aria-label="视频类型"]')!.click());
    return [...document.querySelectorAll<HTMLButtonElement>(".sp-fn-item")];
}

async function pickKind(label: string) {
    const options = await openKindPicker();
    await act(async () => options.find((option) => option.textContent === label)!.click());
}

afterEach(async () => {
    await act(async () => root?.unmount());
    container?.remove();
    root = null;
    namespaces.clear();
    mountCount = 0;
});

afterAll(() => {
    mock.restore();
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
    dom.happyDOM.abort();
});

test("激活视频区后显示普通视频入口，复刻结果单独展示", async () => {
    await mount(false);
    expect(container.querySelector("textarea")).toBeNull();
    await act(async () => changeActive(true));
    expect(container.querySelector('textarea[aria-label="普通视频提示词"]')).not.toBeNull();
    await pickKind("服饰");
    expect(container.querySelector('[data-testid="results"]')?.textContent).toBe("replace-result");
    expect(mountCount).toBe(1);
    expect(namespaces).toEqual(new Set(["shop-image-video"]));
});

test("切换复刻类型同步素材位，保留说明，并保持关闭类型不可选", async () => {
    await mount(true);
    await pickKind("服饰");
    await act(async () => setReplicationNotes("保持原片节奏"));
    const options = await openKindPicker();
    expect(options.find((option) => option.textContent === "换背景")?.disabled).toBe(true);
    await act(async () => options.find((option) => option.textContent === "模特")!.click());
    expect(container.querySelector('[data-testid="slots"]')?.textContent).toBe("model_image");
    expect(container.querySelector<HTMLTextAreaElement>("textarea")?.value).toBe("保持原片节奏");
});

test("普通视频与复刻草稿隔离，切换媒体后保留各自草稿", async () => {
    await mount(true);
    await act(async () => setGenerationPrompt("独立视频提示词"));
    await pickKind("服饰");
    await act(async () => setReplicationNotes("保留服饰说明"));
    await pickKind("视频创作");
    await act(async () => changeActive(false));
    expect(container.querySelector("textarea")).toBeNull();
    await act(async () => changeActive(true));
    expect(container.querySelector<HTMLTextAreaElement>("textarea")?.value).toBe("独立视频提示词");
    await pickKind("服饰");
    expect(container.querySelector<HTMLTextAreaElement>("textarea")?.value).toBe("保留服饰说明");
});
