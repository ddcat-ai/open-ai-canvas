import { useTranslation } from "react-i18next";
import { AlertTriangle, CloudCheck, LoaderCircle } from "lucide-react";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";
import "./canvas-sync-status.css";

export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const { t } = useTranslation();
    const progress = useSyncProgressStore((state) => state.syncingProjects[projectId]);
    if (progress?.errorKind || progress?.localPhase === "error" || progress?.phase === "error") {
        const confirmed = progress.phase === "pending" && progress.errorKind === "local" && progress.pendingChanges === 0 && progress.cloudRevision !== undefined;
        const label = confirmed ? t("canvasPage.syncStatus.cloudSavedLocalFailed") : t("canvasPage.syncStatus.notSynced");
        return (
            <span className="canvas-sync-status-trigger canvas-sync-status-trigger--pending inline-flex h-8 items-center gap-1 whitespace-nowrap px-1.5 text-xs" role="status" aria-label={label} title={label}>
                <AlertTriangle className="size-4" aria-hidden="true" />
                {label}
            </span>
        );
    }
    const saving = progress?.phase === "pending" || progress?.phase === "saving" || progress?.phase === "uploading" || progress?.localPhase === "pending";
    const tone = saving ? "pending" : progress?.phase === "done" ? "done" : "idle";
    const label = saving ? t("canvasPage.syncStatus.syncing") : progress?.phase === "done" ? t("canvasPage.syncStatus.synced") : t("canvasPage.syncStatus.notSynced");
    return (
        <span className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} inline-flex size-8 items-center justify-center rounded-full`} role="status" aria-label={label} title={label}>
            {saving ? <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" /> : <CloudCheck className="size-4" />}
        </span>
    );
}
