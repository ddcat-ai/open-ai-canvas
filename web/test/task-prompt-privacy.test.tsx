import { describe, expect, spyOn, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { TaskListRow } from "@/pages/tasks/task-list-row";
import { TaskGridCard } from "@/pages/tasks/task-grid-card";
import { TaskDetailContent } from "@/pages/tasks/task-detail-modal";
import { reconcileTaskSummaries } from "@/pages/tasks";
import { WorkbenchGallery, galleryBatchMatches, type GalleryBatch, type GalleryActions } from "@/pages/workbench/workbench-gallery";
import { workbenchTaskSnapshot } from "@/pages/workbench/workbench-batches";
import type { GenerationTask } from "@/services/api/task-center";
import { useConfigStore } from "@/stores/use-config-store";
import { Window } from "happy-dom";
import { WorkbenchViewer } from "@/pages/workbench/workbench-viewer";

const secret = "INTERNAL-PRODUCT-PROMPT-DO-NOT-SHOW";
const noop = () => {};
const config = useConfigStore.getState().config;
const task: GenerationTask = {
    id: "task-privacy",
    type: "canvas_image",
    status: "succeeded",
    prompt: secret,
    attempts: 1,
    createdAt: "2026-11-15T00:00:00Z",
    updatedAt: "2026-11-15T00:00:00Z",
    previewKind: "image",
    previewUrl: "/preview.png",
    inputJson: JSON.stringify({ workbench: { kind: "image", parameters: { prompt: secret } } }),
    resultJson: JSON.stringify({ images: [{ url: "/result.png" }], revised_prompt: secret }),
    billing: { status: "settled", amountMicrocredits: 2000000, reservedMicrocredits: 2000000, chargedMicrocredits: 2000000, refundedMicrocredits: 0 },
};
function detail(value: GenerationTask) {
    return renderToStaticMarkup(
        <TaskDetailContent
            task={value}
            loading={false}
            logs={[]}
            logsLoading={false}
            acting={false}
            canvasName="Canvas"
            modelName="Model"
            creditsEnabled
            onClose={noop}
            onRetry={noop}
            onQueryProvider={noop}
            onExportDiagnostics={noop}
            onPreviewMedia={noop}
            onCopy={noop}
        />,
    );
}
function row(value: GenerationTask) {
    return renderToStaticMarkup(<TaskListRow task={value} canvasById={new Map()} projectNameById={new Map()} effectiveConfig={config} creditsEnabled actingId="" onOpen={noop} onRetry={noop} onPreview={noop} />);
}
function grid(value: GenerationTask) {
    return renderToStaticMarkup(<TaskGridCard task={value} effectiveConfig={config} actingId="" onOpen={noop} onRetry={noop} />);
}
const actions = new Proxy({}, { get: () => noop }) as GalleryActions;
function batch(value: GenerationTask): GalleryBatch {
    return {
        key: "batch",
        createdAt: value.createdAt,
        prompt: secret,
        promptHidden: value.promptHidden,
        chips: [],
        tasks: [value],
        outputs: [],
        tiles: [],
        counts: { done: 1, active: 0, failed: 0, pending: 0, total: 1 },
        resumable: 0,
        submitting: false,
        localOnly: false,
    };
}
function gallery(value: GenerationTask) {
    return renderToStaticMarkup(
        <WorkbenchGallery
            kind="image"
            batches={[batch(value)]}
            loading={false}
            filter="all"
            query=""
            busyTaskIds={new Set()}
            actions={actions}
            quickTools={[]}
            historyCapped={false}
            onFilterChange={noop}
            onQueryChange={noop}
            onRefresh={noop}
            onOpenLibrary={noop}
            onChooseTool={noop}
        />,
    );
}

describe("task prompt privacy in real history components", () => {
    test.each(["canvas_image", "canvas_video", "canvas_text"])("hidden %s prompt is absent from row, grid, detail and gallery, including title and raw JSON", (type) => {
        const hidden = { ...task, type, promptHidden: true };
        for (const render of [row, grid, detail, gallery]) expect(render(hidden)).not.toContain(secret);
        const html = detail(hidden);
        expect(html).not.toContain("task-detail-prompt");
        expect(html).not.toContain("task-detail-raw");
        expect(html).toContain("/result.png");
        expect(html).toContain("task-center-status");
        expect(html).toContain("task-detail-facts");
        expect(html).toContain("task-privacy");
        expect(gallery(hidden)).not.toContain('aria-label="复制提示词"');
        expect(gallery(hidden)).not.toContain('aria-label="复用参数"');
        expect(workbenchTaskSnapshot(hidden)).toBeNull();
        expect(galleryBatchMatches(batch(hidden), "all", secret)).toBe(false);
    });
    test.each([undefined, false])("ordinary task with flag %s preserves prompt and reuse", (promptHidden) => {
        const ordinary = { ...task, promptHidden };
        for (const render of [row, grid, detail, gallery]) expect(render(ordinary)).toContain(secret);
        expect(detail(ordinary)).toContain("task-detail-prompt");
        expect(detail(ordinary)).toContain("task-detail-raw");
        expect(gallery(ordinary)).toContain('aria-label="复制提示词"');
        expect(gallery(ordinary)).toContain('aria-label="复用参数"');
        expect(workbenchTaskSnapshot(ordinary)?.parameters.prompt).toBe(secret);
    });
    test("network privacy change replaces cached summary even with unchanged timestamp", () => {
        const old = [task];
        const hidden = { ...task, promptHidden: true, prompt: "", inputJson: undefined };
        const next = reconcileTaskSummaries(old, [hidden]);
        expect(next[0]).toBe(hidden);
        expect(next[0].prompt).toBe("");
        expect(next[0].inputJson).toBeUndefined();
        expect(row(next[0])).not.toContain(secret);
    });
    test("real video viewer suppresses stale prompt fallback when detail, task or batch is hidden", async () => {
        const dom = new Window({ url: "http://localhost/" });
        const originals = new Map<string, PropertyDescriptor | undefined>();
        for (const [key, value] of Object.entries({
            window: dom,
            document: dom.document,
            navigator: dom.navigator,
            HTMLElement: dom.HTMLElement,
            Element: dom.Element,
            Node: dom.Node,
            ShadowRoot: dom.ShadowRoot,
            SVGElement: dom.SVGElement,
            Document: dom.Document,
            DocumentFragment: dom.DocumentFragment,
            Event: dom.Event,
            EventTarget: dom.EventTarget,
            CustomEvent: dom.CustomEvent,
            MouseEvent: dom.MouseEvent,
            KeyboardEvent: dom.KeyboardEvent,
            PointerEvent: dom.PointerEvent,
            localStorage: dom.localStorage,
            history: dom.history,
            location: dom.location,
            HTMLMediaElement: dom.HTMLMediaElement,
            HTMLVideoElement: dom.HTMLVideoElement,
            IntersectionObserver: dom.IntersectionObserver,
            MutationObserver: dom.MutationObserver,
            requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
            cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
            matchMedia: dom.matchMedia.bind(dom),
            ResizeObserver: dom.ResizeObserver,
            getComputedStyle: dom.getComputedStyle.bind(dom),
            IS_REACT_ACT_ENVIRONMENT: true,
        })) {
            originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
            Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
        }
        // Happy DOM has no codecs. Advertise the MP4 capability so Vidstack attaches
        // its real HTML video provider; decoding itself is browser-level coverage.
        const codec = spyOn(dom.HTMLMediaElement.prototype, "canPlayType").mockImplementation((type: string) => (type.includes("video/mp4") ? "probably" : ""));
        let selectedSource: { src: string; type: string } | undefined;
        dom.document.addEventListener(
            "source-change",
            ((event: CustomEvent<{ src: string; type: string }>) => {
                selectedSource = event.detail;
            }) as never,
            true,
        );
        const { act } = await import("react");
        const { createRoot } = await import("react-dom/client");
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        const output = { key: "output", taskId: task.id, index: 0, kind: "video" as const, url: "/result.mp4", thumbUrl: "" };
        try {
            for (const hiddenAt of ["detail", "task", "batch", "ordinary"]) {
                const source = { ...task, type: "canvas_video", promptHidden: hiddenAt === "task" };
                const value = { ...batch(source), promptHidden: hiddenAt === "batch", outputs: [output] };
                const detail = { ...task, prompt: hiddenAt === "detail" ? "" : secret, promptHidden: hiddenAt === "detail" };
                await act(async () => root.render(<WorkbenchViewer kind="video" batch={value} outputKey={output.key} detail={detail} onNavigate={noop} onClose={noop} onDownload={noop} onReuse={noop} onCopyPrompt={noop} />));
                const text = document.body.textContent || "";
                expect(text).toContain("下载视频");
                // Vidstack selects a typed source, then mounts the HTML video provider asynchronously.
                for (let i = 0; i < 20 && !(selectedSource?.src === output.url && document.querySelector(".wb-viewer video")); i++) {
                    await act(async () => {
                        await new Promise((resolve) => setTimeout(resolve, 25));
                    });
                }
                expect(selectedSource).toEqual({ src: output.url, type: "video/mp4" });
                expect(document.querySelector(".wb-viewer [data-media-provider] video")).not.toBeNull();
                if (hiddenAt === "ordinary") {
                    expect(text).toContain(secret);
                    expect(text).toContain("复用参数");
                } else {
                    expect(text).not.toContain(secret);
                    expect(text).not.toContain("复用参数");
                    expect(document.querySelector(".wb-viewer-prompt")).toBeNull();
                }
            }
        } finally {
            await act(async () => root.unmount());
            codec.mockRestore();
            await dom.happyDOM.abort();
            for (const [key, descriptor] of originals) {
                if (descriptor) Object.defineProperty(globalThis, key, descriptor);
                else Reflect.deleteProperty(globalThis, key);
            }
        }
    });
});
