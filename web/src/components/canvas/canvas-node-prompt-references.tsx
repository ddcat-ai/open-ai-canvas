// 节点提示词面板的参考素材区：已连接参考的缩略图货架、自动 @ 引用工具与拖拽排序。

import { Image as AntImage, Popover } from "antd";
import { AtSign, FileText, GripVertical, ImageIcon, Link2, Maximize2, Music2, Pencil, Plus, SlidersHorizontal, UserRound, Video, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { type CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { referenceReorderPreviewIds, referenceReorderShift, referenceReorderTargetIndex } from "@/lib/canvas/canvas-reference-reorder";
import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";
import { CanvasNodeType } from "@/types/canvas";
import type { CanvasTheme } from "./canvas-node-prompt-panel";
import { canvasReferenceOriginalUrl, reportResourcePreviewFailure } from "./use-resolved-canvas-resource-references";

export function ReferenceToolsPopover({
    canAutoMention,
    autoLinkEnabled,
    onAutoMention,
    onAutoLinkEnabledChange,
    accent,
    compact,
}: {
    canAutoMention: boolean;
    autoLinkEnabled: boolean;
    onAutoMention: () => void;
    onAutoLinkEnabledChange: (enabled: boolean) => void;
    accent: string;
    compact: boolean;
}) {
    const [open, setOpen] = useState(false);
    const popoverRef = usePopoverAnchorAlign(open);
    return (
        <Popover
            ref={popoverRef}
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topRight"
            autoAdjustOverflow={false}
            rootClassName="canvas-reference-tools-popover"
            arrow={false}
            align={{ offset: [0, -8], overflow: { adjustX: false, adjustY: false, shiftX: false, shiftY: false } }}
            styles={{ root: { width: "min(280px, calc(100vw - 24px))" }, container: { width: "100%" }, content: { width: "100%", padding: 12 } }}
            content={
                <div className="space-y-2">
                    <div>
                        <div className="text-sm font-medium leading-5">智能引用</div>
                        <div className="mt-0.5 text-xs leading-4 text-black/50 dark:text-white/50">输入素材序号或名称后按 Tab，可快速引用</div>
                    </div>
                    <div className="flex min-h-6 items-center justify-between gap-3">
                        <div className="flex items-center gap-2 text-sm">
                            <Link2 className="size-3.5" />
                            AutoLink
                        </div>
                        <button
                            type="button"
                            role="switch"
                            aria-checked={autoLinkEnabled}
                            aria-label={autoLinkEnabled ? "关闭 AutoLink" : "开启 AutoLink"}
                            className="canvas-reference-autolink-switch relative inline-flex h-5 w-9 items-center rounded-full border transition-colors"
                            style={{ background: autoLinkEnabled ? `${accent}14` : "transparent", borderColor: autoLinkEnabled ? accent : "color-mix(in srgb, currentColor 22%, transparent)", color: accent }}
                            onClick={() => onAutoLinkEnabledChange(!autoLinkEnabled)}
                        >
                            <span className={`size-3.5 rounded-full shadow-sm transition-transform ${autoLinkEnabled ? "translate-x-[18px]" : "translate-x-0.5"}`} style={{ background: autoLinkEnabled ? accent : "currentColor" }} />
                        </button>
                    </div>
                    <button
                        type="button"
                        className="canvas-reference-tools-mention-button flex h-7 w-full items-center justify-center gap-2 rounded-md border px-2 text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-45"
                        style={{ borderColor: accent, color: accent, background: "transparent" }}
                        disabled={!canAutoMention}
                        onClick={onAutoMention}
                    >
                        <AtSign className="size-3.5" />
                        一键引用全文
                    </button>
                </div>
            }
        >
            <button type="button" className={`canvas-node-composer-settings-trigger canvas-node-composer-reference-tools-trigger inline-flex shrink-0 items-center gap-1 ${compact ? "is-compact" : ""}`} aria-label="打开智能引用" title="智能引用">
                <SlidersHorizontal className="size-3.5" />
                {!compact ? <span>引用</span> : null}
            </button>
        </Popover>
    );
}

export function ConnectedReferenceShelf({
    targetNodeId,
    references,
    theme,
    onInsert,
    onPick,
    onRemove,
    onReorder,
    onReplaceReference,
    onReplaceReferenceFiles,
}: {
    targetNodeId?: string;
    references: CanvasResourceReference[];
    theme: CanvasTheme;
    onInsert: (reference: CanvasResourceReference) => void;
    onPick?: () => void;
    onRemove?: (reference: CanvasResourceReference) => void;
    onReorder?: (orderedNodeIds: string[]) => void;
    onReplaceReference?: (oldReference: CanvasResourceReference, sourceNodeId: string) => void;
    onReplaceReferenceFiles?: (oldReference: CanvasResourceReference, files: File[]) => void;
}) {
    const { t } = useTranslation();
    const activeReferences = references.filter((item) => item.active && item.kind !== "skill" && item.kind !== "tool");
    const [imagePreview, setImagePreview] = useState<CanvasResourceReference | null>(null);
    const [dropTargetReferenceId, setDropTargetReferenceId] = useState<string | null>(null);
    // 指针拖拽排序：拖起跟随鼠标、其他项让位、松手动画落位后才提交顺序。
    const [reorderDrag, setReorderDrag] = useState<{ nodeId: string; sourceIndex: number; targetIndex: number; deltaX: number; deltaY: number; step: number; settling: boolean } | null>(null);
    const trackRef = useRef<HTMLDivElement | null>(null);
    const candidateRef = useRef<{ nodeId: string; sourceIndex: number; pointerId: number; startX: number; startY: number; startScrollLeft: number; step: number; chip: HTMLElement } | null>(null);
    const lastClientXRef = useRef(0);
    const suppressClickRef = useRef(false);
    const settleTimerRef = useRef<number | null>(null);
    const reorderDragRef = useRef(reorderDrag);
    reorderDragRef.current = reorderDrag;

    const moveReference = (sourceId: string, targetId: string) => {
        if (!onReorder || sourceId === targetId) return;
        const sourceIndex = activeReferences.findIndex((reference) => reference.nodeId === sourceId);
        const targetIndex = activeReferences.findIndex((reference) => reference.nodeId === targetId);
        if (sourceIndex < 0 || targetIndex < 0) return;
        onReorder(
            referenceReorderPreviewIds(
                activeReferences.map((reference) => reference.nodeId),
                sourceIndex,
                targetIndex,
            ),
        );
    };

    const moveReferenceByOffset = (sourceId: string, offset: -1 | 1) => {
        const sourceIndex = activeReferences.findIndex((reference) => reference.nodeId === sourceId);
        const target = activeReferences[sourceIndex + offset];
        if (!target) return;
        moveReference(sourceId, target.nodeId);
    };

    const updateDragPosition = (clientX: number, clientY: number) => {
        const candidate = candidateRef.current;
        const track = trackRef.current;
        if (!candidate || !track) return;
        const deltaX = clientX - candidate.startX + (track.scrollLeft - candidate.startScrollLeft);
        const deltaY = Math.max(-10, Math.min(10, clientY - candidate.startY));
        const targetIndex = referenceReorderTargetIndex(candidate.sourceIndex, deltaX, candidate.step, activeReferences.length);
        setReorderDrag((current) => (current && !current.settling ? { ...current, deltaX, deltaY, targetIndex } : current));
    };

    const finishDrag = (commit: boolean) => {
        const drag = reorderDragRef.current;
        candidateRef.current = null;
        if (!drag || drag.settling) return;
        suppressClickRef.current = true;
        window.setTimeout(() => (suppressClickRef.current = false), 350);
        const targetIndex = commit ? drag.targetIndex : drag.sourceIndex;
        setReorderDrag({ ...drag, targetIndex, deltaX: (targetIndex - drag.sourceIndex) * drag.step, deltaY: 0, settling: true });
        settleTimerRef.current = window.setTimeout(() => {
            settleTimerRef.current = null;
            setReorderDrag(null);
            if (commit && targetIndex !== drag.sourceIndex) {
                onReorder?.(
                    referenceReorderPreviewIds(
                        activeReferences.map((reference) => reference.nodeId),
                        drag.sourceIndex,
                        targetIndex,
                    ),
                );
            }
        }, 180);
    };

    // 拖到横向滚动容器边缘时自动滚动，落点随滚动继续推进。
    useEffect(() => {
        if (!reorderDrag || reorderDrag.settling) return;
        let frame = 0;
        const tick = () => {
            const track = trackRef.current;
            const candidate = candidateRef.current;
            if (track && candidate) {
                const rect = track.getBoundingClientRect();
                const edge = 36;
                const clientX = lastClientXRef.current;
                const speed = clientX < rect.left + edge ? -Math.ceil((rect.left + edge - clientX) / 3) : clientX > rect.right - edge ? Math.ceil((clientX - (rect.right - edge)) / 3) : 0;
                if (speed) {
                    const before = track.scrollLeft;
                    track.scrollLeft += speed;
                    if (track.scrollLeft !== before) updateDragPosition(clientX, candidate.startY);
                }
            }
            frame = requestAnimationFrame(tick);
        };
        frame = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(frame);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [Boolean(reorderDrag), reorderDrag?.settling]);

    useEffect(() => {
        if (!reorderDrag) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") finishDrag(false);
        };
        window.addEventListener("keydown", onKeyDown, true);
        return () => window.removeEventListener("keydown", onKeyDown, true);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [Boolean(reorderDrag)]);

    useEffect(
        () => () => {
            if (settleTimerRef.current) window.clearTimeout(settleTimerRef.current);
        },
        [],
    );

    const handleChipPointerDown = (event: ReactPointerEvent<HTMLElement>, reference: CanvasResourceReference, index: number) => {
        if (!onReorder || reorderDrag || event.button !== 0) return;
        const target = event.target as HTMLElement;
        if (target.closest(".canvas-node-reference-remove")) return;
        // 触摸保留横向滚动，只从手柄拖；鼠标/笔从缩略图或标签拖均可。
        if (event.pointerType === "touch" && !target.closest(".canvas-node-reference-drag-handle")) return;
        const track = trackRef.current;
        const chip = event.currentTarget;
        if (!track) return;
        const chips = [...track.querySelectorAll<HTMLElement>("[data-reference-chip]")];
        const step = chips.length > 1 ? Math.abs(chips[1].getBoundingClientRect().left - chips[0].getBoundingClientRect().left) : chip.getBoundingClientRect().width + 8;
        candidateRef.current = { nodeId: reference.nodeId, sourceIndex: index, pointerId: event.pointerId, startX: event.clientX, startY: event.clientY, startScrollLeft: track.scrollLeft, step, chip };
        lastClientXRef.current = event.clientX;
    };

    const handleChipPointerMove = (event: ReactPointerEvent<HTMLElement>) => {
        const candidate = candidateRef.current;
        if (!candidate || candidate.pointerId !== event.pointerId) return;
        lastClientXRef.current = event.clientX;
        if (!reorderDragRef.current) {
            if (Math.hypot(event.clientX - candidate.startX, event.clientY - candidate.startY) < 6) return;
            candidate.chip.setPointerCapture(event.pointerId);
            setReorderDrag({ nodeId: candidate.nodeId, sourceIndex: candidate.sourceIndex, targetIndex: candidate.sourceIndex, deltaX: 0, deltaY: 0, step: candidate.step, settling: false });
        }
        event.preventDefault();
        updateDragPosition(event.clientX, event.clientY);
    };

    const handleChipPointerEnd = (event: ReactPointerEvent<HTMLElement>, commit: boolean) => {
        const candidate = candidateRef.current;
        if (!candidate || candidate.pointerId !== event.pointerId) return;
        if (reorderDragRef.current) finishDrag(commit);
        else candidateRef.current = null;
    };

    if (!activeReferences.length && !onPick) return null;
    const previewIds = reorderDrag
        ? referenceReorderPreviewIds(
              activeReferences.map((reference) => reference.nodeId),
              reorderDrag.sourceIndex,
              reorderDrag.targetIndex,
          )
        : null;

    return (
        <>
            <div className="canvas-node-composer-references" role="group" aria-label="已连接素材">
                <div ref={trackRef} className="canvas-node-composer-references-track thin-scrollbar" data-reordering={reorderDrag ? "true" : undefined}>
                    {activeReferences.map((reference, index) => {
                        const canPreview = Boolean(reference.previewUrl) && (reference.kind === "image" || reference.kind === "character" || reference.kind === "video");
                        const isDropTarget = dropTargetReferenceId === reference.id;
                        const isDraggedChip = reorderDrag?.nodeId === reference.nodeId;
                        const shift = reorderDrag && !isDraggedChip ? referenceReorderShift(index, reorderDrag.sourceIndex, reorderDrag.targetIndex) * reorderDrag.step : 0;
                        const displayIndex = previewIds ? previewIds.indexOf(reference.nodeId) : index;
                        return (
                            <span
                                key={reference.id}
                                className="canvas-node-reference-chip relative"
                                data-reference-chip="true"
                                data-reference-id={reference.id}
                                data-reference-node-id={reference.nodeId}
                                data-reference-label={reference.label}
                                data-reference-title={reference.title || reference.label}
                                data-target-node-id={targetNodeId}
                                data-dragging={isDraggedChip || undefined}
                                data-dimmed={reorderDrag && !isDraggedChip ? "true" : undefined}
                                data-reorder-settling={isDraggedChip && reorderDrag?.settling ? "true" : undefined}
                                style={reorderDrag ? { transform: isDraggedChip ? `translate(${reorderDrag.deltaX}px, ${reorderDrag.deltaY}px) scale(1.04)` : shift ? `translateX(${shift}px)` : undefined } : undefined}
                                onPointerDown={(event) => handleChipPointerDown(event, reference, index)}
                                onPointerMove={handleChipPointerMove}
                                onPointerUp={(event) => handleChipPointerEnd(event, true)}
                                onPointerCancel={(event) => handleChipPointerEnd(event, false)}
                                onClickCapture={(event) => {
                                    if (!suppressClickRef.current) return;
                                    event.preventDefault();
                                    event.stopPropagation();
                                }}
                                onDragStart={(event) => event.preventDefault()}
                                data-drop-target={isDropTarget ? "true" : undefined}
                                onDragOver={(event) => {
                                    const hasImageNode = event.dataTransfer.types.includes("application/x-canvas-image-node-id");
                                    const hasFiles = event.dataTransfer.types.includes("Files");
                                    if (hasImageNode || hasFiles) {
                                        event.preventDefault();
                                        event.stopPropagation();
                                        event.dataTransfer.dropEffect = "copy";
                                        if (dropTargetReferenceId !== reference.id) {
                                            setDropTargetReferenceId(reference.id);
                                        }
                                    }
                                }}
                                onDragLeave={(event) => {
                                    if (!event.currentTarget.contains(event.relatedTarget as Node)) {
                                        if (dropTargetReferenceId === reference.id) {
                                            setDropTargetReferenceId(null);
                                        }
                                    }
                                }}
                                onDrop={(event) => {
                                    if (dropTargetReferenceId === reference.id) {
                                        setDropTargetReferenceId(null);
                                    }
                                    const sourceNodeId = event.dataTransfer.getData("application/x-canvas-image-node-id");
                                    if (sourceNodeId && sourceNodeId !== reference.nodeId && onReplaceReference) {
                                        event.preventDefault();
                                        event.stopPropagation();
                                        onReplaceReference(reference, sourceNodeId);
                                        return;
                                    }
                                    const files = Array.from(event.dataTransfer.files).filter((f) => f.type.startsWith("image/"));
                                    if (files.length && onReplaceReferenceFiles) {
                                        event.preventDefault();
                                        event.stopPropagation();
                                        onReplaceReferenceFiles(reference, files);
                                        return;
                                    }
                                }}
                            >
                                {onReorder ? (
                                    <button
                                        type="button"
                                        className="canvas-node-reference-drag-handle"
                                        title={`拖动调整 ${reference.label} 的顺序`}
                                        aria-label={`调整 ${reference.label} 的顺序；使用左右方向键也可移动`}
                                        onKeyDown={(event) => {
                                            if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
                                            event.preventDefault();
                                            moveReferenceByOffset(reference.nodeId, event.key === "ArrowLeft" ? -1 : 1);
                                        }}
                                    >
                                        <GripVertical className="size-3" />
                                    </button>
                                ) : null}
                                <span className="canvas-node-reference-order" aria-hidden>
                                    {displayIndex + 1}
                                </span>
                                <button
                                    type="button"
                                    className="canvas-node-reference-preview"
                                    style={{ background: theme.toolbar.itemHover, color: theme.node.text, outlineColor: theme.node.activeStroke }}
                                    title={canPreview ? `预览 ${reference.title}` : `插入 @${reference.label}`}
                                    aria-label={canPreview ? `预览 ${reference.title}` : `插入 @${reference.label}`}
                                    onClick={() => (canPreview ? setImagePreview(reference) : onInsert(reference))}
                                >
                                    <ReferenceThumbnail reference={reference} />
                                    {canPreview ? (
                                        <span className="canvas-node-reference-preview-hint" aria-hidden="true">
                                            <Maximize2 className="size-3" />
                                        </span>
                                    ) : null}
                                </button>
                                <button type="button" className="canvas-node-reference-label" aria-label={`插入 @${reference.label}`} title={`插入 @${reference.label}`} onClick={() => onInsert(reference)}>
                                    <span className="opacity-55">@</span>
                                    <span className="truncate">
                                        {reference.pendingGeneration
                                            ? `${reference.displayLabel || reference.title || reference.label} · ${reference.generationState === "generating" ? "生成中" : "未生成"}`
                                            : reference.displayLabel || reference.title || reference.label}
                                    </span>
                                </button>
                                {onRemove ? (
                                    <button
                                        type="button"
                                        className="canvas-node-reference-remove"
                                        style={{ background: theme.toolbar.panel, borderColor: theme.node.stroke, color: theme.node.text }}
                                        title="移除参考并删除连接"
                                        aria-label={`移除参考 ${reference.label}`}
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            onRemove(reference);
                                        }}
                                        onPointerDown={(event) => event.stopPropagation()}
                                    >
                                        <X className="size-3" />
                                    </button>
                                ) : null}
                            </span>
                        );
                    })}
                    {onPick ? (
                        <button type="button" className="canvas-node-reference-add" aria-label={t("canvasB.mention.searchLabel")} title={t("canvasB.mention.searchLabel")} onMouseDown={(event) => event.preventDefault()} onClick={onPick}>
                            <Plus aria-hidden />
                        </button>
                    ) : null}
                </div>
            </div>
            {imagePreview?.previewUrl ? (
                <AntImage
                    src={imagePreview.previewUrl}
                    alt={imagePreview.title || imagePreview.label}
                    style={{ display: "none" }}
                    preview={{
                        src: canvasReferenceOriginalUrl(imagePreview),
                        open: true,
                        movable: true,
                        minScale: 0.5,
                        maxScale: 12,
                        scaleStep: 0.25,
                        onOpenChange: (open) => !open && setImagePreview(null),
                    }}
                />
            ) : null}
        </>
    );
}

export function ReferenceThumbnail({ reference }: { reference: CanvasResourceReference }) {
    if (reference.pendingGeneration && !reference.previewUrl)
        return (
            <span className="grid size-full place-items-center bg-black/10 text-[10px] text-current dark:bg-white/10" data-pending-generation-reference>
                {reference.generationState === "generating" ? "生成中" : "未生成"}
            </span>
        );
    const { previewUrl, kind } = reference;
    if (previewUrl && (kind === "image" || kind === "video" || kind === "character")) {
        const fit = kind === "character" ? "bg-black/5 object-contain" : kind === "video" ? "bg-black object-cover" : "object-cover";
        return <img src={previewUrl} alt="" draggable={false} className={`size-full ${fit}`} loading="lazy" decoding="async" onError={() => reportResourcePreviewFailure(previewUrl)} />;
    }

    const Icon = reference.sourceType === CanvasNodeType.Drawing ? Pencil : reference.kind === "character" ? UserRound : reference.kind === "audio" ? Music2 : reference.kind === "video" ? Video : reference.kind === "image" ? ImageIcon : FileText;
    return (
        <span className="grid size-full place-items-center bg-black/10 text-current dark:bg-white/10">
            <Icon className="size-3.5 opacity-75" />
        </span>
    );
}
