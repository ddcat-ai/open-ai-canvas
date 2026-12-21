import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, CloudCheck, LoaderCircle } from "lucide-react";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";
import "./canvas-sync-status.css";

export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const { t } = useTranslation();
    const progress = useSyncProgressStore((state) => state.syncingProjects[projectId]);
    const failed = progress?.localPhase === "error" || progress?.phase === "error" || Boolean(progress?.errorKind);
    const saving = !failed && (progress?.phase === "pending" || progress?.phase === "saving" || progress?.phase === "uploading" || progress?.localPhase === "pending");
    const [delayed, setDelayed] = useState(false);
    useEffect(() => {
        setDelayed(false);
        if (!saving) return;
        const timer = window.setTimeout(() => setDelayed(true), 15_000);
        return () => window.clearTimeout(timer);
    }, [projectId, saving]);
    if (failed || (saving && delayed)) {
        const reason = progress?.localPhase === "error" ? progress.localError : failed ? progress?.message : t("canvasPage.syncStatus.delayed");
        const label = [t("canvasPage.syncStatus.unsaved"), reason].filter(Boolean).join(" · ");
        return (
            <span className="canvas-sync-status-trigger canvas-sync-status-trigger--warning inline-flex h-8 items-center gap-1 whitespace-nowrap rounded-full px-1.5 text-xs" role="status" aria-label={label} title={label}>
                <AlertTriangle className="size-4" aria-hidden="true" />
                {t("canvasPage.syncStatus.unsaved")}
            </span>
        );
    }
    const tone = saving ? "pending" : progress?.phase === "done" ? "done" : "idle";
    const label = saving ? t("canvasPage.syncStatus.syncing") : progress?.phase === "done" ? t("canvasPage.syncStatus.synced") : t("canvasPage.syncStatus.notSynced");
    return (
        <span className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} inline-flex size-8 items-center justify-center rounded-full`} role="status" aria-label={label} title={label}>
            {saving ? <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" /> : <CloudCheck className="size-4" />}
        </span>
    );
}
