import { useState } from "react";

import { CanvasCollageDialog } from "@/components/canvas/canvas-collage-dialog";
import { DEFAULT_COLLAGE_CONFIG, reconcileCollageSlots } from "@/lib/canvas/canvas-collage";
import type { PixelSize } from "@/lib/canvas/image-operation-plan";
import type { CanvasNodeData } from "@/types/canvas";

type CanvasImageCollageDialogProps = {
    sources: CanvasNodeData[];
    onSave: (blob: Blob, size: PixelSize) => Promise<void>;
    onClose: () => void;
};

export function CanvasImageCollageDialog({ sources, onSave, onClose }: CanvasImageCollageDialogProps) {
    const [config, setConfig] = useState(() =>
        reconcileCollageSlots(
            DEFAULT_COLLAGE_CONFIG,
            sources.map(({ id }) => id),
        ),
    );

    return (
        <CanvasCollageDialog
            config={config}
            sources={sources}
            canSave
            onChange={setConfig}
            onClose={onClose}
            onSave={async (_config, blob, size) => {
                await onSave(blob, size);
                onClose();
            }}
        />
    );
}
