import { Checkbox, Input } from "antd";
import { Select } from "@/components/ui/base/select";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import type { ViralCreativeBrief } from "@/services/api/viral-plan";
import { resourceFileUrl } from "@/services/api/resources";
import "./script-creative-direction.css";

const MEDIA = [
    { value: "live-action", label: "真人实拍" }, { value: "animation-2d", label: "二维动画" },
    { value: "animation-3d", label: "三维动画" }, { value: "stop-motion", label: "定格动画" },
    { value: "mixed", label: "混合媒介" }, { value: "unknown", label: "尚未确定" },
];

export function ScriptCreativeDirection({ p }: { p: ViralPlan }) {
    const brief = p.options.creativeBrief || p.analysis?.creativeBrief;
    if (!brief) return null;
    const patch = (next: Partial<ViralCreativeBrief>) => p.patch({ creativeBrief: { ...brief, ...next } });
    const observed = p.project?.analysis?.summary.creativeBrief;
    const frames = (p.analysis?.reference?.shots || []).filter((shot) => shot.keyframeResourceId);
    const selected = p.options.referenceFrameIds || [];
    const fields = (keys: [keyof ViralCreativeBrief, string][]) => keys.map(([key, label]) => (
        <label key={key}><h5>{label}</h5><Input aria-label={label} value={String(brief[key] || "")} maxLength={600} disabled={p.running} onChange={(event) => patch({ [key]: event.target.value })} /></label>
    ));
    return <section className="ss-creative-direction" aria-label="创作方向">
        <h4>创作方向</h4>
        <p>确认题材和画风，后续分镜与成片检查按此执行。</p>
        <div className="ss-insight-grid">
            {fields([["genre", "剧情题材"], ["era", "年代与地域"]])}
            <label><h5>画面媒介</h5><Select ariaLabel="画面媒介" value={brief.medium} options={MEDIA} disabled={p.running} onChange={(medium: ViralCreativeBrief["medium"]) => patch({ medium })} /></label>
            {fields([["visualStyle", "色彩与质感"]])}
        </div>
        <details><summary>人物、美术与继承范围</summary>
            <div className="ss-insight-grid">{fields([["world", "世界规则"], ["artDirection", "服装道具与场景"], ["characters", "人物关系"], ["performance", "表演方式"], ["sound", "声音语言"]])}</div>
            {([ ["preserve", "必须保留"], ["adapt", "允许改变"] ] as const).map(([key, label]) => <label key={key}><h5>{label}</h5><Input.TextArea aria-label={label} value={(brief[key] || []).join("\n")} maxLength={1800} autoSize={{ minRows: 2, maxRows: 5 }} disabled={p.running} onChange={(event) => patch({ [key]: event.target.value.split("\n").slice(0, 12) })} /></label>)}
        </details>
        {!!brief.uncertainty?.length && <p>待核实：{brief.uncertainty.join("；")}</p>}
        {!!brief.conflicts?.length && (
            <div>
                <h5>素材冲突</h5>
                <ul>{brief.conflicts.map((item, i) => <li key={i}>{item}</li>)}</ul>
                <label>
                    <h5>冲突处理</h5>
                    <Input.TextArea
                        aria-label="冲突处理"
                        placeholder="例如：沿用商品的年代，借鉴参考片的镜头节奏"
                        value={p.options.conflictResolution ?? ""}
                        maxLength={1000}
                        autoSize={{ minRows: 2, maxRows: 5 }}
                        disabled={p.running}
                        onChange={(event) => p.patch({ conflictResolution: event.target.value })}
                    />
                </label>
            </div>
        )}
        {observed && <details><summary>查看原片识别依据</summary><p>{observed.genre} · {observed.era} · {MEDIA.find((item) => item.value === observed.medium)?.label}</p><p>{observed.artDirection}</p><ul>{(observed.evidence || []).map((item, i) => <li key={i}>视频 {item.video} · {item.start}–{item.end} 秒：{item.observation}（{item.confidence === "high" ? "较确定" : item.confidence === "medium" ? "需结合上下文" : "不确定"}）</li>)}</ul></details>}
        {p.analysis?.reference && <div>
            <h5>生成时的视觉参考</h5>
            <Select ariaLabel="参考传递方式" value={p.options.referenceDelivery || "video"} disabled={p.running} options={[{ value: "video", label: "传入参考视频" }, { value: "frames", label: "使用选定风格帧" }]} onChange={(referenceDelivery: "video" | "frames") => p.patch({ referenceDelivery })} />
            <p>{p.options.referenceDelivery === "frames" ? "仅借鉴所选画面的美术与画风，动态节奏依据分析结果。" : "模型须支持视频参考；不支持时可选风格帧或更换模型。"}</p>
            {p.options.referenceDelivery === "frames" && <div className="ss-creative-frames">{frames.map((shot) => <Checkbox key={shot.keyframeResourceId} checked={selected.includes(shot.keyframeResourceId!)} disabled={p.running || (!selected.includes(shot.keyframeResourceId!) && selected.length >= 6)} onChange={(event) => p.patch({ referenceFrameIds: event.target.checked ? [...selected, shot.keyframeResourceId!] : selected.filter((id) => id !== shot.keyframeResourceId) })}><img src={resourceFileUrl(shot.keyframeResourceId!)} alt={`风格帧 ${shot.startMs / 1000} 秒`} /><span>{shot.startMs / 1000} 秒</span></Checkbox>)}</div>}
        </div>}
    </section>;
}
