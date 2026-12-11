import { useRef, useState } from "react";
import { Button } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { resourceFileUrl } from "@/services/api/resources";
import type { VideoReplicationOutput, VideoReplicationProject } from "@/services/api/video-replication";

const checks: Record<string, string> = {
    model: "切镜和转身后人物外观是否一致，原服装是否保留",
    apparel: "衣服正背面的图案、领口、袖口是否正确，转身时有无穿模",
    face: "侧脸和遮挡前后是否一致，其他人的脸是否保持原样",
    background: "人物边缘、地面透视、接触阴影和光向是否自然",
    product: "手持、桌面、包装和商品卡上的商品是否都已替换，是否残留旧商标或错误参数",
};

export function ReplicationOutputReview({ project, output, onClose }: { project: VideoReplicationProject; output: VideoReplicationOutput; onClose: () => void }) {
    const source = project.assets.find((item) => item.category === "reference_video" && item.isPrimary) || project.assets.find((item) => item.category === "reference_video");
    const sourceVideo = useRef<HTMLVideoElement>(null);
    const resultVideo = useRef<HTMLVideoElement>(null);
    const [ready, setReady] = useState({ source: false, output: false });
    const seek = (fraction: number) => {
        const original = sourceVideo.current,
            result = resultVideo.current;
        if (!original || !result) return;
        const start = (project.parameters.trimStartMs || 0) / 1000;
        const end = Math.min(original.duration, (project.parameters.trimEndMs || original.duration * 1000) / 1000);
        original.pause();
        result.pause();
        original.currentTime = start + Math.max(0, end - start) * fraction;
        result.currentTime = result.duration * fraction;
    };
    return (
        <AppModal open centered width={820} title="对照原片与成片" onCancel={onClose} footer={null}>
            <p>{output.quality?.passed ? "文件检查通过" : "文件检查暂无通过记录"} · 替换效果待核对</p>
            {output.quality?.checks
                .filter((check) => check.name === "原片与成片抽帧对照" || check.name === "商品替换复核")
                .map((check) => (
                    <p key={check.name}>{check.detail}</p>
                ))}
            <div style={{ display: "flex", gap: "1rem" }}>
                {source && (
                    <div style={{ flex: 1, minWidth: 0 }}>
                        原片
                        <video ref={sourceVideo} src={resourceFileUrl(source.resourceId)} controls playsInline preload="metadata" onLoadedMetadata={() => setReady((v) => ({ ...v, source: true }))} style={{ width: "100%", maxHeight: "40vh" }} />
                    </div>
                )}
                <div style={{ flex: 1, minWidth: 0 }}>
                    成片
                    <video ref={resultVideo} src={resourceFileUrl(output.resourceId)} controls playsInline preload="metadata" onLoadedMetadata={() => setReady((v) => ({ ...v, output: true }))} style={{ width: "100%", maxHeight: "40vh" }} />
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
