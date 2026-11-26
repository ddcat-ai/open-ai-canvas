import { FFmpeg } from "@ffmpeg/ffmpeg";
import { translate } from "@/i18n";
import { canvasFFmpegAssets } from "@/lib/canvas/canvas-video-merge";
import { readVideoSourceBlob } from "@/lib/canvas/canvas-video-segment";
import { captureUserSession } from "@/lib/user-scope";
import type { CanvasNodeData } from "@/types/canvas";
import { uploadMediaFile } from "./file-storage";
import DepthWorker from "./video-depth.worker?worker";

const FPS = 12;
const BATCH_FRAMES = 24;

function estimateFrame(worker: Worker, frame: Blob, signal: AbortSignal): Promise<Blob> {
    signal.throwIfAborted();
    return new Promise((resolve, reject) => {
        const onAbort = () => reject(signal.reason);
        signal.addEventListener("abort", onAbort, { once: true });
        worker.onmessage = ({ data }: MessageEvent<{ frame: Blob } | { error: string }>) => {
            signal.removeEventListener("abort", onAbort);
            if ("error" in data) reject(new Error(data.error));
            else resolve(data.frame);
        };
        worker.onerror = (event) => {
            signal.removeEventListener("abort", onAbort);
            reject(new Error(event.message || translate("canvasPage.depthCapture.failed")));
        };
        worker.postMessage(frame);
    });
}

async function renderDepthVideo(source: Blob, durationMs: number | undefined, progress: (percent: number) => void, signal: AbortSignal) {
    signal.throwIfAborted();
    // 深度估算期间允许用户继续做其他转码。每次捕捉独占实例，以便取消时立即释放两个 worker。
    const ffmpeg = new FFmpeg();
    let worker: Worker | undefined;
    const dispose = () => {
        ffmpeg.terminate();
        worker?.terminate();
    };
    signal.addEventListener("abort", dispose, { once: true });
    try {
        await ffmpeg.load(canvasFFmpegAssets);
        const input = new Uint8Array(await source.arrayBuffer());
        signal.throwIfAborted();
        await ffmpeg.writeFile("source", input);
        const chunks: string[] = [];
        const expectedFrames = durationMs ? (durationMs * FPS) / 1000 : 0;
        const exec = async (args: string[]) => {
            signal.throwIfAborted();
            if ((await ffmpeg.exec(args)) !== 0) throw new Error(translate("canvasPage.depthCapture.codecFailed"));
        };

        // 只保留一小段中间图像，已编码的视频片段可以直接拼接，不必为整段视频缓存 PNG。
        for (let startFrame = 0; ; startFrame += BATCH_FRAMES) {
            await exec([
                "-ss",
                String(startFrame / FPS),
                "-i",
                "source",
                "-map",
                "0:v:0",
                "-vf",
                `fps=${FPS}:round=up,scale=640:640:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1`,
                "-frames:v",
                String(BATCH_FRAMES),
                "-q:v",
                "3",
                // FFmpeg.wasm 的 MJPEG 最优 Huffman 编码会在部分视频帧上发生内存越界。
                "-huffman",
                "default",
                "frame-%04d.jpg",
            ]);
            const frames = (await ffmpeg.listDir("/"))
                .map(({ name }) => name)
                .filter((name) => /^frame-\d+\.jpg$/.test(name))
                .sort();
            if (!frames.length) break;
            for (const [index, name] of frames.entries()) {
                const jpeg = new Blob([(await ffmpeg.readFile(name)) as BlobPart], { type: "image/jpeg" });
                await ffmpeg.deleteFile(name);
                worker ??= new DepthWorker();
                const depth = await estimateFrame(worker, jpeg, signal);
                signal.throwIfAborted();
                await ffmpeg.writeFile(name.replace(".jpg", ".png"), new Uint8Array(await depth.arrayBuffer()));
                if (expectedFrames > 0) progress(Math.min(95, Math.round(((startFrame + index + 1) / expectedFrames) * 95)));
            }
            const chunk = `part-${chunks.length}.mp4`;
            await exec(["-framerate", String(FPS), "-i", "frame-%04d.png", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", chunk]);
            chunks.push(chunk);
            await Promise.all(frames.map((frame) => ffmpeg.deleteFile(frame.replace(".jpg", ".png"))));
            if (frames.length < BATCH_FRAMES) break;
        }
        if (!chunks.length) throw new Error(translate("canvasPage.depthCapture.noFrames"));
        let output = chunks[0];
        if (chunks.length > 1) {
            await ffmpeg.writeFile("parts.txt", new TextEncoder().encode(chunks.map((name) => `file '${name}'`).join("\n")));
            output = "depth.mp4";
            await exec(["-f", "concat", "-safe", "0", "-i", "parts.txt", "-c", "copy", "-movflags", "+faststart", output]);
        }
        return new Blob([(await ffmpeg.readFile(output)) as BlobPart], { type: "video/mp4" });
    } catch (error) {
        signal.throwIfAborted();
        throw error;
    } finally {
        signal.removeEventListener("abort", dispose);
        dispose();
    }
}

export async function captureDepthFromNode(node: CanvasNodeData, progress: (percent: number) => void, signal: AbortSignal) {
    const activeSignal = AbortSignal.any([signal, captureUserSession().signal]);
    const source = await readVideoSourceBlob({ storageKey: node.metadata?.storageKey, url: node.metadata?.content }, activeSignal);
    const depth = await renderDepthVideo(source, node.metadata?.durationMs, progress, activeSignal);
    activeSignal.throwIfAborted();
    const result = await uploadMediaFile(depth, "video", undefined, activeSignal);
    activeSignal.throwIfAborted();
    progress(100);
    return result;
}
