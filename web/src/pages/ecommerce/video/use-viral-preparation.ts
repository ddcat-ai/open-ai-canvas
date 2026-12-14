import { useEffect, useRef, useState } from "react";
import { prepareViralVideo, type ViralPrepareInput, type ViralPreparedVideo } from "@/services/api/viral-plan";

/** A model or text edit invalidates both the plan and its price immediately. */
import { ApiError } from "@/services/api/request";

export function useViralPreparation(projectId: string, input: ViralPrepareInput | null, enabled: boolean, revision = "") {
    const inputKey = enabled && projectId && input ? JSON.stringify([projectId, input, revision]) : "";
    const visit = useRef({ inputKey: "", sequence: 0 });
    if (visit.current.inputKey !== inputKey) visit.current = { inputKey, sequence: visit.current.sequence + 1 };
    const key = inputKey ? `${visit.current.sequence}:${inputKey}` : "";
    const currentInput = useRef(input);
    currentInput.current = input;
    const [attempt, setAttempt] = useState(0);
    const [result, setResult] = useState<{ key: string; value?: ViralPreparedVideo; error?: string }>();
    useEffect(() => {
        if (!key || !currentInput.current) return;
        const controller = new AbortController();
        const request = currentInput.current;
        const timer = window.setTimeout(() => {
            void prepareViralVideo(projectId, request, controller.signal).then(
                (value) => {
                    if (!controller.signal.aborted) setResult({ key, value });
                },
                (error: unknown) => {
                    if (controller.signal.aborted) return;
                    const field = error instanceof ApiError ? error.details?.field : undefined;
                    const hints: Record<string, string> = {
                        videoGenerateAudio: "声音设置与模型不匹配，请重新选择模型并检查声音状态。",
                        durationSeconds: "模型不支持当前分段时长，请调整时长或切换模型。",
                        quality: "模型不支持当前清晰度，请重新选择分辨率。",
                        size: "模型不支持当前画幅，请重新选择比例。",
                        referenceNodeIds: "参考素材的类型或数量超出模型限制，请调整素材或切换模型。",
                    };
                    const hint = typeof field === "string" && Object.hasOwn(hints, field) ? hints[field] : undefined;
                    setResult({ key, error: hint || (error instanceof Error ? error.message : "视频方案检查未完成，请重试") });
                },
            );
        }, 250);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [key, projectId, attempt]);
    const current = result?.key === key ? result : undefined;
    return {
        prepared: current?.value,
        loading: Boolean(key && !current),
        error: current?.error || "",
        retry: () => {
            setResult(undefined);
            setAttempt((value) => value + 1);
        },
    };
}
