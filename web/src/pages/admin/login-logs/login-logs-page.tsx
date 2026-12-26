import { Alert, Button, DatePicker } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { RefreshCw, Search } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";

import { Select } from "@/components/ui/base/select";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { listAdminLoginLogs, type LoginLog } from "@/services/api/login-logs";
import { AdminPageFrame } from "../components/admin-shell";
import { AdminSearchInput } from "../components/admin-search-input";
import { AdminDataTable, AdminFilterChip, AdminFilterField, AdminFilterPopover, AdminStatusBadge, AdminTableEmpty, PaginationBar } from "../components/admin-ui";
import { loginEventLabels, loginLogDevice, loginMethodLabels, loginSourceLabels } from "./login-log-display";
import { LoginLogDetailDrawer } from "./login-log-detail-drawer";
import { AdminFieldTag, AdminRecordCell, AdminRecordTime } from "../ui/record";

export default function LoginLogsPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const keyword = searchParams.get("keyword") || "";
    const event = searchParams.get("event") || "";
    const method = searchParams.get("method") || "";
    const result = searchParams.get("result") || "";
    const ip = searchParams.get("ip") || "";
    const from = searchParams.get("from") || "";
    const to = searchParams.get("to") || "";
    const rawPage = Number(searchParams.get("page") || 1);
    const page = Number.isSafeInteger(rawPage) && rawPage > 0 ? rawPage : 1;
    const rawSize = Number(searchParams.get("pageSize") || 20);
    const pageSize = [20, 50, 100].includes(rawSize) ? rawSize : 20;
    const debouncedKeyword = useDebouncedValue(keyword);
    const debouncedIP = useDebouncedValue(ip);
    const [logs, setLogs] = useState<LoginLog[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [retry, setRetry] = useState(0);
    const [detailId, setDetailId] = useState<string | null>(null);
    const hasDateRange = Boolean(from || to);
    const popoverCount = Number(Boolean(method)) + Number(Boolean(ip)) + Number(hasDateRange);
    const filtered = Boolean(keyword || event || result || popoverCount);

    const update = (patch: Record<string, string | number>, replace = false) => {
        const next = new URLSearchParams(searchParams);
        for (const [key, value] of Object.entries(patch)) {
            if (value === "" || (key === "page" && value === 1) || (key === "pageSize" && value === 20)) next.delete(key);
            else next.set(key, String(value));
        }
        setSearchParams(next, { replace });
    };

    const resetPopoverFilters = () => update({ method: "", ip: "", from: "", to: "", page: 1 });
    const resetFilters = () => update({ keyword: "", event: "", method: "", result: "", ip: "", from: "", to: "", page: 1 });

    useEffect(() => {
        const controller = new AbortController();
        setLoading(true);
        setError("");
        void listAdminLoginLogs(
            { keyword: debouncedKeyword || undefined, event: event || undefined, method: method || undefined, result: result || undefined, ip: debouncedIP || undefined, from: from || undefined, to: to || undefined, page, pageSize },
            controller.signal,
        )
            .then((data) => {
                if (controller.signal.aborted) return;
                setLogs(data.logs);
                setTotal(data.total);
                if (page > 1 && data.logs.length === 0) update({ page: 1 }, true);
            })
            .catch((cause) => {
                if (controller.signal.aborted) return;
                setLogs([]);
                setTotal(0);
                setError(cause instanceof Error ? cause.message : "读取登录日志失败");
            })
            .finally(() => {
                if (!controller.signal.aborted) setLoading(false);
            });
        return () => controller.abort();
    }, [debouncedKeyword, event, method, result, debouncedIP, from, to, page, pageSize, retry]);

    const columns: ColumnsType<LoginLog> = [
        {
            title: "时间",
            width: 110,
            onHeaderCell: () => ({ "aria-sort": "descending" as const, title: "按记录时间从新到旧" }),
            render: (_, log) => <AdminRecordTime value={log.createdAt} />,
        },
        {
            title: "用户 / 账号",
            width: 165,
            render: (_, log) => <AdminRecordCell primary={log.displayName || log.username || "未关联用户"} secondary={log.username ? `@${log.username}` : log.account || "账号未识别"} />,
        },
        {
            title: "事件",
            width: 140,
            render: (_, log) => <AdminRecordCell primary={<AdminFieldTag>{loginEventLabels[log.event]}</AdminFieldTag>} secondary={log.source === "registration" ? loginSourceLabels[log.source] : loginMethodLabels[log.method]} />,
        },
        {
            title: "结果",
            width: 180,
            render: (_, log) => (
                <AdminRecordCell primary={<AdminStatusBadge label={log.result === "success" ? "成功" : "失败"} tone={log.result === "success" ? "success" : "error"} />} secondary={log.result === "failed" && (log.message || log.reason || "未记录原因")} />
            ),
        },
        { title: "IP", dataIndex: "ip", width: 150, ellipsis: true, render: (value: string) => <code title={value}>{value || "未记录"}</code> },
        {
            title: "浏览器 / 系统",
            width: 190,
            render: (_, log) => {
                const device = loginLogDevice(log.userAgent);
                return <AdminRecordCell primary={device.browser} secondary={device.os} />;
            },
        },
        {
            title: "操作",
            width: 76,
            align: "right",
            render: (_, log) => (
                <Button type="text" size="small" className="admin-row-action" aria-label={`查看登录日志 ${log.id} 详情`} onClick={() => setDetailId(log.id)}>
                    查看
                </Button>
            ),
        },
    ];

    return (
        <AdminPageFrame
            title="用户登录日志"
            description="登录、注册后自动登录与主动退出 · 时间按当前设备时区显示"
            actions={
                <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => setRetry((value) => value + 1)}>
                    刷新
                </Button>
            }
        >
            {error ? (
                <Alert
                    className="mb-3"
                    type="error"
                    showIcon
                    title="登录日志读取失败"
                    description={error}
                    action={
                        <Button size="small" onClick={() => setRetry((value) => value + 1)}>
                            重试
                        </Button>
                    }
                />
            ) : null}
            <AdminDataTable<LoginLog>
                toolbarActive={filtered}
                onReset={resetFilters}
                toolbar={
                    <AdminSearchInput
                        allowClear
                        className="app-list-search"
                        prefix={<Search className="size-4 text-foreground/40" />}
                        value={keyword}
                        placeholder="搜索用户昵称、账号或 ID"
                        aria-label="搜索登录日志用户"
                        onValueChange={(value) => update({ keyword: value, page: 1 }, true)}
                    />
                }
                toolbarFilters={
                    <>
                        <Select
                            ariaLabel="登录结果"
                            className="w-28"
                            value={result}
                            options={[
                                { value: "", label: "全部结果" },
                                { value: "success", label: "成功" },
                                { value: "failed", label: "失败" },
                            ]}
                            onChange={(value) => update({ result: value, page: 1 })}
                        />
                        <Select
                            ariaLabel="事件类型"
                            className="w-32"
                            value={event}
                            options={[{ value: "", label: "全部事件" }, ...Object.entries(loginEventLabels).map(([value, label]) => ({ value, label }))]}
                            onChange={(value) => update({ event: value, page: 1 })}
                        />
                        <AdminFilterPopover activeCount={popoverCount} onReset={resetPopoverFilters}>
                            <AdminFilterField label="登录方式">
                                <Select
                                    ariaLabel="登录方式"
                                    value={method}
                                    options={[{ value: "", label: "全部登录方式" }, ...Object.entries(loginMethodLabels).map(([value, label]) => ({ value, label }))]}
                                    onChange={(value) => update({ method: value, page: 1 })}
                                />
                            </AdminFilterField>
                            <AdminFilterField label="登录 IP">
                                <AdminSearchInput allowClear value={ip} placeholder="输入 IP 地址" aria-label="筛选登录 IP" onValueChange={(value) => update({ ip: value, page: 1 }, true)} />
                            </AdminFilterField>
                            <AdminFilterField label="时间范围">
                                <DatePicker.RangePicker
                                    showTime
                                    format="YYYY-MM-DD HH:mm"
                                    aria-label="登录日志时间范围"
                                    value={[from && dayjs(from).isValid() ? dayjs(from) : null, to && dayjs(to).isValid() ? dayjs(to) : null]}
                                    placeholder={["开始时间", "结束时间"]}
                                    onChange={(dates) => update({ from: dates?.[0]?.toISOString() || "", to: dates?.[1]?.toISOString() || "", page: 1 })}
                                />
                            </AdminFilterField>
                        </AdminFilterPopover>
                    </>
                }
                toolbarActiveFilters={
                    popoverCount ? (
                        <>
                            {method ? <AdminFilterChip label={`方式：${loginMethodLabels[method as keyof typeof loginMethodLabels] || method}`} onRemove={() => update({ method: "", page: 1 })} /> : null}
                            {ip ? <AdminFilterChip label={`IP：${ip}`} onRemove={() => update({ ip: "", page: 1 })} /> : null}
                            {hasDateRange ? <AdminFilterChip label="时间：自定义范围" onRemove={() => update({ from: "", to: "", page: 1 })} /> : null}
                        </>
                    ) : undefined
                }
                empty={
                    error ? (
                        <AdminTableEmpty title="日志暂时无法读取" description="请重试，当前未展示查询结果。" />
                    ) : (
                        <AdminTableEmpty filtered={filtered} title={filtered ? "没有匹配的登录日志" : "暂无登录日志"} description={filtered ? "调整筛选条件后重试。" : "开始记录后的登录与主动退出事件将显示在这里。"} />
                    )
                }
                footer={<PaginationBar alwaysShow current={page} pageSize={pageSize} total={total} onChange={(next, size) => update({ page: next, pageSize: size })} />}
                table={{ className: "app-data-table", rowKey: "id", dataSource: logs, columns, loading, pagination: false, scroll: { x: 1011 }, size: "small" }}
            />
            <LoginLogDetailDrawer id={detailId} onClose={() => setDetailId(null)} />
        </AdminPageFrame>
    );
}
