import { captureUserSession } from "@/lib/user-scope";
import type { PersonalAssistantAvatar, PersonalAvatarChoice } from "@/stores/use-appearance-preferences-store";
import { apiBaseURL, http } from "./request";
import { uploadResourceFile } from "./resources";

export type AssistantAvatarPreference = { choice: PersonalAvatarChoice; customAvatar?: PersonalAssistantAvatar };
export type WorkspaceAppearance = {
    backgroundResourceId: string;
    darkBackgroundResourceId: string;
    backgroundMediaType: string;
    darkBackgroundMediaType: string;
    backgroundColor: string;
    darkBackgroundColor: string;
    backgroundPresetId: string;
    darkBackgroundPresetId: string;
    nightBackgroundDimmed: boolean;
    assistantAvatar?: AssistantAvatarPreference;
};
export type WorkspaceAppearancePatch = Partial<Omit<WorkspaceAppearance, "backgroundMediaType" | "darkBackgroundMediaType">>;

export function getWorkspaceAppearance(userId: string, signal?: AbortSignal) {
    return http.get<WorkspaceAppearance>("/user-data/appearance", { headers: { "X-Canvas-Expected-User": userId }, signal });
}

export function updateWorkspaceAppearance(userId: string, patch: WorkspaceAppearancePatch) {
    return http.patch<WorkspaceAppearance>("/user-data/appearance", patch, { headers: { "X-Canvas-Expected-User": userId } });
}

export function workspaceAppearanceResourceUrl(id: string) {
    return `${String(apiBaseURL).replace(/\/+$/, "")}/resources/${encodeURIComponent(id)}/file`;
}

export async function uploadWorkspaceBackground(file: File, userId: string) {
    if (!["image/png", "image/jpeg", "image/webp", "image/gif", "video/mp4"].includes(file.type) || !file.size || file.size > 100 * 1024 * 1024) {
        throw new Error("请选择不超过 100 MiB 的 PNG、JPEG、WebP、GIF 或 MP4 文件");
    }
    return uploadAppearanceMedia(file, userId);
}

export async function uploadAssistantImage(file: File, userId: string) {
    if (!["image/png", "image/jpeg", "image/webp"].includes(file.type) || !file.size || file.size > 10 * 1024 * 1024) {
        throw new Error("请选择不超过 10 MiB 的 PNG、JPEG 或 WebP 图片");
    }
    return uploadAppearanceMedia(file, userId);
}

async function uploadAppearanceMedia(file: File, userId: string) {
    const session = captureUserSession();
    if (session.userId !== userId) throw new DOMException("账号已切换", "AbortError");
    const resource = await uploadResourceFile(file, file.type === "video/mp4" ? "video" : "image", { expectedUserId: session.scope, personalUserId: session.userId, signal: session.signal });
    return resource.id;
}
