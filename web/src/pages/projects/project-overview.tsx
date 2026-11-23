import { ArrowRight, Check, CircleAlert, Clapperboard, Clock3, FileText, Image, Loader2, MessageSquare, Settings2, Sparkles, Video } from "lucide-react";
import { useMemo, useState } from "react";

import type { DramaEpisodeRow, DramaInboxItem, DramaSummary } from "@/services/api/drama";
import { dramaAgentShortcuts } from "@/lib/agent-page-context";
import { episodeIssueStep, episodeStepDone } from "@/lib/drama/workflow";
import { progressFillStyle } from "@/lib/progress-fill";
import { DramaRunTrace } from "./studio/drama-run-trace";
import { formatCredits, MEDIA_MODE_LABEL, REVIEW_LABEL, VIDEO_CONTINUITY_LABEL } from "./drama-shared";

type OverviewTab = "script" | "board" | "final";
type OverviewStage = "overview" | "script" | "assets" | "studio" | "final";
type MatrixColumn = "script" | "prompts" | "media" | "final";
type MatrixCell = { state: "done" | "active" | "todo" | "error" | "attention"; label: string; progress?: number };

const MATRIX_COLUMNS: Array<{ key: MatrixColumn; label: string; icon: typeof FileText }> = [
    { key: "script", label: "剧本", icon: FileText },
    { key: "prompts", label: "提示词", icon: Sparkles },
    { key: "media", label: "视频", icon: Video },
    { key: "final", label: "成片", icon: Clapperboard },
];

function matrixState(episode: DramaEpisodeRow, column: MatrixColumn): MatrixCell {
    if (episodeStepDone(episode, column)) return { state: "done", label: "已完成" };
    if (column === "script") {
        if (episode.stage !== "queued") return { state: "active", label: "制作中" };
        return { state: "todo", label: "待开始" };
    }
    if (column === "prompts" || column === "media") {
        if (column === "media" && episode.awaitingMedia) return { state: "attention", label: "待放行" };
        const { segments, promptReady, videoReady, videoGenerated } = episode.stats;
        const started = column === "prompts" ? promptReady > 0 || ["prompts", "review", "video", "render", "done"].includes(episode.stage) : videoGenerated > 0 || ["video", "render", "done"].includes(episode.stage);
        if (!started) return { state: "todo", label: "待生成" };
        const ready = column === "prompts" ? promptReady : videoReady;
        return { state: "active", label: `${ready}/${segments}`, progress: segments > 0 ? (ready / segments) * 100 : undefined };
    }
    if (episode.finalStale) return { state: "attention", label: "待重新合成" };
    if (episode.stage === "render") return { state: "attention", label: "待本机合成" };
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
    onSettings,
    onAskAgent,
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
    onSettings: () => void;
    onAskAgent: (text: string) => void;
    onOpenInbox: (item?: DramaInboxItem) => void;
    onRepairPrompt: (item: DramaInboxItem) => void;
    repairingPromptId?: string;
}) {
    const { workflow, production } = summary;
    const { settings } = production;
    const totals = useMemo(
        () =>
            summary.episodes.reduce((sum, episode) => ({ shots: sum.shots + episode.shotCount, segments: sum.segments + episode.stats.segments, prompts: sum.prompts + episode.stats.promptReady, videos: sum.videos + episode.stats.videoReady }), {
                shots: 0,
                segments: 0,
                prompts: 0,
                videos: 0,
            }),
        [summary.episodes],
    );
    const [visible, setVisible] = useState(8);
    const attention = summary.inbox.slice(0, 5);
    const recentEpisodes = summary.episodes.slice(0, visible);
    const tabForStep = (key: string): OverviewTab => (key === "script" ? "script" : key === "final" ? "final" : "board");
    const issueFor = (episode: DramaEpisodeRow, key: MatrixColumn) => summary.inbox.find((item) => item.episodeId === episode.id && episodeIssueStep(item, episode) === key);

    return (
        <section className="drama-overview" aria-label="项目总览">
            <div className="drama-overview-inner">
                <DramaRunTrace
                    workflow={workflow}
                    actionLabel={actionLabel}
                    actionBusy={actionBusy}
                    onContinue={onContinue}
                    onStep={(key) => {
                        const state = workflow.steps.find((step) => step.key === key)?.state;
                        if (state === "blocked") {
                            const issues = summary.inbox.filter((item) => {
                                const episode = summary.episodes.find((row) => row.id === item.episodeId);
                                return episode && episodeIssueStep(item, episode) === key;
                            });
                            onOpenInbox(issues.length === 1 ? issues[0] : undefined);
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

                <dl className="drama-overview-metrics" aria-label="作品制作数据">
                    <div>
                        <dt>已拆分镜头</dt>
                        <dd>
                            {totals.shots}
                            <small> 镜</small>
                        </dd>
                        <span>共 {totals.segments} 个剧情段</span>
                    </div>
                    <div>
                        <dt>就绪提示词</dt>
                        <dd>
                            {totals.prompts}
                            <small> / {totals.segments} 段</small>
                        </dd>
                        <span>未就绪 {totals.segments - totals.prompts} 段</span>
                    </div>
                    <div>
                        <dt>就绪段视频</dt>
                        <dd>
                            {totals.videos}
                            <small> / {totals.segments} 段</small>
                        </dd>
                        <span>
                            已成片 {workflow.completedEpisodes} / {workflow.totalEpisodes} 集
                        </span>
                    </div>
                    <div>
                        <dt>已用积分</dt>
                        <dd>{formatCredits(production.spentMicrocredits)}</dd>
                        <span>
                            {production.budgetMicrocredits ? `预算 ${formatCredits(production.budgetMicrocredits)}` : "不限预算"}
                            {production.heldMicrocredits > 0 && ` · 冻结 ${formatCredits(production.heldMicrocredits)}`}
                        </span>
                    </div>
                </dl>

                <div className="drama-overview-grid">
                    <div className="drama-overview-main">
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
                                            const cell: MatrixCell = issue ? { state: "error", label: "待处理" } : review ? { state: "attention", label: "待确认" } : matrixState(episode, key);
                                            return (
                                                <button
                                                    key={key}
                                                    type="button"
                                                    className={`drama-overview-cell is-${cell.state}`}
                                                    onClick={() => (issue || review ? onOpenInbox(issue || review) : onOpenEpisode(episode.id, tabForStep(key)))}
                                                    aria-label={`第 ${episode.number} 集${label} ${cell.label}`}
                                                >
                                                    {cell.progress !== undefined ? (
                                                        <span className="drama-overview-progress-track drama-overview-cell-meter" aria-hidden>
                                                            <span style={progressFillStyle(cell.progress)} />
                                                        </span>
                                                    ) : cell.state === "active" ? (
                                                        <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" />
                                                    ) : cell.state === "done" ? (
                                                        <Check className="size-3.5" />
                                                    ) : cell.state === "error" ? (
                                                        <CircleAlert className="size-3.5" />
                                                    ) : cell.state === "attention" ? (
                                                        <Clock3 className="size-3.5" />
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

                        <section className="drama-overview-section" aria-labelledby="drama-overview-settings">
                            <div className="drama-overview-section-head">
                                <h3 id="drama-overview-settings">当前制作参数</h3>
                                <button type="button" className="drama-text-action" onClick={onSettings}>
                                    <Settings2 className="size-3.5" />
                                    制作设置
                                </button>
                            </div>
                            <dl className="drama-overview-parameters">
                                <div>
                                    <dt>单集目标时长</dt>
                                    <dd>{settings.episodeSeconds} 秒</dd>
                                </div>
                                <div>
                                    <dt>审阅方式</dt>
                                    <dd>{REVIEW_LABEL[settings.reviewMode].title}</dd>
                                </div>
                                <div>
                                    <dt>素材生成</dt>
                                    <dd>{MEDIA_MODE_LABEL[settings.mediaMode].title}</dd>
                                </div>
                                <div>
                                    <dt>段落衔接</dt>
                                    <dd>{settings.videoContinuity ? VIDEO_CONTINUITY_LABEL[settings.videoContinuity].title : "尾帧续接"}</dd>
                                </div>
                                <div>
                                    <dt>同时生成数</dt>
                                    <dd>{settings.concurrency}</dd>
                                </div>
                                <div>
                                    <dt>视频分辨率</dt>
                                    <dd>{settings.videoResolution || "模型默认"}</dd>
                                </div>
                            </dl>
                        </section>
                    </div>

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
                                <h3 id="drama-live-title">小影制作助手</h3>
                                <MessageSquare className="size-4" aria-hidden="true" />
                            </div>
                            <div className="drama-overview-shortcuts">
                                {dramaAgentShortcuts.map((shortcut) => (
                                    <button key={shortcut.label} type="button" onClick={() => onAskAgent(shortcut.prompt)}>
                                        {shortcut.label}
                                        <ArrowRight />
                                    </button>
                                ))}
                                <button type="button" onClick={onAuditAssets}>
                                    按集核对资产一致性
                                    <ArrowRight />
                                </button>
                            </div>
                        </section>
                    </aside>
                </div>

                <details className="drama-overview-info">
                    <summary>作品信息</summary>
                    <div className="drama-overview-info-content">
                        <strong>{summary.project.name}</strong>
                        {(production.logline || summary.project.description) && <p>{production.logline || summary.project.description}</p>}
                        {production.tone && <p>风格 · {production.tone}</p>}
                        <p>
                            画幅 {settings.aspectRatio} · {production.chapterCount} 章原文 · {summary.castCount} 项设定
                        </p>
                    </div>
                </details>
            </div>
        </section>
    );
}
