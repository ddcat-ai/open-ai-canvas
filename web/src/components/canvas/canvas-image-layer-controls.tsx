import { Popover } from "antd";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";
import { ArrowDown, ArrowUp, Check, Eye, EyeOff, Layers3, Pencil, RefreshCw, X } from "lucide-react";
import { useCanvasNodeActions } from "./canvas-node-action-context";
import type { CanvasNodeData } from "@/types/canvas";

export function CanvasImageLayerControls({ node }: { node: CanvasNodeData }) {
    const { t } = useTranslation();
    const { updateNode, getNode, extractLayerMaterials, toggleBatchExpanded } = useCanvasNodeActions();
    const [open, setOpen] = useState(false);
    const [renamingLayerId, setRenamingLayerId] = useState<string | null>(null);
    const [layerNameDraft, setLayerNameDraft] = useState("");
    const popoverRef = usePopoverAnchorAlign(open);
    const group = node.metadata?.imageLayerGroup;
    if (!group) return null;
    const change = (nodeId: string, direction?: number) =>
        updateNode?.(node.id, (current) => {
            const live = current.metadata?.imageLayerGroup;
            if (!live) return current;
            const layers = live.layers.map((layer) => ({ ...layer }));
            const index = layers.findIndex((layer) => layer.nodeId === nodeId);
            if (index < 0) return current;
            if (direction === undefined) layers[index].visible = !layers[index].visible;
            else {
                const target = index + direction;
                if (target < 0 || target >= layers.length) return current;
                [layers[index], layers[target]] = [layers[target], layers[index]];
            }
            return { ...current, metadata: { ...current.metadata, imageLayerGroup: { ...live, layers, compositeStatus: "updating", compositeError: undefined } } };
        });
    const beginRename = (nodeId: string, title: string) => {
        setRenamingLayerId(nodeId);
        setLayerNameDraft(title);
    };
    const cancelRename = () => {
        setRenamingLayerId(null);
        setLayerNameDraft("");
    };
    const commitRename = (nodeId: string) => {
        const title = layerNameDraft.trim();
        if (!title) {
            cancelRename();
            return;
        }
        updateNode?.(nodeId, (current) => ({ ...current, title, metadata: { ...current.metadata, manualTitle: true } }));
        cancelRename();
    };
    const panel = (
        <div className="w-80 space-y-3" data-canvas-no-zoom data-canvas-wheel-scroll onPointerDown={(event) => event.stopPropagation()} onWheel={(event) => event.stopPropagation()}>
            <div className="flex items-center justify-between gap-3">
                <div className="text-sm font-medium">{t("canvasB.imageLayers.orderTitle")}</div>
                <span className="rounded-full px-2 py-0.5 text-[var(--fs-micro)] opacity-60" style={{ background: "color-mix(in srgb, var(--foreground) 7%, transparent)" }}>
                    {group.layers.length}
                </span>
            </div>
            {group.incomplete ? (
                <p role="status" className="text-xs text-amber-600 dark:text-amber-400">
                    {t(group.incomplete.missingBackground ? "canvasB.imageLayers.incompleteMissingBackground" : "canvasB.imageLayers.incompletePartial", {
                        completed: group.incomplete.completed,
                        total: group.incomplete.total,
                        failed: group.incomplete.failed,
                    })}
                </p>
            ) : null}
            <div className="max-h-72 space-y-1 overflow-y-auto">
                {[...group.layers].reverse().map((layer, reverseIndex) => {
                    const index = group.layers.length - 1 - reverseIndex;
                    const child = getNode?.(layer.nodeId);
                    const title = child?.title?.trim() || t("canvasB.imageLayers.layerName", { index: index + 1 });
                    const preview = child?.metadata?.content;
                    return (
                        <div
                            key={layer.nodeId}
                            className="group flex min-h-12 items-center gap-1.5 rounded-[var(--r-md)] px-1.5 py-1.5 transition-colors"
                            style={{ background: layer.visible ? undefined : "color-mix(in srgb, var(--foreground) 3%, transparent)" }}
                        >
                            <button
                                type="button"
                                aria-label={t("canvasB.imageLayers.toggleVisibility", { index: index + 1 })}
                                aria-pressed={layer.visible}
                                className="grid size-7 shrink-0 place-items-center rounded-full opacity-70 transition-opacity hover:opacity-100 focus-visible:outline focus-visible:outline-2"
                                onClick={() => change(layer.nodeId)}
                            >
                                {layer.visible ? <Eye className="size-4" /> : <EyeOff className="size-4" />}
                            </button>
                            <div
                                className="grid size-9 shrink-0 place-items-center overflow-hidden rounded-[var(--r-sm)]"
                                style={{
                                    backgroundImage:
                                        "linear-gradient(45deg, color-mix(in srgb, var(--foreground) 10%, transparent) 25%, transparent 25%), linear-gradient(-45deg, color-mix(in srgb, var(--foreground) 10%, transparent) 25%, transparent 25%), linear-gradient(45deg, transparent 75%, color-mix(in srgb, var(--foreground) 10%, transparent) 75%), linear-gradient(-45deg, transparent 75%, color-mix(in srgb, var(--foreground) 10%, transparent) 75%)",
                                    backgroundPosition: "0 0, 0 4px, 4px -4px, -4px 0",
                                    backgroundSize: "8px 8px",
                                }}
                            >
                                {preview ? <img src={preview} alt="" className="size-full object-contain" draggable={false} /> : <Layers3 className="size-4 opacity-50" />}
                            </div>
                            <div className="min-w-0 flex-1">
                                {renamingLayerId === layer.nodeId ? (
                                    <input
                                        autoFocus
                                        value={layerNameDraft}
                                        maxLength={80}
                                        aria-label={t("canvasB.imageLayers.renameLayer", { name: title })}
                                        className="h-7 w-full rounded-[var(--r-sm)] bg-transparent px-1 text-xs font-medium outline-none ring-1 ring-[var(--workspace-accent)]"
                                        onChange={(event) => setLayerNameDraft(event.target.value)}
                                        onKeyDown={(event) => {
                                            if (event.key === "Enter") commitRename(layer.nodeId);
                                            if (event.key === "Escape") cancelRename();
                                        }}
                                        onBlur={() => commitRename(layer.nodeId)}
                                    />
                                ) : (
                                    <button type="button" className="block max-w-full truncate text-left text-xs font-medium" title={title} onClick={() => beginRename(layer.nodeId, title)}>
                                        {title}
                                    </button>
                                )}
                                <div className="mt-0.5 text-[var(--fs-micro)] opacity-50">{t("canvasB.imageLayers.layerName", { index: index + 1 })}</div>
                            </div>
                            {renamingLayerId === layer.nodeId ? (
                                <>
                                    <button
                                        type="button"
                                        aria-label={t("canvasB.imageLayers.saveLayerName")}
                                        className="grid size-7 place-items-center rounded-full opacity-70 hover:opacity-100"
                                        onMouseDown={(event) => event.preventDefault()}
                                        onClick={() => commitRename(layer.nodeId)}
                                    >
                                        <Check className="size-3.5" />
                                    </button>
                                    <button
                                        type="button"
                                        aria-label={t("canvasB.imageLayers.cancelRename")}
                                        className="grid size-7 place-items-center rounded-full opacity-70 hover:opacity-100"
                                        onMouseDown={(event) => event.preventDefault()}
                                        onClick={cancelRename}
                                    >
                                        <X className="size-3.5" />
                                    </button>
                                </>
                            ) : (
                                <>
                                    <button
                                        type="button"
                                        aria-label={t("canvasB.imageLayers.renameLayer", { name: title })}
                                        className="grid size-7 place-items-center rounded-full opacity-0 transition-opacity hover:opacity-70 focus-visible:opacity-70 group-hover:opacity-70"
                                        onClick={() => beginRename(layer.nodeId, title)}
                                    >
                                        <Pencil className="size-3.5" />
                                    </button>
                                    <button
                                        type="button"
                                        aria-label={t("canvasB.imageLayers.moveUp", { index: index + 1 })}
                                        disabled={index === group.layers.length - 1}
                                        className="grid size-7 place-items-center rounded-full opacity-60 hover:opacity-100 disabled:opacity-20"
                                        onClick={() => change(layer.nodeId, 1)}
                                    >
                                        <ArrowUp className="size-4" />
                                    </button>
                                    <button
                                        type="button"
                                        aria-label={t("canvasB.imageLayers.moveDown", { index: index + 1 })}
                                        disabled={index === 0}
                                        className="grid size-7 place-items-center rounded-full opacity-60 hover:opacity-100 disabled:opacity-20"
                                        onClick={() => change(layer.nodeId, -1)}
                                    >
                                        <ArrowDown className="size-4" />
                                    </button>
                                </>
                            )}
                        </div>
                    );
                })}
            </div>
            <p className="text-xs opacity-60">{t("canvasB.imageLayers.sortHint")}</p>
            {toggleBatchExpanded ? (
                <button
                    type="button"
                    className="flex w-full items-center justify-center gap-2 rounded-[var(--r-md)] px-3 py-2 text-xs font-medium transition-colors"
                    style={{ background: "color-mix(in srgb, var(--workspace-accent) 12%, transparent)", color: "var(--workspace-accent)" }}
                    onClick={() => {
                        toggleBatchExpanded(node.id);
                        setOpen(false);
                    }}
                >
                    <Layers3 className="size-4" />
                    {node.metadata?.imageBatchExpanded ? t("canvasB.imageLayers.collapseOnCanvas") : t("canvasB.imageLayers.expandToCanvas")}
                </button>
            ) : null}
            {extractLayerMaterials ? (
                <button type="button" disabled={node.metadata?.imageLayerMaterials?.status === "loading"} className="text-xs underline disabled:opacity-50" onClick={() => void extractLayerMaterials(node)}>
                    {node.metadata?.imageLayerMaterials?.status === "loading" ? t("canvasB.imageLayers.savingMaterials") : node.metadata?.imageLayerMaterials?.groupId ? t("canvasB.imageLayers.resaveMaterials") : t("canvasB.imageLayers.saveMaterials")}
                </button>
            ) : null}
            <p className="text-xs opacity-60">{t("canvasB.imageLayers.materialsHint")}</p>
            {node.metadata?.imageLayerMaterials?.error ? (
                <p role="alert" className="text-xs text-amber-600 dark:text-amber-400">
                    {node.metadata.imageLayerMaterials.error}
                </p>
            ) : null}
            {group.compositeStatus === "updating" ? (
                <p role="status" className="text-xs">
                    {t("canvasB.imageLayers.updatingComposite")}
                </p>
            ) : null}
            {group.compositeStatus === "error" ? (
                <div role="alert" className="space-y-1 text-xs">
                    <p>{group.compositeError}</p>
                    <button
                        type="button"
                        className="flex items-center gap-1 underline"
                        onClick={() =>
                            updateNode?.(node.id, (current) =>
                                current.metadata?.imageLayerGroup ? { ...current, metadata: { ...current.metadata, imageLayerGroup: { ...current.metadata.imageLayerGroup, compositeStatus: "updating", compositeError: undefined } } } : current,
                            )
                        }
                    >
                        <RefreshCw className="size-3" />
                        {t("canvasB.imageLayers.retryComposite")}
                    </button>
                </div>
            ) : null}
        </div>
    );
    return (
        <Popover ref={popoverRef} open={open} onOpenChange={setOpen} trigger="click" content={panel} placement="leftTop">
            <button
                type="button"
                title={t("canvasB.imageLayers.manageLayers")}
                aria-label={t("canvasB.imageLayers.manageLayers")}
                className="grid size-6 place-items-center rounded bg-black/60 text-white"
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={(event) => event.stopPropagation()}
            >
                <Layers3 className="size-3.5" />
            </button>
        </Popover>
    );
}
