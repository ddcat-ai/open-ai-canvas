import { App } from "antd";
import { useEffect, type RefObject } from "react";

import { recoverMediaVersionDraft, unverifiedVideoVersion } from "@/lib/canvas/canvas-generation-task-sync";
import { videoDraftCapabilityFor } from "@/lib/model-capabilities";
import { queryGenerationTask } from "@/services/api/task-center";
import { canvasEditLeases } from "@/services/canvas-edit-leases";
import type { AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData } from "@/types/canvas";

/** 只在打开历史视频的操作面板时核实原任务，避免加载画布时逐个查询。 */
export function useCanvasVideoDraftRecovery(projectId: string, node: CanvasNodeData | null, config: AiConfig, nodesRef: RefObject<CanvasNodeData[]>, setNodes: (nodes: CanvasNodeData[]) => void) {
    const { message } = App.useApp();
    const version = unverifiedVideoVersion(node);
    const nodeId = node?.id;
    const versionId = version?.id;
    const taskId = version?.generation?.taskId;
    const model = version?.generation?.producedModel || version?.generation?.model;
    const resolution = model && videoDraftCapabilityFor(config, model)?.resolution;

    useEffect(() => {
        if (!projectId || !nodeId || !versionId || !taskId || !resolution) return;
        const controller = new AbortController();
        const { signal } = controller;
        void queryGenerationTask(taskId, { signal })
            .then((task) => {
                if (signal.aborted) return;
                const live = nodesRef.current.find((item) => item.id === nodeId);
                if (!live) return;
                const restored = recoverMediaVersionDraft(live, versionId, projectId, task, resolution);
                if (restored === live || !canvasEditLeases.input(projectId, nodeId)) return;
                setNodes(nodesRef.current.map((item) => (item.id === nodeId ? restored : item)));
            })
            .catch(() => {
                if (!signal.aborted) message.warning("暂时无法核实该视频版本的样片状态");
            });
        return () => controller.abort();
    }, [message, nodeId, nodesRef, projectId, resolution, setNodes, taskId, versionId]);
}
