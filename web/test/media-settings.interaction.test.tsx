import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import snapshot from "./fixtures/nano-banana-2-model-capability.json";
import type { ModelCapabilityConfig } from "../src/lib/model-capabilities";
import type { CanvasNodeData } from "../src/types/canvas";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    ShadowRoot: dom.ShadowRoot,
    MutationObserver: dom.MutationObserver,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { ImageSettingsPanel } = await import("../src/components/image-settings-panel");
const { VideoSettingsPanel, videoResolutionLabel } = await import("../src/components/video-settings-panel");
const { VideoCapabilityOptions, VideoCapabilityPreview, VideoDurationOptions } = await import("../src/components/video-capability-options");
const { defaultConfig, createModelChannel, encodeChannelModel, useConfigStore } = await import("../src/stores/use-config-store");
const { useUserStore } = await import("../src/stores/use-user-store");
const { CanvasConfigNodePanel } = await import("../src/components/canvas/canvas-config-node-panel");
const { CanvasNodeType } = await import("../src/types/canvas");
const { defaultModelCapabilityConfig } = await import("../src/lib/model-capabilities");
const { projectImageParameters } = await import("../src/lib/image-parameters");
const { canvasThemes } = await import("../src/lib/canvas-theme");
const { mediaSettingIssues } = await import("../src/lib/media-settings");
const { backendProviderConfig } = await import("../src/services/api/generation-task");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) value ? Object.defineProperty(globalThis, key, value) : Reflect.deleteProperty(globalThis, key);
});

test("系统音频节点从真实音色库抽屉选用本地档案，任务请求只携带档案 ID", async () => {
    const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
    const { App } = await import("antd");
    const { CanvasAudioSettingsPopover } = await import("../src/components/canvas/canvas-audio-settings-popover");
    const { getActiveUserScope } = await import("../src/lib/user-scope");
    const model = "speech-2.8-hd";
    const channel = createModelChannel({ id: "minimax", scope: "system", interfaceType: "minimax-speech", models: [model] });
    const config = { ...defaultConfig, channels: [channel], model: encodeChannelModel(channel.id, model), audioMode: "tts" as const, audioVoice: "male-qn-qingse" };
    const client = new QueryClient();
    client.setQueryData(["voice-profiles", getActiveUserScope(), { channelId: channel.id, model }], {
        targetId: "speech",
        label: "演示渠道",
        system: { "male-qn-qingse": "青涩青年" },
        previewLimits: { design: 500, clone: 1000 },
        clone: { formats: ["mp3", "wav", "m4a"], minSeconds: 10, maxSeconds: 300, maxBytes: 20971520 },
        billing: true,
        rates: { clone: 500000, design: null },
        profiles: [{ id: "my-id", name: "纪录片旁白", source: "design", expired: false }],
    });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let selected = "";
    const button = (text: string) => Array.from(document.querySelectorAll("button")).find((node) => node.textContent?.includes(text))!;
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <CanvasAudioSettingsPopover
                            config={config}
                            onConfigChange={(key, value) => {
                                if (key === "audioVoice") selected = value;
                            }}
                        />
                    </App>
                </QueryClientProvider>,
            ),
        );
        await act(async () => host.querySelector("button")!.click());
        expect(document.body.textContent).toContain("演示渠道");
        expect(document.querySelector('[aria-label="渠道音色 ID"]')).toBeNull();
        await act(async () => button("管理音色").click());
        expect(document.body.textContent).toContain("纪录片旁白");
        expect(document.body.textContent).toContain("上传克隆");
        const tab = (label: string) =>
            Array.from(document.querySelectorAll("label"))
                .find((node) => node.textContent === label)!
                .querySelector("input")!;
        await act(async () => tab("上传克隆").click());
        expect(document.querySelector<HTMLInputElement>('input[type="file"]')?.accept).toBe(".mp3,.wav,.m4a");
        expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')?.checked).toBe(false);
        expect(button("创建并保存").textContent).toContain("0.5 积分");
        expect(button("创建并保存").disabled).toBe(true);
        await act(async () => tab("文字设计").click());
        expect(document.body.textContent).toContain("管理员尚未设置");
        expect(document.querySelector('input[type="file"]')).toBeNull();
        expect(button("创建并保存").disabled).toBe(true);
        await act(async () => tab("我的音色").click());
        await act(async () => document.querySelector<HTMLButtonElement>('[aria-label="选用音色 纪录片旁白"]')!.click());
        expect(selected).toBe("profile:my-id");
        const request = backendProviderConfig({ ...config, audioVoice: selected }, "audio");
        expect(request).toMatchObject({ channelId: channel.id, voiceProfileId: "my-id" });
        expect(request).not.toHaveProperty("audioVoice");
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
    }
});

test("视频能力草稿的星标、移除和添加同步到画布预览", async () => {
    let profile = defaultModelCapabilityConfig("dashscope-wan3-video", "wan3.0-video").video!;
    profile.duration = { selection: "enum", values: [5, 10, 15], default: 10 };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const update = (patch: Partial<typeof profile>) => {
        profile = { ...profile, ...patch };
        render();
    };
    const render = () =>
        root.render(
            <>
                <VideoCapabilityOptions profile={profile} disabled={false} update={update} />
                <VideoDurationOptions duration={profile.duration} disabled={false} update={(patch) => update({ duration: { ...profile.duration, ...patch } })} />
                <VideoCapabilityPreview profile={profile} model="wan3.0-video" />
            </>,
        );
    const click = (label: string) =>
        act(async () => {
            const button = host.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
            expect(button).not.toBeNull();
            button!.click();
        });
    const selectedPreview = () => Array.from(host.querySelectorAll('aside button[aria-pressed="true"]'), (button) => button.textContent);
    try {
        await act(async () => render());
        await click("设 支持比例 9:16 为默认");
        expect(selectedPreview()).toContain("9:16");
        await click("移除 支持比例 9:16");
        expect(profile.defaultRatio).toBe("adaptive");
        expect(selectedPreview()).toContain("自适应");
        await click("移除 固定时长（秒） 5");
        expect(profile.duration.default).toBe(10);
        await click("设 固定时长（秒） 15 为默认");
        expect(profile.duration.default).toBe(15);
        for (const value of [...profile.resolutions]) await click(`移除 输出分辨率 ${value}`);
        expect(profile.defaultResolution).toBe("");
        expect(host.querySelector("aside")?.textContent).not.toContain("分辨率");
        await click("添加 输出分辨率 720p");
        expect(profile.defaultResolution).toBe("720p");
        expect(selectedPreview()).toContain("720P");
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("独立配置节点重开 high 旧值时显示可用生成入口，提交仍使用目标能力", async () => {
    const channel = createModelChannel({
        id: "target",
        scope: "system",
        models: ["nano-banana-2"],
        modelCosts: [{ model: "nano-banana-2", capability: "image", protocol: "change2pro-image", capabilityConfig: structuredClone(snapshot) as ModelCapabilityConfig, unitPriceMicrocredits: 0 }],
    });
    const config = { ...defaultConfig, channels: [channel], model: "target::nano-banana-2", imageModel: "target::nano-banana-2", imageModels: ["target::nano-banana-2"], quality: "high", imageResolution: "2K", size: "9:16" };
    const previousConfig = useConfigStore.getState().config;
    const previousFeatures = useUserStore.getState().features;
    useConfigStore.setState({ config });
    useUserStore.setState({ features: { ...previousFeatures, customChannelsEnabled: true } });
    const node: CanvasNodeData = {
        id: "config-node",
        type: CanvasNodeType.Config,
        title: "独立配置",
        position: { x: 0, y: 0 },
        width: 300,
        height: 300,
        metadata: { generationMode: "image", workflowProvider: "model", model: config.model, quality: "high", imageResolution: "2K", size: "9:16", composerContent: "原提示词" },
    };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let generated = "";
    try {
        await act(async () =>
            root.render(
                <CanvasConfigNodePanel
                    node={node}
                    isRunning={false}
                    inputSummary={{ textCount: 0, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 }}
                    onConfigChange={() => {}}
                    onGenerate={(id) => {
                        generated = id;
                    }}
                    onComposerToggle={() => {}}
                />,
            ),
        );
        expect(host.textContent).not.toContain("待调整");
        const generate = [...host.querySelectorAll("button")].find((button) => button.textContent?.includes("开始生成"))!;
        expect(generate.disabled).toBe(false);
        await act(async () => generate.click());
        expect(generated).toBe(node.id);
        expect(backendProviderConfig(config, "image").quality).toBeUndefined();
    } finally {
        await act(async () => root.unmount());
        host.remove();
        useConfigStore.setState({ config: previousConfig });
        useUserStore.setState({ features: previousFeatures });
    }
});

for (const protocol of ["grok-image", "agnes-image"] as const) {
    test(`${protocol} 图片面板恢复旧 quality=1k，选中 1K 且不要求用户重置`, async () => {
        const capabilityConfig = defaultModelCapabilityConfig(protocol);
        const channel = createModelChannel({ id: "legacy", scope: "system", interfaceType: protocol, models: ["B"], modelCosts: [{ model: "B", capability: "image", capabilityConfig, unitPriceMicrocredits: 0 }] });
        const config = { ...defaultConfig, channels: [channel], model: "legacy::B", size: "16:9", quality: "1k", imageResolution: "auto", count: "1", transparentBackground: "false", imageParameters: "{}" };
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        try {
            await act(async () => root.render(<ImageSettingsPanel config={config} theme={canvasThemes.light} onConfigChange={() => {}} bypassPriceGuard />));
            expect(host.querySelector('[role="alert"]')).toBeNull();
            const selected = [...host.querySelectorAll('button[aria-pressed="true"]')].map((button) => button.textContent);
            expect(selected).toContain("1K");
            expect(selected).not.toContain("2K");
            expect(backendProviderConfig(config, "image").imageResolution).toBe("1k");
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });
}

test("真实图片设置面板自动移除旧扩展，保留兼容种子并允许提交", async () => {
    const image = projectImageParameters(defaultModelCapabilityConfig().image!, [
        { name: "size", label: "尺寸", type: "string", values: ["1:1", "16:9"], default: "1:1" },
        { name: "seed", label: "种子", type: "integer", min: 0, max: 100, default: 1 },
    ]);
    const channel = createModelChannel({ id: "image", scope: "system", interfaceType: "openai-image", models: ["B"], modelCosts: [{ model: "B", capability: "image", capabilityConfig: { version: 1, image }, unitPriceMicrocredits: 0 }] });
    let config = {
        ...defaultConfig,
        channels: [channel],
        model: encodeChannelModel("image", "B"),
        size: "16:9",
        quality: "auto",
        imageResolution: "auto",
        count: "1",
        transparentBackground: "false",
        imageParameters: '{"seed":42,"old_style":"film"}',
    };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const render = () =>
        root.render(
            <ImageSettingsPanel
                config={config}
                theme={canvasThemes.dark}
                onConfigChange={(field, value) => {
                    config = { ...config, [field]: value };
                    render();
                }}
            />,
        );
    try {
        await act(async () => render());
        expect(host.querySelector('[role="alert"]')).toBeNull();
        expect(backendProviderConfig(config, "image").imageParameters).toMatchObject({ seed: 42 });
        expect(backendProviderConfig(config, "image").imageParameters).not.toHaveProperty("old_style");
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("真实视频设置面板自动适配时长与分辨率，不发送不支持的音频", async () => {
    const capabilityConfig = defaultModelCapabilityConfig();
    capabilityConfig.video = {
        ...capabilityConfig.video!,
        duration: { selection: "enum", values: [5, 10], default: 5 },
        ratios: ["16:9", "9:16"],
        defaultRatio: "16:9",
        resolutions: ["720p", "1440p"],
        defaultResolution: "720p",
        generateAudio: { supported: false, default: false },
        watermark: { supported: false, default: false },
    };
    const channel = createModelChannel({ id: "video", scope: "system", interfaceType: "newapi-channel-2", models: ["B"], modelCosts: [{ model: "B", capability: "video", capabilityConfig, unitPriceMicrocredits: 0 }] });
    let config = { ...defaultConfig, channels: [channel], model: encodeChannelModel("video", "B"), size: "9:16", videoSeconds: "12", vquality: "2K", videoGenerateAudio: "true", videoWatermark: "false" };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const render = () =>
        root.render(
            <VideoSettingsPanel
                config={config}
                theme={canvasThemes.light}
                onConfigChange={(field, value) => {
                    config = { ...config, [field]: value };
                    render();
                }}
            />,
        );
    try {
        await act(async () => render());
        expect(host.querySelector('[role="alert"]')).toBeNull();
        expect(mediaSettingIssues(config, "video")).toEqual([]);
        expect(backendProviderConfig(config, "video")).toMatchObject({ size: "9:16", videoSeconds: "5", vquality: "720p", videoGenerateAudio: undefined });
        config = { ...config, vquality: "auto" };
        await act(async () => render());
        expect(host.querySelector('[role="alert"]')).toBeNull();
        expect(host.textContent).not.toContain("W");
        expect(host.querySelector('button[aria-pressed="true"]')?.textContent).not.toContain("720");
        expect(videoResolutionLabel("auto")).toBe("自动");
        expect(backendProviderConfig(config, "video").vquality).toBe("auto");
        // Seedance 面板按模型名分流；实际 newapi-channel-2 仍允许 auto 省略。
        const seedanceModel = "seedance-2.0";
        config = { ...config, model: encodeChannelModel("video", seedanceModel), channels: [{ ...channel, models: [seedanceModel], modelCosts: [{ ...channel.modelCosts![0], model: seedanceModel }] }] };
        await act(async () => render());
        const seedanceResolution = [...host.querySelectorAll("button")].find((button) => button.textContent === "720P")!;
        expect(seedanceResolution).toBeDefined();
        expect(seedanceResolution.getAttribute("aria-pressed")).toBe("false");
        expect(backendProviderConfig(config, "video").vquality).toBe("auto");
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
