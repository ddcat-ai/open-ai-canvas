import { http } from "@/services/api/request";

export type PlazaStatus = "draft" | "pending" | "returned" | "rejected" | "published" | "unpublished";

export interface PlazaWork {
    id: string;
    title: string;
    description: string;
    category: string;
    author: string;
    sourcePlatform: string;
    sourceUrl?: string;
    originalCredits?: { author: string; sourcePlatform: string; sourceUrl?: string }[];
    mediaType: "video" | "image";
    mediaUrl: string;
    coverUrl: string;
    durationMs?: number;
    featured: boolean;
    remixEnabled: boolean;
    publishedAt?: string;
}

export interface PlazaSubmissionInput {
    title: string;
    description: string;
    category: string;
    author: string;
    sourcePlatform: string;
    sourceUrl?: string;
    mediaType: "video" | "image";
    mediaResourceId?: string;
    coverResourceId?: string;
    mediaUrl?: string;
    coverUrl?: string;
    projectId?: string;
    focusNodeId?: string;
    copyNodeIds?: string[];
    displayConsent: boolean;
    remixRequested: boolean;
    rightsNote: string;
}

export interface PlazaSubmission extends PlazaWork {
    status: PlazaStatus;
    submitterId: string;
    reviewNote?: string;
    rightsNote: string;
    displayConsent: boolean;
    remixRequested: boolean;
    previewed: boolean;
    projectId?: string;
    focusNodeId?: string;
    copyNodeIds?: string[];
    mediaResourceId?: string;
    coverResourceId?: string;
    candidateId?: string;
}

export type PlazaReviewAction = "approve" | "return" | "reject" | "feature" | "unfeature" | "unpublish" | "disableRemix";
export type PlazaReviewInput = { action: PlazaReviewAction; note?: string; allowRemix?: boolean };
export type PlazaCanvasCopy = { projectId: string; focusNodeId?: string };

export interface PlazaCandidateInput {
    sourceId: string;
    sourceUrl: string;
    title: string;
    author: string;
    description?: string;
    coverUrl: string;
    mediaUrl: string;
    projectUuid?: string;
    snapshotId?: string;
}

export interface PlazaCandidate extends PlazaCandidateInput {
    id: string;
    workId?: string;
}

export async function listPlazaWorks(signal?: AbortSignal): Promise<PlazaWork[]> {
    return (await http.get<{ items: PlazaWork[] }>("/plaza/works", { signal })).items;
}

export async function getPlazaWork(id: string, signal?: AbortSignal): Promise<PlazaWork> {
    return (await http.get<{ work: PlazaWork }>(`/plaza/works/${encodeURIComponent(id)}`, { signal })).work;
}

export function remixPlazaWork(id: string) {
    return http.post<PlazaCanvasCopy>(`/plaza/works/${encodeURIComponent(id)}/remix`);
}

export async function createPlazaSubmission(input: PlazaSubmissionInput) {
    return (await http.post<{ work: PlazaSubmission }>("/plaza/submissions", input)).work;
}

export async function updatePlazaSubmission(id: string, input: PlazaSubmissionInput) {
    return (await http.put<{ work: PlazaSubmission }>(`/plaza/submissions/${encodeURIComponent(id)}`, input)).work;
}

export async function listMyPlazaSubmissions(signal?: AbortSignal) {
    return (await http.get<{ items: PlazaSubmission[] }>("/plaza/submissions", { signal })).items;
}

export async function listAdminPlazaWorks(status: PlazaStatus | undefined, signal?: AbortSignal) {
    return (await http.get<{ items: PlazaSubmission[] }>("/admin/plaza/works", { params: { status }, signal })).items;
}

export async function reviewPlazaWork(id: string, input: PlazaReviewInput) {
    return (await http.post<{ work: PlazaSubmission }>(`/admin/plaza/works/${encodeURIComponent(id)}/review`, input)).work;
}

export function previewPlazaSubmissionCanvas(id: string) {
    return http.post<PlazaCanvasCopy>(`/admin/plaza/works/${encodeURIComponent(id)}/preview-remix`);
}

export async function listPlazaCandidates(signal?: AbortSignal) {
    return (await http.get<{ items: PlazaCandidate[] }>("/admin/plaza/candidates", { signal })).items;
}

export function importPlazaCandidates(items: PlazaCandidateInput[]) {
    return http.post<{ imported: number; total: number }>("/admin/plaza/candidates/import", { items });
}

export async function draftPlazaCandidate(id: string) {
    return (await http.post<{ work: PlazaSubmission }>(`/admin/plaza/candidates/${encodeURIComponent(id)}/draft`)).work;
}
