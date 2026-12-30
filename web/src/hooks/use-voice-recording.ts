import { useCallback, useEffect, useRef, useState } from "react";

export type VoiceRecordingState = "idle" | "recording" | "paused";
type UseVoiceRecordingOptions = { maxDuration?: number; onComplete?: (blob: Blob) => void };
type Recording = {
    recorder: MediaRecorder;
    stream: MediaStream;
    chunks: Blob[];
    done: Promise<Blob | null>;
    resolve: (blob: Blob | null) => void;
    clock?: ReturnType<typeof setInterval>;
    deadline?: ReturnType<typeof setTimeout>;
    stopDeadline?: ReturnType<typeof setTimeout>;
    stopping: boolean;
};

const PREFERRED_VOICE_MIME_TYPES = ["audio/ogg;codecs=opus", "audio/webm;codecs=opus", "audio/webm", "audio/mp4"];

function pickVoiceRecordingMimeType(): string {
    if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") {
        return "";
    }
    for (const candidate of PREFERRED_VOICE_MIME_TYPES) {
        if (MediaRecorder.isTypeSupported(candidate)) return candidate;
    }
    return "";
}

function formatMicrophoneError(cause: unknown): string {
    if (cause instanceof DOMException) {
        if (cause.name === "NotAllowedError" || cause.name === "PermissionDeniedError") {
            return "未获得麦克风权限，请在浏览器地址栏允许访问麦克风";
        }
        if (cause.name === "NotFoundError" || cause.name === "DevicesNotFoundError") {
            return "未检测到可用麦克风设备";
        }
        if (cause.name === "NotReadableError" || cause.name === "TrackStartError") {
            return "麦克风正被其他应用占用，请释放后重试";
        }
    }
    return cause instanceof Error && cause.message ? cause.message : "无法访问麦克风";
}

/** 样本录制与服务端语音输入共用 MediaRecorder，不为未展示的波形创建 AudioContext 或逐帧采样。 */
export function useVoiceRecording({ maxDuration = 60, onComplete }: UseVoiceRecordingOptions = {}) {
    const [state, setState] = useState<VoiceRecordingState>("idle");
    const [starting, setStarting] = useState(false);
    const [duration, setDuration] = useState(0);
    const [error, setError] = useState<string | null>(null);
    const active = useRef<Recording | null>(null);
    const generation = useRef(0);
    const pending = useRef(false);
    const mounted = useRef(true);
    const completed = useRef(onComplete);
    completed.current = onComplete;

    const finish = useCallback((session: Recording, keep: boolean) => {
        if (active.current !== session) return;
        active.current = null;
        clearInterval(session.clock);
        clearTimeout(session.deadline);
        clearTimeout(session.stopDeadline);
        session.recorder.ondataavailable = null;
        session.recorder.onstop = null;
        session.recorder.onerror = null;
        if (session.recorder.state !== "inactive") {
            try {
                session.recorder.stop();
            } catch {
                /* 设备可能已断开，仍需释放音轨。 */
            }
        }
        session.stream.getTracks().forEach((track) => track.stop());
        const blob = keep && session.chunks.length ? new Blob(session.chunks, { type: session.recorder.mimeType || session.chunks[0].type || "audio/webm" }) : null;
        session.chunks = [];
        session.resolve(blob);
        if (mounted.current) {
            setState("idle");
            if (blob) completed.current?.(blob);
        }
    }, []);

    const stop = useCallback(async (): Promise<Blob | null> => {
        const session = active.current;
        if (!session) {
            generation.current++;
            pending.current = false;
            if (mounted.current) setStarting(false);
            return null;
        }
        if (!session.stopping) {
            session.stopping = true;
            clearInterval(session.clock);
            clearTimeout(session.deadline);
            // 正常等最后一个 dataavailable/onstop；设备异常时仍要释放音轨并完成等待者。
            session.stopDeadline = setTimeout(() => finish(session, true), 1500);
            try {
                session.recorder.stop();
            } catch {
                finish(session, true);
            }
        }
        return session.done;
    }, [finish]);

    const cancel = useCallback(() => {
        generation.current++;
        pending.current = false;
        if (active.current) finish(active.current, false);
        if (mounted.current) {
            setStarting(false);
            setState("idle");
            setDuration(0);
        }
    }, [finish]);

    const start = useCallback(async () => {
        if (pending.current || active.current) return;
        if (typeof navigator === "undefined" || !navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === "undefined") {
            setError("当前浏览器不支持麦克风录音，请使用新版 Chrome、Edge 或 Safari");
            return;
        }
        const token = ++generation.current;
        pending.current = true;
        setStarting(true);
        setError(null);
        setDuration(0);
        let stream: MediaStream | undefined;
        try {
            try {
                stream = await navigator.mediaDevices.getUserMedia({
                    audio: {
                        channelCount: 1,
                        echoCancellation: true,
                        noiseSuppression: true,
                    },
                });
            } catch (constraintErr) {
                if (constraintErr instanceof DOMException && constraintErr.name === "OverconstrainedError") {
                    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
                } else {
                    throw constraintErr;
                }
            }
            if (!mounted.current || token !== generation.current) {
                stream.getTracks().forEach((track) => track.stop());
                return;
            }
            const preferredMime = pickVoiceRecordingMimeType();
            let recorder: MediaRecorder;
            try {
                const options: MediaRecorderOptions = { audioBitsPerSecond: 32_000 };
                if (preferredMime) options.mimeType = preferredMime;
                recorder = new MediaRecorder(stream, options);
            } catch {
                recorder = new MediaRecorder(stream);
            }
            let resolve!: (blob: Blob | null) => void;
            const done = new Promise<Blob | null>((complete) => {
                resolve = complete;
            });
            const session: Recording = { recorder, stream, chunks: [], done, resolve, stopping: false };
            active.current = session;
            recorder.ondataavailable = ({ data }) => {
                if (active.current === session && data.size) session.chunks.push(data);
            };
            recorder.onstop = () => finish(session, true);
            recorder.onerror = () => {
                if (mounted.current) setError("录音失败，请检查麦克风后重试");
                finish(session, false);
            };
            recorder.start(250);
            const startedAt = Date.now();
            const limit = Number.isFinite(maxDuration) && maxDuration > 0 ? maxDuration : 60;
            session.clock = setInterval(() => {
                if (mounted.current && active.current === session) setDuration(Math.min(limit, (Date.now() - startedAt) / 1000));
            }, 1000);
            session.deadline = setTimeout(() => {
                if (mounted.current) setDuration(limit);
                void stop();
            }, limit * 1000);
            setState("recording");
        } catch (cause) {
            if (token === generation.current) {
                if (active.current) finish(active.current, false);
                else stream?.getTracks().forEach((track) => track.stop());
                if (mounted.current) {
                    setError(formatMicrophoneError(cause));
                    setState("idle");
                }
            }
        } finally {
            if (token === generation.current) {
                pending.current = false;
                if (mounted.current) setStarting(false);
            }
        }
    }, [finish, maxDuration, stop]);

    const reset = useCallback(() => {
        cancel();
        setError(null);
    }, [cancel]);
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
            cancel();
        };
    }, [cancel]);
    return { state, starting, duration, error, start, stop, cancel, reset };
}
