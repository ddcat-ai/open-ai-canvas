import { useEffect, useState, useCallback } from "react";
import { App, Button, Input, Popconfirm, Select, Space, Switch, Image as AntImage, Segmented } from "antd";
import { AdminDrawer, AdminModal } from "@/pages/admin/ui/overlays";
import type { ColumnsType } from "antd/es/table";
import { Archive, ArchiveRestore, Play, RefreshCw, Search, Send } from "lucide-react";

import { getAdminFeedbacks, updateAdminFeedback, archiveAdminFeedback, type FeedbackItem, type FeedbackType, type FeedbackStatus, type FeedbackAttachment } from "@/services/api/feedback";
import { adminResourceFileUrl } from "@/services/api/admin-storage";
import { fetchAdminPlugins, setPluginPlatformAvailability } from "@/services/api/plugins";
import { AdminPageFrame } from "../components/admin-shell";
import { AdminDataTable, AdminStatusBadge, AdminTableEmpty, type AdminStatusTone } from "../components/admin-ui";
import { AdminFieldTag, AdminRecordCell, AdminRecordFacts, AdminRecordTime } from "../ui/record";
import { cn } from "@/lib/utils";

const typeLabels: Record<FeedbackType, string> = { bug: "Bug 缺陷", feature: "功能提议", improvement: "体验建议", other: "其他反馈" };
const statusConfig: Record<FeedbackStatus, { label: string; tone: AdminStatusTone }> = {
    pending: { label: "待处理", tone: "warning" },
    processing: { label: "处理中", tone: "info" },
    resolved: { label: "已解决", tone: "success" },
    closed: { label: "已关闭", tone: "neutral" },
};

export default function AdminFeedbacksPage() {
    const { message } = App.useApp();

    const [loading, setLoading] = useState(false);
    const [feedbackEnabled, setFeedbackEnabled] = useState(true);
    const [feedbackSwitchSaving, setFeedbackSwitchSaving] = useState(false);
    const [list, setList] = useState<FeedbackItem[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [limit, setLimit] = useState(15);

    // Filters
    const [typeFilter, setTypeFilter] = useState<string>("all");
    const [statusFilter, setStatusFilter] = useState<string>("all");
    const [archivedTab, setArchivedTab] = useState<"active" | "archived" | "all">("active");
    const [keyword, setKeyword] = useState<string>("");

    // Detail drawer
    const [drawerOpen, setDrawerOpen] = useState(false);
    const [selectedItem, setSelectedItem] = useState<FeedbackItem | null>(null);
    const [replyText, setReplyText] = useState("");
    const [statusChange, setStatusChange] = useState<FeedbackStatus>("pending");
    const [saving, setSaving] = useState(false);

    // Video preview modal
    const [previewVideoUrl, setPreviewVideoUrl] = useState<string | null>(null);

    const loadData = useCallback(async () => {
        setLoading(true);
        try {
            const res = await getAdminFeedbacks({
                type: typeFilter,
                status: statusFilter,
                archived: archivedTab === "all" ? "all" : archivedTab === "archived",
                keyword: keyword.trim() || undefined,
                page,
                limit,
            });
            setList(res.list);
            setTotal(res.total);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "获取反馈列表失败");
        } finally {
            setLoading(false);
        }
    }, [typeFilter, statusFilter, archivedTab, keyword, page, limit, message]);

    useEffect(() => {
        let live = true;
        void fetchAdminPlugins()
            .then(({ states }) => {
                if (live) setFeedbackEnabled(states["user-feedback"]?.platformAvailable ?? true);
            })
            .catch(() => {
                if (live) setFeedbackEnabled(true);
            });
        return () => {
            live = false;
        };
    }, []);

    const toggleFeedback = async (checked: boolean) => {
        setFeedbackSwitchSaving(true);
        const previous = feedbackEnabled;
        setFeedbackEnabled(checked);
        try {
            await setPluginPlatformAvailability("user-feedback", checked);
            message.success(checked ? "用户反馈入口已开放" : "用户反馈入口已关闭");
        } catch (error) {
            setFeedbackEnabled(previous);
            message.error(error instanceof Error ? error.message : "更新用户反馈开关失败");
        } finally {
            setFeedbackSwitchSaving(false);
        }
    };

    useEffect(() => {
        void loadData();
    }, [loadData]);

    const handleOpenDetail = (item: FeedbackItem) => {
        setSelectedItem(item);
        setReplyText(item.adminReply || "");
        setStatusChange(item.status);
        setDrawerOpen(true);
    };

    const handleSaveReply = async () => {
        if (!selectedItem) return;
        setSaving(true);
        try {
            const updated = await updateAdminFeedback(selectedItem.id, {
                status: statusChange,
                adminReply: replyText.trim(),
            });
            message.success("已更新反馈状态与答复内容");
            setSelectedItem(updated);
            // Refresh list in place
            setList((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新失败");
        } finally {
            setSaving(false);
        }
    };

    const handleArchive = async (id: string, archive: boolean) => {
        try {
            const updated = await archiveAdminFeedback(id, archive);
            message.success(archive ? "已将反馈移入历史归档" : "已将反馈移出归档并恢复活跃");
            if (selectedItem?.id === id) {
                setSelectedItem(updated);
            }
            void loadData();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        }
    };

    // Calculate metrics
    const pendingCount = list.filter((i) => i.status === "pending" && !i.archived).length;
    const processingCount = list.filter((i) => i.status === "processing" && !i.archived).length;
    const resolvedCount = list.filter((i) => i.status === "resolved" && !i.archived).length;

    const columns: ColumnsType<FeedbackItem> = [
        {
            title: "提交时间",
            dataIndex: "createdAt",
            width: 108,
            render: (value: string) => <AdminRecordTime value={value} />,
        },
        {
            title: "反馈",
            dataIndex: "title",
            key: "title",
            render: (_: unknown, record: FeedbackItem) => {
                let attCount = 0;
                try {
                    if (record.attachments) {
                        attCount = JSON.parse(record.attachments).length;
                    }
                } catch {}

                return (
                    <AdminRecordCell
                        primary={
                            <button type="button" className="max-w-full truncate text-start hover:underline" title={record.title} onClick={() => handleOpenDetail(record)}>
                                {record.title}
                            </button>
                        }
                        secondary={[attCount > 0 && `${attCount} 个附件`, record.content].filter(Boolean).join(" · ")}
                    />
                );
            },
        },
        { title: "类型", dataIndex: "type", width: 100, render: (value: FeedbackType) => <AdminFieldTag>{typeLabels[value]}</AdminFieldTag> },
        {
            title: "提交用户",
            key: "user",
            width: 150,
            render: (_, record) => <AdminRecordCell primary={record.userName || "匿名"} secondary={record.contact} />,
        },
        {
            title: "状态",
            dataIndex: "status",
            key: "status",
            width: 110,
            render: (_, record) => <AdminRecordCell primary={<AdminStatusBadge {...statusConfig[record.status]} />} secondary={[record.archived && "已归档", record.adminReply && "已答复"].filter(Boolean).join(" · ")} />,
        },
        {
            title: "操作",
            key: "action",
            width: 160,
            render: (_: unknown, record: FeedbackItem) => (
                <Space size="small">
                    <Button size="small" type="link" onClick={() => handleOpenDetail(record)}>
                        详情回复
                    </Button>
                    <Popconfirm
                        title={record.archived ? "确定将此反馈移出归档吗？" : "确定归档此反馈吗？"}
                        description={record.archived ? "移出后将重新回到活跃收件箱中跟进" : "归档后移入历史归档，用户与管理员仍可随时完整查阅"}
                        onConfirm={() => handleArchive(record.id, !record.archived)}
                        okText={record.archived ? "移出归档" : "归档"}
                        cancelText="取消"
                    >
                        <Button size="small" type="text" icon={record.archived ? <ArchiveRestore className="size-3.5" /> : <Archive className="size-3.5" />} className={cn(record.archived ? "text-primary" : "text-muted-foreground hover:text-foreground")}>
                            {record.archived ? "移出归档" : "归档"}
                        </Button>
                    </Popconfirm>
                </Space>
            ),
        },
    ];

    let selectedAttachments: FeedbackAttachment[] = [];
    try {
        if (selectedItem?.attachments) selectedAttachments = JSON.parse(selectedItem.attachments);
    } catch {}

    let selectedEnv: Record<string, string> = {};
    try {
        if (selectedItem?.environment) selectedEnv = JSON.parse(selectedItem.environment);
    } catch {}

    return (
        <AdminPageFrame title="用户反馈" scroll>
            <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border/70 bg-card px-4 py-3">
                    <div>
                        <p className="text-sm font-medium text-foreground">前台用户反馈入口</p>
                        <p className="mt-0.5 text-xs text-muted-foreground">关闭后隐藏工作台的反馈按钮，不影响历史反馈和后台查看。</p>
                    </div>
                    <Switch checked={feedbackEnabled} loading={feedbackSwitchSaving} onChange={(checked) => void toggleFeedback(checked)} checkedChildren="开放" unCheckedChildren="关闭" />
                </div>
                <p className="text-xs text-muted-foreground">
                    共 {total} 条 · 本页待处理 {pendingCount}，处理中 {processingCount}，已解决 {resolvedCount}
                </p>

                {/* Filter and Search Bar */}
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                        <Segmented
                            value={archivedTab}
                            onChange={(v) => {
                                setArchivedTab(v as "active" | "archived" | "all");
                                setPage(1);
                            }}
                            options={[
                                { label: "进行中反馈", value: "active" },
                                { label: "历史归档", value: "archived" },
                                { label: "全部反馈", value: "all" },
                            ]}
                            className="bg-muted/40"
                        />
                        <Input
                            placeholder="搜索标题、内容、用户或联系方式"
                            prefix={<Search className="size-3.5 text-muted-foreground mr-1" />}
                            value={keyword}
                            onChange={(e) => setKeyword(e.target.value)}
                            onPressEnter={() => {
                                setPage(1);
                                void loadData();
                            }}
                            allowClear
                            className="w-56 h-8 text-xs"
                        />
                        <Select
                            value={typeFilter}
                            onChange={(v) => {
                                setTypeFilter(v);
                                setPage(1);
                            }}
                            className="w-28 h-8 text-xs"
                            options={[
                                { label: "全部类型", value: "all" },
                                { label: "Bug 缺陷", value: "bug" },
                                { label: "功能提议", value: "feature" },
                                { label: "体验建议", value: "improvement" },
                                { label: "其他意见", value: "other" },
                            ]}
                        />
                        <Select
                            value={statusFilter}
                            onChange={(v) => {
                                setStatusFilter(v);
                                setPage(1);
                            }}
                            className="w-28 h-8 text-xs"
                            options={[
                                { label: "全部状态", value: "all" },
                                { label: "待处理", value: "pending" },
                                { label: "处理中", value: "processing" },
                                { label: "已解决", value: "resolved" },
                                { label: "已关闭", value: "closed" },
                            ]}
                        />
                        <Button
                            size="small"
                            type="primary"
                            onClick={() => {
                                setPage(1);
                                void loadData();
                            }}
                        >
                            查询
                        </Button>
                    </div>

                    <Button size="small" icon={<RefreshCw className={cn("size-3.5", loading && "animate-spin")} />} onClick={() => void loadData()}>
                        刷新
                    </Button>
                </div>

                {/* Feedback Table */}
                <AdminDataTable<FeedbackItem>
                    empty={<AdminTableEmpty title="没有匹配的反馈" />}
                    table={{
                        columns,
                        dataSource: list,
                        rowKey: "id",
                        loading,
                        size: "small",
                        scroll: { x: 900 },
                        tableLayout: "fixed",
                        pagination: {
                            current: page,
                            pageSize: limit,
                            total,
                            showSizeChanger: true,
                            pageSizeOptions: ["15", "30", "50"],
                            onChange: (p, l) => {
                                setPage(p);
                                setLimit(l);
                            },
                        },
                    }}
                />
            </div>

            {/* Detail & Reply Drawer */}
            <AdminDrawer
                open={drawerOpen}
                onClose={() => setDrawerOpen(false)}
                detail
                title={
                    <div className="flex items-center gap-2">
                        <span>反馈详情</span>
                        {selectedItem && <AdminStatusBadge {...statusConfig[selectedItem.status]} />}
                    </div>
                }
            >
                {selectedItem ? (
                    <div className="admin-record-layout">
                        <AdminRecordFacts
                            title="提交信息"
                            entries={[
                                ["提交用户", selectedItem.userName || "匿名"],
                                ["联系方式", selectedItem.contact || "未填写"],
                                ["反馈类型", typeLabels[selectedItem.type]],
                                ["提交时间", new Date(selectedItem.createdAt).toLocaleString("zh-CN")],
                                ["归档", selectedItem.archived ? "已归档" : "未归档"],
                            ]}
                        />
                        <div className="min-w-0 space-y-5">
                            {/* Content */}
                            <div>
                                <h2 className="mb-2 break-words text-base font-semibold">{selectedItem.title}</h2>
                                <p className="whitespace-pre-wrap break-words leading-relaxed">{selectedItem.content}</p>
                            </div>

                            {/* Attachments */}
                            {selectedAttachments.length > 0 ? (
                                <div>
                                    <label className="block text-xs font-semibold text-foreground mb-2">附件清单 ({selectedAttachments.length})</label>
                                    <div className="grid grid-cols-2 gap-2">
                                        {selectedAttachments.map((att) => {
                                            // att.url 是提交者本人的 /api/resources/:id/file，管理员会被资源归属校验拒绝，后台改走管理员资源接口。
                                            const fileUrl = adminResourceFileUrl(att.id);
                                            return (
                                                <div key={att.id} className="flex items-center gap-2 rounded-lg border border-border/60 bg-muted/25 p-2">
                                                    {att.type === "image" ? (
                                                        <AntImage src={fileUrl} alt={att.name} width={36} height={36} className="rounded object-cover" />
                                                    ) : (
                                                        <button type="button" aria-label={`预览视频 ${att.name}`} onClick={() => setPreviewVideoUrl(fileUrl)} className="size-9 rounded bg-muted flex items-center justify-center">
                                                            <Play className="size-4 fill-current ml-0.5" />
                                                        </button>
                                                    )}
                                                    <div className="min-w-0 flex-1">
                                                        <p className="truncate text-xs font-medium" title={att.name}>
                                                            {att.name}
                                                        </p>
                                                        <p className="text-[var(--fs-label)] text-muted-foreground">{(att.size / (1024 * 1024)).toFixed(1)} MB</p>
                                                    </div>
                                                </div>
                                            );
                                        })}
                                    </div>
                                </div>
                            ) : null}

                            {/* Environment Info */}
                            {Object.keys(selectedEnv).length > 0 ? (
                                <details className="rounded-lg border border-border/50 bg-muted/10 p-2 text-[var(--fs-label)] text-muted-foreground">
                                    <summary className="cursor-pointer font-medium hover:text-foreground">客户端诊断环境快照</summary>
                                    <div className="mt-2 space-y-1 font-mono text-[var(--fs-label)] bg-black/20 p-2 rounded">
                                        {Object.entries(selectedEnv).map(([k, v]) => (
                                            <div key={k} className="flex gap-2">
                                                <span className="text-muted-foreground">{k}:</span>
                                                <span className="text-foreground/80 break-all">{v}</span>
                                            </div>
                                        ))}
                                    </div>
                                </details>
                            ) : null}

                            {/* Admin Action & Reply Section */}
                            <div className="border-t border-border/60 pt-4 space-y-3">
                                <h4 className="font-semibold text-xs text-foreground">处理状态与官方答复</h4>

                                <div>
                                    <label className="block text-xs text-muted-foreground mb-1">更新处理状态</label>
                                    <Select
                                        value={statusChange}
                                        onChange={(v) => setStatusChange(v as FeedbackStatus)}
                                        className="w-full"
                                        options={[
                                            { label: "待处理 (Pending)", value: "pending" },
                                            { label: "处理中 / 评估中 (Processing)", value: "processing" },
                                            { label: "已解决 / 已采纳 (Resolved)", value: "resolved" },
                                            { label: "已关闭 / 暂不采纳 (Closed)", value: "closed" },
                                        ]}
                                    />
                                </div>

                                <div>
                                    <label htmlFor="feedback-admin-reply" className="block text-xs text-muted-foreground mb-1">
                                        给用户的答复
                                    </label>
                                    <Input.TextArea id="feedback-admin-reply" rows={4} value={replyText} onChange={(e) => setReplyText(e.target.value)} />
                                </div>

                                <div className="flex items-center justify-between pt-1">
                                    <Button icon={selectedItem.archived ? <ArchiveRestore className="size-3.5" /> : <Archive className="size-3.5" />} onClick={() => handleArchive(selectedItem.id, !selectedItem.archived)}>
                                        {selectedItem.archived ? "移出归档" : "归档此反馈"}
                                    </Button>
                                    <div className="flex items-center gap-2">
                                        <Button onClick={() => setDrawerOpen(false)}>取消</Button>
                                        <Button type="primary" loading={saving} onClick={handleSaveReply} icon={<Send className="size-3.5" />}>
                                            保存并答复
                                        </Button>
                                    </div>
                                </div>
                            </div>
                        </div>
                    </div>
                ) : null}
                {previewVideoUrl ? (
                    <AdminModal open getContainer={false} onCancel={() => setPreviewVideoUrl(null)} footer={null} width={720} title="附件视频预览">
                        <div className="py-2">
                            <video src={previewVideoUrl} controls autoPlay className="w-full max-h-[60vh] rounded-lg bg-black" />
                        </div>
                    </AdminModal>
                ) : null}
            </AdminDrawer>
        </AdminPageFrame>
    );
}
