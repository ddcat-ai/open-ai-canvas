import { Maximize2 } from "lucide-react";
import { lazy, Suspense, useState } from "react";

import { skillCoverUrl, skillGlyph } from "@/pages/skills/skill-catalog";
import type { Skill } from "@/services/api/skills";

const CanvasImagePreview = lazy(() => import("@/components/canvas/media-gallery-preview").then((module) => ({ default: module.CanvasImagePreview })));

export function SkillShowcaseCover({ skill, variant }: { skill: Pick<Skill, "skillName" | "showcaseMedia">; variant: "card" | "description" | "detail" }) {
    const [failedUrl, setFailedUrl] = useState("");
    const [previewUrl, setPreviewUrl] = useState("");
    const coverUrl = skillCoverUrl(skill.showcaseMedia);
    const hasImage = Boolean(coverUrl && coverUrl !== failedUrl);
    const detail = variant === "detail";
    const glyph = (
        <span className="skill-tile-glyph" aria-hidden="true">
            {skillGlyph(skill.skillName)}
        </span>
    );
    const image = hasImage ? (
        <img
            alt=""
            src={coverUrl}
            loading={variant === "card" ? "lazy" : "eager"}
            decoding="async"
            referrerPolicy="no-referrer"
            onError={() => setFailedUrl(coverUrl)}
            className={detail ? "block aspect-video w-full rounded-[var(--r-md)] bg-foreground/[0.03] object-cover" : undefined}
        />
    ) : null;
    if (variant === "card" || !hasImage) {
        return detail ? null : (
            <div className="skill-tile-cover" aria-hidden="true">
                {glyph}
                {image}
            </div>
        );
    }

    return (
        <>
            <button
                type="button"
                aria-label="放大查看技能展示图"
                aria-haspopup="dialog"
                title="放大查看技能展示图"
                className={`cursor-zoom-in focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--control-focus-ring)] ${detail ? "relative float-end ms-3 block w-20 rounded-[var(--r-md)] sm:w-28 xl:w-36" : "skill-tile-cover w-full"}`}
                onClick={() => setPreviewUrl(coverUrl)}
            >
                {image}
                <span aria-hidden="true" className="absolute end-1 bottom-1 grid size-5 place-items-center rounded-[var(--r-sm)] bg-popover/95 text-foreground">
                    <Maximize2 className="size-3.5" />
                </span>
            </button>
            {previewUrl === coverUrl ? (
                <Suspense fallback={null}>
                    <CanvasImagePreview src={previewUrl} alt="技能展示图原图" onClose={() => setPreviewUrl("")} />
                </Suspense>
            ) : null}
        </>
    );
}
