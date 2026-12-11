import { expect, test } from "bun:test";
import { resolve } from "node:path";
import { imageUpscaleQuoteRequest, imageUpscaleSource, imageUpscaleTaskInput, listImageUpscaleModels } from "../src/lib/canvas/canvas-image-upscale";
import { resolveImageUpscaleProfile, type ImageParameter } from "../src/lib/image-parameters";
import { defaultImageCapabilityConfig } from "../src/lib/model-capabilities";
import { prepareBackendGenerationTask } from "../src/services/api/generation-task";
import type { GenerationTask } from "../src/services/api/task-center";
import { createModelChannel, defaultConfig, encodeChannelModel, selectableModelsByCapability } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

const parameters: ImageParameter[] = [
    { name: "scale", label: "放大倍数", type: "integer", values: [2, 4], default: 2 },
    { name: "targetResolution", label: "目标分辨率", type: "string", values: ["2K", "4K"], default: "2K" },
    { name: "upscaleModel", label: "模型选择", type: "string", values: ["detail", "anime"], required: true },
];

test("canvas upscale sends a single declared sizing method to the chosen system channel", async () => {
    const image = resolveImageUpscaleProfile(defaultImageCapabilityConfig(), parameters, "hd");
    const channel = (id: string, available = true) =>
        createModelChannel({
            id,
            scope: "system",
            models: ["hd"],
            modelCosts: [{ model: "hd", capability: "image", protocol: "fixture-upscale", capabilityConfig: { version: 1, image }, available, unitPriceMicrocredits: 0 }],
        });
    const config = { ...defaultConfig, size: "3:2", imageResolution: "1k", imageParameters: '{"count":5}', channels: [channel("first"), channel("second"), channel("offline", false)] };
    const model = encodeChannelModel("second", "hd");
    expect(listImageUpscaleModels(config)).toEqual([encodeChannelModel("first", "hd"), model]);
    expect(selectableModelsByCapability(config, "image")).toEqual([]);

    for (const selection of [
        { name: "scale", value: 4 },
        { name: "targetResolution", value: "4K" },
    ]) {
        const params = { model, upscaleModel: "anime", selection };
        const task = await prepareBackendGenerationTask(imageUpscaleTaskInput({ config, params, source: { id: "source", name: "source.png", type: "image/png", dataUrl: "", storageKey: "resource:a" }, projectId: "p", nodeId: "result" }));
        expect(task.operation).toBe("upscale");
        const taskConfig = task.input?.config as Record<string, unknown> | undefined;
        expect(taskConfig).toMatchObject({ channelId: "second", model: "hd", count: "1" });
        const options = { [selection.name]: selection.value, upscaleModel: "anime" };
        expect(taskConfig?.imageParameters).toEqual(options);
        expect(imageUpscaleQuoteRequest(config, params)).toMatchObject({ channelId: "second", modelKey: "hd", intent: { options } });
    }
});

test("canvas upscale reruns use the submitted resource after the source node changes", () => {
    const record = { model: "upscale", sourceNodeId: "source" };
    const changed: CanvasNodeData = { id: "source", type: CanvasNodeType.Image, title: "替换的图片", width: 400, height: 250, position: { x: 0, y: 0 }, metadata: { storageKey: "resource:replacement" } };
    const task: GenerationTask = {
        id: "initial-task",
        type: "canvas_image",
        status: "succeeded",
        prompt: "图片高清",
        attempts: 1,
        createdAt: "",
        updatedAt: "",
        inputJson: '{"sourceResourceId":"original"}',
    };
    expect(imageUpscaleSource(record, changed, task)).toMatchObject({ id: record.sourceNodeId, storageKey: "resource:original" });
    expect(imageUpscaleSource({ ...record, sourceResourceId: "original" })).toMatchObject({ storageKey: "resource:original" });
    expect(imageUpscaleSource(record, changed, { ...task, inputJson: "{}" })).toBeNull();
    expect(imageUpscaleSource(record, changed)).toMatchObject({ storageKey: "resource:replacement" });
});

test("the upscale dialog displays preset choices and switches between sizing methods", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-image-upscale-dialog.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 30000);
