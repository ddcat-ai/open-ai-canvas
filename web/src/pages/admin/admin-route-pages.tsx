import { Button } from "antd";
import { Plus, RefreshCw, Settings2, UserRoundCog } from "lucide-react";
import { lazy, useState } from "react";

import { useAdminContext } from "./admin-context";
import { AdminPageFrame } from "./components/admin-shell";
import { readAnnouncementPendingReview } from "./components/admin-announcement-safety";
import { BillingAutoRefundToggle } from "./components/billing-auto-refund-toggle";
import { AdminStatusBadge } from "./components/admin-ui";
import { AdminSegmented, AdminTooltip } from "./ui/controls";
import type { FeatureAvailabilityStatus, FeatureView } from "./components/feature-availability-panel";

const AnalyticsPanel = lazy(() => import("./components/analytics-panel"));
const AdminAnnouncementsPanel = lazy(() => import("./components/admin-announcements-panel"));
const AdminBannerAnnouncementsPanel = lazy(() => import("./components/admin-banner-announcements-panel"));
const CreditOperationsPanel = lazy(() => import("./components/credit-operations-panel"));
const AccessSettingsPanel = lazy(() => import("./components/access-settings-panel"));
const SMSSettingsPanel = lazy(() => import("./components/sms-settings-panel"));
const EmailSettingsPanel = lazy(() => import("./components/email-settings-panel"));
const FeatureAvailabilityPanel = lazy(() => import("./components/feature-availability-panel"));
const StorageResourcesPanel = lazy(() => import("./components/storage-resources-panel"));
const AgentLessonsPanel = lazy(() => import("./components/agent-lessons-panel"));
const AgentMemoryDocumentsPanel = lazy(() => import("./components/agent-memory-documents-panel"));

export function AnalyticsPage() {
    const { references } = useAdminContext();
    return (
        <AdminPageFrame title="运行总览" description="请求质量、任务队列与成本 · 趋势按自然日统计" scroll>
            <AnalyticsPanel users={references.users} channels={references.channels} />
        </AdminPageFrame>
    );
}

export function AnnouncementsPage() {
    const [publishOpen, setPublishOpen] = useState(false);
    const [publishBlocked, setPublishBlocked] = useState(() => Boolean(readAnnouncementPendingReview()));
    const [publishReturnFocus, setPublishReturnFocus] = useState<HTMLElement | null>(null);
    return (
        <AdminPageFrame
            title="系统公告"
            description="面向全体用户的通知发布与状态管理"
            actions={
                <Button
                    id="admin-announcement-publish-trigger"
                    type="primary"
                    disabled={publishBlocked}
                    title={publishBlocked ? "请先核对上一次结果不确定的发布请求" : undefined}
                    icon={<Plus className="size-4" />}
                    onClick={(event) => {
                        setPublishReturnFocus(event.currentTarget);
                        setPublishOpen(true);
                    }}
                >
                    发布公告
                </Button>
            }
        >
            <AdminAnnouncementsPanel publishOpen={publishOpen} publishBlocked={publishBlocked} publishReturnFocus={publishReturnFocus} onPublishOpenChange={setPublishOpen} onPublishBlockedChange={setPublishBlocked} />
        </AdminPageFrame>
    );
}

export function BannerAnnouncementsPage() {
    const [createOpen, setCreateOpen] = useState(false);
    return (
        <AdminPageFrame
            title="常驻通知"
            description="配置首页顶部常驻展示的通知，支持标题、状态与有效期"
            actions={
                <Button type="primary" icon={<Plus className="size-4" />} onClick={() => setCreateOpen(true)}>
                    新增常驻通知
                </Button>
            }
        >
            <AdminBannerAnnouncementsPanel createOpen={createOpen} onCreateOpenChange={setCreateOpen} />
        </AdminPageFrame>
    );
}

export function CreditOperationsPage() {
    const { references } = useAdminContext();
    const [activeOperation, setActiveOperation] = useState<"policy" | "adjustment" | null>(null);
    return (
        <AdminPageFrame
            title="积分运营"
            description="异常计费核对、注册与签到赠送管理及人工调账"
            actions={
                <>
                    <BillingAutoRefundToggle />
                    <Button icon={<Settings2 className="size-4" />} onClick={() => setActiveOperation("policy")}>
                        注册与签到赠送
                    </Button>
                    <Button type="primary" icon={<UserRoundCog className="size-4" />} onClick={() => setActiveOperation("adjustment")}>
                        人工调账
                    </Button>
                </>
            }
        >
            <CreditOperationsPanel users={references.users} activeOperation={activeOperation} onOperationChange={setActiveOperation} />
        </AdminPageFrame>
    );
}

export function AccessSettingsPage() {
    return (
        <AdminPageFrame title="登录与注册" description="先控制账号创建，再配置第三方登录入口、服务协议与登录打开方式" scroll>
            <AccessSettingsPanel />
        </AdminPageFrame>
    );
}

export function EmailSettingsPage() {
    return (
        <AdminPageFrame title="邮件服务" description="先决定是否发送注册验证码，再配置 SMTP" scroll>
            <EmailSettingsPanel />
        </AdminPageFrame>
    );
}

export function SMSSettingsPage() {
    return (
        <AdminPageFrame title="短信与验证码" description="管理发送渠道、认证方式与短信记录" scroll>
            <SMSSettingsPanel />
        </AdminPageFrame>
    );
}

export function FeatureAvailabilityPage() {
    const [status, setStatus] = useState<FeatureAvailabilityStatus | null>(null);
    // 三种视图看同一份功能清单：依赖视图（按依赖关系排成树）、分组视图（按类型分组）、
    // 插件视图（按部署插件排成树，节点带整组热开关）。
    const [view, setView] = useState<FeatureView>("dependency");
    return (
        <AdminPageFrame
            title="功能开放"
            description="决定前台用户能看到和使用哪些功能"
            scroll
            actions={
                <div className="admin-feature-head-status" aria-live="polite">
                    <AdminSegmented<FeatureView>
                        ariaLabel="功能清单视图"
                        value={view}
                        onChange={setView}
                        options={[
                            { value: "dependency", label: "依赖" },
                            { value: "group", label: "分组" },
                            { value: "plugin", label: "插件" },
                        ]}
                    />
                    <AdminStatusBadge label={`${status?.openCount ?? 0} / ${status?.total ?? 0} 已开放`} tone="neutral" />
                    {status?.partialCount ? <AdminStatusBadge label={`${status.partialCount} 项缺少依赖`} tone="warning" /> : null}
                    <AdminTooltip title="重新读取当前功能状态">
                        <button type="button" className="admin-icon-button shrink-0" aria-label="刷新状态" disabled={!status || status.saving || status.refreshing} onClick={() => status?.refresh()}>
                            <RefreshCw className={status?.refreshing ? "size-4 animate-spin" : "size-4"} aria-hidden="true" />
                        </button>
                    </AdminTooltip>
                </div>
            }
        >
            <FeatureAvailabilityPanel onStatusChange={setStatus} view={view} />
        </AdminPageFrame>
    );
}

export function StorageResourcesPage() {
    return (
        <AdminPageFrame title="存储资源" description="查看资源记录、容量分布与文件预览，可删除单个或批量资源" scroll>
            <StorageResourcesPanel />
        </AdminPageFrame>
    );
}

export function AgentLessonsPage() {
    const [view, setView] = useState<"documents" | "lessons">("documents");
    return (
        <AdminPageFrame
            title="Agent 记忆"
            description="按用户只读查看记忆文件；编辑、撤销和确认由用户本人处理"
            actions={
                <AdminSegmented<"documents" | "lessons">
                    ariaLabel="记忆视图"
                    value={view}
                    onChange={setView}
                    options={[
                        { value: "documents", label: "记忆文件" },
                        { value: "lessons", label: "旧版经验" },
                    ]}
                />
            }
            scroll
        >
            {view === "documents" ? <AgentMemoryDocumentsPanel /> : <AgentLessonsPanel />}
        </AdminPageFrame>
    );
}
