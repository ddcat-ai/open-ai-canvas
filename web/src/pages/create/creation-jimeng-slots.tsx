import { useState, type DragEvent, type ReactNode } from "react";
import { Popover } from "antd";
import { ArrowLeftRight, Check, ChevronDown, FileAudio, FileText, Film, Image as ImageIcon, Layers, MessageSquareText, Orbit, Plus, Trash2, X } from "lucide-react";

import { CachedResourceImage } from "@/components/cached-resource-image";
import { Tooltip } from "@/components/ui/base/tooltip";
import { resolveResourceUrl } from "@/services/api/resources";
import { workspaceTeamId } from "@/lib/workspace-routes";
import { creationAttachmentKind, type CreationAttachment } from "./creation-assets";
import type { CreationMode } from "./creation-types";

export type VideoReferenceSubMode = "all" | "frames";
export type ReferenceSlotTarget = "first" | "last" | "any";

function SlotThumbnail({ item }: { item: CreationAttachment }) {
    const kind = creationAttachmentKind(item);
    if (kind === "audio") return <FileAudio className="size-5 opacity-70" />;
    if (kind === "file") return <FileText className="size-5 opacity-70" />;
    const src = kind === "image" ? resolveResourceUrl(item.storageKey, item.previewUrl) : item.previewUrl || "";
    if (src) {
        return (
            <CachedResourceImage
                storageKey={kind === "image" ? item.storageKey : undefined}
                src={src}
                alt={item.name}
                loading="lazy"
                decoding="async"
                className="creation-jimeng-slot-img"
                fallback={kind === "video" ? <Film className="size-5 opacity-70" /> : <ImageIcon className="size-5 opacity-60" />}
            />
        );
    }
    if (kind === "video") return <Film className="size-5 opacity-70" />;
    return <ImageIcon className="size-5 opacity-70" />;
}

function attachmentShortTag(item: CreationAttachment, counts: { image: number; video: number; audio: number; file: number }) {
    const kind = creationAttachmentKind(item);
    counts[kind] += 1;
    if (kind === "image") return `图${counts.image}`;
    if (kind === "video") return `视${counts.video}`;
    if (kind === "audio") return `音${counts.audio}`;
    return `文${counts.file}`;
}

export function CreationReferenceSlotZone({
    mode,
    videoRefMode,
    attachments,
    canAddMore,
    disabled,
    disabledReason,
    onOpenLibrary,
    onRemoveAttachment,
    onClearAttachments,
    onSwapFrames,
    onDropSlotFiles,
    onPreviewAttachment,
}: {
    mode: CreationMode;
    videoRefMode: VideoReferenceSubMode;
    attachments: CreationAttachment[];
    canAddMore: boolean;
    disabled: boolean;
    disabledReason?: string;
    onOpenLibrary: (slot?: ReferenceSlotTarget) => void;
    onRemoveAttachment: (id: string) => void;
    onClearAttachments?: () => void;
    onSwapFrames: () => void;
    onDropSlotFiles?: (slot: ReferenceSlotTarget, files: File[]) => void;
    onPreviewAttachment?: (type: "image" | "video", url: string, storageKey?: string) => void;
}) {
    const [dragSlot, setDragSlot] = useState<ReferenceSlotTarget | null>(null);
    const [stackOpen, setStackOpen] = useState(false);
    const [stackFilter, setStackFilter] = useState<"all" | "image" | "video" | "audio" | "file">("all");

    const imageAttachments = attachments.filter((item) => creationAttachmentKind(item) === "image");

    const bindSlotDrop = (slot: ReferenceSlotTarget) => ({
        onDragOver: (event: DragEvent<HTMLDivElement>) => {
            if (disabled || !event.dataTransfer?.types?.includes("Files")) return;
            event.preventDefault();
            event.stopPropagation();
            event.dataTransfer.dropEffect = "copy";
            if (dragSlot !== slot) setDragSlot(slot);
        },
        onDragLeave: (event: DragEvent<HTMLDivElement>) => {
            if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) {
                setDragSlot((current) => (current === slot ? null : current));
            }
        },
        onDrop: (event: DragEvent<HTMLDivElement>) => {
            setDragSlot(null);
            const files = Array.from(event.dataTransfer?.files || []).filter((file) => file.type.startsWith("image/"));
            if (!files.length || disabled || !onDropSlotFiles) return;
            event.preventDefault();
            event.stopPropagation();
            onDropSlotFiles(slot, files);
        },
    });

    if (mode === "video" && videoRefMode === "frames") {
        const firstFrame = imageAttachments[0];
        const lastFrame = imageAttachments[1];
        const canSwap = Boolean(firstFrame && lastFrame) && !disabled;
        const firstDisabled = disabled || Boolean(disabledReason && !firstFrame);
        const lastDisabled = disabled || Boolean(disabledReason && !lastFrame);
        return (
            <div className="creation-jimeng-frames" role="group" aria-label="视频首尾帧参考">
                <div className={`creation-jimeng-slot is-first${firstFrame ? " has-media" : ""}${dragSlot === "first" ? " is-drag-over" : ""}`} {...bindSlotDrop("first")}>
                    <button
                        type="button"
                        className="creation-jimeng-slot-trigger"
                        disabled={firstDisabled}
                        onClick={() => onOpenLibrary("first")}
                        aria-label={firstFrame ? `首帧：${firstFrame.name}，点击替换` : "添加首帧参考图"}
                        title={disabledReason || (firstFrame ? `首帧：${firstFrame.name}（点击或拖图替换）` : "点击添加首帧参考图（支持拖拽上传）")}
                    >
                        {firstFrame ? (
                            <>
                                <SlotThumbnail item={firstFrame} />
                                <span className="creation-jimeng-slot-tag">首帧</span>
                            </>
                        ) : (
                            <>
                                <Plus className="creation-jimeng-slot-plus" aria-hidden="true" />
                                <span className="creation-jimeng-slot-label">首帧</span>
                            </>
                        )}
                    </button>
                    {firstFrame ? (
                        <button
                            type="button"
                            className="creation-jimeng-slot-remove"
                            disabled={disabled}
                            aria-label="移除首帧"
                            onClick={(event) => {
                                event.stopPropagation();
                                onRemoveAttachment(firstFrame.id);
                            }}
                        >
                            <X aria-hidden="true" />
                        </button>
                    ) : null}
                </div>

                <Tooltip title={canSwap ? "互换首尾帧" : "添加首帧和尾帧后可互换"}>
                    <button type="button" className="creation-jimeng-swap" disabled={!canSwap} onClick={onSwapFrames} aria-label="互换首尾帧">
                        <ArrowLeftRight aria-hidden="true" />
                    </button>
                </Tooltip>

                <div className={`creation-jimeng-slot is-last${lastFrame ? " has-media" : ""}${dragSlot === "last" ? " is-drag-over" : ""}`} {...bindSlotDrop("last")}>
                    <button
                        type="button"
                        className="creation-jimeng-slot-trigger"
                        disabled={lastDisabled}
                        onClick={() => onOpenLibrary("last")}
                        aria-label={lastFrame ? `尾帧：${lastFrame.name}，点击替换` : "添加尾帧参考图"}
                        title={disabledReason || (lastFrame ? `尾帧：${lastFrame.name}（点击或拖图替换）` : "点击添加尾帧参考图（支持拖拽上传）")}
                    >
                        {lastFrame ? (
                            <>
                                <SlotThumbnail item={lastFrame} />
                                <span className="creation-jimeng-slot-tag">尾帧</span>
                            </>
                        ) : (
                            <>
                                <Plus className="creation-jimeng-slot-plus" aria-hidden="true" />
                                <span className="creation-jimeng-slot-label">尾帧</span>
                            </>
                        )}
                    </button>
                    {lastFrame ? (
                        <button
                            type="button"
                            className="creation-jimeng-slot-remove"
                            disabled={disabled}
                            aria-label="移除尾帧"
                            onClick={(event) => {
                                event.stopPropagation();
                                onRemoveAttachment(lastFrame.id);
                            }}
                        >
                            <X aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
            </div>
        );
    }

    // 即梦风格：左侧始终保持单个紧凑叠卡槽位（绝不撑宽挤压输入框）；
    // 0 个素材时点击直接打开素材库；1+ 个素材时展示首图叠卡 + 数量角标，点开弹出紧凑网格浮层管理任意数量素材。
    const slotLabel = mode === "image" ? "参考图" : "参考";
    const triggerDisabled = disabled || Boolean(disabledReason) || (!attachments.length && !canAddMore);
    const primary = attachments[0];
    const hasMultiple = attachments.length > 1;
    const tagCounts = { image: 0, video: 0, audio: 0, file: 0 };
    const taggedAttachments = attachments.map((item) => ({
        item,
        kind: creationAttachmentKind(item),
        tag: attachmentShortTag(item, tagCounts),
    }));
    const stackCategories: Array<{ key: "all" | "image" | "video" | "audio" | "file"; label: string; count: number }> = [
        { key: "all", label: "全部", count: attachments.length },
        { key: "image", label: "图片", count: tagCounts.image },
        { key: "video", label: "视频", count: tagCounts.video },
        { key: "audio", label: "音频", count: tagCounts.audio },
        { key: "file", label: "文本", count: tagCounts.file },
    ];
    const filteredStackItems = stackFilter === "all" ? taggedAttachments : taggedAttachments.filter((entry) => entry.kind === stackFilter);

    if (!primary) {
        return (
            <div className="creation-jimeng-slot-wrap">
                <div className={`creation-jimeng-slot is-single${dragSlot === "any" ? " is-drag-over" : ""}`} {...bindSlotDrop("any")}>
                    <button
                        type="button"
                        className="creation-jimeng-slot-trigger"
                        disabled={triggerDisabled}
                        onClick={() => onOpenLibrary("any")}
                        aria-label={`添加${slotLabel}`}
                        title={disabledReason || `点击添加${slotLabel}（支持拖拽上传）`}
                    >
                        <Plus className="creation-jimeng-slot-plus" aria-hidden="true" />
                        <span className="creation-jimeng-slot-label">{slotLabel}</span>
                    </button>
                </div>
            </div>
        );
    }

    const popoverContent = (
        <div className="creation-jm-stack-popover" role="dialog" aria-label={`已选参考素材（${attachments.length} 个）`}>
            <div className="creation-jm-stack-head">
                <strong>参考素材（{attachments.length}）</strong>
                <div className="creation-jm-stack-actions">
                    <button
                        type="button"
                        className="creation-jm-stack-add"
                        disabled={disabled}
                        onClick={() => {
                            setStackOpen(false);
                            onOpenLibrary("any");
                        }}
                    >
                        <Plus className="size-3.5" aria-hidden="true" />
                        <span>添加</span>
                    </button>
                    {onClearAttachments ? (
                        <button
                            type="button"
                            className="creation-jm-stack-clear"
                            disabled={disabled}
                            onClick={() => {
                                setStackOpen(false);
                                onClearAttachments();
                            }}
                        >
                            <Trash2 className="size-3.5" aria-hidden="true" />
                            <span>清空</span>
                        </button>
                    ) : null}
                </div>
            </div>
            <div className="creation-jm-stack-body">
                <aside className="creation-jm-stack-sidebar" role="tablist" aria-label="按素材类型筛选">
                    {stackCategories.map((cat) => {
                        const active = stackFilter === cat.key;
                        return (
                            <button
                                key={cat.key}
                                type="button"
                                role="tab"
                                aria-selected={active}
                                className={`creation-jm-stack-tab${active ? " is-active" : ""}`}
                                onClick={() => setStackFilter(cat.key)}
                            >
                                <span>{cat.label}</span>
                                <small>{cat.count}</small>
                            </button>
                        );
                    })}
                </aside>
                <div className="creation-jm-stack-grid creation-scrollbar" role="list">
                    {filteredStackItems.length ? (
                        filteredStackItems.map(({ item, kind, tag }) => {
                            const previewable = kind === "image" || kind === "video";
                            const url = kind === "image" ? resolveResourceUrl(item.storageKey, item.previewUrl) : item.previewUrl || item.url || "";
                            return (
                                <div key={item.id} role="listitem" className="creation-jm-stack-item">
                                    <button
                                        type="button"
                                        className="creation-jm-stack-thumb"
                                        disabled={disabled}
                                        onClick={() => {
                                            if (previewable && url && onPreviewAttachment) {
                                                setStackOpen(false);
                                                onPreviewAttachment(kind, url, item.storageKey);
                                            }
                                        }}
                                        title={item.name}
                                    >
                                        <SlotThumbnail item={item} />
                                        <span className="creation-jimeng-slot-tag">{tag}</span>
                                    </button>
                                    <button
                                        type="button"
                                        className="creation-jimeng-slot-remove"
                                        disabled={disabled}
                                        aria-label={`移除 ${item.name}`}
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            onRemoveAttachment(item.id);
                                            if (attachments.length <= 1) setStackOpen(false);
                                        }}
                                    >
                                        <X aria-hidden="true" />
                                    </button>
                                </div>
                            );
                        })
                    ) : (
                        <div className="creation-jm-stack-empty">该分类暂无素材</div>
                    )}
                </div>
            </div>
        </div>
    );

    return (
        <div className="creation-jimeng-slot-wrap">
            <Popover
                open={stackOpen}
                onOpenChange={setStackOpen}
                trigger="click"
                placement="topLeft"
                arrow={false}
                classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
                content={popoverContent}
            >
                <div className={`creation-jimeng-slot is-single has-media${hasMultiple ? " is-stacked" : ""}${dragSlot === "any" ? " is-drag-over" : ""}`} {...bindSlotDrop("any")}>
                    <button
                        type="button"
                        className="creation-jimeng-slot-trigger"
                        disabled={disabled}
                        aria-label={`已选 ${attachments.length} 个${slotLabel}，点击管理或继续添加`}
                        title={`已选 ${attachments.length} 个${slotLabel}，点击查看全部或继续添加`}
                        aria-expanded={stackOpen}
                    >
                        <SlotThumbnail item={primary} />
                        {hasMultiple ? <span className="creation-jimeng-slot-count">{attachments.length}</span> : null}
                        <span className="creation-jimeng-slot-tag">{hasMultiple ? `${attachments.length} 个素材` : "图1"}</span>
                    </button>
                    {!hasMultiple ? (
                        <button
                            type="button"
                            className="creation-jimeng-slot-remove"
                            disabled={disabled}
                            aria-label={`移除 ${primary.name}`}
                            onClick={(event) => {
                                event.stopPropagation();
                                setStackOpen(false);
                                onRemoveAttachment(primary.id);
                            }}
                        >
                            <X aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
            </Popover>
        </div>
    );
}

type ModeOption = {
    key: CreationMode | "agent";
    label: string;
    shortLabel: string;
    description: string;
    icon: ReactNode;
};

const MODE_OPTIONS: ModeOption[] = [
    { key: "video", label: "视频生成", shortLabel: "视频", description: "图生视频、全能参考与首尾帧运镜", icon: <Film className="size-4" /> },
    { key: "image", label: "图片生成", shortLabel: "图片", description: "文生图、参考图生图与多尺寸出图", icon: <ImageIcon className="size-4" /> },
    { key: "text", label: "文本对话", shortLabel: "对话", description: "大模型流式对话、脚本撰写与技能辅助", icon: <MessageSquareText className="size-4" /> },
    { key: "agent", label: "Agent 模式", shortLabel: "Agent", description: "自主规划任务、调用工具与画布协同", icon: <Orbit className="size-4" /> },
];

export function CreationModeDropdown({
    mode,
    disabled,
    onModeChange,
    onAgentSelect,
}: {
    mode: CreationMode | "agent";
    disabled?: boolean;
    onModeChange: (mode: CreationMode) => void;
    onAgentSelect?: () => void;
}) {
    const [open, setOpen] = useState(false);
    const options = workspaceTeamId
        ? MODE_OPTIONS.filter((item) => item.key === "text")
        : onAgentSelect || mode === "agent"
          ? MODE_OPTIONS
          : MODE_OPTIONS.filter((item) => item.key !== "agent");
    const current = options.find((item) => item.key === mode) || options[0];

    if (options.length <= 1) return null;

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topLeft"
            arrow={false}
            classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={
                <div className="creation-jimeng-mode-menu" role="menu" aria-label="选择创作模式">
                    {options.map((option) => {
                        const active = option.key === mode;
                        return (
                            <button
                                key={option.key}
                                type="button"
                                role="menuitemradio"
                                aria-checked={active}
                                className={`creation-jimeng-mode-option${active ? " is-active" : ""}`}
                                onClick={() => {
                                    setOpen(false);
                                    if (option.key === "agent") onAgentSelect?.();
                                    else onModeChange(option.key);
                                }}
                            >
                                <span className="creation-jimeng-mode-option-icon">{option.icon}</span>
                                <span className="creation-jimeng-mode-option-body">
                                    <strong>{option.label}</strong>
                                    <small>{option.description}</small>
                                </span>
                                {active ? <Check className="size-3.5 shrink-0" aria-hidden="true" /> : null}
                            </button>
                        );
                    })}
                </div>
            }
        >
            <button
                type="button"
                className="creation-chat-control creation-jimeng-mode-pill"
                disabled={disabled}
                aria-label={`当前模式：${current.label}，点击切换创作模式`}
                aria-expanded={open}
            >
                {current.icon}
                <span>{current.shortLabel}</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}

export function VideoReferenceModePicker({
    value,
    disabled,
    onChange,
}: {
    value: VideoReferenceSubMode;
    disabled?: boolean;
    onChange: (next: VideoReferenceSubMode) => void;
}) {
    const [open, setOpen] = useState(false);
    const items: Array<{ key: VideoReferenceSubMode; label: string; description: string }> = [
        { key: "all", label: "全能参考", description: "自由混合图片、视频、音频作为参考素材" },
        { key: "frames", label: "首尾帧", description: "上传首帧与尾帧图片，控制起止画面过渡" },
    ];
    const activeLabel = items.find((item) => item.key === value)?.label || "全能参考";

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topLeft"
            arrow={false}
            classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
            content={
                <div className="creation-jimeng-mode-menu" role="menu" aria-label="选择视频参考方式">
                    {items.map((item) => {
                        const active = item.key === value;
                        return (
                            <button
                                key={item.key}
                                type="button"
                                role="menuitemradio"
                                aria-checked={active}
                                className={`creation-jimeng-mode-option${active ? " is-active" : ""}`}
                                onClick={() => {
                                    setOpen(false);
                                    onChange(item.key);
                                }}
                            >
                                <span className="creation-jimeng-mode-option-body">
                                    <strong>{item.label}</strong>
                                    <small>{item.description}</small>
                                </span>
                                {active ? <Check className="size-3.5 shrink-0" aria-hidden="true" /> : null}
                            </button>
                        );
                    })}
                </div>
            }
        >
            <button type="button" className="creation-chat-control" disabled={disabled} aria-label={`视频参考方式：${activeLabel}`} aria-expanded={open}>
                <Layers className="size-3.5" aria-hidden="true" />
                <span>{activeLabel}</span>
                <ChevronDown className={open ? "is-open" : ""} />
            </button>
        </Popover>
    );
}
