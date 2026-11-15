import { afterAll, afterEach, describe, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "https://admin.example.com/admin/settings/native-video-protocols" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    Node: dom.Node,
    ShadowRoot: dom.ShadowRoot,
    MutationObserver: dom.MutationObserver,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { apiClient } = await import("../src/services/api/request");
const { default: NativeVideoProtocolsPanel } = await import("../src/pages/admin/components/native-video-protocols-panel");
import type { NativeVideoProtocolSetting } from "../src/services/api/native-video-protocols";

const originalAdapter = apiClient.defaults.adapter;
let root: ReturnType<typeof createRoot> | undefined;
let host: HTMLDivElement;
const requests: Array<{ method?: string; url?: string }> = [];
const setting: NativeVideoProtocolSetting = {
    mode: "capabilities",
    legacySettingPresent: true,
    protocols: [
        { id: "protocol-a", label: "视频协议 A", video: { transports: ["url", "data-uri"], mimeTypes: ["video/mp4", "video/webm"], includesAudio: true, maxCount: 3, maxBytes: 20971520, maxEncodedBytes: 29360128, maxDurationSeconds: 120 } },
        { id: "protocol-b", label: "视频协议 B", enabled: false, video: { transports: ["url"], mimeTypes: [], includesAudio: false } },
    ],
};

function respond(value: NativeVideoProtocolSetting = setting) {
    apiClient.defaults.adapter = async (config) => {
        requests.push({ method: config.method, url: config.url });
        return { config, data: { code: 0, data: { setting: value }, msg: "" }, status: 200, statusText: "OK", headers: {} };
    };
}

async function render() {
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    await act(async () => {
        root!.render(<NativeVideoProtocolsPanel />);
    });
}

function reload() {
    const button = [...host.querySelectorAll("button")].find((item) => item.textContent?.includes("重新加载"));
    expect(button).toBeDefined();
    button!.click();
}

afterEach(async () => {
    await act(async () => root?.unmount());
    root = undefined;
    host?.remove();
    apiClient.defaults.adapter = originalAdapter;
    requests.length = 0;
});

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, descriptor] of globals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

describe("视频输入能力只读面板", () => {
    test("真实组件展示多个协议、传输方式、音轨、上限与旧白名单废弃提示，无写入控件", async () => {
        respond();
        await render();
        const text = host.textContent!;
        for (const value of [
            "视频协议 A",
            "视频协议 B",
            "URL",
            "Base64（Data URI）",
            "包含音轨",
            "不包含音轨",
            "video/mp4",
            "video/webm",
            "3 个",
            "20 MB",
            "28 MB",
            "120 秒",
            "未启用",
            "未声明",
            "旧白名单已废弃",
            "检测到旧白名单设置",
            "不再作为放行条件",
            "协议插件声明",
            "开启视频识别",
            "视频数量",
        ])
            expect(text).toContain(value);
        expect(host.querySelectorAll("article")).toHaveLength(2);
        expect(host.querySelectorAll("button")).toHaveLength(1);
        expect(text).not.toContain("保存");
        expect(text).not.toContain("恢复默认");
        expect(host.querySelector('input, [role="switch"], [role="checkbox"]')).toBeNull();
        expect(requests).toEqual([{ method: "get", url: "/admin/settings/native-video-protocols" }]);
    });

    test("加载失败可重新加载并显示空态", async () => {
        apiClient.defaults.adapter = async () => {
            throw new Error("暂时无法连接");
        };
        await render();
        expect(host.textContent).toContain("视频输入能力加载失败");
        expect(host.textContent).toContain("暂时无法连接");
        respond({ ...setting, legacySettingPresent: false, protocols: [] });
        await act(async () => reload());
        expect(host.textContent).toContain("暂无声明支持完整视频输入的协议");
        expect(host.textContent).not.toContain("检测到旧白名单设置");
        expect(host.textContent).not.toContain("加载失败");
    });

    test("请求期间显示加载状态，完成后显示真实能力", async () => {
        let finish: (() => void) | undefined;
        apiClient.defaults.adapter = async (config) => {
            await new Promise<void>((resolve) => {
                finish = resolve;
            });
            return { config, data: { code: 0, data: { setting }, msg: "" }, status: 200, statusText: "OK", headers: {} };
        };
        await render();
        expect(host.querySelector('[aria-busy="true"]')).not.toBeNull();
        expect(host.querySelectorAll("article")).toHaveLength(0);
        await act(async () => finish!());
        expect(host.querySelector('[aria-busy="false"]')).not.toBeNull();
        expect(host.querySelectorAll("article")).toHaveLength(2);
    });
});
