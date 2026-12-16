import assert from "node:assert/strict";
import { mock } from "bun:test";
import { Window } from "happy-dom";
import type { AssetLibraryPickerItem } from "../../src/components/assets/asset-library-picker-modal";
import type { PickedWorkbenchAsset } from "../../src/pages/workbench/workbench-asset-picker";
import type { EcommerceVideoState } from "../../src/pages/ecommerce/video/use-ecommerce-video";
import type { RemoteResource } from "../../src/services/api/resources";

const dom = new Window({ url: "http://localhost/" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const storage = { getItem: async () => null, setItem: async () => {}, removeItem: async () => {} };
mock.module("@/lib/localforage-storage", () => ({ localForageStorage: storage, localForageStorageForScope: () => storage }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const antd = await import("antd");
const app = { message: { error() {}, warning() {}, info() {}, success() {} }, modal: {} };
mock.module("antd", () => ({ ...antd, App: { useApp: () => app } }));
const router = await import("react-router");
mock.module("react-router", () => ({ ...router, useBlocker: () => ({ state: "unblocked" }) }));
const requests: Array<{ id: string; resolve: (value: RemoteResource) => void; reject: (error: Error) => void }> = [];
const resources = await import("../../src/services/api/resources");
mock.module("@/services/api/resources", () => ({ ...resources, getResource: (id: string) => new Promise<RemoteResource>((resolve, reject) => requests.push({ id, resolve, reject })) }));
const api = await import("../../src/services/api/video-replication");
mock.module("@/services/api/video-replication", () => ({ ...api, getVideoReplicationConfig: async () => ({ maxReferenceSeconds: 120 }), listVideoReplicationProjects: async () => [] }));
let confirmPicker!: (ids: string[], items: AssetLibraryPickerItem[]) => Promise<void>;
mock.module("@/components/assets/asset-library-picker-modal", () => ({
    AssetLibraryPickerModal: (props: { onConfirm: typeof confirmPicker }) => {
        confirmPicker = props.onConfirm;
        return null;
    },
}));
const capability = await import("../../src/lib/model-capabilities");
let budgetProfile = capability.defaultModelCapabilityConfig(undefined, "wan3.0-video");
budgetProfile.video!.references = { ...budgetProfile.video!.references, maxVideos: 1, maxVideoDurationSeconds: 15, maxAudios: 3, maxAudioDurationSeconds: 15 };
budgetProfile.video!.operations.push("reference_to_video");
budgetProfile.video!.generateAudio = { supported: true, default: true };
mock.module("@/lib/model-capabilities", () => ({ ...capability, modelCapabilityConfigFor: () => budgetProfile }));
const configStore = await import("../../src/stores/use-config-store");
let budgetConfig = { ...configStore.defaultConfig, videoModel: "budget::wan" };
mock.module("@/stores/use-config-store", () => ({ ...configStore, useEffectiveConfig: () => budgetConfig, selectableModelsByCapability: () => ["budget::wan"], resolveModelChannel: () => ({ id: "budget", scope: "system" }) }));
const { VOICE_SLOT } = await import("../../src/pages/ecommerce/video/video-kinds");
const { useEcommerceVideo } = await import("../../src/pages/ecommerce/video/use-ecommerce-video");
const { ReferenceVideo, EcommerceVideoComposer } = await import("../../src/pages/ecommerce/video/video-composer");
const { WorkbenchAssetPicker } = await import("../../src/pages/workbench/workbench-asset-picker");
const { useUserStore } = await import("../../src/stores/use-user-store");
useUserStore.setState({ features: { ...useUserStore.getState().features, creditsEnabled: false } });
let state!: EcommerceVideoState;
let selected: PickedWorkbenchAsset[] = [];
function Harness() {
    state = useEcommerceVideo();
    return (
        <>
            <ReferenceVideo state={state} onLibrary={() => {}} />
            <WorkbenchAssetPicker
                open
                accept={["video"]}
                maxCount={1}
                onClose={() => {}}
                onPick={(picked) => {
                    selected = picked;
                    state.pickVideo(picked[0]);
                }}
            />
        </>
    );
}
const host = document.createElement("div");
document.body.append(host);
const root = createRoot(host);
const pick = (id: string, meta: { durationMs?: number; width?: number; height?: number } = {}) => act(async () => state.pickVideo({ resourceId: id, name: id, ...meta }));
const metadata = async (duration: number, width: number, height: number) => {
    const video = host.querySelector(".ecv-video-thumb video")!;
    assert.ok(video, "真实缩略视频已渲染");
    Object.defineProperties(video, { duration: { configurable: true, value: duration }, videoWidth: { configurable: true, value: width }, videoHeight: { configurable: true, value: height } });
    await act(async () => video.dispatchEvent(new dom.Event("loadedmetadata") as unknown as Event));
};
try {
    await act(async () => root.render(<Harness />));
    const item = { id: "library", title: "素材库视频", asset: { id: "library", kind: "video", data: { storageKey: "resource:library", durationMs: 23000, width: 1080, height: 1920 } } } as AssetLibraryPickerItem;
    // 使用真实 picker 的选择解析，验证素材 metadata 没有丢失。
    assert.equal(resources.resourceIdFromStorageKey(item.asset!.data.storageKey), "library");
    await act(async () => confirmPicker([item.id], [item]));
    assert.equal(selected[0].durationMs, 23000);
    assert.equal(state.video!.durationMs, 23000);
    assert.equal(state.clipMs, 23000);
    assert.ok(state.estimatedVideoTasks > 0);
    assert.equal(requests.length, 0, "完整有效的元数据无需补读");
    await metadata(99, 4, 5);
    assert.equal(state.video!.durationMs, 23000, "已知有效值保持稳定");

    await pick("api", { durationMs: Infinity, width: -1, height: NaN });
    assert.equal(state.video!.durationMs, 0);
    assert.equal(requests.at(-1)!.id, "api");
    await act(async () => requests.at(-1)!.resolve({ durationMs: 17000, width: 720, height: 1280 } as RemoteResource));
    assert.equal(state.clipMs, 17000);
    assert.equal(state.video!.width, 720);

    await pick("partial", { width: 1080 });
    await act(async () => requests.at(-1)!.resolve({ durationMs: 0, width: Infinity, height: -1 } as RemoteResource));
    await metadata(12.345, 720, 1920);
    assert.equal(state.clipMs, 12345);
    assert.equal(state.video!.width, 1080);
    assert.equal(state.video!.height, 1920);

    await pick("floating-boundary");
    await metadata(16.000000000000004, 720, 1280);
    assert.equal(state.clipMs, 16000, "浏览器秒数统一取整毫秒，避免浮点尾数跨过分段边界");

    await pick("failure");
    await act(async () => requests.at(-1)!.reject(new Error("read failed")));
    await metadata(18, 640, 360);
    assert.equal(state.clipMs, 18000, "只读 API 失败不阻断浏览器回填");

    await pick("old");
    const oldRequest = requests.at(-1)!;
    const oldMeta = state.setVideoMeta;
    const oldElement = host.querySelector(".ecv-video-thumb video");
    await pick("new");
    assert.notEqual(host.querySelector(".ecv-video-thumb video"), oldElement, "选择更换重建媒体节点");
    await act(async () => {
        oldMeta({ durationMs: 99000, width: 99, height: 99 });
        oldRequest.resolve({ durationMs: 88000 } as RemoteResource);
    });
    assert.equal(state.video!.resourceId, "new");
    assert.equal(state.clipMs, 0, "旧事件及 API 不能覆盖新选择");
    const deletedMeta = state.setVideoMeta;
    const deletedRequest = requests.at(-1)!;
    await act(async () => state.removeVideo());
    await act(async () => {
        deletedMeta({ durationMs: 44000, width: 44, height: 44 });
        deletedRequest.resolve({ durationMs: 33000 } as RemoteResource);
    });
    assert.equal(state.video, null);

    await pick("same");
    const sameRequest = requests.at(-1)!;
    const sameMeta = state.setVideoMeta;
    await act(async () => state.removeVideo());
    await pick("same");
    await act(async () => {
        sameMeta({ durationMs: 55000, width: 55, height: 55 });
        sameRequest.resolve({ durationMs: 66000 } as RemoteResource);
    });
    assert.equal(state.clipMs, 0, "同资源重新选择也隔离旧选择");
    await metadata(Infinity, 0, -1);
    assert.equal(state.clipMs, 0);
    await metadata(130, 1280, 720);
    assert.equal(state.clipMs, 130000, "超限时长保持真实值，交给已有裁剪门禁");

    await pick("budget-12s", { durationMs: 12000, width: 720, height: 1280 });
    await act(async () => {
        state.setAudio("replace");
        state.addPickedImages(VOICE_SLOT, [{ resourceId: "voice-5700ms", name: "5.7s音色" }]);
    });
    assert.equal(state.effectiveAudio, "replace");
    assert.equal(state.uploadedVoices, 1);
    assert.equal(state.estimatedVideoTasks, 1, "独立预算保留 12 秒一段");
    assert.equal(state.compactReference, false, "音频独立计时无需压缩原片");
    assert.equal(state.buildParameters().referenceDurationBudgetMode, "independent");
    budgetProfile = { ...budgetProfile, video: { ...budgetProfile.video!, references: { ...budgetProfile.video!.references, durationBudgetMode: "combined" } } };
    budgetConfig = { ...budgetConfig };
    await act(async () => state.setNotes("合计预算"));
    assert.equal(state.estimatedVideoTasks, 1, "整片复刻不能因音色增加付费任务");
    assert.equal(state.compactReference, true, "合计预算要为音色预留时长并压缩参考片段");
    assert.equal(state.buildParameters().referenceDurationBudgetMode, "combined");
    const legacyProfile = { ...budgetProfile, video: { ...budgetProfile.video!, references: { ...budgetProfile.video!.references } } };
    delete legacyProfile.video!.references.durationBudgetMode;
    budgetProfile = capability.modelCapabilityConfigFor({ channels: [{ id: "wan", models: ["wan3.0-video"], modelCosts: [{ model: "wan3.0-video", capabilityConfig: legacyProfile }] }] }, "wan::wan3.0-video");
    budgetConfig = { ...budgetConfig };
    await act(async () => state.setNotes("旧Wan缺字段预算"));
    assert.equal(state.estimatedVideoTasks, 1, "旧 Wan 配置也遵守整片复刻任务上限");
    assert.equal(state.compactReference, true);
    assert.equal(state.buildParameters().referenceDurationBudgetMode, "combined");

    const { renderToStaticMarkup } = await import("react-dom/server");
    for (const count of [1, 2, 3]) {
        const html = renderToStaticMarkup(<EcommerceVideoComposer state={{ ...state, video: null, missing: "", estimatedVideoTasks: count }} />);
        assert.ok(html.includes(count === 1 ? "预计生成 1 条视频" : `预计分 ${count} 段生成，合成 1 条视频`));
        assert.ok(!html.includes(`预计生成 ${count} 次`));
    }
    console.log("ecommerce video metadata: passed");
} finally {
    await act(async () => root.unmount());
    dom.happyDOM.abort();
}
