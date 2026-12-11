export type VoicePreset = { id: string; name: string; description: string; gender: "female" | "male"; durationMs: number };
export const VOICE_PRESETS: readonly VoicePreset[] = [
    { id: "warm-female", name: "温柔知性", description: "女声 · 温暖自然", gender: "female", durationMs: 4056 },
    { id: "bright-female", name: "清甜活力", description: "女声 · 明亮轻盈", gender: "female", durationMs: 4056 },
    { id: "professional-female", name: "成熟专业", description: "女声 · 从容清晰", gender: "female", durationMs: 4056 },
    { id: "magnetic-male", name: "沉稳磁性", description: "男声 · 温暖低音", gender: "male", durationMs: 4056 },
    { id: "clear-male", name: "清朗青年", description: "男声 · 明快自然", gender: "male", durationMs: 4056 },
    { id: "friendly-male", name: "亲和讲解", description: "男声 · 平稳亲切", gender: "male", durationMs: 4056 },
];
export function voicePresetUrl(preset: VoicePreset) {
    return `/audio/voice-presets/${preset.id}.mp3`;
}
export function voicePresetFileName(preset: VoicePreset) {
    return `推荐音色-${preset.name}.mp3`;
}
export function voicePresetDisabledReason(preset: VoicePreset, remainingSlots: number, remainingMs: number, selectedNames: readonly string[]) {
    if (selectedNames.includes(voicePresetFileName(preset))) return "这段音色已添加";
    if (remainingSlots < 1) return "参考音色数量已达当前模型上限";
    if (preset.durationMs > remainingMs + 50) return "参考音色合计时长超过当前模型上限";
    return "";
}
export async function voicePresetFile(preset: VoicePreset) {
    const response = await fetch(voicePresetUrl(preset), { credentials: "same-origin" });
    if (!response.ok) throw new Error("音色文件加载失败，请稍后重试");
    const blob = await response.blob();
    if (blob.size < 2000 || !/^audio\//i.test(blob.type)) throw new Error("音色文件无效，请稍后重试");
    return new File([blob], voicePresetFileName(preset), { type: "audio/mpeg" });
}
