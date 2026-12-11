import { Check, Video } from "lucide-react";
import { motion, useReducedMotion } from "motion/react";

import { KindGlyph } from "@/pages/ecommerce/video/video-glyphs";
import { REPLACE_KINDS, type ReplaceKind } from "@/pages/ecommerce/video/video-kinds";
import { ShopDropdown } from "./shop-dropdown";

export type ShopVideoKind = ReplaceKind | "dance" | "generate";

/** 与图片功能菜单共用浮层，保留展开、退出和当前类型的反馈。 */
export function ShopVideoKindPicker({ value, disabledKinds, disabled, onChange }: { value: ShopVideoKind; disabledKinds: string[]; disabled?: boolean; onChange: (value: ShopVideoKind) => void }) {
    const reduced = useReducedMotion();
    const options = [
        { value: "generate" as const, label: "视频创作", disabled: false, pending: false },
        ...REPLACE_KINDS.map((kind) => ({ value: kind.id, label: kind.label, pending: kind.comingSoon, disabled: Boolean(kind.comingSoon || disabledKinds.includes(kind.id)) })),
        { value: "dance" as const, label: "跳舞复刻", disabled: disabledKinds.includes("dance"), pending: false },
    ];
    return (
        <ShopDropdown className="sim-video-kind" ariaLabel="视频类型" tone="accent" placement="top" width={280} icon={<Video className="size-3.5" />} label={options.find((option) => option.value === value)?.label} disabled={disabled}>
            {(close) => (
                <div className="sp-fn-grid" role="group" aria-label="选择视频类型">
                    {options.map((option, index) => (
                        <motion.button
                            key={option.value}
                            type="button"
                            className="sp-fn-item"
                            data-active={value === option.value || undefined}
                            aria-pressed={value === option.value}
                            disabled={option.disabled}
                            title={option.disabled ? "功能暂未开放" : undefined}
                            initial={reduced ? false : { opacity: 0, y: 4 }}
                            animate={{ opacity: 1, y: 0 }}
                            transition={{ duration: 0.15, delay: reduced ? 0 : index * 0.015 }}
                            onClick={() => {
                                onChange(option.value);
                                close();
                            }}
                        >
                            <span className="sp-fn-icon">{option.value === "generate" || option.value === "dance" ? <Video className="size-4" /> : <KindGlyph id={option.value} />}</span>
                            <span>
                                {option.label}
                                {option.pending ? <small className="sim-video-pending">敬请期待</small> : null}
                            </span>
                            {value === option.value ? <Check className="sp-fn-check size-3.5" /> : null}
                        </motion.button>
                    ))}
                </div>
            )}
        </ShopDropdown>
    );
}
