import { SquareMousePointer, X } from "lucide-react";
import { useTranslation } from "react-i18next";

export type CanvasReferencePickState = "available" | "selected" | "linked" | "blocked" | "target";

export function CanvasReferencePickerBar({ onReturn, onClose }: { onReturn: () => void; onClose: () => void }) {
    const { t } = useTranslation();
    return (
        <div data-canvas-no-zoom className="canvas-reference-picker-bar" role="group" aria-label={t("canvasB.referencePick.label")}>
            <SquareMousePointer className="size-4 shrink-0" aria-hidden />
            <span role="status">{t("canvasB.referencePick.instruction")}</span>
            <button type="button" onClick={onReturn}>
                {t("canvasB.referencePick.returnToNode")}
            </button>
            <button type="button" onClick={onClose} aria-label={t("canvasB.referencePick.exit")}>
                <X className="size-4" aria-hidden />
            </button>
        </div>
    );
}

export function CanvasReferenceNodeAction({ title, selected, onClick }: { title: string; selected: boolean; onClick: () => void }) {
    const { t } = useTranslation();
    const actionLabel = t(selected ? "canvasB.referencePick.deselectNode" : "canvasB.referencePick.selectNode", { title });
    return (
        <button
            type="button"
            data-canvas-reference-action
            className="canvas-reference-node-action"
            aria-label={actionLabel}
            onClick={(event) => {
                event.stopPropagation();
                if (event.detail < 2) onClick();
            }}
        >
            <span aria-hidden>{selected ? t("canvasB.referencePick.deselect") : actionLabel}</span>
        </button>
    );
}
