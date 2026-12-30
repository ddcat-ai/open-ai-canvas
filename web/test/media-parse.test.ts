import { expect, test } from "bun:test";
import { readFileSync, statSync } from "node:fs";
import { identifyPlatform, matchPlatform, parseCredits, platformCategories, platformIcon, splitPlatformTracks, toSRT } from "../src/lib/media-parse";
import type { ParsePlatform } from "../src/services/api/media-parse";
import { workspacePageTitleKey } from "../src/lib/workspace-page-title";

const catalog: ParsePlatform[] = JSON.parse(readFileSync(new URL("../../backend/internal/mediaparse/platforms.json", import.meta.url), "utf8"));
test("every supported platform has its own local icon and all share domains resolve", () => {
    expect(catalog).toHaveLength(50);
    const icons = new Set<string>();
    for (const p of catalog) {
        const icon = platformIcon(p.id);
        expect(statSync(new URL("../public" + icon, import.meta.url)).size).toBeGreaterThan(200);
        icons.add(icon);
        for (const domain of p.domains) expect(identifyPlatform("分享 https://" + domain + "/example?a=2。", catalog).platform?.id).toBe(p.id);
    }
    expect(icons.size).toBe(catalog.length);
});
test("share instructions, aliases and invalid links", () => {
    expect(identifyPlatform("海边日记发布了一篇笔记「照片」 http://xhslink.com/a/demoPhotos", catalog).platform?.id).toBe("xiaohongshu");
    for (const bad of ["", "http://v.douyin.com.evil.test", "https://person@v.douyin.com/", "https://v.douyin.com/a https://xhslink.com/1"]) expect(identifyPlatform(bad, catalog).problem).toBeTruthy();
    expect(catalog.filter((p) => matchPlatform(p, "b站")).map((p) => p.id)).toEqual(["bilibili"]);
    expect(parseCredits(100000)).toBe("0.1");
    expect(parseCredits(1)).toBe("0.000001");
});
test("SRT output preserves hours, milliseconds and line breaks", () => {
    expect(toSRT([{ start: 0.64, end: 3661.251, text: "你好" }])).toBe("1\r\n00:00:00,640 --> 01:01:01,251\r\n你好\r\n");
});
test("platform categorization and dual-track marquee splitting preserve all 50 platforms", () => {
    expect(new Set(catalog.map((p) => p.category))).toEqual(new Set(platformCategories.filter((item) => item.id !== "all").map((item) => item.id)));
    expect(catalog.find((p) => p.id === "jimeng")?.category).toBe("ai");

    const enriched = catalog.map((p) => ({ ...p, featured: ["douyin", "xiaohongshu", "bilibili", "jimeng"].includes(p.id) }));
    const [row1, row2] = splitPlatformTracks(enriched);
    expect(row1.length + row2.length).toBe(catalog.length);
    expect(Math.abs(row1.length - row2.length)).toBeLessThanOrEqual(1);
    expect(row1[0]?.featured).toBe(true);
    expect(row2[0]?.featured).toBe(true);
    expect(new Set([...row1, ...row2].map((p) => p.id)).size).toBe(catalog.length);
});
test("a filtered directory only recognizes listed hosts and preserves maintenance status", () => {
    const visible = catalog.filter((p) => p.id === "douyin").map((p) => ({ ...p, state: "maintenance" }));
    expect(identifyPlatform("https://xhslink.com/a/1", visible).problem).toBeTruthy();
    expect(identifyPlatform("https://v.douyin.com/a/", visible).platform?.state).toBe("maintenance");
    expect(splitPlatformTracks(visible.map((p) => ({ ...p, featured: true })))[1]).toEqual([]);
});
test("the parser has a dedicated workspace title alongside image and video", () => {
    expect(workspacePageTitleKey("/toolbox/media-parse")).toBe("nav.pageTitles.mediaParse");
    expect(workspacePageTitleKey("/toolbox/image")).toBe("nav.pageTitles.toolboxImage");
    expect(workspacePageTitleKey("/toolbox/video")).toBe("nav.pageTitles.toolboxVideo");
});
