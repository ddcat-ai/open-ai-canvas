import { useState } from "react";
import { Button } from "antd";
import { ArrowRight, ChevronRight, Plus, Undo2, Upload } from "lucide-react";
import { WorkspaceState } from "@/components/layout/workspace-state";
import type { CutAsset } from "@/lib/drama/episode-cut";
import type { DramaEpisodeDetail } from "@/services/api/drama";
import { formatClock, MediaThumb } from "../drama-shared";

export function CutStart({
    detail,
    assets,
    draft,
    unavailable,
    disabled,
    canUndo,
    onUndo,
    onImport,
    onDropFiles,
    onAdd,
    onOpenStudio,
    onOpenSegment,
}: {
    detail: DramaEpisodeDetail;
    assets: CutAsset[];
    draft: boolean;
    unavailable: boolean;
    disabled: boolean;
    canUndo: boolean;
    onUndo: () => void;
    onImport: () => void;
    onDropFiles: (files: FileList) => void;
    onAdd: (asset: CutAsset) => void;
    onOpenStudio: () => void;
    onOpenSegment: (index: number) => void;
}) {
    const [dragging, setDragging] = useState(false);
    const segments = detail.segments;
    const description = draft ? "可重新加入本集素材，或拖入一个本机视频。" : unavailable ? "重新读取素材，或拖入一个本机视频。" : "拖入本机视频开始剪辑。片场生成的视频会自动按分镜排序。";
    return (
        <div className="cut-start">
            <div
                className={`cut-dropzone ${dragging ? "is-over" : ""}`}
                onDragOver={(event) => {
                    if (!event.dataTransfer.types.includes("Files")) return;
                    event.preventDefault();
                    event.dataTransfer.dropEffect = disabled ? "none" : "copy";
                    setDragging(!disabled);
                }}
                onDragLeave={(event) => {
                    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false);
                }}
                onDrop={(event) => {
                    event.preventDefault();
                    setDragging(false);
                    if (!disabled && event.dataTransfer.files.length) onDropFiles(event.dataTransfer.files);
                }}
            >
                <WorkspaceState
                    icon="film"
                    compact
                    title={draft ? "剪辑稿里还没有片段" : unavailable ? "本集素材暂时无法预览" : "本集还没有可剪的视频"}
                    description={description}
                    action={
                        <Button type="primary" icon={<Upload />} disabled={disabled} onClick={onImport}>
                            导入视频
                        </Button>
                    }
                    secondaryAction={
                        canUndo ? (
                            <Button icon={<Undo2 />} disabled={disabled} onClick={onUndo}>
                                撤销移除
                            </Button>
                        ) : (
                            <Button onClick={onOpenStudio}>
                                去片场
                                <ArrowRight />
                            </Button>
                        )
                    }
                />
            </div>
            {draft && assets.length > 0 ? (
                <section className="cut-sources" aria-label="可加入的素材">
                    <h3>
                        可加入的素材 <small>{assets.length} 段</small>
                    </h3>
                    <div className="cut-source-rows thin-scrollbar">
                        {assets.map((asset) => (
                            <button type="button" key={asset.segmentIndex ?? "final"} className="cut-source-row" disabled={disabled} onClick={() => onAdd(asset)}>
                                <strong>{asset.name}</strong>
                                <span>{formatClock(asset.durationMs)}</span>
                                <Plus />
                            </button>
                        ))}
                    </div>
                </section>
            ) : !draft && segments.length > 0 ? (
                <section className="cut-sources" aria-label="本集分镜">
                    <h3>
                        本集分镜{" "}
                        <small>
                            {segments.length} 段{detail.shots.length > 0 && ` · ${detail.shots.length} 镜`}
                        </small>
                    </h3>
                    <div className="cut-source-rows thin-scrollbar">
                        {segments.map((segment) => {
                            const still = segment.request.firstFrameResourceId || segment.request.references.find((ref) => ref.kind === "scene" && ref.resourceId)?.resourceId;
                            const number = String(segment.index + 1).padStart(2, "0");
                            return (
                                <button type="button" key={segment.id || segment.index} className="cut-source-row" onClick={() => onOpenSegment(segment.index)}>
                                    <span className="cut-sequence" title={still ? `第 ${segment.index + 1} 段参考图` : undefined}>
                                        <MediaThumb resourceId={still} alt="" fallback={number} />
                                    </span>
                                    <strong>{segment.title}</strong>
                                    {segment.shotIds.length > 0 && <span>{segment.shotIds.length} 镜</span>}
                                    <ChevronRight />
                                </button>
                            );
                        })}
                    </div>
                </section>
            ) : null}
        </div>
    );
}
