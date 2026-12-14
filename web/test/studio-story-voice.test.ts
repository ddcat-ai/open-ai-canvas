import { expect, test } from "bun:test";
import { initialStoryVoice, storyVoiceDelivery, storyVoiceRequest, studioStoryVoice } from "../src/pages/shop/script/library/studio-story-voice";

test("Seed-Audio 1.0 uses pure prompt voice design without forcing a narrator speaker", () => {
    const protocol = "doubao-streaming-tts";
    const model = "seed-audio-1.0";
    const text = "你好，这是试听。";
    expect(storyVoiceDelivery(protocol, model)).toBe("prompt");
    for (const gender of ["female", "male"] as const) {
        const result = storyVoiceRequest(protocol, model, text, { gender, instructions: "25岁都市年轻声线，情绪自然鲜明" });
        expect(result.prompt).toContain("25岁都市年轻声线");
        expect(result.prompt).toContain("干净无背景音");
        expect(result.prompt).toEndWith(`只说：「${text}」`);
        expect(result.audioInstructions).toBe("");
        expect(result.audioVoice).toBe("");
    }
    expect(storyVoiceRequest(protocol, model, text, { gender: "", instructions: "" }, "zh_female_zhixingnvsheng_mars_bigtts").audioVoice).toBe("");
    // Non-seed-audio Doubao models still select a speaker preset.
    expect(storyVoiceDelivery(protocol, "doubao-tts-2.0")).toBe("prompt-with-voice");
    expect(storyVoiceRequest(protocol, "doubao-tts-2.0", text, { gender: "female", instructions: "25岁年轻" }).audioVoice).toBe("zh_female_qingchezizi_uranus_bigtts");
});

test("studioStoryVoice builds distinct emotional character prompts without multi-character noise or phone distortion", () => {
    const plot =
        "0–3秒：早高峰地铁车厢嘈杂，报站和外放声音刺耳。客户要挂电话，林晓急得低声说：「别挂，给我十秒。」" +
        "3–10秒：旁边陈澈挑眉冷笑：「这就慌了？」" +
        "10–18秒：电话那头王姐催促：「你那边太吵，先挂了吧。」18–30秒：林晓戴上耳机后终于放松了。";

    const linxiao = studioStoryVoice(
        { name: "林晓", description: "26岁年轻职场女性，身穿米色针织衫", voiceGender: "female", voiceText: "别挂，给我十秒。", voicePrompt: "20多岁年轻女声，开头急促压低声音，后面放松舒缓" },
        plot,
    );
    const linReq = storyVoiceRequest("doubao-streaming-tts", "seed-audio-1.0", "别挂，给我十秒。", linxiao);
    expect(linReq.audioVoice).toBe("");
    expect(linReq.prompt).toContain("急促压低声音");
    expect(linReq.prompt).toContain("急得低声");
    expect(linReq.prompt).not.toContain("后面放松舒缓");
    expect(linReq.prompt).not.toContain("地铁车厢");
    expect(linReq.prompt).not.toContain("针织衫");
    expect(linReq.prompt).not.toContain("这就慌了");
    expect(linReq.prompt.match(/别挂，给我十秒/g)).toHaveLength(1);

    const chenche = studioStoryVoice(
        { name: "陈澈", description: "29岁自负男同事，靠在门边", voiceGender: "male", voiceText: "这就慌了？", voicePrompt: "20多岁男声，语速略快带轻佻挖苦" },
        plot,
    );
    const chenReq = storyVoiceRequest("doubao-streaming-tts", "seed-audio-1.0", "这就慌了？", chenche);
    expect(chenReq.audioVoice).toBe("");
    expect(chenReq.prompt).toContain("男声");
    expect(chenReq.prompt).toContain("轻佻挖苦");
    expect(chenReq.prompt).toContain("问句尾音");
    expect(chenReq.prompt).toEndWith("只说：「这就慌了？」");

    const wangjie = studioStoryVoice(
        { name: "王姐", description: "30多岁干练女客户，在画面外通电话", voiceGender: "female", voiceText: "你那边太吵，先挂了吧。", voicePrompt: "30多岁职业女声，语速干脆、职业冷静，带电话听筒质感" },
        plot,
    );
    const wangReq = storyVoiceRequest("doubao-streaming-tts", "seed-audio-1.0", "你那边太吵，先挂了吧。", wangjie);
    expect(wangReq.audioVoice).toBe("");
    expect(wangReq.prompt).not.toContain("电话听筒");
    expect(wangReq.prompt).toContain("30多岁职业女声");
    expect(wangReq.prompt).not.toBe(linReq.prompt);
});

test("initialStoryVoice infers gender for modern characters and keeps non-seed-audio fallbacks", () => {
    expect(initialStoryVoice({ name: "王姐", description: "干练女客户" }).gender).toBe("female");
    expect(initialStoryVoice({ name: "李叔", description: "老茶馆掌柜" }).gender).toBe("male");
    expect(initialStoryVoice({ name: "林晓", description: "她正与男客户通电话" }).gender).toBe("female");
    expect(storyVoiceRequest("minimax-speech", "speech-02", "你好", { gender: "", instructions: "" }, "female-chengshu").audioVoice).toBe("female-chengshu");
    expect(storyVoiceRequest("minimax-speech", "speech-02", "你好", { gender: "female", instructions: "22岁年轻少女" }).audioVoice).toBe("female-shaonv");
    expect(storyVoiceRequest("evolink-seed-audio", "seed-audio", "你好", { gender: "male", instructions: "声音清晰" }, "alloy").audioVoice).toBe("");
});
