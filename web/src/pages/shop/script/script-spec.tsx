import { InputNumber } from "antd";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { ChevronDown, Clock3, SlidersHorizontal } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { ModelPicker } from "@/components/model-picker";
import type { EcommerceVideoState } from "@/pages/ecommerce/video/use-ecommerce-video";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";

/** 轻量弹层：点外面 / Esc 关闭；placement 决定向上还是向下弹。 */
export function ScriptPop({
    trigger,
    children,
    placement = "top",
    align = "start",
    className,
}: {
    trigger: (open: boolean, toggle: () => void) => ReactNode;
    children: (close: () => void) => ReactNode;
    placement?: "top" | "bottom";
    align?: "start" | "end" | "center";
    className?: string;
}) {
    const [open, setOpen] = useState(false);
    const root = useRef<HTMLDivElement>(null);
    const reduced = useReducedMotion();
    useEffect(() => {
        if (!open) return;
        const outside = (event: PointerEvent) => {
            if (!root.current?.contains(event.target as Node)) setOpen(false);
        };
        const escape = (event: KeyboardEvent) => event.key === "Escape" && setOpen(false);
        document.addEventListener("pointerdown", outside);
        document.addEventListener("keydown", escape);
        return () => {
            document.removeEventListener("pointerdown", outside);
            document.removeEventListener("keydown", escape);
        };
    }, [open]);
    const offset = placement === "top" ? 10 : -10;
    return (
        <div ref={root} className={`ss-pop ${className || ""}`} data-placement={placement} data-align={align}>
            {trigger(open, () => setOpen((value) => !value))}
            <AnimatePresence>
                {open ? (
                    <motion.div
                        className="ss-pop-panel"
                        initial={reduced ? false : { opacity: 0, y: offset, scale: 0.97, filter: "blur(3px)" }}
                        animate={{ opacity: 1, y: 0, scale: 1, filter: "blur(0px)" }}
                        exit={reduced ? { opacity: 0 } : { opacity: 0, y: offset / 2, scale: 0.98 }}
                        transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
                    >
                        {children(() => setOpen(false))}
                    </motion.div>
                ) : null}
            </AnimatePresence>
        </div>
    );
}

function ratioBox(ratio: string) {
    const [w, h] = ratio.split(":").map(Number);
    if (!w || !h) return null;
    const scale = 16 / Math.max(w, h);
    return <i className="ss-ratio-box" style={{ width: Math.max(6, w * scale), height: Math.max(6, h * scale) }} />;
}

/** 复用首页模型目录与线路选择，模型入口独立于视频规格。 */
export function ScriptModelButton({ state, p }: { state: EcommerceVideoState; p: ViralPlan }) {
    return (
        <ModelPicker
            config={state.config}
            capability="video"
            value={state.selectedModel}
            onChange={p.requestModelChange}
            modelFilter={state.systemModel}
            modelDisabledReason={() => (p.modelLocked ? "请等待当前任务完成" : "")}
            closeOnSelect
            className="creation-model-picker ss-model-picker"
            variant="creation"
            showSelectedPrice={false}
            showOptionPrices
            placeholder="选择视频模型"
        />
    );
}

/** 比例、分辨率与声音随所选模型更新。 */
export function ScriptSpecButton({ state, p, placement = "top", compact = false }: { state: EcommerceVideoState; p: ViralPlan; placement?: "top" | "bottom"; compact?: boolean }) {
    const audioOn = p.generateAudio;
    const percent = p.max > 4 ? ((p.seconds - 4) / (p.max - 4)) * 100 : 100;
    return (
        <ScriptPop
            placement={placement}
            trigger={(open, toggle) => (
                <button type="button" className="ss-spec-chip" data-open={open || undefined} data-compact={compact || undefined} onClick={toggle} disabled={p.running}>
                    <SlidersHorizontal className="size-3.5" />
                    <span className="ss-spec-meta">{[state.ratio, `${p.seconds}秒`, state.resolution ? state.resolution.toUpperCase() : "", state.profile ? (audioOn ? "有声" : "静音") : ""].filter(Boolean).join(" · ")}</span>
                    <ChevronDown className="ss-caret size-3.5" />
                </button>
            )}
        >
            {() => (
                <div className="ss-spec">
                    <div className="ss-spec-params">
                        {state.ratios.length ? (
                            <>
                                <div className="ss-pop-title">比例</div>
                                <div className="ss-seg is-ratio">
                                    {state.ratios.map((ratio) => (
                                        <button key={ratio} type="button" data-active={ratio === state.ratio || undefined} onClick={() => state.setRatio(ratio)}>
                                            {ratioBox(ratio)}
                                            <span>{ratio}</span>
                                        </button>
                                    ))}
                                </div>
                            </>
                        ) : null}
                        <div className="ss-spec-row">
                            {state.resolutions.length ? (
                                <div>
                                    <div className="ss-pop-title">分辨率</div>
                                    <div className="ss-seg">
                                        {state.resolutions.map((resolution) => (
                                            <button key={resolution} type="button" data-active={resolution === state.resolution || undefined} onClick={() => state.setResolution(resolution)}>
                                                {resolution.toUpperCase()}
                                            </button>
                                        ))}
                                    </div>
                                </div>
                            ) : null}
                            {state.canGenerateAudio && !state.audioLocked ? (
                                <div>
                                    <div className="ss-pop-title">声音</div>
                                    <div className="ss-seg">
                                        <button type="button" data-active={audioOn || undefined} onClick={() => state.setAudio("generate")}>
                                            开启
                                        </button>
                                        <button type="button" data-active={!audioOn || undefined} onClick={() => state.setAudio("mute")}>
                                            关闭
                                        </button>
                                    </div>
                                </div>
                            ) : null}
                        </div>
                        <div className="ss-pop-title ss-duration-title">
                            <span>时长</span>
                            <small>可选 4–{p.max} 秒</small>
                        </div>
                        <InputNumber
                            className="ss-duration-value"
                            aria-label="视频时长秒数"
                            min={4}
                            max={p.max}
                            precision={0}
                            inputMode="numeric"
                            value={p.seconds}
                            onChange={(seconds) => {
                                if (seconds !== null) p.setSeconds(seconds);
                            }}
                            suffix="秒"
                        />
                        <DurationTrack value={p.seconds} max={p.max} percent={percent} onChange={p.setSeconds} />
                        {p.exactSegments.length > 1 ? <p className="ss-pop-note">将调用模型 {p.exactSegments.length} 次，分段生成后自动合成</p> : null}
                        {p.exactSegments.reduce((sum, segment) => sum + segment.seconds, 0) > p.seconds ? (
                            <p className="ss-pop-note">
                                当前模型没有精确覆盖组合，将按最少补秒生成 {p.exactSegments.reduce((sum, segment) => sum + segment.seconds, 0)} 秒，成片裁剪为 {p.seconds} 秒；费用按实际生成次数或秒数计算。
                            </p>
                        ) : null}
                        {p.modelLockIssue ? (
                            <p className="ss-pop-warn" role="status">
                                {p.modelLockIssue}
                            </p>
                        ) : null}
                        {state.selectedModel && !p.exactSegments.length ? <p className="ss-pop-warn">当前模型无法生成 {p.seconds} 秒，请调整时长或切换模型</p> : null}
                    </div>
                </div>
            )}
        </ScriptPop>
    );
}

/** 时长滑轨：拖动时填充条和刻度一起拉长，两端是时钟图标。 */
export function DurationTrack({ value, max, percent, onChange }: { value: number; max: number; percent: number; onChange: (value: number) => void }) {
    const ticks = [0.25, 0.5, 0.75];
    return (
        <div className="ss-track">
            <Clock3 className="size-3.5" />
            <div className="ss-track-rail">
                <div className="ss-track-fill" style={{ width: `${percent}%` }} />
                {ticks.map((tick) => (
                    <i key={tick} style={{ left: `${tick * 100}%` }} data-on={percent >= tick * 100 || undefined} />
                ))}
                <input type="range" min={4} max={max} step={1} value={value} aria-label="视频时长" onChange={(event) => onChange(Number(event.target.value))} />
            </div>
            <Clock3 className="size-3.5" />
        </div>
    );
}
