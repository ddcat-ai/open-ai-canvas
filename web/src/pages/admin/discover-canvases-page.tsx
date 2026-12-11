import { useCallback, useEffect, useRef, useState } from "react";
import { App, Button, Form, Input, InputNumber, Modal, Progress, Switch } from "antd";
import type { ColumnsType } from "antd/es/table";
import { CloudUpload, Eye, LayoutGrid, Pencil, Plus, RefreshCw, Search, Trash2 } from "lucide-react";

import { Select } from "@/components/ui/base/select";
import { DiscoverPreviewModal } from "@/pages/discover/discover-preview-modal";
import {
    createAdminDiscoverCanvas,
    deleteAdminDiscoverCanvas,
    listAdminDiscoverCanvases,
    listAdminDiscoverSourceCanvases,
    publishAdminDiscoverCanvas,
    unpublishAdminDiscoverCanvas,
    updateAdminDiscoverCanvas,
    type DiscoverCanvasItem,
    type DiscoverCanvasStatus,
    type DiscoverSourceCanvasSummary,
} from "@/services/api/discover";
import { uploadResourceFile } from "@/services/api/resources";
import { AdminPageFrame } from "./components/admin-shell";
import { AdminDataTable, AdminStatusBadge, AdminTableEmpty, PaginationBar } from "./components/admin-ui";
import { AdminFieldTag, AdminRecordCell, AdminRecordFacts, AdminRecordTime } from "./ui/record";

const STATUS_META: Record<DiscoverCanvasStatus, { label: string; tone: "neutral" | "success" | "warning" }> = {
    draft: { label: "草稿", tone: "neutral" },
    published: { label: "已上架", tone: "success" },
    unpublished: { label: "已下架", tone: "warning" },
};

const CATEGORY_PRESETS = ["短剧分镜", "电商商拍", "剧情广告", "角色一致性", "通用工作流"];

type DiscoverFormValues = {
    sourceCanvasId?: string;
    title: string;
    category: string;
    tagsText?: string;
    description?: string;
    coverResourceId?: string;
    sortOrder?: number;
    publishNow?: boolean;
    refreshSnapshot?: boolean;
};

function parseTagsText(value?: string) {
    if (!value) return [];
    return Array.from(
        new Set(
            value
                .split(/[,，\n]/)
                .map((tag) => tag.trim())
                .filter(Boolean),
        ),
    );
}

function formatBytes(bytes: number) {
    if (!bytes || bytes <= 0) return "0 KB";
    if (bytes >= 1 << 30) return `${(bytes / (1 << 30)).toFixed(1)} GB`;
    if (bytes >= 1 << 20) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
    return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

export default function AdminDiscoverCanvasesPage() {
    const { message, modal } = App.useApp();
    const [form] = Form.useForm<DiscoverFormValues>();
    const customCoverId = Form.useWatch("coverResourceId", form);

    const [items, setItems] = useState<DiscoverCanvasItem[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [savingId, setSavingId] = useState("");
    const [statusFilter, setStatusFilter] = useState<DiscoverCanvasStatus | "all">("all");
    const [search, setSearch] = useState("");
    const [debouncedSearch, setDebouncedSearch] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);

    const [formOpen, setFormOpen] = useState(false);
    const [editing, setEditing] = useState<DiscoverCanvasItem | null>(null);
    const [formSaving, setFormSaving] = useState(false);
    const [sourceCanvases, setSourceCanvases] = useState<DiscoverSourceCanvasSummary[]>([]);
    const [sourceLoading, setSourceLoading] = useState(false);

    const [uploadingCover, setUploadingCover] = useState(false);
    const [uploadProgress, setUploadProgress] = useState(0);
    const coverInputRef = useRef<HTMLInputElement>(null);

    const [previewItem, setPreviewItem] = useState<DiscoverCanvasItem | null>(null);

    useEffect(() => {
        const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), 250);
        return () => window.clearTimeout(timer);
    }, [search]);

    const reload = useCallback(async () => {
        setLoading(true);
        try {
            const result = await listAdminDiscoverCanvases({
                page,
                pageSize,
                status: statusFilter,
                q: debouncedSearch || undefined,
            });
            setItems(result.items);
            setTotal(result.total);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取发现画布列表失败");
        } finally {
            setLoading(false);
        }
    }, [debouncedSearch, message, page, pageSize, statusFilter]);

    useEffect(() => {
        void reload();
    }, [reload]);

    const loadSourceCanvases = async (q = "") => {
        setSourceLoading(true);
        try {
            const res = await listAdminDiscoverSourceCanvases(q, 50);
            setSourceCanvases(res.items);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "加载源画布列表失败");
        } finally {
            setSourceLoading(false);
        }
    };

    const openCreate = () => {
        setEditing(null);
        form.setFieldsValue({
            sourceCanvasId: "",
            title: "",
            category: "短剧分镜",
            tagsText: "",
            description: "",
            coverResourceId: "",
            sortOrder: 0,
            publishNow: true,
            refreshSnapshot: false,
        });
        setUploadProgress(0);
        setFormOpen(true);
        void loadSourceCanvases("");
    };

    const openEdit = (record: DiscoverCanvasItem) => {
        setEditing(record);
        form.setFieldsValue({
            sourceCanvasId: record.sourceCanvasId || "",
            title: record.title,
            category: record.category || "短剧分镜",
            tagsText: record.tags.join("，"),
            description: record.description,
            coverResourceId: record.customCover ? record.coverResourceId : "",
            sortOrder: record.sortOrder,
            refreshSnapshot: false,
        });
        setUploadProgress(0);
        setFormOpen(true);
    };

    const handleUploadCover = async (file: File | null) => {
        if (!file || uploadingCover) return;
        if (!file.type.startsWith("image/")) {
            message.error("封面只支持图片文件");
            return;
        }
        setUploadingCover(true);
        setUploadProgress(0);
        try {
            const resource = await uploadResourceFile(file, "image", { fileName: file.name }, (uploaded, totalBytes) => {
                setUploadProgress(totalBytes > 0 ? Math.round((uploaded / totalBytes) * 100) : 0);
            });
            form.setFieldsValue({ coverResourceId: resource.id });
            message.success("自定义封面已上传");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "封面上传失败");
        } finally {
            if (coverInputRef.current) coverInputRef.current.value = "";
            setUploadingCover(false);
        }
    };

    const handleSubmit = async (values: DiscoverFormValues) => {
        setFormSaving(true);
        try {
            const tags = parseTagsText(values.tagsText);
            if (editing) {
                await updateAdminDiscoverCanvas(editing.id, {
                    title: values.title.trim(),
                    category: values.category.trim(),
                    tags,
                    description: values.description?.trim() || "",
                    coverResourceId: (values.coverResourceId?.trim() || "") === (editing.customCover ? editing.coverResourceId : "") ? undefined : values.coverResourceId?.trim() || "",
                    sortOrder: values.sortOrder ?? 0,
                    refreshSnapshot: Boolean(values.refreshSnapshot),
                });
                message.success(values.refreshSnapshot ? "已更新并重新同步源画布快照" : "已保存发现画布信息");
            } else {
                const sourceCanvasId = (values.sourceCanvasId || "").trim();
                if (!sourceCanvasId) {
                    message.error("请选择源画布");
                    setFormSaving(false);
                    return;
                }
                await createAdminDiscoverCanvas({
                    sourceCanvasId,
                    title: values.title.trim(),
                    category: values.category.trim(),
                    tags,
                    description: values.description?.trim() || "",
                    coverResourceId: values.coverResourceId?.trim() || "",
                    sortOrder: values.sortOrder ?? 0,
                    publishNow: Boolean(values.publishNow),
                });
                message.success(values.publishNow ? "已生成脱敏快照并上架到发现广场" : "已保存为发现草稿");
            }
            setFormOpen(false);
            void reload();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存发现画布失败");
        } finally {
            setFormSaving(false);
        }
    };

    const togglePublish = async (record: DiscoverCanvasItem) => {
        setSavingId(record.id);
        try {
            if (record.status === "published") {
                await unpublishAdminDiscoverCanvas(record.id);
                message.success(`已下架「${record.title}」`);
            } else {
                await publishAdminDiscoverCanvas(record.id);
                message.success(`已上架「${record.title}」`);
            }
            void reload();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新上架状态失败");
        } finally {
            setSavingId("");
        }
    };

    const confirmDelete = (record: DiscoverCanvasItem) => {
        modal.confirm({
            title: `删除发现画布「${record.title}」？`,
            content: "删除后不会影响源画布以及用户已经复刻过的画布副本。",
            okText: "确认删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                await deleteAdminDiscoverCanvas(record.id);
                message.success("已删除");
                void reload();
            },
        });
    };

    const columns: ColumnsType<DiscoverCanvasItem> = [
        {
            title: "画布模板",
            key: "title",
            width: 340,
            render: (_, record) => (
                <div className="flex items-center gap-3">
                    <div className="h-14 w-11 shrink-0 overflow-hidden rounded-md border border-[var(--admin-border)] bg-[var(--admin-surface-2)]">
                        {record.coverUrl ? (
                            <img src={record.coverUrl} alt={record.title} className="h-full w-full object-cover" />
                        ) : (
                            <div className="grid h-full w-full place-items-center text-[var(--admin-text-muted)]">
                                <LayoutGrid className="size-4" />
                            </div>
                        )}
                    </div>
                    <div className="min-w-0 flex-1 space-y-1">
                        <AdminRecordCell primary={record.title} secondary={record.description || `源画布：${record.sourceCanvasId || "-"}`} />
                        <div className="flex flex-wrap gap-1">
                            <AdminFieldTag>{record.category || "未分类"}</AdminFieldTag>
                            {record.tags.slice(0, 3).map((tag) => (
                                <AdminFieldTag key={tag}>#{tag}</AdminFieldTag>
                            ))}
                        </div>
                    </div>
                </div>
            ),
        },
        {
            title: "内容规模",
            key: "scale",
            width: 170,
            render: (_, record) => (
                <AdminRecordFacts
                    title="内容规模"
                    entries={[
                        ["节点", `${record.nodeCount}`],
                        ["素材", `${record.assetCount} 份`],
                        ["体积", formatBytes(record.totalBytes)],
                    ]}
                />
            ),
        },
        {
            title: "互动数据",
            key: "metrics",
            width: 170,
            render: (_, record) => (
                <AdminRecordFacts
                    title="互动数据"
                    entries={[
                        ["浏览", String(record.viewCount)],
                        ["点赞", String(record.likeCount)],
                        ["复刻", String(record.cloneCount)],
                    ]}
                />
            ),
        },
        {
            title: "状态 / 排序",
            key: "status",
            width: 130,
            render: (_, record) => {
                const meta = STATUS_META[record.status];
                return (
                    <div className="space-y-1">
                        <AdminStatusBadge label={meta.label} tone={meta.tone} />
                        <div className="text-xs text-[var(--admin-text-muted)]">权重：{record.sortOrder}</div>
                    </div>
                );
            },
        },
        {
            title: "更新时间",
            key: "updatedAt",
            width: 140,
            render: (_, record) => <AdminRecordTime value={record.updatedAt} />,
        },
        {
            title: "操作",
            key: "actions",
            width: 240,
            align: "right",
            render: (_, record) => (
                <div className="flex flex-wrap justify-end gap-1.5">
                    <Button size="small" icon={<Eye className="size-3.5" />} onClick={() => setPreviewItem(record)}>
                        预览
                    </Button>
                    <Button size="small" icon={<Pencil className="size-3.5" />} onClick={() => openEdit(record)}>
                        编辑
                    </Button>
                    <Button size="small" loading={savingId === record.id} onClick={() => void togglePublish(record)}>
                        {record.status === "published" ? "下架" : "上架"}
                    </Button>
                    {record.status !== "published" ? <Button size="small" danger icon={<Trash2 className="size-3.5" />} onClick={() => confirmDelete(record)} aria-label="删除" /> : null}
                </div>
            ),
        },
    ];

    return (
        <AdminPageFrame
            title="发现画布管理"
            description="管理首页「发现广场」上架的画布模板快照。一期由管理员统一上架、调序与上下架；用户复刻时执行方案 A 物理深拷贝。"
            actions={
                <div className="flex items-center gap-2">
                    <Button icon={<RefreshCw className="size-4" />} onClick={() => void reload()} loading={loading}>
                        刷新
                    </Button>
                    <Button type="primary" icon={<Plus className="size-4" />} onClick={openCreate}>
                        新增上架画布
                    </Button>
                </div>
            }
        >
            <AdminDataTable
                toolbar={
                    <Input
                        className="app-list-search"
                        allowClear
                        prefix={<Search className="size-3.5 opacity-60" />}
                        placeholder="搜索模板标题或标签…"
                        value={search}
                        onChange={(e) => {
                            setSearch(e.target.value);
                            setPage(1);
                        }}
                    />
                }
                toolbarFilters={
                    <Select
                        value={statusFilter}
                        className="w-32"
                        ariaLabel="筛选状态"
                        onChange={(value) => {
                            setStatusFilter(value as DiscoverCanvasStatus | "all");
                            setPage(1);
                        }}
                        options={[
                            { label: "全部状态", value: "all" },
                            { label: "已上架", value: "published" },
                            { label: "草稿", value: "draft" },
                            { label: "已下架", value: "unpublished" },
                        ]}
                    />
                }
                toolbarActive={Boolean(debouncedSearch || statusFilter !== "all")}
                onReset={() => {
                    setSearch("");
                    setDebouncedSearch("");
                    setStatusFilter("all");
                    setPage(1);
                }}
                skeletonColumns={6}
                table={{
                    className: "app-data-table",
                    size: "small",
                    sticky: true,
                    rowKey: (item) => item.id,
                    loading,
                    columns,
                    dataSource: items,
                    pagination: false,
                    scroll: { x: 1120 },
                }}
                empty={<AdminTableEmpty title="暂无发现画布" description="点击右上角「新增上架画布」或直接在画布编辑器分享弹窗内上架" />}
                footer={
                    <PaginationBar
                        alwaysShow
                        current={page}
                        pageSize={pageSize}
                        total={total}
                        onChange={(nextPage, nextSize) => {
                            setPage(nextSize !== pageSize ? 1 : nextPage);
                            setPageSize(nextSize);
                        }}
                    />
                }
            />

            <Modal
                open={formOpen}
                onCancel={() => setFormOpen(false)}
                title={editing ? "编辑发现画布" : "新增发现画布快照"}
                onOk={() => void form.submit()}
                confirmLoading={formSaving}
                okButtonProps={{ disabled: uploadingCover }}
                okText={editing ? "保存修改" : "生成快照"}
                destroyOnHidden
                width={580}
            >
                <Form form={form} layout="vertical" onFinish={(values) => void handleSubmit(values)} className="mt-3">
                    {!editing ? (
                        <Form.Item label="选择源画布" name="sourceCanvasId" rules={[{ required: true, message: "请选择一个源画布" }]}>
                            <Select
                                showSearch
                                optionFilterProp="label"
                                loading={sourceLoading}
                                placeholder="搜索并选择画布（生成独立脱敏快照）"
                                options={sourceCanvases.map((c) => ({
                                    value: c.id,
                                    label: `${c.title || "未命名画布"} (${c.id.slice(0, 8)})`,
                                }))}
                                onChange={(val) => {
                                    const picked = sourceCanvases.find((c) => c.id === val);
                                    if (picked && !String(form.getFieldValue("title") || "").trim()) {
                                        form.setFieldsValue({ title: picked.title || "未命名画布" });
                                    }
                                }}
                            />
                        </Form.Item>
                    ) : null}

                    <Form.Item label="展示标题" name="title" rules={[{ required: true, message: "请输入标题" }]}>
                        <Input placeholder="例如：羽绒服爆款带货分镜模板" maxLength={120} />
                    </Form.Item>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                        <Form.Item label="分类" name="category">
                            <Select options={CATEGORY_PRESETS.map((c) => ({ label: c, value: c }))} ariaLabel="画布分类" />
                        </Form.Item>
                        <Form.Item label="排序权重（越大越靠前）" name="sortOrder">
                            <InputNumber className="w-full" min={-999} max={9999} />
                        </Form.Item>
                    </div>

                    <Form.Item label="标签（逗号分隔）" name="tagsText">
                        <Input placeholder="例如：短剧, 羽绒服, 剧情广告" />
                    </Form.Item>

                    <Form.Item label="模板简介" name="description">
                        <Input.TextArea rows={2} placeholder="向用户介绍该画布的适用场景和核心玩法" maxLength={500} />
                    </Form.Item>

                    <Form.Item label="发现页封面" extra="留空使用快照中的画布封面；画布未设置时自动选图。自定义封面会在刷新快照时保留。" name="coverResourceId">
                        <Input
                            placeholder="使用源画布封面，或指定自定义图片资源 ID"
                            suffix={
                                <>
                                    {customCoverId?.trim() && (
                                        <Button type="link" size="small" disabled={uploadingCover} onClick={() => form.setFieldValue("coverResourceId", "")}>
                                            使用源画布封面
                                        </Button>
                                    )}
                                    <Button size="small" type="link" icon={<CloudUpload className="size-3.5" />} loading={uploadingCover} onClick={() => coverInputRef.current?.click()}>
                                        上传封面
                                    </Button>
                                </>
                            }
                        />
                    </Form.Item>
                    <input ref={coverInputRef} type="file" accept="image/*" className="hidden" onChange={(e) => void handleUploadCover(e.target.files?.[0] || null)} />
                    {uploadingCover ? <Progress percent={uploadProgress} size="small" className="mb-3" /> : null}

                    {editing ? (
                        <Form.Item label="同步源画布最新节点与素材" name="refreshSnapshot" valuePropName="checked">
                            <Switch checkedChildren="重新生成快照" unCheckedChildren="保持当前快照" />
                        </Form.Item>
                    ) : (
                        <Form.Item label="创建后立即上架到发现广场" name="publishNow" valuePropName="checked">
                            <Switch checkedChildren="立即上架" unCheckedChildren="保存为草稿" />
                        </Form.Item>
                    )}
                </Form>
            </Modal>

            <DiscoverPreviewModal item={previewItem} open={Boolean(previewItem)} adminMode onClose={() => setPreviewItem(null)} />
        </AdminPageFrame>
    );
}
