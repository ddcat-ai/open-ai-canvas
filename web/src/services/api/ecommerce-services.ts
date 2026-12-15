import { http } from "./request";

const path = "/admin/ecommerce/services";
const providers = ["sandbase", "volc", "brave"] as const;
export type EcommerceProvider = (typeof providers)[number];
export type EcommerceServiceStatus = {
    provider: EcommerceProvider;
    source: "admin" | "environment" | "none";
    hasEnvironment: boolean;
    unreadable: boolean;
};

type TestResult = { source: "draft" | "environment" | "admin"; elapsedMs: number };

export async function getEcommerceServices(signal?: AbortSignal) {
    const list = await http.get<EcommerceServiceStatus[]>(path, { signal });
    if (
        !Array.isArray(list) ||
        list.length !== providers.length ||
        !providers.every((provider) =>
            list.some(
                (item) => item?.provider === provider && typeof item.hasEnvironment === "boolean" && typeof item.unreadable === "boolean" && (item.source === "admin" || (!item.unreadable && item.source === (item.hasEnvironment ? "environment" : "none"))),
            ),
        )
    ) {
        throw new Error("服务配置状态不完整，请刷新后重试");
    }
    return list;
}

export async function saveEcommerceServiceKey(provider: EcommerceProvider, apiKey: string) {
    await http.put<null>(`${path}/${provider}`, { apiKey });
}

export async function removeEcommerceServiceKey(provider: EcommerceProvider) {
    await http.delete<null>(`${path}/${provider}`);
}

export async function testEcommerceService(provider: EcommerceProvider, draft?: string) {
    const result = await http.post<TestResult>(`${path}/${provider}/test`, draft === undefined ? { useCurrent: true } : { apiKey: draft }, { timeout: 30000 });
    if (!Number.isFinite(result?.elapsedMs) || result.elapsedMs < 0 || !(draft === undefined ? result.source === "environment" || result.source === "admin" : result.source === "draft")) {
        throw new Error("未收到有效的测试结果，请核对服务商调用记录");
    }
    return result;
}
