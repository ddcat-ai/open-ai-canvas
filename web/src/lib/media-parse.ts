import type { ParsePlatform, Subtitle } from "@/services/api/media-parse";

export type PlatformCategory = "all" | ParsePlatform["category"];

export const platformCategories: ReadonlyArray<{ id: PlatformCategory; label: string }> = [
    { id: "all", label: "全部平台" },
    { id: "social", label: "短视频 / 社交" },
    { id: "ai", label: "AI 创作" },
    { id: "video", label: "长视频 / 影视" },
    { id: "audio", label: "音乐 / 音频" },
    { id: "tools", label: "剪辑 / 电商" },
];

/** 将平台列表均衡拆分为双轨跑马灯，优先让热门平台均匀出现在两条轨道前部。 */
export function splitPlatformTracks<T extends { featured?: boolean }>(platforms: T[]): [T[], T[]] {
    if (platforms.length <= 1) return [platforms, []];
    const featured = platforms.filter((p) => p.featured);
    const rest = platforms.filter((p) => !p.featured);
    const ordered = [...featured, ...rest];
    const row1: T[] = [];
    const row2: T[] = [];
    ordered.forEach((item, index) => {
        if (index % 2 === 0) row1.push(item);
        else row2.push(item);
    });
    return [row1, row2];
}

export function platformIcon(id: string) {
    const extension = id === "tencent-channel" ? "ico" : id === "channels" || id === "wechat" ? "png" : "jpg";
    return `/media-platforms/${id}.${extension}`;
}
export const parseCredits = (value: number) => (value / 1000000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
export function matchPlatform(p: ParsePlatform, query: string) {
    const terms: Record<string, string> = {
        bilibili: "b站 bilibili",
        channels: "微信视频号 sph",
        wechat: "公众号 微信",
        qwen: "千问 通义",
        jianying: "capcut 剪映",
        xiaohongshu: "xhs 红书",
        douyin: "dy 抖音",
        kuaishou: "ks 快手",
        netease: "网易云 wuy",
        jimeng: "即梦 jm",
        kling: "可灵 kl",
        weibo: "wb 微博",
        zhihu: "zh 知乎",
    };
    return [p.name, p.id, terms[p.id] || ""].some((s) => s.toLowerCase().includes(query.trim().toLowerCase()));
}
export function identifyPlatform<T extends ParsePlatform>(text: string, platforms: T[]) {
    const matches = text.match(/https?:\/\/[^\s<>"'，。！？、【】「」]+/gi);
    if (!matches?.length) return { problem: "请粘贴包含链接的分享内容" };
    if (matches.length > 1) return { problem: "一次只能解析一条链接" };
    try {
        const url = new URL(matches[0]!.replace(/[）\)\]}.,;；！!…]+$/u, ""));
        const platform = !url.username && !url.password && !url.port && platforms.find((item) => item.domains.includes(url.hostname));
        if (platform) return { platform };
    } catch {
        return { problem: "链接格式有误，请重新复制" };
    }
    return { problem: "暂不支持这个链接，请查看下方的支持平台" };
}

export function platformGuide(p: ParsePlatform) {
    const notes: Record<string, string> = {
        wechat: "在公众号文章右上角点「…」，选择「复制链接」。",
        channels: "粘贴公开作品的分享链接，例如 weixin.qq.com/sph/ 开头的链接。",
        xiaohongshu: "打开笔记，点右上角分享箭头，选择「复制链接」，粘贴整段内容即可。",
        douyin: "打开作品，点右侧分享箭头，在下方选择「复制链接」。",
        jianying: "在模板或协作审阅页复制分享链接，粘贴到上方。",
    };
    return notes[p.id] ?? "在" + p.name + "中打开作品，点「分享」→「复制链接」，将分享内容粘贴到上方。";
}
function srtTime(value: number) {
    const n = Math.round(value * 1000);
    const pad = (x: number) => String(Math.floor(x)).padStart(2, "0");
    return [pad(n / 3600000), pad((n / 60000) % 60), pad((n / 1000) % 60)].join(":") + "," + String(n % 1000).padStart(3, "0");
}
export const toSRT = (subs: Subtitle[]) => subs.map((s, i) => [String(i + 1), srtTime(s.start) + " --> " + srtTime(s.end), s.text.trim()].join("\r\n")).join("\r\n\r\n") + "\r\n";
