import { lazy, memo, useCallback, useId, useState, Suspense } from "react";
import { motion, useReducedMotion } from "motion/react";
import { Crosshair, Layers } from "lucide-react";

import type { AgentMediaResult, AgentMediaResultItem } from "@/lib/canvas/cloud-agent-media-results";

import { AgentChevronGlyph } from "./agent-activity-icons";

// 点播放才加载：画布节点的媒体渲染模块不进 Agent 面板的首屏依赖。
const AgentMediaResultVideo = lazy(() => import("./canvas-agent-result-video").then((module) => ({ default: module.AgentMediaResultVideo })));

/** 节点不在当前画布上时取不到比例，图块按收起时那一叠封面的比例兜底。 */
const FALLBACK_ASPECT_RATIO = 4 / 3;

function AgentMediaResultCover({ item, className }: { item?: AgentMediaResultItem; className?: string }) {
    return item?.coverUrl ? (
        <img className={className} src={item.coverUrl} alt="" loading="lazy" draggable={false} />
    ) : (
        <span className={`${className} agent-media-result-blank`} aria-hidden="true">
            <Layers />
        </span>
    );
}

const AgentMediaResultTile = memo(function AgentMediaResultTile({ item, playing, onFocusNode, onToggle }: { item: AgentMediaResultItem; playing: boolean; onFocusNode?: (nodeId: string) => void; onToggle: (nodeId: string) => void }) {
    // 视频的主操作是播放，定位单独给一个按钮；图片本身就是结果，整块点下去直接定位。
    const playable = item.kind === "video" && Boolean(item.node);
    return (
        <div className="agent-media-result-tile" data-cover={item.coverUrl ? "" : undefined} style={{ aspectRatio: item.aspectRatio ?? FALLBACK_ASPECT_RATIO }}>
            <AgentMediaResultCover item={item} className="agent-media-result-cover" />
            {playing && item.node ? (
                // 封面一直垫在下面，播放模块加载期间不需要占位。
                <Suspense fallback={null}>
                    <AgentMediaResultVideo node={item.node} poster={item.coverUrl} />
                </Suspense>
            ) : null}
            <button
                type="button"
                className="agent-media-result-open"
                disabled={!playable && !onFocusNode}
                aria-label={`${playable ? (playing ? "暂停" : "播放") : "在画布中定位"}：${item.title}`}
                onClick={playable ? () => onToggle(item.nodeId) : () => onFocusNode?.(item.nodeId)}
            >
                <span className="agent-media-result-label">{item.title}</span>
            </button>
            {playable ? (
                <button type="button" className="agent-media-result-locate" title="在画布中定位" aria-label={`在画布中定位：${item.title}`} disabled={!onFocusNode} onClick={() => onFocusNode?.(item.nodeId)}>
                    <Crosshair />
                </button>
            ) : null}
        </div>
    );
});

/**
 * 批量生成结果卡：对话时间线里的可展开卡片。收起时是一叠封面，层数和角标提示还有几张；
 * 展开成两列网格。只接收 props，节点定位由面板注入。
 */
export const AgentMediaResultCard = memo(function AgentMediaResultCard({ result, onFocusNode }: { result: AgentMediaResult; onFocusNode?: (nodeId: string) => void }) {
    const [open, setOpen] = useState(false);
    // 同一时间只播一条；收起时网格卸载，视频随之停止。
    const [playingNodeId, setPlayingNodeId] = useState<string | null>(null);
    const gridId = useId();
    const reducedMotion = useReducedMotion();
    const stacked = result.items.length - 1;
    const togglePlaying = useCallback((nodeId: string) => setPlayingNodeId((current) => (current === nodeId ? null : nodeId)), []);
    return (
        <div className="agent-media-result" role="group" aria-label={result.title} data-open={open ? "" : undefined}>
            <button
                type="button"
                className="agent-activity-row"
                aria-expanded={open}
                aria-controls={open ? gridId : undefined}
                onClick={() => {
                    setOpen(!open);
                    setPlayingNodeId(null);
                }}
            >
                <span className="agent-activity-glyph" aria-hidden="true">
                    <Layers className="size-4" />
                </span>
                <span className="agent-activity-title">{result.title}</span>
                <span className="min-w-0 flex-1" />
                <AgentChevronGlyph className="agent-activity-chevron" />
            </button>
            {open ? (
                <motion.div id={gridId} className="agent-media-result-grid" initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: reducedMotion ? 0 : 0.15 }}>
                    {result.items.map((item) => (
                        <AgentMediaResultTile key={item.nodeId} item={item} playing={playingNodeId === item.nodeId} onFocusNode={onFocusNode} onToggle={togglePlaying} />
                    ))}
                </motion.div>
            ) : (
                <button type="button" className="agent-media-result-deck" aria-label={`展开${result.title}`} onClick={() => setOpen(true)}>
                    {stacked > 0 ? <span className="agent-media-result-deck-layer" data-layer="far" aria-hidden="true" /> : null}
                    {stacked > 1 ? <span className="agent-media-result-deck-layer" data-layer="near" aria-hidden="true" /> : null}
                    <AgentMediaResultCover item={result.items.find((item) => item.coverUrl)} className="agent-media-result-cover" />
                    {stacked > 0 ? (
                        <span className="agent-media-result-more" aria-hidden="true">
                            +{stacked}
                        </span>
                    ) : null}
                </button>
            )}
        </div>
    );
});
