import { useCallback, useEffect, useMemo, useState } from "react";
import { App, Button, Input, Modal, Spin, Switch } from "antd";
import copyToClipboard from "copy-to-clipboard";
import { Copy, LayoutGrid, Link2, RefreshCw, Share2, Unlink } from "lucide-react";

import { Select } from "@/components/ui/base/select";
import { canvasThemes } from "@/lib/canvas-theme";
import { createCanvasShare, deleteCanvasShare, getCanvasShare, type CanvasShareStatus } from "@/services/api/canvas-share";
import { createAdminDiscoverCanvas } from "@/services/api/discover";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { useUserStore } from "@/stores/use-user-store";

const DISCOVER_CATEGORIES = ["短剧分镜", "电商商拍", "剧情广告", "角色一致性", "通用工作流"];

export function CanvasShareModal({ projectId, open, onClose, beforeCreate }: { projectId: string; open: boolean; onClose: () => void; beforeCreate: () => Promise<boolean | void> }) {
    const { message, modal } = App.useApp();
    const theme = canvasThemes[useActiveTheme()];
    const isAdmin = useUserStore((state) => state.user?.role === "admin");

    const [activeTab, setActiveTab] = useState<"share" | "discover">("share");
    const [share, setShare] = useState<CanvasShareStatus>({ enabled: false });
    const [expiresDays, setExpiresDays] = useState(0);
    const [loading, setLoading] = useState(false);
    const [submitting, setSubmitting] = useState(false);

    const [discoverTitle, setDiscoverTitle] = useState("");
    const [discoverCategory, setDiscoverCategory] = useState("短剧分镜");
    const [discoverTags, setDiscoverTags] = useState("");
    const [discoverDesc, setDiscoverDesc] = useState("");
    const [discoverPublishNow, setDiscoverPublishNow] = useState(true);
    const [publishingDiscover, setPublishingDiscover] = useState(false);

    const shareUrl = useMemo(() => (share.token ? `${window.location.origin}/share/canvas/${share.token}` : ""), [share.token]);

    const load = useCallback(async () => {
        setLoading(true);
        try {
            const result = await getCanvasShare(projectId);
            setShare(result.share);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取分享状态失败");
        } finally {
            setLoading(false);
        }
    }, [message, projectId]);

    useEffect(() => {
        if (open) {
            setActiveTab("share");
            void load();
        }
    }, [load, open]);

    const copy = async (value = shareUrl) => {
        if (!value) return;
        // http 环境或非安全上下文没有 navigator.clipboard（undefined），回退 execCommand。
        if (navigator.clipboard?.writeText) {
            try {
                await navigator.clipboard.writeText(value);
                message.success("分享链接已复制");
                return;
            } catch {
                // 失权或焦点丢失时走兜底，不直接报错。
            }
        }
        // copy-to-clipboard 返回 Promise<boolean>（modern 模式优先 execCommand 兜底）。
        void copyToClipboard(value);
        message.success("分享链接已复制");
    };

    const create = async (rotate = false) => {
        setSubmitting(true);
        try {
            const saved = await beforeCreate();
            if (saved === false) return;
            const result = await createCanvasShare(projectId, { expiresDays, rotate });
            setShare(result.share);
            const url = result.share.token ? `${window.location.origin}/share/canvas/${result.share.token}` : "";
            await copy(url);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "创建分享链接失败");
        } finally {
            setSubmitting(false);
        }
    };

    const revoke = () =>
        modal.confirm({
            title: "停止公开分享？",
            content: "现有分享链接会立即失效，原画布内容不会被删除。",
            okText: "停止分享",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                await deleteCanvasShare(projectId);
                setShare({ enabled: false });
                message.success("已停止分享");
            },
        });

    const publishToDiscover = async () => {
        setPublishingDiscover(true);
        try {
            const saved = await beforeCreate();
            if (saved === false) return;
            const tags = Array.from(
                new Set(
                    discoverTags
                        .split(/[,，\n]/)
                        .map((tag) => tag.trim())
                        .filter(Boolean),
                ),
            );
            const { item } = await createAdminDiscoverCanvas({
                sourceCanvasId: projectId,
                title: discoverTitle.trim() || undefined,
                category: discoverCategory,
                tags,
                description: discoverDesc.trim() || undefined,
                publishNow: discoverPublishNow,
            });
            message.success(item.status === "published" ? `「${item.title}」已上架到发现广场` : `「${item.title}」已保存到发现画布草稿`);
            onClose();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "上架到发现广场失败");
        } finally {
            setPublishingDiscover(false);
        }
    };

    return (
        <Modal title={<span className="inline-flex items-center gap-2"><Share2 className="size-4" />分享画布</span>} open={open} onCancel={onClose} footer={null} centered width={540} destroyOnHidden>
            {isAdmin ? (
                <div className="mb-4 flex gap-2 border-b pb-3" style={{ borderColor: theme.node.stroke }}>
                    <Button type={activeTab === "share" ? "primary" : "default"} size="small" icon={<Link2 className="size-3.5" />} onClick={() => setActiveTab("share")}>
                        公开分享链接
                    </Button>
                    <Button type={activeTab === "discover" ? "primary" : "default"} size="small" icon={<LayoutGrid className="size-3.5" />} onClick={() => setActiveTab("discover")}>
                        上架到发现广场
                    </Button>
                </div>
            ) : null}

            {activeTab === "discover" && isAdmin ? (
                <div className="space-y-3">
                    <p className="text-xs leading-5" style={{ color: theme.node.muted }}>
                        系统会自动将当前画布保存并生成独立脱敏快照，剥离密钥与任务运行态；其他用户可通过「一键同款」深拷贝画布与素材。
                    </p>
                    <div className="space-y-2.5">
                        <Input placeholder="模板展示标题（留空则使用当前画布标题）" value={discoverTitle} onChange={(e) => setDiscoverTitle(e.target.value)} maxLength={120} />
                        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                            <Select value={discoverCategory} onChange={setDiscoverCategory} options={DISCOVER_CATEGORIES.map((c) => ({ label: c, value: c }))} ariaLabel="选择发现广场分类" />
                            <Input placeholder="标签（逗号分隔）" value={discoverTags} onChange={(e) => setDiscoverTags(e.target.value)} />
                        </div>
                        <Input.TextArea rows={2} placeholder="模板简介（可选）" value={discoverDesc} onChange={(e) => setDiscoverDesc(e.target.value)} maxLength={500} />
                        <div className="flex items-center justify-between pt-1">
                            <label className="inline-flex items-center gap-2 text-xs" style={{ color: theme.node.muted }}>
                                <Switch size="small" checked={discoverPublishNow} onChange={setDiscoverPublishNow} />
                                生成快照后立即上架
                            </label>
                            <Button type="primary" icon={<LayoutGrid className="size-4" />} loading={publishingDiscover} onClick={() => void publishToDiscover()}>
                                {discoverPublishNow ? "立即上架到发现" : "保存为发现草稿"}
                            </Button>
                        </div>
                    </div>
                </div>
            ) : (
                <Spin spinning={loading}>
                    <div className={isAdmin ? "" : "border-t pt-5"} style={{ borderColor: theme.node.stroke }}>
                        <p className="mb-4 text-sm leading-6" style={{ color: theme.node.muted }}>
                            获得链接的人无需登录即可查看。访客可拖动画布节点并临时添加节点，但刷新后会恢复，不能修改原画布或执行生成。
                        </p>
                        {share.enabled && shareUrl ? (
                            <div className="space-y-4">
                                <Input value={shareUrl} readOnly suffix={<Button type="text" className="!h-7 !w-7 !min-w-7 !p-0" icon={<Copy className="size-3.5" />} onClick={() => void copy()} aria-label="复制分享链接" />} />
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                    <span className="text-xs" style={{ color: theme.node.muted }}>{share.expiresAt ? `有效至 ${new Date(share.expiresAt).toLocaleString("zh-CN")}` : "长期有效，直至手动停止分享"}</span>
                                    <div className="flex gap-2">
                                        <Button icon={<RefreshCw className="size-3.5" />} loading={submitting} onClick={() => void create(true)}>重新生成链接</Button>
                                        <Button danger icon={<Unlink className="size-3.5" />} onClick={revoke}>停止分享</Button>
                                    </div>
                                </div>
                            </div>
                        ) : (
                            <div className="flex items-center gap-2">
                                <Select value={expiresDays} onChange={setExpiresDays} className="min-w-40" options={[{ value: 0, label: "长期有效" }, { value: 7, label: "7 天有效" }, { value: 30, label: "30 天有效" }]} />
                                <Button type="primary" icon={<Link2 className="size-4" />} loading={submitting} onClick={() => void create(false)}>创建并复制链接</Button>
                            </div>
                        )}
                    </div>
                </Spin>
            )}
        </Modal>
    );
}
