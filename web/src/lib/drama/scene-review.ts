import type { DramaShot } from "@/services/api/drama";

type ReviewShot = Pick<DramaShot, "dialogue" | "speaker" | "durationMs" | "segmentIndex">;

function spansSegments(shots: readonly ReviewShot[]) {
    return shots.some((shot) => shot.segmentIndex !== shots[0].segmentIndex);
}

export function reviewScriptScene(shots: readonly ReviewShot[]): string[] {
    const notes: string[] = [];
    const spoken = shots.filter((shot) => shot.dialogue.trim());
    const speaker = spoken[0]?.speaker.trim();
    if (spoken.length >= 3 && speaker && !["旁白", "画外音", "独白", "内心独白"].includes(speaker) && spansSegments(spoken) && spoken.every((shot) => shot.speaker.trim() === speaker)) {
        notes.push(`全场 ${spoken.length} 个有台词的镜头都由${speaker}开口。如果是对手戏，看看听者在哪一拍让${speaker}停顿或改口。有意的独白可以保留。`);
    }
    const short = shots.filter((shot) => shot.durationMs > 0 && shot.durationMs < 2000);
    if (short.length >= 3 && short.length * 2 >= shots.length && spansSegments(short)) {
        notes.push(`全场 ${shots.length} 镜中有 ${short.length} 镜不足 2 秒。检查关键信息能否在切出前看清。有意的快切或无声蒙太奇可以保留。`);
    }
    return notes;
}
