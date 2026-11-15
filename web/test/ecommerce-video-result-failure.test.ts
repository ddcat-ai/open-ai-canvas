import { describe, expect, test } from "bun:test";

import { videoResultFailure } from "../src/pages/ecommerce/video/video-result-failure";
import { zhCN } from "../src/i18n/messages/areas/ecommerceVideo/zh-CN";
import { enUS } from "../src/i18n/messages/areas/ecommerceVideo/en-US";
import { deDE } from "../src/i18n/messages/areas/ecommerceVideo/de-DE";
import { frFR } from "../src/i18n/messages/areas/ecommerceVideo/fr-FR";
import { jaJP } from "../src/i18n/messages/areas/ecommerceVideo/ja-JP";
import { koKR } from "../src/i18n/messages/areas/ecommerceVideo/ko-KR";

type FailureProject = Parameters<typeof videoResultFailure>[0];
const project = (patch: Partial<FailureProject> = {}): FailureProject => ({
    status: "failed",
    stage: "",
    error: "真实失败原因",
    paused: false,
    pauseReason: "",
    parameters: { generateAudio: false, watermark: false, subtitles: false, faceConsent: false },
    ...patch,
});
const title = (value: FailureProject) => zhCN.results[videoResultFailure(value).titleKey.split(".").at(-1) as keyof typeof zhCN.results];

describe("商品视频失败阶段标题", () => {
    test("分析失败不显示生成失败，并保留真实原因", () => {
        const error = "视频理解失败：视频理解服务连接中断，请稍后重试";
        const value = project({ stage: "分析失败", error });
        expect(title(value)).toBe("分析失败");
        expect(videoResultFailure(value).detail).toBe(error);
    });
    for (const [stage, expected] of [
        ["生成失败：上游未返回原因", "视频生成失败"],
        ["第 2 段生成失败：上游未返回原因", "视频生成失败"],
        ["视频生成失败", "视频生成失败"],
        ["合成失败", "成片合成失败"],
        ["成片质量检查未通过：缺少音轨", "成片合成失败"],
        ["未知阶段", "处理失败"],
        ["", "处理失败"],
        ["分镜已生成，等待确认方案", "处理失败"],
    ]) {
        test(`${stage || "空阶段"}显示${expected}`, () => expect(title(project({ stage }))).toBe(expected));
    }
    test("未知阶段不通过错误详情中的生成字样猜测阶段", () => {
        const value = project({ error: "视频理解失败：分镜生成失败" });
        expect(title(value)).toBe("处理失败");
        expect(videoResultFailure(value).detail).toBe(value.error);
    });
    for (const [status, expected] of [
        ["analyzing", "分析失败"],
        ["generating", "视频生成失败"],
        ["composing", "成片合成失败"],
    ] as const) {
        test(`仍有可靠${status}状态时使用对应标题`, () => expect(title(project({ status }))).toBe(expected));
    }
    test("预算暂停保留暂停原因，实际失败优先于暂停", () => {
        const paused = project({ status: "analyzed", error: "", paused: true, pauseReason: "预算不足，请调整预算", parameters: { ...project().parameters, auto: true } });
        expect(title(paused)).toBe("已暂停");
        expect(videoResultFailure(paused).detail).toBe(paused.pauseReason);
        expect(title({ ...paused, status: "failed", stage: "分析失败", error: "视频理解服务不可用" })).toBe("分析失败");
    });
    test("没有错误详情时保留阶段文案", () => {
        expect(videoResultFailure(project({ stage: "分析失败", error: "" })).detail).toBe("分析失败");
    });
    test("六语均提供全部失败及暂停标题", () => {
        for (const locale of [zhCN, enUS, deDE, frFR, jaJP, koKR]) {
            for (const key of ["failed", "analysisFailed", "videoGenerationFailed", "compositionFailed", "paused"] as const) {
                expect(locale.results[key].trim().length).toBeGreaterThan(0);
            }
        }
    });
});
