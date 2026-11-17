import { afterAll, afterEach, beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost:3000/ecommerce" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    sessionStorage: dom.sessionStorage,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    MutationObserver: dom.MutationObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const React = await import("react");
const { act } = React;
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { apiClient } = await import("../../src/services/api/request");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { useViralVideo } = await import("../../src/pages/ecommerce/video/use-viral-video");
const originalAdapter = apiClient.defaults.adapter;
let root: ReturnType<typeof createRoot>;
let host: HTMLDivElement;
let current: ReturnType<typeof useViralVideo>;
let delayedRead: (() => void) | undefined;
let delayedSave: (() => void) | undefined;
let delayRead = false;
let saveCount = 0;
const draft = (id: string, videoType = "viral") => ({ id, videoType, title: id, status: "draft", storyboardRevision: 3, assets: [], runs: [], outputs: [], parameters: {} });
function Harness({ user }: { user: string }) {
    current = useViralVideo(user);
    return <div data-project={current.project?.id || "new"}>{current.project?.title}</div>;
}
async function tick() {
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
}
async function settle(check: () => boolean) {
    for (let i = 0; i < 30 && !check(); i++) await tick();
    expect(check()).toBe(true);
}
async function mount(user: string) {
    setActiveUserScope(user);
    await act(async () => {
        root.render(
            <App>
                <Harness key={user} user={user} />
            </App>,
        );
    });
}
beforeEach(() => {
    delayRead = false;
    saveCount = 0;
    delayedRead = delayedSave = undefined;
    dom.localStorage.clear();
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    apiClient.defaults.adapter = async (config) => {
        let data: unknown;
        if (config.url === "/video-replication/config") data = { videoModels: [], disabledKinds: [] };
        else if (config.url === "/video-replication/projects") data = { projects: [draft("a"), draft("b"), draft("replace", "replace")] };
        else if (config.method === "patch") {
            saveCount++;
            await new Promise<void>((resolve) => {
                delayedSave = resolve;
            });
            data = { ...draft("a"), title: "saved-a", storyboardRevision: 4 };
        } else {
            if (delayRead && config.url?.endsWith("/a"))
                await new Promise<void>((resolve) => {
                    delayedRead = resolve;
                });
            data = draft(config.url?.split("/").at(-1) || "");
        }
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data, msg: "ok" } };
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    apiClient.defaults.adapter = originalAdapter;
});
afterAll(async () => {
    await dom.happyDOM.close();
});

test("恢复当前账号爆款项目，历史列表不混入替换项目", async () => {
    dom.localStorage.setItem("yingce:viral-project:user:owner", "a");
    await mount("owner");
    await settle(() => !current.loading);
    expect(current.project?.id).toBe("a");
    expect(current.projects.map((item) => item.id)).toEqual(["a", "b"]);
});

test("初始化的旧恢复响应不能覆盖用户刚新建的策划", async () => {
    delayRead = true;
    dom.localStorage.setItem("yingce:viral-project:user:owner", "a");
    await mount("owner");
    await settle(() => Boolean(delayedRead));
    await act(async () => current.newProject());
    delayedRead!();
    await settle(() => !current.loading);
    expect(current.project).toBeNull();
    expect(dom.localStorage.getItem("yingce:viral-project:user:owner")).toBeNull();
});

test("并发保存只有一次请求，账号切换后旧响应不能覆盖新账号", async () => {
    dom.localStorage.setItem("yingce:viral-project:user:owner", "a");
    dom.localStorage.setItem("yingce:viral-project:user:other", "b");
    await mount("owner");
    await settle(() => !current.loading);
    let first: ReturnType<typeof current.save>;
    let second: ReturnType<typeof current.save>;
    await act(async () => {
        first = current.save({ title: "one" });
        second = current.save({ title: "two" });
    });
    await settle(() => Boolean(delayedSave));
    expect(saveCount).toBe(1);
    expect(await second!).toBeUndefined();
    await mount("other");
    await settle(() => !current.loading);
    delayedSave!();
    await act(async () => {
        await first!;
    });
    expect(current.project?.id).toBe("b");
    expect(current.project?.title).toBe("b");
    expect(dom.localStorage.getItem("yingce:viral-project:user:other")).toBe("b");
});
