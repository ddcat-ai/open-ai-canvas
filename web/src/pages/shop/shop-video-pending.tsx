import { motion, useReducedMotion } from "motion/react";

import { ShopCreating, ShopThinking, type ThinkingStep } from "./shop-thinking";

/**
 * 视频复刻 / 剧本创作点了「生成」、项目还没建出来时，右栏最前面的视频等待卡：
 * 按所选比例占位，生视频动画 + 当前阶段；剧本创作额外显示思考步骤（识别素材 → 写分镜 → 提交生成）。
 */
export function ShopVideoPending({ ratio, label, phrases, since, steps, active }: { ratio?: string; label: string; phrases?: string[]; since: number; steps?: ThinkingStep[]; active?: number }) {
    const reduced = useReducedMotion();
    const [w, h] = (ratio || "9:16").split(":").map(Number);
    const aspect = w > 0 && h > 0 ? `${w} / ${h}` : "9 / 16";
    return (
        <motion.article className="ecv-result is-running sv-pending" initial={reduced ? false : { opacity: 0, y: -8, scale: 0.98 }} animate={{ opacity: 1, y: 0, scale: 1 }} transition={{ duration: 0.32, ease: [0.22, 1, 0.36, 1] }}>
            {steps ? (
                <div className="sv-pending-thinking">
                    <ShopThinking compact title="灵犀中枢构思中" steps={steps} active={active} since={since} />
                </div>
            ) : null}
            <div className="ecv-result-media sv-pending-media" style={{ aspectRatio: aspect }}>
                <ShopCreating label={label} phrases={phrases} since={since} />
            </div>
        </motion.article>
    );
}
