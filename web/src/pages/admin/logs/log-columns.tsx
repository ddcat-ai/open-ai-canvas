import { Button } from "antd";
import type { ColumnType } from "antd/es/table";
import { saveAs } from "file-saver";
import { ArrowDown, Clock3, Download, Play, ZoomIn } from "lucide-react";
import { useState } from "react";

import { MediaPreview } from "@/components/media-preview";
import { formatCredits } from "@/constant/credits";
import { mediaDeliverySummary, operationLabelByValue } from "@/lib/generation-task-display";
import { AdminStatusBadge } from "@/pages/admin/components/admin-ui";
import { IconButton } from "@/pages/admin/ui/controls";
import { AdminRecordCell, AdminRecordTime } from "@/pages/admin/ui/record";
import type { ApiCallLog } from "@/services/api/auth";
import { capabilityText, logBillingLabel, logStatus, requestKindText, videoRecoveryAvailable, type LogView } from "./log-view";

type LogColumn = ColumnType<ApiCallLog> & { width: number };

const missing = <span className="admin-log-missing">—</span>;
const imageOperations: Record<string, string> = { text_to_image: "文生图", image_to_image: "图生图", layered_generation: "分层生成", layer_decomposition: "拆分已有图" };

function RequestCell({ log }: { log: ApiCallLog }) {
    const operation = log.operation || "";
    const type = imageOperations[operation] || operationLabelByValue.get(operation) || capabilityText(log.capability);
    const endpoint = [log.method, log.path].filter(Boolean).join(" ");
    return (
        <div className="admin-log-stack">
            <div className="admin-log-inline">
                <span className="admin-log-type" title={operation || undefined}>
                    {type}
                </span>
                <span className="admin-log-model admin-log-ellipsis" title={log.model}>
                    {log.model || "未识别模型"}
                </span>
            </div>
            {endpoint ? (
                <span className="admin-log-secondary admin-log-endpoint admin-log-ellipsis" title={endpoint}>
                    {endpoint}
                </span>
            ) : null}
        </div>
    );
}

function ExecutionCell({ log }: { log: ApiCallLog }) {
    const actor = log.userDisplayName || log.userAccount || "未知用户";
    const channel = log.channelName || "未记录渠道";
    const account = log.userAccount && log.userAccount !== actor ? ` (@${log.userAccount})` : "";
    return (
        <div className="admin-log-stack">
            <span className="admin-log-ellipsis">
                {requestKindText(log.requestKind)}
                {log.pollCount > 0 && ` · 轮询 ${log.pollCount} 次`}
            </span>
            <span className="admin-log-secondary admin-log-ellipsis" title={`${actor}${account} · ${channel}`}>
                {actor} · {channel}
            </span>
        </div>
    );
}

function DurationCell({ milliseconds }: { milliseconds: number }) {
    const minutes = milliseconds >= 60_000;
    const text = minutes ? `${Number((milliseconds / 60_000).toFixed(1))} min` : milliseconds >= 1000 ? `${Number((milliseconds / 1000).toFixed(1))} s` : `${milliseconds} ms`;
    return (
        <span className={`admin-log-duration ${minutes ? "is-warning" : "is-success"}`} title={`${milliseconds.toLocaleString()} 毫秒`}>
            <Clock3 size={12} aria-hidden="true" />
            {text}
        </span>
    );
}

export function downloadLogMedia(url: string, kind: "image" | "video") {
    saveAs(url, `api-call-${kind}.${kind === "video" ? "mp4" : "png"}`);
}

function MediaResult({ log, onPreview, showDownload }: { log: ApiCallLog; onPreview: (log: ApiCallLog) => void; showDownload: boolean }) {
    const url = log.mediaPreviewUrl;
    const kind = log.mediaPreviewKind;
    const [unavailableUrl, setUnavailableUrl] = useState("");
    if (!url || !kind) return missing;
    const previewUnavailable = unavailableUrl === url;
    const label = previewUnavailable ? "预览不可用，素材可能已删除" : `预览${kind === "video" ? "视频" : "图片"}`;
    return (
        <div className="admin-log-inline">
            <button type="button" className="admin-log-thumbnail" title={label} aria-label={label} disabled={previewUnavailable} onClick={() => onPreview(log)}>
                <MediaPreview src={url} kind={kind} alt="生成结果" loading="lazy" className="admin-log-thumbnail-media" fallbackLabel="预览不可用" onUnavailable={() => setUnavailableUrl(url)} />
                {!previewUnavailable && <span className={`admin-log-thumbnail-icon${kind === "video" ? " is-video" : ""}`}>{kind === "video" ? <Play size={14} fill="currentColor" /> : <ZoomIn size={16} />}</span>}
            </button>
            {showDownload && <IconButton size="sm" variant="ghost" icon={Download} title="下载原文件" aria-label="下载原文件" onClick={() => downloadLogMedia(url, kind)} />}
        </div>
    );
}

function ResultCell({ log, showDelivery }: { log: ApiCallLog; showDelivery: boolean }) {
    const status = logStatus(log);
    const error = [log.error, log.errorCode].filter(Boolean).join(" · ");
    const httpStatus = log.statusCode > 0 ? `HTTP ${log.statusCode}` : "";
    const httpError = log.statusCode >= 400 ? httpStatus : "";
    let summary = httpStatus;
    if (error) summary = error;
    else if (status.tone === "error") summary = (log.status === "failed" ? httpError : log.providerStatus) || "未返回错误详情";
    else if (status.tone === "success" && log.requestKind === "create") {
        if (log.capability === "image" && log.mediaCount > 0) summary = `生成 ${log.mediaCount} 张图片`;
        if (log.capability === "text" && log.usageAvailable) summary = `输出 ${log.outputTokens.toLocaleString()} tokens`;
    }
    const delivery = showDelivery && log.mediaStage ? mediaDeliverySummary(log.taskStatus, log.mediaStage) : "";
    return (
        <div className="admin-log-stack">
            <div className="admin-log-inline">
                <AdminStatusBadge {...status} title={log.providerStatus} />
                {summary && (
                    <span className={`admin-log-result-text admin-log-ellipsis${error ? " is-error" : ""}`} title={summary}>
                        {summary}
                    </span>
                )}
            </div>
            {delivery && (
                <div className="admin-log-secondary admin-log-ellipsis" title={delivery}>
                    {delivery}
                </div>
            )}
        </div>
    );
}

const identityColumns: LogColumn[] = [
    {
        key: "time",
        title: (
            <span className="admin-log-time-heading" title="按记录时间从新到旧">
                时间 <ArrowDown size={12} aria-hidden="true" />
            </span>
        ),
        width: 112,
        onHeaderCell: () => ({ "aria-sort": "descending" }),
        render: (_, log) => <AdminRecordTime value={log.createdAt} />,
    },
    { key: "request", title: "请求", width: 230, render: (_, log) => <RequestCell log={log} /> },
    { key: "execution", title: "执行", width: 160, render: (_, log) => <ExecutionCell log={log} /> },
    {
        key: "protocol",
        title: "协议插件",
        width: 156,
        render: (_, log) =>
            log.protocolPluginId ? (
                <AdminRecordCell primary={log.protocolPluginName || log.protocolPluginId} secondary={[log.protocolPluginVersion, log.protocolProviderId].filter(Boolean).join(" · ")} />
            ) : (
                <span className="admin-log-missing">未记录</span>
            ),
    },
];

const billingColumns: LogColumn[] = [
    { key: "reserved", title: "预授权", align: "right", width: 96, render: (_, log) => (log.billable && log.billingAvailable ? formatCredits(log.billingReservedMicrocredits) : missing) },
    { key: "settled", title: "实收", align: "right", width: 96, render: (_, log) => (log.billable && log.billingAvailable && log.billingSettledMicrocredits !== undefined ? formatCredits(log.billingSettledMicrocredits) : missing) },
    {
        key: "cost",
        title: "成本积分",
        align: "right",
        width: 100,
        render: (_, log) => (log.creditCostMicrocredits !== undefined ? formatCredits(log.creditCostMicrocredits) : log.creditCostConfigured ? "待核算" : <span className="admin-log-secondary">未配置</span>),
    },
    {
        key: "billingStatus",
        title: "账务状态",
        width: 100,
        render: (_, log) => {
            const status = log.billable && log.billingAvailable ? log.billingStatus : undefined;
            return <AdminStatusBadge label={logBillingLabel(log)} tone={status === "settled" ? "success" : status === "uncertain" ? "warning" : "neutral"} />;
        },
    },
    {
        key: "usage",
        title: "Tokens 入 / 出",
        align: "right",
        width: 154,
        render: (_, log) =>
            log.usageAvailable ? (
                <div className="admin-log-stack">
                    <span>
                        {log.inputTokens.toLocaleString()} / {log.outputTokens.toLocaleString()}
                    </span>
                    {log.cachedTokens > 0 && <span className="admin-log-secondary">缓存命中 {log.cachedTokens.toLocaleString()}</span>}
                    {!!log.cacheWriteTokens && <span className="admin-log-secondary">缓存写入 {log.cacheWriteTokens.toLocaleString()}</span>}
                </div>
            ) : (
                <span className="admin-log-secondary">未返回</span>
            ),
    },
];

export function getLogColumns(view: LogView, onDetail: (id: string) => void, onPreview: (log: ApiCallLog) => void, pinActions = true): LogColumn[] {
    const all = view === "all";
    const diagnostics: LogColumn[] = [
        {
            key: "resolution",
            title: "分辨率",
            width: 114,
            render: (_, log) =>
                log.mediaWidth && log.mediaHeight ? (
                    <span className="admin-log-resolution" title="首个预览作品的原始尺寸">
                        {log.mediaWidth}×{log.mediaHeight}
                    </span>
                ) : (
                    missing
                ),
        },
        { key: "duration", title: "耗时", width: 98, render: (_, log) => <DurationCell milliseconds={log.durationMs} /> },
        { key: "preview", title: "预览", width: all ? 116 : 78, render: (_, log) => <MediaResult log={log} onPreview={onPreview} showDownload={all} /> },
    ];
    return [
        ...identityColumns,
        ...(view === "billing" ? [] : diagnostics),
        { key: "result", title: "结果", width: 190, render: (_, log) => <ResultCell log={log} showDelivery={all} /> },
        ...(view === "troubleshoot" ? [] : billingColumns),
        {
            key: "actions",
            title: "操作",
            width: 92,
            fixed: pinActions ? "right" : false,
            align: "right",
            render: (_, log) => {
                const recover = videoRecoveryAvailable(log);
                return (
                    <Button size="small" aria-label={`${recover ? "恢复任务" : "查看详情"} ${log.id}`} onClick={() => onDetail(log.id)}>
                        {recover ? "恢复任务" : "查看"}
                    </Button>
                );
            },
        },
    ];
}
