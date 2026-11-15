import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { EcommerceVideoResults } from "../src/pages/ecommerce/video/video-results";
import type { EcommerceVideoState } from "../src/pages/ecommerce/video/use-ecommerce-video";
import type { VideoReplicationProject } from "../src/services/api/video-replication";

// 使用真实作品列表与卡片，失败项目不需要播放器或浏览器布局。
test("真实作品卡片将分析阶段错误显示为分析失败并保留原因", () => {
    const error = "视频理解失败：视频理解服务连接中断，请稍后重试";
    const project = {
        id: "analysis-failed",
        title: "商品替换",
        status: "failed",
        stage: "分析失败",
        error,
        parameters: {},
        assets: [],
        outputs: [],
        runs: [],
        createdAt: "2026-01-01T00:00:00Z",
        spentCredits: 0,
    } as unknown as VideoReplicationProject;
    const state = { projects: [project], loadingProjects: false } as EcommerceVideoState;
    const html = renderToStaticMarkup(<EcommerceVideoResults state={state} />);
    expect(html).toContain('<div class="ecv-result-banner is-failed">');
    expect(html).toContain(`<strong>分析失败</strong> · ${error}`);
    expect(html).not.toContain("<strong>生成失败</strong>");
    expect(html).not.toContain("<strong>视频生成失败</strong>");
});
