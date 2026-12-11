import { useEffect, useMemo, useRef, useState } from "react";
import { Select } from "antd";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { restoreMaterialMentions } from "@/pages/ecommerce/video/replication-mentions";
import { useEcommerceVideo } from "@/pages/ecommerce/video/use-ecommerce-video";
import { loadVideoDraft } from "@/pages/ecommerce/video/video-draft";
import { REPLACE_KINDS, replaceKindConfig, type ReplaceKind } from "@/pages/ecommerce/video/video-kinds";
import type { CommerceGraphNode, ShopCanvasReferenceInput } from "./shop-canvas-graph";
import { getVideoReplicationProject, type VideoReplicationProject } from "@/services/api/video-replication";
import { modelDisplayName, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { ShopCanvasVideoParameters } from "./shop-canvas-video-parameters";
import { ShopVideoComposer } from "./shop-video-composer";
import "./shop-video.css";
import "@/pages/ecommerce/video/ecommerce-video.css";

type Props = {
    namespace: string;
    projectId?: string;
    references: CommerceGraphNode[];
    canvasReferences?: CanvasResourceReference[];
    prompt?: string;
    initialKind?: ReplaceKind;
    runStatus?: string;
    onReuse?: () => void;
    onReferenceChange?: (references: ShopCanvasReferenceInput[]) => void;
    onReferenceMention?: (reference: ShopCanvasReferenceInput) => void;
    onSubmitted: (project: VideoReplicationProject) => void;
};

export function ShopCanvasVideoComposer(props: Props) {
    if (props.runStatus) return <ShopCanvasReplicationParameters status={props.runStatus} namespace={props.namespace} projectId={props.projectId} onReuse={props.onReuse} />;
    return <ShopCanvasEditableVideoComposer {...props} />;
}

const AUDIO_LABELS = { keep: "保留原声", mute: "静音", replace: "替换音频", generate: "生成声音" };

function ShopCanvasReplicationParameters({ status, namespace, projectId, onReuse }: { status: string; namespace: string; projectId?: string; onReuse?: () => void }) {
    const userId = useUserStore((state) => state.user?.id || "");
    const config = useEffectiveConfig();
    const draft = useMemo(() => userId ? loadVideoDraft(`${userId}:${namespace}`) : null, [userId, namespace]);
    const [loaded, setLoaded] = useState<{ userId: string; project: VideoReplicationProject }>();
    useEffect(() => {
        if (!userId || !projectId) return;
        const controller = new AbortController();
        void getVideoReplicationProject(projectId, controller.signal).then((project) => {
            if (!controller.signal.aborted) setLoaded({ userId, project });
        }).catch(() => undefined);
        return () => controller.abort();
    }, [projectId, userId]);
    const project = loaded?.userId === userId && loaded.project.id === projectId ? loaded.project : undefined;
    const kind = project?.parameters.replaceMode || draft?.kind;
    const audio = project?.parameters.audioMode || draft?.audio;
    const model = project?.parameters.modelLabel || project?.parameters.model || (draft?.model ? modelDisplayName(config, draft.model) : undefined);
    let prompt = draft?.notes;
    if (project) {
        try {
            prompt = restoreMaterialMentions(project.prompt, project.assets).notes;
        } catch {
            prompt = draft?.notes || project.prompt;
        }
    }
    const assets = project?.assets || [...(draft?.images || []), ...(draft?.video ? [{ ...draft.video, category: "reference_video" as const }] : [])];
    return (
        <ShopCanvasVideoParameters
            status={status}
            prompt={prompt}
            references={assets.filter((asset) => asset.resourceId).map(({ resourceId, name, category }) => ({ resourceId, name, kind: category === "reference_video" ? "video" : category === "voice_audio" ? "audio" : "image" }))}
            items={[
                ["替换类型", kind ? replaceKindConfig(kind).label : undefined],
                ["模型", model],
                ["比例", project?.parameters.ratio || draft?.ratio],
                ["清晰度", project?.parameters.resolution || draft?.resolution],
                ["声音", audio ? AUDIO_LABELS[audio] : undefined],
                ["商品", project?.parameters.subjectHint || draft?.subjectHint],
            ]}
            onReuse={draft ? onReuse : undefined}
        />
    );
}

function ShopCanvasEditableVideoComposer({ namespace, references, canvasReferences, prompt, initialKind, onReferenceChange, onReferenceMention, onSubmitted }: Props) {
    const canvasLinks = useMemo(() => {
        const video = references.find((node) => node.type === "video" && node.resourceId);
        return {
            images: references.flatMap((node) => (node.type !== "video" && node.type !== "audio" && node.resourceId ? [{ id: node.id, resourceId: node.resourceId, name: node.text || "上游参考图", category: node.materialCategory }] : [])),
            video: video?.resourceId ? { id: video.id, resourceId: video.resourceId, name: video.text || "上游参考视频" } : undefined,
            notes: prompt || "",
            connectedNotes: references.flatMap((node) => node.type === "text" && node.text ? [node.text] : []),
        };
    }, [prompt, references]);
    const state = useEcommerceVideo({ draftNamespace: namespace, onSubmitted, canvasLinks, initialKind });
    const latestReferenceChange = useRef(onReferenceChange);
    latestReferenceChange.current = onReferenceChange;
    const previousSignature = useRef<string | undefined>(undefined);
    const { draftHydrated, images, video, submitting } = state;
    useEffect(() => {
        if (!draftHydrated || submitting || video?.uploading || images.some((image) => image.progress != null)) return;
        const ready: ShopCanvasReferenceInput[] = images.flatMap((image) => {
            if (!image.resourceId || image.error) return [];
            return [{ nodeId: image.canvasNodeId, resourceId: image.resourceId, kind: image.category === "voice_audio" ? "audio" : "image", name: image.name, materialCategory: image.category }];
        });
        if (video?.resourceId) ready.push({ nodeId: video.canvasNodeId, resourceId: video.resourceId, kind: "video", name: video.name, materialCategory: "reference_video" });
        const signature = JSON.stringify(ready);
        if (signature === previousSignature.current) return;
        previousSignature.current = signature;
        latestReferenceChange.current?.(ready);
    }, [draftHydrated, images, video, submitting]);

    return (
        <div className="sp-canvas-video-composer">
            <div className="sp-video-kind sp-canvas-video-kind">
                <label htmlFor="sp-canvas-replace-kind">替换类型</label>
                <Select
                    id="sp-canvas-replace-kind"
                    aria-label="替换类型"
                    variant="filled"
                    value={state.kind}
                    onChange={state.setKind}
                    options={REPLACE_KINDS.filter((kind) => ["model", "clothing", "face", "background", "product", "combination"].includes(kind.id)).map((kind) => ({
                        value: kind.id,
                        label: kind.label,
                        disabled: state.disabledKinds.includes(kind.id),
                    }))}
                />
            </div>
            <ShopVideoComposer state={state} canvas canvasReferences={canvasReferences} onReferenceMention={onReferenceMention} />
        </div>
    );
}
