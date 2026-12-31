import { useState, type ReactNode } from "react";
import { Popover } from "antd";
import { ChevronDown, Clock3, SlidersHorizontal } from "lucide-react";

import { formatVideoResolutionLabel as videoResolutionLabel } from "@/lib/video-generation-options";
import { videoDurationOptions, type VideoCapabilityConfig } from "@/lib/model-capabilities";
import { preserveVideoSettings as normalizeVideoValue } from "@/lib/media-settings";

// 创作端与后台模型预览共用的视频参数控件：选项来自模型 capabilityConfig，
// 两处必须保持同一套控件与取值口径，避免预览参数与真实生成参数漂移。

export function ParameterSettingSection({ title, value, children }: { title: string; value?: string; children: ReactNode }) {
    return (
        <section className="creation-parameter-section">
            <header>
                <h3>{title}</h3>
                {value ? <span>{value}</span> : null}
            </header>
            {children}
        </section>
    );
}

export function VideoSettingsMenu({
    profile,
    ratio,
    onRatioChange,
    videoQuality,
    onVideoQualityChange,
    popoverClassName,
}: {
    profile: VideoCapabilityConfig;
    ratio: string;
    onRatioChange: (value: string) => void;
    videoQuality: string;
    onVideoQualityChange: (value: string) => void;
    popoverClassName?: string;
}) {
    const [open, setOpen] = useState(false);
    const ratios = profile.ratios;
    const resolutions = profile.resolutions.map((value) => ({ value: value.replace(/p$/i, ""), label: videoResolutionLabel(value) }));
    const ratioSupported = ratios.length > 0;
    const resolutionSupported = resolutions.length > 0;
    const summary = [...(ratioSupported ? [ratio] : []), ...(resolutionSupported ? [videoResolutionLabel(videoQuality)] : [])].join(" · ");
    const panel = (
        <div className="creation-parameter-menu">
            {ratioSupported ? (
                <ParameterSettingSection title="画幅" value={ratio}>
                    <div className="creation-choice-grid is-ratio">
                        {ratios.map((value) => (
                            <button key={value} type="button" aria-pressed={value === ratio} className={value === ratio ? "is-selected" : ""} onClick={() => onRatioChange(value)}>
                                <span className="creation-ratio-preview">
                                    <span style={ratioPreviewStyle(value)} />
                                </span>
                                <span>{value}</span>
                            </button>
                        ))}
                    </div>
                </ParameterSettingSection>
            ) : null}
            {resolutionSupported ? (
                <ParameterSettingSection title="清晰度" value={videoResolutionLabel(videoQuality)}>
                    <div className="creation-choice-grid is-resolution">
                        {resolutions.map((option) => (
                            <button key={option.value} type="button" aria-pressed={option.value === videoQuality} className={option.value === videoQuality ? "is-selected" : ""} onClick={() => onVideoQualityChange(option.value)}>
                                {option.label}
                            </button>
                        ))}
                    </div>
                </ParameterSettingSection>
            ) : null}
        </div>
    );
    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="bottom"
            arrow={false}
            classNames={{ root: `creation-control-popover${popoverClassName ? ` ${popoverClassName}` : ""}`, container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={panel}
        >
            <button type="button" className="creation-chat-control" aria-label={`生成设置：${summary}`}>
                <SlidersHorizontal />
                <span>{summary}</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}

export function VideoDurationMenu({ profile, seconds, onChange, protocol, popoverClassName }: { profile: VideoCapabilityConfig; seconds: string; onChange: (value: string) => void; protocol?: string; popoverClassName?: string }) {
    const [open, setOpen] = useState(false);
    const value = Number(normalizeVideoValue(profile, { seconds }, protocol).seconds);
    const presets = profile.duration.selection === "enum" ? videoDurationOptions(profile) : [];
    const fallbackPreset = presets.length ? presets : [profile.duration.default];
    const min = profile.duration.selection === "range" ? profile.duration.min || 1 : Math.min(...fallbackPreset);
    const max = profile.duration.selection === "range" ? Math.max(min, profile.duration.max || min) : Math.max(...fallbackPreset);
    const step = Math.max(1, profile.duration.step || 1);
    const durationControl =
        profile.duration.selection === "range" ? (
            <>
                <input className="h-8 w-full" style={{ accentColor: "var(--creation-text)" }} type="range" min={min} max={max} step={step} value={value} aria-label="视频时长（秒）" onChange={(event) => onChange(event.target.value)} />
                <div className="flex justify-between px-0.5 text-[var(--fs-tiny)] text-[var(--creation-muted)]">
                    <span>{min}s</span>
                    <span>{max}s</span>
                </div>
                <label className="creation-custom-value is-duration">
                    <span>自定义时长</span>
                    <span className="creation-duration-custom-field">
                        <input
                            type="number"
                            min={min}
                            max={max}
                            step={step}
                            inputMode="numeric"
                            value={seconds}
                            onFocus={(event) => event.currentTarget.select()}
                            onBlur={() => onChange(String(value))}
                            onChange={(event) => onChange(event.target.value)}
                            aria-label="自定义视频时长，单位秒"
                        />
                        <em>秒</em>
                    </span>
                </label>
            </>
        ) : (
            <div className="creation-duration-choices">
                {presets.map((item) => (
                    <button key={item} type="button" className={item === value ? "is-selected" : ""} onClick={() => onChange(String(item))}>
                        {item}s
                    </button>
                ))}
            </div>
        );
    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="bottom"
            arrow={false}
            classNames={{ root: `creation-control-popover${popoverClassName ? ` ${popoverClassName}` : ""}`, container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={
                <div className="creation-duration-menu">
                    <div className="creation-duration-heading">
                        <span>时长</span>
                        <strong>{value} 秒</strong>
                    </div>
                    {durationControl}
                </div>
            }
        >
            <button type="button" className="creation-chat-control is-duration" aria-label={`视频时长：${value}秒`}>
                <Clock3 />
                <span>{value}s</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}

function ratioPreviewStyle(value: string) {
    const [width, height] = value.replace("x", ":").split(":").map(Number);
    if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) return { width: 10, height: 10 };
    // 画幅容器的可用空间是 14×10；同时计算宽高，避免 CSS 的 max-width/max-height 把宽银幕比例压扁。
    const scale = Math.min(14 / width, 10 / height);
    return { width: Math.max(4, Math.round(width * scale)), height: Math.max(4, Math.round(height * scale)) };
}
