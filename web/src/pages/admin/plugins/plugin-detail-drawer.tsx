import { Alert, Typography } from "antd";
import dayjs from "dayjs";
import type { ReactNode } from "react";

import type { PluginManifest } from "@/lib/plugins/plugin-types";
import { ProtocolUpstreamTag } from "@/components/protocol-upstream-tag";
import type { AdminPluginState, PluginManagement } from "@/services/api/plugins";
import { getPluginDocumentation, pluginPermissionLabel } from "@/pages/plugins/plugin-documentation";
import { PluginMarkdown } from "@/pages/plugins/plugin-markdown";

import { AdminStatusBadge } from "../components/admin-ui";
import { AdminDrawer } from "../ui/overlays";
import { AdminFieldTag, AdminRecordFacts } from "../ui/record";

export type AdminPluginDetail = {
    manifest: PluginManifest;
    source: string;
    management: PluginManagement;
    status?: string;
    error?: string;
    /** 以下只有后端登记过的插件（上传或后端内置）才有。 */
    fileName?: string;
    sha256?: string;
    releases?: Array<{ version: string; sha256: string }>;
    installedAt?: string;
    updatedAt?: string;
};

type Props = {
    plugin: AdminPluginDetail | null;
    state?: AdminPluginState;
    typeLabel: string;
    icon?: ReactNode;
    onClose: () => void;
};

export function AdminPluginDetailDrawer({ plugin, state, typeLabel, icon, onClose }: Props) {
    const available = state?.platformAvailable ?? plugin?.status === "enabled";
    return (
        <AdminDrawer
            detail
            open={Boolean(plugin)}
            onClose={onClose}
            title={
                plugin ? (
                    <div className="flex min-w-0 items-center gap-3">
                        {icon}
                        <div className="min-w-0">
                            <div className="text-xs font-normal text-[var(--admin-text-muted)]">插件详情</div>
                            <div className="mt-1 flex flex-wrap items-center gap-2">
                                <strong className="text-lg font-semibold [overflow-wrap:anywhere]">{plugin.manifest.name}</strong>
                                <AdminFieldTag>v{plugin.manifest.version}</AdminFieldTag>
                                <AdminStatusBadge label={available ? "平台已开放" : "平台已停用"} tone={available ? "success" : "neutral"} />
                                {plugin.status === "invalid" && <AdminStatusBadge label="插件包无效" tone="error" />}
                            </div>
                        </div>
                    </div>
                ) : (
                    "插件详情"
                )
            }
        >
            {plugin && <PluginDetail plugin={plugin} state={state} typeLabel={typeLabel} />}
        </AdminDrawer>
    );
}

function PluginDetail({ plugin, state, typeLabel }: { plugin: AdminPluginDetail; state?: AdminPluginState; typeLabel: string }) {
    const { manifest, management } = plugin;
    const permissions = Array.isArray(manifest.permissions) ? manifest.permissions : [];
    const contributions = contributionSummary(manifest);
    const hasPackage = Boolean(plugin.fileName || plugin.sha256 || plugin.installedAt);
    const managementFacts: Array<[string, ReactNode]> = [
        ["插件标识", <CopyIdentifier value={manifest.id} />],
        ["类型", typeLabel],
        ["来源", originLabel(management.origin)],
        ["来源验证", <AdminStatusBadge label={manifest.trusted ? "已验证" : "未验证"} tone={manifest.trusted ? "success" : "warning"} />],
        ["作用范围", management.activationScope === "user" ? "用户自主启用" : "全局生效，管理员统一控制"],
        ["配置方式", configurationLabel(management.configurationScope)],
    ];
    if (manifest.contributes?.providers?.length) managementFacts.push(["协议上游", <ProtocolUpstreamTag kind={manifest.upstreamKind} />]);
    if (management.activationScope === "user") managementFacts.push(["已启用用户", `${state?.enabledUserCount || 0} 位`]);
    const packageFacts: Array<[string, ReactNode]> = [
        ["作者", manifest.author],
        ["发布时间", formatTime(manifest.publishedAt)],
        ["清单更新", formatTime(manifest.updatedAt)],
        ["安装包", hasPackage ? plugin.fileName : "随平台内置"],
        ["安装时间", formatTime(plugin.installedAt)],
        ["最近更新", formatTime(plugin.updatedAt)],
        ["SHA-256", plugin.sha256 && <CopyIdentifier value={plugin.sha256} />],
    ];
    if (plugin.releases && plugin.releases.length > 1) {
        packageFacts.push([
            "已安装发行版本",
            plugin.releases.map((release) => (
                <div key={release.sha256} title={release.sha256}>
                    v{release.version} · <code>{release.sha256.slice(0, 12)}</code>
                </div>
            )),
        ]);
    }
    const visiblePackageFacts = packageFacts.filter(([, value]) => Boolean(value));
    return (
        <div className="admin-record-layout">
            <aside className="grid min-w-0 content-start gap-5" aria-label="插件信息">
                {plugin.error && <Alert type="error" showIcon title="插件加载失败" description={plugin.error} />}
                {manifest.description && <p className="m-0 text-sm leading-relaxed text-[var(--admin-text-secondary)]">{manifest.description}</p>}
                <AdminRecordFacts title="管理信息" entries={managementFacts} />
                <AdminRecordFacts
                    title="能力与权限"
                    entries={[
                        ["运行方式", runtimeLabel(manifest)],
                        ...contributions,
                        [
                            "权限",
                            permissions.length ? (
                                <div className="flex flex-wrap gap-1">
                                    {permissions.map((permission) => (
                                        <span key={permission} title={permission}>
                                            <AdminFieldTag>{pluginPermissionLabel(permission)}</AdminFieldTag>
                                        </span>
                                    ))}
                                </div>
                            ) : (
                                "未声明权限"
                            ),
                        ],
                    ]}
                />
                {visiblePackageFacts.length > 0 && <AdminRecordFacts title="版本与安装" entries={visiblePackageFacts} />}
            </aside>
            <section className="admin-plugin-detail-doc min-w-0 [overflow-wrap:anywhere]" aria-label="说明文档">
                <PluginMarkdown source={getPluginDocumentation(manifest)} />
            </section>
        </div>
    );
}

function CopyIdentifier({ value }: { value: string }) {
    return (
        <Typography.Text className="admin-plugin-detail-mono" copyable={{ text: value, tooltips: ["复制", "已复制"] }}>
            {value}
        </Typography.Text>
    );
}

function originLabel(origin: PluginManagement["origin"]) {
    if (origin === "uploaded") return "管理员上传";
    return origin === "official" ? "官方内置" : "系统内置";
}

function configurationLabel(scope: PluginManagement["configurationScope"]) {
    if (scope === "system") return "管理员统一配置";
    if (scope === "user") return "用户各自配置";
    return "无需配置";
}

function runtimeLabel(manifest: PluginManifest) {
    const names: Record<string, string> = { declarative: "声明式", sandbox: "沙箱", worker: "Worker", "trusted-backend": "受信后端" };
    const parts = [manifest.runtime?.backend ? `后端${names[manifest.runtime.backend] || manifest.runtime.backend}` : "", manifest.runtime?.web ? `前端${names[manifest.runtime.web] || manifest.runtime.web}` : ""].filter(Boolean);
    return parts.join(" · ") || "未声明";
}

function contributionSummary(manifest: PluginManifest): Array<[string, string]> {
    const contributes = manifest.contributes || {};
    const labels = (items?: Array<{ id: string; label?: string }>) => (items || []).map((item) => item.label || item.id).join("、");
    const rows: Array<[string, string]> = [
        ["模型接入", labels(contributes.providers)],
        ["支付", labels(contributes.paymentProviders)],
        ["工作流", labels(contributes.workflows)],
        ["画布节点", labels(contributes.canvasNodes)],
        ["命令", labels(contributes.commands)],
        ["媒体转换", contributes.transforms?.length ? `${contributes.transforms.length} 项` : ""],
        ["素材来源", (contributes.assetSources || []).join("、")],
        ["Agent", (contributes.agents || []).join("、")],
    ];
    return rows.filter(([, value]) => value);
}

function formatTime(value?: string) {
    if (!value) return null;
    const time = dayjs(value);
    return time.isValid() && time.year() > 1 ? time.format("YYYY-MM-DD HH:mm") : null;
}
