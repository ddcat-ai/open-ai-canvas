import assert from "node:assert/strict";
import { test } from "node:test";

import type { DramaSettingsPreset } from "@/services/api/drama-settings-presets";
import { DRAMA_PRESET_FILE_MAX_BYTES, parseDramaSettingsPresetFile, previewDramaSettingsPreset, serializeDramaSettingsPresetFile } from "./settings-presets";
import { DEFAULT_STORYBOARD } from "./storyboard";

const portable: Omit<DramaSettingsPreset, "id"> = {
    name: "对白驱动",
    createdAt: "2026-03-11T09:04:11.381721+08:00",
    updatedAt: "2026-04-11T09:04:11Z",
    settings: {
        language: "普通话",
        styleName: "写实",
        stylePrompt: "自然光",
        aspectRatio: "9:16",
        episodeMode: "chapter",
        chaptersPerEpisode: 2,
        episodeSeconds: 85,
        novelDialogueMode: "adapted",
        assets: { mode: "portrait", characterRatio: "3:4", characterPrompt: "{{角色名称}}，正面", scenePrompt: "{{场景设定}}", propResolution: "1.5k" },
        storyboard: { ...DEFAULT_STORYBOARD, cameraMotion: 2, dialogue: "custom", speechRate: 3.8 },
        scriptSkill: { skillId: "camera", skillName: "镜头", path: "references/shot-craft.md" },
        models: { text: { logicalModelId: "story-v1", label: "文本", priceLabel: "按量" }, image: {}, video: { channelId: "studio", modelKey: "video-v1", label: "视频" } },
        textThinking: { script: "deep" },
        worldNotes: "辽东，早春。",
        mediaMode: "manual",
        reviewMode: "every",
        concurrency: 2,
        referenceLimit: 0,
    },
    budgetMicrocredits: 35_000_001,
};

test("shareable JSON round-trips a typed snapshot without account, work or database fields", () => {
    const privateRow = { ...portable, id: "storage-id", userId: "private-account", projectId: "private-project", spentMicrocredits: 100 };
    const raw = serializeDramaSettingsPresetFile(privateRow);
    assert.deepEqual(JSON.parse(raw), { format: "yingce.drama-settings-preset", version: 1, ...portable });
    assert.deepEqual(parseDramaSettingsPresetFile(`\uFEFF${raw}`), portable);
});

test("import rejects wrong versions, unexpected project/provider data and malformed settings before applying", () => {
    const document = JSON.parse(serializeDramaSettingsPresetFile(portable));
    assert.throws(() => parseDramaSettingsPresetFile("{"), /JSON/);
    assert.throws(() => parseDramaSettingsPresetFile("剧".repeat(Math.ceil(DRAMA_PRESET_FILE_MAX_BYTES / 3))), /256 KiB/);
    for (const change of [
        { version: 2 },
        { format: "another-project" },
        { userId: "not-a-setting" },
        { name: "  " },
        { name: "剧".repeat(81) },
        { createdAt: 123 },
        { settings: [] },
        { settings: { ...portable.settings, language: undefined } },
        { settings: { ...portable.settings, storyboard: { ...portable.settings.storyboard, speechRate: 0 } } },
        { settings: { ...portable.settings, assets: { ...portable.settings.assets, scenePrompt: "{{未知变量}}" } } },
        { settings: { ...portable.settings, models: { ...portable.settings.models, text: { logicalModelId: "valid", personalChannel: true } } } },
        { settings: { ...portable.settings, models: { ...portable.settings.models, video: { channelId: "incomplete" } } } },
        { settings: { ...portable.settings, scriptSkill: { ...portable.settings.scriptSkill, path: "../other-package.md" } } },
        { settings: { ...portable.settings, worldNotes: null } },
        { budgetMicrocredits: -1 },
        { budgetMicrocredits: Number.MAX_SAFE_INTEGER + 1 },
    ])
        assert.throws(() => parseDramaSettingsPresetFile(JSON.stringify({ ...document, ...change })), /方案/);
});

test("preview applies only editable differences, shows exact balances and never mutates its inputs", () => {
    const current = structuredClone(portable);
    const other = structuredClone(portable);
    Object.assign(other.settings, { aspectRatio: "16:9", styleName: "水墨", stylePrompt: "纸纹", language: "粤语", episodeMode: "auto", chaptersPerEpisode: undefined });
    other.settings.storyboard.cameraMotion = 1;
    other.settings.models.text.logicalModelId = "story-v2";
    delete other.settings.scriptSkill;
    other.budgetMicrocredits = 0;
    const preview = previewDramaSettingsPreset(current, other, { canEditGrouping: false });
    assert.deepEqual(preview.skipped, ["作品画幅", "视觉风格", "对白语言", "分集方式"]);
    assert.equal(preview.settings.aspectRatio, "9:16");
    assert.equal(preview.settings.language, "普通话");
    assert.equal(preview.settings.stylePrompt, "自然光");
    assert.equal(preview.settings.episodeMode, "chapter");
    assert.equal(preview.settings.chaptersPerEpisode, 2);
    assert.equal(preview.settings.scriptSkill, undefined);
    assert.equal(preview.settings.storyboard.cameraMotion, 1);
    assert.equal(preview.budgetMicrocredits, 0);
    const rows = preview.groups.flatMap((group) => group.changes);
    assert.equal(rows.length, 4);
    assert.deepEqual(
        rows.find((row) => row.label === "预算上限"),
        { label: "预算上限", before: "35.000001 积分", after: "不限预算" },
    );
    assert.match(rows.find((row) => row.label === "默认文字模型")!.after, /story-v2/);
    assert.deepEqual(current, portable);
    assert.equal(other.settings.episodeMode, "auto");
});

test("editable novel grouping transfers when defined, and older or identical presets keep the draft intact", () => {
    const next = structuredClone(portable);
    next.settings.chaptersPerEpisode = 3;
    const allowed = previewDramaSettingsPreset(portable, next, { canEditGrouping: true });
    assert.equal(allowed.settings.chaptersPerEpisode, 3);
    assert.deepEqual(allowed.skipped, []);
    assert.deepEqual(
        allowed.groups.flatMap((group) => group.changes),
        [{ label: "分集方式", before: "每 2 章一集", after: "每 3 章一集" }],
    );
    delete next.settings.episodeMode;
    delete next.settings.chaptersPerEpisode;
    assert.equal(previewDramaSettingsPreset(portable, next, { canEditGrouping: true }).settings, portable.settings);
    assert.deepEqual(previewDramaSettingsPreset(portable, portable, { canEditGrouping: false }).groups, []);
});

test("an older preset inherits the work's sound mode even when other settings change", () => {
    const current = structuredClone(portable);
    current.settings.soundMode = "silent";
    const imported = parseDramaSettingsPresetFile(serializeDramaSettingsPresetFile(portable));
    imported.settings.episodeSeconds = 90;
    const preview = previewDramaSettingsPreset(current, imported, { canEditGrouping: true });
    assert.equal(preview.settings.soundMode, "silent");
    assert.deepEqual(
        preview.groups.flatMap((group) => group.changes.map(({ label }) => label)),
        ["单集时长"],
    );
    imported.settings.soundMode = "as_written";
    const explicit = previewDramaSettingsPreset(current, imported, { canEditGrouping: true });
    assert.equal(explicit.settings.soundMode, "as_written");
    assert.deepEqual(
        explicit.groups.flatMap((group) => group.changes.map(({ label }) => label)),
        ["单集时长", "视频声音"],
    );
});
