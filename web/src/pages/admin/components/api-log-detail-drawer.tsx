import { useEffect, useId, useState, type ReactNode } from "react";
import { Alert, App, Button, Input, Modal, Skeleton, Tabs, Typography } from "antd";
import { AdminEmpty, AdminStatusBadge } from "@/pages/admin/components/admin-ui";
import { AdminDrawer } from "@/pages/admin/ui/overlays";
import { Check, ChevronRight, Copy, Link2, RefreshCw, Save } from "lucide-react";
import { formatCredits } from "@/constant/credits";
import { mediaDeliverySummary, statusLabel } from "@/lib/generation-task-display";
import { getAdminApiLog, queryAdminApiLogTask, recoverAdminApiLogTaskMedia, recoverAdminApiLogVideoByURL, type ApiCallLog } from "@/services/api/auth";
import { capabilityText, logBillingLabel, logStatus, requestKindText, videoRecoveryAvailable } from "../logs/log-view";
import { ApiLogGenerationContent } from "./api-log-generation-content";

export function ApiLogDetailDrawer({ logId, onClose, onLogUpdated }: { logId: string | null; onClose: () => void; onLogUpdated?: (log: ApiCallLog) => void }) {
    const { message } = App.useApp();
    const [recoveryModal, recoveryModalHolder] = Modal.useModal();
    const [log, setLog] = useState<ApiCallLog | null>(null);
    const [loading, setLoading] = useState(false);
    const [querying, setQuerying] = useState(false);
    const [providerRequestId, setProviderRequestId] = useState("");
    const [videoURL, setVideoURL] = useState("");
    const [resultText, setResultText] = useState("");

    const refresh = async (id: string) => {
        const refreshed = await getAdminApiLog(id);
        setLog(refreshed.log);
        setProviderRequestId(refreshed.log.providerRequestId || "");
        onLogUpdated?.(refreshed.log);
        return refreshed.log;
    };

    useEffect(() => {
        if (!logId) return;
        let active = true;
        setLoading(true);
        setLog(null);
        setResultText("");
        setVideoURL("");
        void getAdminApiLog(logId)
            .then((result) => {
                if (!active) return;
                setLog(result.log);
                setProviderRequestId(result.log.providerRequestId || "");
            })
            .catch((error) => active && message.error(error instanceof Error ? error.message : "读取请求详情失败"))
            .finally(() => active && setLoading(false));
        return () => {
            active = false;
        };
    }, [logId, message]);

    const runQuery = async () => {
        if (!log) return;
        setQuerying(true);
        setResultText("");
        try {
            const result = await queryAdminApiLogTask(log.id, providerRequestId.trim() || undefined);
            await refresh(log.id);
            if (result.recovered) {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                setResultText(result.billingSettled ? "查询成功，视频已转存并完成结算。" : "视频已转存，计费状态待核对。");
                message.success("视频任务恢复成功");
            } else {
                setResultText(`上游仍在生成中${result.providerStatus ? `（${result.providerStatus}）` : ""}，暂不扣费。`);
            }
        } catch (error) {
            setResultText(error instanceof Error ? error.message : "查询上游任务失败");
        } finally {
            setQuerying(false);
        }
    };

    const runURLRecovery = async () => {
        if (!log || !videoURL.trim()) return;
        setQuerying(true);
        setResultText("");
        try {
            const result = await recoverAdminApiLogVideoByURL(log.id, videoURL.trim(), providerRequestId.trim() || undefined);
            await refresh(log.id);
            window.dispatchEvent(new CustomEvent("wallet:updated"));
            setResultText(result.billingSettled ? "视频已转存并完成结算。" : "视频已转存，计费状态待核对。");
            message.success("视频转存成功");
        } catch (error) {
            setResultText(error instanceof Error ? error.message : "视频转存失败");
        } finally {
            setQuerying(false);
        }
    };

    const runMediaRecovery = async (refundedBilling?: "charge" | "waive") => {
        if (!log) return;
        setQuerying(true);
        setResultText("");
        try {
            await recoverAdminApiLogTaskMedia(log.id, refundedBilling);
            await refresh(log.id);
            setResultText("已重新排队保存作品。对象存储仍不可用时会先保存到服务器，稍后自动同步。");
            message.success("已重新排队保存作品");
        } catch (error) {
            setResultText(error instanceof Error ? error.message : "恢复作品保存失败");
        } finally {
            setQuerying(false);
        }
    };

    const confirmMediaRecovery = (refundedBilling?: "charge" | "waive") => {
        if (!log) return;
        if (!refundedBilling) {
            void runMediaRecovery();
            return;
        }
        const charge = refundedBilling === "charge";
        recoveryModal.confirm({
            getContainer: false,
            title: charge ? "恢复作品并补扣积分？" : "恢复作品并免除扣费？",
            content: charge ? `原订单已退回 ${formatCredits(log.billingReservedMicrocredits)} 积分预授权。作品保存成功后会从用户可用余额补扣，余额不足时会变为负数。` : "原订单保持已退回状态，作品保存成功后不再扣费。",
            okText: charge ? "恢复并补扣" : "恢复，不扣费",
            cancelText: "取消",
            onOk: () => runMediaRecovery(refundedBilling),
        });
    };

    const outcome = log && logStatus(log);

    return (
        <AdminDrawer
            title={
                <div className="api-log-detail-title">
                    <span>请求详情</span>
                    {outcome && <AdminStatusBadge label={`请求${outcome.label}`} tone={outcome.tone} title={log?.providerStatus} />}
                </div>
            }
            open={Boolean(logId)}
            onClose={onClose}
            detail
            rootClassName="api-log-detail-drawer"
        >
            {loading ? (
                <Skeleton active paragraph={{ rows: 10 }} />
            ) : log ? (
                <LogDetail
                    log={log}
                    providerRequestId={providerRequestId}
                    videoURL={videoURL}
                    resultText={resultText}
                    querying={querying}
                    onProviderRequestIdChange={setProviderRequestId}
                    onVideoURLChange={setVideoURL}
                    onQuery={runQuery}
                    onRecoverURL={runURLRecovery}
                    onRecoverMedia={confirmMediaRecovery}
                />
            ) : (
                <AdminEmpty size="compact" title="没有请求详情" />
            )}
            {recoveryModalHolder}
        </AdminDrawer>
    );
}

type LogDetailProps = {
    log: ApiCallLog;
    providerRequestId: string;
    videoURL: string;
    resultText: string;
    querying: boolean;
    onProviderRequestIdChange: (value: string) => void;
    onVideoURLChange: (value: string) => void;
    onQuery: () => void;
    onRecoverURL: () => void;
    onRecoverMedia: (refundedBilling?: "charge" | "waive") => void;
};

function LogDetail({ log, providerRequestId, videoURL, resultText, querying, onProviderRequestIdChange, onVideoURLChange, onQuery, onRecoverURL, onRecoverMedia }: LogDetailProps) {
    const [moreOpen, setMoreOpen] = useState(false);
    const moreId = useId();
    const mediaRecoverable = log.taskStatus === "failed" && Boolean(log.mediaStage) && log.mediaStage !== "completed";
    const refunded = log.billingStatus === "refunded";
    const time = log.startedAt || log.createdAt;

    return (
        <div className="api-log-detail-body">
            <section className="api-log-detail-summary" aria-label="请求概览">
                <h2>调用信息</h2>
                <dl className="api-log-detail-facts">
                    <InfoItem label="模型" value={log.model || "未识别模型"} />
                    <InfoItem label="协议插件" value={log.protocolPluginName || log.protocolPluginId || "未记录"} detail={log.protocolPluginVersion} />
                    <InfoItem label="请求路径" value={<code>{[log.method, log.path].filter(Boolean).join(" ") || "未记录请求路径"}</code>} />
                    {log.error || log.errorCode ? (
                        <InfoItem
                            label="错误原因"
                            value={
                                <span className="api-log-detail-error">
                                    {log.error || "上游未返回错误详情"}
                                    {log.errorCode && <code>{log.errorCode}</code>}
                                </span>
                            }
                        />
                    ) : null}
                    {log.statusCode > 0 && <InfoItem label="响应码" value={`HTTP ${log.statusCode}`} />}
                    <InfoItem label="耗时" value={formatDuration(log.durationMs)} />
                </dl>
                <button type="button" className="api-log-more-toggle" aria-expanded={moreOpen} aria-controls={moreId} onClick={() => setMoreOpen(!moreOpen)}>
                    <ChevronRight className="size-4" aria-hidden="true" />
                    {moreOpen ? "收起调用信息" : "更多调用信息"}
                </button>
                <div className="api-log-secondary-facts" id={moreId} data-expanded={moreOpen}>
                    <dl className="api-log-detail-facts">
                        {log.capability && <InfoItem label="能力类型" value={capabilityText(log.capability)} />}
                        <InfoItem label="请求阶段" value={requestKindText(log.requestKind)} />
                        <InfoItem label={log.startedAt ? "开始时间" : "记录时间"} value={<time dateTime={time}>{formatTime(time)}</time>} />
                        <InfoItem label="渠道" value={log.channelName || "未记录渠道"} />
                        <InfoItem label="用户" value={log.userDisplayName || log.userAccount || "未知用户"} detail={log.userDisplayName && log.userAccount ? `@${log.userAccount}` : undefined} />
                        {log.taskStatus && <InfoItem label="任务状态" value={mediaDeliverySummary(log.taskStatus, log.mediaStage) || statusLabel[log.taskStatus]} />}
                        <InfoItem label="计费" value={billingText(log)} />
                    </dl>
                    <details className="api-log-detail-trace">
                        <summary>
                            <ChevronRight className="size-4" aria-hidden="true" /> 标识与上游地址
                        </summary>
                        <dl>
                            <InfoItem label="请求 ID" value={<CopyValue value={log.id} />} />
                            {log.protocolPluginId && <InfoItem label="插件 ID" value={<CopyValue value={log.protocolPluginId} />} />}
                            {log.protocolProviderId && <InfoItem label="协议 ID" value={<CopyValue value={log.protocolProviderId} />} />}
                            {log.taskId && <InfoItem label="任务 ID" value={<CopyValue value={log.taskId} />} />}
                            {log.providerRequestId && <InfoItem label="供应商任务 ID" value={<CopyValue value={log.providerRequestId} />} />}
                            {log.upstreamUrl && <InfoItem label="上游渠道 URL" value={<CopyValue value={log.upstreamUrl} />} />}
                        </dl>
                    </details>
                </div>
            </section>
            <div className="api-log-detail-content">
                {mediaRecoverable ? (
                    <section className="api-log-detail-section api-log-recovery-section">
                        <div className="api-log-detail-section-heading">
                            <h2>作品保存恢复</h2>
                            <span className="api-log-detail-caption">作品已生成，可重新保存</span>
                        </div>
                        <div className="api-log-recovery-body">
                            <div className="api-log-recovery-row">
                                <div className="api-log-recovery-label">
                                    <span>重新保存作品</span>
                                    <small>{refunded ? "原订单已退回，请选择恢复后是否补扣" : "保存成功后按原订单结算"}</small>
                                </div>
                                {refunded ? (
                                    <>
                                        <Button icon={<Save className="size-3.5" />} loading={querying} onClick={() => onRecoverMedia("waive")}>
                                            恢复，不扣费
                                        </Button>
                                        <Button type="primary" icon={<Save className="size-3.5" />} loading={querying} onClick={() => onRecoverMedia("charge")}>
                                            恢复并补扣
                                        </Button>
                                    </>
                                ) : (
                                    <Button type="primary" icon={<Save className="size-3.5" />} loading={querying} onClick={() => onRecoverMedia()}>
                                        重新保存
                                    </Button>
                                )}
                            </div>
                            {resultText ? <Alert className="api-log-recovery-result" type={resultText.includes("失败") || resultText.includes("错误") || resultText.includes("请") ? "error" : "success"} showIcon message={resultText} /> : null}
                        </div>
                    </section>
                ) : null}

                {videoRecoveryAvailable(log) ? (
                    <section className="api-log-detail-section api-log-recovery-section">
                        <div className="api-log-detail-section-heading">
                            <h2>视频任务恢复</h2>
                        </div>
                        <div className="api-log-recovery-body">
                            <div className="api-log-recovery-row">
                                <div className="api-log-recovery-label">
                                    <span>供应商任务 ID</span>
                                    <small>默认使用当前记录，可手动覆盖</small>
                                </div>
                                <Input aria-label="供应商任务 ID" className="api-log-recovery-input" value={providerRequestId} onChange={(event) => onProviderRequestIdChange(event.target.value)} placeholder="输入供应商任务 ID" />
                                <Button type="primary" icon={<RefreshCw className="size-3.5" />} loading={querying} onClick={onQuery}>
                                    查询上游任务
                                </Button>
                            </div>
                            <div className="api-log-recovery-row">
                                <div className="api-log-recovery-label">
                                    <span>视频 URL 转存</span>
                                    <small>仅支持公网 HTTP / HTTPS 视频地址</small>
                                </div>
                                <Input
                                    aria-label="视频 URL 转存"
                                    className="api-log-recovery-input"
                                    prefix={<Link2 className="size-4 text-foreground/35" />}
                                    value={videoURL}
                                    onChange={(event) => onVideoURLChange(event.target.value)}
                                    placeholder="https://example.com/video.mp4"
                                />
                                <Button icon={<Save className="size-3.5" />} loading={querying} disabled={!videoURL.trim()} onClick={onRecoverURL}>
                                    转存并回写
                                </Button>
                            </div>
                            {resultText ? (
                                <Alert className="api-log-recovery-result" type={resultText.includes("失败") || resultText.includes("错误") ? "error" : resultText.includes("生成中") ? "warning" : "success"} showIcon message={resultText} />
                            ) : null}
                        </div>
                    </section>
                ) : null}

                {log.capability === "video" ? <ApiLogGenerationContent key={log.id} logId={log.id} content={log.generationContent} /> : null}

                <PayloadSection request={log.requestBody} response={log.responseBody} />
            </div>
        </div>
    );
}

function InfoItem({ label, value, detail }: { label: string; value: ReactNode; detail?: string }) {
    return (
        <div className="api-log-detail-info-item">
            <dt>{label}</dt>
            <dd>
                {value}
                {detail && <small>{detail}</small>}
            </dd>
        </div>
    );
}

function CopyValue({ value }: { value: string }) {
    return (
        <Typography.Text className="api-log-copy-value" copyable={{ text: value, tooltips: ["复制", "已复制"] }}>
            <span>{value}</span>
        </Typography.Text>
    );
}

function PayloadSection({ request, response }: { request?: string; response?: string }) {
    const [tab, setTab] = useState(request || !response ? "request" : "response");
    const value = tab === "request" ? request : response;
    if (!request && !response) {
        return (
            <section className="api-log-detail-section api-log-payload-unrecorded" aria-label="原始报文">
                <h2>原始报文</h2>
                <p>未记录请求和响应报文</p>
            </section>
        );
    }
    return (
        <section className="api-log-detail-section api-log-payload-section" aria-label="原始报文">
            <Tabs
                size="small"
                activeKey={tab}
                onChange={setTab}
                tabBarExtraContent={{
                    left: <h2>原始报文</h2>,
                    right: value ? (
                        <Typography.Text
                            className="api-log-copy-action"
                            copyable={{
                                text: value,
                                tooltips: ["复制报文", "已复制"],
                                icon: [
                                    <>
                                        <Copy aria-hidden="true" />
                                        复制
                                    </>,
                                    <>
                                        <Check aria-hidden="true" />
                                        已复制
                                    </>,
                                ],
                            }}
                        />
                    ) : null,
                }}
                items={[
                    { key: "request", label: "请求", body: request },
                    { key: "response", label: "响应", body: response },
                ].map(({ key, label, body }) => ({
                    key,
                    label,
                    children: body ? (
                        <pre className="api-log-payload" tabIndex={0} aria-label={`${label}报文`}>
                            {body}
                        </pre>
                    ) : (
                        <p className="api-log-payload-empty">未记录{label}报文</p>
                    ),
                }))}
            />
        </section>
    );
}

function billingText(log: ApiCallLog) {
    const status = logBillingLabel(log);
    if (!log.billable || !log.billingAvailable) return status;
    const settled = log.billingSettledMicrocredits !== undefined ? `实收 ${formatCredits(log.billingSettledMicrocredits)} 积分` : "未结算";
    return `${status} · 预授权 ${formatCredits(log.billingReservedMicrocredits)} 积分 · ${settled}`;
}

function formatTime(value?: string) {
    return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "--";
}

function formatDuration(value: number) {
    if (value < 1_000) return `${value} ms`;
    if (value < 60_000) return `${(value / 1_000).toFixed(value < 10_000 ? 1 : 0)} 秒`;
    return `${Math.floor(value / 60_000)} 分 ${Math.round((value % 60_000) / 1_000)} 秒`;
}
