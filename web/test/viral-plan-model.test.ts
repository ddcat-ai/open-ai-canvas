import { expect, test } from "bun:test";
import type { VideoCapabilityConfig } from "@/lib/model-capabilities";
import type { ViralScript } from "@/services/api/viral-plan";
import {
    DEFAULT_VIRAL_OPTIONS,
    normalizeViralAnalysis,
    normalizeViralOptions,
    parseStoryNote,
    storyNote,
    parseViralScriptEdit,
    planViralSegments,
    viralDurationPresets,
    viralMaterialLimit,
    viralOptionsKey,
    viralPreviewSegments,
    viralScriptEditText,
    viralScriptPrompt,
    viralSubtitleSettings,
} from "@/pages/ecommerce/video/viral-plan-model";

test("restored scripts preview the server's extended cuts and bill complete requests", () => {
    const script = {
        id: "extended",
        extendedSeconds: 18,
        segmentSeconds: [8, 12],
        shots: [
            { start: 0, end: 8, visual: "说完整句台词" },
            { start: 8, end: 18, visual: "承接后续动作" },
        ],
    } as ViralScript;
    const restored = normalizeViralAnalysis({ batches: [{ scripts: [script] }] } as Parameters<typeof normalizeViralAnalysis>[0])?.batches[0].scripts[0];
    expect(restored?.extendedSeconds).toBe(18);
    expect(viralPreviewSegments(restored!.shots, restored!.extendedSeconds!, [8, 12], restored!.segmentSeconds)).toEqual([
        { start: 0, end: 8, seconds: 8 },
        { start: 8, end: 18, seconds: 12 },
    ]);
    expect(viralPreviewSegments(restored!.shots, restored!.extendedSeconds!, [12], restored!.segmentSeconds)).toEqual([
        { start: 0, end: 12, seconds: 12 },
        { start: 12, end: 18, seconds: 12 },
    ]);
    expect(viralPreviewSegments([{ start: 0, end: 18, visual: "连续对白", voiceover: "你好" }], 18, [12], [18])).toEqual([]);
});

test("switching to a 15-second model replans the real 50-second cut without splitting dialogue", () => {
    const ends = [4, 7, 12, 15, 18, 21.5, 24.5, 28, 31.5, 33.5, 36.5, 39.5, 43.5, 46, 48, 50];
    const voiced = new Set([0, 1, 2, 3, 4, 6, 7, 8, 12, 14]);
    const shots = ends.map((end, index) => ({ start: ends[index - 1] ?? 0, end, visual: `镜头 ${index + 1}`, voiceover: voiced.has(index) ? "你好" : "" }));
    const allowed = Array.from({ length: 12 }, (_, index) => index + 4);
    const expected = [
        { start: 0, end: 15, seconds: 15 },
        { start: 15, end: 28, seconds: 13 },
        { start: 28, end: 39, seconds: 11 },
        { start: 39, end: 50, seconds: 11 },
    ];
    expect(viralPreviewSegments(shots, 50, allowed, [28, 22])).toEqual(expected);
    expect(viralPreviewSegments(shots, 50, allowed)).toEqual(expected);
});

test("video direction survives draft recovery and changes planning identity", () => {
    const selected = { ...DEFAULT_VIRAL_OPTIONS, contentType: "种草类", filmingMethod: "桌拍", videoStyle: "高级感" };
    expect(normalizeViralOptions(selected)).toMatchObject({ contentType: "种草类", filmingMethod: "桌拍", videoStyle: "高级感" });
    for (const key of ["contentType", "filmingMethod", "videoStyle"] as const) {
        expect(viralOptionsKey(selected)).not.toBe(viralOptionsKey({ ...selected, [key]: "不限定" }));
    }
    expect(normalizeViralOptions({ contentType: "invalid" }).contentType).toBe("智能匹配");
});

test("options key ignores description key order", () => {
    const local = { ...DEFAULT_VIRAL_OPTIONS, descriptions: { b: "2", a: "1" } };
    const server = { ...DEFAULT_VIRAL_OPTIONS, stage: "script" as const, descriptions: { a: "1", b: "2" } };
    expect(viralOptionsKey(local)).toBe(viralOptionsKey(server));
    expect(viralOptionsKey(local)).not.toBe(viralOptionsKey({ ...server, descriptions: { a: "1" } }));
});

test("drama style survives draft round-trip and invalidates changed planning", () => {
    const draft = normalizeViralOptions({ ...DEFAULT_VIRAL_OPTIONS, format: "drama-commerce", dramaStyle: "family-warmth" });
    expect(normalizeViralOptions(JSON.parse(JSON.stringify(draft))).dramaStyle).toBe("family-warmth");
    expect(viralOptionsKey(draft)).not.toBe(viralOptionsKey({ ...draft, dramaStyle: "mystery-twist" }));
    expect(normalizeViralOptions({ ...draft, format: "talking-sell" }).dramaStyle).toBe("");
    expect(normalizeViralOptions({ format: "drama-commerce" }).dramaStyle).toBe("");
});

test("old cached drafts are normalized", () => {
    const options = normalizeViralOptions({ language: "普通话", count: 9 } as never);
    expect(options.language).toBe("中文");
    expect(options.count).toBe(3);
    expect(options.scene).toBe("电商带货");
});

test("subtitles default off and stay tied to the selected script batch", () => {
    expect(DEFAULT_VIRAL_OPTIONS.subtitles).toBe(false);
    const enabled = normalizeViralOptions({ subtitles: true, subtitleStyle: "editorial" });
    expect(normalizeViralOptions({ subtitles: true, subtitleFont: "serif" }).subtitleFont).toBe("serif");
    expect(normalizeViralOptions({ subtitleFont: "system-font" as never }).subtitleFont).toBe("auto");
    expect(viralOptionsKey({ ...enabled, subtitleFont: "serif" })).not.toBe(viralOptionsKey(enabled));
    expect(viralOptionsKey(enabled)).not.toBe(viralOptionsKey(DEFAULT_VIRAL_OPTIONS));
    expect(viralSubtitleSettings({ subtitles: true, subtitleStyle: "editorial" } as never)).toMatchObject({ enabled: true, style: { value: "editorial" } });
    expect(viralSubtitleSettings({ subtitles: true, displayOnly: true, subtitleStyle: "editorial" } as never).enabled).toBe(false);
});

test("administrator limits replace hardcoded duration presets", () => {
    expect(viralDurationPresets(4)).toEqual([4]);
    expect(viralDurationPresets(45)).toEqual([5, 10, 15, 30, 45]);
    expect(viralDurationPresets(3600).at(-1)).toBe(3600);
});

test("image capacity follows actual capability", () => {
    const profile = (n: number) => ({ references: { maxImages: n } }) as VideoCapabilityConfig;
    expect(viralMaterialLimit()).toBe(0);
    expect(viralMaterialLimit(profile(9))).toBe(9);
    expect(viralMaterialLimit(profile(100))).toBe(100);
});

test("segments split at shot boundaries within model duration", () => {
    const bounds = [0, 3, 7, 12, 16, 20, 24, 30];
    const shots = bounds.slice(1).map((end, i) => ({ start: bounds[i], end, visual: "v", camera: "", voiceover: "", sound: "" }));
    const segments = planViralSegments(shots, 30, [5, 10, 15]);
    expect(segments.every((s) => [5, 10, 15].includes(s.seconds))).toBe(true);
    expect(segments[0].start).toBe(0);
    expect(segments.at(-1)!.end).toBe(30);
    expect(segments.every((s) => s.end - s.start <= 15)).toBe(true);
    expect(planViralSegments([], 12, [4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15])).toEqual([{ start: 0, end: 12, seconds: 12 }]);
});

test("segments follow each model's single-shot length", () => {
    const shots = [0, 8, 17, 26, 34, 45, 52].map((start, i, all) => ({ start, end: all[i + 1] ?? 60, camera: "", visual: "v", voiceover: "", sound: "" }));
    const range30 = Array.from({ length: 27 }, (_, i) => i + 4);
    // Seedance 2.5（4–30 秒）：60 秒只分两段，切在镜头边界上。
    const wide = planViralSegments(shots, 60, range30);
    expect(wide.length).toBe(2);
    expect(wide.every((s) => s.seconds === s.end - s.start && s.seconds <= 30)).toBe(true);
    // 30 秒以内一段直出，不拼接。
    expect(planViralSegments(shots, 30, range30)).toEqual([{ start: 0, end: 30, seconds: 30 }]);
    // 只能出 30 秒的模型：每段正好 30 秒，不会切成 26 秒再被补成 30 秒。
    expect(planViralSegments(shots, 60, [30])).toEqual([
        { start: 0, end: 30, seconds: 30 },
        { start: 30, end: 60, seconds: 30 },
    ]);
});

test("fixed duration models generate full tasks and trim the final segment", () => {
    const range = Array.from({ length: 12 }, (_, i) => i + 4);
    const segments = planViralSegments([], 43, range);
    expect(segments).toHaveLength(3);
    expect(segments.reduce((sum, segment) => sum + segment.seconds, 0)).toBe(43);
    expect(segments.at(-1)?.end).toBe(43);
    const fixed = planViralSegments([], 43, [5, 10, 15]);
    expect(fixed.map((segment) => segment.seconds)).toEqual([15, 15, 15]);
    expect(fixed.at(-1)).toEqual({ start: 30, end: 43, seconds: 15 });
    for (const total of [50, 60]) {
        expect(planViralSegments([], total, [15])).toHaveLength(4);
        expect(planViralSegments([], total, [15]).at(-1)?.end).toBe(total);
    }
    expect(planViralSegments([], 16, [6, 15]).map((segment) => segment.seconds)).toEqual([6, 6, 6]);
    expect(
        planViralSegments(
            [],
            50,
            Array.from({ length: 26 }, (_, i) => i + 5),
        ).map((segment) => segment.seconds),
    ).toEqual([30, 20]);
    expect(
        planViralSegments(
            [],
            60,
            Array.from({ length: 26 }, (_, i) => i + 5),
        ).map((segment) => segment.seconds),
    ).toEqual([30, 30]);
    expect(planViralSegments([], 3600, [4])).toEqual([]);
});

test("剧情笔记只显示一次相同开场，保留空行和独立开场", () => {
    const story = { title: "夏天", opening: "开窗", plot: "0–3秒 开窗\n3–15秒 阳光洒进来\n\n桌上有一杯水" };
    const note = storyNote(story);
    expect(note.match(/开窗/g)).toHaveLength(1);
    expect(parseStoryNote(note.replace("开窗", "关窗"))).toEqual({ ...story, opening: "关窗", plot: story.plot.replace("开窗", "关窗") });
    const separate = { ...story, opening: "特写窗台" };
    expect(parseStoryNote(storyNote(separate))).toEqual(separate);
    expect(parseStoryNote("新标题\r\n\r\n下雨了\r\n\r\n关窗")).toEqual({ title: "新标题", opening: "下雨了", plot: "下雨了\n\n关窗" });
    expect(() => parseStoryNote("只有标题")).toThrow("标题");
});

test("plain script editor retains evidence, shot order, and the 43-second timeline", () => {
    const script: ViralScript = {
        id: "script-43",
        title: "柠檬饮料",
        hook: "开盖",
        overview: ["保留包装文字"],
        sceneLighting: ["窗边"],
        alignment: [],
        forbidden: ["不加字幕"],
        shots: [
            { start: 0, end: 3, evidence: "@图片1 标签", framing: "特写", camera: "慢推", visual: "打开瓶盖", delivery: "轻快", voiceover: "开盖试试", sound: "瓶盖声" },
            { start: 3, end: 43, evidence: "", framing: "", delivery: "", camera: "", visual: "倒入杯中", voiceover: "", sound: "倒水声" },
        ],
    };
    const value = viralScriptEditText(script);
    expect(parseViralScriptEdit(value, script.id, 43)).toEqual(script);
    const note = viralScriptEditText(script, true);
    expect(note).not.toContain("##");
    expect(note).not.toContain("口播：\n");
    const changed = parseViralScriptEdit(note.replace("倒入杯中", "慢慢倒入\n杯中"), script.id, 43, true);
    expect(changed.shots[1].visual).toBe("慢慢倒入\n杯中");
    expect(changed.shots[0]).toEqual(script.shots[0]);
    expect(changed.forbidden).toEqual(script.forbidden);
    expect(() => parseViralScriptEdit(note.replace("3–43 秒", "4–43 秒"), script.id, 43, true)).toThrow("首尾相接");
    expect(() => parseViralScriptEdit(value.replace("3–43 秒", "3–42 秒"), script.id, 43)).toThrow("镜头须完整覆盖 43 秒");
});

test("director, performance, and motivated handoffs survive script editing", () => {
    const script: ViralScript = {
        id: "directed",
        title: "清爽饮料",
        hook: "气泡声切入",
        overview: [],
        sceneLighting: [],
        alignment: [],
        forbidden: [],
        director: { tone: "清爽克制", pacing: "先快后稳", hookFirstFrame: "瓶身已在倾倒", hookBy3s: "气泡声引出商品", hookProductLink: "@图片1 标签与瓶身一致", hookPayoff: "随后展示入杯状态", propPolicy: "杯子用于承接饮料" },
        shots: [
            {
                start: 0,
                end: 2,
                evidence: "@图片1 标签",
                visual: "@图片1 瓶身倾倒",
                camera: "近景",
                framing: "特写",
                performance: "注视杯口并控制手腕",
                delivery: "对镜头轻声说，短停顿",
                voiceover: "听气泡声。",
                sound: "真实倒液声",
                transition: "液面圆弧匹配下一镜",
            },
            { start: 2, end: 4, evidence: "杯中气泡", visual: "观察液面", camera: "固定", framing: "近景", performance: "看见气泡后放松眉眼", delivery: "自然收尾", voiceover: "看得到细气泡。", sound: "杯声", transition: "收在瓶身标签" },
        ],
    };
    const value = viralScriptEditText(script);
    expect(parseViralScriptEdit(value, script.id, 4)).toEqual(script);
    expect(viralScriptPrompt(script)).toContain("导演设计");
    expect(viralScriptPrompt(script)).toContain("液面圆弧匹配下一镜");
});

test("segment prompt keeps only its own shots with relative timing", () => {
    const script: ViralScript = {
        id: "s",
        title: "t",
        hook: "",
        overview: ["画面要求：无字幕"],
        sceneLighting: [],
        alignment: ["参考[钩子] → 本商品：@图片1"],
        forbidden: ["不要水印"],
        shots: [
            { start: 0, end: 10, visual: "@图片1 开场", camera: "", voiceover: "", sound: "" },
            { start: 10, end: 20, visual: "@图片2 特写", camera: "近景", voiceover: "看细节", sound: "" },
        ],
    };
    const prompt = viralScriptPrompt(script, { start: 10, end: 20, seconds: 10 }, 1, 2);
    expect(prompt).toContain("0-10秒 【近景】 @图片2 特写");
    expect(prompt).not.toContain("@图片1 开场");
    expect(prompt).toContain("第 2/2 段");
});

test("narrative survives editing and platform survives recovery", () => {
    const script: ViralScript = {
        id: "pain",
        title: "解决阻碍",
        hook: "",
        overview: [],
        sceneLighting: [],
        alignment: [],
        forbidden: [],
        shots: [{ start: 0, end: 4, visual: "@图片1 打开杯盖", camera: "近景", voiceover: "", sound: "" }],
        narrative: [
            { role: "具体阻碍", shot: 1, action: "角色拧动旧杯盖时停下动作" },
            { role: "解决动作", shot: 1, action: "对准新杯盖的卡扣轻轻按开" },
            { role: "可见变化", shot: 1, action: "杯盖已打开，角色顺手倒水" },
        ],
    };
    const parsed = parseViralScriptEdit(viralScriptEditText(script), script.id, 4);
    expect(parsed.narrative).toEqual(script.narrative);
    expect(normalizeViralOptions({ platform: "小红书", format: "pain-solve", mode: "studio" }).platform).toBe("小红书");
    expect(viralOptionsKey({ platform: "抖音" })).not.toBe(viralOptionsKey({ platform: "小红书" }));
});

test("opening style, edit style, text design and overlays survive script editing", () => {
    const script: ViralScript = {
        id: "designed",
        title: "三秒速溶",
        hook: "粉末入水即化",
        overview: [],
        sceneLighting: [],
        alignment: [],
        forbidden: [],
        director: {
            tone: "明快",
            pacing: "前快后稳",
            openingStyle: "结果先行，手把@图片1怼到镜头前",
            hookFirstFrame: "粉末正落入水中",
            hookBy3s: "两秒内完全化开",
            hookProductLink: "@图片1 包装",
            hookPayoff: "第三镜端杯喝",
            editStyle: "卡点快切，动作匹配与声音先行",
            propPolicy: "只用水杯",
        },
        textDesign: { font: "sans-black", primary: "#FFFFFF", accent: "#E60012", layout: "顶部标题，右上标签", reason: "红色包装，促销感" },
        shots: [
            { start: 0, end: 2, evidence: "", framing: "", delivery: "", visual: "@图片1 入画", camera: "急推", voiceover: "", sound: "倒水声", performance: "无人出镜", transition: "水花遮挡", overlay: "3秒就化开？", overlayPosition: "center" },
            { start: 2, end: 4, evidence: "", framing: "", delivery: "", visual: "端杯", camera: "固定", voiceover: "", sound: "", performance: "无人出镜", transition: "收束", overlay: "", overlayPosition: "" },
        ],
    };
    const value = viralScriptEditText(script);
    expect(value).toContain("字体：粗黑");
    const plain = parseViralScriptEdit(viralScriptEditText(script, true), script.id, 4, true);
    expect(plain.textDesign).toEqual(script.textDesign);
    expect(plain.shots[0]).toEqual(script.shots[0]);
    expect(value).toContain("花字位置：居中");
    expect(parseViralScriptEdit(value, script.id, 4)).toEqual(script);
    expect(() => parseViralScriptEdit(value.replace("花字位置：居中", "花字位置：底部"), script.id, 4)).toThrow("花字位置");
    const prompt = viralScriptPrompt(script);
    expect(prompt).toContain("开场出现方式：结果先行");
    expect(prompt).toContain("剪辑方式：卡点快切");
    expect(prompt).toContain("居中区域背景保持干净");
    expect(prompt).not.toContain("3秒就化开");
    const later = viralScriptPrompt(script, { start: 2, end: 4, seconds: 2 }, 1, 2);
    expect(later).not.toContain("开场出现方式");
    expect(later).toContain("剪辑方式");
});

test("text overlays default on and older director plans stay editable", () => {
    expect(DEFAULT_VIRAL_OPTIONS.textOverlays).toBe(true);
    expect(normalizeViralOptions({}).textOverlays).toBe(true);
    expect(normalizeViralOptions({ textOverlays: false }).textOverlays).toBe(false);
    expect(viralOptionsKey({ ...DEFAULT_VIRAL_OPTIONS, textOverlays: false })).not.toBe(viralOptionsKey(DEFAULT_VIRAL_OPTIONS));
    expect(viralSubtitleSettings({ textOverlays: true } as never).overlays).toBe(true);
});
