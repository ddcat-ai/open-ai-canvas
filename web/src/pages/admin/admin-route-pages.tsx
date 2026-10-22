import { Button, Tabs } from "antd";
import { Plus, Settings2, UserRoundCog } from "lucide-react";
import { lazy, useState } from "react";
import { useSearchParams } from "react-router";

import { useAdminContext } from "./admin-context";
import { AdminPageFrame } from "./components/admin-shell";
import { readAnnouncementPendingReview } from "./components/admin-announcement-safety";
import { BillingAutoRefundToggle } from "./components/billing-auto-refund-toggle";
import "./components/sms-settings.css";

const AnalyticsPanel = lazy(() => import("./components/analytics-panel"));
const AdminAnnouncementsPanel = lazy(() => import("./components/admin-announcements-panel"));
const AdminBannerAnnouncementsPanel = lazy(() => import("./components/admin-banner-announcements-panel"));
const CreditOperationsPanel = lazy(() => import("./components/credit-operations-panel"));
const AccessSettingsPanel = lazy(() => import("./components/access-settings-panel"));
const EmailSettingsPanel = lazy(() => import("./components/email-settings-panel"));
const SmsSettingsPanel = lazy(() => import("./components/sms-settings-panel"));
const FeatureAvailabilityPanel = lazy(() => import("./components/feature-availability-panel"));
const StorageResourcesPanel = lazy(() => import("./components/storage-resources-panel"));
const AgentLessonsPanel = lazy(() => import("./components/agent-lessons-panel"));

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
                <Button
                    type="primary"
                    icon={<Plus className="size-4" />}
                    onClick={() => setCreateOpen(true)}
                >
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
            description="异常计费核对、积分策略与人工调账"
            actions={
                <>
                    <BillingAutoRefundToggle />
                    <Button icon={<Settings2 className="size-4" />} onClick={() => setActiveOperation("policy")}>
                        积分策略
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
        <AdminPageFrame title="登录与注册" description="先控制账号创建，再配置第三方登录入口与服务协议" scroll>
            <AccessSettingsPanel />
        </AdminPageFrame>
    );
}

export function EmailSettingsPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const activeTab = searchParams.get("tab") === "sms" ? "sms" : "email";
    return (
        <AdminPageFrame title="邮件与短信服务" description="SMTP 邮件与阿里云/腾讯云短信配置；验证码入口独立保存" scroll>
            <Tabs
                className="admin-messaging-tabs"
                activeKey={activeTab}
                onChange={(tab) => {
                    const next = new URLSearchParams(searchParams);
                    if (tab === "sms") next.set("tab", "sms");
                    else next.delete("tab");
                    setSearchParams(next);
                }}
                items={[
                    { key: "email", label: "邮件", children: activeTab === "email" ? <EmailSettingsPanel /> : null },
                    { key: "sms", label: "短信", children: activeTab === "sms" ? <SmsSettingsPanel /> : null },
                ]}
            />
        </AdminPageFrame>
    );
}

export function FeatureAvailabilityPage() {
    return (
        <AdminPageFrame title="功能开放" description="按用户使用路径控制工作台、插件与模型能力" scroll>
            <FeatureAvailabilityPanel />
        </AdminPageFrame>
    );
}

export function StorageResourcesPage() {
    return (
        <AdminPageFrame title="存储资源" description="只读查看资源记录、容量分布与文件预览" scroll>
            <StorageResourcesPanel />
        </AdminPageFrame>
    );
}

export function AgentLessonsPage() {
    return (
        <AdminPageFrame title="Agent 记忆" description="按用户查看个人记忆；批准仍由用户自己处理" scroll>
            <AgentLessonsPanel />
        </AdminPageFrame>
    );
}
