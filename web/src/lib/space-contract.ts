// 团队空间（space）的核心契约：核心与团队域共享的查询键、积分格式化与金额解析。
//
// 归属说明：这里只有纯函数与常量，不认识团队域的实现，但核心（顶栏、侧栏、积分 hook）也要用，
// 因此落在核心侧。文件名不带域名 token——部署档位仪器按「文件名 / 目录名前缀」判域，
// 带 token 会被当成团队域源码，核心再 import 它就又变成一条核心依赖边。

export const teamKeys = {
    all: (userId: string) => ["teams", userId] as const,
    list: (userId: string) => ["teams", userId, "list"] as const,
    credits: (userId: string) => ["teams", userId, "credits"] as const,
    invitations: (userId: string) => ["teams", userId, "invitations"] as const,
    space: (userId: string, teamId: string) => ["teams", userId, "space", teamId] as const,
};

export function teamIdFromPath(pathname: string): string | undefined {
    const match = /^\/teams\/([^/]+)(?:\/|$)/.exec(pathname);
    return match ? decodeURIComponent(match[1]) : undefined;
}

export function teamCredits(microcredits: number, maximumFractionDigits = 6) {
    return (microcredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits });
}

export function parseTeamCreditAmount(value: string): number | undefined {
    if (!/^\d+(?:\.\d{1,6})?$/.test(value.trim())) return undefined;
    const [whole, fraction = ""] = value.trim().split(".");
    const result = Number(whole) * 1_000_000 + Number(fraction.padEnd(6, "0"));
    return Number.isSafeInteger(result) && result > 0 ? result : undefined;
}
