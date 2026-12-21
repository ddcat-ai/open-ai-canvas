import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { CanvasNode } from "@/components/canvas/canvas-node";
import { CanvasNodeActionContext } from "@/components/canvas/canvas-node-action-context";
import { recoverMediaVersionDraft, unverifiedVideoVersion } from "@/lib/canvas/canvas-generation-task-sync";
import { prepareCanvasNodeForClipboard } from "@/lib/canvas/canvas-node-copy";
import { adoptMediaVersion, createNodeFromMediaVersion, currentMediaVersion, recordCommittedMediaVersion, recordReplacedMediaVersion } from "@/lib/canvas/canvas-media-versions";
import { nodeHoverToolbarTools } from "@/lib/canvas/tool-registry/definitions/node-hover-tools";
import type { ToolContext } from "@/lib/canvas/tool-registry";
import type { GenerationTask } from "@/services/api/task-center";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const noop = () => {};
function canUpgrade(node: CanvasNodeData) {
    const tool = nodeHoverToolbarTools.find((item) => item.id === "upgradeVideoDraft")!;
    return tool.applicable?.({ node, nodeMetadata: node.metadata, handlers: { onNodeUpgradeVideoDraft: noop } } as ToolContext);
}

function versions() {
    const sample = recordCommittedMediaVersion({
        id: "clip",
        type: CanvasNodeType.Video,
        title: "视频",
        position: { x: 0, y: 0 },
        width: 320,
        height: 320,
        metadata: { status: "success", storageKey: "resource:sample", taskId: "sample", videoDraftStage: "draft_ready", videoDraftSourceTaskId: "sample", videoDraftResolution: "480p", producedModel: "relay::draft", videoDraftMode: true },
    });
    const normal = recordCommittedMediaVersion({
        ...sample,
        metadata: { mediaVersions: sample.metadata?.mediaVersions, storageKey: "resource:normal", taskId: "normal", status: "success", vquality: "480p", prompt: "下一次生成", model: "relay::other", producedModel: "relay::other", videoDraftMode: false },
    });
    return { sample, normal, first: currentMediaVersion(sample)!.id, second: currentMediaVersion(normal)!.id };
}

describe("画布视频版本", () => {
    test("样片、普通视频和成片双向切换，编辑设置和旧任务绑定独立", () => {
        const { sample, normal, first, second } = versions();
        expect(canUpgrade(sample)).toBe(true);
        expect(canUpgrade(normal)).toBe(false);
        const restored = adoptMediaVersion(JSON.parse(JSON.stringify(normal)), first)!;
        expect(canUpgrade(restored)).toBe(true);
        expect(restored.metadata).toMatchObject({ storageKey: "resource:sample", videoDraftResolution: "480p", videoDraftSourceTaskId: "sample", producedModel: "relay::draft", model: "relay::other", prompt: "下一次生成", videoDraftMode: false });
        expect(restored.metadata?.taskId).toBeUndefined();
        const back = adoptMediaVersion({ ...restored, metadata: { ...restored.metadata, videoDraftError: "上次失败" } }, second)!;
        expect(canUpgrade(back)).toBe(false);
        for (const key of ["videoDraftStage", "videoDraftSourceTaskId", "videoDraftResolution", "videoDraftError"] as const) expect(back.metadata?.[key]).toBeUndefined();
        const final = recordCommittedMediaVersion({ ...back, metadata: { ...back.metadata, taskId: "final", storageKey: "resource:final", videoDraftStage: "final_ready" } });
        const finalId = currentMediaVersion(final)!.id;
        const switched = adoptMediaVersion(adoptMediaVersion(final, first)!, finalId)!;
        expect(switched.metadata?.videoDraftStage).toBe("final_ready");
        expect(canUpgrade(switched)).toBe(false);
    });

    test("提取和上传替换不会把样片关联串给其他媒体", () => {
        const { normal, first, second } = versions();
        const restored = adoptMediaVersion(normal, first)!;
        expect(prepareCanvasNodeForClipboard(restored).metadata?.videoDraftSourceTaskId).toBeUndefined();
        expect(canUpgrade(createNodeFromMediaVersion(normal, first)!)).toBe(true);
        expect(canUpgrade(createNodeFromMediaVersion(restored, second)!)).toBe(false);
        const upload = recordReplacedMediaVersion(restored, { ...restored, metadata: { ...restored.metadata, storageKey: "resource:upload" } }, "upload");
        expect(canUpgrade(upload)).toBe(false);
        expect(canUpgrade(adoptMediaVersion(upload, first)!)).toBe(true);
    });

    test("旧版本须核对同项目、成功样片任务和视频资源，晚到的回执不能覆盖当前版本", () => {
        const { normal, first, second } = versions();
        delete normal.metadata!.mediaVersions!.find((item) => item.id === first)!.generation!.videoDraft;
        const old = adoptMediaVersion(normal, first)!;
        expect(canUpgrade(old)).toBe(false);
        expect(unverifiedVideoVersion(old)?.id).toBe(first);
        expect(unverifiedVideoVersion({ ...old, metadata: { ...old.metadata, locked: true } })).toBeUndefined();
        expect(unverifiedVideoVersion({ ...old, metadata: { ...old.metadata, taskId: "another-task" } })).toBeUndefined();
        const task: GenerationTask = {
            id: "sample",
            projectId: "canvas",
            type: "canvas_video",
            status: "succeeded",
            providerRequestId: "provider",
            prompt: "",
            attempts: 1,
            createdAt: "",
            updatedAt: "",
            inputJson: JSON.stringify({ mode: "video", metadata: { videoDraft: true } }),
            resultJson: JSON.stringify({ video: { storageKey: "resource:sample" } }),
        };
        const recover = (node: CanvasNodeData, changes: Partial<GenerationTask> = {}) => recoverMediaVersionDraft(node, first, "canvas", { ...task, ...changes }, "480p");
        for (const changes of [{ projectId: "other" }, { id: "other" }, { status: "failed" as const }, { providerRequestId: "" }, { inputJson: "{}" }, { resultJson: "{}" }, { resultJson: JSON.stringify({ video: { storageKey: "resource:normal" } }) }]) {
            expect(recover(old, changes)).toBe(old);
        }
        const newer = adoptMediaVersion(old, second)!;
        expect(unverifiedVideoVersion(newer)).toBeUndefined();
        expect(recover(newer)).toBe(newer);
        const restored = recover(old);
        expect(unverifiedVideoVersion(restored)).toBeUndefined();
        expect(canUpgrade(restored)).toBe(true);
        expect(restored.metadata?.taskId).toBeUndefined();
        expect(canUpgrade(adoptMediaVersion(adoptMediaVersion(restored, second)!, first)!)).toBe(true);
    });

    test("版本按钮使用媒体标签的固定对比度，并保留历史图标和可访问名称", () => {
        const { normal } = versions();
        const html = renderToStaticMarkup(
            <CanvasNodeActionContext.Provider value={{ openMediaVersions: noop }}>
                <CanvasNode
                    data={normal}
                    scale={1}
                    isSelected={false}
                    isRelated={false}
                    isFocusRelated={false}
                    isConnectionTarget={false}
                    showImageInfo={false}
                    onMouseDown={noop}
                    onHoverStart={noop}
                    onHoverEnd={noop}
                    onConnectStart={noop}
                    onResize={noop}
                    onContentChange={noop}
                    onContextMenu={noop}
                />
            </CanvasNodeActionContext.Provider>,
        );
        const badge = html.match(/<button[^>]*aria-label="当前 V2，共 2 个版本，打开版本历史"[^>]*>.*?<\/button>/s)?.[0];
        expect(badge).toContain("canvas-node-resource-label");
        expect(badge).toContain("lucide-history");
        expect(badge).toContain("V2/2");
        expect(badge).not.toContain(")d9");
    });
});
