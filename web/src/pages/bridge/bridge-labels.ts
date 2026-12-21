import type { BridgeDeviceRole, BridgeJob } from "@/services/api/bridge";

export type BridgeIconTone = "blue" | "green" | "orange" | "violet" | "cyan" | "rose" | "amber" | "neutral";

export type BridgeCommandMeta = {
    title: string;
    shortTitle: string;
    tone: BridgeIconTone;
    kind: "monitor" | "mcp" | "terminal" | "preset" | "jianying" | "rag" | "comfyui" | "media";
};

export function getBridgeCommandMeta(cmd: string): BridgeCommandMeta {
    switch (cmd) {
        case "probe.system":
            return { title: "环境探测与软件检测", shortTitle: "环境探测", tone: "blue", kind: "monitor" };
        case "mcp.list_tools":
            return { title: "读取本地 MCP 工具清单", shortTitle: "工具清单", tone: "violet", kind: "mcp" };
        case "mcp.call_tool":
            return { title: "调用本地 MCP 工具", shortTitle: "本地 MCP", tone: "violet", kind: "mcp" };
        case "shell.exec":
            return { title: "受控命令执行", shortTitle: "受控命令", tone: "orange", kind: "terminal" };
        case "shell.preset":
            return { title: "运行固定预设命令", shortTitle: "固定预设", tone: "amber", kind: "preset" };
        case "jianying.create_draft":
            return { title: "生成剪映短剧草稿", shortTitle: "剪映草稿", tone: "orange", kind: "jianying" };
        case "rag.search":
            return { title: "本地知识库检索", shortTitle: "RAG 检索", tone: "amber", kind: "rag" };
        case "rag.ingest":
            return { title: "写入本地知识库", shortTitle: "RAG 入库", tone: "amber", kind: "rag" };
        case "comfyui.run_workflow":
            return { title: "运行本地 ComfyUI 工作流", shortTitle: "ComfyUI 渲染", tone: "violet", kind: "comfyui" };
        case "media.inspect":
            return { title: "媒体文件质检分析", shortTitle: "媒体质检", tone: "cyan", kind: "media" };
        default:
            return { title: cmd || "本地任务", shortTitle: cmd || "本地任务", tone: "neutral", kind: "mcp" };
    }
}

export function getBridgePhaseMeta(phase: string): { label: string; toneClass: string } {
    switch (phase) {
        case "succeeded":
            return { label: "执行成功", toneClass: "is-ok" };
        case "failed":
            return { label: "执行失败", toneClass: "is-danger" };
        case "rejected":
            return { label: "已拒绝", toneClass: "is-danger" };
        case "cancelled":
            return { label: "已取消", toneClass: "" };
        case "awaiting_local_elevation":
            return { label: "等待本机确认", toneClass: "is-warn" };
        case "running":
        case "starting":
        case "start_authorized":
        case "submitted":
            return { label: "执行中", toneClass: "is-info" };
        case "queued":
            return { label: "排队中", toneClass: "is-info" };
        case "offered":
            return { label: "已送达设备", toneClass: "is-info" };
        case "prepared":
            return { label: "准备就绪", toneClass: "" };
        default:
            return { label: "处理中", toneClass: "" };
    }
}

export function getBridgeReconcileMeta(state: BridgeJob["reconcileState"]): { label: string; toneClass: string } {
    switch (state) {
        case "outcome_unknown":
            return { label: "结果待确认", toneClass: "is-danger" };
        case "reconciling":
            return { label: "核对中", toneClass: "is-warn" };
        case "human_reconciled":
            return { label: "已人工核对", toneClass: "is-info" };
        default:
            return { label: "已确认回执", toneClass: "" };
    }
}

export function getBridgePairStatusMeta(status?: string): { label: string; toneClass: string } {
    switch (status) {
        case "pending":
            return { label: "等待确认", toneClass: "is-info" };
        case "approved":
            return { label: "已确认", toneClass: "is-ok" };
        case "consumed":
            return { label: "已完成绑定", toneClass: "is-ok" };
        case "denied":
            return { label: "已拒绝", toneClass: "is-danger" };
        case "expired":
            return { label: "已过期", toneClass: "is-warn" };
        default:
            return { label: "待核对", toneClass: "" };
    }
}

export function getBridgeOsLabel(os?: string, arch?: string): { title: string; subtitle: string; full: string } {
    const o = (os || "").toLowerCase();
    const a = (arch || "").toLowerCase();
    if (o === "darwin") {
        const sub = a === "arm64" ? "Apple 芯片" : a === "amd64" || a === "x86_64" ? "Intel 芯片" : a || "桌面系统";
        return { title: "macOS", subtitle: sub, full: `macOS · ${sub}` };
    }
    if (o === "windows") {
        const sub = a === "amd64" || a === "x86_64" ? "64 位" : a === "arm64" ? "ARM64" : a || "桌面系统";
        return { title: "Windows", subtitle: sub, full: `Windows · ${sub}` };
    }
    if (o === "linux") {
        const sub = a === "amd64" || a === "x86_64" ? "64 位" : a === "arm64" ? "ARM64" : a || "服务器 / 桌面";
        return { title: "Linux", subtitle: sub, full: `Linux · ${sub}` };
    }
    return { title: os || "未知系统", subtitle: arch || "—", full: [os, arch].filter(Boolean).join(" · ") || "未知系统" };
}

export function getBridgeKeystoreLabel(status?: string): string {
    switch ((status || "").toLowerCase()) {
        case "macos-keychain":
            return "macOS 系统钥匙串";
        case "windows-dpapi":
            return "Windows 安全密钥库";
        case "secret-service":
            return "系统密钥服务";
        case "file-0600":
            return "本地受保护文件";
        default:
            return status || "系统默认密钥库";
    }
}

export function getBridgeAdapterLabel(adapter: string): string {
    switch (adapter.toLowerCase()) {
        case "jianying":
            return "剪映草稿";
        case "rag":
            return "本地知识库";
        case "comfyui":
            return "ComfyUI 算力";
        default:
            return adapter;
    }
}

export function getBridgeMcpStatusLabel(status?: string): string {
    switch ((status || "").toLowerCase()) {
        case "online":
            return "在线";
        case "offline":
            return "离线";
        case "error":
            return "异常";
        case "disabled":
            return "已停用";
        default:
            return status || "未知";
    }
}

export function getBridgeReasonLabel(reason?: string): string {
    switch (reason) {
        case "shell_disabled":
            return "当前已关闭命令行执行";
        case "workspace_not_authorized":
            return "目标目录不在授权范围内";
        case "tool_not_whitelisted":
            return "该工具未加入白名单";
        case "mcp_revision_changed":
            return "本地工具配置已变更";
        case "timeout_exceeded":
            return "超时时间超出本机上限";
        case "grant_expired":
            return "本机信任授权已过期";
        case "grant_revision_mismatch":
            return "本机信任策略已更新";
        case "denied_by_local_policy":
            return "被本机安全策略拒绝";
        case "elevation_timeout":
            return "本机确认已超时";
        case "shell_not_allowed":
            return "该目录未开启命令行权限";
        case "preset_not_found":
            return "未找到对应的预设命令";
        case "device_revoked":
            return "设备已被撤销";
        case "device_paused":
            return "设备已暂停接单";
        case "device_offline":
            return "设备当前离线";
        case "capability_mismatch":
            return "设备暂不支持此能力";
        case "invalid_payload":
            return "任务参数无效";
        case "adapter_disabled":
            return "对应垂类能力尚未开启";
        case "device_at_capacity":
            return "设备并发已满";
        case "artifact_error":
            return "跨设备文件传输异常";
        default:
            return reason || "需要人工确认";
    }
}

export function formatShortFingerprint(raw?: string): string {
    if (!raw) return "—";
    const hex = raw
        .replace(/^sha256:/i, "")
        .replace(/[^a-f0-9]/gi, "")
        .toUpperCase();
    if (hex.length <= 16) return hex || raw;
    return `${hex.slice(0, 4)} · ${hex.slice(4, 8)} · … · ${hex.slice(-4)}`;
}

export function getBridgeRoleMeta(role: BridgeDeviceRole): { label: string; tone: string } {
    switch (role) {
        case "compute":
            return { label: "算力节点", tone: "is-info" };
        case "rag":
            return { label: "知识库", tone: "is-warn" };
        case "editor":
            return { label: "剪辑工作站", tone: "is-ok" };
        default:
            return { label: "通用设备", tone: "" };
    }
}

export function formatBridgeArgKey(key: string): string {
    const map: Record<string, string> = {
        cwdAlias: "目录别名",
        command: "执行命令",
        args: "参数列表",
        presetId: "预设编号",
        serverId: "MCP 服务",
        toolName: "工具名称",
        arguments: "工具参数",
        query: "检索关键词",
        topK: "返回条数",
        title: "标题",
        content: "内容",
        workflow: "工作流",
        draftName: "草稿名称",
        clips: "分镜片段",
        subtitles: "字幕列表",
        audioTracks: "音轨列表",
        filePath: "文件路径",
        artifactId: "文件编号",
    };
    return map[key] ?? key;
}
