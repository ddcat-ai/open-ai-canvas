import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaSettings } from "@/services/api/drama";
import type { DramaRecommendedSettingsPreset, DramaSettingsPreset, DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";

const dom = new Window({ url: "http://localhost/projects/p1?view=settings" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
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
})) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const download = mock((_file: Blob, _name: string) => {});
mock.module("file-saver", () => ({ saveAs: download }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const { DramaSettingsSchemes } = await import("@/pages/projects/studio/settings-schemes");
const { DEFAULT_STORYBOARD } = await import("@/lib/drama/storyboard");
const { parseDramaSettingsPresetFile, serializeDramaSettingsPresetFile } = await import("@/lib/drama/settings-presets");
const { useUserStore } = await import("@/stores/use-user-store");
const { apiClient } = await import("@/services/api/request");

const settings: DramaSettings = {
    aspectRatio: "9:16",
    episodeSeconds: 80,
    styleName: "实景",
    stylePrompt: "自然光",
    language: "中文",
    assets: { mode: "custom", characterRatio: "16:9", characterPrompt: "人物外观", scenePrompt: "场景参考" },
    storyboard: DEFAULT_STORYBOARD,
    reviewMode: "sample",
    mediaMode: "manual",
    concurrency: 2,
    referenceLimit: 0,
    models: { text: { logicalModelId: "chosen-text" }, image: { channelId: "my-channel", modelKey: "chosen-image" }, video: { logicalModelId: "chosen-video" } },
    episodeMode: "auto",
};
const snapshot = { settings, budgetMicrocredits: 17_000_000 };
const createdAt = "2026-09-22T11:00:00Z";
const updatedAt = "2026-11-05T10:00:00Z";
const preset: DramaSettingsPreset = { ...snapshot, id: "p1", name: "固定机位", createdAt, updatedAt, settings: { ...settings, episodeSeconds: 60 } };
const recommended: DramaRecommendedSettingsPreset = {
    id: "dialogue-driven",
    name: "自然叙事 · 智能分段",
    description: "换场另起一段，同场按完整镜头分段。",
    settings: {
        episodeSeconds: 85,
        novelDialogueMode: "adapted",
        episodeMode: "chapter",
        chaptersPerEpisode: 1,
        reviewMode: "every",
        mediaMode: "manual",
        videoContinuity: "scene_tail",
        soundMode: "on_set",
        storyboard: { ...DEFAULT_STORYBOARD, segmentMode: "auto", pacing: "standard", performance: 5, cameraMotion: 3, dialogue: "custom", speechRate: 4, linePauseMs: 500, lineSeconds: 4.5, lineMaxRunes: 16 },
    },
};
const base = "/dramas/settings-presets";
const apply = mock((_next: DramaSettingsSnapshot) => {});
const close = mock(() => {});
const writes: Array<{ method: string; body: unknown }> = [];
let presets: DramaSettingsPreset[];
let failure: string;
let personalReadFailure: string;
let recommendedReadFailure: string;
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let client: InstanceType<typeof QueryClient>;

beforeEach(() => {
    apply.mockClear();
    close.mockClear();
    download.mockClear();
    writes.length = 0;
    presets = [preset];
    failure = "";
    personalReadFailure = "";
    recommendedReadFailure = "";
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    useUserStore.setState({ user: { id: "member", username: "member", displayName: "成员", role: "user", status: "active" }, hydrated: true });
    apiClient.defaults.adapter = async (request) => {
        const response = (data: unknown) => ({ status: 200, statusText: "OK", headers: {}, config: request, data: { code: 0, data, msg: "" } });
        if (request.url === `${base}/recommended` && request.method === "get") {
            if (recommendedReadFailure) throw new Error(recommendedReadFailure);
            return response(recommended);
        }
        if (request.url === base && request.method === "get") {
            if (personalReadFailure) throw new Error(personalReadFailure);
            return response({ presets });
        }
        const body = request.data ? JSON.parse(request.data) : undefined;
        writes.push({ method: request.method!, body });
        if (failure) throw new Error(failure);
        if (request.url === base && request.method === "post") {
            const added = { ...body, id: "p2", createdAt: updatedAt, updatedAt };
            presets = [added, ...presets];
            return response(added);
        }
        if (request.url === `${base}/p1` && request.method === "patch") {
            const updated = { ...preset, name: body.name, updatedAt };
            presets = [updated];
            return response(updated);
        }
        if (request.url === `${base}/p1` && request.method === "delete") {
            presets = [];
            return response({ deleted: true });
        }
        throw new Error(`Unexpected request ${request.method} ${request.url}`);
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
});
afterAll(() => dom.happyDOM.abort());

async function settle() {
    await act(async () => {
        await Bun.sleep(20);
    });
}
async function mount(current: DramaSettingsSnapshot = snapshot) {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <DramaSettingsSchemes open onClose={close} current={current} canEditGrouping={false} onApply={apply} />
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        ),
    );
    await settle();
}
function button(label: string) {
    const element = [...document.querySelectorAll<HTMLButtonElement>("[role=dialog] button")].find((item) => item.getAttribute("aria-label") === label || item.textContent?.replace(/\s/g, "") === label.replace(/\s/g, ""));
    expect(element).toBeDefined();
    return element!;
}
function selectedName() {
    return document.querySelector('button[aria-pressed="true"] strong')?.textContent;
}
async function click(label: string) {
    const element = button(label);
    expect(element.disabled).toBe(false);
    await act(async () => element.click());
    await settle();
}
function nameField() {
    const label = [...document.querySelectorAll("label")].find((item) => item.textContent === "方案名称");
    return document.getElementById(label!.htmlFor) as HTMLInputElement;
}
async function typeName(name: string) {
    await act(async () => {
        const input = nameField();
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(input, name);
        input.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
}
async function importFile(content: string) {
    const file = new File([content], "其他作者的方案.json", { type: "application/json" });
    const input = document.querySelector<HTMLInputElement>('input[type="file"]')!;
    await act(async () => {
        Object.defineProperty(input, "files", { configurable: true, value: [file] });
        input.dispatchEvent(new dom.Event("change", { bubbles: true }));
    });
    await settle();
}

test("打开方案库先预览平台推荐，个人库读取失败仍可套用并保留作品模型和预算", async () => {
    personalReadFailure = "个人方案暂不可用";
    await mount();
    expect(selectedName()).toBe(recommended.name);
    const preview = document.querySelector('[aria-label="方案预览"]')!;
    expect(preview.textContent).toContain(recommended.description);
    expect(preview.textContent).toContain("85 秒");
    expect(preview.textContent).toContain("4 字/秒");
    expect(preview.textContent).toContain("3 / 10");
    expect(preview.textContent).toContain("80 秒85 秒");
    expect(preview.textContent).toContain("沿用当前模型与预算");
    expect(document.querySelector('button[aria-label="重命名方案"], button[aria-label="删除方案"]')).toBeNull();
    expect(preview.textContent).not.toContain("导出 JSON");
    expect(document.querySelector('[role="alert"]')?.textContent).toContain(personalReadFailure);
    expect(apply).not.toHaveBeenCalled();
    await click("套用到当前设置");
    const [applied] = apply.mock.calls[0];
    expect(applied.settings.models).toEqual(settings.models);
    expect(applied.budgetMicrocredits).toBe(snapshot.budgetMicrocredits);
    expect(applied.settings.episodeSeconds).toBe(recommended.settings.episodeSeconds);
    expect(applied.settings.episodeMode).toBe(settings.episodeMode);
    expect(applied.settings.storyboard.cameraMotion).toBe(recommended.settings.storyboard.cameraMotion);
    expect(applied.settings.storyboard.lineSeconds).toBe(recommended.settings.storyboard.lineSeconds);
    expect(applied.settings.storyboard.pacing).toBe(recommended.settings.storyboard.pacing);
    expect(applied.settings.storyboard.segmentMode).toBe("auto");
    expect(close).toHaveBeenCalledTimes(1);
    expect(writes).toEqual([]);
});

test("平台推荐可重试，读取失败时仍可预览个人方案", async () => {
    recommendedReadFailure = "平台方案暂不可用";
    await mount();
    expect(document.querySelector('[role="alert"]')?.textContent).toContain(recommendedReadFailure);
    await click(`查看方案 ${preset.name}`);
    expect(selectedName()).toBe(preset.name);
    expect(button("导出 JSON")).toBeDefined();
    await act(async () => document.querySelector<HTMLButtonElement>('[aria-label="平台推荐"] button')!.click());
    await settle();
    recommendedReadFailure = "";
    await click("重新读取推荐");
    expect(selectedName()).toBe(recommended.name);
    expect(writes).toEqual([]);
});

test("账号没有个人方案时仍然显示平台方案，当前作品已匹配时标明一致", async () => {
    presets = [];
    await mount({ ...snapshot, settings: { ...settings, ...recommended.settings } });
    expect(selectedName()).toBe(recommended.name);
    expect(document.querySelector('[aria-label="方案预览"]')?.textContent).toContain("可套用的设置均与当前一致");
    expect(button("套用到当前设置").disabled).toBe(true);
    expect(writes).toEqual([]);
});

test("保存表单草稿到个人库，写入失败可原位重试，名称与时间来自保存结果", async () => {
    await mount();
    await click("保存当前设置为方案");
    await typeName(preset.name);
    expect(button("保存方案").disabled).toBe(true);
    await typeName("  新作 · 白天戏  ");
    failure = "方案保存暂时失败";
    await click("保存方案");
    expect(writes).toEqual([{ method: "post", body: { ...snapshot, name: "新作 · 白天戏" } }]);
    expect(document.querySelector('[role="alert"]')?.textContent).toContain(failure);
    expect(nameField().value.trim()).toBe("新作 · 白天戏");
    expect(presets).toEqual([preset]);
    failure = "";
    await click("保存方案");
    expect(document.querySelector('button[aria-pressed="true"] strong')?.textContent).toBe("新作 · 白天戏");
    expect(document.querySelector('button[aria-pressed="true"] time')?.getAttribute("datetime")).toBe(updatedAt);
    expect(apply).not.toHaveBeenCalled();
    await click("导出 JSON");
    const [blob, filename] = download.mock.calls[0];
    expect(filename).toBe("新作 · 白天戏.json");
    expect(parseDramaSettingsPresetFile(await blob.text())).toEqual({ ...snapshot, name: "新作 · 白天戏", createdAt: updatedAt, updatedAt });
});

test("导入失败保留原列表，合法同名文件可直接预览套用或改名另存", async () => {
    await mount();
    await click(`查看方案 ${preset.name}`);
    await importFile("{");
    expect(document.querySelector('[role="alert"]')?.textContent).toContain("JSON");
    expect(document.querySelector('button[aria-pressed="true"] strong')?.textContent).toBe(preset.name);
    const shared = { ...preset, settings: { ...settings, episodeSeconds: 100, aspectRatio: "16:9", episodeMode: "chapter" as const, chaptersPerEpisode: 3 }, budgetMicrocredits: 20_000_000 };
    await importFile(serializeDramaSettingsPresetFile(shared));
    const preview = document.querySelector('[aria-label="方案预览"]')!;
    expect(preview.textContent).toContain("其他作者的方案.json");
    expect(preview.textContent).toContain("80 秒100 秒");
    expect(preview.textContent).toContain("作品画幅");
    expect(preview.textContent).toContain("分集方式");
    expect(button("保存到我的方案").disabled).toBe(true);
    expect(writes).toEqual([]);
    await click("套用到当前设置");
    expect(apply).toHaveBeenCalledWith({ settings: { ...settings, episodeSeconds: 100 }, budgetMicrocredits: shared.budgetMicrocredits });
    expect(close).toHaveBeenCalledTimes(1);
    expect(writes).toEqual([]);
    await typeName("其他作者 · 对白");
    await click("保存到我的方案");
    expect(writes).toEqual([{ method: "post", body: { name: "其他作者 · 对白", settings: shared.settings, budgetMicrocredits: shared.budgetMicrocredits } }]);
    expect(presets[1]).toEqual(preset);
});

test("重命名只更新名称，删除需另行确认并保留当前项目草稿", async () => {
    await mount();
    await click(`查看方案 ${preset.name}`);
    await click("重命名方案");
    expect(nameField().value).toBe(preset.name);
    expect(button("保存名称").disabled).toBe(true);
    await typeName("对白机位");
    await click("保存名称");
    expect(writes).toEqual([{ method: "patch", body: { name: "对白机位" } }]);
    await click("删除方案");
    await click("取消");
    expect(writes).toHaveLength(1);
    await click("删除方案");
    await click("确认删除");
    expect(writes.at(-1)).toEqual({ method: "delete", body: undefined });
    expect(document.querySelector('[aria-label="方案预览"]')?.textContent).toContain("保存你的第一份设置方案");
    expect(apply).not.toHaveBeenCalled();
});
