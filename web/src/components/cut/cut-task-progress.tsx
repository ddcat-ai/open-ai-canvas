import { useId } from "react";
import { Button } from "antd";
import { useStore, type StoreApi } from "zustand";
import { progressFillStyle } from "@/lib/progress-fill";
import type { CutRenderProgress } from "@/services/drama-cut-render";

export function CutTaskProgress({ store, onCancel }: { store: StoreApi<CutRenderProgress | null>; onCancel?: () => void }) {
    const progress = useStore(store);
    const labelId = useId();
    if (!progress) return null;
    const percent = progress.kind === "determinate" ? progress.percent : undefined;
    return (
        <div className="cut-task-progress">
            <div className="cut-task-progress-heading">
                <strong id={labelId} role="status">
                    {progress.label}
                </strong>
                {percent !== undefined && <span aria-hidden="true">{percent}%</span>}
                {onCancel && (
                    <Button size="small" onClick={onCancel}>
                        取消操作
                    </Button>
                )}
            </div>
            <div className="cut-task-progress-track" role="progressbar" aria-labelledby={labelId} aria-valuenow={percent}>
                <div className="cut-task-progress-fill" style={percent !== undefined ? progressFillStyle(percent) : undefined} />
            </div>
        </div>
    );
}
