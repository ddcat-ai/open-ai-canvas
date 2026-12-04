import { describe, expect, test } from "bun:test";
import { createInstance } from "i18next";
import { renderToStaticMarkup } from "react-dom/server";
import { I18nextProvider } from "react-i18next";
import { BannerAnnouncementCountdown, bannerAnnouncementCountdownEnd } from "@/components/layout/banner-announcement-content";
import { zhCN } from "@/i18n/messages/areas/account/zh-CN";

const i18n = createInstance();
await i18n.init({ lng: "zh-CN", resources: { "zh-CN": { translation: { account: zhCN } } } });
const endsAt = "2026-12-02T15:59:59+08:00";
const end = Date.parse("2026-12-02T07:59:59Z");

function renderCountdown(remainingMs: number) {
    return renderToStaticMarkup(
        <I18nextProvider i18n={i18n}>
            <BannerAnnouncementCountdown noticeType="activity" endsAt={endsAt} now={end - remainingMs} />
        </I18nextProvider>,
    );
}

describe("活动公告倒计时", () => {
    test("只接受带有效结束时间的活动", () => {
        expect(bannerAnnouncementCountdownEnd("activity", endsAt)).toBe(end);
        for (const type of ["notice", "warning", "update", undefined]) expect(bannerAnnouncementCountdownEnd(type, endsAt)).toBeNull();
        for (const date of ["invalid", "", undefined]) expect(bannerAnnouncementCountdownEnd("activity", date)).toBeNull();
    });

    test("按绝对时间计算并补齐天时分秒", () => {
        expect(renderCountdown((2 * 86400 + 3 * 3600 + 15 * 60 + 8) * 1000)).toContain("距结束 02 天 03 时 15 分 08 秒");
        expect(renderCountdown(1)).toContain("距结束 00 天 00 时 00 分 01 秒");
    });

    test("到期当刻及之后收起", () => {
        expect(renderCountdown(0)).toBe("");
        expect(renderCountdown(-5000)).toBe("");
    });
});
