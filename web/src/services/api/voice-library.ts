import { compactApiParams, http } from "@/services/api/request";

export type VoiceSelection = { logicalModelId: string } | { channelId: string; model: string };
export type VoiceAction = "clone" | "design";
export type VoiceRates = Record<VoiceAction, number | null>;
export type LibraryVoice = {
    id: string;
    name: string;
    source: VoiceAction;
    sampleResourceId?: string;
    activateBefore?: string;
    expired: boolean;
};
export type VoiceLibrary = {
    targetId?: string;
    label?: string;
    system?: Record<string, string>;
    profiles: LibraryVoice[];
    clone?: { formats: string[]; minSeconds: number; maxSeconds: number; maxBytes: number };
    previewLimits?: Partial<Record<VoiceAction, number>>;
    activationHours: number;
    billing: boolean;
    canSetRates: boolean;
    rates: VoiceRates;
    sync: boolean;
};
export type VoiceOperation = {
    selection: VoiceSelection;
    targetId: string;
    submissionId: string;
    name: string;
    previewText: string;
    maxChargeMicrocredits: number;
} & ({ action: "clone"; resourceId: string; consent: true } | { action: "design"; description: string });

export function getVoiceLibrary(selection: VoiceSelection, signal: AbortSignal) {
    return http.get<VoiceLibrary>("/voice-profiles/library", { params: compactApiParams(selection), signal });
}
export function syncVoiceLibrary(selection: VoiceSelection, targetId: string) {
    return http.post<VoiceLibrary>("/voice-profiles/sync", { selection, targetId });
}
export function createVoice(input: VoiceOperation) {
    return http.post<{ taskId: string }>("/voice-profiles/operations", input);
}
export function saveVoiceRates(selection: VoiceSelection, targetId: string, rates: VoiceRates) {
    return http.put<VoiceRates>("/voice-profiles/rates", { selection, targetId, rates });
}
