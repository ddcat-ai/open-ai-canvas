import { FFmpeg } from "@ffmpeg/ffmpeg";
import workerUrl from "@ffmpeg/ffmpeg/worker?worker&url";
import coreUrl from "@ffmpeg/core?url";
import wasmUrl from "@ffmpeg/core/wasm?url";
import { CUT_FPS, cutFadeWindow, cutFrameSize, cutLayout, cutMotionPoints, overlayPosition, type CutAsset, type CutCaptionStyle, type EpisodeCut } from "@/lib/drama/episode-cut";
import { paintCutCaption, paintCutTitleCard } from "@/lib/drama/cut-caption";
import { cutCaptionFrames, cutCaptionTrack } from "@/lib/drama/cut-captions";
import { cutAssetBlob } from "./drama-cut-media";
import { cutAudioFades, cutAudioMix, cutAudioSeam, sourceAudioFilters } from "@/lib/drama/cut-audio";

export type CutRenderProgress = { kind: "indeterminate"; label: string } | { kind: "determinate"; label: string; percent: number };

const CUT_PROGRESS_INTERVAL_MS = 250;
const CUT_PART_BATCH_SIZE = 4;

async function writeCutBlob(encoder: FFmpeg, file: string, blob: Blob, signal: AbortSignal) {
    signal.throwIfAborted();
    const bytes = new Uint8Array(await blob.arrayBuffer());
    signal.throwIfAborted();
    await encoder.writeFile(file, bytes);
}

async function writeCanvasPng(encoder: FFmpeg, canvas: HTMLCanvasElement, file: string, signal: AbortSignal) {
    const png = await new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error("文字画面绘制失败"))), "image/png"));
    await writeCutBlob(encoder, file, png, signal);
}

async function writeCaptionSequence(encoder: FFmpeg, cues: ReturnType<typeof cutCaptionTrack>, duration: number, frame: ReturnType<typeof cutFrameSize>, signal: AbortSignal, style?: CutCaptionStyle) {
    const spans = cutCaptionFrames(cues, duration);
    const files = new Map<string, string>();
    const lines = ["ffconcat version 1.0"];
    const canvas = document.createElement("canvas");
    canvas.width = frame.width;
    canvas.height = frame.height;
    for (const { text, frames } of spans) {
        signal.throwIfAborted();
        let file = files.get(text);
        if (!file) {
            paintCutCaption(canvas, text, style);
            file = `caption-${files.size}.png`;
            await writeCanvasPng(encoder, canvas, file, signal);
            files.set(text, file);
        }
        lines.push(`file '${file}'`, `option framerate ${CUT_FPS}`, `duration ${frames / CUT_FPS}`);
    }
    lines.push(`file '${files.get(spans[spans.length - 1].text)}'`, `option framerate ${CUT_FPS}`);
    await encoder.writeFile("captions.txt", lines.join("\n"));
}

function motionExpression(points: ReturnType<typeof cutMotionPoints>, property: "scale" | "x" | "y") {
    const terms = [String(points[0][property])];
    for (let index = 1; index < points.length; index++) {
        const previous = points[index - 1];
        const current = points[index];
        const change = current[property] - previous[property];
        if (change) terms.push(`(${change})*clip((on*1000/${CUT_FPS}-${previous.offsetMs})/${current.offsetMs - previous.offsetMs},0,1)`);
    }
    return terms.join("+");
}

async function withCutEncoder<T>(signal: AbortSignal, work: (encoder: FFmpeg) => Promise<T>) {
    signal.throwIfAborted();
    const encoder = new FFmpeg();
    let cancel!: () => void;
    const cancelled = new Promise<never>((_resolve, reject) => {
        cancel = () => {
            reject(signal.reason);
            encoder.terminate();
        };
        signal.addEventListener("abort", cancel, { once: true });
    });
    try {
        const render = encoder.load({ classWorkerURL: workerUrl, coreURL: coreUrl, wasmURL: wasmUrl }).then(() => {
            signal.throwIfAborted();
            return work(encoder);
        });
        const output = await Promise.race([cancelled, render]);
        signal.throwIfAborted();
        return output;
    } finally {
        signal.removeEventListener("abort", cancel);
        if (!signal.aborted) encoder.terminate();
    }
}

async function encodeWithCutProgress(encoder: FFmpeg, args: string[], label: string, span: { start: number; end: number; total: number }, progress: (value: CutRenderProgress) => void, signal: AbortSignal) {
    const { start, end, total } = span;
    if (!Number.isFinite(total) || total <= 0 || end <= start) {
        progress({ kind: "indeterminate", label });
        signal.throwIfAborted();
        return encoder.exec(args);
    }
    const report = (percent: number) => progress({ kind: "determinate", label, percent });
    let percent = Math.floor((start / total) * 100);
    let lastUpdate = performance.now();
    report(percent);
    signal.throwIfAborted();
    const listener = ({ time }: { time: number }) => {
        if (signal.aborted || !Number.isFinite(time) || time <= 0) return;
        const encodedMs = Math.min(end, start + time / 1000);
        const measured = Math.min(99, Math.floor((encodedMs / total) * 100));
        const now = performance.now();
        if (measured <= percent || now - lastUpdate < CUT_PROGRESS_INTERVAL_MS) return;
        percent = measured;
        lastUpdate = now;
        report(percent);
    };
    encoder.on("progress", listener);
    try {
        const result = await encoder.exec(args);
        signal.throwIfAborted();
        const completed = Math.floor((end / total) * 100);
        if (result === 0 && completed > percent) report(completed);
        return result;
    } finally {
        encoder.off("progress", listener);
    }
}

export async function createCutTitleCard(text: string, durationMs: number, ratio: string, signal: AbortSignal) {
    signal.throwIfAborted();
    const canvas = document.createElement("canvas");
    Object.assign(canvas, cutFrameSize(ratio));
    paintCutTitleCard(canvas, text);
    return withCutEncoder(signal, async (encoder) => {
        await writeCanvasPng(encoder, canvas, "title.png", signal);
        const result = await encoder.exec([
            "-loop",
            "1",
            "-framerate",
            String(CUT_FPS),
            "-i",
            "title.png",
            "-f",
            "lavfi",
            "-i",
            "anullsrc=r=48000:cl=stereo",
            "-t",
            String(durationMs / 1000),
            "-c:v",
            "libx264",
            "-pix_fmt",
            "yuv420p",
            "-tune",
            "stillimage",
            "-preset",
            "ultrafast",
            "-threads",
            "1",
            "-c:a",
            "aac",
            "title.mp4",
        ]);
        if (result !== 0) throw new Error("黑底字卡编码失败");
        return new File([(await encoder.readFile("title.mp4")) as BlobPart], `字卡 · ${text}.mp4`, { type: "video/mp4" });
    });
}

async function inspectCutFile(encoder: FFmpeg, input: string) {
    await encoder.ffprobe(["-v", "error", "-show_error", "-show_entries", "stream=codec_type:format=duration:format_tags=AIGC", "-of", "json", "-o", "info.json", input]);
    const info = JSON.parse((await encoder.readFile("info.json", "utf8")) as string) as { error?: { string?: string }; streams?: { codec_type: string }[]; format?: { duration?: string; tags?: Record<string, string> } };
    await encoder.deleteFile("info.json");
    if (info.error) throw new Error(info.error.string || "无法读取媒体文件");
    return { streams: info.streams || [], durationMs: Math.round(Number(info.format?.duration) * 1000), tags: info.format?.tags };
}

export async function probeCutFiles(ids: string[], key: string, signal: AbortSignal) {
    return withCutEncoder(signal, async (encoder) => {
        const durations = new Map<string, number>();
        for (const id of ids) {
            signal.throwIfAborted();
            await writeCutBlob(encoder, "source", await cutAssetBlob({ origin: "episode", id, name: id }, key), signal);
            const { durationMs, streams } = await inspectCutFile(encoder, "source");
            await encoder.deleteFile("source");
            if (!streams.some((stream) => stream.codec_type === "video") || !Number.isSafeInteger(durationMs) || durationMs <= 0) throw new Error("源文件缺少可读取的视频轨或时长");
            durations.set(id, durationMs);
        }
        return durations;
    });
}

export async function renderEpisodeCut(cut: EpisodeCut, key: string, ratio: string, signal: AbortSignal, progress: (value: CutRenderProgress) => void, audioOnly = false) {
    signal.throwIfAborted();
    if (!cut.clips.length) throw new Error("时间线中没有画面");
    const frame = cutFrameSize(ratio);
    const layout = cutLayout(cut.clips);
    const length = layout.at(-1)!.end;
    progress({ kind: "indeterminate", label: "正在载入本机编码器…" });
    return withCutEncoder(signal, async (encoder) => {
        const pendingParts: Array<{ file: string; duration: number }> = [];
        const mergedParts: Array<{ file: string; duration: number }> = [];
        let batchIndex = 0;
        // Keep only a small batch of source segments in MEMFS. Long timelines otherwise retain every MKV until the final read.
        const flushParts = async (force = false) => {
            if (!pendingParts.length || (!force && pendingParts.length < CUT_PART_BATCH_SIZE)) return;
            if (pendingParts.length === 1) {
                mergedParts.push(pendingParts.shift()!);
                return;
            }
            const batchFile = `concat-batch-${batchIndex}.txt`;
            const outputFile = `concat-batch-${batchIndex}.mkv`;
            batchIndex += 1;
            const duration = pendingParts.reduce((total, part) => total + part.duration, 0);
            await encoder.writeFile(batchFile, pendingParts.map((part) => `file '${part.file}'\nduration ${part.duration}`).join("\n"));
            const result = await encoder.exec(["-y", "-f", "concat", "-safe", "0", "-i", batchFile, "-map", "0", "-c", "copy", outputFile]);
            await encoder.deleteFile(batchFile);
            if (result !== 0) throw new Error("片段批次合并失败");
            for (const part of pendingParts) await encoder.deleteFile(part.file);
            mergedParts.push({ file: outputFile, duration });
            pendingParts.length = 0;
        };
        const label = { Label: "", ContentProducer: "", ProduceID: "", ReservedCode1: "", ContentPropagator: "yingce", PropagateID: crypto.randomUUID(), ReservedCode2: "" };
        let source: { asset: CutAsset; hasAudio: boolean } | undefined;
        for (const [index, { clip, start, end }] of layout.entries()) {
            signal.throwIfAborted();
            if (!source || source.asset.origin !== clip.asset.origin || source.asset.id !== clip.asset.id) {
                progress({ kind: "indeterminate", label: `正在读取素材 ${index + 1} / ${layout.length}…` });
                if (source) await encoder.deleteFile("source");
                await writeCutBlob(encoder, "source", await cutAssetBlob(clip.asset, key), signal);
                const { streams, tags } = await inspectCutFile(encoder, "source");
                if (!streams.some((stream) => stream.codec_type === "video")) throw new Error(`无法识别「${clip.asset.name}」的视频轨`);
                source = { asset: clip.asset, hasAudio: streams.some((stream) => stream.codec_type === "audio") };
                const origin = readSourceLabel(tags);
                if (origin) {
                    if (!label.Label) label.Label = origin.label;
                    if (!label.ContentProducer && !label.ProduceID) {
                        label.ContentProducer = origin.producer;
                        label.ProduceID = origin.id;
                    }
                }
            }
            const { hasAudio } = source;
            const inputs = clip.asset.still ? ["-i", "source"] : ["-ss", String(clip.inMs / 1000), "-i", "source"];
            if (!hasAudio) inputs.push("-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo");
            const seconds = (end - start) / 1000;
            const speed = clip.speed ?? 1;
            const { fadeIn, fadeOut, inStart, outEnd } = cutFadeWindow(clip);
            const videoFilters = [
                ...(clip.asset.still ? [`tpad=stop_mode=clone:stop_duration=${(clip.outMs - clip.inMs) / 1000}`] : []),
                `trim=duration=${(clip.outMs - clip.inMs) / 1000}`,
                `setpts=(PTS-STARTPTS)/${speed}`,
                `fps=${CUT_FPS}`,
                `scale=${frame.width}:${frame.height}:force_original_aspect_ratio=decrease`,
                `pad=${frame.width}:${frame.height}:(ow-iw)/2:(oh-ih)/2`,
                "setsar=1",
            ];
            const audioFilters = sourceAudioFilters(clip, hasAudio);
            const seam = cutAudioSeam(cut.clips, index);
            audioFilters.push(...cutAudioFades(end - start, seam.fadeIn, seam.fadeOut));
            const framing = clip.framing;
            if (clip.framingKeys?.length) {
                const points = cutMotionPoints(clip);
                const zoom = motionExpression(points, "scale");
                const x = motionExpression(points, "x");
                const y = motionExpression(points, "y");
                videoFilters.push(`zoompan=z='${zoom}':x='iw*((zoom-1)/2-(${x})/100)/zoom':y='ih*((zoom-1)/2-(${y})/100)/zoom':d=1:s=${frame.width}x${frame.height}:fps=${CUT_FPS}`, "setsar=1");
            } else if (framing && framing.scale > 1) {
                videoFilters.push(`crop=trunc(iw/${framing.scale}/2)*2:trunc(ih/${framing.scale}/2)*2:(iw-ow)*${(framing.panX + 1) / 2}:(ih-oh)*${(framing.panY + 1) / 2}`, `scale=${frame.width}:${frame.height}`, "setsar=1");
            }
            const fadeClockShift = Math.max(0, fadeIn ? -inStart : 0, fadeOut ? fadeOut - outEnd : 0) / 1000;
            if (fadeClockShift) {
                videoFilters.push("settb=1/1000", `setpts=PTS+${fadeClockShift}/TB`);
                audioFilters.push(`asetpts=PTS+${fadeClockShift}/TB`);
            }
            const fadeFilters = [];
            if (fadeIn) fadeFilters.push(`fade=t=in:st=${fadeClockShift + inStart / 1000}:d=${fadeIn / 1000}`);
            if (fadeOut) fadeFilters.push(`fade=t=out:st=${fadeClockShift + (outEnd - fadeOut) / 1000}:d=${fadeOut / 1000}`);
            videoFilters.push(...fadeFilters);
            audioFilters.push(...fadeFilters.map((filter) => `a${filter}`));
            if (fadeClockShift) {
                videoFilters.push("setpts=PTS-STARTPTS");
                audioFilters.push("asetpts=PTS-STARTPTS");
            }
            const scale = videoFilters.join(",");
            const part = `part-${index}.mkv`;
            const args = [
                "-y",
                ...inputs,
                ...(audioOnly ? ["-vn"] : ["-map", "0:v:0", "-vf", scale]),
                "-map",
                `${hasAudio ? 0 : 1}:a:0`,
                "-af",
                audioFilters.join(","),
                "-ar",
                "48000",
                "-ac",
                "2",
                "-c:a",
                "pcm_s16le",
                "-t",
                String(seconds),
                ...(audioOnly ? [] : ["-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast", "-threads", "1"]),
                part,
            ];
            const result = await encodeWithCutProgress(encoder, args, `编码${audioOnly ? "原声" : "画面"} ${index + 1} / ${layout.length}`, { start, end, total: length }, progress, signal);
            if (result !== 0) throw new Error(`无法编码「${clip.asset.name}」`);
            pendingParts.push({ file: part, duration: seconds });
            await flushParts();
        }
        await flushParts(true);
        await encoder.deleteFile("source");
        await encoder.writeFile("parts.txt", mergedParts.map((part) => `file '${part.file}'\nduration ${part.duration}`).join("\n"));
        const inputs = ["-f", "concat", "-safe", "0", "-i", "parts.txt"];
        const { filters, sources, audio } = cutAudioMix(cut, length);
        const overlay = cut.overlay;
        const showOverlay = !audioOnly && overlay && overlay.startMs < length;
        if (sources.length || showOverlay) progress({ kind: "indeterminate", label: "正在读取音轨和叠加素材…" });
        for (const [index, asset] of sources.entries()) {
            signal.throwIfAborted();
            const file = `audio-${index}`;
            await writeCutBlob(encoder, file, await cutAssetBlob(asset, key), signal);
            inputs.push("-i", file);
        }
        let picture = "0:v:0";
        if (showOverlay) {
            const { x, y } = overlayPosition(overlay);
            const boxWidth = 2 * Math.round((frame.width * overlay.scale) / 2);
            const boxHeight = 2 * Math.round((frame.height * overlay.scale) / 2);
            const begin = overlay.startMs / 1000;
            await writeCutBlob(encoder, "inset", await cutAssetBlob(overlay.asset, key), signal);
            inputs.push("-i", "inset");
            const hold = overlay.asset.still ? `tpad=stop_mode=clone:stop_duration=${overlay.durationMs / 1000},` : "";
            filters.push(
                `[${1 + sources.length}:v:0]${hold}trim=duration=${overlay.durationMs / 1000},setpts=PTS-STARTPTS+${begin}/TB,scale=${boxWidth}:${boxHeight}:force_original_aspect_ratio=decrease,setsar=1[pip];[0:v:0][pip]overlay=x=${frame.width * x + boxWidth / 2}-overlay_w/2:y=${frame.height * y + boxHeight / 2}-overlay_h/2:enable='gte(t,${begin})*lt(t,${begin + overlay.durationMs / 1000})':eof_action=pass:repeatlast=0[picture]`,
            );
            picture = "[picture]";
        }
        const cues = cutCaptionTrack(cut);
        if (!audioOnly && cues.some((cue) => cue.startMs < length)) {
            progress({ kind: "indeterminate", label: "正在合成字幕轨…" });
            await writeCaptionSequence(encoder, cues, length, frame, signal, cut.captionStyle);
            const index = 1 + sources.length + Number(Boolean(showOverlay));
            inputs.push("-f", "concat", "-safe", "0", "-i", "captions.txt");
            filters.push(`${showOverlay ? picture : "[0:v:0]"}[${index}:v]overlay[captioned]`);
            picture = "[captioned]";
        }
        signal.throwIfAborted();
        if (!label.Label) label.Label = "1";
        const args = [
            "-y",
            ...inputs,
            ...(filters.length ? ["-filter_complex", filters.join(";")] : []),
            ...(audioOnly ? ["-vn"] : ["-map", picture]),
            "-map",
            audio,
            ...(audioOnly ? [] : picture !== "0:v:0" ? ["-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast", "-threads", "1"] : ["-c:v", "copy"]),
            "-c:a",
            "aac",
            "-b:a",
            "160k",
            "-ar",
            "48000",
            "-ac",
            "2",
            "-t",
            String(length / 1000),
            "-map_metadata",
            "-1",
            "-metadata",
            `AIGC=${JSON.stringify(label)}`,
            "-metadata",
            "comment=AI生成合成内容",
            "-movflags",
            "+faststart+use_metadata_tags",
            "cut.mp4",
        ];
        const result = await encodeWithCutProgress(encoder, args, audioOnly ? "正在合并音轨…" : "正在合并音轨与画面…", { start: 0, end: length, total: length }, progress, signal);
        if (result !== 0) throw new Error("MP4 封装失败");
        await encoder.deleteFile("parts.txt");
        for (const part of mergedParts) await encoder.deleteFile(part.file);
        progress({ kind: "indeterminate", label: "正在校验导出文件…" });
        const { durationMs } = await inspectCutFile(encoder, "cut.mp4");
        if (!Number.isSafeInteger(durationMs) || durationMs <= 0) throw new Error("无法确认本机导出文件的时长");
        return { blob: new Blob([(await encoder.readFile("cut.mp4")) as BlobPart], { type: audioOnly ? "audio/mp4" : "video/mp4" }), durationMs };
    });
}

function readSourceLabel(tags?: Record<string, string>) {
    const raw = Object.entries(tags || {}).find(([key]) => key.toLowerCase() === "aigc")?.[1];
    if (!raw) return;
    try {
        const fields = Object.entries(JSON.parse(raw) as Record<string, unknown>);
        function field(name: string) {
            const value = fields.find(([key]) => key.toLowerCase() === name)?.[1];
            return typeof value === "string" || typeof value === "number" ? String(value).trim().slice(0, 256) : "";
        }
        return { label: field("label"), producer: field("contentproducer"), id: field("produceid") };
    } catch {
        return undefined;
    }
}
