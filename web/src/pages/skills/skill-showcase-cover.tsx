import { Maximize2 } from "lucide-react";
import { lazy, Suspense, useState } from "react";

import type { SkillShowcaseMedia } from "@/services/api/skills";

const CanvasImagePreview = lazy(() => import("@/components/canvas/canvas-image-preview").then((module) => ({ default: module.CanvasImagePreview })));

export function SkillShowcaseCover({ media, variant }: { media: SkillShowcaseMedia[]; variant: "card" | "detail" }) {
    const [failedUrl, setFailedUrl] = useState("");
    const [previewUrl, setPreviewUrl] = useState("");
    const image = media.find((item) => item.type === "image" && item.showcaseUrl);
    if (!image || image.showcaseUrl === failedUrl) return null;

    const thumbnail = (
        <img alt="" src={image.showcaseUrl} loading={variant === "card" ? "lazy" : "eager"} decoding="async" onError={() => setFailedUrl(image.showcaseUrl)} className="block aspect-video w-full rounded-[var(--r-md)] bg-foreground/[0.03] object-cover" />
    );
    if (variant === "card") return thumbnail;

    return (
        <>
            <button
                type="button"
                aria-label="放大查看技能展示图"
                aria-haspopup="dialog"
                title="放大查看技能展示图"
                className="relative float-end ms-3 block w-20 cursor-zoom-in rounded-[var(--r-md)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--control-focus-ring)] sm:w-28 xl:w-36"
                onClick={() => setPreviewUrl(image.showcaseUrl)}
            >
                {thumbnail}
                <span aria-hidden="true" className="absolute end-1 bottom-1 grid size-5 place-items-center rounded-[var(--r-sm)] bg-popover/95 text-foreground">
                    <Maximize2 className="size-3.5" />
                </span>
            </button>
            {previewUrl === image.showcaseUrl ? (
                <Suspense fallback={null}>
                    <CanvasImagePreview src={previewUrl} alt="技能展示图原图" onClose={() => setPreviewUrl("")} />
                </Suspense>
            ) : null}
        </>
    );
}
