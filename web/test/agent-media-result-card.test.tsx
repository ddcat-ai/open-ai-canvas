import { afterAll, beforeAll, describe, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { CloudAgentChatMessage } from "../src/components/canvas/canvas-cloud-agent-chat-ui";
import { buildAgentFeedSegments } from "../src/lib/canvas/agent-operation-feed";
import { applyAgentEvent } from "../src/lib/canvas/cloud-agent-events";
import { agentMediaBatchResultTitle, agentMediaBatchWithResults } from "../src/lib/canvas/cloud-agent-media-batch";
import { buildAgentMediaResults, sameAgentMediaResults, type AgentMediaResult } from "../src/lib/canvas/cloud-agent-media-results";
import type { AgentEvent } from "../src/services/api/agent";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

// 卡内播放只验证「点哪条、什么时候挂载、把哪个节点交给播放模块」。可播放地址怎么解析属于画布节点的
// 媒体渲染，那整块模块有专门的用例；这里只桩结果卡专用的播放叶子模块——它没有别的测试在用，
// 也不会把节点媒体模块带进本文件（同进程里排在后面的测试会拿到在这里初始化过的模块状态）。
const playbackRequests: string[] = [];
let videoElement: typeof import("react").createElement;
mock.module("../src/components/canvas/canvas-agent-result-video", () => ({
    AgentMediaResultVideo: ({ node, poster }: { node: Pick<CanvasNodeData, "id">; poster: string }) => {
        playbackRequests.push(`${node.id}:${poster}`);
        return videoElement("video", { src: `mock://${node.id}.mp4`, poster });
    },
}));

// DOM 全局变量在 beforeAll 里装、afterAll 里拆，依赖它的模块也在装好之后才加载，不放在模块顶层：
// 按用例名过滤时，文件里没有命中的用例就不执行钩子，顶层装上的 DOM 会留在共享进程里，
// 后面的文件第一次加载 @vidstack/react、file-saver 这类按 window 判断运行环境的依赖时就会出错。
let dom: Window;
let originals: Map<string, PropertyDescriptor | undefined>;
let act: typeof import("react").act;
let createRoot: typeof import("react-dom/client").createRoot;
let AgentMediaResultCard: typeof import("../src/components/canvas/canvas-agent-media-result-card").AgentMediaResultCard;
beforeAll(async () => {
    dom = new Window({ url: "http://localhost/" });
    // These interaction tests do not need native animations from Happy DOM.
    Object.defineProperty(dom.HTMLElement.prototype, "animate", { configurable: true, value: undefined });
    originals = new Map();
    for (const [key, value] of Object.entries({
        window: dom,
        document: dom.document,
        navigator: dom.navigator,
        HTMLElement: dom.HTMLElement,
        Element: dom.Element,
        Node: dom.Node,
        SVGElement: dom.SVGElement,
        getComputedStyle: dom.getComputedStyle.bind(dom),
        IS_REACT_ACT_ENVIRONMENT: true,
    })) {
        originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
        Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    }
    ({ act, createElement: videoElement } = await import("react"));
    ({ createRoot } = await import("react-dom/client"));
    ({ AgentMediaResultCard } = await import("../src/components/canvas/canvas-agent-media-result-card"));
});
afterAll(async () => {
    await dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

const event = (seq: number, type: string, payload: AgentEvent["payload"]): AgentEvent => ({ eventId: `run-1:${seq}`, runId: "run-1", seq, type, payload, createdAt: "2026-12-13T00:00:00Z" });
const toolStep = (seq: number, callId: string) => event(seq, "tool_completed", { callId, toolName: "model_list", text: "已获取可用模型" });
const progress = (seq: number, batchId: string, mode: string, phase: string, items: Array<[nodeId: string, status: string]>) =>
    event(seq, "media_batch_progress", {
        batchId,
        mode,
        phase,
        concurrency: 2,
        total: items.length,
        items: items.map(([nodeId, status], index) => ({ index, nodeId, title: `${nodeId} ${mode}`, status })),
    });

function reduceEvents(events: AgentEvent[]): CloudAgentChatMessage[] {
    let messages: CloudAgentChatMessage[] = [];
    for (const item of events) {
        applyAgentEvent(
            item,
            (update) => {
                messages = typeof update === "function" ? update(messages) : update;
            },
            () => {},
            () => {},
        );
    }
    return messages;
}

const node = (id: string, type: CanvasNodeType, extra: Partial<CanvasNodeData> = {}): CanvasNodeData => ({ id, type, title: "", position: { x: 0, y: 0 }, width: 1920, height: 1080, ...extra });
const videoNode = (id: string) =>
    node(id, CanvasNodeType.Video, {
        title: `${id}.mp4`,
        metadata: { content: `https://cdn.example.com/${id}.mp4`, videoPreview: { content: `https://cdn.example.com/${id}-cover.jpg` } },
    });

// 试跑阶段一条都没成功：批次消息仍是纯载体。
const queued = [event(1, "assistant_message", { messageId: "intro", text: "开始批量生成 3 条视频" }), toolStep(2, "call-1"), progress(3, "batch-1", "video", "canary", [["v1", "submitted"]]), toolStep(4, "call-2")];
// 两条成功后：批次消息在它发生的位置升格为结果卡，并把前后两步操作隔开。
const running = [
    ...queued.slice(0, 2),
    progress(3, "batch-1", "video", "running", [
        ["v1", "succeeded"],
        ["v2", "succeeded"],
        ["v3", "submitted"],
    ]),
    queued[3],
];
const nodes = [videoNode("v1"), videoNode("v2")];
const runningResults = () => buildAgentMediaResults(reduceEvents(running), nodes);

const singleImage = (): AgentMediaResult =>
    buildAgentMediaResults(
        reduceEvents([
            progress(1, "batch-image", "image", "done", [
                ["i1", "succeeded"],
                ["gone", "succeeded"],
            ]),
        ]),
        [node("i1", CanvasNodeType.Image, { metadata: { content: "https://cdn.example.com/i1.png" } })],
    )[0];

describe("批量生成结果卡的数据", () => {
    test("没有成功条目的批次仍是纯载体，有成功条目才升格为时间线里的结果段", () => {
        const kinds = (events: AgentEvent[]) => buildAgentFeedSegments(reduceEvents(events)).map((segment) => segment.kind);
        expect(kinds(queued)).toEqual(["message", "activity"]);
        expect(kinds(running)).toEqual(["message", "activity", "media", "activity"]);
    });

    test("只收已成功的条目，标题按成功数量写", () => {
        const message = reduceEvents(running).find((item) => item.mediaBatch)!;
        expect(agentMediaBatchWithResults(message.mediaBatch)).toBe(message.mediaBatch);
        expect(agentMediaBatchWithResults(reduceEvents(queued).find((item) => item.mediaBatch)?.mediaBatch)).toBeNull();
        expect(agentMediaBatchWithResults({ batchId: "x", items: [null, "succeeded"] })).toBeNull();
        expect(agentMediaBatchWithResults("media-batch")).toBeNull();
        expect(agentMediaBatchResultTitle(message.mediaBatch!)).toBe("视频已生成 ×2");
        expect(agentMediaBatchResultTitle({ ...message.mediaBatch!, mode: "image" })).toBe("图片已生成 ×2");
        expect(agentMediaBatchResultTitle({ ...message.mediaBatch!, mode: "" })).toBe("媒体已生成 ×2");
        expect(runningResults()).toMatchObject([{ id: message.id, title: "视频已生成 ×2", items: [{ nodeId: "v1" }, { nodeId: "v2" }] }]);
        expect(buildAgentMediaResults(reduceEvents(queued), nodes)).toEqual([]);
    });

    test("封面、比例和类型取自画布节点；只有视频持有节点", () => {
        const items = runningResults()[0].items;
        expect(items[0]).toMatchObject({ title: "v1.mp4", kind: "video", coverUrl: "https://cdn.example.com/v1-cover.jpg", aspectRatio: 16 / 9, node: { id: "v1" } });
        // v3 还在生成中，不算结果；节点不在当前画布上时沿用批次里的标题，类型按批次兜底，没有封面也不能播放。
        const [orphan] = buildAgentMediaResults(reduceEvents(running), [])[0].items;
        expect(orphan).toEqual({ nodeId: "v1", title: "v1 video", kind: "video", coverUrl: "" });
    });

    test("图片取内容做封面并优先用原始尺寸，比例限制在 9:16 到 21:9 之间", () => {
        const images = buildAgentMediaResults(
            reduceEvents([
                progress(1, "batch-image", "image", "done", [
                    ["i1", "succeeded"],
                    ["i2", "succeeded"],
                    ["a1", "succeeded"],
                ]),
            ]),
            [
                node("i1", CanvasNodeType.Image, { metadata: { content: "https://cdn.example.com/i1.png", naturalWidth: 4000, naturalHeight: 1000 } }),
                node("i2", CanvasNodeType.Image, { metadata: { content: "https://cdn.example.com/i2.png", previewContent: "https://cdn.example.com/i2-preview.png" } }),
                node("a1", CanvasNodeType.Audio, { title: "旁白", metadata: { content: "https://cdn.example.com/a1.mp3" } }),
            ],
        )[0].items;
        expect(images[0]).toMatchObject({ title: "i1 image", kind: "image", coverUrl: "https://cdn.example.com/i1.png", aspectRatio: 21 / 9 });
        expect(images[0].node).toBeUndefined();
        expect(images[1]).toMatchObject({ coverUrl: "https://cdn.example.com/i2-preview.png", aspectRatio: 16 / 9 });
        // 音频没有封面；它的地址不能被当成图片挂上去。
        expect(images[2]).toMatchObject({ title: "旁白", kind: "audio", coverUrl: "" });
    });

    test("拖动只换节点对象不换内容时沿用上一份，内容变了才算新结果", () => {
        const messages = reduceEvents(running);
        const before = buildAgentMediaResults(messages, nodes);
        const dragged = nodes.map((item) => ({ ...item, position: { x: 40, y: 80 } }));
        expect(sameAgentMediaResults(before, buildAgentMediaResults(messages, dragged))).toBe(true);
        const regenerated = [{ ...nodes[0], metadata: { ...nodes[0].metadata, content: "https://cdn.example.com/v1-v2.mp4" } }, ...nodes.slice(1)];
        expect(sameAgentMediaResults(before, buildAgentMediaResults(messages, regenerated))).toBe(false);
        // 阶段切换事件带全部条目：又一条成功，结果变多，同样是新结果。
        const more = reduceEvents([
            ...running,
            progress(5, "batch-1", "video", "done", [
                ["v1", "succeeded"],
                ["v2", "succeeded"],
                ["v3", "succeeded"],
            ]),
        ]);
        expect(buildAgentMediaResults(more, nodes)[0]).toMatchObject({ title: "视频已生成 ×3", items: [{ nodeId: "v1" }, { nodeId: "v2" }, { nodeId: "v3" }] });
        expect(sameAgentMediaResults(before, buildAgentMediaResults(more, nodes))).toBe(false);
    });
});

async function cardFixture(initial: AgentMediaResult) {
    const host = document.createElement("div");
    document.body.append(host);
    const errors: unknown[] = [];
    const focused: string[] = [];
    const root = createRoot(host, { onUncaughtError: (error) => errors.push(error) });
    // 传 null 表示面板没有接入定位（例如面板开在画布之外）。
    const render = (result: AgentMediaResult, onFocusNode: ((nodeId: string) => void) | null = (nodeId) => focused.push(nodeId)) => act(async () => root.render(<AgentMediaResultCard result={result} onFocusNode={onFocusNode ?? undefined} />));
    const dispose = async () => {
        await act(async () => root.unmount());
        host.remove();
    };
    try {
        await render(initial);
        return { host, errors, focused, render, dispose };
    } catch (error) {
        await dispose();
        throw error;
    }
}

describe("批量生成结果卡", () => {
    const header = (host: HTMLElement) => host.querySelector<HTMLButtonElement>(".agent-activity-row")!;
    const tiles = (host: HTMLElement) => Array.from(host.querySelectorAll<HTMLElement>(".agent-media-result-tile"));
    const openButtons = (host: HTMLElement) => Array.from(host.querySelectorAll<HTMLButtonElement>(".agent-media-result-open"));
    const locateButtons = (host: HTMLElement) => Array.from(host.querySelectorAll<HTMLButtonElement>(".agent-media-result-locate"));
    const video = (host: HTMLElement) => host.querySelector<HTMLVideoElement>("video");
    // 点播放后等按需加载的播放模块挂载。
    const play = async (host: HTMLElement, index: number) => {
        await act(async () => openButtons(host)[index].click());
        await act(async () => {});
    };

    test("结果卡不把画布节点的媒体渲染带进 Agent 面板的首屏依赖", async () => {
        const { readFileSync } = await import("node:fs");
        const source = (file: string) => readFileSync(new URL(`../src/components/canvas/${file}`, import.meta.url), "utf8");
        for (const file of ["canvas-agent-media-result-card.tsx", "canvas-cloud-agent-panel-parts.tsx"]) {
            expect(source(file)).not.toMatch(/from\s+"(@\/components\/canvas\/)?canvas-node-media-content"/);
        }
        expect(source("canvas-agent-result-video.tsx")).toContain('from "@/components/canvas/canvas-node-media-content"');
    });

    test("收起时是一叠封面，层数和角标写明还有几张", async () => {
        const fixture = await cardFixture(runningResults()[0]);
        try {
            expect(header(fixture.host).textContent).toContain("视频已生成 ×2");
            expect(fixture.host.querySelector(".agent-media-result-more")?.textContent).toBe("+1");
            expect(fixture.host.querySelectorAll(".agent-media-result-deck-layer")).toHaveLength(1);
            expect(fixture.host.querySelector(".agent-media-result-deck img")?.getAttribute("src")).toBe("https://cdn.example.com/v1-cover.jpg");
            expect(header(fixture.host).getAttribute("aria-expanded")).toBe("false");
            expect(tiles(fixture.host)).toHaveLength(0);
            expect(fixture.errors).toEqual([]);
        } finally {
            await fixture.dispose();
        }
    });

    test("点封面也能展开；展开成网格，视频整块是播放，定位是独立按钮", async () => {
        const fixture = await cardFixture(runningResults()[0]);
        try {
            await act(async () => fixture.host.querySelector<HTMLButtonElement>(".agent-media-result-deck")!.click());
            expect(header(fixture.host).getAttribute("aria-expanded")).toBe("true");
            expect(fixture.host.querySelector(".agent-media-result-deck")).toBeNull();
            expect(tiles(fixture.host)).toHaveLength(2);
            expect(openButtons(fixture.host).map((button) => button.getAttribute("aria-label"))).toEqual(["播放：v1.mp4", "播放：v2.mp4"]);
            expect(locateButtons(fixture.host).map((button) => button.getAttribute("aria-label"))).toEqual(["在画布中定位：v1.mp4", "在画布中定位：v2.mp4"]);
            expect(video(fixture.host)).toBeNull();
        } finally {
            await fixture.dispose();
        }
    });

    test("视频点一下在卡内播放，同一时间只播一条，再点一次回到封面", async () => {
        const fixture = await cardFixture(runningResults()[0]);
        try {
            await act(async () => header(fixture.host).click());
            await play(fixture.host, 0);
            // 播放模块拿到的是这一条的节点和封面；视频元素本身的属性在侧栏真实 DOM 用例里验证。
            expect(video(fixture.host)?.outerHTML).toBe('<video src="mock://v1.mp4" poster="https://cdn.example.com/v1-cover.jpg"></video>');
            expect(openButtons(fixture.host).map((button) => button.getAttribute("aria-label"))).toEqual(["暂停：v1.mp4", "播放：v2.mp4"]);

            await play(fixture.host, 1);
            expect(fixture.host.querySelectorAll("video")).toHaveLength(1);
            expect(video(fixture.host)?.getAttribute("src")).toBe("mock://v2.mp4");

            await act(async () => openButtons(fixture.host)[1].click());
            expect(video(fixture.host)).toBeNull();
            expect(playbackRequests).toEqual([`v1:https://cdn.example.com/v1-cover.jpg`, `v2:https://cdn.example.com/v2-cover.jpg`]);
            expect(fixture.errors).toEqual([]);
        } finally {
            await fixture.dispose();
        }
    });

    test("定位按钮回到画布节点；收起后网格和视频一起卸载", async () => {
        const fixture = await cardFixture(runningResults()[0]);
        try {
            await act(async () => header(fixture.host).click());
            await act(async () => openButtons(fixture.host)[1].click());
            await act(async () => locateButtons(fixture.host)[1].click());
            expect(fixture.focused).toEqual(["v2"]);
            await act(async () => header(fixture.host).click());
            expect(header(fixture.host).getAttribute("aria-expanded")).toBe("false");
            expect(tiles(fixture.host)).toHaveLength(0);
            expect(video(fixture.host)).toBeNull();
        } finally {
            await fixture.dispose();
        }
    });

    test("生成期间保持展开，新成功的条目直接加进网格", async () => {
        const first = buildAgentMediaResults(
            reduceEvents([
                ...running.slice(0, 2),
                progress(3, "batch-1", "video", "running", [
                    ["v1", "succeeded"],
                    ["v2", "submitted"],
                    ["v3", "pending"],
                ]),
            ]),
            nodes,
        )[0];
        const fixture = await cardFixture(first);
        try {
            expect(fixture.host.querySelector(".agent-media-result-more")).toBeNull();
            await act(async () => header(fixture.host).click());
            expect(tiles(fixture.host)).toHaveLength(1);
            await fixture.render(runningResults()[0]);
            expect(header(fixture.host).getAttribute("aria-expanded")).toBe("true");
            expect(tiles(fixture.host)).toHaveLength(2);
            expect(fixture.errors).toEqual([]);
        } finally {
            await fixture.dispose();
        }
    });

    test("图片本身就是结果：整块点下去直接定位，没有单独的播放和定位按钮", async () => {
        const fixture = await cardFixture(singleImage());
        try {
            await act(async () => header(fixture.host).click());
            expect(fixture.host.querySelector(".agent-media-result-tile img")?.getAttribute("src")).toBe("https://cdn.example.com/i1.png");
            expect(openButtons(fixture.host).map((button) => button.getAttribute("aria-label"))).toEqual(["在画布中定位：i1 image", "在画布中定位：gone image"]);
            await act(async () => openButtons(fixture.host)[1].click());
            expect(fixture.focused).toEqual(["gone"]);
            expect(video(fixture.host)).toBeNull();
            expect(locateButtons(fixture.host)).toHaveLength(0);
        } finally {
            await fixture.dispose();
        }
    });

    test("面板没有接入定位时：图片不可点，视频仍能在卡内播放，定位按钮禁用", async () => {
        const fixture = await cardFixture(runningResults()[0]);
        try {
            await fixture.render(runningResults()[0], null);
            await act(async () => header(fixture.host).click());
            expect(openButtons(fixture.host).every((button) => !button.disabled)).toBe(true);
            expect(locateButtons(fixture.host).every((button) => button.disabled)).toBe(true);
            await act(async () => locateButtons(fixture.host)[0].click());
            await play(fixture.host, 0);
            expect(video(fixture.host)?.getAttribute("src")).toBe("mock://v1.mp4");
            expect(fixture.focused).toEqual([]);

            await fixture.render(singleImage(), null);
            expect(openButtons(fixture.host).every((button) => button.disabled)).toBe(true);
        } finally {
            await fixture.dispose();
        }
    });
});
