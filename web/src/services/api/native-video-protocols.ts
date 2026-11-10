import { http } from "@/services/api/request";

export type NativeVideoProtocolSetting = {
    protocols: string[];
    defaults: string[];
    updatedAt?: string;
};

export async function getNativeVideoProtocols() {
    const result = await http.get<{ setting: NativeVideoProtocolSetting }>("/admin/settings/native-video-protocols");
    return result.setting;
}

export async function updateNativeVideoProtocols(protocols: string[]) {
    const result = await http.patch<{ setting: NativeVideoProtocolSetting }>("/admin/settings/native-video-protocols", { protocols });
    return result.setting;
}

export async function resetNativeVideoProtocols() {
    const result = await http.delete<{ setting: NativeVideoProtocolSetting }>("/admin/settings/native-video-protocols");
    return result.setting;
}
