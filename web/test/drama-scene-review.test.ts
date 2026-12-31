import { expect, test } from "bun:test";
import { reviewScriptScene } from "../src/lib/drama/scene-review";

function shot(segmentIndex: number, speaker: string, dialogue: string, durationMs = 3500) {
    return { segmentIndex, speaker, dialogue, durationMs };
}

test("同场的对手戏与短镜可跨剧情段核对，只出现一次并随剧本修改更新", () => {
    const meeting = [shot(0, "李浩", "库里还有多少？", 1500), shot(0, "", "", 1500), shot(1, "李浩", "先拨六十。", 1900), shot(1, "李浩", "开工。")];
    const notes = reviewScriptScene(meeting);
    expect(notes).toHaveLength(2);
    expect(notes[0]).toContain("3 个有台词的镜头都由李浩开口");
    expect(notes[1]).toContain("4 镜中有 3 镜不足 2 秒");
    const response = meeting.map((item, index) => (index === 2 ? { ...item, speaker: "局长", durationMs: 2000 } : item));
    expect(reviewScriptScene(response)).toEqual([]);
});

test("单段已有的提醒不重报，旁白、独白标记和留白不触发对手戏提示", () => {
    const oneSegment = [shot(1, "李浩", "一。", 1500), shot(1, "李浩", "二。", 1500), shot(1, "李浩", "三。", 1500), shot(2, "", "")];
    expect(reviewScriptScene(oneSegment)).toEqual([]);
    for (const source of ["旁白", "画外音", "内心独白", ""]) {
        expect(reviewScriptScene([shot(1, source, "春。"), shot(1, source, "夏。"), shot(2, source, "秋。")])).toEqual([]);
    }
    expect(reviewScriptScene([shot(0, "李浩", ""), shot(1, "", " "), shot(2, "", "")])).toEqual([]);
});
