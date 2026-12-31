import { Button } from "antd";
import { Check, CircleAlert, FileText, Image, PenLine, RotateCcw, Sparkles, Video } from "lucide-react";
import { useCallback, useState } from "react";

import type { DramaEpisodeDetail, DramaMediaStatus, DramaSegment } from "@/services/api/drama";

import { CAST_KIND_LABEL } from "../drama-shared";
import { useStudioSegmentFocus } from "./segment-focus";
import { SegmentStatus } from "./segment-parts";
import { StoryboardThumbnail } from "./storyboard-thumbnail";

const VIDEO_STATUS: Record<DramaMediaStatus, string> = { "": "未开始", draft: "草稿", queued: "排队中", running: "生成中", ready: "已就绪", failed: "失败", stale: "需更新", skipped: "已跳过" };

function InspectorReferences({ references, onOpenAssets }: { references: DramaSegment["request"]["references"]; onOpenAssets: (castId?: string) => void }) {
    const [visible, setVisible] = useState(() => typeof IntersectionObserver === "undefined");
    const attachReferences = useCallback((group: HTMLDivElement | null) => {
        if (!group || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(([entry]) => setVisible(entry.isIntersecting), { root: group.closest(".drama-inspector-scroll") });
        observer.observe(group);
        return () => observer.disconnect();
    }, []);
    return (
        <div ref={attachReferences} className="drama-inspector-references">
            {references.map((reference) => (
                <button key={`${reference.castId}-${reference.resourceId || reference.label}`} type="button" className="drama-inspector-reference" onClick={() => onOpenAssets(reference.castId)} title={reference.name}>
                    {reference.resourceId ? (
                        <span className="drama-inspector-reference-image">
                            <StoryboardThumbnail resourceId={reference.resourceId} alt={reference.name} visible={visible} />
                        </span>
                    ) : (
                        <span className="drama-inspector-reference-empty">{CAST_KIND_LABEL[reference.kind] || "参考"}</span>
                    )}
                    <span>{reference.name}</span>
                </button>
            ))}
        </div>
    );
}

export function StudioInspector({ detail, onEditPrompt, onOpenAssets }: { detail: DramaEpisodeDetail; onEditPrompt: (segment: DramaSegment) => void; onOpenAssets: (castId?: string) => void }) {
    const { focused } = useStudioSegmentFocus();
    const segment = detail.segments.find((segment) => segment.index === focused) || detail.segments[0];
    const shot = segment ? detail.shots.find((shot) => shot.id === segment.shotIds[0]) : undefined;
    const references = segment?.request.references.filter((reference) => reference.sent || reference.castId) ?? [];

    return (
        <aside className="drama-inspector" aria-label="当前检查器">
            <div className="drama-inspector-head">
                <div>
                    <span className="drama-overview-kicker">剧情段检查器</span>
                    <h3>{segment ? `第 ${segment.index + 1} 段` : "当前工作"}</h3>
                </div>
                {segment && <SegmentStatus segment={segment} />}
            </div>
            {!segment ? (
                <div className="drama-inspector-empty">
                    <Sparkles className="size-5" />
                    <span>从中间选择一段剧情，提示词、参考图和失败原因会在这里展开。</span>
                </div>
            ) : (
                <div className="drama-inspector-scroll thin-scrollbar">
                    <div className="drama-inspector-story">
                        <span className="drama-inspector-label">剧情段</span>
                        <strong>{segment.title || `第 ${segment.index + 1} 段`}</strong>
                        {shot ? <p>{shot.action || shot.dialogue || "当前段还没有镜头描述"}</p> : <p>包含 {segment.shotIds.length} 个镜头</p>}
                    </div>

                    <div className="drama-inspector-block">
                        <div className="drama-inspector-block-head">
                            <FileText className="size-3.5" />
                            <span>视频提示词</span>
                            <span>{segment.videoPrompt.length} 字</span>
                            <Button type="primary" size="small" className="ml-auto" icon={<PenLine className="size-3.5" />} onClick={() => onEditPrompt(segment)}>
                                编辑提示词
                            </Button>
                        </div>
                        <p className="drama-inspector-prompt">{segment.videoPrompt || "还没有提示词，系统会根据镜头自动撰写。"}</p>
                        {segment.promptError ? (
                            <div className="drama-inspector-error">
                                <CircleAlert className="size-3.5" />
                                {segment.promptError}
                            </div>
                        ) : null}
                    </div>

                    <div className="drama-inspector-block">
                        <div className="drama-inspector-block-head">
                            <Image className="size-3.5" />
                            <span>参考图</span>
                            <span className="ml-auto text-[var(--drama-faint)]">{references.length || 0} 张</span>
                        </div>
                        {references.length ? <InspectorReferences references={references} onOpenAssets={onOpenAssets} /> : <p className="drama-inspector-note">当前段没有可用参考图，先核对项目资产。</p>}
                    </div>

                    <div className="drama-inspector-block">
                        <div className="drama-inspector-block-head">
                            <Video className="size-3.5" />
                            <span>生成状态</span>
                        </div>
                        <div className="drama-inspector-status-grid">
                            <span>
                                <small>视频</small>
                                <b>
                                    {segment.videoStatus === "ready" && <Check className="size-3.5" />}
                                    {VIDEO_STATUS[segment.videoStatus]}
                                </b>
                            </span>
                            <span>
                                <small>模型</small>
                                <b>{segment.videoModel.label || segment.videoModel.modelKey || "默认模型"}</b>
                            </span>
                            <span>
                                <small>时长</small>
                                <b>{segment.durationMs ? `${Math.round(segment.durationMs / 100) / 10}s` : "自动"}</b>
                            </span>
                            <span>
                                <small>参考方式</small>
                                <b>{segment.referenceMode === "custom" ? "手动指定" : "按镜头自动"}</b>
                            </span>
                        </div>
                        {segment.videoError ? (
                            <div className="drama-inspector-error">
                                <CircleAlert className="size-3.5" />
                                {segment.videoError}
                            </div>
                        ) : null}
                        {segment.videoReprocessable ? (
                            <div className="drama-inspector-recovery">
                                <RotateCcw className="size-3.5" />
                                已有上游结果，可重新处理，不会重新生成。
                            </div>
                        ) : null}
                    </div>
                </div>
            )}
        </aside>
    );
}
