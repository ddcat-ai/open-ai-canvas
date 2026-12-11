import { Box, MapPin, UserRound } from "lucide-react";
import type { ViralReferenceNeed } from "@/services/api/viral-plan";
import type { VideoReplicationRun } from "@/services/api/video-replication";
import type { ViralPlan } from "./use-viral-plan";

export const VIRAL_REFERENCE_KINDS = {
    person: { label: "人物", Icon: UserRound },
    prop: { label: "道具", Icon: Box },
    scene: { label: "场景", Icon: MapPin },
};

export type ViralReferenceItem = ViralReferenceNeed & { run?: VideoReplicationRun };

export function viralReferenceItems(p: ViralPlan): ViralReferenceItem[] {
    const script = p.selected;
    return (script?.referenceNeeds || []).map((need) => {
        const run = (p.project?.runs || []).reduce<VideoReplicationRun | undefined>((latest, item) => {
            if (item.kind !== "viral_reference" || item.shotId !== `${script?.id}-${need.id}`) return latest;
            return !latest || item.version > latest.version ? item : latest;
        }, undefined);
        return { ...need, run };
    });
}

export function referenceReady(item: ViralReferenceItem) {
    return item.run?.status === "succeeded" && Boolean(item.run.outputResourceId);
}

export function referenceActive(item: ViralReferenceItem) {
    return item.run && ["submitting", "queued", "running"].includes(item.run.status);
}
