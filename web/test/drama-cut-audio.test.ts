import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { runInNewContext } from "node:vm";
import { cutAudioFades, cutAudioMix, cutAudioSeam, needsCutMixdown, sourceAudioFilters } from "../src/lib/drama/cut-audio";
import { applyCutEdit, wholeClip, type CutAudioLayer, type EpisodeCut } from "../src/lib/drama/episode-cut";

const asset = { id: "original", name: "片段", origin: "file" as const, durationMs: 2000 };
const clip = wholeClip(asset, "one");
const cut: EpisodeCut = { clips: [clip, { ...clip, id: "two" }], music: null };

test("旧剪辑保留原声，接缝只属于选中的入点，拆镜不增加处理边界", () => {
    expect(cutAudioMix(cut, 4000)).toEqual({ sources: [], filters: [], audio: "0:a:0" });
    expect(needsCutMixdown(cut)).toBe(false);
    const edit = applyCutEdit(cut, { type: "sourceAudio", id: "two", field: "softenJoin", enabled: true });
    const split = applyCutEdit(edit, { type: "split", id: "two", offsetMs: 200, newId: "three" });
    expect(split.clips.map((_, index) => cutAudioSeam(split.clips, index))).toEqual([
        { fadeIn: 0, fadeOut: 40 },
        { fadeIn: 40, fadeOut: 0 },
        { fadeIn: 0, fadeOut: 0 },
    ]);
    expect(needsCutMixdown(split)).toBe(true);
});

test("独立配音和环境声各有起点，静音、越界或没有独立配音时不使用闪避", () => {
    const layer: CutAudioLayer = { id: "speech", asset, role: "voice", volume: 1, startMs: 500 };
    const withVoice = applyCutEdit({ ...cut, music: { asset, startMs: 0, volume: 0.3, duckVoice: true } }, { type: "audioLayer", layer });
    expect(JSON.parse(JSON.stringify(withVoice))).toEqual(withVoice);
    expect(cutAudioMix(withVoice, 2000).filters.join(";")).toContain("sidechaincompress");
    for (const change of [{ startMs: 2000 }, { volume: 0 }, { role: "ambience" as const }]) {
        const updated = applyCutEdit(withVoice, { type: "audioLayer", layer: { ...layer, ...change } });
        expect(cutAudioMix(updated, 2000).filters.join(";")).not.toContain("sidechaincompress");
        expect(updated.audioLayers).toHaveLength(1);
    }
    expect(applyCutEdit(withVoice, { type: "removeAudioLayer", id: layer.id }).audioLayers).toEqual([]);
});

test("项目自带 WASM 实测接缝时长、响度、配乐淡化与随独立人声压低再恢复", async () => {
    const require = createRequire(import.meta.url);
    const module = {
        exports: null as unknown as (
            config: Record<string, unknown>,
        ) => Promise<{ exec: (...args: string[]) => number; reset: () => void; setLogger: (log: (line: { message: string }) => void) => void; FS: { readFile: (path: string) => Uint8Array; writeFile: (path: string, bytes: Uint8Array) => void } }>,
    };
    runInNewContext(readFileSync(require.resolve("@ffmpeg/core"), "utf8"), {
        module,
        exports: {},
        self: { location: { href: "http://localhost/worker.js" } },
        console,
        performance,
        TextDecoder,
        TextEncoder,
        WebAssembly,
        Uint8Array,
        setTimeout,
        clearTimeout,
    });
    const core = await module.exports({ wasmBinary: readFileSync(require.resolve("@ffmpeg/core/wasm")) });
    let log: string[] = [];
    core.setLogger(({ message }) => log.push(message));
    function encode(args: string[]) {
        core.reset();
        log = [];
        expect(core.exec("-hide_banner", "-y", ...args), log.join("\n")).toBe(0);
    }
    function samples(file: string) {
        const bytes = core.FS.readFile(file);
        return new Float32Array(bytes.buffer, bytes.byteOffset, bytes.length / 4);
    }
    function amplitude(pcm: Float32Array, frequency: number, start: number, duration: number) {
        const from = Math.round(start * 48000);
        const count = Math.round(duration * 48000);
        let cosine = 0,
            sine = 0;
        for (let index = from; index < from + count; index++) {
            const phase = (2 * Math.PI * frequency * index) / 48000;
            cosine += pcm[index] * Math.cos(phase);
            sine += pcm[index] * Math.sin(phase);
        }
        return (2 * Math.hypot(cosine, sine)) / count;
    }
    function tone(name: string, hz: number, level: number, active: (time: number) => boolean) {
        const data = new Float32Array(96000);
        for (let index = 0; index < data.length; index++) {
            const time = index / 48000;
            if (active(time)) data[index] = Math.sin(2 * Math.PI * hz * time) * level;
        }
        core.FS.writeFile(name, new Uint8Array(data.buffer));
    }
    const input = (name: string) => ["-f", "f32le", "-ar", "48000", "-ac", "1", "-i", name];
    const output = (name: string) => ["-ar", "48000", "-ac", "1", "-f", "f32le", name];
    tone("silence", 100, 0, () => false);
    tone("music", 250, 0.1, () => true);
    tone("voice", 1300, 0.45, (time) => time > 0.2 && time < 0.7);
    const graph = cutAudioMix({ ...cut, music: { asset, startMs: 0, volume: 1, fadeMs: 180, duckVoice: true }, audioLayers: [{ id: "voice", role: "voice", asset, startMs: 400, volume: 1 }] }, 2000);
    encode([...input("silence"), ...input("music"), ...input("voice"), "-filter_complex", graph.filters.join(";"), "-map", graph.audio, ...output("mix")]);
    const mix = samples("mix");
    expect(mix.length).toBe(96000);
    const clear = amplitude(mix, 250, 0.3, 0.08);
    expect(amplitude(mix, 250, 0, 0.04)).toBeLessThan(clear * 0.35);
    expect(amplitude(mix, 250, 0.82, 0.1)).toBeLessThan(clear * 0.5);
    expect(amplitude(mix, 250, 1.68, 0.1)).toBeGreaterThan(clear * 0.8);
    expect(amplitude(mix, 250, 1.96, 0.04)).toBeLessThan(clear * 0.35);
    expect(amplitude(mix, 1300, 0.82, 0.1)).toBeGreaterThan(clear);
    const patched = { ...clip, matchLoudness: true };
    const filter = [...sourceAudioFilters(patched, true), ...cutAudioFades(2000, 0, 40)].join(",");
    for (const level of [0.025, 0.3]) {
        tone("take", 500, level, () => true);
        encode([...input("take"), "-af", filter, "-t", "2", ...output(`take-${level}`)]);
    }
    const quiet = samples("take-0.025"),
        loud = samples("take-0.3");
    expect(quiet.length).toBe(96000);
    expect(loud.length).toBe(96000);
    expect(Math.abs(20 * Math.log10(amplitude(loud, 500, 1, 0.1) / amplitude(quiet, 500, 1, 0.1)))).toBeLessThan(1);
    expect(amplitude(quiet, 500, 1.99, 0.01)).toBeLessThan(amplitude(quiet, 500, 1.9, 0.01) * 0.3);
    encode([...input("take"), "-c:a", "aac", "mono.m4a"]);
    encode(["-i", "mono.m4a", "-af", filter, "-t", "2", "-ar", "48000", "-ac", "2", "-f", "f32le", "stereo"]);
    expect(samples("stereo").length).toBe(96000 * 2);
});
