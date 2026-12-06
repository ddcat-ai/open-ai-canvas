import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaEpisodeDetail, DramaModelChoice, DramaSegment, DramaSettings } from "../../src/services/api/drama";

const dom = new Window({ url: "http://localhost/projects/p1/e/ep1?segment=0" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    PointerEvent: (dom as { PointerEvent?: unknown }).PointerEvent ?? dom.MouseEvent,
    ResizeObserver: class {
        observe() {}
        unobserve() {}
        disconnect() {}
    },
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const api = await import("../../src/services/api/drama");
const resources = await import("../../src/services/api/resources");
const { SegmentDialog, ShotEditor } = await import("../../src/pages/projects/studio/segment-dialog");
const { StudioSegmentFocus } = await import("../../src/pages/projects/studio/segment-focus");
const { Storyboard } = await import("../../src/pages/projects/studio/storyboard");
const { PipelineBoard } = await import("../../src/pages/projects/studio/pipeline-board");
const { StudioInspector } = await import("../../src/pages/projects/studio/studio-inspector");
const { FinalView } = await import("../../src/pages/projects/studio/final-view");
const cutMedia = await import("../../src/services/drama-cut-media");
const mediaMetadata = await import("../../src/lib/media-metadata");
type CutRenderer = typeof import("../../src/services/drama-cut-render").renderEpisodeCut;
const renderCut = mock<CutRenderer>(async () => ({ blob: new Blob(["mp4"], { type: "video/mp4" }), durationMs: 2800 }));
mock.module("@/services/drama-cut-render", () => ({ renderEpisodeCut: renderCut }));

const generation = await import("../../src/services/api/generation-task");
const { createModelChannel, modelOptionName, useConfigStore } = await import("../../src/stores/use-config-store");

const { http } = await import("../../src/services/api/request");

const { serializeEditableValue } = await import("../../src/components/canvas/canvas-mention-editable");

function request(seconds: number, resolution: string) {
    return {
        operation: "reference_to_video" as const,
        seconds,
        maxVideoSeconds: 15,
        aspectRatio: "9:16",
        resolution,
        generateAudio: true,
        firstFramePending: false,
        references: [] as DramaSegment["request"]["references"],
        referenceCapacity: 5,
        modelMaxImages: 5,
        header: "",
    };
}

function segment(index: number, label: string, seconds: number, resolution: string): DramaSegment {
    const model: DramaModelChoice = { modelKey: label, logicalModelId: label, label };
    return {
        id: `seg-${index}`,
        revision: 1,
        index,
        title: `场景${index + 1}`,
        shotIds: [],
        durationMs: seconds * 1000,
        videoPrompt: `第${index + 1}段提示词正文`,
        generated: `第${index + 1}段提示词正文`,
        custom: false,
        promptStatus: "ready",
        videoStatus: "ready",
        videoResourceId: `video-${index}`,
        videoSeconds: seconds,
        videoModel: model,
        referenceMode: "auto",
        audioReferenceMode: "auto",
        request: request(seconds, resolution),
    };
}

const detail: DramaEpisodeDetail = {
    episode: {
        id: "ep1",
        projectId: "p1",
        number: 12,
        title: "第十二集",
        synopsis: "",
        hook: "",
        cliffhanger: "",
        chapterIdsJson: "[]",
        sourceFormat: "novel",
        stage: "video",
        error: "",
        shotCount: 0,
        durationMs: 30000,
        approved: false,
        finalStale: false,
        subtitleSrt: "",
        revision: 1,
    },
    shots: [],
    segments: [segment(0, "minimax-h3-1080p", 9.8, ""), segment(1, "wb-seedance-2-fast", 10, "720P"), segment(2, "wb-seedance-2-fast", 10, "720P"), segment(3, "wb-seedance-2-fast", 10, "720P")],
    chapters: [],
    jobs: [],
};

function Host({
    onSavePrompt = async () => {},
    promptModel,
    busy = false,
    episodeDetail = detail,
}: {
    onSavePrompt?: (segment: DramaSegment, override: string) => Promise<unknown>;
    promptModel?: DramaModelChoice;
    busy?: boolean;
    episodeDetail?: DramaEpisodeDetail;
}) {
    const [index, setIndex] = useState(0);
    return (
        <SegmentDialog
            detail={episodeDetail}
            segmentIndex={index}
            castById={new Map()}
            aspectRatio="9:16"
            busy={busy}
            writing={false}
            reprocessing={false}
            defaultVideoModel={{ modelKey: "wb-seedance-2-fast", label: "wb-seedance-2-fast" }}
            promptModel={promptModel}
            videoResolution="720P"
            onClose={() => {}}
            onNavigate={(next) => setIndex(next)}
            onPatchShot={() => {}}
            onSavePrompt={onSavePrompt}
            onSaveReferences={async () => {}}
            onWritePrompt={() => {}}
            onGenerate={() => {}}
            onReprocess={() => {}}
            onOpenCast={() => {}}
            onOpenAssets={() => {}}
            onOpenCanvas={() => {}}
            canvasOpening={false}
        />
    );
}

let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let client: InstanceType<typeof QueryClient>;

beforeEach(() => {
    renderCut.mockClear();
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    spyOn(resources, "getResourceAccess").mockRejectedValue(new Error("No remote media in this fixture"));
    spyOn(api, "listDramaTakes").mockResolvedValue({ takes: [] });
    spyOn(api, "getDramaModels").mockResolvedValue({ options: { video: [], image: [], text: [] }, unavailable: {} } as never);
});

afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    client.clear();
    mock.restore();
});

afterAll(() => {
    for (const [key, descriptor] of globals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

function toolbars() {
    return [...document.querySelectorAll('[aria-label="生成设置"]')];
}

test("普通附图用资产名显示，编辑器只对正文里实际出现的编号提示改写", async () => {
    const base = detail.segments[0];
    const render = (videoPrompt: string) => {
        const current: DramaSegment = {
            ...base,
            videoPrompt,
            request: { ...base.request, referenceAttachmentsOnly: true, header: "随附参考图：雨衣造型", references: [{ castId: "cast-1", label: "参考图1", name: "雨衣造型", kind: "character", sent: true }] },
        };
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <Host episodeDetail={{ ...detail, segments: [current] }} />
                </App>
            </QueryClientProvider>,
        );
    };
    await act(async () => render("雨衣造型的林夏抬起手电。"));
    const editor = document.querySelector('section[aria-label="完整视频提示词"]')!;
    expect(editor.textContent).toContain("雨衣造型");
    expect(editor.textContent).not.toContain("参考图1");
    expect(editor.textContent).not.toContain("正文还没有引用");
    expect(editor.querySelector('[role="alert"]')).toBeNull();
    await act(async () => render("@参考图 1抬起手电。"));
    expect(editor.querySelector('[role="alert"]')?.textContent).toContain("参考图1 改为对应的人物、造型或素材名称");
});

test("流水线润色按制作设置选择文本模型，空覆盖继承默认，显式覆盖优先", async () => {
    const previous = useConfigStore.getState().config;
    const names = ["default-text", "prompt-text"];
    const channel = createModelChannel({ id: "rewrite-channel", scope: "system", models: names, modelCosts: names.map((model) => ({ model, capability: "text", billingMode: "fixed_request", unitPriceMicrocredits: 0 })) });
    const choice = (modelKey: string) => ({ channelId: channel.id, modelKey });
    const source = detail.segments[0];
    const episode = { ...detail, segments: [source], shots: [shotForSegment(source)] };
    const upstream = spyOn(generation, "runBackendGenerationTask").mockResolvedValue({ text: "近景，人物推门。" });
    const save = mock(async () => {});
    useConfigStore.setState({ config: { ...previous, channels: [channel] } });
    try {
        for (const [promptText, expected] of [
            [{}, names[0]],
            [choice(names[1]), names[1]],
        ] as const) {
            await act(async () =>
                root.render(
                    <QueryClientProvider client={client}>
                        <App>
                            <StudioSegmentFocus episodeId="ep1">
                                <PipelineBoard
                                    detail={episode}
                                    settings={{ aspectRatio: "9:16", models: { text: choice(names[0]), promptText } } as DramaSettings}
                                    castById={new Map()}
                                    busy={false}
                                    actions={{ onSave: save } as never}
                                    onSettings={() => {}}
                                    viewControl={null}
                                />
                            </StudioSegmentFocus>
                        </App>
                    </QueryClientProvider>,
                ),
            );
            await act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent?.trim() === "润色")!.click());
            expect(modelOptionName(upstream.mock.calls.at(-1)![0].config.model)).toBe(expected);
        }
        expect(upstream).toHaveBeenCalledTimes(2);
        expect(save).toHaveBeenCalledTimes(2);
    } finally {
        useConfigStore.setState({ config: previous });
    }
});

function shotForSegment(segment: DramaSegment): DramaEpisodeDetail["shots"][number] {
    return {
        id: `shot-${segment.index}`,
        projectId: "p1",
        episodeId: "ep1",
        position: segment.index,
        segmentIndex: segment.index,
        segmentTitle: segment.title,
        scene: segment.title,
        castIdsJson: "[]",
        lookCastIdsJson: "[]",
        propIdsJson: "[]",
        speaker: "",
        dialogue: "",
        action: "推门",
        shotSize: "中景",
        camera: "固定",
        transition: "cut",
        durationMs: segment.durationMs,
        imagePrompt: "",
        videoPrompt: "",
        sourceQuote: "",
    };
}

function showStoryboard(segments: DramaSegment[], options: { openIndex?: number; keyboardEnabled?: boolean; onOpen?: (index: number) => void; onGenerate?: (indexes: number[]) => void; inspector?: boolean } = {}) {
    const shots = segments.map(shotForSegment);
    return act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <StudioSegmentFocus episodeId={detail.episode.id} openIndex={options.openIndex}>
                    <Storyboard
                        shots={shots}
                        segments={segments}
                        aspectRatio="9:16"
                        castById={new Map()}
                        defaultVideoModel={segments[0].videoModel}
                        busy={false}
                        keyboardEnabled={options.keyboardEnabled ?? false}
                        empty={{ title: "", text: "", active: false }}
                        onOpen={options.onOpen ?? (() => {})}
                        onGenerate={options.onGenerate ?? (() => {})}
                        onReprocess={() => {}}
                        onWritePrompts={() => {}}
                    />
                    {options.inspector ? <StudioInspector detail={{ ...detail, shots, segments }} onEditPrompt={() => {}} onOpenAssets={() => {}} /> : null}
                </StudioSegmentFocus>
            </QueryClientProvider>,
        ),
    );
}

test("镜头编辑器可以把固定机位改成横移", async () => {
    const patch = mock(() => {});
    await act(async () => root.render(<ShotEditor shot={shotForSegment(detail.segments[0])} onPatch={patch} />));
    const camera = host.querySelector('[aria-label="运镜"]')!;
    await act(async () => camera.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })));
    const option = [...document.querySelectorAll<HTMLElement>(".ant-select-item-option")].find((item) => item.title === "横移");
    expect(option).toBeDefined();
    await act(async () => option!.click());
    expect(patch).toHaveBeenCalledWith({ camera: "横移" });
});

test("剧情段卡片分别显示分镜合计、请求时长和已知的视频实长", async () => {
    const segments: DramaSegment[] = [
        { ...segment(0, "模型", 15, "720P"), durationMs: 13600, videoResourceId: undefined, videoSeconds: undefined, videoStatus: "draft" },
        { ...segment(1, "模型", 15, "720P"), durationMs: 14800, videoDurationMs: 14200 },
        { ...segment(2, "模型", 15, "720P"), durationMs: 11200, request: { ...request(0, ""), maxVideoSeconds: 0 } },
    ];
    await showStoryboard(segments);
    const cards = host.querySelectorAll('[role="option"]');
    expect(cards[0].textContent).toContain("分镜合计 13.6s");
    expect(cards[0].textContent).toContain("请求时长 15s");
    expect(cards[0].textContent).toContain("模型上限 15s");
    expect(cards[0].textContent).not.toContain("实长");
    expect(cards[1].textContent).toContain("分镜合计 14.8s");
    expect(cards[1].textContent).toContain("请求时长 15s");
    expect(cards[1].textContent).toContain("实长 14.2s");
    expect(cards[2].textContent).not.toContain("实长");
    expect(cards[2].textContent).not.toContain("请求时长");
    expect(host.querySelector(".drama-board-toolbar")?.textContent).toContain("0:39.6分镜合计");
});

test("长分镜只挂载当前页，批量选择和深链接可跨页", async () => {
    const segments = Array.from({ length: 50 }, (_, index) => segment(index, "模型", 10, "720P"));
    const onGenerate = mock((_indexes: number[]) => {});
    const onOpen = mock((_index: number) => {});
    const options = { onGenerate, onOpen, inspector: true, keyboardEnabled: true };
    const keydown = async (key: string, target: HTMLElement = document.body) => {
        const event = new dom.KeyboardEvent("keydown", { key, bubbles: true, cancelable: true });
        await act(async () => target.dispatchEvent(event));
        return event.defaultPrevented;
    };
    const cards = () => [...host.querySelectorAll('[role="option"][data-segment]')];
    const inspected = () => host.querySelector('[aria-label="当前检查器"] h3')?.textContent;
    await showStoryboard(segments, options);
    expect(cards()).toHaveLength(24);
    expect(cards()[0].getAttribute("aria-setsize")).toBe("50");
    await keydown("Home");
    const nextPage = host.querySelector<HTMLButtonElement>('[aria-label="下一页分镜"]')!;
    expect(await keydown("Enter", nextPage)).toBe(false);
    expect(await keydown(" ", nextPage)).toBe(false);
    expect(onOpen).not.toHaveBeenCalled();
    await keydown("x");
    Object.defineProperty(host.querySelector(".drama-board-toolbar")!, "offsetHeight", { value: 96 });
    await act(async () => nextPage.click());
    expect(inspected()).toBe("第 25 段");
    expect(cards()[0].getAttribute("aria-posinset")).toBe("25");
    expect((cards()[0] as HTMLElement).style.scrollMarginBlockStart).toBe("96px");
    expect(await keydown("j", nextPage)).toBe(true);
    expect(inspected()).toBe("第 26 段");
    await keydown("k", nextPage);
    await keydown("x");
    const generate = [...host.querySelectorAll("button")].find((button) => button.textContent?.includes("生成视频 · 2 段"));
    expect(generate?.disabled).toBe(false);
    await act(async () => generate!.click());
    expect(onGenerate.mock.calls.map(([indexes]) => indexes)).toEqual([[0, 24]]);
    await keydown("End");
    expect(cards()).toHaveLength(2);
    expect(inspected()).toBe("第 50 段");

    await showStoryboard(segments, { ...options, keyboardEnabled: false, openIndex: 27 });
    expect(inspected()).toBe("第 28 段");
    expect(
        cards()
            .find((card) => card.getAttribute("aria-current") === "true")
            ?.getAttribute("data-segment"),
    ).toBe("27");
    await showStoryboard(segments, options);
    expect(inspected()).toBe("第 28 段");
});

test("可见分镜合批加载派生缩略图，离屏保留已加载图片", async () => {
    spyOn(resources, "getResourceAccess").mockRestore();
    resources.clearResourceAccessCache();
    let requested = Promise.withResolvers<void>();
    let batchNumber = 0;
    const post = spyOn(http, "post").mockImplementation(async (path, payload) => {
        expect(path).toBe("/resources/access");
        const images = payload as { resourceId: string; purpose: string; variant: string }[];
        batchNumber++;
        requested.resolve();
        return {
            items: images.map(({ resourceId }) => {
                const pending = batchNumber === 1;
                return {
                    resourceId,
                    access: pending
                        ? {
                              url: `/api/original-test/${resourceId}`,
                              delivery: "platform-local",
                              actualVariant: "original",
                              fallbackReason: resourceId === "previous-tail" ? "thumbnail_processing" : "thumbnail_queue_full",
                              refreshAt: new Date(Date.now() + 1500).toISOString(),
                          }
                        : { url: `/api/thumb-test/${resourceId}`, delivery: "platform-local", actualVariant: "thumbnail" },
                };
            }),
        } as never;
    });
    const current = {
        ...segment(0, "模型", 10, "720P"),
        request: { ...request(10, "720P"), firstFrameResourceId: "previous-tail", references: [{ castId: "actor", label: "参考图1", kind: "character" as const, name: "演员", resourceId: "actor-image", sent: true }] },
    };
    const offscreen = { ...segment(1, "模型", 10, "720P"), tailFrameResourceId: "offscreen-tail" };
    const observed = new Map<Element, (visible: boolean) => void>();
    const originalObserver = Object.getOwnPropertyDescriptor(globalThis, "IntersectionObserver");
    const observerRoots: (Document | Element | null | undefined)[] = [];
    host.classList.add("drama-scroll");
    Object.defineProperty(globalThis, "IntersectionObserver", {
        configurable: true,
        value: class {
            constructor(
                private notify: (entries: Pick<IntersectionObserverEntry, "target" | "isIntersecting">[]) => void,
                options: IntersectionObserverInit,
            ) {
                observerRoots.push(options.root);
            }
            observe(target: Element) {
                observed.set(target, (isIntersecting) => this.notify([{ target, isIntersecting }]));
            }
            unobserve(target: Element) {
                observed.delete(target);
            }
            disconnect() {
                observed.clear();
            }
        },
    });
    try {
        await showStoryboard([current, offscreen]);
        const firstCard = host.querySelector('[data-segment="0"]')!;
        const secondCard = host.querySelector('[data-segment="1"]')!;
        const images = () => [...firstCard.querySelectorAll<HTMLImageElement>('img[loading="lazy"][decoding="async"]')];
        expect(observerRoots).toEqual([host]);
        expect(observed.size).toBe(2);
        expect(host.querySelectorAll("article img")).toHaveLength(0);
        expect(post).not.toHaveBeenCalled();

        await act(async () => observed.get(firstCard)!(true));
        await act(async () => requested.promise);
        expect(post).toHaveBeenCalledTimes(1);
        expect(post.mock.calls[0][1]).toEqual([
            { resourceId: "previous-tail", purpose: "display", variant: "thumbnail" },
            { resourceId: "actor-image", purpose: "display", variant: "thumbnail" },
        ]);
        expect(images()).toHaveLength(0);

        requested = Promise.withResolvers<void>();
        await act(async () => requested.promise);
        expect(post).toHaveBeenCalledTimes(2);
        expect(post.mock.calls[1][1]).toEqual(post.mock.calls[0][1]);
        expect(images().map((image) => image.getAttribute("src"))).toEqual(["/api/thumb-test/previous-tail", "/api/thumb-test/previous-tail", "/api/thumb-test/actor-image"]);
        const cover = images()[0];

        requested = Promise.withResolvers<void>();
        await act(async () => {
            observed.get(firstCard)!(false);
            observed.get(secondCard)!(true);
        });
        await act(async () => requested.promise);
        expect(post).toHaveBeenCalledTimes(3);
        expect(post.mock.calls[2][1]).toEqual([{ resourceId: "offscreen-tail", purpose: "display", variant: "thumbnail" }]);
        expect(images()[0]).toBe(cover);
        expect(secondCard.querySelector("img")?.getAttribute("src")).toBe("/api/thumb-test/offscreen-tail");

        await act(async () => cover.dispatchEvent(new dom.Event("error")));
        expect(firstCard.querySelector('.drama-sg-cover [aria-label="缩略图不可用"]')).not.toBeNull();
        expect(post).toHaveBeenCalledTimes(3);
    } finally {
        if (originalObserver) Object.defineProperty(globalThis, "IntersectionObserver", originalObserver);
        else Reflect.deleteProperty(globalThis, "IntersectionObserver");
    }
});

test("有素材可剪辑及按分镜合成，无素材只显示导入与片场入口", async () => {
    const onOpenStudio = mock(() => {});
    const download = spyOn(cutMedia, "downloadCutFile").mockImplementation(() => {});
    const upload = spyOn(resources, "uploadResourceFile");
    spyOn(cutMedia, "readCutDraft").mockResolvedValue(null);
    spyOn(cutMedia, "cutAssetUrl").mockResolvedValue({ url: "/test/segment-video", release: () => {} });
    spyOn(mediaMetadata, "probeMediaUrlDurationMs").mockResolvedValue(2800);
    const show = (segments: DramaSegment[]) =>
        act(async () => {
            root.render(
                <App>
                    <FinalView projectId="p1" title="短剧" detail={{ ...detail, segments }} aspectRatio="9:16" onOpenStudio={onOpenStudio} onOpenSegment={() => {}} onFinalSaved={() => {}} />
                </App>,
            );
        });
    const button = (name: string) => [...host.querySelectorAll("button")].find((element) => element.textContent === name);
    const stale = { ...detail.segments[0], videoStatus: "stale" as const };
    const missing = { ...detail.segments[1], videoStatus: "running" as const, videoResourceId: undefined };
    await show([stale, missing]);
    expect(host.querySelector('[aria-label="剪辑时间线"]')).not.toBeNull();
    expect(host.querySelector('iframe,[role="dialog"]')).toBeNull();
    expect(host.textContent).toContain("跳过 1 段未就绪视频");
    expect(host.textContent).toContain("1 段沿用旧版视频");
    expect(button("按分镜在本机合成 MP4")?.disabled).toBe(false);
    await act(async () => button("按分镜在本机合成 MP4")!.click());
    expect(renderCut.mock.calls[0][0].clips.map((clip) => [clip.asset.id, clip.outMs])).toEqual([[stale.videoResourceId, 2800]]);
    expect(download).toHaveBeenCalledTimes(1);
    expect(upload).not.toHaveBeenCalled();
    await show([stale]);
    expect(button("按分镜在本机合成 MP4")?.disabled).toBe(false);
    await show([missing]);
    expect(button("按分镜在本机合成 MP4")).toBeUndefined();
    expect(host.querySelector('video, [aria-label="剪辑时间线"], .cut-inspector')).toBeNull();
    expect(host.textContent).toContain("本集还没有可剪的视频");
    expect(button("导入视频")?.disabled).toBe(false);
    await act(async () => button("去片场")!.click());
    expect(onOpenStudio).toHaveBeenCalledTimes(1);
});

test("成片导出在工具栏下显示实时阶段，取消或失败后恢复操作", async () => {
    const editor = await import("../../src/pages/projects/studio/use-episode-cut");
    const readEditor = spyOn(editor, "useEpisodeCut");
    const download = spyOn(cutMedia, "downloadCutFile").mockImplementation(() => {});
    spyOn(cutMedia, "readCutDraft").mockResolvedValue(null);
    spyOn(cutMedia, "cutAssetUrl").mockResolvedValue({ url: "/test/segment-video", release: () => {} });
    const pendingRender = Promise.withResolvers<Awaited<ReturnType<CutRenderer>>>();
    renderCut.mockImplementationOnce((_cut, _key, _ratio, _signal, report) => {
        report({ kind: "indeterminate", label: "正在载入本机编码器…" });
        return pendingRender.promise;
    });
    await act(async () =>
        root.render(
            <App>
                <FinalView projectId="p1" title="短剧" detail={{ ...detail, segments: [{ ...detail.segments[0], videoDurationMs: 2800 }] }} aspectRatio="9:16" onOpenStudio={() => {}} onOpenSegment={() => {}} onFinalSaved={() => {}} />
            </App>,
        ),
    );
    const exportButton = [...host.querySelectorAll("button")].find((button) => button.textContent === "本机导出 MP4")!;
    const bar = () => host.querySelector('[role="progressbar"]');
    await act(async () => exportButton.click());
    expect(host.querySelector(".cut-toolbar")?.nextElementSibling?.contains(bar())).toBe(true);
    expect(document.getElementById(bar()!.getAttribute("aria-labelledby")!)?.textContent).toBe("正在载入本机编码器…");
    expect(bar()!.hasAttribute("aria-valuenow")).toBe(false);
    expect(exportButton.disabled).toBe(true);
    const [, , , signal, report] = renderCut.mock.calls[0];
    const editorReads = readEditor.mock.calls.length;
    await act(async () => report({ kind: "determinate", label: "正在编码第 1 / 1 段", percent: 42 }));
    expect(bar()!.getAttribute("aria-valuenow")).toBe("42");
    expect(bar()!.parentElement?.textContent).toContain("42%");
    expect(readEditor.mock.calls.length).toBe(editorReads);
    await act(async () => [...host.querySelectorAll("button")].find((button) => button.textContent === "取消操作")!.click());
    expect(signal.aborted).toBe(true);
    await act(async () => pendingRender.resolve({ blob: new Blob(["cancelled"]), durationMs: 2800 }));
    expect(bar()).toBeNull();
    expect(download).not.toHaveBeenCalled();
    expect(exportButton.disabled).toBe(false);
    renderCut.mockRejectedValueOnce(new Error("本机编码失败"));
    await act(async () => exportButton.click());
    expect(bar()).toBeNull();
    expect(host.querySelector('[role="alert"]')?.textContent).toContain("本机编码失败");
    expect(exportButton.disabled).toBe(false);
});

test("仅有成片也能从原片剪辑，保存与样片确认均需显式操作", async () => {
    spyOn(cutMedia, "readCutDraft").mockResolvedValue(null);
    const probe = spyOn(mediaMetadata, "probeMediaUrlDurationMs").mockResolvedValue(undefined);
    const read = spyOn(cutMedia, "cutAssetUrl").mockResolvedValue({ url: "/original.mp4", release: () => {} });
    spyOn(cutMedia, "downloadCutFile").mockImplementation(() => {});
    const uploading = Promise.withResolvers<Awaited<ReturnType<typeof resources.uploadResourceFile>>>();
    const publishing = Promise.withResolvers<Awaited<ReturnType<typeof api.saveDramaFinal>>>();
    const upload = spyOn(resources, "uploadResourceFile").mockReturnValue(uploading.promise);
    const save = spyOn(api, "saveDramaFinal").mockReturnValue(publishing.promise);
    const approve = mock(() => {});
    const show = (sample: boolean) =>
        act(async () =>
            root.render(
                <App>
                    <FinalView
                        projectId="p1"
                        title="短剧"
                        detail={{ ...detail, episode: { ...detail.episode, stage: "done", finalResourceId: "film" }, segments: [] }}
                        aspectRatio="9:16"
                        onOpenStudio={() => {}}
                        onOpenSegment={() => {}}
                        onFinalSaved={() => {}}
                        sampleReview={sample ? { approve, pending: false, blocked: false } : undefined}
                    />
                </App>,
            ),
        );
    await show(true);
    expect(host.querySelector('video[aria-label="本集样片"][controls]')).not.toBeNull();
    expect(host.querySelector('[aria-label="剪辑时间线"], .cut-inspector, details')).toBeNull();
    expect(host.textContent).toContain("下载成片");
    await act(async () => [...host.querySelectorAll("button")].find((button) => button.textContent === "确认样片，继续全剧")!.click());
    expect(approve).toHaveBeenCalledTimes(1);
    await show(false);
    expect(host.querySelector('video[aria-label="本集成片"]')).not.toBeNull();
    expect(host.textContent).not.toContain("确认样片");
    expect(read).not.toHaveBeenCalled();
    const click = async (label: string) => act(async () => [...host.querySelectorAll("button")].find((button) => button.textContent === label)!.click());
    await click("继续剪辑");
    expect(host.querySelector('[aria-label="剪辑时间线"]')).not.toBeNull();
    expect(read.mock.calls[0][0].id).toBe("film");
    expect(probe).not.toHaveBeenCalled();
    await click("本机导出 MP4");
    expect(upload).not.toHaveBeenCalled();
    await click("上传并保存为本集成片");
    expect(upload).toHaveBeenCalledTimes(1);
    await act(async () => upload.mock.calls[0][3]!(12, 40));
    expect(host.querySelector('[role="progressbar"]')?.getAttribute("aria-valuenow")).toBe("30");
    await act(async () => upload.mock.calls[0][3]!(40, 40));
    expect(host.textContent).toContain("正在等待上传确认");
    expect(save).not.toHaveBeenCalled();
    await act(async () => uploading.resolve({ id: "uploaded" } as never));
    expect(save.mock.calls[0].slice(0, 4)).toEqual(["p1", "ep1", "uploaded", 1]);
    expect(host.textContent).toContain("正在登记本集成片");
    await act(async () => publishing.resolve(detail.episode));
    expect(host.querySelector('[role="progressbar"]')).toBeNull();
    expect(host.textContent).toContain("已保存为本集成片");
});

test("查看成片和恢复空草稿不会探测后台分镜或用原片填回草稿", async () => {
    const read = spyOn(cutMedia, "cutAssetUrl").mockRejectedValue(new Error("missing segment"));
    spyOn(cutMedia, "readCutDraft").mockResolvedValue({ clips: [], music: null });
    await act(async () =>
        root.render(
            <App>
                <FinalView
                    projectId="p1"
                    title="短剧"
                    detail={{ ...detail, finalDurationMs: 3000, episode: { ...detail.episode, finalResourceId: "film" }, segments: detail.segments.map((segment) => ({ ...segment, videoDurationMs: 2800 })) }}
                    aspectRatio="9:16"
                    onOpenStudio={() => {}}
                    onOpenSegment={() => {}}
                    onFinalSaved={() => {}}
                />
            </App>,
        ),
    );
    expect(read).not.toHaveBeenCalled();
    expect(host.querySelectorAll("video")).toHaveLength(1);
    expect(host.querySelector('[aria-label="剪辑时间线"]')).toBeNull();
    await act(async () => [...host.querySelectorAll("button")].find((button) => button.textContent === "继续剪辑")!.click());
    expect(host.textContent).toContain("剪辑稿里还没有片段");
    expect(host.querySelector('[aria-label="剪辑时间线"]')).toBeNull();
    expect(read).not.toHaveBeenCalled();
});

test("从分镜打开时间线时使用各段已标记出点，旧素材使用实长", async () => {
    spyOn(cutMedia, "readCutDraft").mockResolvedValue(null);
    const read = spyOn(cutMedia, "cutAssetUrl").mockResolvedValue({ url: "/test/segment-video", release: () => {} });
    const probe = spyOn(mediaMetadata, "probeMediaUrlDurationMs");
    const segments = [detail.segments[1], detail.segments[0]].map((segment) => ({ ...segment, videoDurationMs: segment.index === 0 ? 1700 : 2300, videoContentDurationMs: segment.index === 0 ? 1400 : undefined }));
    await act(async () =>
        root.render(
            <App>
                <FinalView
                    projectId="p1"
                    title="短剧"
                    detail={{ ...detail, finalDurationMs: 9000, episode: { ...detail.episode, finalResourceId: "film" }, segments }}
                    aspectRatio="9:16"
                    onOpenStudio={() => {}}
                    onOpenSegment={() => {}}
                    onFinalSaved={() => {}}
                />
            </App>,
        ),
    );
    await act(async () => host.querySelector("summary")!.click());
    expect(read).not.toHaveBeenCalled();
    await act(async () => [...host.querySelectorAll("button")].find((button) => button.textContent === "从分镜开始剪辑")!.click());
    const clips = [...host.querySelectorAll('[aria-label^="选择片段 "]')];
    expect(clips.map((clip) => clip.getAttribute("aria-label"))).toEqual(["选择片段 1 第 1 段 · 场景1", "选择片段 2 第 2 段 · 场景2"]);
    expect(host.querySelector('[aria-label="时间线播放头"]')?.getAttribute("max")).toBe("3700");
    expect(probe).not.toHaveBeenCalled();
});

test("段详情区分确认原任务、同步已生成视频和手动重试", async () => {
    const job: NonNullable<DramaSegment["videoJob"]> = { id: "job", kind: "segment_video", label: "视频", status: "running", attempt: 1, costMicrocredits: 0, createdAt: "", updatedAt: "" };
    const render = async (stage: "confirming" | "syncing", failed = false) => {
        const sample: DramaSegment = { ...detail.segments[0], videoResourceId: undefined, videoStatus: failed ? "failed" : "running", videoReprocessable: failed, videoJob: { ...job, status: failed ? "failed" : "running", videoRecoveryStage: stage } };
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <Host episodeDetail={{ ...detail, segments: [sample] }} />
                    </App>
                </QueryClientProvider>,
            ),
        );
    };
    await render("confirming");
    expect(document.querySelector(".drama-sdx-side-head")?.textContent).toContain("正在确认原任务的视频结果");
    await render("syncing");
    expect(document.querySelector(".drama-sdx-side-head")?.textContent).toContain("视频已生成，正在同步到素材库");
    await render("confirming", true);
    expect(document.querySelector(".drama-sd-error strong")?.textContent).toBe("视频结果待确认");
    expect(document.querySelector(".drama-sd-error-actions button")?.textContent).toContain("重试同步");
});

test("段详情区分同一素材的历史剪点、当前入片时长和待测实长", async () => {
    const sample = { ...detail.segments[0], videoSeconds: 15, videoDurationMs: 14970, videoContentDurationMs: 9200 };
    const take = { id: "old-cut", ownerId: sample.id, kind: "video" as const, resourceId: sample.videoResourceId!, version: 1, prompt: "", source: "pipeline" as const, current: false, createdAt: "2026-01-01", durationMs: 14970, contentDurationMs: 7600 };
    const { dramaKeys } = await import("../../src/lib/drama/drama-query-keys");
    client.setQueryData(dramaKeys.takes(detail.episode.projectId, "video", sample.id), { takes: [take] });
    const render = (value: DramaSegment) =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <Host episodeDetail={{ ...detail, segments: [value] }} />
                </App>
            </QueryClientProvider>,
        );
    await act(async () => render(sample));
    expect(document.querySelector(".drama-sdx-facts dd")?.textContent).toBe("9.2 秒");
    const previewSelector = '[aria-label="预览 V1，不切换当前版本"]';
    const deadline = Date.now() + 2000;
    while (!document.querySelector(previewSelector) && Date.now() < deadline) {
        await act(async () => Bun.sleep(10));
    }
    const preview = document.querySelector<HTMLButtonElement>(previewSelector);
    expect(preview).not.toBeNull();
    await act(async () => preview!.click());
    expect(document.querySelector(".drama-sdx-preview-banner")?.textContent).toContain("正片标记 7.6 秒");
    await act(async () => render({ ...sample, videoDurationMs: undefined }));
    expect(document.querySelector(".drama-sdx-facts dd")?.textContent).toBe("已标记 9.2 秒（素材实长待测）");
    await act(async () => render({ ...sample, videoDurationMs: undefined, videoContentDurationMs: undefined }));
    expect(document.querySelector(".drama-sdx-facts dd")?.textContent).toBe("素材实长待测");
});

test("冲突保留正文并可人工确认，AI 新稿不会自动替换手写稿", async () => {
    const saved: string[] = [];
    const current = { ...segment(0, "minimax-h3-1080p", 9.8, ""), custom: true, videoPrompt: "手写镜头：甲说你好。", promptStatus: "conflict" as const, promptError: "原对白缺失" };
    const render = (value: DramaSegment) =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <Host episodeDetail={{ ...detail, segments: [value] }} onSavePrompt={async (_, prompt) => saved.push(prompt)} />
                </App>
            </QueryClientProvider>,
        );
    await act(async () => render(current));
    expect(document.body.textContent).toContain("原对白缺失");
    expect(document.querySelector('[aria-label="完整视频提示词"]')?.textContent).toContain(current.videoPrompt);
    const confirm = [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "确认使用当前提示词");
    expect(confirm?.disabled).toBe(false);
    await act(async () => confirm!.click());
    expect(saved).toEqual([current.videoPrompt]);
    await act(async () => render({ ...current, promptStatus: "review", generated: "新的 AI 稿" }));
    expect(document.body.textContent).toContain("查看 AI 新稿");
    expect(saved).toHaveLength(1);
    const adopt = [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.includes("采用 AI 版本"));
    expect(adopt).toBeDefined();
    await act(async () => adopt!.click());
    expect(saved).toEqual([current.videoPrompt, ""]);
});

function clickNext() {
    const button = document.querySelector('button[aria-label="下一段"]') as HTMLButtonElement | null;
    expect(button).not.toBeNull();
    button!.click();
}

test("切换上一段下一段时生成设置卡片不会叠加", async () => {
    await act(async () => {
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider>
                    <App>
                        <Host />
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        );
    });
    await act(async () => {
        await Promise.resolve();
    });
    expect(toolbars().length).toBe(1);
    expect(document.body.textContent).toContain("场景1");

    await act(async () => {
        clickNext();
        await Promise.resolve();
    });
    expect(toolbars().length).toBe(1);
    expect(document.body.textContent).toContain("场景2");
    expect(document.body.textContent).not.toContain("场景1");

    await act(async () => {
        clickNext();
        await Promise.resolve();
    });
    await act(async () => {
        clickNext();
        await Promise.resolve();
    });
    expect(toolbars().length).toBe(1);
    expect(document.body.textContent).toContain("场景4");
    expect(document.body.textContent).not.toContain("场景1");
    expect(document.body.textContent).not.toContain("场景2");
    expect(document.querySelectorAll('section[aria-label="完整视频提示词"]').length).toBe(1);

    const prev = document.querySelector('button[aria-label="上一段"]') as HTMLButtonElement | null;
    expect(prev).not.toBeNull();
    await act(async () => {
        prev!.click();
        await Promise.resolve();
    });
    expect(toolbars().length).toBe(1);
    expect(document.querySelectorAll('section[aria-label="完整视频提示词"]').length).toBe(1);
    expect(document.body.textContent).toContain("场景3");
    expect(document.body.textContent).not.toContain("场景4");
});

test("剧情段采用 AI 候选等待保存，失败不替换正文并可重试", async () => {
    const previousConfig = useConfigStore.getState().config;
    const channel = createModelChannel({ id: "text-channel", scope: "system", models: ["text-model"], modelCosts: [{ model: "text-model", capability: "text", billingMode: "fixed_request", unitPriceMicrocredits: 0 }] });
    useConfigStore.setState({ config: { ...previousConfig, channels: [channel] } });
    const model = { channelId: channel.id, modelKey: "text-model" };
    const candidate = "@参考图 1在远景中对峙，用反应镜头表现冲突。";
    const savedPrompt = "参考图1在远景中对峙，用反应镜头表现冲突。";
    let episodeDetail: DramaEpisodeDetail = {
        ...detail,
        segments: detail.segments.map((current) => ({ ...current, request: { ...current.request, references: [{ castId: "cast-1", label: "参考图1", name: "主角", kind: "character", sent: true }] } })),
    };
    const generate = spyOn(generation, "runBackendGenerationTask").mockResolvedValue({ text: candidate });
    let rejectSave!: (reason: Error) => void;
    const patch = spyOn(http, "patch").mockImplementation(
        () =>
            new Promise((_, reject) => {
                rejectSave = reject;
            }),
    );
    let busy = false;
    const render = () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider>
                    <App>
                        <Host episodeDetail={episodeDetail} busy={busy} promptModel={model} onSavePrompt={(current, override) => api.updateDramaSegment("p1", "ep1", current.index, override)} />
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        );
    const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.includes(text))!;
    const editor = () => document.querySelector<HTMLElement>('[role="textbox"][aria-label="完整视频提示词"]')!;
    const editorValue = () => serializeEditableValue(editor());
    const candidateField = () => document.querySelector<HTMLTextAreaElement>('[aria-label="AI 修改候选"]');
    try {
        await act(async () => render());
        await act(async () => {
            const field = document.querySelector<HTMLTextAreaElement>('[aria-label="提示词修改要求"]')!;
            Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(field, "改成对峙，弱化暴力描写");
            field.dispatchEvent(new dom.Event("input", { bubbles: true }));
        });
        await act(async () => button("生成修改候选").click());
        expect(candidateField()?.value).toBe(candidate);
        expect(editorValue()).toBe(detail.segments[0].videoPrompt);
        expect(patch).not.toHaveBeenCalled();
        busy = true;
        await act(async () => render());
        expect(button("采用这版提示词").disabled).toBe(true);
        expect(editor().getAttribute("aria-readonly")).toBe("true");
        busy = false;
        await act(async () => render());
        await act(async () => button("采用这版提示词").click());
        expect(patch).toHaveBeenCalledWith("/dramas/p1/episodes/ep1/segments/0", { videoPromptOverride: candidate });
        expect(candidateField()?.value).toBe(candidate);
        expect(editorValue()).toBe(detail.segments[0].videoPrompt);
        expect(editor().getAttribute("aria-readonly")).toBe("true");
        expect(document.body.textContent).toContain("正在保存提示词");
        await act(async () => rejectSave(new Error("保存失败：服务暂不可用")));
        expect(candidateField()?.value).toBe(candidate);
        expect(editorValue()).toBe(detail.segments[0].videoPrompt);
        expect(editor().getAttribute("aria-readonly")).toBe("false");
        expect(document.body.textContent).toContain("保存失败：服务暂不可用");
        patch.mockImplementation(async () => {
            episodeDetail = {
                ...episodeDetail,
                segments: episodeDetail.segments.map((current) => (current.index === 0 ? { ...current, videoPrompt: savedPrompt, custom: true, revision: 2 } : current)),
            };
            render();
            return { saved: true };
        });
        await act(async () => button("采用这版提示词").click());
        expect(patch).toHaveBeenCalledTimes(2);
        expect(generate).toHaveBeenCalledTimes(1);
        expect(candidateField()).toBeNull();
        expect(editorValue()).toBe(savedPrompt);
        expect(document.querySelector(".drama-sd-pane-foot")!.textContent).not.toContain("未保存");
        await act(async () => button("生成修改候选").click());
        expect(candidateField()?.value).toBe(candidate);
        await act(async () => button("采用这版提示词").click());
        expect(patch).toHaveBeenCalledTimes(3);
        expect(episodeDetail.segments[0].revision).toBe(2);
        expect(editorValue()).toBe(savedPrompt);
        expect(document.querySelector(".drama-sd-pane-foot")!.textContent).not.toContain("未保存");
    } finally {
        await act(async () => useConfigStore.setState({ config: previousConfig }));
    }
});
