/**
 * 批量生成结果卡的数据：把批次里已成功的条目对应到画布节点，取出封面、比例和可播放的节点对象。
 * 结果卡留在对话时间线里，条目陆续成功时逐条出现。
 */
import { canvasNodeVideoPreviewUrl } from "@/lib/canvas/canvas-media-preview";
import { agentMediaBatchResultTitle, agentMediaBatchResults, agentMediaBatchWithResults, type CloudAgentMediaBatchItem } from "@/lib/canvas/cloud-agent-media-batch";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

export type AgentMediaResultKind = "image" | "video" | "audio" | "other";

export type AgentMediaResultItem = {
    nodeId: string;
    title: string;
    kind: AgentMediaResultKind;
    /** 封面：视频取首帧、图片取内容；音频没有封面，节点不在当前画布上时也为空。 */
    coverUrl: string;
    /** 节点的宽高比，结果卡按它排网格；取不到时由卡片回退 4:3。 */
    aspectRatio?: number;
    /** 只有视频条目持有节点，卡内播放要用它解析可播放地址。 */
    node?: CanvasNodeData;
};

export type AgentMediaResult = {
    /** 所在的批次消息 id，时间线按它找到对应的结果卡。 */
    id: string;
    title: string;
    items: AgentMediaResultItem[];
};

type MediaResultSource = { id: string; mediaBatch?: unknown };

const KIND_BY_NODE_TYPE: Partial<Record<CanvasNodeData["type"], AgentMediaResultKind>> = { [CanvasNodeType.Image]: "image", [CanvasNodeType.Video]: "video", [CanvasNodeType.Audio]: "audio" };
const KIND_BY_MODE: Record<string, AgentMediaResultKind> = { image: "image", video: "video", audio: "audio" };
/** 竖屏 9:16 到宽银幕 21:9 之间保持原比例；更极端的素材按边界值裁切显示，不让图块变成一条细缝。 */
const ASPECT_RATIO_RANGE: readonly [number, number] = [9 / 16, 21 / 9];

function buildMediaResultItem(item: CloudAgentMediaBatchItem, node: CanvasNodeData | undefined, mode: string): AgentMediaResultItem {
    const kind = (node && KIND_BY_NODE_TYPE[node.type]) || KIND_BY_MODE[mode] || "other";
    const width = node?.metadata?.naturalWidth || node?.width || 0;
    const height = node?.metadata?.naturalHeight || node?.height || 0;
    return {
        nodeId: item.nodeId,
        title: node?.title?.trim() || item.title || "未命名",
        kind,
        coverUrl: node && kind === "video" ? canvasNodeVideoPreviewUrl(node) : node && kind === "image" ? node.metadata?.previewContent || node.metadata?.content || "" : "",
        ...(width > 0 && height > 0 ? { aspectRatio: Math.min(ASPECT_RATIO_RANGE[1], Math.max(ASPECT_RATIO_RANGE[0], width / height)) } : {}),
        // 其余条目不持有节点：画布上拖动它们不会让面板重渲染。
        ...(node && kind === "video" ? { node } : {}),
    };
}

export function buildAgentMediaResults(messages: readonly MediaResultSource[], canvasNodes: readonly CanvasNodeData[] | undefined): AgentMediaResult[] {
    const results: AgentMediaResult[] = [];
    for (const message of messages) {
        const batch = agentMediaBatchWithResults(message.mediaBatch);
        if (!batch) continue;
        results.push({
            id: message.id,
            title: agentMediaBatchResultTitle(batch),
            items: agentMediaBatchResults(batch).map((item) =>
                buildMediaResultItem(
                    item,
                    canvasNodes?.find((node) => node.id === item.nodeId),
                    batch.mode,
                ),
            ),
        });
    }
    return results;
}

/** 可播放地址只由这三个字段决定；拖动节点会换节点对象，但不会换地址。 */
function samePlaybackSource(left: CanvasNodeData | undefined, right: CanvasNodeData | undefined): boolean {
    return left?.metadata?.content === right?.metadata?.content && left?.metadata?.storageKey === right?.metadata?.storageKey && left?.metadata?.importSource?.provider === right?.metadata?.importSource?.provider;
}

function sameMediaResultItem(left: AgentMediaResultItem, right: AgentMediaResultItem): boolean {
    return left.nodeId === right.nodeId && left.title === right.title && left.kind === right.kind && left.coverUrl === right.coverUrl && left.aspectRatio === right.aspectRatio && samePlaybackSource(left.node, right.node);
}

/**
 * 逐项比较结果卡真正用到的字段。画布每次拖动都会重新发布节点，内容没变时调用方沿用上一份数组，
 * 订阅它的面板不会重渲染。
 */
export function sameAgentMediaResults(left: readonly AgentMediaResult[], right: readonly AgentMediaResult[]): boolean {
    return (
        left.length === right.length &&
        left.every((result, index) => {
            const other = right[index];
            return result.id === other.id && result.title === other.title && result.items.length === other.items.length && result.items.every((item, itemIndex) => sameMediaResultItem(item, other.items[itemIndex]));
        })
    );
}
