import { SegmentedControl } from "@/components/ui/base/segmented-control/segmented-control";
import "./replication-output-review.css";
import { useEffect, useRef, useState } from "react";
import { Button } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { resourceFileUrl } from "@/services/api/resources";
import type { VideoTrim } from "./use-ecommerce-video";
import type { VideoReplicationOutput, VideoReplicationProject } from "@/services/api/video-replication";

const checks: Record<string, string> = {
    model: "切镜和转身后人物外观是否一致，原服装是否保留",
    apparel: "衣服正背面的图案、领口、袖口是否正确，转身时有无穿模",
    face: "侧脸和遮挡前后是否一致，其他人的脸是否保持原样",
    background: "人物边缘、地面透视、接触阴影和光向是否自然",
    product: "手持、桌面、包装和商品卡上的商品是否都已替换，是否残留旧商标或错误参数",
};

export function ReplicationOutputReview({
    project,
    output,
    onClose,
    onEditPart,
    onSaveArchive,
    savingArchive,
}: {
    onEditPart?: (part: VideoTrim) => Promise<void>;
    onSaveArchive?: () => void;
    savingArchive?: boolean;
    project: VideoReplicationProject;
    output: VideoReplicationOutput;
    onClose: () => void;
}) {
    const source = project.assets.find((item) => item.category === "reference_video" && item.isPrimary) || project.assets.find((item) => item.category === "reference_video");
    const voice = project.parameters.audioMode === "replace" && project.assets.find((item) => item.category === "voice_audio");
    const sourceVideo = useRef<HTMLVideoElement>(null);
    const resultVideo = useRef<HTMLVideoElement>(null);
    const [ready, setReady] = useState({ source: false, output: false });
    const [pane, setPane] = useState("result");
    const shots = project.storyboard?.shots || [];
    const allowParts = Boolean(
        onEditPart &&
        source &&
        shots.length > 1 &&
        !project.parameters.regions?.length &&
        !project.parameters.targetTrackingId &&
        !project.planStale &&
        (project.status === "completed" || output.status === "quality_failed") &&
        !project.parameters.viralSource,
    );
    const offset = project.parameters.trimStartMs || 0;
    const seek = (fraction: number) => {
        const original = sourceVideo.current,
            result = resultVideo.current;
        if (!original || !result || !Number.isFinite(original.duration) || !Number.isFinite(result.duration)) return;
        fraction = Math.max(0, Math.min(1, fraction));
        const start = (project.parameters.trimStartMs || 0) / 1000;
        const end = Math.min(original.duration, (project.parameters.trimEndMs || original.duration * 1000) / 1000);
        original.pause();
        result.pause();
        original.currentTime = start + Math.max(0, end - start) * fraction;
        result.currentTime = result.duration * fraction;
    };
    useEffect(() => {
        if (ready.output && ready.source) seek(0);
    }, [ready.output, ready.source]);
    const changePane = (next: string) => {
        const src = sourceVideo.current,
            result = resultVideo.current;
        if (src && result && ready.output && ready.source) {
            const start = (project.parameters.trimStartMs || 0) / 1000;
            const end = Math.min(src.duration, (project.parameters.trimEndMs || src.duration * 1000) / 1000);
            seek(pane === "result" ? result.currentTime / result.duration : (src.currentTime - start) / Math.max(0.001, end - start));
        }
        setPane(next);
    };
    return (
        <AppModal open centered width={820} title="对照原片与成片" onCancel={onClose} footer={null}>
            {source && (
                <div className="replication-review-switch">
                    <SegmentedControl
                        block
                        ariaLabel="对照画面"
                        value={pane}
                        onChange={changePane}
                        options={[
                            { value: "source", label: "原片" },
                            { value: "result", label: "成片" },
                        ]}
                    />
                </div>
            )}
            <div className="replication-review-media" data-show={pane}>
                {source && (
                    <div data-pane="source">
                        原片
                        <video ref={sourceVideo} src={resourceFileUrl(source.resourceId)} controls playsInline preload="metadata" onLoadedMetadata={() => setReady((v) => ({ ...v, source: true }))} aria-label="原片视频" />
                    </div>
                )}
                <div data-pane="result">
                    成片
                    <video ref={resultVideo} src={resourceFileUrl(output.resourceId)} controls playsInline preload="metadata" onLoadedMetadata={() => setReady((v) => ({ ...v, output: true }))} aria-label="成片视频" />
                </div>
            </div>
            {source && (
                <p>
                    {["对照开头", "对照中段", "对照结尾"].map((label, i) => (
                        <Button size="small" disabled={!ready.source || !ready.output} key={label} onClick={() => seek([0.05, 0.5, 0.95][i])}>
                            {label}
                        </Button>
                    ))}
                </p>
            )}
            {onSaveArchive && (
                <Button size="small" type="text" disabled={savingArchive} onClick={onSaveArchive}>
                    留存历史文件
                </Button>
            )}
            {project.execution?.referenceSeconds?.length ? (
                <p>
                    各段参考视频时长 {project.execution.referenceSeconds.join("、")} 秒 · 视频预估 {project.execution.videoCredits} 积分
                </p>
            ) : null}
            {allowParts && (
                <details>
                    <summary>单独编辑片段</summary>
                    <p>载入片段不扣费。再次生成会计费，原作品保留。</p>
                    {shots.map((shot, i) => {
                        const start = shot.sourceStartMs ?? 0,
                            end = shot.sourceEndMs ?? 0;
                        if (end <= start || !source || end + offset > source.durationMs + 50) return null;
                        return (
                            <Button key={shot.id} size="small" onClick={() => void onEditPart?.({ startMs: offset + start, endMs: Math.min(source.durationMs, offset + end) })}>
                                编辑第 {i + 1} 段 · {(start / 1000).toFixed(1)}–{(end / 1000).toFixed(1)} 秒
                            </Button>
                        );
                    })}
                </details>
            )}
            {voice && (
                <div>
                    上传的参考音色
                    <audio aria-label="试听上传的参考音色" controls preload="none" src={resourceFileUrl(voice.resourceId)} style={{ display: "block", maxWidth: "100%" }} />
                </div>
            )}
            <ul>
                {project.videoType.split(",").map((target) => checks[target] && <li key={target}>{checks[target]}</li>)}
                {project.parameters.replaceMode === "combination" && <li>人物手部与商品接触、比例和环境光线是否一致</li>}
                {project.plan?.audioMode !== "mute" && <li>播放有口播的镜头，核对商品台词、字幕与口型</li>}
            </ul>
            {project.plan?.audioMode === "model_native" && <p>{project.plan.instrumentalResourceId ? "合成使用了从原片分离的伴奏。" : "本次声音由模型生成，未混入分离的原伴奏。"}</p>}
            {project.assets
                .filter((a) => a.category.endsWith("_image"))
                .map((a) => (
                    <img key={a.id} src={resourceFileUrl(a.resourceId)} alt={a.label || a.name} title={a.label || a.name} width={80} height={80} loading="lazy" style={{ objectFit: "contain" }} />
                ))}
        </AppModal>
    );
}
