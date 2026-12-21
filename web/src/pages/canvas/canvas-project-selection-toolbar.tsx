import { useTranslation } from "react-i18next";
import type { RefObject } from "react";

import { CanvasSelectionToolbar } from "@/components/canvas/canvas-workspace-overlays";
import { FloatingDock } from "@/components/ui/aceternity/floating-dock";
import { canvasThemes } from "@/lib/canvas-theme";
import { canvasDockStyle } from "@/lib/canvas/canvas-aceternity-style";
import { defaultToolbarPrefs, readToolbarPrefs, resolveToolbarEntries, type ToolContext, type ToolbarHandlers } from "@/lib/canvas/tool-registry";
import type { CanvasAlignmentMode } from "@/lib/canvas/canvas-layout";
import type { CanvasArrangeMode } from "@/lib/canvas/canvas-node-arrangement";
import { useCanvasThemeStore } from "@/stores/canvas/use-canvas-theme-store";

type CanvasProjectSelectionToolbarProps = {
    anchorRef: RefObject<HTMLDivElement | null>;
    containerRef: RefObject<HTMLDivElement | null>;
    count: number;
    selectedVideoCount: number;
    mergingVideos: boolean;
    onAlign: (mode: CanvasAlignmentMode) => void;
    onArrange: (mode: CanvasArrangeMode) => void;
    onCreateStoryboard: () => void;
    onCreateFrame: () => void;
    onCreateReferenceGroup: () => void;
    onBatchConnect: () => void;
    onCompareImages?: () => void;
    onCreateImageCollage?: () => void;
    onSendSelectionToAgent: () => void;
};

export function CanvasProjectSelectionToolbar({
    anchorRef,
    containerRef,
    count,
    selectedVideoCount,
    mergingVideos,
    onAlign,
    onArrange,
    onCreateStoryboard,
    onCreateFrame,
    onCreateReferenceGroup,
    onBatchConnect,
    onCompareImages,
    onCreateImageCollage,
    onSendSelectionToAgent,
}: CanvasProjectSelectionToolbarProps) {
    const { t } = useTranslation();
    const theme = canvasThemes[useCanvasThemeStore((state) => state.theme)];

    const handlers = {
        onAlign,
        onArrange,
        onCreateStoryboard,
        onCreateFrame,
        onCreateReferenceGroup,
        onBatchConnect,
        onCompareImages,
        onCreateImageCollage,
        onSendSelectionToAgent,
    } as Partial<ToolbarHandlers> as ToolbarHandlers;

    const ctx: ToolContext = {
        selectedCount: count,
        selectedNodeTypes: new Set(),
        selectedVideoCount,
        canvasTool: "move",
        workspaceMode: "professional",
        isProjectLinked: false,
        canUndo: false,
        canRedo: false,
        extractingVideoFrames: false,
        extractingAudio: false,
        trimmingVideo: false,
        mergingVideos,
        addPanelOpen: false,
        appearancePanelOpen: false,
        settingsPanelOpen: false,
        handlers,
    };

    const prefs = readToolbarPrefs("selection") ?? defaultToolbarPrefs("selection");
    const items = resolveToolbarEntries("selection", ctx, prefs);

    return (
        <CanvasSelectionToolbar anchorRef={anchorRef} containerRef={containerRef} count={count}>
            <FloatingDock items={items} size="compact" className="canvas-floating-dock" style={canvasDockStyle(theme)} ariaLabel={t("canvasPage.selectionToolbar.ariaLabel")} />
        </CanvasSelectionToolbar>
    );
}
