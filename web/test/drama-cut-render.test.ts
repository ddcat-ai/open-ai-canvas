import { expect, test } from "bun:test";
import { fileURLToPath } from "node:url";
import { runInNewContext } from "node:vm";
import { wholeClip, type EpisodeCut } from "../src/lib/drama/episode-cut";
import type { CutRenderProgress, renderEpisodeCut } from "../src/services/drama-cut-render";

const compiled = await Bun.build({
    entrypoints: [fileURLToPath(new URL("../src/services/drama-cut-render.ts", import.meta.url))],
    target: "browser",
    format: "cjs",
    plugins: [
        {
            name: "cut-render-test-boundaries",
            setup(build) {
                build.onResolve({ filter: /^(@ffmpeg\/|\.\/drama-cut-media$)/ }, ({ path }) => ({ path, namespace: "render-boundary" }));
                build.onLoad({ filter: /.*/, namespace: "render-boundary" }, ({ path }) => ({
                    loader: "js",
                    contents: path === "@ffmpeg/ffmpeg" ? "export const FFmpeg = globalThis.FFmpeg;" : path === "./drama-cut-media" ? "export const cutAssetBlob = globalThis.cutAssetBlob;" : "export default '/ffmpeg-test-asset';",
                }));
            },
        },
    ],
});
if (!compiled.success) throw new AggregateError(compiled.logs, "Could not compile the cut export service");
const renderer = await compiled.outputs[0].text();

const first = { id: "first", name: "镜头一", origin: "episode" as const, durationMs: 6000 };
const second = { ...first, id: "second", name: "镜头二" };
const cut: EpisodeCut = {
    clips: [
        { ...wholeClip(first, "clip-1"), inMs: 1000, outMs: 3000, speed: 2 },
        { ...wholeClip(second, "clip-2"), outMs: 3000 },
    ],
    music: null,
};

type SendProgress = (time: number, elapsed: number) => void;

function setup(encode: (file: string, report: SendProgress) => number | Promise<number> = () => 0, read = async () => new Blob(["video"])) {
    const commands: string[] = [];
    const updates: CutRenderProgress[] = [];
    const listeners = new Set<(event: { time: number; progress: number }) => void>();
    const controller = new AbortController();
    let now = 0;
    let stops = 0;
    class FFmpeg {
        private rejectCommand?: (error: Error) => void;
        async load() {}
        async writeFile(file: string) {
            commands.push(`write:${file}`);
        }
        async deleteFile() {}
        async ffprobe() {}
        async readFile(file: string) {
            return file === "info.json" ? '{"streams":[{"codec_type":"video"},{"codec_type":"audio"}],"format":{"duration":"4"}}' : new Uint8Array([1]);
        }
        on(_event: "progress", callback: (event: { time: number; progress: number }) => void) {
            listeners.add(callback);
        }
        off(_event: "progress", callback: (event: { time: number; progress: number }) => void) {
            listeners.delete(callback);
        }
        async exec(args: string[]) {
            const file = args.at(-1)!;
            commands.push(`encode:${file}`);
            try {
                return await new Promise<number>((resolve, reject) => {
                    this.rejectCommand = reject;
                    Promise.resolve(
                        encode(file, (time, elapsed) => {
                            now += elapsed;
                            listeners.forEach((listener) => listener({ time, progress: 1 }));
                        }),
                    ).then(resolve, reject);
                });
            } finally {
                this.rejectCommand = undefined;
            }
        }
        terminate() {
            stops++;
            this.rejectCommand?.(new Error("FFmpeg terminated"));
        }
    }
    const module = { exports: {} as { renderEpisodeCut: typeof renderEpisodeCut } };
    runInNewContext(renderer, { module, FFmpeg, cutAssetBlob: read, crypto, Blob, Uint8Array, performance: { now: () => now } });
    return { controller, commands, updates, listeners, stops: () => stops, render: () => module.exports.renderEpisodeCut(cut, "key", "9:16", controller.signal, (state) => updates.push(state)) };
}

function measured(updates: CutRenderProgress[], label: string) {
    return updates.flatMap((state) => (state.kind === "determinate" && state.label.includes(label) ? [state.percent] : []));
}

test("导出基于目标时长与 FFmpeg 输出时间报告进度，读取素材时显示阶段状态", async () => {
    const job = setup((file, report) => {
        if (file === "part-0.mkv") {
            report(NaN, 251);
            report(400_000, 0);
            report(600_000, 20);
            report(200_000, 251);
        } else if (file === "part-1.mkv") {
            report(1_000_000, 251);
        } else {
            report(2_000_000, 251);
            report(5_000_000, 251);
        }
        return 0;
    });
    const output = await job.render();
    expect(output.durationMs).toBe(4000);
    expect(output.blob.type).toBe("video/mp4");
    expect(job.updates.filter((state) => state.kind === "indeterminate").map((state) => state.label)).toEqual(["正在载入本机编码器…", "正在读取素材 1 / 2…", "正在读取素材 2 / 2…", "正在校验导出文件…"]);
    expect(measured(job.updates, "编码画面 1 / 2")).toEqual([0, 10, 25]);
    expect(measured(job.updates, "编码画面 2 / 2")).toEqual([25, 50, 100]);
    expect(measured(job.updates, "合并音轨与画面")).toEqual([0, 50, 99, 100]);
    expect(job.listeners.size).toBe(0);
    expect(job.stops()).toBe(1);
});

test("编码失败保留真实错误并解除进度监听", async () => {
    const job = setup((_file, report) => {
        report(400_000, 251);
        return 1;
    });
    await expect(job.render()).rejects.toThrow("无法编码「镜头一」");
    expect(measured(job.updates, "编码画面")).toEqual([0, 10]);
    expect(job.listeners.size).toBe(0);
    expect(job.stops()).toBe(1);
});

test("读取共享素材时取消会立即结束导出，稍后收到素材不会写进编码器", async () => {
    const requested = Promise.withResolvers<void>();
    const blob = Promise.withResolvers<Blob>();
    const job = setup(undefined, () => {
        requested.resolve();
        return blob.promise;
    });
    const result = job.render();
    await requested.promise;
    job.controller.abort();
    await expect(result).rejects.toBe(job.controller.signal.reason);
    blob.resolve(new Blob(["late video"]));
    await Promise.resolve();
    expect(job.commands).toEqual([]);
    expect(job.updates.at(-1)).toEqual({ kind: "indeterminate", label: "正在读取素材 1 / 2…" });
    expect(job.stops()).toBe(1);
});

test("编码期间取消保留 AbortSignal 原因并解除监听", async () => {
    const started = Promise.withResolvers<void>();
    const job = setup(() => {
        started.resolve();
        return new Promise(() => {});
    });
    const result = job.render();
    await started.promise;
    expect(job.listeners.size).toBe(1);
    job.controller.abort();
    await expect(result).rejects.toBe(job.controller.signal.reason);
    expect(measured(job.updates, "编码画面")).toEqual([0]);
    expect(job.listeners.size).toBe(0);
    expect(job.stops()).toBe(1);
});
