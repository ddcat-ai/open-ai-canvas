import { describe, expect, test } from "bun:test";

import { buildNodeGenerationContext } from "../src/components/canvas/canvas-node-generation";
import { attachNodeToStoryboardRow, createCanvasNode, createStoryboardRow, storyboardRowMediaDraft, storyboardRowVideoPrompt, syncStoryboardMediaNode } from "../src/lib/canvas/canvas-project-domain";
import { reconcileStoryboardTargetConnections } from "../src/lib/canvas/canvas-storyboard-materializer";
import { nodeGenerationPrompt, synchronizeGenerationSpec } from "../src/lib/canvas/generation-contract";
import { CanvasNodeType } from "../src/types/canvas";

describe("storyboard row video prompt assembly", () => {
    test("compiles the same image and video constraints when a primary prompt is present", () => {
        const previous = createStoryboardRow(1, { id: "exit", continuityOut: "水利局长位于案外" });
        const row = createStoryboardRow(2, {
            continuityFromRowId: previous.id,
            imageGenerationPrompt: "双人中景",
            videoMotionPrompt: "双人中景",
            shotSize: "中景",
            camera: "案外过肩",
            motion: "沿视线横摇",
            lightingAndAtmosphere: "斜窗冷光",
            performanceBlocking: "来人伸手又收回",
            timeBeats: "最后半秒放下手",
            dialogue: "无对白",
            audioEffects: "桌沿轻响",
            continuityOut: "局长已退到门口",
        });
        const rows = [previous, row];
        expect(storyboardRowMediaDraft(row, rows, "image").prompt).toBe("双人中景\n机位：案外过肩\n光线与氛围：斜窗冷光\n表演调度：来人伸手又收回\n承接上镜：水利局长位于案外");
        expect(storyboardRowMediaDraft(row, rows, "video").prompt).toBe("双人中景\n机位：案外过肩\n运动：沿视线横摇\n光线与氛围：斜窗冷光\n表演调度：来人伸手又收回\n节拍：最后半秒放下手\n音效：桌沿轻响\n落幅：局长已退到门口\n承接上镜：水利局长位于案外");
    });

    test("combines motion prompt with dialogue and audio effects while skipping empty placeholders and duplicates", () => {
        const fullRow = createStoryboardRow(1, {
            videoMotionPrompt: "镜头从铁桥缓慢推近，雨丝飘落",
            dialogue: "深蓝 VO：第二百年，人类造网络，网络替人跑腿。",
            audioEffects: "暴雨声渐起、密集的外卖派单提示音",
        });
        expect(storyboardRowVideoPrompt(fullRow)).toBe(["镜头从铁桥缓慢推近，雨丝飘落", "台词/旁白：深蓝 VO：第二百年，人类造网络，网络替人跑腿。", "音效：暴雨声渐起、密集的外卖派单提示音"].join("\n"));

        const placeholderRow = createStoryboardRow(2, {
            plotDescription: "霓虹街口骑手急刹",
            dialogue: "无台词",
            audioEffects: "—",
        });
        expect(storyboardRowVideoPrompt(placeholderRow)).toBe("霓虹街口骑手急刹");

        const deduplicatedRow = createStoryboardRow(3, {
            videoMotionPrompt: "特写角色抬头说「快走！」，远处雷声轰鸣",
            dialogue: "快走！",
            audioEffects: "雷声轰鸣",
        });
        expect(storyboardRowVideoPrompt(deduplicatedRow)).toBe("特写角色抬头说「快走！」，远处雷声轰鸣");

        const missingVisualRow = createStoryboardRow(4, {
            dialogue: "只有台词没有画面",
            audioEffects: "风声",
        });
        expect(storyboardRowVideoPrompt(missingVisualRow)).toBe("");
    });

    test("attaching a storyboard row to a video node syncs dialogue, audio effects, references and generationSpec", () => {
        const row = createStoryboardRow(5, {
            id: "shot-5",
            durationSeconds: 8,
            videoMotionPrompt: "固定高机位俯拍大桥，画面从黄昏过渡到暴雨夜",
            dialogue: "旁白：时间向前推进了一百年。",
            audioEffects: "汽笛声渐变为暴雨声",
            assetBindings: [{ nodeId: "era-frame", role: "environment", priority: 90 }],
        });
        const script = createCanvasNode(
            CanvasNodeType.Script,
            { x: 0, y: 0 },
            {
                storyboard: {
                    rows: [row],
                    visibleColumns: ["shotNumber", "durationSeconds", "videoMotionPrompt", "dialogue", "assets"],
                    referenceNodeIds: [],
                },
            },
        );
        const eraFrame = {
            ...createCanvasNode(CanvasNodeType.Image, { x: -400, y: 0 }, { content: "data:image/png;base64,AA==" }),
            id: "era-frame",
        };
        const existingVideo = synchronizeGenerationSpec(createCanvasNode(CanvasNodeType.Video, { x: 600, y: 0 }, { composerContent: "旧提示词", seconds: "5" }), { composerContent: "旧提示词", seconds: "5" });

        const nextNodes = attachNodeToStoryboardRow([eraFrame, script, existingVideo], {
            fromNodeId: script.id,
            toNodeId: existingVideo.id,
            fromHandleId: "row:shot-5",
        });
        const updatedVideo = nextNodes.find((item) => item.id === existingVideo.id)!;
        const expectedComposer = ["参考资产：@[node:era-frame]", "固定高机位俯拍大桥，画面从黄昏过渡到暴雨夜", "台词/旁白：旁白：时间向前推进了一百年。", "音效：汽笛声渐变为暴雨声"].join("\n");

        expect(updatedVideo.title).toBe("镜头 5 · 视频");
        expect(updatedVideo.metadata?.composerContent).toBe(expectedComposer);
        expect(nodeGenerationPrompt(updatedVideo)).toBe(expectedComposer);
        expect(updatedVideo.metadata?.generationSpec?.options.durationSeconds).toBe(8);

        // 草稿保留资产身份，生成时再按实际连线槽位编译图片编号，台词和音效不丢失。
        const updatedScript = nextNodes.find((item) => item.id === script.id)!;
        const connections = reconcileStoryboardTargetConnections([], updatedScript, row, updatedVideo.id, [eraFrame.id]);
        const context = buildNodeGenerationContext(updatedVideo.id, nextNodes, connections, nodeGenerationPrompt(updatedVideo), [], true);
        expect(context.prompt).toBe(expectedComposer.replace("@[node:era-frame]", "@图片1"));
        expect(context.referenceImageSlots.map((slot) => slot.nodeId)).toEqual([eraFrame.id]);
        expect(context.referenceImages).toHaveLength(1);
        expect(context.referenceImages[0].dataUrl).toBe("data:image/png;base64,AA==");
    });

    test("preserves committed prompt snapshot when updating an existing generated video", () => {
        const committed = synchronizeGenerationSpec(
            createCanvasNode(
                CanvasNodeType.Video,
                { x: 0, y: 0 },
                {
                    content: "https://example.com/shot.mp4",
                    prompt: "首版已提交提示词",
                    composerContent: "首版已提交提示词",
                    seconds: "6",
                },
            ),
            { composerContent: "首版已提交提示词", seconds: "6" },
        );
        const synced = syncStoryboardMediaNode(committed, {
            ...committed.metadata,
            prompt: "新版运动\n台词/旁白：你好",
            composerContent: "新版运动\n台词/旁白：你好",
            seconds: "10",
        });

        expect(synced.metadata?.prompt).toBe("首版已提交提示词");
        expect(synced.metadata?.composerContent).toBe("新版运动\n台词/旁白：你好");
        expect(nodeGenerationPrompt(synced)).toBe("新版运动\n台词/旁白：你好");
        expect(synced.metadata?.generationSpec?.options.durationSeconds).toBe(10);
    });

    test("applies the explicitly linked previous shot's latest ending to image and video drafts", () => {
        const handoff = createStoryboardRow(1, { id: "handoff", continuityOut: "B 左手拿红信。\n窗边逆光。" });
        const opening = createStoryboardRow(2, { id: "opening", continuityFromRowId: handoff.id, imageGenerationPrompt: "近景拆信", videoMotionPrompt: "打开信封", dialogue: "到了。", imagePromptTemplateVariables: { 首帧构图: "近景" } });
        const cut = createStoryboardRow(3, { plotDescription: "多年后" });
        const rows = [handoff, opening, cut];
        const block = "承接上镜：B 左手拿红信。\n窗边逆光。";
        const frame = storyboardRowMediaDraft(opening, rows, "image");
        expect(frame.prompt).toBe(`近景拆信\n${block}`);
        expect(frame.promptTemplateVariables).toEqual({ 首帧构图: "近景", continuityFromPreviousShot: handoff.continuityOut });
        expect(storyboardRowMediaDraft(opening, rows, "video").prompt).toBe(`打开信封\n台词/旁白：到了。\n${block}`);
        expect(storyboardRowMediaDraft(cut, rows, "video").prompt).toBe("多年后");
        expect(storyboardRowMediaDraft({ ...opening, imageGenerationPrompt: frame.prompt }, rows, "image").prompt).toBe(frame.prompt);
        expect(storyboardRowMediaDraft({ ...opening, imageGenerationPrompt: `手写稿说${block}用于定调。` }, rows, "image").prompt).toEndWith(`\n${block}`);
        expect(storyboardRowMediaDraft(opening, [{ ...handoff, continuityOut: "B 右手拿蓝信。" }, opening], "image").prompt).toBe("近景拆信\n承接上镜：B 右手拿蓝信。");
        expect(storyboardRowMediaDraft(opening, [handoff, cut, opening], "image").prompt).toBe("近景拆信");
        expect(storyboardRowMediaDraft(opening, [opening, cut], "image").prompt).toBe("近景拆信");
        expect(storyboardRowMediaDraft({ ...opening, imageGenerationPrompt: "" }, rows, "image").prompt).toBe("");
        expect(opening.imageGenerationPrompt).toBe("近景拆信");
        expect(opening.imagePromptTemplateVariables).toEqual({ 首帧构图: "近景" });
    });

    test("storyboard row handle feeds structured shot text to non-media targets without polluting image or video nodes", () => {
        const row = createStoryboardRow(2, {
            id: "shot-2",
            durationSeconds: 6,
            plotDescription: "实验室屏幕亮起",
            dialogue: "许望舒：去吧。",
            audioEffects: "清脆的机械键盘回车声",
            videoMotionPrompt: "缓慢推向终端屏幕",
        });
        const script = createCanvasNode(
            CanvasNodeType.Script,
            { x: 0, y: 0 },
            {
                storyboard: {
                    rows: [row],
                    visibleColumns: ["shotNumber", "durationSeconds", "videoMotionPrompt", "dialogue", "assets"],
                    referenceNodeIds: [],
                },
            },
        );
        const textTarget = createCanvasNode(CanvasNodeType.Text, { x: 500, y: 0 }, {});
        const imageTarget = createCanvasNode(CanvasNodeType.Image, { x: 500, y: 300 }, {});
        const videoTarget = createCanvasNode(CanvasNodeType.Video, { x: 500, y: 600 }, {});

        const textContext = buildNodeGenerationContext(textTarget.id, [script, textTarget], [{ id: "c-text", fromNodeId: script.id, toNodeId: textTarget.id, fromHandleId: "row:shot-2" }], "根据该分镜扩写旁白台本", []);
        expect(textContext.textCount).toBe(1);
        expect(textContext.prompt).toContain("台词/旁白：许望舒：去吧。");
        expect(textContext.prompt).toContain("音效：清脆的机械键盘回车声");

        const imageContext = buildNodeGenerationContext(imageTarget.id, [script, imageTarget], [{ id: "c-img", fromNodeId: script.id, toNodeId: imageTarget.id, fromHandleId: "row:shot-2" }], "实验室屏幕亮起", []);
        expect(imageContext.textCount).toBe(0);
        expect(imageContext.prompt).toBe("实验室屏幕亮起");

        const videoPrompt = storyboardRowVideoPrompt(row);
        const videoContext = buildNodeGenerationContext(videoTarget.id, [script, videoTarget], [{ id: "c-vid", fromNodeId: script.id, toNodeId: videoTarget.id, fromHandleId: "row:shot-2" }], videoPrompt, [], true);
        expect(videoContext.textCount).toBe(0);
        expect(videoContext.prompt).toBe(videoPrompt);
    });

    test("saved rows with only a video prompt can continue a shot with no recorded exit", () => {
        const rows = JSON.parse('[{"id":"letter","plotDescription":"递信"},{"id":"open","videoMotionPrompt":"拆信","continuityFromRowId":"letter"}]');
        expect(storyboardRowMediaDraft(rows[1], rows, "video").prompt).toBe("拆信");
        expect(storyboardRowMediaDraft(rows[1], rows, "image").prompt).toBe("");
    });
});
