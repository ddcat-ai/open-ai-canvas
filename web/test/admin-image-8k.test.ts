import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import { act, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { defaultImageCapabilityConfig } from "../src/lib/model-capabilities";
import { imagePresetForRatio, imageSizeConfigWithPresets } from "../src/lib/image-size-presets";
import { ImageParameterSchemaEditor } from "../src/components/image-parameter-fields";
import { ImageSizePicker } from "../src/components/image-size-picker";
import { ImageSizePresetsEditor } from "../src/components/image-size-presets-editor";

test("后台可显式选择 8K，旧模型用户端仍只有已配置的尺寸", () => {
    const profile = defaultImageCapabilityConfig();
    profile.size = imageSizeConfigWithPresets(profile, [imagePresetForRatio("4k", "16:9")]);
    const field = { name: "imageResolution", type: "string" as const, label: "分辨率", values: ["1k", "2k", "4k"] };
    const editor = renderToStaticMarkup(createElement(ImageParameterSchemaEditor, { definitions: [field], parameters: [field], onChange() {} }));
    expect(editor).toContain('aria-pressed="false" aria-label="分辨率支持 8K"');
    const picker = renderToStaticMarkup(createElement(ImageSizePicker, { profile, size: "3840x2160", onChange() {} }));
    expect(picker).not.toContain("8K");
});

test("后台从 4K 补齐 8K，保留已填的自定义尺寸，允许继续修改 8K 宽度", async () => {
    const dom = new Window({ url: "http://localhost/" });
    const originals = new Map<string, PropertyDescriptor | undefined>();
    for (const [key, value] of Object.entries({
        window: dom,
        document: dom.document,
        HTMLElement: dom.HTMLElement,
        Element: dom.Element,
        SVGElement: dom.SVGElement,
        Node: dom.Node,
        getComputedStyle: dom.getComputedStyle.bind(dom),
        IS_REACT_ACT_ENVIRONMENT: true,
    })) {
        originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
        Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    }
    try {
        const { createRoot } = await import("react-dom/client");
        const profile = defaultImageCapabilityConfig();
        profile.parameters = [{ name: "imageResolution", type: "string", label: "分辨率", values: ["4k", "8k"] }];
        profile.resolution = { supported: true, values: ["4k", "8k"], default: "4k" };
        profile.size = imageSizeConfigWithPresets(profile, [{ tier: "4k", ratio: "16:9", width: 3584, height: 2016, size: "3584x2016" }, imagePresetForRatio("4k", "1:1"), { tier: "8k", ratio: "1:1", width: 5504, height: 5504, size: "5504x5504" }]);
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        const render = () =>
            root.render(
                createElement(ImageSizePresetsEditor, {
                    profile,
                    onChange(size) {
                        profile.size = size;
                    },
                }),
            );
        try {
            await act(render);
            const generate = [...host.querySelectorAll("button")].find((button) => button.textContent === "从 4K 补齐 8K 映射")!;
            await act(() => generate.click());
            expect(profile.size.presets?.filter((p) => p.tier === "8k").map((p) => p.size)).toEqual(["5504x5504", "7168x4032"]);
            await act(render);
            const width = host.querySelector<HTMLInputElement>('[aria-label="8K 16:9 宽度像素"]')!;
            // React DOM 在模拟浏览器初始化前加载时使用旧版输入事件监听。
            Object.assign(width, { attachEvent() {}, detachEvent() {} });
            await act(() => {
                width.focus();
                width.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true }));
            });
            expect(host.textContent).not.toContain("最长边不能超过 3840px");
            expect(profile.size.values).toContain("7169x4032");
        } finally {
            await act(() => root.unmount());
        }
    } finally {
        for (const [key, value] of originals) {
            if (value) Object.defineProperty(globalThis, key, value);
            else Reflect.deleteProperty(globalThis, key);
        }
        dom.happyDOM.abort();
    }
});
