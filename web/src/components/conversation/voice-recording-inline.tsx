import { Button, Spin } from "antd";
import { useCallback, useEffect, useRef, useState } from "react";
import { Mic, Square, X } from "lucide-react";

import { useSpeechRecognition } from "@/hooks/use-speech-recognition";
import { useVoiceRecording } from "@/hooks/use-voice-recording";
import { canvasThemes } from "@/lib/canvas-theme";
import { fetchVoiceTranscriptionStatus, transcribeVoiceAudio } from "@/services/api/audio";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";

type VoiceRecordingInlineProps = { onTranscribed: (text: string) => void; onCancel: () => void };

/**
 * 语音输入录制条：
 * - 若后台已启用 openai-audio-transcriptions 模型，优先使用 MediaRecorder + 服务端转写（不依赖浏览器 Web Speech 服务）；
 * - 若站点尚未配置服务端语音转文字模型，无缝回退到原有的浏览器 Web Speech API，对存量部署零破坏。
 */
export function VoiceRecordingInline({ onTranscribed, onCancel }: VoiceRecordingInlineProps) {
    const theme = canvasThemes[useActiveTheme()];
    const [mode, setMode] = useState<"checking" | "server" | "browser">("checking");

    useEffect(() => {
        const controller = new AbortController();
        void fetchVoiceTranscriptionStatus({ signal: controller.signal })
            .then((available) => {
                if (!controller.signal.aborted) {
                    setMode(available ? "server" : "browser");
                }
            })
            .catch(() => {
                if (!controller.signal.aborted) {
                    setMode("browser");
                }
            });
        return () => {
            controller.abort();
        };
    }, []);

    if (mode === "checking") {
        return (
            <div className="voice-recording-inline flex min-w-[180px] flex-1 items-center gap-2 rounded-lg border px-2 py-1.5" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}>
                <span role="status" className="flex min-w-0 flex-1 items-center gap-2 text-xs">
                    <Spin size="small" />
                    正在启动语音输入…
                </span>
                <Button type="text" size="small" icon={<X className="size-3.5" />} aria-label="取消语音输入" onClick={onCancel} />
            </div>
        );
    }

    if (mode === "server") {
        return <ServerVoiceRecordingInline onTranscribed={onTranscribed} onCancel={onCancel} />;
    }

    return <BrowserVoiceRecordingInline onTranscribed={onTranscribed} onCancel={onCancel} />;
}

function ServerVoiceRecordingInline({ onTranscribed, onCancel }: VoiceRecordingInlineProps) {
    const theme = canvasThemes[useActiveTheme()];
    const [transcribing, setTranscribing] = useState(false);
    const [transcribeError, setTranscribeError] = useState("");
    const callbacks = useRef({ onTranscribed, onCancel });
    callbacks.current = { onTranscribed, onCancel };
    const generation = useRef(0);
    const abortRef = useRef<AbortController | null>(null);

    const handleRecordedBlob = useCallback(async (blob: Blob) => {
        const token = generation.current;
        abortRef.current?.abort();
        const controller = new AbortController();
        abortRef.current = controller;
        setTranscribing(true);
        setTranscribeError("");
        try {
            const result = await transcribeVoiceAudio(blob, { signal: controller.signal });
            if (token !== generation.current) return;
            setTranscribing(false);
            if (result.text) {
                callbacks.current.onTranscribed(result.text);
            } else {
                setTranscribeError("未识别到语音内容，请重试");
            }
        } catch (err) {
            if (token !== generation.current) return;
            if (err instanceof DOMException && err.name === "AbortError") return;
            setTranscribing(false);
            setTranscribeError(err instanceof Error && err.message ? err.message : "语音转文字失败，请重试");
        } finally {
            if (abortRef.current === controller) {
                abortRef.current = null;
            }
        }
    }, []);

    const {
        state,
        starting,
        duration,
        error: recordError,
        start,
        stop,
        cancel,
        reset,
    } = useVoiceRecording({
        maxDuration: 60,
        onComplete: (blob) => {
            void handleRecordedBlob(blob);
        },
    });

    useEffect(() => {
        generation.current++;
        void start();
        return () => {
            generation.current++;
            abortRef.current?.abort();
            abortRef.current = null;
            cancel();
        };
    }, [start, cancel]);

    const finish = useCallback(() => {
        if (state !== "recording" || transcribing) return;
        void stop();
    }, [state, transcribing, stop]);

    const close = () => {
        generation.current++;
        abortRef.current?.abort();
        abortRef.current = null;
        setTranscribing(false);
        setTranscribeError("");
        cancel();
        callbacks.current.onCancel();
    };

    const retry = () => {
        generation.current++;
        abortRef.current?.abort();
        abortRef.current = null;
        setTranscribeError("");
        setTranscribing(false);
        reset();
        void start();
    };

    const seconds = Math.min(60, Math.floor(duration));
    const displayError = recordError || transcribeError;
    const isRecording = state === "recording";

    return (
        <div className="voice-recording-inline flex min-w-[180px] flex-1 items-center gap-2 rounded-lg border px-2 py-1.5" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}>
            {displayError ? (
                <>
                    <span className="min-w-0 flex-1 truncate text-xs" role="alert" title={displayError} style={{ color: "var(--status-error)" }}>
                        {displayError}
                    </span>
                    <Button type="text" size="small" icon={<Mic className="size-3.5" />} aria-label="重试语音输入" onClick={retry} />
                </>
            ) : transcribing ? (
                <span role="status" className="flex min-w-0 flex-1 items-center gap-2 text-xs">
                    <Spin size="small" />
                    正在转文字…
                </span>
            ) : (
                <>
                    <Mic className="size-4 shrink-0" aria-hidden="true" style={isRecording ? { color: "var(--status-error)" } : undefined} />
                    <span className="flex-1 truncate text-xs">{isRecording ? "正在录音" : starting ? "正在启动" : "准备录音"}</span>
                    <span className="font-mono text-xs tabular-nums">
                        {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, "0")}
                    </span>
                    <Button type="text" size="small" icon={<Square className="size-3.5" />} aria-label="停止并转写" disabled={!isRecording} onClick={finish} />
                </>
            )}
            <Button type="text" size="small" icon={<X className="size-3.5" />} aria-label="取消语音输入" onClick={close} />
        </div>
    );
}

function BrowserVoiceRecordingInline({ onTranscribed, onCancel }: VoiceRecordingInlineProps) {
    const theme = canvasThemes[useActiveTheme()];
    const { supported, listening, error, start, stop, cancel } = useSpeechRecognition();
    const [duration, setDuration] = useState(0);
    const [transcribing, setTranscribing] = useState(false);
    const [emptyError, setEmptyError] = useState("");
    const callbacks = useRef({ onTranscribed, onCancel });
    callbacks.current = { onTranscribed, onCancel };
    const generation = useRef(0);
    const stopping = useRef(false);
    const wasListening = useRef(false);

    const finish = useCallback(async () => {
        if (stopping.current) return;
        stopping.current = true;
        const token = generation.current;
        setTranscribing(true);
        const text = (await stop()).trim();
        if (token !== generation.current) return;
        setTranscribing(false);
        wasListening.current = false;
        if (text) callbacks.current.onTranscribed(text);
        else {
            setEmptyError("未识别到语音内容，请重试");
            stopping.current = false;
        }
    }, [stop]);

    useEffect(() => {
        generation.current++;
        if (supported) start();
        return () => {
            generation.current++;
            cancel();
        };
    }, [supported, start, cancel]);
    useEffect(() => {
        if (!listening) return;
        wasListening.current = true;
        const startedAt = Date.now();
        const timer = window.setInterval(() => setDuration(Math.min(60, Math.floor((Date.now() - startedAt) / 1000))), 1000);
        const deadline = window.setTimeout(() => void finish(), 60_000);
        return () => {
            window.clearInterval(timer);
            window.clearTimeout(deadline);
        };
    }, [listening, finish]);
    useEffect(() => {
        if (!listening && wasListening.current && !error && !stopping.current) void finish();
    }, [listening, error, finish]);
    const close = () => {
        generation.current++;
        cancel();
        callbacks.current.onCancel();
    };
    const retry = () => {
        generation.current++;
        stopping.current = false;
        wasListening.current = false;
        setDuration(0);
        setEmptyError("");
        setTranscribing(false);
        start();
    };
    const displayError = !supported ? "当前浏览器不支持语音识别，请使用 Chrome / Edge，或在后台配置语音转文字模型" : error?.message || emptyError;
    return (
        <div className="voice-recording-inline flex min-w-[180px] flex-1 items-center gap-2 rounded-lg border px-2 py-2" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border }}>
            {displayError ? (
                <>
                    <span className="min-w-0 flex-1 truncate text-xs" role="alert" style={{ color: "var(--status-error)" }}>
                        {displayError}
                    </span>
                    {supported ? <Button type="text" size="small" icon={<Mic className="size-3.5" />} aria-label="重试语音识别" onClick={retry} /> : null}
                </>
            ) : transcribing ? (
                <span role="status" className="flex items-center gap-2 text-xs">
                    <Spin size="small" />
                    正在整理语音…
                </span>
            ) : (
                <>
                    <Mic className="size-4 shrink-0" aria-hidden="true" />
                    <span className="flex-1 text-xs">{listening ? "正在聆听" : "正在启动"}</span>
                    <span className="font-mono text-xs tabular-nums">
                        {Math.floor(duration / 60)}:{String(duration % 60).padStart(2, "0")}
                    </span>
                    <Button type="text" size="small" icon={<Square className="size-3.5" />} aria-label="停止并转写" disabled={!listening} onClick={() => void finish()} />
                </>
            )}
            <Button type="text" size="small" icon={<X className="size-3.5" />} aria-label="取消语音输入" onClick={close} />
        </div>
    );
}
