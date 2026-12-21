import { http, compactApiParams } from "@/services/api/request";
import { createClientUUID } from "@/lib/client-id";

export type ParsePlatform = { id: string; name: string; category: "social" | "ai" | "video" | "audio" | "tools"; domains: string[]; kinds: string[]; watermark?: boolean };
export type PlatformRule = { id: string; state: "enabled" | "maintenance" | "disabled"; featured: boolean; sort: number };
export type PublicPlatform = ParsePlatform & Pick<PlatformRule, "state" | "featured">;
export type ParserConfig = { enabled: boolean; home: boolean; priceMicrocredits: number; platforms: PublicPlatform[] };
export type ParseSettings = Omit<ParserConfig, "platforms"> & { endpoint: string; billing: boolean; timeoutSeconds: number; perMinute: number; perDay: number; qps: number; concurrency: number; rules: PlatformRule[] };
export type ParserAdmin = { settings: ParseSettings; platforms: ParsePlatform[]; hasKey: boolean; creditsEnabled: boolean };
export type ParsedMedia = { kind: "image" | "video" | "audio" | "cover"; url: string; liveUrl?: string };
export type Subtitle = { start: number; end: number; text: string };
export type ParsedWork = { title: string; description: string; platform: string; author: string; authorId: string; items: ParsedMedia[]; subtitles?: Subtitle[]; preview: boolean; chargedMicrocredits: number };
export type ParseLog = { id: string; userId: string; username: string; orderId?: string; platform: string; media: string; status: "pending" | "success" | "failed"; failure: string; chargedMicrocredits: number; elapsedMs: number; createdAt: string };
export type ParseHistory = { today: number; succeeded: number; credits: number; items: ParseLog[]; total: number };
export const mediaParseQuery = {
    queryKey: ["media-parse", "public"] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) => http.get<ParserConfig>("/public/media-parse", { session: "public", signal }),
    staleTime: 0,
    retry: false,
};
export function submitMediaParse(text: string, priceMicrocredits: number, signal: AbortSignal) {
    return http.post<ParsedWork>("/workbench/media-parse", { text, priceMicrocredits, submission: createClientUUID() }, { signal, timeout: 135000 });
}
const admin = "/admin/workbench/media-parse";
export const getParserAdmin = () => http.get<ParserAdmin>(admin);
export const saveParserAdmin = (settings: ParseSettings, apiKey: string, clearKey: boolean) => http.put<boolean>(admin, { settings, apiKey, clearKey });
export const testParserConnection = (endpoint: string) => http.post<boolean>(admin + "/test", { endpoint });
export const getParseHistory = (params: { page: number; user: string; platform: string; status: string }, signal: AbortSignal) => http.get<ParseHistory>(admin + "/logs", { params: compactApiParams(params), signal });
