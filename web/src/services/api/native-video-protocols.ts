import { http } from "@/services/api/request";

export interface NativeVideoInputCapability {
    transports: Array<"url" | "data-uri">;
    mimeTypes: string[];
    maxCount?: number;
    maxBytes?: number;
    maxEncodedBytes?: number;
    maxDurationSeconds?: number;
    includesAudio: boolean;
}

export interface NativeVideoProtocolCapability {
    id: string;
    label: string;
    video: NativeVideoInputCapability;
    enabled?: boolean;
}

export interface NativeVideoProtocolSetting {
    mode: "capabilities";
    legacySettingPresent: boolean;
    protocols: NativeVideoProtocolCapability[];
    updatedAt?: string;
}

export async function getNativeVideoProtocols() {
    const result = await http.get<{ setting: NativeVideoProtocolSetting }>("/admin/settings/native-video-protocols");
    return result.setting;
}
