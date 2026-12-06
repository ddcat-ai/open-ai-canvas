import {
    AudioLines,
    Captions,
    CircleCheckBig,
    Clapperboard,
    Download,
    FolderPlus,
    History,
    Images,
    Image as ImageIcon,
    Info,
    LoaderCircle,
    Lock,
    Maximize2,
    MessageSquare,
    Minus,
    MonitorUp,
    Music2,
    Plus,
    RefreshCw,
    RotateCcw,
    RotateCw,
    Scissors,
    Settings2,
    Trash2,
    Unlock,
    Upload,
    UserRound,
    Video,
    ImageUpscale,
    Layers,
} from "lucide-react";

import { translate } from "@/i18n";
import { CONTENT_MODERATION_ERROR_CODE, isContentModerationError } from "@/lib/generation-error";
import { registerToolbarTools, type ToolContext, type ToolDefinition } from "@/lib/canvas/tool-registry";
import { CanvasNodeType } from "@/types/canvas";
import { isCanvasImageSourceNode } from "@/lib/canvas/canvas-image-source";
import { canRotateCanvasImage, currentImageRotation } from "@/lib/canvas/canvas-image-rotation";
import { hasMediaVersionHistory, listMediaVersions } from "@/lib/canvas/canvas-media-versions";
import { canRemakeCanvasVideo } from "@/lib/canvas/canvas-video-regeneration";
import { isCanvasNodeGenerating } from "@/lib/canvas/canvas-node-task-state";

// 节点状态判定辅助函数——从 ToolContext 派生
function isImage(ctx: ToolContext) {
    return ctx.node?.type === CanvasNodeType.Image;
}
function isVideo(ctx: ToolContext) {
    return ctx.node?.type === CanvasNodeType.Video;
}
function isAudio(ctx: ToolContext) {
    return ctx.node?.type === CanvasNodeType.Audio;
}
function isText(ctx: ToolContext) {
    return ctx.node?.type === CanvasNodeType.Text;
}
function isConfig(ctx: ToolContext) {
    return ctx.node?.type === CanvasNodeType.Config;
}
function hasMediaPayload(ctx: ToolContext) {
    return Boolean(ctx.nodeMetadata?.content || ctx.nodeMetadata?.storageKey || ctx.nodeMetadata?.previewContent);
}
function hasImage(ctx: ToolContext) {
    return isImage(ctx) && hasMediaPayload(ctx);
}
function hasVideo(ctx: ToolContext) {
    return isVideo(ctx) && hasMediaPayload(ctx);
}
function hasAudio(ctx: ToolContext) {
    return isAudio(ctx) && Boolean(ctx.nodeMetadata?.content || ctx.nodeMetadata?.storageKey);
}
function isCharacterReference(ctx: ToolContext) {
    return isText(ctx) && ctx.nodeMetadata?.workflowKind === "character" && Boolean(ctx.nodeMetadata?.characterAssetId);
}
function isEditableText(ctx: ToolContext) {
    return isText(ctx) && !isCharacterReference(ctx);
}
function canOpenDialog(ctx: ToolContext) {
    return isEditableText(ctx) || (isImage(ctx) && !isCanvasImageSourceNode(ctx.node)) || isVideo(ctx);
}
function simpleMode(ctx: ToolContext) {
    return ctx.workspaceMode === "simple";
}
function isImageBatchRoot(ctx: ToolContext) {
    return isImage(ctx) && Boolean(ctx.nodeMetadata?.isBatchRoot && ctx.nodeMetadata.batchChildIds?.length);
}
function canRetry(ctx: ToolContext) {
    if (ctx.nodeMetadata?.fileUpload) return false;
    const requiresPromptChange = ctx.nodeMetadata?.generationErrorCode === CONTENT_MODERATION_ERROR_CODE || isContentModerationError(ctx.nodeMetadata?.errorDetails);
    const batchHasFailures = isImageBatchRoot(ctx) && (ctx.nodeMetadata?.batchFailedCount || (ctx.nodeMetadata?.status === "error" ? 1 : 0)) > 0;
    return (ctx.nodeMetadata?.status === "error" || (batchHasFailures && ctx.nodeMetadata?.status !== "loading")) && !requiresPromptChange;
}

export const nodeHoverToolbarTools: ToolDefinition[] = [
    {
        id: "createEditCopy",
        toolbar: "node-hover",
        category: "node-state",
        label: "创建编辑副本",
        displayLabel: "创建编辑副本",
        icon: <Images className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 195,
        nodeToolbar: { group: "process", order: 5, section: "编辑副本", description: "保留原图，连线复制后在副本上调整" },
        applicable: (ctx) => hasImage(ctx) && !ctx.nodeMetadata?.imageLayerGroup && !ctx.nodeMetadata?.imageLayer && !ctx.nodeMetadata?.layerExtraction,
        disabled: (ctx) => Boolean(ctx.nodeMetadata?.fileUpload) || !ctx.handlers.onNodeCreateEditCopy,
        run: (ctx) => ctx.handlers.onNodeCreateEditCopy?.(ctx.node!),
    },
    ...(
        [
            { id: "rotateClockwise", label: "向右转 90°", direction: 1, icon: <RotateCw className="size-3.5" /> },
            { id: "rotateCounterclockwise", label: "向左转 90°", direction: -1, icon: <RotateCcw className="size-3.5" /> },
            { id: "restoreImageOrientation", label: "恢复原方向", direction: 0, icon: <RefreshCw className="size-3.5" /> },
        ] as const
    ).map((rotation, index): ToolDefinition => ({
        id: rotation.id,
        toolbar: "node-hover",
        category: "node-state",
        label: rotation.label,
        displayLabel: rotation.label,
        icon: rotation.icon,
        defaultVisible: true,
        defaultOrder: 200 + index,
        nodeToolbar: { group: (ctx) => (ctx.nodeMetadata?.imageEditSourceNodeId && rotation.direction !== 0 ? "primary" : "process"), order: 25 + index, section: "方向校正", description: "首次创建编辑副本，之后在副本上继续调整" },
        applicable: (ctx) => hasImage(ctx) && !ctx.nodeMetadata?.imageLayerGroup && !ctx.nodeMetadata?.imageLayer && !ctx.nodeMetadata?.layerExtraction,
        disabled: (ctx) => !ctx.node || !canRotateCanvasImage(ctx.node) || Boolean(ctx.rotatingImage) || !ctx.handlers.onNodeRotateImage || (rotation.direction === 0 && !currentImageRotation(ctx.node)?.quarterTurns),
        run: (ctx) => ctx.handlers.onNodeRotateImage?.(ctx.node!, rotation.direction),
    })),
    {
        id: "separateAudio",
        toolbar: "node-hover",
        category: "node-state",
        label: "在本机分离人声和伴奏，保留原音频",
        displayLabel: "人声 / 伴奏",
        icon: <AudioLines className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 41,
        nodeToolbar: { group: "process", order: 10, section: "音频处理", description: "本机分离，另存为新的音频节点" },
        applicable: (ctx) => hasAudio(ctx) && Boolean(ctx.handlers.onNodeSeparateAudio),
        disabled: (ctx) => Boolean(ctx.nodeMetadata?.locked || ctx.nodeMetadata?.fileUpload || ctx.nodeMetadata?.status === "loading"),
        run: (ctx) => ctx.handlers.onNodeSeparateAudio?.(ctx.node!),
    },
    // 基础工具组
    {
        id: "info",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (isCharacterReference(ctx) ? "查看角色详情" : "查看节点信息"),
        displayLabel: (ctx) => (isCharacterReference(ctx) ? "角色详情" : "节点信息"),
        icon: (ctx) => (isCharacterReference(ctx) ? <UserRound className="size-3.5" /> : <Info className="size-3.5" />),
        defaultVisible: true,
        defaultOrder: 10,
        nodeToolbar: {
            group: (ctx) => (isCharacterReference(ctx) || (!isImage(ctx) && !isVideo(ctx) && !isAudio(ctx) && !isEditableText(ctx) && !isConfig(ctx)) ? "primary" : "more"),
            order: 10,
            section: "节点管理",
            description: "查看节点尺寸、位置与生成记录",
        },
        run: (ctx) => ctx.handlers.onNodeInfo(ctx.node!),
    },
    {
        id: "delete",
        toolbar: "node-hover",
        category: "node-state",
        label: "移除节点",
        displayLabel: "移除节点",
        icon: <Trash2 className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 20,
        nodeToolbar: { group: "more", order: 1000, section: "危险操作", description: "从当前画布移除这个节点及其连线" },
        danger: true,
        run: (ctx) => ctx.handlers.onNodeDelete(ctx.node!),
    },
    // 节点操作工具组——通过 applicable 谓词实现上下文感知
    {
        id: "retry",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (isImageBatchRoot(ctx) ? "重试批次中的失败图片" : "重新生成"),
        displayLabel: (ctx) => (isImageBatchRoot(ctx) ? "重试失败项" : "重试"),
        icon: <RefreshCw className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 30,
        nodeToolbar: { group: "primary", order: 5 },
        applicable: canRetry,
        run: (ctx) => ctx.handlers.onNodeRetry(ctx.node!),
    },
    {
        id: "extractFrames",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (ctx.extractingVideoFrames ? "正在截取视频画面" : "截取一个或多个视频画面"),
        displayLabel: (ctx) => (ctx.extractingVideoFrames ? "提取中" : "提取画面"),
        icon: (ctx) => (ctx.extractingVideoFrames ? <LoaderCircle className="size-3.5 animate-spin" /> : <Images className="size-3.5" />),
        defaultVisible: true,
        defaultOrder: 40,
        nodeToolbar: { group: "process", order: 10, section: "提取素材", description: "选取画面，保存为图片节点" },
        applicable: (ctx) => hasVideo(ctx) && !simpleMode(ctx),
        disabled: (ctx) => ctx.extractingVideoFrames,
        run: (ctx) => ctx.handlers.onNodeExtractVideoFrames(ctx.node!),
    },
    {
        id: "extractAudio",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (ctx.extractingAudio ? "正在提取音频" : "提取视频声音为 MP3，保留原视频声音"),
        displayLabel: (ctx) => (ctx.extractingAudio ? "提取中" : "提取音频"),
        icon: (ctx) => (ctx.extractingAudio ? <LoaderCircle className="size-3.5 animate-spin" /> : <AudioLines className="size-3.5" />),
        defaultVisible: true,
        defaultOrder: 42,
        nodeToolbar: { group: "process", order: 20, section: "提取素材", description: "生成音频节点，保留原视频声音" },
        applicable: (ctx) => hasVideo(ctx) && !simpleMode(ctx),
        disabled: (ctx) => ctx.extractingAudio || ctx.trimmingVideo,
        run: (ctx) => ctx.handlers.onNodeExtractAudioFromVideo(ctx.node!),
    },
    {
        id: "upgradeVideoDraft",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (ctx.nodeMetadata?.videoDraftError ? "重试生成成片" : "生成成片"),
        icon: <MonitorUp className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 8,
        nodeToolbar: { group: "primary", order: 4, description: "使用当前样片生成成片" },
        applicable: (ctx) => hasVideo(ctx) && ctx.nodeMetadata?.videoDraftStage === "draft_ready" && Boolean(ctx.nodeMetadata.videoDraftSourceTaskId?.trim() && ctx.handlers.onNodeUpgradeVideoDraft),
        disabled: (ctx) => Boolean(ctx.nodeMetadata?.locked) || isCanvasNodeGenerating(ctx.node),
        run: (ctx) => ctx.handlers.onNodeUpgradeVideoDraft?.(ctx.node!),
    },
    {
        id: "remakeVideo",
        toolbar: "node-hover",
        category: "node-state",
        label: "用参考图片复刻原视频的动作与运镜",
        displayLabel: "视频复刻",
        icon: <Clapperboard className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 43,
        nodeToolbar: { group: "primary", order: 9, description: "连接原视频和参考图片，创建复刻草稿" },
        applicable: (ctx) => !simpleMode(ctx) && Boolean(ctx.handlers.onNodeRemakeVideo) && canRemakeCanvasVideo(ctx.node),
        run: (ctx) => ctx.handlers.onNodeRemakeVideo?.(ctx.node!),
    },
    {
        id: "captureVideoDepth",
        toolbar: "node-hover",
        category: "node-state",
        label: () => translate("canvasPage.depthCapture.description"),
        displayLabel: () => translate("canvasPage.depthCapture.title"),
        icon: <UserRound className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 43.5,
        nodeToolbar: { group: "primary", order: 10 },
        applicable: (ctx) => !simpleMode(ctx) && Boolean(ctx.handlers.onNodeCaptureVideoDepth) && canRemakeCanvasVideo(ctx.node),
        run: (ctx) => ctx.handlers.onNodeCaptureVideoDepth?.(ctx.node!),
    },
    {
        id: "trimRegenerate",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (ctx.trimmingVideo ? "正在截取片段" : "选择用于生成的参考片段"),
        displayLabel: (ctx) => (ctx.trimmingVideo ? "处理中" : "参考片段"),
        icon: (ctx) => (ctx.trimmingVideo ? <LoaderCircle className="size-3.5 animate-spin" /> : <Scissors className="size-3.5" />),
        defaultVisible: true,
        defaultOrder: 44,
        nodeToolbar: { group: "primary", order: 11, description: "选择一个参考范围，创建待生成视频节点" },
        applicable: (ctx) => hasVideo(ctx) && !simpleMode(ctx),
        disabled: (ctx) => ctx.extractingAudio || ctx.trimmingVideo,
        run: (ctx) => ctx.handlers.onNodeTrimVideoSegments(ctx.node!),
    },
    {
        id: "enhanceVideo",
        toolbar: "node-hover",
        category: "node-state",
        label: "画质增强：提升视频分辨率与细节，生成新视频节点",
        displayLabel: "画质增强",
        icon: <ImageUpscale className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 45,
        nodeToolbar: { group: "process", order: 30, section: "画质", description: "AI 提升清晰度，另存为新视频" },
        applicable: (ctx) => hasVideo(ctx) && !simpleMode(ctx) && Boolean(ctx.handlers.onNodeEnhanceVideo) && ctx.nodeMetadata?.status !== "loading",
        disabled: (ctx) => !ctx.nodeMetadata?.storageKey && !ctx.nodeMetadata?.content,
        run: (ctx) => ctx.handlers.onNodeEnhanceVideo?.(ctx.node!),
    },
    {
        id: "depthVideo",
        toolbar: "node-hover",
        category: "node-state",
        label: "生成逐帧相对深度视频，用于动作与运镜参考",
        displayLabel: "相对深度",
        icon: <Layers className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 46,
        nodeToolbar: { group: "process", order: 31, section: "深度", description: "提取相对深度，另存为新视频" },
        applicable: (ctx) => hasVideo(ctx) && !simpleMode(ctx) && Boolean(ctx.handlers.onNodeDepthVideo) && ctx.nodeMetadata?.status !== "loading",
        run: (ctx) => ctx.handlers.onNodeDepthVideo?.(ctx.node!),
    },
    {
        id: "saveAsset",
        toolbar: "node-hover",
        category: "node-state",
        label: "加入我的素材",
        displayLabel: "保存到素材库",
        icon: <FolderPlus className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 50,
        nodeToolbar: { group: "more", order: 40, section: "素材", description: "保存到我的素材库，供其他画布引用" },
        applicable: (ctx) => hasImage(ctx) || hasVideo(ctx) || isEditableText(ctx),
        run: (ctx) => ctx.handlers.onNodeSaveAsset(ctx.node!),
    },
    {
        id: "download",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (hasAudio(ctx) ? "下载音频" : hasVideo(ctx) ? "下载视频" : "下载图片"),
        displayLabel: "下载",
        icon: <Download className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 60,
        nodeToolbar: { group: "utility", order: 20, section: "素材", description: "将当前媒体文件下载到设备" },
        applicable: (ctx) => hasImage(ctx) || hasVideo(ctx) || hasAudio(ctx),
        run: (ctx) => ctx.handlers.onNodeDownload(ctx.node!),
    },
    {
        id: "edit",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (isEditableText(ctx) ? "调用文本模型生成内容" : "编辑"),
        displayLabel: (ctx) => (isEditableText(ctx) ? "文本生成" : "生成设置"),
        icon: <MessageSquare className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 70,
        nodeToolbar: { group: (ctx) => (isEditableText(ctx) ? "primary" : "more"), order: 20, section: "生成信息", description: "打开节点的提示词与生成参数" },
        applicable: canOpenDialog,
        run: (ctx) => ctx.handlers.onNodeToggleDialog(ctx.node!),
    },
    {
        id: "editText",
        toolbar: "node-hover",
        category: "node-state",
        label: "放大编辑文本",
        displayLabel: "放大编辑",
        icon: <Maximize2 className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 80,
        nodeToolbar: { group: "primary", order: 30 },
        applicable: isEditableText,
        run: (ctx) => ctx.handlers.onNodeEditText(ctx.node!),
    },
    {
        id: "generateImage",
        toolbar: "node-hover",
        category: "node-state",
        label: "用文本生图",
        displayLabel: "生图",
        icon: <ImageIcon className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 90,
        nodeToolbar: { group: "primary", order: 40 },
        applicable: isEditableText,
        run: (ctx) => ctx.handlers.onNodeGenerateImage(ctx.node!),
    },
    {
        id: "config",
        toolbar: "node-hover",
        category: "node-state",
        label: "生成配置",
        displayLabel: "生成配置",
        icon: <Settings2 className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 100,
        nodeToolbar: { group: "primary", order: 10 },
        applicable: (ctx) => isConfig(ctx) && !simpleMode(ctx),
        run: (ctx) => ctx.handlers.onNodeToggleDialog(ctx.node!),
    },
    {
        id: "decreaseFont",
        toolbar: "node-hover",
        category: "node-state",
        label: "减小字号",
        displayLabel: "缩小",
        icon: <Minus className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 110,
        nodeToolbar: { group: "process", order: 10 },
        applicable: (ctx) => isEditableText(ctx) && !simpleMode(ctx),
        run: (ctx) => ctx.handlers.onNodeDecreaseFont(ctx.node!),
    },
    {
        id: "increaseFont",
        toolbar: "node-hover",
        category: "node-state",
        label: "增大字号",
        displayLabel: "放大",
        icon: <Plus className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 120,
        nodeToolbar: { group: "process", order: 20 },
        applicable: (ctx) => isEditableText(ctx) && !simpleMode(ctx),
        run: (ctx) => ctx.handlers.onNodeIncreaseFont(ctx.node!),
    },
    {
        id: "uploadImage",
        toolbar: "node-hover",
        category: "node-state",
        label: "上传图片",
        displayLabel: "上传图片",
        icon: <Upload className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 130,
        nodeToolbar: { group: "primary", order: 10 },
        applicable: (ctx) => isImage(ctx) && !hasImage(ctx),
        run: (ctx) => ctx.handlers.onNodeUpload(ctx.node!),
    },
    {
        id: "uploadVideo",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (hasVideo(ctx) ? "替换视频" : "上传视频"),
        displayLabel: (ctx) => (hasVideo(ctx) ? "替换视频" : "上传视频"),
        icon: <Video className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 140,
        nodeToolbar: { group: (ctx) => (hasVideo(ctx) ? "more" : "primary"), order: 45, section: "素材", description: "选择本地视频作为这个节点的内容" },
        applicable: isVideo,
        run: (ctx) => ctx.handlers.onNodeUpload(ctx.node!),
    },
    {
        id: "downloadSubtitles",
        toolbar: "node-hover",
        category: "node-state",
        label: "下载字幕（SRT）",
        displayLabel: "下载字幕",
        icon: <Captions className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 145,
        nodeToolbar: { group: "more", order: 46, section: "素材", description: "将视频字幕导出为 SRT 文件" },
        applicable: (ctx) => isVideo(ctx) && Boolean(ctx.nodeMetadata?.subtitleEntries?.length && ctx.handlers.onNodeDownloadSubtitles),
        run: (ctx) => ctx.handlers.onNodeDownloadSubtitles?.(ctx.node!),
    },
    // 精修画布 → 短剧：只在关联短剧的画布上由页面提供处理函数。
    {
        id: "adoptToDrama",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (isVideo(ctx) ? "采用为剧情段视频" : "采用为设定参考图"),
        displayLabel: "采用到短剧",
        icon: <CircleCheckBig className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 146,
        nodeToolbar: { group: "workspace", order: 5, section: "短剧", description: "写回短剧，成为新的当前版本" },
        applicable: (ctx) => Boolean(ctx.handlers.onNodeAdoptToDrama) && (hasImage(ctx) || hasVideo(ctx)) && !isImageBatchRoot(ctx),
        run: (ctx) => ctx.handlers.onNodeAdoptToDrama?.(ctx.node!),
    },
    {
        id: "refreshFromDrama",
        toolbar: "node-hover",
        category: "node-state",
        label: "同步短剧最新版本",
        displayLabel: "同步短剧",
        icon: <RefreshCw className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 146,
        nodeToolbar: { group: "workspace", order: 6, section: "短剧", description: "短剧侧已有更新的版本，换成它；当前画面保留在版本历史" },
        applicable: (ctx) => Boolean(ctx.handlers.onNodeRefreshFromDrama),
        run: (ctx) => ctx.handlers.onNodeRefreshFromDrama?.(ctx.node!),
    },
    {
        id: "mediaVersions",
        toolbar: "node-hover",
        category: "node-state",
        label: "版本历史",
        displayLabel: (ctx) => `版本 ${listMediaVersions(ctx.node).length}`,
        icon: <History className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 147,
        nodeToolbar: { group: "workspace", order: 10, section: "版本", description: "预览、对比并切换历史版本" },
        // 只有一个版本时没有可回看的内容，不占工具条位置。
        applicable: (ctx) => Boolean(ctx.handlers.onNodeVersions) && hasMediaVersionHistory(ctx.node),
        run: (ctx) => ctx.handlers.onNodeVersions?.(ctx.node!),
    },
    {
        id: "uploadAudio",
        toolbar: "node-hover",
        category: "node-state",
        label: (ctx) => (hasAudio(ctx) ? "替换音频" : "上传音频"),
        displayLabel: (ctx) => (hasAudio(ctx) ? "替换音频" : "上传音频"),
        icon: <Music2 className="size-3.5" />,
        defaultVisible: true,
        defaultOrder: 150,
        nodeToolbar: { group: (ctx) => (hasAudio(ctx) ? "more" : "primary"), order: 45, section: "素材" },
        applicable: isAudio,
        run: (ctx) => ctx.handlers.onNodeUpload(ctx.node!),
    },
    // 节点锁定——独立分类，自动插入前置分隔符
    {
        id: "node-lock",
        toolbar: "node-hover",
        category: "navigation",
        label: (ctx) => (ctx.nodeMetadata?.locked ? "解锁节点" : "锁定位置和尺寸"),
        displayLabel: (ctx) => (ctx.nodeMetadata?.locked ? "解锁位置与尺寸" : "锁定位置与尺寸"),
        icon: (ctx) => (ctx.nodeMetadata?.locked ? <Unlock className="size-3.5" /> : <Lock className="size-3.5" />),
        defaultVisible: true,
        defaultOrder: 160,
        nodeToolbar: { group: "more", order: 900, section: "节点管理", description: "锁定后，拖动画布上的节点与边角都不会改变它的位置和尺寸" },
        active: (ctx) => Boolean(ctx.nodeMetadata?.locked),
        run: (ctx) => ctx.handlers.onNodeToggleLocked(ctx.node!),
    },
];

registerToolbarTools(nodeHoverToolbarTools);
