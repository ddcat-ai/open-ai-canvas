import { http } from "./request";
import type { VideoReplicationParameters, VideoReplicationProject } from "./video-replication";

export type ViralBrief = { name: string; category: string; features: string[]; sellingPoints: string[]; audience: string; scenarios: string[]; uncertainFacts: string[] };
export type ViralOptions = {
    platform: string;
    language: string;
    scene: string;
    contentType: string;
    shootingStyle: string;
    videoStyle: string;
    instruction: string;
    seconds: number;
    count: number;
    skillIds: string[];
    voiceBindings: { speaker: string; assetId: string }[];
};
export type ViralDirector = { productTone: string; rhythm: string; firstFrame: string; firstThreeSeconds: string; productConnection: string; payoff: string; editing: string; physicalLogic: string; textDesign: string };
export type ViralShot = {
    id: string;
    seconds: number;
    title: string;
    scene: string;
    shotSize: string;
    camera: string;
    action: string;
    evidence: string;
    performance: string;
    lighting: string;
    voiceover: string;
    speaker: string;
    delivery: string;
    sound: string;
    transition: string;
    subtitle: string;
    referenceIds: string[];
};
export type ViralScript = { id: string; source?: "manual" | "model" | "ai"; title: string; angle: string; hook: string; director: ViralDirector; shots: ViralShot[] };
export type ViralState = {
    brief: ViralBrief;
    confirmed: boolean;
    briefSource?: "manual" | "model";
    assetDigest?: string;
    options: ViralOptions;
    scripts: ViralScript[];
    selectedScriptId: string;
    ruleVersion: string;
    skills: { id: string; name: string; versionId: string; contentHash: string }[];
    stage: string;
    referenceContext?: string;
};
export type ViralPreview = {
    revision: number;
    digest: string;
    ruleVersion: string;
    segments: { id: string; start: number; seconds: number; shotIds: string[] }[];
    parameters: VideoReplicationParameters;
    imageCount: number;
    audioCount: number;
    usesTailFrame: boolean;
};
export type ViralDraftPatch = {
    revision: number;
    title?: string;
    brief?: ViralBrief;
    confirmed?: boolean;
    manualBrief?: boolean;
    options?: ViralOptions;
    scripts?: ViralScript[];
    script?: ViralScript;
    selectedScriptId?: string;
    parameters?: VideoReplicationParameters;
};

const path = (id: string) => `/video-replication/projects/${encodeURIComponent(id)}`;
export const saveViralDraft = (id: string, patch: ViralDraftPatch) => http.patch<VideoReplicationProject>(`${path(id)}/viral`, patch);
export const analyzeViral = (id: string, revision: number, stage: "recognize" | "script", idempotencyKey: string) => http.post<VideoReplicationProject>(`${path(id)}/viral-analyze`, { revision, stage, idempotencyKey });
export const previewViral = (id: string, revision: number) => http.post<ViralPreview>(`${path(id)}/viral-preview`, { revision });
export const generateViral = (id: string, input: { revision: number; previewDigest: string; idempotencyKey: string; estimatedCredits: number; budgetCredits: number }) => http.post<VideoReplicationProject>(`${path(id)}/viral-generate`, input);
