import { Button } from "antd";
import { useId, useState } from "react";

import { formatVideoResolutionLabel } from "@/lib/video-generation-options";

export function CanvasVideoDraftActions({
    open,
    draftMode,
    running,
    locked,
    error,
    resolutions,
    onOpenChange,
    onGenerate,
}: {
    open: boolean;
    draftMode: boolean;
    running: boolean;
    locked: boolean;
    error?: string;
    resolutions: readonly string[];
    onOpenChange: (open: boolean) => void;
    onGenerate: (resolution: string) => void;
}) {
    const panelId = useId();
    const [preferredResolution, setPreferredResolution] = useState<string>();
    const resolution = preferredResolution && resolutions.includes(preferredResolution) ? preferredResolution : resolutions[0];
    const label = resolution ? `生成 ${formatVideoResolutionLabel(resolution)} 成片` : "生成成片";

    return (
        <div className="mx-auto flex w-full max-w-[300px] flex-col items-center gap-1.5 pb-1.5">
            <div role="group" aria-label="样片操作" className="flex max-w-full flex-wrap justify-center gap-1 rounded-[var(--r-xl)] border border-[var(--border)] bg-[var(--bg-secondary)] p-1 shadow-[var(--shadow-sm)]">
                <Button type={open ? "text" : "default"} size="small" aria-pressed={!open} onClick={() => onOpenChange(false)}>
                    {draftMode ? "继续生成样片" : "视频生成"}
                </Button>
                <Button type={open ? "default" : "text"} size="small" aria-expanded={open} aria-controls={open ? panelId : undefined} onClick={() => onOpenChange(!open)}>
                    生成成片
                </Button>
            </div>
            {open ? (
                <div id={panelId} className="flex w-full flex-col gap-2.5 rounded-[var(--r-xl)] border border-[var(--border)] bg-[var(--bg-secondary)] p-3 text-[var(--fs-caption)] shadow-[var(--shadow-lg)]">
                    {resolution ? (
                        <>
                            {resolutions.length > 1 ? (
                                <>
                                    <span>成片分辨率</span>
                                    <div role="group" aria-label="成片分辨率" className="flex gap-1.5">
                                        {resolutions.map((value) => (
                                            <Button
                                                key={value}
                                                className="flex-1"
                                                size="small"
                                                type={value === resolution ? "default" : "text"}
                                                aria-pressed={value === resolution}
                                                disabled={running || locked}
                                                onClick={() => setPreferredResolution(value)}
                                            >
                                                {formatVideoResolutionLabel(value)}
                                            </Button>
                                        ))}
                                    </div>
                                </>
                            ) : null}
                            {error ? (
                                <div role="alert" className="break-words text-[var(--text-secondary)]">
                                    {error}
                                </div>
                            ) : null}
                            <Button type="primary" block size="small" loading={running} disabled={locked} onClick={() => onGenerate(resolution)}>
                                {label}
                            </Button>
                        </>
                    ) : (
                        <span className="text-[var(--text-secondary)]">当前渠道未开放样片成片分辨率</span>
                    )}
                </div>
            ) : null}
        </div>
    );
}
