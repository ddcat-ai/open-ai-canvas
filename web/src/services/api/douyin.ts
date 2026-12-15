import { apiBaseURL, http } from "./request";
import type { EcommerceWorkRemix } from "./canvas-templates";
export type HotPoint = { at: number; plays: number | null; likes: number | null; fans: number | null; rate: number | null };
export const subjects: Record<number, string> = {
    1101: "服饰内衣",
    1102: "鞋靴箱包",
    1103: "食品饮料",
    1104: "美妆护肤",
    1105: "运动户外",
    1106: "日用百货",
    1107: "家居家纺",
    1108: "母婴用品",
    1109: "医疗保健",
    1110: "3C数码",
    1111: "厨卫家电",
    1112: "家具建材",
    1113: "珠宝饰品",
    1114: "玩具乐器",
    1115: "图书教育",
    1116: "礼品文创",
    1117: "生鲜蔬果",
    1118: "鲜花绿植",
    1119: "宠物用品",
    1120: "汽配摩托",
    1121: "钟表配饰",
    1122: "本地生活",
    1123: "二手商品",
    1124: "奢侈品",
    1125: "原料包装",
    1126: "篮球",
};
export const boards: Record<number, string> = { 1001: "综合热门", 1002: "低粉爆款", 1003: "高完播率", 1004: "高涨粉率", 1005: "高点赞率", 1006: "好物推荐", 1007: "好物测评", 1008: "好物开箱", 1009: "AI 短剧带货", ...subjects };
export type HotReport = {
    insight: string;
    audience: string;
    payoff: string;
    reuse: string;
    limit: string;
    moments: { at: number; label: string; visual: string; subtitle?: string; speech?: string; sound?: string; why: string }[];
    setting: string;
    shots: { seconds: number; camera: string; action: string; voice?: string; caption?: string; audio: string }[];
    continuity: string;
};
export type HotVideo = {
    playable: boolean;
    board: number;
    rank: number;
    item_id: string;
    item_title: string;
    item_cover_url: string;
    avatar_url: string;
    nick_name: string;
    fans_cnt: number | null;
    play_cnt: number | null;
    like_cnt: number | null;
    like_rate: number | null;
    publish_time: number | null;
    collected: number;
    industry: string;
    tag: string;
    item_duration: number;
};
type Call = { ID: string; Board: number; Page: number; CreatedAt: string; Status: string; Count: number; Problem: string; Automatic: boolean };
export type BoardConfig = { Board: number; MaxPages: number; Auto: boolean; IntervalHours: number };
export type BoardStatus = { configured: boolean; keyUnreadable: boolean; config: BoardConfig & { NextAt: number }; estimatedUSD: number; stats: { Calls: number; Failed: number; Succeeded: number; Videos: number; Recent: Call[]; Errors: Call[] } };
const endpoint = "/shop/douyin",
    admin = "/admin/douyin";
export const hotApi = {
    library: (q: string, codes: string, signal: AbortSignal) => http.get<{ items: HotVideo[]; total: number; collected: number }>(endpoint, { params: { view: "library", q, subjects: codes }, signal }),
    list: (board: number, signal: AbortSignal) => http.get<{ items: HotVideo[]; total: number; collected: number }>(endpoint, { params: { board, view: "snapshot" }, signal }),
    detail: (board: number, id: string, signal: AbortSignal) => http.get<{ item: HotVideo; canAnalyzeVideo: boolean; points: HotPoint[] }>(endpoint + "/" + board + "/" + encodeURIComponent(id), { signal }),
    trend: (v: HotVideo, signal: AbortSignal) => http.get<{ at: number; likes: number }[]>(endpoint + "/" + v.board + "/" + v.item_id + "/trend", { signal, timeout: 22000 }),
    play: (v: HotVideo) => apiBaseURL + endpoint + "/" + v.board + "/" + v.item_id + "/play",
    remix: (v: HotVideo) => http.post<EcommerceWorkRemix["materials"][number]>(endpoint + "/" + v.board + "/" + v.item_id + "/remix?authorized=1", {}, { timeout: 200000 }),
    analysisPrice: (signal: AbortSignal) => http.get<{ hotAnalysisCredits: number }>(endpoint + "/analysis-price", { signal }),
    analyze: (v: HotVideo, confirmedCredits: number) =>
        http.post<{ video: true; analysis: HotReport }>(endpoint + "/" + v.board + "/" + v.item_id + "/analyze", { confirmedCredits }, { params: { video: 1, reportVersion: 2, submissionId: crypto.randomUUID() }, timeout: 300000 }),
    status: () => http.get<BoardStatus>(admin),
    classify: (board: number) => http.post<{ checked: number; classified: number }>(admin + "/classify", {}, { params: { board }, timeout: 100000 }),
    save: (config: BoardConfig) => http.put<BoardStatus>(admin, config),
    sync: () => http.post<{ count: number; calls: number; board: number }>(admin + "/sync", {}, { timeout: 60000 }),
};
