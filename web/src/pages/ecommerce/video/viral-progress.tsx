import { ScanLine } from "lucide-react";

export function ViralProgress({ title, stage, progress, detail, compact }: { title: string; stage: string; progress?: number; detail?: string; compact?: boolean }) {
    const value = progress === undefined ? undefined : Math.max(0, Math.min(100, progress));
    return (
        <div className="vp-agent-progress" data-compact={compact || undefined}>
            <span className="vp-agent-orbit" aria-hidden="true">
                <ScanLine size={compact ? 16 : 26} />
            </span>
            <div className="vp-agent-progress-main">
                <div className="vp-agent-progress-title" role="status">
                    <strong>{title}</strong>
                    <span>{stage}</span>
                </div>
                <div className="vp-agent-track" role="progressbar" aria-label={title} aria-valuenow={value} data-indeterminate={value === undefined}>
                    <span style={value === undefined ? undefined : { width: `${value}%` }} />
                </div>
                <div className="vp-agent-progress-meta">
                    <span>{detail || "返回此项目可继续查看进度"}</span>
                    {value === undefined ? null : <span>{value}%</span>}
                </div>
            </div>
        </div>
    );
}
