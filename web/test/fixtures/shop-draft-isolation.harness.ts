import { afterAll, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import { setActiveUserScope } from "../../src/lib/user-scope";
import * as resources from "../../src/services/api/resources";
import type { ChatDraft } from "../../src/pages/shop/shop-edits";
import { commerceDraftKey, imageWorkspace, videoWorkspace } from "../../src/lib/commerce-workspace";
import { loadWorkspaceVideoDraft, saveVideoDraft, type VideoDraft } from "../../src/pages/ecommerce/video/video-draft";

const storage = { config() {}, createInstance: (): unknown => storage, getItem: async () => null, setItem: async (_key: string, value: unknown) => value, removeItem: async () => undefined };
mock.module("localforage", () => ({ default: storage }));
const { addChatFiles, addChatResources, removeChatRef, updateChatDraft } = await import("../../src/pages/shop/shop-edits");
const { addTryOnFiles, addTryOnResources, readTryOnDraft, removeTryOnImage, switchTryOnFunction, updateTryOnDraft } = await import("../../src/pages/ecommerce/tryon/tryon-runtime");
const { loadTryOnDraft } = await import("../../src/pages/ecommerce/tryon/tryon-store");

const dom = new Window({ url: "http://localhost/" });
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
let owner = "";
let canvas = "";
let otherCanvas = "";
let serial = 0;
const upload = spyOn(resources, "uploadResourceFile");
function chat(key: string) {
    let result!: ChatDraft;
    updateChatDraft((draft) => {
        result = draft;
        return draft;
    }, key);
    return result;
}
beforeEach(() => {
    owner = `draft-owner-${++serial}`;
    canvas = JSON.stringify([owner, "canvas", "one"]);
    otherCanvas = JSON.stringify([owner, "canvas", "two"]);
    setActiveUserScope(owner);
    upload.mockReset();
});
afterAll(() => {
    upload.mockRestore();
    dom.happyDOM.abort();
});

test("首页、生图、视频、剧本和画布的参考素材互不覆盖", () => {
    const workspaces = ["home", "image", "script", "video", "canvas:one", "canvas:two"];
    for (const workspace of workspaces) {
        const key = commerceDraftKey(owner, workspace);
        updateChatDraft((draft) => ({ ...draft, text: workspace }), key);
        addChatResources([{ resourceId: workspace }], key);
        updateTryOnDraft(owner, (draft) => ({ ...draft, notes: workspace }), key);
    }
    expect(new Set(workspaces.map(w => commerceDraftKey(owner, w))).size).toBe(workspaces.length);
    for (const workspace of workspaces) {
        const key = commerceDraftKey(owner, workspace);
        expect(chat(key).text).toBe(workspace);
        expect(chat(key).refs.map(r => r.resourceId)).toEqual([workspace]);
        expect(readTryOnDraft(owner, key).notes).toBe(workspace);
    }
});

test("旧视频草稿只恢复到其所属入口，独立草稿优先", () => {
    const legacy = { feature: "viral", notes: "旧剧本", images: [] } as unknown as VideoDraft;
    saveVideoDraft(owner, legacy);
    expect(loadWorkspaceVideoDraft(owner, "home")).toBeNull();
    expect(loadWorkspaceVideoDraft(owner, "video")).toBeNull();
    expect(loadWorkspaceVideoDraft(owner, "canvas:one:node")).toBeNull();
    expect(loadWorkspaceVideoDraft(owner, "script")?.notes).toBe("旧剧本");
    for (const workspace of ["home", "script", "video", "canvas:one:node"]) {
        saveVideoDraft(`${owner}:${workspace}`, { ...legacy, notes: workspace });
    }
    for (const workspace of ["home", "script", "video", "canvas:one:node"]) {
        expect(loadWorkspaceVideoDraft(owner, workspace)?.notes).toBe(workspace);
    }
});

test("记录与生成结果按来源归属，旧记录只归入一个入口", () => {
    expect(imageWorkspace({})).toBe("image");
    expect(imageWorkspace({ workspace: "home" })).toBe("home");
    expect(imageWorkspace({ workspace: "image", canvasProjectId: "one" })).toBe("canvas:one");
    expect(videoWorkspace({ parameters: { viralSource: "script-id" } })).toBe("script");
    expect(videoWorkspace({ parameters: {} })).toBe("video");
    expect(videoWorkspace({ parameters: { workspace: "home", viralSource: "script-id" } })).toBe("home");
});

test("首页和两个画布分别保留提示词与参考图，移除不影响其他页面", () => {
    for (const [key, text] of [
        [owner, "home"],
        [canvas, "canvas"],
        [otherCanvas, "other"],
    ]) {
        updateChatDraft((draft) => ({ ...draft, text }), key);
        addChatResources([{ resourceId: text }], key);
    }
    removeChatRef(chat(canvas).refs[0].id, canvas);
    expect(chat(owner).refs.map((r) => r.resourceId)).toEqual(["home"]);
    expect(chat(canvas)).toMatchObject({ text: "canvas", refs: [] });
    expect(chat(otherCanvas).refs.map((r) => r.resourceId)).toEqual(["other"]);
    expect(JSON.parse(dom.localStorage.getItem(`shop-chat-draft:${owner}`)!)).toMatchObject({ text: "home" });
});

test("画布上传中回首页，完成回调仍写入原画布", async () => {
    let finish!: (value: any) => void;
    upload.mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    const pending = addChatFiles([new File(["image"], "ref.png", { type: "image/png" })], canvas);
    addChatResources([{ resourceId: "home" }], owner);
    finish({ id: "uploaded" });
    await pending;
    expect(chat(canvas).refs.map((r) => r.resourceId)).toEqual(["uploaded"]);
    expect(chat(owner).refs.map((r) => r.resourceId)).toEqual(["home"]);
    expect(chat(otherCanvas).refs).toEqual([]);
});

test("换装素材、功能和持久化按画布隔离", () => {
    for (const key of [owner, canvas, otherCanvas]) {
        updateTryOnDraft(owner, (d) => ({ ...d, notes: key }), key);
        addTryOnResources(owner, "garment", [{ resourceId: key, name: key }], key);
    }
    const home = readTryOnDraft(owner);
    switchTryOnFunction(owner, "pose", canvas);
    const ref = readTryOnDraft(owner, otherCanvas).images.outfit![0];
    removeTryOnImage(owner, ref.id, otherCanvas);
    expect(readTryOnDraft(owner)).toEqual(home);
    expect(readTryOnDraft(owner, canvas).fn).toBe("pose");
    expect(readTryOnDraft(owner, otherCanvas).images.outfit).toEqual([]);
    expect(loadTryOnDraft(owner).notes).toBe(owner);
    expect(loadTryOnDraft(canvas).notes).toBe(canvas);
});

test("换装异步上传只补全原画布的素材", async () => {
    let finish!: (value: any) => void;
    upload.mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    await addTryOnFiles(owner, "garment", [new File(["image"], "ref.png", { type: "image/png" })], canvas);
    addTryOnResources(owner, "garment", [{ resourceId: "home", name: "home" }]);
    finish({ id: "uploaded" });
    await Promise.resolve();
    expect(readTryOnDraft(owner, canvas).images.outfit?.[0].resourceId).toBe("uploaded");
    expect(readTryOnDraft(owner).images.outfit?.[0].resourceId).toBe("home");
    expect(readTryOnDraft(owner, otherCanvas).images.outfit || []).toEqual([]);
});

test("上传后切换账号不会将旧账号素材写入新账号", async () => {
    let finish!: (value: any) => void;
    upload.mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    const pending = addChatFiles([new File(["image"], "ref.png", { type: "image/png" })], canvas);
    setActiveUserScope("another-owner");
    finish({ id: "old-owner-resource" });
    await pending;
    expect(chat("another-owner").refs).toEqual([]);
    expect(chat(canvas).refs[0].resourceId).toBe("");
});
