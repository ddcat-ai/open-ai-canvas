import { afterEach, describe, expect, mock, spyOn, test } from "bun:test";
import { message } from "antd";

import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { defaultModelCapabilityConfig } from "@/lib/model-capabilities";
import { handleListGenerate, parseListModeJson, parseStoryboardJson, requestedListRowCount } from "@/pages/canvas/list-mode-generator";
import * as generation from "@/services/api/generation-task";
import { createModelChannel, defaultConfig } from "@/stores/use-config-store";
import { CanvasNodeType } from "@/types/canvas";

afterEach(() => mock.restore());

test("extracts the requested row count from natural language", () => {
    expect(requestedListRowCount("帮我生成5个卖点")).toBe(5);
    expect(requestedListRowCount("请写十条小红书标题")).toBe(10);
    expect(requestedListRowCount("分析这张图")).toBeUndefined();
});

describe("list mode response parsing", () => {
    test("rejects invalid rows instead of creating an empty success table", () => {
        for (const rows of [[], [null, 1, "bad", []]]) {
            expect(parseListModeJson(JSON.stringify({ columns: ["detail"], rows }))).toBeNull();
            expect(parseStoryboardJson(JSON.stringify({ rows }))).toBeNull();
        }
    });

    test("does not turn missing or invalid timestamps into a first-frame request", () => {
        for (const time of [null, "", " ", false, -1, "invalid"]) {
            const parsed = parseStoryboardJson(JSON.stringify({ rows: [{ plotDescription: "shot", keyframeTimeSeconds: time }] }));
            expect(parsed?.rows[0].keyframeTimeMs).toBeUndefined();
        }
        expect(parseStoryboardJson('{"rows":[{"keyframeTimeSeconds":0}]}')?.rows[0].keyframeTimeMs).toBe(0);
    });
    test("parses plain JSON", () => {
        expect(parseListModeJson('{"columns":["卖点"],"rows":[{"卖点":"轻便"}]}')).toEqual({
            columns: ["卖点"],
            rows: [{ 卖点: "轻便" }],
        });
    });

    test("parses markdown JSON with surrounding explanation", () => {
        expect(parseListModeJson('结果如下：\n```json\n{"columns":["标题"],"rows":[{"标题":"新品"}]}\n```\n')).toEqual({
            columns: ["标题"],
            rows: [{ 标题: "新品" }],
        });
    });

    test("normalizes duplicate columns and non-string cells", () => {
        expect(parseListModeJson('{"columns":["卖点","卖点","细节"],"rows":[{"卖点":["轻","薄"],"细节":123}]}')).toEqual({
            columns: ["卖点", "细节"],
            rows: [{ 卖点: "轻、薄", 细节: "123" }],
        });
    });

    test("rejects malformed responses", () => {
        expect(parseListModeJson("模型暂时无法分析")).toBeNull();
        expect(parseListModeJson('{"columns":[],"rows":[]}')).toBeNull();
    });

    test("parses a storyboard response and derives generation prompts", () => {
        const result = parseStoryboardJson('```json\n{"title":"拆解","rows":[{"durationSeconds":3,"plotDescription":"产品推近","motion":"缓慢推进","keyframeTimeSeconds":1.5}]}\n```');
        expect(result?.title).toBe("拆解");
        expect(result?.rows[0]).toMatchObject({ durationSeconds: 3, plotDescription: "产品推近", motion: "缓慢推进", videoMotionPrompt: "产品推近；缓慢推进", keyframeTimeMs: 1500 });
    });

    test("only links consecutive source shots with an explicit boolean continuation", () => {
        const rows = [
            { id: "model-shot", continueFromPrevious: true, sourceStartSeconds: 0, sourceEndSeconds: 2.4, keyframeTimeSeconds: 1.25 },
            { continueFromPrevious: true, continuityFromRowId: "guessed" },
            { continueFromPrevious: false },
            { continuityFromRowId: "model-shot" },
            { continueFromPrevious: "true" },
            null,
            { continueFromPrevious: true, shotNumber: 42 },
            { continueFromPrevious: true },
        ];
        const result = parseStoryboardJson(JSON.stringify({ rows }))!.rows;
        expect(result).toHaveLength(7);
        expect(result[0].id).not.toBe("model-shot");
        expect(result[0]).toMatchObject({ sourceStartMs: 0, sourceEndMs: 2400, keyframeTimeMs: 1250 });
        expect(result.map((row) => row.shotNumber)).toEqual([1, 2, 3, 4, 5, 42, 7]);
        expect(result.map((row) => row.continuityFromRowId)).toEqual([undefined, result[0].id, undefined, undefined, undefined, undefined, result[5].id]);
    });
});

test("writes director fields and the linked ending to the generated video batch prompt", async () => {
    const capabilityConfig = defaultModelCapabilityConfig();
    capabilityConfig.text!.references.maxVideos = 1;
    const channel = createModelChannel({ id: "studio", models: ["reader"], modelCosts: [{ model: "reader", capability: "text", billingMode: "token", unitPriceMicrocredits: 1, capabilityConfig }] });
    const source = createCanvasNode(CanvasNodeType.Text, { x: 0, y: 0 }, { model: "studio::reader" });
    let nodes = [source];
    const upstream = spyOn(generation, "runBackendGenerationTask").mockResolvedValue({
        text: JSON.stringify({
            rows: [
                { shotNumber: 8, videoMotionPrompt: "来人退半步", continuityOut: "来人停在案右，掌心朝上" },
                {
                    continueFromPrevious: true,
                    videoMotionPrompt: "递过样纸",
                    shotSize: "近景",
                    camera: "过肩",
                    motion: "随手横摇",
                    performanceBlocking: "掌缘轻压纸角",
                    lightingAndAtmosphere: "窗侧冷光",
                    dialogue: "接好了。",
                    audioEffects: "纸响",
                    timeBeats: "先停后接",
                    continuityOut: "纸角落进掌心",
                },
                { videoMotionPrompt: "切到院门外" },
            ],
        }),
    });
    spyOn(message, "success").mockImplementation((() => () => {}) as typeof message.success);
    spyOn(message, "error").mockImplementation((error) => {
        throw new Error(String(error));
    });

    await handleListGenerate({
        sourceNodeId: source.id,
        prompt: "拆解视频 https://video.example/scene.mp4",
        nodes,
        connections: [],
        config: { ...defaultConfig, channels: [channel] },
        projectId: "project",
        setNodes: (update) => {
            nodes = update(nodes);
        },
        setConnections: () => {},
        setRunningNodeId: () => {},
        setDialogNodeId: () => {},
    });

    expect(upstream).toHaveBeenCalledTimes(1);
    const table = nodes[1].metadata!.batchTable!;
    expect(table.storyboardRows?.map((row) => row.shotNumber)).toEqual([1, 2, 3]);
    expect(table.storyboardRows?.[1].continuityFromRowId).toBe(table.rows[0].id);
    expect(table.rows[1].prompt.split("\n")).toEqual([
        "递过样纸",
        "景别：近景",
        "机位：过肩",
        "运动：随手横摇",
        "光线与氛围：窗侧冷光",
        "表演调度：掌缘轻压纸角",
        "节拍：先停后接",
        "台词/旁白：接好了。",
        "音效：纸响",
        "落幅：纸角落进掌心",
        "承接上镜：来人停在案右，掌心朝上",
    ]);
    expect(table.rows[2].prompt).toBe("切到院门外");
});
