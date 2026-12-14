import { expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";

const started: string[] = [];
let active = 0;
let maximum = 0;
let release: () => void = () => {};
const gate = new Promise<void>((resolve) => {
    release = resolve;
});
const read = async (key: string) => {
    started.push(key);
    active += 1;
    maximum = Math.max(maximum, active);
    try {
        if (key === "resource:slow") await gate;
        if (key === "resource:failed") throw new Error("资源读取失败（403）");
        await new Promise((resolve) => setTimeout(resolve, 1));
        return new Blob([key], { type: "image/png" });
    } finally {
        active -= 1;
    }
};
mock.module("../../src/services/image-storage", () => ({ getImageBlob: read }));
mock.module("../../src/services/file-storage", () => ({ getMediaBlob: read }));
const { MediaPackage } = await import("../../src/lib/media-package");
const { readZip } = await import("../../src/lib/zip");

test("慢素材期间继续有界读取，完成后 ZIP 保留全部素材", async () => {
    const archive = new MediaPackage();
    const keys = ["resource:slow", ...Array.from({ length: 9 }, (_, i) => `image:user:${i}`)];
    const pending = archive.collect(keys, "files");
    try {
        await Promise.resolve();
        expect(started.length).toBeGreaterThan(1);
        expect(maximum).toBeLessThanOrEqual(4);
    } finally {
        release();
    }
    const assets = await pending;
    expect(assets.map((asset) => asset.storageKey)).toEqual(keys);
    const zip = await readZip(await archive.finish("projects.json", { files: assets }));
    for (const asset of assets) expect(await zip.get(asset.path)!.text()).toBe(asset.storageKey);
});

test("素材读取失败向调用方抛出，不能下载残缺包", async () => {
    await expect(new MediaPackage().collect(["resource:failed"], "files")).rejects.toThrow("403");
});

const downloads: Blob[] = [];
mock.module("file-saver", () => ({
    saveAs: (blob: Blob) => {
        downloads.push(blob);
    },
}));
mock.module("../../src/lib/canvas/canvas-drawing-storage", () => ({
    loadCanvasDrawing: async () => null,
    loadCanvasDrawingPreview: async () => null,
    loadCanvasDrawingRender: async () => null,
}));
const { exportCanvasProjects } = await import("../../src/lib/canvas/canvas-export");

function project(storageKey: string): import("../../src/stores/canvas/use-canvas-store").CanvasProject {
    return {
        id: "canvas-export",
        title: "测试画布",
        nodes: [{ id: "image", type: "image", position: { x: 0, y: 0 }, width: 200, height: 100, metadata: { storageKey } }],
        connections: [],
        viewport: { x: 0, y: 0, k: 1 },
        createdAt: "",
        updatedAt: "",
    } as import("../../src/stores/canvas/use-canvas-store").CanvasProject;
}

test("真实画布导出报告素材和打包阶段，下载包含原文件", async () => {
    const progress: string[] = [];
    await exportCanvasProjects([project("image:user:export")], "测试", { onProgress: (label) => progress.push(label) });
    expect(progress).toEqual(["画布 1/1：正在读取素材 0/1…", "画布 1/1：正在读取素材 1/1…", "正在打包 ZIP，完成后将开始下载…"]);
    const zip = await readZip(downloads.at(-1)!);
    const manifest = JSON.parse(await zip.get("projects.json")!.text());
    expect(await zip.get(manifest.projects[0].files[0].path)!.text()).toBe("image:user:export");
});

test("真实导出读取失败不触发下载", async () => {
    const before = downloads.length;
    await expect(exportCanvasProjects([project("resource:failed")])).rejects.toThrow("403");
    expect(downloads.length).toBe(before);
});

const messages: Array<{ type: string; content: string }> = [];
const message = Object.fromEntries(
    ["loading", "success", "error"].map((type) => [
        type,
        ({ content }: { content: string | { props: { children: unknown[] } } }) => {
            messages.push({ type, content: typeof content === "string" ? content : String(content.props.children[0]) });
        },
    ]),
);
mock.module("antd", () => ({ App: { useApp: () => ({ message }) } }));
mock.module("../../src/services/canvas-transfer", () => ({
    exportCanvasTransfer: async (projects: import("../../src/stores/canvas/use-canvas-store").CanvasProject[], name: string, onProgress: (label: string) => void) => {
        await exportCanvasProjects(projects, name, { onProgress });
        return true;
    },
}));
const { useCanvasExport } = await import("../../src/components/canvas/use-canvas-export");

test("导出入口立即提示、拒绝重复点击，失败后恢复并可重试", async () => {
    const dom = new Window();
    Object.defineProperties(globalThis, {
        window: { configurable: true, value: dom },
        document: { configurable: true, value: dom.document },
        IS_REACT_ACT_ENVIRONMENT: { configurable: true, value: true },
    });
    let state!: ReturnType<typeof useCanvasExport>;
    const root = createRoot(dom.document.createElement("div") as unknown as HTMLElement);
    function Harness() {
        state = useCanvasExport();
        return null;
    }
    try {
        await act(async () => root.render(createElement(Harness)));
        let rejectLoad!: (error: Error) => void;
        const loading = new Promise<import("../../src/stores/canvas/use-canvas-store").CanvasProject[]>((_resolve, reject) => {
            rejectLoad = reject;
        });
        let pending!: Promise<void>;
        let calls = 0;
        const load = () => {
            calls++;
            return loading;
        };
        await act(async () => {
            pending = state.exportProjects(load, "画布");
            await state.exportProjects(load, "画布");
        });
        expect(calls).toBe(1);
        expect(state.exporting).toBe(true);
        expect(messages.at(-1)).toEqual({ type: "loading", content: "正在读取画布，准备导出…" });
        await act(async () => {
            rejectLoad(new Error("画布读取失败"));
            await pending;
        });
        expect(state.exporting).toBe(false);
        expect(messages.at(-1)).toEqual({ type: "error", content: "画布读取失败" });
        await act(async () => {
            await state.exportProjects(async () => [project("image:user:retry")], "画布");
        });
        expect(state.exporting).toBe(false);
        expect(messages.at(-1)?.type).toBe("success");
    } finally {
        await act(async () => root.unmount());
        await dom.happyDOM.close();
    }
});
