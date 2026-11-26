import { Check, CheckCircle2, ChevronDown, CircleAlert, Download, Image as ImageIcon, LoaderCircle, RefreshCw, Video, ArrowRightLeft, PersonStanding } from "lucide-react";
import { type CSSProperties, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";

import { getNodeInputKind } from "@/lib/canvas/node-registry";
import { videoMetadata } from "@/lib/canvas/canvas-generation-task-sync";
import type { CanvasTheme } from "@/lib/canvas-theme";
import { sanitizeUserVisibleError } from "@/lib/generation-error";
import {
    createDefaultMediaConversionState,
    isLocalImageOperation,
    mediaConversionOperationDescription,
    mediaConversionOperationLabel,
    mediaConversionSourceFingerprint,
    MEDIA_CONVERSION_OPERATION_LABELS,
    type MediaConversionNodeState,
    type MediaConversionOperation,
} from "@/lib/media-conversion/contracts";
import { convertImageLocally, LocalImageConversionError } from "@/lib/media-conversion/local-converter";
import { getActiveUserScope } from "@/lib/user-scope";
import { downloadBrowserMedia } from "@/services/browser-download";
import { runLocalDepthEstimation } from "@/services/depth-runtime";
import { runLocalLineartEstimation } from "@/services/lineart-runtime";
import { runLocalPoseEstimation } from "@/services/pose-runtime";
import { resolveImageUrl, setImageBlob } from "@/services/image-storage";
import { resolveMediaUrl, resolveVideoMediaUrl } from "@/services/file-storage";
import { LocalRuntimeClientError } from "@/services/local-runtime-session";
import { useLocalRuntimeStore } from "@/stores/use-local-runtime-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";

import { useCanvasNodeActions } from "../canvas-node-action-context";
import { useUpstreamNodes } from "../canvas-node-graph-context";

type MediaConversionNodeContentProps = {
    node: CanvasNodeData;
    theme: CanvasTheme;
    readOnly?: boolean;
};

const OPERATIONS = Object.keys(MEDIA_CONVERSION_OPERATION_LABELS) as MediaConversionOperation[];
// 本机模型服务不随发行版提供，提示里不能指向不存在的启动脚本。
const LOCAL_RUNTIME_UNAVAILABLE_NOTICE = "未检测到本机模型服务。AI 线稿、深度图和姿态骨架需要另行部署本机模型服务，当前发行版未附带；可先改用灰度图或 Canny 边缘";

export function MediaConversionNodeContent({ node, theme, readOnly }: MediaConversionNodeContentProps) {
    if (node.metadata?.mediaConversion?.videoDepthOnly) return <DepthCaptureContent node={node} theme={theme} state={node.metadata.mediaConversion} readOnly={readOnly} />;
    return <ConversionContent node={node} theme={theme} />;
}

function DepthCaptureContent({ node, theme, state, readOnly }: MediaConversionNodeContentProps & { state: MediaConversionNodeState }) {
    const { t } = useTranslation();
    const { updateNode } = useCanvasNodeActions();
    const inputs = useUpstreamNodes(node.id).filter((upstream) => upstream.type === CanvasNodeType.Video);
    const input = inputs.length === 1 ? inputs[0] : undefined;
    const fingerprint = input ? mediaConversionSourceFingerprint(input, true) : "";
    const active = useRef<AbortController | null>(null);
    const [progress, setProgress] = useState(0);
    const [showResult, setShowResult] = useState(true);
    const [previewUrl, setPreviewUrl] = useState("");
    const [previewError, setPreviewError] = useState("");
    const resultMatchesInput = Boolean(input && state.sourceNodeId === input.id && state.sourceFingerprint === fingerprint);
    const savedStatus = state.resultStorageKey ? (resultMatchesInput ? "completed" : "stale") : "idle";
    const processing = !readOnly && state.status === "processing";
    const stale = state.status === "stale" || (state.status === "completed" && !resultMatchesInput);
    const displayResult = Boolean(showResult && state.resultStorageKey);
    const resultKey = node.metadata?.storageKey || state.resultStorageKey;
    const previewKey = displayResult ? resultKey : input?.metadata?.storageKey;
    const previewContent = (displayResult ? node.metadata?.content : input?.metadata?.content) || "";

    const update = useCallback(
        (patch: Partial<MediaConversionNodeState>, metadata?: CanvasNodeMetadata, expectedStart?: string) => {
            if (readOnly) return;
            updateNode?.(node.id, (current) => {
                const conversion = current.metadata?.mediaConversion;
                if (!conversion?.videoDepthOnly || (expectedStart && (conversion.status !== "processing" || conversion.startedAt !== expectedStart))) return current;
                const completedSource = patch.resultStorageKey && conversion.captureInput ? { sourceNodeId: conversion.captureInput.nodeId, sourceFingerprint: conversion.captureInput.fingerprint } : {};
                const mediaConversion = { ...conversion, ...patch, ...completedSource, captureInput: patch.captureInput, updatedAt: new Date().toISOString() };
                return { ...current, metadata: { ...current.metadata, ...metadata, mediaConversion } };
            });
        },
        [node.id, readOnly, updateNode],
    );

    useLayoutEffect(
        () => () => {
            active.current?.abort();
            active.current = null;
        },
        [node.id, readOnly],
    );

    // 同步提升存储键时，输入指纹和 captureInput 在同一画布快照中更新。
    // 真正的换片、断线或撤销才使运行中的任务失效。
    useLayoutEffect(() => {
        if (active.current && (!processing || state.captureInput?.fingerprint !== fingerprint)) {
            active.current.abort();
            active.current = null;
        }
    }, [fingerprint, processing, state.captureInput?.fingerprint]);

    useEffect(() => {
        if (processing && !active.current) update({ status: savedStatus });
        if (state.status === "completed" && !resultMatchesInput) update({ status: "stale" });
    }, [fingerprint, processing, resultMatchesInput, savedStatus, state.captureInput?.fingerprint, state.status, update]);

    useEffect(() => {
        let current = true;
        setPreviewUrl(previewContent);
        setPreviewError("");
        if (previewKey) {
            void resolveVideoMediaUrl(previewKey, previewContent)
                .then((url) => {
                    if (current) setPreviewUrl(url);
                })
                .catch((error: unknown) => {
                    if (current) setPreviewError(error instanceof Error ? error.message : String(error));
                });
        }
        return () => {
            current = false;
        };
    }, [previewKey, previewContent]);

    const run = async () => {
        if (!input || active.current || !updateNode || readOnly) return;
        const controller = new AbortController();
        active.current = controller;
        const startedAt = new Date().toISOString();
        setProgress(0);
        update({ status: "processing", captureInput: { nodeId: input.id, fingerprint }, startedAt, errorCode: undefined, errorMessage: undefined });
        try {
            const { captureDepthFromNode } = await import("@/services/video-depth-capture");
            if (controller.signal.aborted) return;
            const video = await captureDepthFromNode(
                input,
                (percent) => {
                    if (!controller.signal.aborted) setProgress(percent);
                },
                controller.signal,
            );
            if (controller.signal.aborted) return;
            update(
                {
                    status: "completed",
                    outputKind: "video",
                    resultStorageKey: video.storageKey,
                    resultWidth: video.width,
                    resultHeight: video.height,
                },
                videoMetadata(video),
                startedAt,
            );
            setShowResult(true);
        } catch (error) {
            if (!controller.signal.aborted) {
                const detail = typeof error === "string" ? error : error instanceof Error ? error.message : "";
                const errorMessage = sanitizeUserVisibleError(detail.trim()) || t("canvasPage.depthCapture.failed");
                update({ status: "error", errorCode: "video_depth_capture_failed", errorMessage }, undefined, startedAt);
            }
        } finally {
            if (active.current === controller) active.current = null;
        }
    };

    const cancel = () => {
        active.current?.abort();
        active.current = null;
        update({ status: savedStatus });
    };
    const notice = state.errorMessage || previewError || (stale ? t("canvasPage.depthCapture.stale") : t("canvasPage.depthCapture.description"));
    return (
        <div
            className="flex h-full w-full min-h-0 min-w-0 flex-col gap-2 overflow-hidden rounded-[inherit] p-3"
            style={{ background: theme.node.panel, color: theme.node.text }}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
            data-canvas-no-zoom
        >
            <div className="flex min-w-0 items-center gap-2 pr-16">
                <PersonStanding className="size-5 shrink-0" style={{ color: theme.accent.primary }} aria-hidden="true" />
                <span className="truncate text-[var(--fs-label)] font-semibold">{t("canvasPage.depthCapture.localVideo")}</span>
            </div>
            <div className="relative min-h-0 flex-1 overflow-hidden rounded-[var(--r-md)] border" style={{ borderColor: theme.node.edge, background: theme.node.fill }}>
                {previewUrl ? (
                    <video
                        key={previewUrl}
                        src={previewUrl}
                        controls
                        playsInline
                        preload="metadata"
                        className="absolute inset-0 size-full object-contain"
                        aria-label={t(displayResult ? "canvasPage.depthCapture.result" : "canvasPage.depthCapture.source")}
                    />
                ) : (
                    <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-[var(--fs-label)]" style={{ color: theme.node.muted }}>
                        <Video className="size-8 opacity-50" aria-hidden="true" />
                        {!input && t("canvasPage.depthCapture.connectVideo")}
                    </div>
                )}
            </div>
            {state.resultStorageKey && (
                <div className="flex items-center gap-1">
                    <PreviewToggle theme={theme} pressed={!displayResult} label={t("canvasPage.depthCapture.source")} onClick={() => setShowResult(false)} />
                    <PreviewToggle theme={theme} pressed={displayResult} label={t("canvasPage.depthCapture.result")} onClick={() => setShowResult(true)} />
                    <button
                        type="button"
                        aria-label={t("canvasPage.depthCapture.download")}
                        title={t("canvasPage.depthCapture.download")}
                        className="grid h-7 w-8 shrink-0 place-items-center rounded-[var(--r-sm)]"
                        onClick={() => {
                            void downloadBrowserMedia({ storageKey: resultKey, url: node.metadata?.content, fileName: `${node.title}.mp4` }).catch((error: unknown) =>
                                setPreviewError(error instanceof Error ? error.message : t("canvasPage.nodeEditor.downloadFailed")),
                            );
                        }}
                    >
                        <Download className="size-3.5" aria-hidden="true" />
                    </button>
                </div>
            )}
            {resultKey?.startsWith("video:") && <small style={{ color: theme.node.muted }}>{t("create.historySync.local")}</small>}
            {processing && <progress className="w-full" aria-label={t("canvasPage.depthCapture.start")} max={100} value={progress} style={{ accentColor: theme.accent.primary }} />}
            <button
                type="button"
                disabled={readOnly || !updateNode || (!processing && !input)}
                onClick={processing ? cancel : () => void run()}
                className="inline-flex min-h-10 items-center justify-center gap-2 rounded-[var(--r-md)] px-3 text-[var(--fs-label)] font-semibold disabled:opacity-50"
                style={{ background: theme.accent.primary, color: theme.accent.onPrimary }}
            >
                {processing && <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />}
                {processing ? `${t("canvasPage.depthCapture.cancel")} · ${Math.round(progress)}%` : t(state.resultStorageKey ? "canvasPage.depthCapture.rerun" : "canvasPage.depthCapture.start")}
            </button>
            <div role="status" className="text-[var(--fs-micro)] leading-snug" style={{ color: state.errorMessage || previewError ? "var(--status-error)" : stale ? "var(--status-warning)" : theme.node.muted }}>
                {notice}
            </div>
        </div>
    );
}

function ConversionContent({ node, theme }: MediaConversionNodeContentProps) {
    const { updateMetadata, updateNode } = useCanvasNodeActions();
    const upstream = useUpstreamNodes(node.id);
    const localRuntimeConnection = useLocalRuntimeStore((runtime) => runtime.connection);
    const localRuntimeConnecting = useLocalRuntimeStore((runtime) => runtime.connecting);
    const reconnectLocalRuntime = useLocalRuntimeStore((runtime) => runtime.connect);
    const mediaInputs = upstream.filter((item) => item.type === CanvasNodeType.Image || item.type === CanvasNodeType.Video);
    const input = mediaInputs[0];
    const inputKind = input ? getNodeInputKind(input.type) : undefined;
    const storedState = node.metadata?.mediaConversion;
    const state = storedState || createDefaultMediaConversionState();
    const currentFingerprint = input ? mediaConversionSourceFingerprint(input) : "";
    const hasMultipleInputs = mediaInputs.length > 1;
    const isStale = Boolean(state.status === "completed" && (!currentFingerprint || state.sourceFingerprint !== currentFingerprint));
    const status = isStale ? "stale" : state.status;
    const [sourceUrl, setSourceUrl] = useState("");
    const [resultUrl, setResultUrl] = useState("");
    const [showResult, setShowResult] = useState(status === "completed" || status === "stale");
    const [notice, setNotice] = useState("");
    const abortRef = useRef<AbortController | null>(null);

    useEffect(() => {
        let active = true;
        const fallback = input?.metadata?.previewContent || input?.metadata?.content || "";
        setSourceUrl(fallback);
        if (!input?.metadata?.storageKey) return () => { active = false; };
        const resolver = input.type === CanvasNodeType.Image ? resolveImageUrl : resolveMediaUrl;
        void resolver(input.metadata.storageKey, fallback)
            .then((resolved) => { if (active) setSourceUrl(resolved || fallback); })
            .catch(() => { if (active) setSourceUrl(fallback); });
        return () => { active = false; };
    }, [input?.id, input?.metadata?.content, input?.metadata?.previewContent, input?.metadata?.storageKey, input?.type]);

    useEffect(() => {
        let active = true;
        setResultUrl("");
        if (!state.resultStorageKey) return () => { active = false; };
        void resolveImageUrl(state.resultStorageKey)
            .then((resolved) => { if (active) setResultUrl(resolved); })
            .catch(() => { if (active) setResultUrl(""); });
        return () => { active = false; };
    }, [state.resultStorageKey]);

    useEffect(() => {
        if ((!updateNode && !updateMetadata) || !currentFingerprint || state.status !== "completed" || state.sourceFingerprint === currentFingerprint) return;
        const markStale = (current: MediaConversionNodeState | undefined) => {
            if (!current || current.status !== "completed") return current;
            if (current.sourceFingerprint === currentFingerprint) return current;
            return { ...current, status: "stale" as const, updatedAt: new Date().toISOString() };
        };
        // 用最新 metadata 判状态，避免异步 stale 写入覆盖正在 processing 的结果。
        if (updateNode) {
            updateNode(node.id, (current) => {
                const next = markStale(current.metadata?.mediaConversion);
                if (!next || next === current.metadata?.mediaConversion) return current;
                return { ...current, metadata: { ...current.metadata, mediaConversion: next } };
            });
            return;
        }
        updateMetadata?.(node.id, {
            mediaConversion: { ...state, status: "stale", updatedAt: new Date().toISOString() },
        });
    }, [currentFingerprint, node.id, state, updateMetadata, updateNode]);

    useEffect(() => {
        if (status === "stale") setShowResult(false);
    }, [status]);

    useEffect(() => () => abortRef.current?.abort(), []);

    const updateState = (patch: Partial<MediaConversionNodeState>) => {
        if (updateNode) {
            updateNode(node.id, (current) => ({
                ...current,
                metadata: {
                    ...current.metadata,
                    mediaConversion: {
                        ...(current.metadata?.mediaConversion || createDefaultMediaConversionState()),
                        ...patch,
                        schemaVersion: 1,
                    },
                },
            }));
            return;
        }
        updateMetadata?.(node.id, { mediaConversion: { ...state, ...patch, schemaVersion: 1 } });
    };

    const selectOperation = (operation: MediaConversionOperation) => {
        if (operation === state.operation) return;
        setNotice("");
        updateState({
            operation,
            status: state.resultStorageKey ? "stale" : "idle",
            errorCode: undefined,
            errorMessage: undefined,
            updatedAt: new Date().toISOString(),
        });
        setShowResult(false);
    };

    const run = async () => {
        setNotice("");
        if (!input || !currentFingerprint) {
            setNotice("请先连接一张图片或一个视频");
            return;
        }
        if (hasMultipleInputs) {
            setNotice("转换节点只能连接一个输入，请移除多余连线");
            return;
        }
        if (inputKind === "video") {
            updateState({ status: "unavailable", outputKind: "video", errorCode: "video_not_ready", errorMessage: "本地视频转换还在进行短片性能验证", updatedAt: new Date().toISOString() });
            setNotice("视频转换暂未开启，先完成单图模型验证");
            return;
        }
        if (!isLocalImageOperation(state.operation) && state.operation !== "depth" && state.operation !== "lineart" && state.operation !== "pose") {
            updateState({ status: "unavailable", outputKind: "image", errorCode: "model_missing", errorMessage: "该转换需要先安装并验证本地模型", updatedAt: new Date().toISOString() });
            setNotice(mediaConversionOperationDescription(state.operation));
            return;
        }
        if (!sourceUrl) {
            updateState({ status: "error", errorCode: "source_unreadable", errorMessage: "图片预览尚未准备好，请稍后重试", updatedAt: new Date().toISOString() });
            setNotice("图片预览尚未准备好，请稍后重试");
            return;
        }

        abortRef.current?.abort();
        const controller = new AbortController();
        abortRef.current = controller;
        const startedAt = new Date().toISOString();
        updateState({ status: "processing", sourceNodeId: input.id, sourceFingerprint: currentFingerprint, outputKind: "image", errorCode: undefined, errorMessage: undefined, startedAt, updatedAt: startedAt });
        try {
            const result = state.operation === "depth"
                ? await runLocalDepthEstimation(sourceUrl, controller.signal)
                : state.operation === "lineart"
                    ? await runLocalLineartEstimation(sourceUrl, controller.signal)
                : state.operation === "pose"
                    ? await runLocalPoseEstimation(sourceUrl, controller.signal)
                : await convertImageLocally(sourceUrl, state.operation, { signal: controller.signal, maxDimension: 1024 });
            if (controller.signal.aborted) return;
            const storageKey = localConversionStorageKey(node.id, currentFingerprint, state.operation);
            const url = await setImageBlob(storageKey, result.blob);
            const completedAt = new Date().toISOString();
            const detectedPeople = state.operation === "pose" && "personCount" in result && typeof result.personCount === "number" ? result.personCount : undefined;
            const completedPatch = {
                content: "",
                previewContent: "",
                storageKey,
                mimeType: result.blob.type || "image/png",
                bytes: result.blob.size,
                naturalWidth: result.width,
                naturalHeight: result.height,
            } as const;
            const completedConversion = {
                schemaVersion: 1 as const,
                operation: state.operation,
                status: "completed" as const,
                sourceNodeId: input.id,
                sourceFingerprint: currentFingerprint,
                outputKind: "image" as const,
                resultStorageKey: storageKey,
                resultWidth: result.width,
                resultHeight: result.height,
                ...(detectedPeople !== undefined ? { detectedPeople } : {}),
                errorCode: undefined,
                errorMessage: undefined,
                startedAt,
                updatedAt: completedAt,
            };
            if (updateNode) {
                updateNode(node.id, (current) => ({
                    ...current,
                    metadata: {
                        ...current.metadata,
                        ...completedPatch,
                        mediaConversion: {
                            ...(current.metadata?.mediaConversion || createDefaultMediaConversionState()),
                            ...completedConversion,
                        },
                    },
                }));
            } else {
                updateMetadata?.(node.id, {
                    ...completedPatch,
                    mediaConversion: {
                        ...state,
                        ...completedConversion,
                    },
                });
            }
            setResultUrl(url);
            setShowResult(true);
        } catch (error) {
            if (controller.signal.aborted) return;
            const aborted = error instanceof LocalImageConversionError && error.code === "aborted";
            if (aborted) return;
            if (error instanceof LocalRuntimeClientError) {
                if (error.code === "pose_no_person") {
                    updateState({ status: "skipped", errorCode: error.code, errorMessage: error.message, detectedPeople: 0, updatedAt: new Date().toISOString() });
                    setNotice("未检测到可用人物姿态，可更换含人物的图片或选择其他转换方式");
                    return;
                }
                const nextStatus = ["depth_model_missing", "depth_runtime_unavailable", "lineart_model_missing", "lineart_runtime_unavailable", "pose_model_missing", "pose_runtime_unavailable"].includes(error.code) ? "unavailable" : "error";
                updateState({ status: nextStatus, errorCode: error.code, errorMessage: error.message, updatedAt: new Date().toISOString() });
                setNotice(localRuntimeNotice(error, useLocalRuntimeStore.getState().connection));
                return;
            }
            const conversionError = error instanceof LocalImageConversionError ? error : new LocalImageConversionError("source_unreadable", "本地图片转换失败");
            const nextStatus = conversionError.code === "model_missing" ? "unavailable" : "error";
            updateState({ status: nextStatus, errorCode: conversionError.code, errorMessage: conversionError.message, updatedAt: new Date().toISOString() });
            setNotice(conversionError.message);
        }
    };

    const downloadResult = () => {
        if (!resultUrl) return;
        const link = document.createElement("a");
        link.href = resultUrl;
        link.download = `${node.title || "转换结果"}-${state.operation}.png`;
        link.click();
    };

    const effectiveResult = Boolean(resultUrl && (status === "completed" || status === "stale"));
    const displayResult = showResult && effectiveResult;
    const buttonDisabled = !input || hasMultipleInputs || status === "processing";
    const statusText = mediaConversionStatusLabel(status);
    const previewStatusText = state.operation === "pose" && status === "completed" && typeof state.detectedPeople === "number"
        ? `${statusText} · ${state.detectedPeople} 人`
        : statusText;
    const showRuntimeRecovery = (state.operation === "depth" || state.operation === "lineart" || state.operation === "pose") && (localRuntimeConnection === "unreachable" || state.errorCode === "depth_runtime_unavailable" || state.errorCode === "lineart_runtime_unavailable" || state.errorCode === "pose_runtime_unavailable");
    const retryLocalRuntime = async () => {
        setNotice("");
        await reconnectLocalRuntime();
        const next = useLocalRuntimeStore.getState();
        if (next.connection === "connected") {
            setNotice("本地模型服务已连接，可以重新开始转换");
        } else {
            setNotice(next.connection === "unreachable" ? LOCAL_RUNTIME_UNAVAILABLE_NOTICE : next.error || LOCAL_RUNTIME_UNAVAILABLE_NOTICE);
        }
    };

    return (
        <div
            className="flex h-full min-h-0 w-full flex-col gap-2 overflow-hidden rounded-[inherit] p-3"
            style={{ background: theme.node.panel, color: theme.node.text }}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className="flex min-w-0 items-center gap-2">
                <span className="grid size-8 shrink-0 place-items-center rounded-[var(--r-md)]" style={{ background: theme.toolbar.itemHover, color: theme.accent.primary }}>
                    <ArrowRightLeft className="size-4" aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1">
                    <div className="truncate text-[var(--fs-label)] font-semibold">{node.title || "转换"}</div>
                    <div className="truncate text-[var(--fs-tiny)]" style={{ color: theme.node.muted }}>本地处理 · 单图优先</div>
                </div>
                <StatusBadge status={status} />
            </div>

            <div className="flex min-h-0 flex-1 flex-col gap-2">
                <div className="relative min-h-0 flex-1 overflow-hidden rounded-[var(--r-md)] border" style={{ borderColor: theme.node.edge, background: theme.node.fill }}>
                    {displayResult ? (
                        <img src={resultUrl} alt={`${mediaConversionOperationLabel(state.operation)}结果`} className="absolute inset-0 size-full object-contain" draggable={false} />
                    ) : input?.type === CanvasNodeType.Image && sourceUrl ? (
                        <img src={sourceUrl} alt="转换输入" className="absolute inset-0 size-full object-contain" draggable={false} />
                    ) : input?.type === CanvasNodeType.Video && sourceUrl ? (
                        <video src={sourceUrl} className="absolute inset-0 size-full object-contain" controls preload="metadata" />
                    ) : (
                        <div className="absolute inset-0 grid place-items-center" style={{ color: theme.node.muted }}>
                            {input?.type === CanvasNodeType.Video ? <Video className="size-8 opacity-35" aria-hidden="true" /> : <ImageIcon className="size-8 opacity-35" aria-hidden="true" />}
                        </div>
                    )}
                    <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-end justify-between gap-2 bg-gradient-to-t from-black/75 to-transparent px-2 pb-2 pt-8 text-white">
                        <div className="min-w-0">
                            <div className="truncate text-[var(--fs-micro)] font-semibold">{displayResult ? (status === "stale" ? "上次结果 · 待更新" : "转换结果") : input?.title || "等待输入"}</div>
                            <div className="mt-0.5 truncate text-[var(--fs-micro)] opacity-75">{hasMultipleInputs ? "已连接多个输入" : input ? `${input.type === CanvasNodeType.Video ? "视频" : "图片"} · ${previewStatusText}` : "连接图片或视频节点"}</div>
                        </div>
                        {state.resultWidth && state.resultHeight && displayResult ? <span className="shrink-0 text-[var(--fs-micro)] tabular-nums">{state.resultWidth} × {state.resultHeight}</span> : null}
                    </div>
                </div>

                {effectiveResult ? (
                    <div className="flex gap-1" data-canvas-no-zoom>
                        <PreviewToggle theme={theme} pressed={!showResult} label="原素材" onClick={() => setShowResult(false)} />
                        <PreviewToggle theme={theme} pressed={showResult} label="结果" onClick={() => setShowResult(true)} />
                        <button type="button" aria-label="下载转换结果" title="下载转换结果" className="grid h-6 w-8 shrink-0 place-items-center rounded-[var(--r-sm)] outline-none transition hover:bg-black/5 focus-visible:ring-2 dark:hover:bg-white/10" style={{ color: theme.node.muted, outlineColor: theme.accent.primary }} onClick={(event) => { event.stopPropagation(); downloadResult(); }} onMouseDown={(event) => event.stopPropagation()}>
                            <Download className="size-3.5" aria-hidden="true" />
                        </button>
                    </div>
                ) : null}
            </div>

            <div className="flex flex-col gap-3" data-canvas-no-zoom onWheel={(event) => event.stopPropagation()}>
                <OperationPicker
                    theme={theme}
                    nodeId={node.id}
                    value={state.operation}
                    disabled={status === "processing"}
                    onSelect={selectOperation}
                />
                <button
                    type="button"
                    data-canvas-no-zoom
                    className="inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--r-md)] px-4 text-[var(--fs-label)] font-semibold outline-none transition hover:brightness-105 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 disabled:cursor-not-allowed disabled:opacity-50"
                    style={{ background: theme.accent.primary, color: theme.accent.onPrimary, outlineColor: theme.accent.primary }}
                    disabled={buttonDisabled}
                    onClick={(event) => { event.stopPropagation(); void run(); }}
                    onMouseDown={(event) => event.stopPropagation()}
                >
                    {status === "processing" ? <LoaderCircle className="size-4 animate-spin" aria-hidden="true" /> : null}
                    {status === "processing" ? "处理中" : status === "completed" || status === "stale" ? "重新转换" : "开始转换"}
                </button>
            </div>

            <div className="flex min-h-4 items-center gap-2 text-[var(--fs-micro)]" style={{ color: status === "unavailable" || status === "skipped" ? "var(--status-warning)" : notice || status === "error" ? "var(--status-error)" : theme.node.muted }}>
                <span className="min-w-0 flex-1 truncate" title={notice || mediaConversionOperationDescription(state.operation)}>{notice || mediaConversionOperationDescription(state.operation)}</span>
                {showRuntimeRecovery ? (
                    <button
                        type="button"
                        className="shrink-0 rounded-[var(--r-sm)] px-2 py-0.5 font-semibold outline-none transition hover:bg-black/5 focus-visible:ring-2 dark:hover:bg-white/10"
                        style={{ color: theme.accent.primary, outlineColor: theme.accent.primary }}
                        disabled={localRuntimeConnecting}
                        onClick={(event) => { event.stopPropagation(); void retryLocalRuntime(); }}
                        onMouseDown={(event) => event.stopPropagation()}
                    >
                        {localRuntimeConnecting ? "连接中" : "重试连接"}
                    </button>
                ) : null}
            </div>
        </div>
    );
}

function PreviewToggle({ theme, pressed, label, onClick }: { theme: CanvasTheme; pressed: boolean; label: string; onClick: () => void }) {
    return <button type="button" aria-pressed={pressed} className="h-7 flex-1 rounded-[var(--r-sm)] px-2 text-[var(--fs-micro)] font-medium outline-none transition focus-visible:ring-2" style={{ background: pressed ? theme.accent.primary : "color-mix(in oklch, var(--foreground-muted) 10%, transparent)", color: pressed ? theme.accent.onPrimary : "var(--foreground-muted)", outlineColor: theme.accent.primary }} onClick={(event) => { event.stopPropagation(); onClick(); }} onMouseDown={(event) => event.stopPropagation()}>{label}</button>;
}

const OPERATION_MENU_GAP = 8;
const OPERATION_MENU_MARGIN = 8;
const OPERATION_MENU_ITEM_HEIGHT = 44;

function OperationPicker({ theme, nodeId, value, disabled, onSelect }: { theme: CanvasTheme; nodeId: string; value: MediaConversionOperation; disabled: boolean; onSelect: (operation: MediaConversionOperation) => void }) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const menuRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [position, setPosition] = useState<{ left: number; top: number; width: number; maxHeight: number } | null>(null);
    const selectedLabel = mediaConversionOperationLabel(value);

    const updatePosition = () => {
        const rect = triggerRef.current?.getBoundingClientRect();
        if (!rect) return;
        const menuWidth = Math.max(280, Math.round(rect.width));
        const menuHeight = Math.min(300, OPERATIONS.length * OPERATION_MENU_ITEM_HEIGHT + 40);
        const spaceBelow = window.innerHeight - rect.bottom - OPERATION_MENU_MARGIN;
        const spaceAbove = rect.top - OPERATION_MENU_MARGIN;
        const openAbove = spaceBelow < menuHeight + OPERATION_MENU_GAP || spaceAbove >= spaceBelow;
        const maxLeft = Math.max(OPERATION_MENU_MARGIN, window.innerWidth - menuWidth - OPERATION_MENU_MARGIN);
        const maxTop = Math.max(OPERATION_MENU_MARGIN, window.innerHeight - menuHeight - OPERATION_MENU_MARGIN);
        const left = Math.min(Math.max(OPERATION_MENU_MARGIN, rect.left), maxLeft);
        const top = openAbove
            ? Math.max(OPERATION_MENU_MARGIN, rect.top - menuHeight - OPERATION_MENU_GAP)
            : Math.min(Math.max(OPERATION_MENU_MARGIN, rect.bottom + OPERATION_MENU_GAP), maxTop);
        setPosition({ left, top, width: menuWidth, maxHeight: menuHeight });
    };

    useLayoutEffect(() => {
        if (open) updatePosition();
    }, [open]);

    useEffect(() => {
        if (!open) return;
        const close = (event: PointerEvent) => {
            const target = event.target instanceof Node ? event.target : null;
            if (target && (triggerRef.current?.contains(target) || menuRef.current?.contains(target))) return;
            setOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key === "Escape") setOpen(false);
        };
        const reposition = () => updatePosition();
        document.addEventListener("pointerdown", close, true);
        document.addEventListener("keydown", closeOnEscape, true);
        window.addEventListener("resize", reposition);
        window.addEventListener("scroll", reposition, true);
        return () => {
            document.removeEventListener("pointerdown", close, true);
            document.removeEventListener("keydown", closeOnEscape, true);
            window.removeEventListener("resize", reposition);
            window.removeEventListener("scroll", reposition, true);
        };
    }, [open]);

    const menuStyle: CSSProperties | undefined = position
        ? {
              left: position.left,
              top: position.top,
              width: position.width,
              maxHeight: position.maxHeight,
              background: theme.node.panel,
              borderColor: theme.node.edge,
              color: theme.node.text,
              boxShadow: "0 16px 40px rgba(0,0,0,.28), 0 0 0 1px rgba(255,255,255,.06)",
          }
        : undefined;

    const menu = open && position && typeof document !== "undefined"
        ? createPortal(
              <>
                  <div
                      className="fixed inset-0 z-[calc(var(--z-toast)-1)]"
                      aria-hidden="true"
                      onMouseDown={(event) => { event.stopPropagation(); setOpen(false); }}
                      onPointerDown={(event) => event.stopPropagation()}
                  />
                  <div
                      ref={menuRef}
                      id={`${nodeId}-operation-menu`}
                      role="listbox"
                      aria-label="转换方式"
                      data-canvas-no-zoom
                      className="fixed z-[var(--z-toast)] overflow-hidden rounded-[var(--r-lg)] border"
                      style={menuStyle}
                      onMouseDown={(event) => event.stopPropagation()}
                      onPointerDown={(event) => event.stopPropagation()}
                      onWheel={(event) => event.stopPropagation()}
                  >
                      <div className="border-b px-3 py-2 text-[var(--fs-micro)] font-semibold" style={{ borderColor: theme.node.edge, color: theme.node.muted }}>
                          选择转换方式
                      </div>
                      <div className="thin-scrollbar overflow-y-auto p-1" style={{ maxHeight: Math.max(0, position.maxHeight - 36) }}>
                          {OPERATIONS.map((operation) => {
                              const selected = operation === value;
                              return (
                                  <button
                                      key={operation}
                                      type="button"
                                      role="option"
                                      aria-selected={selected}
                                      className="flex w-full min-w-0 items-center gap-2 rounded-[var(--r-md)] px-2 py-2 text-left transition"
                                      style={{ background: selected ? theme.toolbar.itemHover : "transparent", color: selected ? theme.toolbar.activeText : theme.node.text }}
                                      onMouseEnter={(event) => {
                                          event.currentTarget.style.background = theme.toolbar.itemHover;
                                      }}
                                      onMouseLeave={(event) => {
                                          event.currentTarget.style.background = selected ? theme.toolbar.itemHover : "transparent";
                                      }}
                                      onClick={() => {
                                          onSelect(operation);
                                          setOpen(false);
                                      }}
                                  >
                                      <span className="min-w-0 flex-1">
                                          <span className="block text-[var(--fs-tiny)] font-semibold leading-5">{mediaConversionOperationLabel(operation)}</span>
                                          <span className="mt-0.5 block text-[var(--fs-micro)] leading-relaxed" style={{ color: theme.node.muted }}>{mediaConversionOperationDescription(operation)}</span>
                                      </span>
                                      {selected ? <Check className="size-3.5 shrink-0" aria-hidden="true" /> : null}
                                  </button>
                              );
                          })}
                      </div>
                  </div>
              </>,
              document.body,
          )
        : null;

    return (
        <div className={`relative ${open ? "z-[var(--z-toast)]" : ""}`}>
            <div className="mb-2 px-0.5 text-[var(--fs-micro)] font-medium" style={{ color: theme.node.muted }}>转换方式</div>
            <button
                ref={triggerRef}
                id={`${nodeId}-operation`}
                type="button"
                aria-haspopup="listbox"
                aria-expanded={open}
                aria-controls={open ? `${nodeId}-operation-menu` : undefined}
                disabled={disabled}
                data-canvas-no-zoom
                className="flex h-9 w-full cursor-pointer items-center gap-2 rounded-[var(--r-md)] border px-2 text-left outline-none transition hover:brightness-[1.03] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 disabled:cursor-not-allowed disabled:opacity-50"
                style={{
                    borderColor: open ? theme.accent.primary : theme.node.edge,
                    background: open ? theme.toolbar.itemHover : theme.node.fill,
                    color: theme.node.text,
                    outlineColor: theme.accent.primary,
                    boxShadow: open ? `0 0 0 1px color-mix(in oklch, ${theme.accent.primary} 35%, transparent)` : undefined,
                }}
                onClick={() => { if (!disabled) setOpen((current) => !current); }}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                <span className="min-w-0 flex-1 truncate text-[var(--fs-tiny)] font-semibold">{selectedLabel}</span>
                <span
                    className="grid size-7 shrink-0 place-items-center rounded-[var(--r-sm)] border"
                    style={{
                        borderColor: open ? theme.accent.primary : theme.node.edge,
                        background: theme.node.panel,
                        color: open ? theme.accent.primary : theme.node.muted,
                    }}
                    aria-hidden="true"
                >
                    <ChevronDown className={`size-3.5 transition ${open ? "rotate-180" : ""}`} />
                </span>
            </button>
            {menu}
        </div>
    );
}

function StatusBadge({ status }: { status: MediaConversionNodeState["status"] | "stale" }) {
    if (status === "processing") return <span className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--status-info)", background: "color-mix(in oklch, var(--status-info) 15%, transparent)" }}><LoaderCircle className="size-3 animate-spin" aria-hidden="true" />处理中</span>;
    if (status === "completed") return <span className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--status-success)", background: "color-mix(in oklch, var(--status-success) 15%, transparent)" }}><CheckCircle2 className="size-3" aria-hidden="true" />已完成</span>;
    if (status === "stale") return <span className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--status-warning)", background: "color-mix(in oklch, var(--status-warning) 15%, transparent)" }}><RefreshCw className="size-3" aria-hidden="true" />待更新</span>;
    if (status === "error") return <span className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--status-error)", background: "color-mix(in oklch, var(--status-error) 15%, transparent)" }}><CircleAlert className="size-3" aria-hidden="true" />失败</span>;
    if (status === "unavailable") return <span className="inline-flex shrink-0 items-center rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--status-warning)", background: "color-mix(in oklch, var(--status-warning) 15%, transparent)" }}>本地不可用</span>;
    if (status === "skipped") return <span className="inline-flex shrink-0 items-center rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--status-warning)", background: "color-mix(in oklch, var(--status-warning) 15%, transparent)" }}>已跳过</span>;
    return <span className="inline-flex shrink-0 items-center rounded-full px-2 py-1 text-[var(--fs-micro)] font-semibold" style={{ color: "var(--foreground-muted)", background: "color-mix(in oklch, var(--foreground-muted) 12%, transparent)" }}>未开始</span>;
}

function mediaConversionStatusLabel(status: MediaConversionNodeState["status"] | "stale") {
    if (status === "processing") return "正在处理";
    if (status === "completed") return "已完成";
    if (status === "stale") return "输入已变化，结果待更新";
    if (status === "unavailable") return "本地能力不可用";
    if (status === "skipped") return "未检测到人物姿态";
    if (status === "error") return "处理失败";
    return "尚未转换";
}

function localRuntimeNotice(error: LocalRuntimeClientError, connection: ReturnType<typeof useLocalRuntimeStore.getState>["connection"]) {
    if (connection === "unreachable") return LOCAL_RUNTIME_UNAVAILABLE_NOTICE;
    if (error.code === "depth_model_missing") return "深度模型尚未安装，请先完成本地模型安装";
    if (error.code === "lineart_model_missing") return "AI 线稿依赖或模型尚未安装，请先完成本地线稿模型安装";
    if (error.code === "pose_model_missing") return "姿态模型或依赖尚未安装，请先完成本地姿态模型安装";
    return error.message;
}

function localConversionStorageKey(nodeId: string, fingerprint: string, operation: MediaConversionOperation) {
    return `image:${getActiveUserScope()}:media-conversion:${nodeId}:${fingerprint}:${operation}`;
}
