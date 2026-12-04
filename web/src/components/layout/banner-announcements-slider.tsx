import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { useTranslation } from "react-i18next";

import { getActiveBanners, type BannerAnnouncement } from "@/services/api/announcements";
import { BannerAnnouncementCountdown, BannerAnnouncementLinkHint, BannerAnnouncementTitle, bannerAnnouncementBarStyle, bannerAnnouncementCountdownEnd } from "./banner-announcement-content";
import { useUserStore } from "@/stores/use-user-store";

const BANNER_AUTO_SLIDE_MS = 4000;
const BANNER_DISMISS_STORAGE_PREFIX = "yingce.banner-announcements.dismissed";

export function BannerAnnouncementsSlider() {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const reducedMotion = useReducedMotion();
    const userId = useUserStore((state) => state.user?.id);
    const [currentIndex, setCurrentIndex] = useState(0);
    const [dismissed, setDismissed] = useState(false);

    const { data } = useQuery({
        queryKey: ["active-banner-announcements"],
        queryFn: getActiveBanners,
        staleTime: 60_000,
        refetchInterval: 3 * 60_000,
    });

    const feed = data?.banners;
    const fingerprint = useMemo(() => bannerFeedFingerprint(feed ?? []), [feed]);
    const items = useMemo(() => (feed ?? []).map((banner) => ({ banner, end: bannerAnnouncementCountdownEnd(banner.noticeType, banner.endsAt) })), [feed]);
    const [now, setNow] = useState(Date.now);
    const banners = items.filter(({ end }) => end === null || end > now).map(({ banner }) => banner);
    const currentBanner = banners[currentIndex % banners.length];
    const hasLink = Boolean(currentBanner?.link);

    useEffect(() => {
        if (dismissed || !items.some(({ end }) => end !== null)) return;
        let timer: number | undefined;
        const sync = () => {
            window.clearTimeout(timer);
            if (document.hidden) return;
            const time = Date.now();
            setNow(time);
            let nextEnd = Infinity;
            for (const { end } of items) {
                if (end !== null && end > time) nextEnd = Math.min(nextEnd, end);
            }
            if (Number.isFinite(nextEnd)) timer = window.setTimeout(sync, Math.min(1000, nextEnd - time));
        };
        sync();
        document.addEventListener("visibilitychange", sync);
        window.addEventListener("focus", sync);
        return () => {
            window.clearTimeout(timer);
            document.removeEventListener("visibilitychange", sync);
            window.removeEventListener("focus", sync);
        };
    }, [dismissed, items]);

    useEffect(() => {
        if (dismissed || banners.length <= 1) return;
        const timer = window.setInterval(() => {
            setCurrentIndex((prev) => (prev + 1) % banners.length);
        }, BANNER_AUTO_SLIDE_MS);
        return () => window.clearInterval(timer);
    }, [banners.length, dismissed]);

    const handleClick = () => {
        if (!currentBanner?.link) return;
        if (/^https?:\/\//i.test(currentBanner.link)) {
            window.open(currentBanner.link, "_blank", "noopener,noreferrer");
            return;
        }
        navigate(currentBanner.link);
    };

    // banners 数量变化时把下标收拢到有效范围，避免残留越界值。
    useEffect(() => {
        if (banners.length > 0 && currentIndex >= banners.length) {
            setCurrentIndex(0);
        }
    }, [banners.length, currentIndex]);

    // 关闭状态按「用户 + 通知快照」记录：后台新增或重新编辑通知后快照变化，通知条会再次出现。
    useEffect(() => {
        setDismissed(fingerprint ? hasBannerDismissal(userId, fingerprint) : false);
    }, [fingerprint, userId]);

    const handleDismiss = () => {
        rememberBannerDismissal(userId, fingerprint);
        setDismissed(true);
    };

    if (!currentBanner || dismissed) return null;

    // 底色随每条通知的类型切换：加过渡让不同风格的条目轮播时平滑换色，与标题动画节奏一致。
    return (
        <div className="relative flex min-h-10 w-full shrink-0 items-center justify-center px-4 py-2 text-white transition-colors duration-200 ease-out" style={bannerAnnouncementBarStyle(currentBanner.noticeType)}>
            <button
                type="button"
                onClick={handleClick}
                disabled={!hasLink}
                className="group flex h-full w-full min-w-0 items-center justify-center px-8 transition-opacity enabled:hover:opacity-90 disabled:cursor-default"
                title={hasLink ? t("account.layout.banner.viewDetails") : undefined}
            >
                <span className="flex w-full min-w-0 flex-wrap items-center justify-center gap-x-2 gap-y-1 sm:w-auto sm:flex-nowrap">
                    {/* 标题内容区：通过外层弹性居中对齐，不用固定高度控制 */}
                    <span className="relative flex min-w-0 max-w-full items-center justify-center">
                        <AnimatePresence key={banners.length} mode="wait">
                            <motion.span
                                key={currentBanner.id}
                                initial={reducedMotion ? { opacity: 0, y: 0 } : { opacity: 0, y: 10 }}
                                animate={{ opacity: 1, y: 0 }}
                                exit={reducedMotion ? { opacity: 0, y: 0 } : { opacity: 0, y: -10 }}
                                transition={{ duration: 0.2, ease: "easeOut" }}
                                className="inline-flex items-center justify-center truncate font-semibold tracking-wide drop-shadow-sm"
                            >
                                <BannerAnnouncementTitle runs={currentBanner.titleRuns} fallbackText={currentBanner.title} />
                            </motion.span>
                        </AnimatePresence>
                    </span>
                    <span className="order-last flex max-w-full basis-full justify-center empty:hidden sm:order-none sm:basis-auto">
                        <BannerAnnouncementCountdown noticeType={currentBanner.noticeType} endsAt={currentBanner.endsAt} now={now} />
                    </span>
                    {hasLink ? <BannerAnnouncementLinkHint chevronClassName="size-3.5 opacity-80 transition-opacity duration-150 group-hover:opacity-100" /> : null}
                </span>
            </button>
            <button
                type="button"
                onClick={handleDismiss}
                aria-label={t("account.layout.banner.dismiss")}
                title={t("common.close")}
                className="absolute right-3 top-1/2 grid size-6 -translate-y-1/2 place-items-center rounded-full text-white transition-colors hover:bg-white/20"
            >
                <X className="size-3.5" aria-hidden="true" />
            </button>
        </div>
    );
}

function bannerFeedFingerprint(banners: BannerAnnouncement[]) {
    return banners
        .map((banner) => `${banner.id}:${banner.updatedAt}`)
        .sort()
        .join("|");
}

function bannerDismissalKey(userId?: string) {
    return `${BANNER_DISMISS_STORAGE_PREFIX}.${userId || "anonymous"}`;
}

function hasBannerDismissal(userId: string | undefined, fingerprint: string) {
    try {
        return localStorage.getItem(bannerDismissalKey(userId)) === fingerprint;
    } catch {
        return false;
    }
}

function rememberBannerDismissal(userId: string | undefined, fingerprint: string) {
    try {
        localStorage.setItem(bannerDismissalKey(userId), fingerprint);
    } catch {
        // 浏览器禁用存储时仍允许关闭，本次组件生命周期内不会重复出现。
    }
}
