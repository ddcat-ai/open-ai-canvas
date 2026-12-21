import { Check, Minus, Plus } from "lucide-react";
import type { ReactNode } from "react";

export function BrandMark() {
    return (
        <span className="brand-mark" aria-hidden="true">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
                <path d="M4 8V6a2 2 0 0 1 2-2h2" />
                <path d="M16 4h2a2 2 0 0 1 2 2v2" />
                <path d="M20 16v2a2 2 0 0 1-2 2h-2" />
                <path d="M8 20H6a2 2 0 0 1-2-2v-2" />
                <rect x="9" y="9" width="6" height="6" rx="1" />
            </svg>
        </span>
    );
}

export function Switch({
    checked,
    onChange,
    label,
    ariaLabel,
    id,
}: {
    checked: boolean;
    onChange: (next: boolean) => void;
    label?: string;
    ariaLabel?: string;
    id?: string;
}) {
    return (
        <button
            id={id}
            type="button"
            role="switch"
            aria-checked={checked}
            aria-label={label ? undefined : ariaLabel}
            className={`switch-wrap ${label ? "with-label" : ""}`}
            onClick={() => onChange(!checked)}
        >
            <span className={`switch ${checked ? "checked" : ""}`} aria-hidden="true" />
            {label ? <span className="switch-text">{label}</span> : null}
        </button>
    );
}

export function ModeCard({
    active,
    icon,
    title,
    badge,
    badgeTone = "default",
    description,
    onClick,
}: {
    active: boolean;
    icon: ReactNode;
    title: string;
    badge: string;
    badgeTone?: "ok" | "info" | "warn" | "default";
    description: string;
    onClick: () => void;
}) {
    return (
        <button type="button" role="radio" aria-checked={active} className={`mode-card ${active ? "active" : ""}`} onClick={onClick}>
            <div className="mode-card-top">
                <span className="mode-icon">{icon}</span>
                <div className="row" style={{ gap: 6 }}>
                    <span className={`tag ${badgeTone === "default" ? "" : badgeTone}`}>{badge}</span>
                    {active ? <Check size={14} strokeWidth={2.5} aria-hidden="true" /> : null}
                </div>
            </div>
            <div className="mode-title">{title}</div>
            <div className="mode-desc">{description}</div>
        </button>
    );
}

export function TimeoutStepper({ value, onChange }: { value: number; onChange: (next: number) => void }) {
    const presets = [30, 60, 120, 300, 600];
    const clamp = (n: number) => Math.max(10, Math.min(600, n));
    return (
        <div className="row" style={{ gap: 8 }}>
            <div className="pill-group" role="group" aria-label="超时快捷预设">
                {presets.map((sec) => (
                    <button key={sec} type="button" className={`pill-btn ${value === sec ? "active" : ""}`} onClick={() => onChange(sec)}>
                        {sec < 60 ? `${sec}s` : `${sec / 60}m`}
                    </button>
                ))}
            </div>
            <div className="stepper" role="group" aria-label="超时秒数">
                <button type="button" className="stepper-btn" aria-label="减少超时" disabled={value <= 10} onClick={() => onChange(clamp(value - 15))}>
                    <Minus size={13} />
                </button>
                <span className="stepper-val">{value}s</span>
                <button type="button" className="stepper-btn" aria-label="增加超时" disabled={value >= 600} onClick={() => onChange(clamp(value + 15))}>
                    <Plus size={13} />
                </button>
            </div>
        </div>
    );
}

export function EmptyBox({ icon, title, description }: { icon: ReactNode; title: string; description: string }) {
    return (
        <div className="empty-box">
            {icon}
            <strong>{title}</strong>
            <span>{description}</span>
        </div>
    );
}
