import { Alert, App, Button, DatePicker, Grid } from "antd";
import { AdminModal } from "@/pages/admin/ui/overlays";
import dayjs, { type Dayjs } from "dayjs";
import { Activity, CalendarDays, Columns3, Download, ReceiptText, RefreshCw, Search } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";

import { PaginationBar } from "@/pages/admin/components/admin-ui";
import { MediaPreview } from "@/components/media-preview";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { batchRecoverAdminApiLogs, exportAdminApiLogs, listAdminApiLogs, type ApiCallLog } from "@/services/api/admin-api-logs";
import { ApiLogDetailDrawer } from "../components/api-log-detail-drawer";
import { AdminSearchInput } from "../components/admin-search-input";
import { AdminPageFrame } from "../components/admin-shell";
import { AdminBatchBar, AdminDataTable, AdminExportButton, AdminFilterChip, AdminFilterField, AdminFilterPopover, AdminTableEmpty, AdminViewTabs } from "../components/admin-ui";
import { downloadLogMedia, getLogColumns } from "./log-columns";
import { capabilityText, normalizeLogView, videoRecoveryAvailable, type LogView } from "./log-view";
import "./logs-page.css";
import "./logs-header.css";
import { Select } from "@/components/ui/base/select";
import { useAdminContext } from "../admin-context";
import { useAdminUserOptions } from "../components/use-admin-user-options";

// 后端单次查询最多覆盖 366 天（含首尾），超出时服务端会静默截断，所以在界面上直接拒绝。
const MAX_RANGE_DAYS = 366;
const SELECTION_WIDTH = 36;

export default function LogsPage() {
    const { message, modal } = App.useApp();
    const { references } = useAdminContext();
    const pinActions = Boolean(Grid.useBreakpoint().sm);
    const [searchParams, setSearchParams] = useSearchParams();
    const keyword = searchParams.get("filter") || "";
    const view = normalizeLogView(searchParams.get("view"));
    const status = normalizeStatus(searchParams.get("status"));
    const recordType = searchParams.get("recordType") === "download" ? "download" : searchParams.get("recordType") === "all" ? "all" : "request";
    const capability = normalizeCapability(searchParams.get("capability"));
    const fromDay = normalizeDay(searchParams.get("from"));
    const toDay = normalizeDay(searchParams.get("to"));
    const userId = searchParams.get("userId") || "";
    const modelFilter = searchParams.get("model") || "";
    const channelId = searchParams.get("channelId") || "";
    const page = positiveInt(searchParams.get("page"), 1);
    const pageSize = normalizePageSize(searchParams.get("pageSize"));
    const debouncedKeyword = useDebouncedValue(keyword);
    const userOptions = useAdminUserOptions(userId || undefined);
    const channelOptions = useMemo(() => references.channels.map((channel) => ({ value: channel.id, label: channel.name })), [references.channels]);
    const modelOptions = useMemo(() => {
        const names = new Set<string>();
        references.channels.forEach((channel) => channel.models?.forEach((name) => names.add(name)));
        if (modelFilter) names.add(modelFilter);
        return [...names].sort().map((name) => ({ value: name, label: name }));
    }, [modelFilter, references.channels]);
    // 服务端按 UTC 自然日截取（含结束日）。未显式选择时不提交，由服务端取近 30 个 UTC 日，
    // 界面同时按 UTC 日历显示这个默认范围，保证看到的范围与实际查询一致。
    const defaultRange = useMemo(utcDefaultRange, []);
    const explicitRange = Boolean(fromDay && toDay);
    const rangeParams = explicitRange ? { from: fromDay, to: toDay } : {};
    const queryFilters = {
        recordType,
        capability: capability === "all" ? undefined : capability,
        keyword: debouncedKeyword || undefined,
        status: status === "all" ? undefined : status,
        userId: userId || undefined,
        model: modelFilter || undefined,
        channelId: channelId || undefined,
        ...rangeParams,
    } as const;
    const [logs, setLogs] = useState<ApiCallLog[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const [retry, setRetry] = useState(0);
    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    const [detailLogId, setDetailLogId] = useState<string | null>(null);
    const [batchRecovering, setBatchRecovering] = useState(false);
    const [previewLog, setPreviewLog] = useState<ApiCallLog | null>(null);
    const mediaPreview = previewLog?.mediaPreviewUrl && previewLog.mediaPreviewKind ? { url: previewLog.mediaPreviewUrl, kind: previewLog.mediaPreviewKind, title: `${capabilityText(previewLog.capability)}结果` } : null;
    const requestSequence = useRef(0);

    const updateUrl = (patch: Record<string, string | number>, replace = false) => {
        const next = new URLSearchParams(searchParams);
        Object.entries(patch).forEach(([key, value]) => {
            const isDefault = value === "" || (key === "status" && value === "all") || (key === "recordType" && value === "request") || (key === "capability" && value === "all") || (key === "page" && value === 1) || (key === "pageSize" && value === 20);
            if (isDefault) next.delete(key);
            else next.set(key, String(value));
        });
        setSearchParams(next, { replace });
    };

    const rangeLabel = explicitRange ? `${fromDay} 至 ${toDay}` : "近 30 天";
    const popoverFilters = [
        { key: "from", label: explicitRange && `日期：${rangeLabel}` },
        { key: "userId", label: userId && `用户：${userOptions.options.find((option) => option.value === userId)?.label ?? userId}` },
        { key: "model", label: modelFilter && `模型：${modelFilter}` },
        { key: "channelId", label: channelId && `渠道：${channelOptions.find((option) => option.value === channelId)?.label ?? channelId}` },
        { key: "recordType", label: recordType !== "request" && `类型：${recordType === "download" ? "仅下载" : "全部明细"}` },
    ].flatMap(({ key, label }) => (label ? [{ key, label, onRemove: () => updateUrl(key === "from" ? { from: "", to: "", page: 1 } : { [key]: "", page: 1 }) }] : []));
    const hasFilters = Boolean(keyword || status !== "all" || capability !== "all" || popoverFilters.length);
    const resetPopoverFilters = () => updateUrl({ recordType: "request", from: "", to: "", userId: "", model: "", channelId: "", page: 1 });
    const resetFilters = () => updateUrl({ filter: "", status: "all", recordType: "request", capability: "all", from: "", to: "", userId: "", model: "", channelId: "", page: 1 });

    useEffect(() => {
        const sequence = ++requestSequence.current;
        setLoading(true);
        setLoadError("");
        setLogs([]);
        setTotal(0);
        setSelectedIds([]);
        void listAdminApiLogs({ ...queryFilters, page, pageSize })
            .then((result) => {
                if (sequence !== requestSequence.current) return;
                setLogs(result.logs);
                setTotal(result.total);
                setSelectedIds([]);
                if (result.total > 0 && result.logs.length === 0 && page > 1) updateUrl({ page: 1 }, true);
            })
            .catch((error) => {
                if (sequence !== requestSequence.current) return;
                const text = error instanceof Error ? error.message : "读取请求明细失败";
                setLoadError(text);
                message.error(text);
            })
            .finally(() => sequence === requestSequence.current && setLoading(false));
        return () => {
            requestSequence.current += 1;
        };
    }, [debouncedKeyword, status, recordType, capability, fromDay, toDay, userId, modelFilter, channelId, page, pageSize, retry]);

    const columns = useMemo(() => getLogColumns(view, setDetailLogId, setPreviewLog, pinActions), [view, pinActions]);

    const applyDateRange = (start: Dayjs | null, end: Dayjs | null) => {
        if (start && end && end.diff(start, "day") + 1 > MAX_RANGE_DAYS) {
            message.warning(`单次最多查询 ${MAX_RANGE_DAYS} 天，请缩小日期范围`);
            return;
        }
        updateUrl({ from: start && end ? start.format("YYYY-MM-DD") : "", to: start && end ? end.format("YYYY-MM-DD") : "", page: 1 });
    };

    const runBatchRecovery = async () => {
        const selectedLogs = logs.filter((log) => selectedIds.includes(log.id));
        const videoIds = selectedLogs.filter(videoRecoveryAvailable).map((log) => log.id);
        const skipped = selectedIds.length - videoIds.length;
        if (videoIds.length === 0) {
            message.info("所选记录中没有可恢复的失败视频任务");
            return;
        }
        setBatchRecovering(true);
        try {
            const result = await batchRecoverAdminApiLogs(videoIds);
            const totalSkipped = skipped + result.skipped;
            modal.info({
                title: "批量恢复处理结果",
                width: 560,
                content: (
                    <div className="max-h-[50vh] space-y-2 overflow-auto">
                        <div className="mb-3">
                            成功 {result.success} 条，失败 {result.failed} 条，跳过 {totalSkipped} 条
                        </div>
                        {result.items.map((item) => (
                            <div key={item.logId} className="rounded border border-border/70 px-3 py-2 text-xs">
                                <div className="font-mono">{item.logId}</div>
                                <div>{item.recovered ? "成功" : item.error?.startsWith("跳过") ? item.error : item.providerStatus ? `仍在生成中（${item.providerStatus}）` : `失败：${item.error || "未恢复"}`}</div>
                            </div>
                        ))}
                    </div>
                ),
            });
            if (result.success > 0) window.dispatchEvent(new CustomEvent("wallet:updated"));
            setRetry((value) => value + 1);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "批量恢复失败");
        } finally {
            setBatchRecovering(false);
        }
    };

    return (
        <AdminPageFrame
            className="admin-log-page"
            title="请求明细"
            description={
                <>
                    <span className="admin-log-range" title={`按 UTC 自然日查询，${explicitRange ? rangeLabel : `${defaultRange.from} 至 ${defaultRange.to}`}`}>
                        <CalendarDays className="size-3.5" aria-hidden="true" />
                        {rangeLabel}
                    </span>
                    <span className="admin-log-total" role="status">
                        {loading || keyword !== debouncedKeyword ? "读取中…" : loadError ? "读取失败" : `${total.toLocaleString("zh-CN")} 条记录`}
                    </span>
                </>
            }
            actions={
                <div className="admin-log-commands">
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => setRetry((value) => value + 1)}>
                        刷新
                    </Button>
                    <AdminExportButton
                        exportFile={() => exportAdminApiLogs(queryFilters)}
                        fileName={() => `请求明细-${new Date().toISOString().slice(0, 10)}.csv`}
                        label="导出"
                        title="导出当前筛选"
                        aria-label="导出当前筛选"
                        successMessage="已按当前筛选导出请求明细"
                        errorMessage="导出请求明细失败"
                    />
                </div>
            }
        >
            {loadError ? (
                <Alert
                    type="error"
                    showIcon
                    title="请求明细读取失败"
                    description={loadError}
                    action={
                        <Button size="small" onClick={() => setRetry((value) => value + 1)}>
                            重试
                        </Button>
                    }
                />
            ) : null}
            <AdminDataTable
                className="admin-request-logs"
                toolbar={
                    <>
                        <AdminViewTabs<LogView>
                            ariaLabel="请求明细视图"
                            value={view}
                            onChange={(value) => updateUrl({ view: value })}
                            options={[
                                { value: "troubleshoot", label: "排障", icon: <Activity className="size-3.5" aria-hidden="true" /> },
                                { value: "billing", label: "计费", icon: <ReceiptText className="size-3.5" aria-hidden="true" /> },
                                { value: "all", label: "全部字段", icon: <Columns3 className="size-3.5" aria-hidden="true" /> },
                            ]}
                        />
                        <AdminSearchInput
                            allowClear
                            className="app-list-search"
                            prefix={<Search className="size-4 text-foreground/40" />}
                            aria-label="搜索请求明细"
                            placeholder="搜索用户、模型或请求号"
                            title="支持搜索用户、渠道、模型、路径和请求号"
                            value={keyword}
                            onValueChange={(value) => updateUrl({ filter: value, page: 1 }, true)}
                        />
                    </>
                }
                toolbarFilters={
                    <>
                        <Select
                            ariaLabel="请求结果"
                            className="w-28"
                            value={status}
                            onChange={(value) => updateUrl({ status: value, page: 1 })}
                            options={[
                                { label: "全部结果", value: "all" },
                                { label: "成功", value: "succeeded" },
                                { label: "失败", value: "failed" },
                            ]}
                        />
                        <Select
                            ariaLabel="能力类型"
                            className="w-28"
                            value={capability}
                            onChange={(value) => updateUrl({ capability: value, page: 1 })}
                            options={[
                                { label: "全部能力", value: "all" },
                                { label: "文本", value: "text" },
                                { label: "图片", value: "image" },
                                { label: "视频", value: "video" },
                                { label: "音频", value: "audio" },
                            ]}
                        />
                        <AdminFilterPopover activeCount={popoverFilters.length} onReset={resetPopoverFilters}>
                            <AdminFilterField label="请求日期（UTC）">
                                <DatePicker.RangePicker
                                    aria-label="请求日期范围"
                                    value={explicitRange ? [dayjs(fromDay), dayjs(toDay)] : [dayjs(defaultRange.from), dayjs(defaultRange.to)]}
                                    placeholder={["开始日期", "结束日期"]}
                                    disabledDate={(day) => day.format("YYYY-MM-DD") > defaultRange.to}
                                    onChange={(dates) => applyDateRange(dates?.[0] || null, dates?.[1] || null)}
                                />
                            </AdminFilterField>
                            <AdminFilterField label="用户">
                                <Select
                                    ariaLabel="按用户筛选"
                                    allowClear
                                    showSearch
                                    filterOption={false}
                                    placeholder="全部用户"
                                    loading={userOptions.searching}
                                    value={userId || undefined}
                                    options={userOptions.options}
                                    onSearch={userOptions.onSearch}
                                    onChange={(value) => updateUrl({ userId: value || "", page: 1 })}
                                />
                            </AdminFilterField>
                            <AdminFilterField label="模型">
                                <Select
                                    ariaLabel="按模型筛选"
                                    allowClear
                                    showSearch
                                    optionFilterProp="label"
                                    placeholder="全部模型"
                                    value={modelFilter || undefined}
                                    options={modelOptions}
                                    onChange={(value) => updateUrl({ model: value || "", page: 1 })}
                                />
                            </AdminFilterField>
                            <AdminFilterField label="渠道">
                                <Select
                                    ariaLabel="按渠道筛选"
                                    allowClear
                                    showSearch
                                    optionFilterProp="label"
                                    placeholder="全部渠道"
                                    value={channelId || undefined}
                                    options={channelOptions}
                                    onChange={(value) => updateUrl({ channelId: value || "", page: 1 })}
                                />
                            </AdminFilterField>
                            <AdminFilterField label="明细类型">
                                <Select
                                    ariaLabel="明细类型"
                                    value={recordType}
                                    onChange={(value) => updateUrl({ recordType: value, page: 1 })}
                                    options={[
                                        { label: "仅请求", value: "request" },
                                        { label: "仅下载", value: "download" },
                                        { label: "全部明细", value: "all" },
                                    ]}
                                />
                            </AdminFilterField>
                        </AdminFilterPopover>
                    </>
                }
                toolbarActiveFilters={
                    popoverFilters.length ? (
                        <>
                            {popoverFilters.map(({ key, label, onRemove }) => (
                                <AdminFilterChip key={key} label={label} onRemove={onRemove} />
                            ))}
                        </>
                    ) : undefined
                }
                toolbarActive={hasFilters}
                onReset={resetFilters}
                batchActions={
                    <AdminBatchBar count={selectedIds.length} onClear={() => setSelectedIds([])}>
                        <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={batchRecovering} onClick={() => void runBatchRecovery()}>
                            批量恢复
                        </Button>
                        <AdminExportButton
                            type="primary"
                            size="small"
                            exportFile={() => exportAdminApiLogs({ recordType, ids: selectedIds })}
                            fileName={() => `请求明细-已选${selectedIds.length}条.csv`}
                            label="导出已选"
                            successMessage={`已导出选中的 ${selectedIds.length} 条请求明细`}
                            errorMessage="导出请求明细失败"
                        />
                    </AdminBatchBar>
                }
                skeletonColumns={columns.length + 1}
                table={{
                    className: "app-data-table",
                    size: "small",
                    rowKey: "id",
                    loading,
                    rowSelection: { columnWidth: SELECTION_WIDTH, selectedRowKeys: selectedIds, preserveSelectedRowKeys: false, onChange: (keys) => setSelectedIds(keys.map(String)) },
                    onRow: (log) => ({
                        onClick: (event) => {
                            if ((event.target as HTMLElement).closest("button,a,input,.ant-checkbox-wrapper")) return;
                            setDetailLogId(log.id);
                        },
                        className: "admin-table-clickable-row",
                    }),
                    columns,
                    tableLayout: "fixed",
                    dataSource: logs,
                    pagination: false,
                    scroll: { x: columns.reduce((width, column) => width + column.width, SELECTION_WIDTH) },
                }}
                empty={loadError ? <span role="status">数据暂不可用，请重试</span> : <AdminTableEmpty filtered={hasFilters} />}
                footer={<PaginationBar alwaysShow current={page} pageSize={pageSize} total={total} onChange={(nextPage, nextSize) => updateUrl({ page: nextSize !== pageSize ? 1 : nextPage, pageSize: nextSize })} />}
            />
            <ApiLogDetailDrawer logId={detailLogId} onClose={() => setDetailLogId(null)} onLogUpdated={(next) => setLogs((items) => items.map((item) => (item.id === next.id ? next : item)))} />
            <AdminModal
                title={mediaPreview?.title || "媒体预览"}
                open={Boolean(mediaPreview)}
                width={880}
                onCancel={() => setPreviewLog(null)}
                footer={
                    mediaPreview ? (
                        <Button icon={<Download className="size-4" />} onClick={() => downloadLogMedia(mediaPreview.url, mediaPreview.kind)}>
                            下载原文件
                        </Button>
                    ) : null
                }
            >
                {mediaPreview ? (
                    <MediaPreview
                        src={mediaPreview.url}
                        kind={mediaPreview.kind}
                        alt={mediaPreview.title}
                        controls={mediaPreview.kind === "video"}
                        className="max-h-[72vh] w-full bg-black object-contain"
                        fallbackClassName="min-h-[360px] rounded-lg bg-black/90 text-white/55"
                    />
                ) : null}
            </AdminModal>
        </AdminPageFrame>
    );
}

function positiveInt(value: string | null, fallback: number) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}
function normalizePageSize(value: string | null) {
    const parsed = positiveInt(value, 20);
    return [20, 50, 100].includes(parsed) ? parsed : 20;
}
function normalizeCapability(value: string | null): "all" | "text" | "image" | "video" | "audio" {
    return value === "text" || value === "image" || value === "video" || value === "audio" ? value : "all";
}
function normalizeDay(value: string | null) {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return "";
    const parsed = dayjs(value);
    return parsed.isValid() && parsed.format("YYYY-MM-DD") === value ? value : "";
}
// 与后端默认一致：结束于当前 UTC 日，含首尾共 30 天。
function utcDefaultRange() {
    const today = new Date();
    const start = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - 29));
    return { from: start.toISOString().slice(0, 10), to: today.toISOString().slice(0, 10) };
}
function normalizeStatus(value: string | null): "all" | "succeeded" | "failed" {
    return value === "succeeded" || value === "failed" ? value : "all";
}
