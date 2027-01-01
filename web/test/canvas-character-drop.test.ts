import { expect, test } from "bun:test";
import { resolve } from "node:path";
import { canBindCharacterMedia, findCharacterMediaDrop } from "@/lib/canvas/canvas-character-drop";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const image: CanvasNodeData = { id: "image", title: "人物", type: CanvasNodeType.Image, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey: "resource:image", status: "success" } };
const character: CanvasNodeData = { ...image, id: "character", position: { x: 300, y: 0 }, metadata: { workflowKind: "character", characterAssetId: "asset" } };

test("image and audio hit only a character's bounds; multi-selection is ordinary dragging", () => {
    expect(findCharacterMediaDrop([image, character], [image.id], { x: 350, y: 50 })?.target.id).toBe(character.id);
    expect(findCharacterMediaDrop([image, character], [image.id], { x: 250, y: 50 })).toBeNull();
    expect(findCharacterMediaDrop([image, character], [image.id, "other"], { x: 350, y: 50 })).toBeNull();
    expect(canBindCharacterMedia({ ...image, type: CanvasNodeType.Audio }, character)).toBe(true);
    expect(canBindCharacterMedia({ ...image, type: CanvasNodeType.Video }, character)).toBe(false);
});

test("empty, loading, failed, locked and fixed-version cards cannot receive bindings", () => {
    for (const metadata of [{}, { ...image.metadata, status: "loading" as const }, { ...image.metadata, status: "error" as const }, { ...image.metadata, locked: true }]) {
        expect(canBindCharacterMedia({ ...image, metadata }, character)).toBe(false);
    }
    for (const metadata of [
        { ...character.metadata, locked: true },
        { ...character.metadata, characterVersionPolicy: "pinned" as const },
        { ...character.metadata, characterAssetId: "" },
    ]) {
        expect(canBindCharacterMedia(image, { ...character, metadata })).toBe(false);
    }
});

test("dragging a collapsed deck binds its selected card; expanded deck binds its primary", () => {
    const first = { ...image, metadata: { ...image.metadata, batchRootId: "root" } };
    const second = { ...first, id: "second", metadata: { ...first.metadata, storageKey: "resource:second" } };
    const root = { ...image, id: "root", metadata: { isBatchRoot: true, batchChildIds: [first.id, second.id], primaryImageId: first.id } };
    expect(findCharacterMediaDrop([root, first, second, character], [root.id], { x: 350, y: 50 }, { root: second.id })?.source.id).toBe(second.id);
    expect(findCharacterMediaDrop([{ ...root, metadata: { ...root.metadata, imageBatchExpanded: true } }, first, second, character], [root.id], { x: 350, y: 50 }, { root: second.id })?.source.id).toBe(first.id);
});

test("real drag controller preserves source positions on binding and clears feedback on cancel", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-character-drop.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 20000 });
    if (result.exitCode !== 0) throw new Error(new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr));
    expect(result.exitCode).toBe(0);
});
