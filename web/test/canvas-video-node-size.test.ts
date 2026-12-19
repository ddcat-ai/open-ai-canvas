import { describe, expect, test } from "bun:test";

import { ensureMediaNodeMinimumSize, fitVideoNodeToSource } from "../src/lib/canvas/canvas-node-size";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

function videoNode(overrides: Partial<CanvasNodeData> = {}, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "video-1",
        type: CanvasNodeType.Video,
        title: "视频",
        position: { x: 0, y: 0 },
        width: 720,
        height: 405,
        metadata: { content: "https://example.com/a.mp4", status: "success", ...metadata },
        ...overrides,
    };
}

describe("canvas video node sizing", () => {
    test("keeps the saved box for a 9:16 video instead of refitting on reload", () => {
        const node = videoNode();
        const fitted = fitVideoNodeToSource(node, 432, 768);
        expect(fitted).toBe(node);
        expect(fitted.width).toBe(720);
        expect(fitted.height).toBe(405);
        expect(fitted.position).toEqual({ x: 0, y: 0 });
    });

    test("keeps nodes whose ratio already matches, and respects manual, free and locked sizes", () => {
        const node = videoNode();
        expect(fitVideoNodeToSource(node, 1280, 720)).toBe(node);
        for (const flag of ["manualSize", "freeResize", "locked"] as const) {
            const pinned = videoNode({}, { [flag]: true });
            expect(fitVideoNodeToSource(pinned, 432, 768)).toBe(pinned);
        }
        expect(fitVideoNodeToSource(node, 0, 0)).toBe(node);
    });

    test("a small first-frame poster yields the same box as the full video", () => {
        const fromPoster = fitVideoNodeToSource(videoNode(), 225, 400);
        const fromVideo = fitVideoNodeToSource(videoNode(), 1080, 1920);
        expect(fromPoster.width).toBeCloseTo(fromVideo.width, 6);
        expect(fromPoster.height).toBeCloseTo(fromVideo.height, 6);
    });

    test("reload keeps the saved size regardless of recorded natural or first-frame size", () => {
        const fromNatural = ensureMediaNodeMinimumSize(videoNode({}, { naturalWidth: 768, naturalHeight: 1366 }));
        expect(fromNatural.width).toBe(720);
        expect(fromNatural.height).toBe(405);
        const fromPoster = ensureMediaNodeMinimumSize(videoNode({}, { videoPreview: { content: "p.png", width: 225, height: 400 } }));
        expect(fromPoster.width).toBe(720);
        expect(fromPoster.height).toBe(405);
        const unknown = videoNode();
        expect(ensureMediaNodeMinimumSize(unknown)).toBe(unknown);
    });
});
