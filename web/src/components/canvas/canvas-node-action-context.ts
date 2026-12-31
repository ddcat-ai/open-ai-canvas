import { createContext, useCallback, useContext, useInsertionEffect, useRef } from "react";

import type { CanvasNodeData, CanvasNodeMetadata } from "@/types/canvas";

// 批次子图操作条（下载/创建副本/删除）与主图位下载需要调用画布级动作，
// 但画布节点经 CanvasProjectWorldLayers 渲染、不便逐个透传 handler，
// 通过 Context 注入，避免改动 world-layers。无 Provider 时静默降级为 no-op。
export type CanvasNodeActionContextValue = {
    upload?: (node: CanvasNodeData) => void;
    download?: (node: CanvasNodeData) => void;
    duplicate?: (node: CanvasNodeData) => void;
    deleteNode?: (node: CanvasNodeData) => void;
    /** 合并式更新节点 metadata；扩展节点（如调色）在自己的面板里改参数时用。 */
    updateMetadata?: (nodeId: string, patch: CanvasNodeMetadata) => void;
    /** 更新单个节点；媒体尺寸回写使用它，避免触发全量节点时间戳归并。 */
    updateNode?: (nodeId: string, update: (node: CanvasNodeData) => CanvasNodeData) => void;
    /** 图层管理需要读取子层名称和缩略图，不把完整节点列表透传到每个画布节点。 */
    getNode?: (nodeId: string) => CanvasNodeData | undefined;
    /** 合并延迟提交媒体测量结果，避免首屏图片同时解码时反复刷新画布。 */
    updateMediaNode?: (nodeId: string, update: (node: CanvasNodeData) => CanvasNodeData) => void;
    /** 改节点宽高；图片首次量到真实尺寸后按比例校正节点用。 */
    resizeNode?: (nodeId: string, size: { width: number; height: number }) => void;
    /** 打开节点级肖像排查工作台；任务生命周期由画布页面持有。 */
    /** 打开节点级 AI 审美批改报告。 */
    openArtCritique?: (node: CanvasNodeData) => void;
    /** 全景节点导出截图：上传 dataUrl 并在源节点右侧创建派生图片节点。 */
    addPanoramaCaptureNode?: (node: CanvasNodeData, dataUrl: string, title: string) => Promise<void> | void;
    extractLayerMaterials?: (node: CanvasNodeData) => Promise<void> | void;
    /** 展开或收起图片组的画布子节点。 */
    toggleBatchExpanded?: (rootId: string) => void;
    /** 打开媒体版本面板；只读页面不提供，节点角标随之隐藏。 */
    openMediaVersions?: (node: CanvasNodeData) => void;
    /** 短剧侧已有更新版本的节点（关联短剧的精修画布）；集合内容不变时引用保持不变。 */
    dramaStaleNodeIds?: ReadonlySet<string>;
    /** 把节点换成短剧当前的媒体，原画面进入版本历史。 */
    refreshFromDrama?: (node: CanvasNodeData) => void;
};

export const CanvasNodeActionContext = createContext<CanvasNodeActionContextValue>({});

export function useCanvasNodeActions() {
    return useContext(CanvasNodeActionContext);
}

// 仅用于事件入口。是否有操作权限以及渲染时的读值仍由原有 props 和 Context 决定。
// 同一次提交中的子组件布局回调也必须读取已提交的新实现。
export function useCanvasNodeEvent(handler: (node: CanvasNodeData) => void) {
    const current = useRef<typeof handler | null>(null);
    useInsertionEffect(() => {
        current.current = handler;
        return () => {
            current.current = null;
        };
    }, [handler]);
    return useCallback((node: CanvasNodeData) => current.current?.(node), []);
}
