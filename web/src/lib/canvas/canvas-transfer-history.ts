import type { CanvasNodeData } from "@/types/canvas";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

type Documents = Pick<CanvasProject, "previsScenes" | "timeline">;

/** 只为导入组记录附属文档，普通导演台逐帧编辑不进入画布撤销栈。 */
export function createCanvasTransferHistory(read: () => CanvasProject | null, write: (patch: Documents) => void) {
    const removed = new Map<string, Documents>();
    const apply = (before: CanvasNodeData[], after: CanvasNodeData[]) => {
        const project = read();
        if (!project) return;
        const beforeIDs = new Set(before.map((node) => node.id));
        const afterIDs = new Set(after.map((node) => node.id));
        let scenes = project.previsScenes || [];
        let timeline = project.timeline;
        let changed = false;
        let clearTimeline = false;
        for (const frame of before) {
            const group = frame.metadata?.transferGroup;
            if (!group || afterIDs.has(frame.id) || group.nodeIds.some((id) => afterIDs.has(id))) continue;
            clearTimeline = clearTimeline || !!group.createdTimeline;
            const sceneIDs = new Set(group.sceneIds);
            const clipIDs = new Set(group.clipIds);
            const trackIDs = new Set(group.trackIds);
            removed.set(frame.id, {
                previsScenes: scenes.filter((scene) => sceneIDs.has(scene.id)),
                timeline: timeline ? { ...timeline, clips: timeline.clips.filter((clip) => clipIDs.has(clip.id)), tracks: timeline.tracks.filter((track) => trackIDs.has(track.id)) } : undefined,
            });
            scenes = scenes.filter((scene) => !sceneIDs.has(scene.id));
            if (timeline) timeline = { ...timeline, clips: timeline.clips.filter((clip) => !clipIDs.has(clip.id)), tracks: timeline.tracks.filter((track) => !trackIDs.has(track.id)) };
            changed = true;
        }
        for (const frame of after) {
            const saved = removed.get(frame.id);
            if (beforeIDs.has(frame.id) || !saved) continue;
            const known = new Set(scenes.map((scene) => scene.id));
            scenes = [...scenes, ...saved.previsScenes.filter((scene) => !known.has(scene.id))];
            if (saved.timeline) {
                if (!timeline) timeline = saved.timeline;
                else {
                    const clips = new Set(timeline.clips.map((clip) => clip.id));
                    const tracks = new Set(timeline.tracks.map((track) => track.id));
                    timeline = { ...timeline, clips: [...timeline.clips, ...saved.timeline.clips.filter((clip) => !clips.has(clip.id))], tracks: [...timeline.tracks, ...saved.timeline.tracks.filter((track) => !tracks.has(track.id))] };
                }
            }
            removed.delete(frame.id);
            changed = true;
        }
        if (clearTimeline && timeline && !timeline.clips.length && !timeline.tracks.length) timeline = undefined;
        if (timeline && changed) timeline = { ...timeline, durationMs: timeline.clips.reduce((end, clip) => Math.max(end, clip.startMs + clip.durationMs), 0) };
        if (changed) write({ previsScenes: scenes, timeline });
    };
    return Object.assign(apply, {
        // 仅保留仍在撤销或重做补丁中可达的帧，避免完整工程文档脱离有限历史长期存活。
        retain(nodeIds: ReadonlySet<string>) {
            for (const id of removed.keys()) if (!nodeIds.has(id)) removed.delete(id);
        },
    });
}
