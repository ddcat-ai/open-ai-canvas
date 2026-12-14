import { useNativeDropState } from "@/hooks/use-native-drop-state";
import { Button, Input, Popover } from "antd";
import { FolderOpen, Link2, Maximize2, Play, Plus, Video, X } from "lucide-react";
import { useRef, useState, type DragEvent } from "react";
import { CanvasImagePreview } from "@/components/canvas/media-gallery-preview";
import { linkProgressPercent, linkProgressText } from "./link-progress";
import { formatClock } from "./video-editors";
import { MediaHoverPreview } from "./video-composer";
import { sharePlatforms, type MaterialSlot } from "./video-kinds";
import type { EcommerceVideoState } from "./use-ecommerce-video";

function stop(event: DragEvent) {
    event.preventDefault();
    event.stopPropagation();
}

function useDropzone(enabled: boolean, onFiles: (files: File[]) => void) {
    const [dragging, setDragging] = useNativeDropState();
    return {
        dragging,
        handlers: {
            onDragEnter: (event: DragEvent) => {
                stop(event);
                if (enabled) setDragging(true);
            },
            onDragOver: stop,
            onDragLeave: (event: DragEvent) => {
                stop(event);
                setDragging(false);
            },
            onDrop: (event: DragEvent) => {
                stop(event);
                setDragging(false);
                if (enabled) onFiles(Array.from(event.dataTransfer.files));
            },
        },
    };
}

/** 商品图：点击叠放的缩略图展开素材列表。 */
export function ProductStack({ state, slot }: { state: EcommerceVideoState; slot: MaterialSlot }) {
    const input = useRef<HTMLInputElement>(null);
    const stack = useRef<HTMLButtonElement>(null);
    const [open, setOpen] = useState(false);
    const [previewId, setPreviewId] = useState("");
    const items = state.slotImages(slot.key).filter((image) => image.category === slot.category);
    const previewable = items.filter((image) => image.previewUrl);
    const previewIndex = previewable.findIndex((image) => image.id === previewId);
    const preview = previewable[previewIndex];
    const full = items.length >= slot.max;
    const pick = () => input.current?.click();
    const drop = useDropzone(!full, (files) => void state.addImageFiles(slot, files));
    const uploading = items.filter((i) => i.progress !== undefined).length;
    const failed = items.filter((i) => i.error).length;
    const panel = (
        <div className="vp-stack-panel">
            <header>
                <div>
                    <strong>{slot.label}</strong>
                    <small>
                        {items.length}/{slot.max} 张
                    </small>
                </div>
                <Button size="small" disabled={full} onClick={pick}>
                    继续添加
                </Button>
                <button type="button" className="vp-icon-btn is-round" aria-label="收起" onClick={() => setOpen(false)}>
                    <X size={14} />
                </button>
            </header>
            <ul>
                {items.map((image, index) => (
                    <li key={image.id} className={image.error ? "is-error" : undefined} title={image.error || image.name}>
                        <button
                            type="button"
                            className="vp-stack-preview"
                            aria-label={`放大第 ${index + 1} 张${slot.label}：${image.name}`}
                            disabled={!image.previewUrl}
                            onClick={() => {
                                setOpen(false);
                                setPreviewId(image.id);
                            }}
                        >
                            <img src={image.previewUrl} alt="" />
                            <span aria-hidden="true">
                                <Maximize2 size={12} />
                            </span>
                        </button>
                        <span className="vp-stack-label">图·{index + 1}</span>
                        {image.progress !== undefined ? <span className="vp-stack-state">{Math.round(image.progress * 100)}%</span> : null}
                        {image.error ? <span className="vp-stack-state">失败</span> : null}
                        <button type="button" className="vp-stack-remove" aria-label={`移除 ${image.name}`} onClick={() => state.removeImage(image.id)}>
                            <X size={12} />
                        </button>
                    </li>
                ))}
            </ul>
        </div>
    );
    return (
        <div className="vp-stack-row">
            {items.length ? (
                <Popover content={panel} open={open && !preview} onOpenChange={setOpen} trigger="click" placement="bottomLeft" arrow={false} classNames={{ root: "app-user-overlays vp-stack-popover" }}>
                    <button ref={stack} type="button" className="vp-stack" aria-label={`已上传 ${items.length} 张${slot.label}，展开查看`} aria-expanded={open && !preview}>
                        {items
                            .slice(0, 4)
                            .reverse()
                            .map((image, i, shown) => (
                                <img key={image.id} src={image.previewUrl} alt="" style={{ ["--i" as string]: shown.length - 1 - i }} />
                            ))}
                        <span className="vp-stack-count">{items.length} 张</span>
                        {uploading ? <span className="vp-stack-badge">上传中 {uploading}</span> : failed ? <span className="vp-stack-badge is-error">{failed} 张失败</span> : null}
                    </button>
                </Popover>
            ) : null}
            {!full ? (
                <button type="button" className={`ecv-slot-add vp-stack-add${drop.dragging ? " is-dragging" : ""}`} onClick={pick} {...drop.handlers}>
                    {slot.category === "product_image" ? <span className="ecv-badge is-required">必填</span> : null}
                    <Plus size={20} />
                    <strong>{items.length ? "继续添加" : slot.label}</strong>
                </button>
            ) : null}
            <input
                ref={input}
                hidden
                type="file"
                accept="image/*"
                multiple
                onChange={(event) => {
                    void state.addImageFiles(slot, Array.from(event.target.files || []));
                    event.target.value = "";
                }}
            />
            {preview ? (
                <CanvasImagePreview
                    src={preview.previewUrl}
                    storageKey={preview.resourceId ? `resource:${preview.resourceId}` : undefined}
                    previewSrc={preview.previewUrl}
                    alt={preview.name}
                    navigation={{
                        index: previewIndex,
                        total: previewable.length,
                        onPrevious: () => setPreviewId(previewable[(previewIndex + previewable.length - 1) % previewable.length].id),
                        onNext: () => setPreviewId(previewable[(previewIndex + 1) % previewable.length].id),
                    }}
                    onClose={() => {
                        setPreviewId("");
                        requestAnimationFrame(() => stack.current?.focus({ preventScroll: true }));
                    }}
                />
            ) : null}
        </div>
    );
}

/** 参考视频：大拖放区 + 链接输入；已选视频时显示卡片。 */
export function ViralReferenceVideo({ state, onLibrary }: { state: EcommerceVideoState; onLibrary: () => void }) {
    const input = useRef<HTMLInputElement>(null);
    const { video } = state;
    const drop = useDropzone(true, (files) => {
        if (files[0]) void state.addVideoFile(files[0]);
    });
    return (
        <div className="vp-ref">
            {video ? (
                <div className="vp-ref-video">
                    <MediaHoverPreview kind="video" src={video.previewUrl} name={video.name} startMs={state.trim?.startMs} endMs={state.trim?.endMs} showHoverPreview={false}>
                        <span className="vp-ref-summary">
                            <span className="vp-ref-poster" aria-hidden="true">
                                <video src={video.previewUrl} preload="metadata" muted playsInline />
                                <span>
                                    <Play size={14} fill="currentColor" />
                                </span>
                            </span>
                            <span className="vp-ref-description">
                                <strong title={video.name}>{video.name || "参考视频"}</strong>
                                <small>
                                    {video.uploading ? (
                                        <span role="status">上传中 {Math.round((video.progress || 0) * 100)}%</span>
                                    ) : (
                                        <>
                                            <span>{video.sourceLabel || "已添加"}</span>
                                            {video.durationMs ? <span>{formatClock(video.durationMs)}</span> : null}
                                            {state.trim ? <span>已裁剪 {formatClock(state.trim.startMs)}–{formatClock(state.trim.endMs)}</span> : null}
                                        </>
                                    )}
                                </small>
                            </span>
                        </span>
                    </MediaHoverPreview>
                    <button type="button" className="vp-icon-btn is-round" aria-label="移除参考视频" onClick={state.removeVideo}>
                        <X size={14} />
                    </button>
                </div>
            ) : (
                <button type="button" className={`vp-drop${drop.dragging ? " is-dragging" : ""}`} onClick={() => input.current?.click()} {...drop.handlers}>
                    <Video size={20} strokeWidth={1.6} />
                    <strong>点击上传参考视频</strong>
                    <small>或拖入 · mp4/mov · 让脚本对齐这条视频的爆款结构</small>
                </button>
            )}
            <input
                ref={input}
                hidden
                type="file"
                accept="video/mp4,video/quicktime,.mp4,.mov"
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    if (file) void state.addVideoFile(file);
                    event.target.value = "";
                }}
            />
            <div className="vp-link">
                <Link2 size={14} aria-hidden />
                <Input
                    variant="borderless"
                    value={state.linkText}
                    disabled={state.linkBusy}
                    aria-label="短视频分享链接"
                    placeholder={video ? "粘贴新链接，解析后替换当前视频" : `也可以粘贴${sharePlatforms()}链接`}
                    onChange={(event) => state.setLinkText(event.target.value)}
                    onPressEnter={() => {
                        if (state.linkText.trim()) void state.parseLink();
                    }}
                    onPaste={(event) => {
                        const text = event.clipboardData.getData("text").trim();
                        if (text && !state.linkText.trim()) {
                            event.preventDefault();
                            void state.parseLink(text);
                        }
                    }}
                />
                <Button type="primary" shape="round" size="small" disabled={!state.linkText.trim()} loading={state.linkBusy} onClick={() => void state.parseLink()}>
                    {state.linkBusy ? "解析中" : "确认"}
                </Button>
            </div>
            {state.linkBusy && state.linkProgress ? (
                <div className="ecv-link-progress" role="status" aria-live="polite">
                    <div className="ecv-link-progress-head">
                        <span>{linkProgressText(state.linkProgress)}</span>
                        {state.linkProgress.platformLabel ? <span className="ecv-link-platform">{state.linkProgress.platformLabel}</span> : null}
                    </div>
                    <div className="ecv-link-progress-bar">
                        <span style={{ width: `${linkProgressPercent(state.linkProgress)}%` }} />
                    </div>
                </div>
            ) : null}
            {!state.linkBusy && state.linkError ? (
                <div className="ecv-link-error" role="alert">
                    <span>{state.linkError.message}</span>
                    {state.linkError.retryable ? (
                        <Button size="small" type="link" onClick={() => void state.parseLink()}>
                            重试
                        </Button>
                    ) : null}
                </div>
            ) : null}
            {!video ? (
                <button type="button" className="vp-text-link" onClick={onLibrary}>
                    <FolderOpen size={13} /> 从素材库选择视频
                </button>
            ) : null}
        </div>
    );
}
