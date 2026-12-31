import { useVideoPlaybackUrl } from "@/components/canvas/canvas-node-media-content";
import type { CanvasNodeData } from "@/types/canvas";

/**
 * 结果卡里的卡内播放：静音循环，封面垫在下面，地址解析和签名续期期间不会黑屏。
 * 单独成模块并由结果卡按需加载：可播放地址的解析属于画布节点的媒体渲染，
 * Agent 面板本身不该因此依赖那整块代码。
 */
export function AgentMediaResultVideo({ node, poster }: { node: CanvasNodeData; poster: string }) {
    const { url, onError } = useVideoPlaybackUrl(node, true);
    return url ? <video className="agent-media-result-video" src={url} poster={poster || undefined} muted loop playsInline autoPlay preload="metadata" onError={onError} /> : null;
}
