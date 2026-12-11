import { useEffect, useRef, useState } from "react";
import { prepareViralVideo, type ViralPrepareInput, type ViralPreparedVideo } from "@/services/api/viral-plan";

/** A model or text edit invalidates both the plan and its price immediately. */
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
                    if (!controller.signal.aborted) setResult({ key, error: error instanceof Error ? error.message : "视频方案检查未完成，请重试" });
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
