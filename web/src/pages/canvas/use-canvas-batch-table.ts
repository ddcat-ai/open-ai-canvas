import { translate } from "@/i18n";
import { useCallback, useMemo, useState, type Dispatch, type SetStateAction } from "react";
import { App } from "antd";
import { nanoid } from "nanoid";

import { MAX_BATCH_REFERENCE_COLUMNS, batchGenerationRows, batchReferenceColumns, batchReferenceHandleId, insertBatchRow, removeLastBatchReferenceColumn, reorderBatchReferenceColumns } from "@/lib/canvas/canvas-batch-table";
import { reconcileBatchCellConnections } from "@/lib/canvas/canvas-batch-references";
import { patchCanvasBatchTableData, prepareCanvasBatchTableGeneration, type CanvasBatchGenerationTarget } from "@/lib/canvas/canvas-batch-table-state";
import { notifyMissingModelConfig } from "@/components/missing-model-config";
import { useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import type { CanvasBatchRow, CanvasBatchTableData, CanvasConnection, CanvasGenerationBatchMode, CanvasNodeData } from "@/types/canvas";
import type { BatchGenerationSettings } from "@/components/canvas/batch-generation-settings-dialog";
import type { Asset } from "@/stores/use-asset-store";

type Options = {
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    assets: Asset[];
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    enqueueGenerationBatch: (sourceNodeId: string, mode: CanvasGenerationBatchMode, targets: CanvasBatchGenerationTarget[], options?: { concurrency?: number }) => string | undefined;
};

type PendingBatchGen = {
    nodeId: string;
    rows: CanvasBatchRow[];
    concurrency: number;
    tableSnapshot: string;
    requestedRowIds?: string[];
};

export function useCanvasBatchTable({ nodesRef, connectionsRef, assets, setNodes, setConnections, setSelectedNodeIds, enqueueGenerationBatch }: Options) {
    const { message } = App.useApp();
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);

    const [batchGenDialog, setBatchGenDialog] = useState<{ open: boolean; pending: PendingBatchGen | null }>({ open: false, pending: null });

    const patchTable = useCallback(
        (nodeId: string, patch: Partial<CanvasBatchTableData>) => {
            const next = nodesRef.current.map((node) => {
                if (node.id !== nodeId || node.metadata?.locked) return node;
                return { ...node, metadata: { ...node.metadata, batchTable: patchCanvasBatchTableData(node.metadata?.batchTable, patch) } };
            });
            const edges = reconcileBatchCellConnections(next, connectionsRef.current);
            setNodes(next);
            setConnections(edges);
        },
        [nodesRef, connectionsRef, setNodes, setConnections],
    );

    const updateRow = useCallback(
        (nodeId: string, rowId: string, patch: Partial<CanvasBatchRow>) => {
            const node = nodesRef.current.find((item) => item.id === nodeId);
            if (!node?.metadata?.batchTable) return;
            patchTable(nodeId, { rows: node.metadata.batchTable.rows.map((row) => (row.id === rowId ? { ...row, ...patch } : row)) });
        },
        [nodesRef, patchTable],
    );

    const addRow = useCallback(
        (nodeId: string, afterRowId?: string) => {
            const table = nodesRef.current.find((item) => item.id === nodeId)?.metadata?.batchTable;
            if (!table) return;
            const inserted = insertBatchRow(table, afterRowId);
            if (!inserted) return;
            patchTable(nodeId, { rows: inserted.rows });
            return inserted.row.id;
        },
        [nodesRef, patchTable],
    );

    const removeRow = useCallback(
        (nodeId: string, rowId: string) => {
            const table = nodesRef.current.find((item) => item.id === nodeId)?.metadata?.batchTable;
            if (!table) return;
            patchTable(nodeId, { rows: table.rows.filter((row) => row.id !== rowId) });
        },
        [nodesRef, patchTable],
    );

    const addReferenceColumn = useCallback(
        (nodeId: string) => {
            const table = nodesRef.current.find((item) => item.id === nodeId)?.metadata?.batchTable;
            if (!table) return;
            const columns = batchReferenceColumns(table);
            if (columns.length >= MAX_BATCH_REFERENCE_COLUMNS) return message.info(translate("canvasPage.batchTable.maxReferenceColumns", { count: MAX_BATCH_REFERENCE_COLUMNS }));
            const nextIndex = columns.length + 1;
            patchTable(nodeId, { referenceColumns: [...columns, { id: `reference-${nanoid()}`, label: translate("canvasPage.batchTable.referenceColumn", { index: nextIndex }) }] });
        },
        [message, nodesRef, patchTable],
    );

    const removeReferenceColumn = useCallback(
        (nodeId: string) => {
            const table = nodesRef.current.find((item) => item.id === nodeId)?.metadata?.batchTable;
            if (!table) return;
            const columns = batchReferenceColumns(table);
            const nextTable = removeLastBatchReferenceColumn(table);
            if (!nextTable) return message.info(translate("canvasPage.batchTable.minReferenceColumns"));
            patchTable(nodeId, nextTable);
            const removed = columns.at(-1);
            if (removed) {
                const handleId = batchReferenceHandleId(removed.id);
                setConnections((current) => current.filter((connection) => !(connection.toNodeId === nodeId && connection.toHandleId === handleId)));
            }
        },
        [message, nodesRef, patchTable, setConnections],
    );

    const reorderReferenceColumns = useCallback(
        (nodeId: string, fromColumnId: string, toColumnId: string) => {
            const table = nodesRef.current.find((item) => item.id === nodeId)?.metadata?.batchTable;
            if (!table) return;
            const nextTable = reorderBatchReferenceColumns(table, fromColumnId, toColumnId);
            if (nextTable !== table) patchTable(nodeId, nextTable);
        },
        [nodesRef, patchTable],
    );

    const executeBatchGeneration = useCallback(
        (pending: PendingBatchGen, settings: BatchGenerationSettings) => {
            const { nodeId, rows, concurrency } = pending;
            const sourceNode = nodesRef.current.find((item) => item.id === nodeId);
            const table = sourceNode?.metadata?.batchTable;
            if (!sourceNode || !table) return;

            const selectableRowIds = new Set(batchGenerationRows(sourceNode, nodesRef.current, pending.requestedRowIds).map((row) => row.id));
            if (JSON.stringify(table) !== pending.tableSnapshot || !rows.every((row) => selectableRowIds.has(row.id))) {
                message.warning(translate("canvasPage.batchTable.stateChanged"));
                return;
            }

            const mergedConfig = { ...effectiveConfig, ...settings };
            if (!isAiConfigReady(mergedConfig, mergedConfig.imageModel || mergedConfig.model)) {
                message.error(translate("canvasPage.batchTable.modelNotConfigured"));
                return;
            }

            let prepared: ReturnType<typeof prepareCanvasBatchTableGeneration>;
            try {
                prepared = prepareCanvasBatchTableGeneration({ nodes: nodesRef.current, connections: connectionsRef.current, sourceNodeId: nodeId, rows, config: effectiveConfig, settings, assets });
            } catch (error) {
                message.error(error instanceof Error ? error.message : translate("canvasPage.batchTable.snapshotFailed"));
                return;
            }
            const { nodes: nextNodes, connections: nextConnections, targets } = prepared;
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            setNodes(nextNodes);
            setConnections(nextConnections);
            setSelectedNodeIds(new Set(targets.map((target) => target.nodeId)));
            if (enqueueGenerationBatch(nodeId, "batch_image", targets, { concurrency })) message.success(translate("canvasPage.batchTable.queued", { count: targets.length }));
        },
        [assets, connectionsRef, effectiveConfig, enqueueGenerationBatch, isAiConfigReady, message, nodesRef, setConnections, setNodes, setSelectedNodeIds],
    );

    const generateRows = useCallback(
        (nodeId: string, requestedRowIds?: string[]) => {
            const sourceNode = nodesRef.current.find((item) => item.id === nodeId);
            const table = sourceNode?.metadata?.batchTable;
            if (!sourceNode || !table) return;
            const imageModel = effectiveConfig.imageModel || effectiveConfig.model;
            if (!isAiConfigReady(effectiveConfig, imageModel)) {
                notifyMissingModelConfig(message);
                return;
            }
            const rows = batchGenerationRows(sourceNode, nodesRef.current, requestedRowIds);
            if (!rows.length) return message.info(translate("canvasPage.batchTable.nothingToSubmit"));

            setBatchGenDialog({ open: true, pending: { nodeId, rows, concurrency: table.concurrency, tableSnapshot: JSON.stringify(table), requestedRowIds } });
        },
        [effectiveConfig, isAiConfigReady, message, nodesRef],
    );

    const closeBatchGenDialog = useCallback(() => {
        setBatchGenDialog({ open: false, pending: null });
    }, []);

    const confirmBatchGenDialog = useCallback(
        (settings: BatchGenerationSettings) => {
            if (batchGenDialog.pending) {
                executeBatchGeneration(batchGenDialog.pending, settings);
            }
            setBatchGenDialog({ open: false, pending: null });
        },
        [batchGenDialog.pending, executeBatchGeneration],
    );

    const dialogConfig = useMemo(() => effectiveConfig, [effectiveConfig]);

    return {
        addReferenceColumn,
        addRow,
        generateRows,
        patchTable,
        removeReferenceColumn,
        removeRow,
        reorderReferenceColumns,
        updateRow,
        batchGenDialogOpen: batchGenDialog.open,
        batchGenDialogRowCount: batchGenDialog.pending?.rows.length ?? 0,
        batchGenDialogConcurrency: batchGenDialog.pending?.concurrency ?? 1,
        batchGenDialogConfig: dialogConfig,
        closeBatchGenDialog,
        confirmBatchGenDialog,
    };
}
