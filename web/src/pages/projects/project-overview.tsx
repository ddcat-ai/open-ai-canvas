import { ArrowRight, Check, CircleAlert, Clapperboard, FileText, Image, Loader2, Sparkles, Video } from "lucide-react";
import { useState } from "react";

import type { DramaEpisodeRow, DramaInboxItem, DramaSummary } from "@/services/api/drama";
import { episodeIssueStep, episodeStepDone } from "@/lib/drama/workflow";
import { DramaRunTrace } from "./studio/drama-run-trace";

type OverviewTab = "script" | "board" | "final";
type OverviewStage = "overview" | "script" | "assets" | "studio" | "final";
type MatrixColumn = "script" | "prompts" | "media" | "final";

const MATRIX_COLUMNS: Array<{ key: MatrixColumn; label: string; icon: typeof FileText }> = [
    { key: "script", label: "剧本", icon: FileText },
    { key: "prompts", label: "提示词", icon: Sparkles },
    { key: "media", label: "视频", icon: Video },
    { key: "final", label: "成片", icon: Clapperboard },
];

function matrixState(episode: DramaEpisodeRow, column: MatrixColumn): { state: "done" | "active" | "todo" | "error" | "stale"; label: string } {
    if (episodeStepDone(episode, column)) return { state: "done", label: "已完成" };
    if (column === "script") {
        if (episode.stage !== "queued") return { state: "active", label: "制作中" };
        return { state: "todo", label: "待开始" };
    }
    if (column === "prompts") {
        if (episode.stats.promptReady > 0 || ["prompts", "review", "video", "render", "done"].includes(episode.stage)) return { state: "active", label: `${episode.stats.promptReady}/${episode.stats.segments || 0}` };
        return { state: "todo", label: "待生成" };
    }
    if (column === "media") {
        if (episode.awaitingMedia) return { state: "todo", label: "待放行" };
        if (episode.stats.videoGenerated > 0 || ["video", "render", "done"].includes(episode.stage)) return { state: "active", label: `${episode.stats.videoReady}/${episode.stats.segments || 0}` };
        return { state: "todo", label: "待生成" };
    }
    if (episode.finalStale) return { state: "stale", label: "需重合" };
    if (episode.stage === "render") return { state: "active", label: "合成中" };
    return { state: "todo", label: "未合成" };
}

export function ProjectOverview({
    summary,
    actionLabel,
    actionBusy,
    onContinue,
    onOpenEpisode,
    onOpenStage,
    onAuditAssets,
    onOpenInbox,
    onRepairPrompt,
    repairingPromptId,
}: {
    summary: DramaSummary;
    actionLabel?: string;
    actionBusy: boolean;
    onContinue: () => void;
    onOpenEpisode: (episodeId: string, tab?: OverviewTab) => void;
    onOpenStage: (stage: OverviewStage) => void;
    onAuditAssets: () => void;
    onOpenInbox: (item?: DramaInboxItem) => void;
    onRepairPrompt: (item: DramaInboxItem) => void;
    repairingPromptId?: string;
}) {
    const { workflow } = summary;
    const [visible, setVisible] = useState(8);
    const attention = summary.inbox.slice(0, 5);
    const recentEpisodes = summary.episodes.slice(0, visible);
    const tabForStep = (key: string): OverviewTab => (key === "script" ? "script" : key === "final" ? "final" : "board");
    const issueFor = (episode: DramaEpisodeRow, key: MatrixColumn) => summary.inbox.find((item) => item.episodeId === episode.id && episodeIssueStep(item, episode) === key);

    return (
        <section className="drama-overview" aria-label="项目总览">
            <div className="drama-overview-inner">
                <header className="drama-overview-hero">
                    <div className="drama-overview-hero-copy">
                        <h2>{summary.project.name}</h2>
                        {(summary.production.logline || summary.project.description) && <p>{summary.production.logline || summary.project.description}</p>}
                        <div className="drama-overview-meta">
                            {summary.production.tone && <span>{summary.production.tone}</span>}
                            <span>{summary.production.settings.aspectRatio}</span>
                            <span>{summary.production.chapterCount} 章原文</span>
                            <span>{summary.castCount} 项设定</span>
                        </div>
                    </div>
                    <div className="drama-overview-yield">
                        <strong>
                            {workflow.completedEpisodes}
                            <small> / {workflow.totalEpisodes}</small>
                        </strong>
                        <span>集已成片</span>
                    </div>
                </header>

                <DramaRunTrace
                    workflow={workflow}
                    actionLabel={actionLabel}
                    actionBusy={actionBusy}
                    onContinue={onContinue}
                    onStep={(key) => {
                        const state = workflow.steps.find((step) => step.key === key)?.state;
                        if (state === "blocked") {
                            onOpenInbox();
                            return;
                        }
                        if (state === "active" && workflow.primaryAction.action === "review") {
                            onContinue();
                            return;
                        }
                        const target = summary.episodes.find((episode) => !episodeStepDone(episode, key as MatrixColumn)) ?? summary.episodes[0];
                        if (target) onOpenEpisode(target.id, tabForStep(key));
                    }}
                />

                <div className="drama-overview-grid">
                    <section className="drama-overview-section drama-overview-matrix" aria-labelledby="drama-overview-matrix-title">
                        <div className="drama-overview-section-head">
                            <div>
                                <h3 id="drama-overview-matrix-title">分集制作地图</h3>
                            </div>
                            <button type="button" className="drama-text-action" disabled={!recentEpisodes.length} onClick={() => onOpenStage("studio")}>
                                打开片场 <ArrowRight className="size-3.5" />
                            </button>
                        </div>
                        <div className="drama-overview-table" role="table" aria-label="分集制作进度">
                            <div className="drama-overview-table-row is-head" role="row">
                                <span role="columnheader">分集</span>
                                {MATRIX_COLUMNS.map(({ key, label, icon: Icon }) => (
                                    <span key={key} role="columnheader">
                                        <Icon className="size-3.5" />
                                        {label}
                                    </span>
                                ))}
                            </div>
                            {recentEpisodes.map((episode) => (
                                <div className="drama-overview-table-row" role="row" key={episode.id}>
                                    <button type="button" className="drama-overview-episode" onClick={() => onOpenEpisode(episode.id)}>
                                        <span className="drama-overview-episode-number">{String(episode.number).padStart(2, "0")}</span>
                                        <span className="drama-overview-episode-copy">
                                            <strong>{episode.title}</strong>
                                            <small>{episode.shotCount ? `${episode.shotCount} 镜` : episode.synopsis || "还没有分镜"}</small>
                                        </span>
                                    </button>
                                    {MATRIX_COLUMNS.map(({ key, label }) => {
                                        const issue = issueFor(episode, key);
                                        const review = summary.inbox.find((item) => item.episodeId === episode.id && item.kind === "review" && key === (item.media !== "prompt" && episode.stage === "done" ? "final" : "prompts"));
                                        const cell = issue ? { state: "error", label: "待处理" } : review ? { state: "stale", label: "待确认" } : matrixState(episode, key);
                                        return (
                                            <button
                                                key={key}
                                                type="button"
                                                className={`drama-overview-cell is-${cell.state}`}
                                                onClick={() => (issue || review ? onOpenInbox(issue || review) : onOpenEpisode(episode.id, tabForStep(key)))}
                                                aria-label={`第 ${episode.number} 集${label} ${cell.label}`}
                                            >
                                                {cell.state === "active" ? (
                                                    <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" />
                                                ) : cell.state === "done" ? (
                                                    <Check className="size-3.5" />
                                                ) : cell.state === "error" ? (
                                                    <CircleAlert className="size-3.5" />
                                                ) : null}
                                                <span>{cell.label}</span>
                                            </button>
                                        );
                                    })}
                                </div>
                            ))}
                        </div>
                        {!recentEpisodes.length && <p className="drama-overview-empty">分集规划完成后，这里会显示每集的剧本、提示词、视频和成片。</p>}
                        {summary.episodes.length > recentEpisodes.length ? (
                            <button type="button" className="drama-overview-more" onClick={() => setVisible(visible + 20)}>
                                展开更多分集 · 已显示 {recentEpisodes.length}/{summary.episodes.length}
                            </button>
                        ) : null}
                    </section>

                    <aside className="drama-overview-side">
                        <section className="drama-overview-section drama-attention" aria-labelledby="drama-attention-title">
                            <div className="drama-overview-section-head">
                                <div>
                                    <h3 id="drama-attention-title">待处理事项</h3>
                                </div>
                                {summary.inboxCount ? <span className={`drama-overview-count ${summary.inboxFailureCount ? "is-error" : ""}`}>{summary.inboxCount}</span> : null}
                            </div>
                            {attention.length ? (
                                <div className="drama-attention-list">
                                    {attention.map((item) => (
                                        <div className={`drama-attention-item is-${item.severity}`} key={item.id}>
                                            <button type="button" className="drama-attention-main" onClick={() => onOpenInbox(item)}>
                                                <span className="drama-attention-icon">{item.severity === "error" ? <CircleAlert className="size-4" /> : item.kind === "review" ? <Check className="size-4" /> : <Image className="size-4" />}</span>
                                                <span>
                                                    <strong>{item.title}</strong>
                                                    <small>{item.detail}</small>
                                                </span>
                                            </button>
                                            {item.kind === "segment_failed" && item.media === "prompt" && workflow.primaryAction.action !== "blocked" ? (
                                                <button type="button" className="drama-inline-action" disabled={Boolean(repairingPromptId)} onClick={() => onRepairPrompt(item)}>
                                                    {item.id === repairingPromptId ? <Loader2 className="size-3 animate-spin motion-reduce:animate-none" /> : <Sparkles className="size-3" />}
                                                    {item.id === repairingPromptId ? "提交中…" : "重写此段"}
                                                </button>
                                            ) : null}
                                        </div>
                                    ))}
                                    {summary.inboxCount > attention.length ? (
                                        <button type="button" className="drama-overview-more" onClick={() => onOpenInbox()}>
                                            查看全部 {summary.inboxCount} 项
                                        </button>
                                    ) : null}
                                </div>
                            ) : (
                                <div className="drama-overview-empty">
                                    <Check className="size-4" />
                                    当前没有待处理事项
                                </div>
                            )}
                        </section>

                        <section className="drama-overview-section drama-live-status" aria-labelledby="drama-live-title">
                            <div className="drama-overview-section-head">
                                <div>
                                    <h3 id="drama-live-title">制作前检查</h3>
                                </div>
                            </div>
                            <button type="button" className="drama-inspector-link" onClick={onAuditAssets}>
                                <Image className="size-3.5" />
                                核对资产一致性 <ArrowRight className="ml-auto size-3.5" />
                            </button>
                        </section>
                    </aside>
                </div>
            </div>
        </section>
    );
}
