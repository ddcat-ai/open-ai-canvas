import type { CanvasDisplayConnection, CanvasNodeData } from "@/types/canvas";
import { parseBatchCellHandle } from "./canvas-batch-references";
import { isActiveGenerationBatchItemStatus } from "./canvas-generation-batch";
import { isCanvasNodeGenerating } from "./canvas-node-task-state";

const MAX_ANIMATED_CONNECTIONS = 20;
export const GENERATION_FLOW_DURATION_MS = 3200;
export type GenerationFlow = { mode: "animated" | "static"; delayMs: number };

function generatingBatchRows(node: CanvasNodeData, nodeById: ReadonlyMap<string, CanvasNodeData>) {
    const rows = new Set<string>();
    for (const batch of node.metadata?.generationBatches || []) {
        if (batch.mode !== "batch_image") continue;
        for (const item of batch.items) {
            if (isActiveGenerationBatchItemStatus(item.status)) rows.add(item.rowId);
        }
    }
    for (const row of node.metadata?.batchTable?.rows || []) {
        if (row.outputNodeId && isCanvasNodeGenerating(nodeById.get(row.outputNodeId))) rows.add(row.id);
    }
    return rows;
}

export function planCanvasConnectionFlow({
    displayConnections,
    nodeById,
    relatedConnectionIds,
    selectedConnectionIds,
    selectedConnectionId,
}: {
    displayConnections: readonly CanvasDisplayConnection[];
    nodeById: ReadonlyMap<string, CanvasNodeData>;
    relatedConnectionIds?: ReadonlySet<string>;
    selectedConnectionIds?: ReadonlySet<string>;
    selectedConnectionId?: string | null;
}) {
    const generation = new Map<string, GenerationFlow>();
    const animatedByTarget = new Map<string, string[]>();
    const batchRows = new Map<string, Set<string>>();
    let generatingCount = 0;
    let highlighted = 0;
    for (const { connection } of displayConnections) {
        const target = nodeById.get(connection.toNodeId);
        let generating = isCanvasNodeGenerating(target);
        if (!generating && target?.metadata?.batchTable) {
            let rows = batchRows.get(target.id);
            if (!rows) {
                rows = generatingBatchRows(target, nodeById);
                batchRows.set(target.id, rows);
            }
            const cell = parseBatchCellHandle(connection.toHandleId);
            generating = cell ? rows.has(cell.rowId) : rows.size > 0;
        }
        if (generating) {
            generatingCount++;
            if (generatingCount > MAX_ANIMATED_CONNECTIONS) {
                generation.set(connection.id, { mode: "static", delayMs: 0 });
                continue;
            }
            const incoming = animatedByTarget.get(connection.toNodeId) ?? [];
            incoming.push(connection.id);
            animatedByTarget.set(connection.toNodeId, incoming);
        } else if (relatedConnectionIds?.has(connection.id) || selectedConnectionIds?.has(connection.id) || selectedConnectionId === connection.id) {
            highlighted++;
        }
    }
    for (const incoming of animatedByTarget.values()) {
        incoming.sort().forEach((id, index) => {
            const delayMs = -Math.round((GENERATION_FLOW_DURATION_MS * (index + 0.5)) / incoming.length);
            generation.set(id, { mode: "animated", delayMs });
        });
    }
    const bulk = (selectedConnectionIds?.size ?? 0) > MAX_ANIMATED_CONNECTIONS || generation.size + highlighted > MAX_ANIMATED_CONNECTIONS;
    return { generation, bulk };
}
