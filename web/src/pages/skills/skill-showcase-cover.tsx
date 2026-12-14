import { Maximize2 } from "lucide-react";
import { lazy, Suspense, useState } from "react";
import { MediaPlaceholder } from "@/components/ui/product/media-placeholder";

import covers from "@/pages/skills/skill-showcase-images.json";
import type { Skill } from "@/services/api/skills";
import "./skill-showcase-cover.css";

const CanvasImagePreview = lazy(() => import("@/components/canvas/media-gallery-preview").then((module) => ({ default: module.CanvasImagePreview })));
const generatedCovers: Record<string, { thumbnail: string; full: string }> = covers;

export function SkillShowcaseCover({ skill, variant }: { skill: Pick<Skill, "skillId" | "skillName" | "showcaseMedia">; variant: "card" | "detail" }) {
    const [failedUrl, setFailedUrl] = useState("");
    const [previewUrl, setPreviewUrl] = useState("");
    const generated = generatedCovers[skill.skillId];
    const existing = skill.showcaseMedia.find((item) => item.type === "image" && item.showcaseUrl)?.showcaseUrl;
    const thumbnailUrl = generated ? `${import.meta.env.BASE_URL}assets/${generated.thumbnail}` : existing;
    const fullUrl = generated ? `${import.meta.env.BASE_URL}assets/${generated.full}` : existing;
    if (!thumbnailUrl || !fullUrl) return null;

    const thumbnail = (
        <span className="skill-showcase-image">
            {failedUrl === thumbnailUrl ? (
                <MediaPlaceholder failed label="示意图暂未加载" />
            ) : (
                <img alt={`${skill.skillName}技能示意图`} src={thumbnailUrl} width={640} height={360} loading={variant === "card" ? "lazy" : "eager"} decoding="async" onError={() => setFailedUrl(thumbnailUrl)} />
            )}
        </span>
    );
    if (variant === "card") return thumbnail;

    return (
        <>
            <button type="button" className="skill-showcase-detail" aria-label={`放大查看${skill.skillName}示意图`} aria-haspopup="dialog" onClick={() => setPreviewUrl(fullUrl)}>
                {thumbnail}
                <span className="skill-showcase-zoom" aria-hidden="true">
                    <Maximize2 />
                </span>
            </button>
            {previewUrl === fullUrl ? (
                <Suspense fallback={null}>
                    <CanvasImagePreview src={fullUrl} previewSrc={thumbnailUrl} alt={`${skill.skillName} · 能力示意图`} onClose={() => setPreviewUrl("")} />
                </Suspense>
            ) : null}
        </>
    );
}
