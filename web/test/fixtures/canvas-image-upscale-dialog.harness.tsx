import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { ComponentProps } from "react";
import type { ImageUpscaleParams } from "@/lib/canvas/canvas-image-upscale";
import type { ImageParameter } from "@/lib/image-parameters";
import type { CanvasNodeData } from "@/types/canvas";

const dom = new Window({ url: "https://canvas.example/canvas/upscale" });
for (const name of [
    "document",
    "navigator",
    "localStorage",
    "HTMLElement",
    "HTMLBodyElement",
    "HTMLHtmlElement",
    "HTMLInputElement",
    "HTMLTextAreaElement",
    "SVGElement",
    "Element",
    "ShadowRoot",
    "Node",
    "CSS",
    "MutationObserver",
    "ResizeObserver",
    "Event",
    "CustomEvent",
] as const) {
    Object.defineProperty(globalThis, name, { value: dom[name], configurable: true, writable: true });
}
Object.assign(globalThis, { window: dom, getComputedStyle: dom.getComputedStyle.bind(dom), IS_REACT_ACT_ENVIRONMENT: true });

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { CanvasImageUpscaleDialog, CanvasImageUpscalePanel } = await import("@/components/canvas/canvas-image-upscale-dialog");
const { CanvasNodeToolbar } = await import("@/components/canvas/canvas-node-toolbar");
const { ModelCapabilityEditor } = await import("@/components/model-capability-editor");
const { translate } = await import("@/i18n");
const { listImageUpscaleModels } = await import("@/lib/canvas/canvas-image-upscale");
const { resolveImageUpscaleProfile } = await import("@/lib/image-parameters");
const { defaultImageCapabilityConfig } = await import("@/lib/model-capabilities");
const { createModelChannel, defaultConfig, encodeChannelModel } = await import("@/stores/use-config-store");
const { useUserStore } = await import("@/stores/use-user-store");
const { CanvasNodeType } = await import("@/types/canvas");

afterAll(() => dom.happyDOM.abort());
useUserStore.setState((state) => ({ features: { ...state.features, creditsEnabled: false } }));

const source: CanvasNodeData = { id: "source", type: CanvasNodeType.Image, title: "原图", position: { x: 0, y: 0 }, width: 512, height: 256, metadata: { storageKey: "resource:source" } };
const scale: ImageParameter = { name: "scale", label: "放大倍数", type: "integer", values: [2, 4], default: 2 };
const resolution: ImageParameter = { name: "targetResolution", label: "Resolution", type: "string", values: ["720p", "1080p", "2k", "4k"], default: "1080p" };

test("the image node toolbar offers upscale before the resource preview loads", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const selected: CanvasNodeData[] = [];
    const upscaleButton = `button[aria-label="${translate("canvasB.imageTools.superResolveLabel")}"]`;
    const textEditButton = `button[aria-label="${translate("canvasB.imageTools.textEditLabel")}"]`;
    const props = { node: source, viewport: { x: 0, y: 0, k: 1 }, containerRef: { current: host }, onKeep: () => {}, onLeave: () => {} } as ComponentProps<typeof CanvasNodeToolbar>;
    const render = (onSuperResolve?: (node: CanvasNodeData) => void) =>
        act(async () => {
            root.render(
                <App>
                    <div data-node-id={source.id} />
                    <CanvasNodeToolbar {...props} onSuperResolve={onSuperResolve} />
                </App>,
            );
        });
    try {
        await render((node) => selected.push(node));
        const button = host.querySelector<HTMLButtonElement>(upscaleButton);
        expect(button).not.toBeNull();
        expect(host.querySelector(textEditButton)).toBeNull();
        await act(async () => button?.click());
        expect(selected).toEqual([source]);
        await render();
        expect(host.querySelector(upscaleButton)).toBeNull();
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

async function withDialog(fields: ImageParameter[], servers: number[], verify: (submitted: ImageUpscaleParams[]) => Promise<void> | void, saved?: ImageUpscaleParams) {
    const image = resolveImageUpscaleProfile(defaultImageCapabilityConfig(), fields, "upscale");
    const channels = servers.map((server) =>
        createModelChannel({
            id: `server-${server}`,
            scope: "system",
            models: ["upscale"],
            modelCosts: [{ model: "upscale", displayName: "SeedVR2", channelLabel: `服务器 ${server}`, capability: "image", capabilityConfig: { version: 1, image }, billingMode: "fixed_request", unitPriceMicrocredits: 0 }],
        }),
    );
    const config = { ...defaultConfig, channels };
    const submitted: ImageUpscaleParams[] = [];
    const props = { config, models: listImageUpscaleModels(config), onClose: () => {}, onConfirm: (params: ImageUpscaleParams) => submitted.push(params) };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const queryClient = new QueryClient();
    try {
        await act(async () => {
            root.render(<QueryClientProvider client={queryClient}>{saved ? <CanvasImageUpscalePanel {...props} saved={saved} sourceAvailable /> : <CanvasImageUpscaleDialog {...props} node={source} />}</QueryClientProvider>);
        });
        await verify(submitted);
    } finally {
        await act(async () => root.unmount());
        queryClient.clear();
        host.remove();
    }
}

function radios(group: string) {
    return Array.from(document.querySelectorAll<HTMLButtonElement>(`[role="radiogroup"][aria-label="${group}"] [role="radio"]`));
}

test("the result panel restores the submitted model, algorithm and sizing for an in-place rerun", async () => {
    const saved = { model: encodeChannelModel("server-22", "upscale"), upscaleModel: "动漫增强", selection: { name: "scale", value: 4 } };
    const algorithm: ImageParameter = { name: "upscaleModel", label: "模型选择", type: "string", values: ["动漫增强", "通用增强"], default: "通用增强" };
    await withDialog(
        [scale, resolution, algorithm],
        [24, 22],
        async (submitted) => {
            const panel = document.querySelector('section[aria-label="图片高清"]')!;
            expect(panel.textContent).toContain("服务器 22.SeedVR2");
            expect(panel.textContent).toContain("动漫增强");
            expect(radios("放大倍数")[1].getAttribute("aria-checked")).toBe("true");
            expect(radios("目标分辨率").every((option) => option.getAttribute("aria-checked") === "false")).toBe(true);
            const confirm = Array.from(panel.querySelectorAll<HTMLButtonElement>("button")).find((button) => button.textContent?.replace(/\s/g, "") === "高清")!;
            await act(async () => confirm.click());
            expect(submitted).toEqual([saved]);
        },
        saved,
    );
});

test("the admin editor offers plugin-defined parameters without enable switches", async () => {
    const fields: ImageParameter[] = [scale, resolution, { name: "upscaleModel", label: "模型选择", type: "string", values: ["SeedVR2"] }];
    const image = { ...defaultImageCapabilityConfig(), parameters: fields.map((field) => ({ ...field, enabled: false })) };
    const profile = resolveImageUpscaleProfile(image, fields, "upscale");
    expect(profile.parameters?.map((field) => field.name)).toEqual(fields.map((field) => field.name));
    expect(profile.parameters?.every((field) => !Object.hasOwn(field, "enabled"))).toBe(true);

    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => {
            root.render(
                <ModelCapabilityEditor
                    value={{ version: 1, image }}
                    capability="image"
                    model="upscale"
                    definition={{ value: "fixture-upscale", label: "Fixture Upscale", kind: "processing", imageOperation: "upscale", capability: "image", create: "POST /prompt", contentType: "application/json", media: "image" }}
                    imageParameters={fields}
                    section="protocol"
                />,
            );
        });
        for (const field of fields) expect(host.querySelector(`section[aria-label="${field.label}"]`)).not.toBeNull();
        expect(host.querySelector('[role="switch"]')).toBeNull();
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("shows resolution above scale and clears the other row when either method is selected", async () => {
    await withDialog([scale, resolution], [24], async (submitted) => {
        const groups = Array.from(document.querySelectorAll('[role="radiogroup"]')).map((group) => group.getAttribute("aria-label"));
        expect(groups).toEqual(["目标分辨率", "放大倍数"]);
        const resolutions = radios("目标分辨率");
        const scales = radios("放大倍数");
        expect(resolutions.map((button) => button.textContent)).toEqual(["720P", "1080P", "2K", "4K"]);
        const confirm = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')).find((button) => button.textContent?.replace(/\s/g, "") === "高清")!;
        expect(resolutions[1].getAttribute("aria-checked")).toBe("true");
        expect(scales.every((button) => button.getAttribute("aria-checked") === "false")).toBe(true);
        await act(async () => confirm.click());
        await act(async () => scales[1].click());
        expect(scales[1].getAttribute("aria-checked")).toBe("true");
        expect(resolutions.every((button) => button.getAttribute("aria-checked") === "false")).toBe(true);
        await act(async () => confirm.click());
        await act(async () => resolutions[3].click());
        expect(scales.every((button) => button.getAttribute("aria-checked") === "false")).toBe(true);
        await act(async () => confirm.click());
        expect(submitted.map((params) => params.selection)).toEqual([
            { name: "targetResolution", value: "1080p" },
            { name: "scale", value: 4 },
            { name: "targetResolution", value: "4k" },
        ]);
    });
});

test("uses fallback tiers only for the declared sizing methods and prefers resolution", async () => {
    const freeScale = { ...scale, values: undefined, default: undefined };
    const freeResolution = { ...resolution, values: undefined, default: undefined };
    await withDialog([freeScale, freeResolution], [24], async (submitted) => {
        const resolutions = radios("目标分辨率");
        const scales = radios("放大倍数");
        expect(resolutions.map((button) => button.textContent)).toEqual(["720P", "1080P", "2K", "4K"]);
        expect(scales.map((button) => button.textContent)).toEqual(["2×", "4×"]);
        expect(resolutions[1].getAttribute("aria-checked")).toBe("true");
        expect(scales.every((button) => button.getAttribute("aria-checked") === "false")).toBe(true);
        const confirm = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')).find((button) => button.textContent?.replace(/\s/g, "") === "高清")!;
        await act(async () => confirm.click());
        expect(submitted[0]?.selection).toEqual({ name: "targetResolution", value: "1080p" });
    });
    await withDialog([freeScale], [24], () => {
        expect(radios("目标分辨率")).toHaveLength(0);
        const scales = radios("放大倍数");
        expect(scales.map((button) => button.textContent)).toEqual(["2×", "4×"]);
        expect(scales[0].getAttribute("aria-checked")).toBe("true");
    });
});

test("shows only the configured scale and formats the channel with the model name", async () => {
    await withDialog(
        [
            { ...scale, values: [3, 6], default: 3 },
            { ...resolution, enabled: false },
        ],
        [24, 22],
        () => {
            expect(radios("目标分辨率")).toHaveLength(0);
            expect(radios("放大倍数").map((button) => button.textContent)).toEqual(["3×", "6×"]);
            expect(document.querySelector('[role="combobox"][aria-label="模型选择"]')).toBeNull();
            expect(document.body.textContent).toContain("服务器 24.SeedVR2");
            expect(document.body.textContent).not.toContain("[服务器 24.SeedVR2]");
        },
    );
});

test("preserves the configured resolution tiers and default", async () => {
    await withDialog([scale, { ...resolution, values: ["1440p", "8k"], default: "8k" }], [24], () => {
        const resolutions = radios("目标分辨率");
        expect(resolutions.map((button) => button.textContent)).toEqual(["1440P", "8K"]);
        expect(resolutions[1].getAttribute("aria-checked")).toBe("true");
        expect(radios("放大倍数").every((button) => button.getAttribute("aria-checked") === "false")).toBe(true);
    });
});

test("uses the enabled protocol model enum independently of the sizing choice", async () => {
    const model: ImageParameter = { name: "upscaleModel", label: "Upscaler", type: "string", values: ["动漫增强", "通用增强"], default: "通用增强" };
    await withDialog([scale, model, resolution], [24, 22], async (submitted) => {
        const dialog = document.querySelector('[role="dialog"]')!;
        const selector = dialog.querySelector('[role="combobox"][aria-label="模型选择"]')!;
        expect(Array.from(dialog.querySelectorAll('[role="combobox"], [role="radiogroup"]')).map((element) => element.getAttribute("aria-label"))).toEqual(["渠道与模型", "模型选择", "目标分辨率", "放大倍数"]);
        expect(selector.closest(".ant-select")?.textContent).toContain("通用增强");
        await act(async () => selector.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowDown", keyCode: 40, bubbles: true })));
        const options = Array.from(document.querySelectorAll<HTMLElement>(".ant-select-item-option"));
        expect(options.map((option) => option.textContent)).toEqual(model.values!);
        await act(async () => options[0].click());
        await act(async () => radios("目标分辨率")[1].click());
        const confirm = Array.from(dialog.querySelectorAll<HTMLButtonElement>("button")).find((button) => button.textContent?.replace(/\s/g, "") === "高清")!;
        await act(async () => confirm.click());
        expect(submitted[0]).toMatchObject({ upscaleModel: "动漫增强", selection: { name: "targetResolution", value: "1080p" } });
    });
    await withDialog([scale, { ...model, enabled: false }], [24], () => {
        expect(document.querySelector('[role="combobox"][aria-label="模型选择"]')).toBeNull();
    });
});
