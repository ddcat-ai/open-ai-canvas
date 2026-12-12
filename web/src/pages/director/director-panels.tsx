import { Button, Input } from "antd";
import { Check, ChevronDown, Film, ImagePlus, Plus, Sparkles, X } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { videoDurationOptions, videoProfileForOperation, type VideoCapabilityConfig } from "@/lib/model-capabilities";
import { resourceStorageKey } from "@/services/api/resources";
import { imageLimit, insightKeys, productInsight, type DirectorDraft } from "./director-draft";

type PanelProps = {
    draft: DirectorDraft;
    patch: (changes: Partial<DirectorDraft>) => void;
    modelSelector: ReactNode;
    onPick: () => void;
};

const creatives = [
    { title: "产品展示", caption: "用特写展示材质和细节", cover: "skincare-packshot", direction: "卖点展示", style: "实物演示" },
    { title: "真人口播", caption: "边展示商品边讲解卖点", cover: "ugc-cover-product", direction: "卖点展示", style: "真人口播" },
    { title: "开箱种草", caption: "从拆开包装拍到上手试用", cover: "unboxing-sequence", direction: "体验种草", style: "桌拍开箱" },
    { title: "痛点对比", caption: "从使用难题切入，演示差异", cover: "product-compare-motion", direction: "痛点对比", style: "实物演示" },
    { title: "剧情带货", caption: "用生活中的小故事带出商品", cover: "electronics-lifestyle", direction: "剧情反转", style: "场景短片" },
    { title: "参考视频", caption: "模仿视频节奏，用自己的商品", cover: "free-video", direction: "", style: "" },
];

export function recommendation(facts: string) {
    const title = productInsight(facts).推荐创意;
    return creatives.find((item) => item.direction && item.title === title) || creatives[0];
}

function Advanced({ children }: { children: ReactNode }) {
    return (
        <details className="dir-advanced">
            <summary>
                高级设置 <ChevronDown size={15} />
            </summary>
            <div className="dir-stack">{children}</div>
        </details>
    );
}

export function MaterialPanel({ draft, patch, modelSelector, onPick, onFiles }: PanelProps & { onFiles: (files: FileList) => void }) {
    const { images, idea, facts } = draft;
    const info = productInsight(facts);
    const [manual, setManual] = useState(false);
    const [dragging, setDragging] = useState(false);
    const fieldsVisible = manual || !!facts;
    const insightRef = useRef<HTMLElement>(null);
    useEffect(() => {
        if (fieldsVisible) insightRef.current?.scrollIntoView({ block: "nearest" });
    }, [fieldsVisible]);
    const change = (key: (typeof insightKeys)[number], value: string) => {
        const next = { ...info, [key]: value };
        setManual(true);
        patch({ facts: insightKeys.some((k) => next[k]?.trim()) ? JSON.stringify(next) : "" });
    };
    return (
        <>
            <section className="dir-stack">
                <div className="dir-line">
                    <h2>这次想拍什么？</h2>
                    <small>
                        {images.length} / {imageLimit} 张图
                    </small>
                </div>
                <div
                    className="dir-images"
                    data-dragging={dragging}
                    onDragOver={(e) => {
                        if (e.dataTransfer.types.includes("Files")) {
                            e.preventDefault();
                            setDragging(true);
                        }
                    }}
                    onDragLeave={(e) => {
                        if (!(e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget))) setDragging(false);
                    }}
                    onDrop={(e) => {
                        e.preventDefault();
                        setDragging(false);
                        if (e.dataTransfer.files.length) onFiles(e.dataTransfer.files);
                    }}
                >
                    {images.map((img, i) => (
                        <figure key={img.resourceId + "-" + i}>
                            <CachedResourceImage storageKey={resourceStorageKey(img.resourceId)} variant="thumbnail" alt={img.name} fallback={<span>图片不可用</span>} />
                            <figcaption>
                                图片{i + 1}
                                {img.role ? " · " + img.role : ""}
                            </figcaption>
                            <button type="button" aria-label={"移除图片" + (i + 1)} onClick={() => patch({ images: images.filter((_, index) => index !== i), facts: "" })}>
                                <X size={14} />
                            </button>
                        </figure>
                    ))}
                    {images.length < imageLimit && (
                        <button type="button" aria-label="添加商品图" className="dir-add" onClick={onPick}>
                            {images.length ? (
                                <Plus />
                            ) : (
                                <>
                                    <ImagePlus size={30} />
                                    <strong>添加商品图</strong>
                                    <small>拖入图片，或点击上传、从素材库选择</small>
                                </>
                            )}
                        </button>
                    )}
                </div>
                <label className="dir-stack dir-field">
                    <strong>
                        想怎么拍 <small>选填</small>
                    </strong>
                    <Input.TextArea rows={3} maxLength={2000} placeholder="例如，拍一段开箱，重点展示白色皂体和揉出的泡沫。" value={idea} onChange={(e) => patch({ idea: e.target.value })} />
                </label>
                <small>没有图片也可以只写想法。更换图片后请重新核对商品信息。</small>
                <Advanced>{modelSelector}</Advanced>
            </section>
            <section className="dir-stack dir-inset" ref={insightRef}>
                {fieldsVisible ? (
                    <>
                        <div className="dir-line">
                            <h2>核对商品信息</h2>
                            <small>可直接修改</small>
                        </div>
                        {insightKeys.slice(0, 3).map((key) => (
                            <label key={key} className="dir-stack dir-field">
                                <strong>{key}</strong>
                                <Input.TextArea autoSize={{ minRows: key === "核心卖点" ? 2 : 1, maxRows: 5 }} placeholder={"补充" + key} value={info[key] || ""} onChange={(e) => change(key, e.target.value)} />
                            </label>
                        ))}
                        {info.待核实 && <small>待核实 · {info.待核实}。确认后请补充到上面的信息中。</small>}
                        <details className="dir-advanced" open={!!(facts && !info.商品名称 && !info.核心卖点 && info.素材细节)}>
                            <summary>
                                素材细节 <ChevronDown size={15} />
                            </summary>
                            <Input.TextArea aria-label="素材细节" value={info.素材细节 || ""} onChange={(e) => change("素材细节", e.target.value)} autoSize={{ minRows: 3, maxRows: 8 }} />
                        </details>
                    </>
                ) : (
                    <div className="dir-intro">
                        <div className="dir-examples" aria-hidden="true">
                            {["product-white-hero", "handheld-product-demo", "skincare-texture"].map((name) => (
                                <img key={name} alt="" src={"/workbench-covers/" + name + ".webp"} />
                            ))}
                        </div>
                        <h2>从一张商品图开始</h2>
                        <p>
                            添加图片或写下想法，点击「分析素材」。
                            <br />
                            我会整理商品名称、卖点和适用人群，帮你选拍法。
                        </p>
                        <Button type="text" onClick={() => setManual(true)}>
                            自己填写商品信息
                        </Button>
                    </div>
                )}
            </section>
        </>
    );
}

function Choice({ label, values, value, onChange }: { label: string; values: string[]; value: string; onChange: (value: string) => void }) {
    return (
        <label className="dir-select">
            <span>{label}</span>
            <select aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
                {!values.includes(value) && (
                    <option value={value} disabled>
                        {value}（当前设置）
                    </option>
                )}
                {values.map((v) => (
                    <option key={v} value={v}>
                        {v === "adaptive" || v === "auto" ? "自适应" : v}
                    </option>
                ))}
            </select>
            <ChevronDown size={14} />
        </label>
    );
}

export function CreativePanel({ draft, patch, onPick, modelSelector, videoURL, videoProfile, operation }: PanelProps & { videoURL: string; videoProfile?: VideoCapabilityConfig; operation: string }) {
    const { mode, direction, style, video, report } = draft;
    const byVideo = mode === "reference";
    const limits = videoProfile && videoProfileForOperation(videoProfile, operation);
    const durations = limits && limits.durationSupported !== false ? videoDurationOptions(limits).filter((n) => n > 0) : [];
    const ratios = limits?.ratios || [];
    const recommended = recommendation(draft.facts);
    const selected = creatives.find((item) => (byVideo ? !item.direction : item.direction === direction && item.style === style));
    const referenceRef = useRef<HTMLDivElement>(null);
    const [editingReport, setEditingReport] = useState<string>();
    useEffect(() => {
        if (byVideo) referenceRef.current?.scrollIntoView({ block: "nearest" });
    }, [byVideo, video]);
    return (
        <>
            <section className="dir-stack">
                <div className="dir-line">
                    <h2>选一种拍法</h2>
                    <small>{selected ? "不确定时可以试试推荐创意" : "自定义 · " + direction + " · " + style}</small>
                </div>
                <div className="dir-creatives">
                    {creatives.map((item) => (
                        <button key={item.title} type="button" aria-pressed={selected === item} onClick={() => patch(item.direction ? { mode: "config", direction: item.direction, style: item.style } : { mode: "reference" })}>
                            <img src={"/workbench-covers/" + item.cover + ".webp"} alt="" />
                            {selected === item && (
                                <i>
                                    <Check size={13} />
                                </i>
                            )}
                            <strong>
                                {item.title}
                                {recommended === item && <em>推荐</em>}
                            </strong>
                            <small>{item.caption}</small>
                        </button>
                    ))}
                </div>
                {byVideo && (
                    <div className="dir-stack dir-field" ref={referenceRef}>
                        <div className="dir-line">
                            <Button onClick={onPick} icon={<Film size={15} />}>
                                {video ? "更换参考视频" : "选择参考视频"}
                            </Button>
                            {video && (
                                <Button type="text" onClick={() => patch({ video: null, report: "" })}>
                                    移除
                                </Button>
                            )}
                        </div>
                        <small>限 30 秒以内，仅用于分析节奏和镜头。更换后需要重新拆解。</small>
                        {video && (
                            <span>
                                {video.name} · {(video.durationMs / 1000).toFixed(1)} 秒
                            </span>
                        )}
                        {videoURL && <video src={videoURL} controls preload="metadata" />}
                        {video && (report || editingReport === video.resourceId) && (
                            <details className="dir-advanced">
                                <summary>
                                    查看和修改拆解报告 <ChevronDown size={15} />
                                </summary>
                                <Input.TextArea
                                    aria-label="拆解报告"
                                    value={report}
                                    onChange={(e) => {
                                        setEditingReport(video.resourceId);
                                        patch({ report: e.target.value });
                                    }}
                                    autoSize={{ minRows: 4, maxRows: 8 }}
                                />
                            </details>
                        )}
                    </div>
                )}
            </section>
            <section className="dir-inset dir-stack">
                <h2>视频设置</h2>
                <div className="dir-pair">
                    <Choice label="时长" values={(durations.length ? durations : [5, 10, 15, 30]).map((n) => n + " 秒")} value={draft.seconds + " 秒"} onChange={(v) => patch({ seconds: parseFloat(v) })} />
                    <Choice label="画幅" values={ratios.length ? ratios : ["9:16", "16:9", "1:1", "4:3"]} value={draft.ratio} onChange={(ratio) => patch({ ratio })} />
                </div>
                <small>{limits?.durationSupported === false ? "该模型由系统决定视频时长，所选时长仅用于脚本。" : "竖屏 9:16 适合短视频，横屏 16:9 适合宽屏播放。"}</small>
                <label className="dir-stack dir-field">
                    <strong>
                        还有什么要求？<small>选填</small>
                    </strong>
                    <Input.TextArea rows={4} value={draft.notes} maxLength={2000} onChange={(e) => patch({ notes: e.target.value })} placeholder="例如，前三秒就展示商品，保留自然环境声，不提价格。" />
                </label>
                <Advanced>
                    {!byVideo && (
                        <div className="dir-pair">
                            <Choice label="内容方向" values={["卖点展示", "体验种草", "痛点对比", "剧情反转"]} value={direction} onChange={(v) => patch({ direction: v })} />
                            <Choice label="拍摄方式" values={["实物演示", "真人口播", "桌拍开箱", "场景短片"]} value={style} onChange={(v) => patch({ style: v })} />
                        </div>
                    )}
                    <div className="dir-pair">
                        <Choice label="运镜" values={["自动", "固定镜头", "缓慢推近", "环绕商品", "一镜到底"]} value={draft.camera} onChange={(camera) => patch({ camera })} />
                        <Choice label="镜头节奏" values={["自动", "舒缓", "适中", "快节奏"]} value={draft.pace} onChange={(pace) => patch({ pace })} />
                    </div>
                    {modelSelector}
                </Advanced>
                {byVideo && report && (
                    <small className="dir-done">
                        <Sparkles size={14} />
                        已分析参考视频，可以生成脚本了。
                    </small>
                )}
            </section>
        </>
    );
}
