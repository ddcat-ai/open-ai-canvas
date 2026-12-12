import { Button } from "antd";
import { useEffect, useRef, useState } from "react";
import { videoDurationAllowed, videoProfileForOperation, type VideoCapabilityConfig } from "@/lib/model-capabilities";
import { resolveWorkbenchResourceURL } from "@/services/api/workbench";
import type { DirectorTransfer } from "../director/director-draft";
import { workbenchVideoOperation } from "./workbench-input";

type OtherMedia = ReadonlyArray<{ kind: string }>;

export function directorIssue(draft: Pick<DirectorTransfer, "images" | "seconds" | "ratio" | "prompt">, profile?: VideoCapabilityConfig, otherMedia: OtherMedia = []) {
    if (!profile) return "请先选择视频模型";
    const operation = workbenchVideoOperation(otherMedia, draft.images.length);
    const limits = videoProfileForOperation(profile, operation);
    if (!limits.operations.includes(operation) && otherMedia.length) return "当前模型不支持已有的音视频素材，请切换模型或调整素材";
    if (!limits.operations.includes(operation)) return draft.images.length ? "请选择支持图生视频的模型" : "请添加商品图，或选择支持文生视频的模型";
    if (draft.images.length > limits.references.maxImages) return `当前模型最多使用 ${limits.references.maxImages} 张图，请更换模型或调整素材`;
    if (limits.references.promptMaxChars && draft.prompt.length > limits.references.promptMaxChars) return `脚本超过 ${limits.references.promptMaxChars} 字，请精简脚本或更换模型`;
    if (!limits.ratios.includes(draft.ratio)) return `当前模型不支持 ${draft.ratio}，请更换模型或调整画幅`;
    if (limits.durationSupported !== false && !videoDurationAllowed(limits, draft.seconds)) return `当前模型不支持 ${draft.seconds} 秒，请更换模型或调整时长`;
    return "";
}

type DirectorItem = { name: string; resourceId: string; previewUrl: string; kind: "image" };

export function DirectorImport({
    draft,
    profile,
    occupied,
    otherMedia,
    onApply,
    onDismiss,
    onEdit,
    suggestedModel,
    onSwitchModel,
    modelIssue,
}: {
    draft: DirectorTransfer;
    profile?: VideoCapabilityConfig;
    occupied: boolean;
    otherMedia?: OtherMedia;
    modelIssue?: string;
    onApply: (items: DirectorItem[]) => void;
    onDismiss: () => void;
    onEdit?: () => void;
    suggestedModel?: string;
    onSwitchModel?: () => void;
}) {
    const [attempt, setAttempt] = useState(0);
    const [result, setResult] = useState<{ items: DirectorItem[]; missing: number[] }>();
    const applied = useRef(false);
    useEffect(() => {
        let live = true;
        setResult(undefined);
        void Promise.allSettled(draft.images.map(({ resourceId }) => resolveWorkbenchResourceURL(resourceId, "thumbnail"))).then((values) => {
            if (!live) return;
            const items: DirectorItem[] = [];
            const missing: number[] = [];
            values.forEach((value, index) => {
                if (value.status === "fulfilled" && value.value) items.push({ resourceId: draft.images[index]!.resourceId, name: "图片" + (index + 1), kind: "image", previewUrl: value.value });
                else missing.push(index + 1);
            });
            setResult({ items, missing });
        });
        return () => {
            live = false;
        };
    }, [attempt, draft]);
    const issue = directorIssue(draft, profile, otherMedia) || modelIssue;
    const ready = result && !result.missing.length && !issue;
    // 等模型偏好和全部缩略图就绪，再一次性写入。严格模式和父级重渲染都不能重复应用。
    useEffect(() => {
        if (!ready || !result || occupied || applied.current) return;
        applied.current = true;
        onApply(result.items);
    }, [ready, result, occupied, onApply]);
    const missing = Boolean(result?.missing.length);
    return (
        <div className="wb-handoff-status wb-director-status">
            <span role="status">
                {missing ? `图片 ${result?.missing.join("、")} 暂时无法读取` : issue || (occupied ? "当前有其他创作内容，要用编导脚本和素材替换吗？" : "正在填入脚本和素材…")}
                <small>
                    {draft.images.length} 张图 · {draft.seconds} 秒 · {draft.ratio}
                </small>
            </span>
            {missing && (
                <Button size="small" onClick={() => setAttempt((n) => n + 1)}>
                    重试
                </Button>
            )}
            {!missing && issue && suggestedModel && (
                <Button size="small" onClick={onSwitchModel}>
                    改用 {suggestedModel}
                </Button>
            )}
            {(missing || issue) && onEdit && (
                <Button size="small" onClick={onEdit}>
                    调整脚本
                </Button>
            )}
            {ready && occupied && (
                <Button
                    size="small"
                    type="primary"
                    onClick={() => {
                        if (!result || applied.current) return;
                        applied.current = true;
                        onApply(result.items);
                    }}
                >
                    替换当前内容
                </Button>
            )}
            <Button size="small" type="text" onClick={onDismiss}>
                {occupied ? "保留当前" : "取消"}
            </Button>
        </div>
    );
}
