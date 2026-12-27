import { useEffect, useRef, type Dispatch, type SetStateAction } from "react";

import type { CanvasNodeData, ContextMenuState } from "@/types/canvas";
import { CANVAS_NODES_CLIPBOARD_CUSTOM_TYPE, extractCanvasNodesMarker } from "@/lib/canvas/canvas-node-clipboard";
import { belongsToCanvasChrome, hasCanvasBlockingOverlay, isCanvasControlTarget, isCanvasEditorTarget, isCanvasZoomKey, isUnmodifiedCanvasKey } from "@/lib/canvas/canvas-keyboard-boundary";
import { canvasShortcutAction } from "@/lib/canvas/canvas-shortcuts";

type UseCanvasKeyboardOptions = {
    enabled?: boolean;
    nodesRef: { current: CanvasNodeData[] };
    selectedNodeIdsRef: { current: Set<string> };
    selectedConnectionId: string | null;
    selectedConnectionIdsRef?: { current: Set<string> };
    setSelectedConnectionIds?: Dispatch<SetStateAction<Set<string>>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>>;
    setShortcutRequestNonce: Dispatch<SetStateAction<number>>;
    setInfoNodeId: Dispatch<SetStateAction<string | null>>;
    setCropNodeId: Dispatch<SetStateAction<string | null>>;
    setRegionEditNodeId: Dispatch<SetStateAction<string | null>>;
    setAnnotationNodeId: Dispatch<SetStateAction<string | null>>;
    saveCanvasProject: (options?: { requireRemote?: boolean }) => unknown;
    zoomToActualSize: () => void;
    fitCanvasContent: () => void;
    fitCanvasSelection: () => void;
    undoCanvas: () => void;
    redoCanvas: () => void;
    cancelSelectionBox: () => void;
    copySelectedNodes: () => void;
    pasteCopiedNodes: () => boolean;
    restoreCopiedNodesFromText: (value: string) => boolean;
    shouldPreferCopiedNodes: () => boolean;
    pasteSystemClipboard: (position?: undefined, clipboardEvent?: ClipboardEvent | null) => Promise<boolean> | boolean;
    deleteNodes: (ids: Set<string>) => void;
    deleteConnections: (ids: ReadonlySet<string>) => void;
    deselectCanvas: () => void;
    onExitReferencePick?: () => void;
    zoomCanvasIn: () => void;
    zoomCanvasOut: () => void;
    focusMode: boolean;
    exitFocusMode: () => void;
    toggleFocusMode: () => void;
    onOpenSearch: () => void;
    beginBatchConnection: () => void;
    allowCanvasMutations?: boolean;
    canvasRef?: { current: HTMLDivElement | null };
    isNodeInteractionActive?: () => boolean;
    onAutoArrange?: () => void;
    hasPendingConfirmation?: () => boolean;
    canToggleShortcuts?: () => boolean;
    onOpenCreateMenu?: (point?: { x: number; y: number }) => void;
    /** 自动整理预览等待确认时，Esc 采纳当前布局，不撤销也不清选择。 */
    onKeepArrangement?: () => void;
};

type TextSelectionLike = { isCollapsed: boolean; rangeCount: number; toString(): string };

export function hasCanvasTextSelection(selection: TextSelectionLike | null | undefined) {
    return Boolean(selection && !selection.isCollapsed && selection.rangeCount > 0 && selection.toString());
}

export function useCanvasKeyboard({
    enabled = true,
    nodesRef,
    selectedNodeIdsRef,
    selectedConnectionId,
    selectedConnectionIdsRef,
    setSelectedConnectionIds,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setContextMenu,
    setShortcutRequestNonce,
    setInfoNodeId,
    setCropNodeId,
    setRegionEditNodeId,
    setAnnotationNodeId,
    saveCanvasProject,
    zoomToActualSize,
    fitCanvasContent,
    fitCanvasSelection,
    undoCanvas,
    redoCanvas,
    cancelSelectionBox,
    copySelectedNodes,
    pasteCopiedNodes,
    restoreCopiedNodesFromText,
    shouldPreferCopiedNodes,
    pasteSystemClipboard,
    deleteNodes,
    deleteConnections,
    deselectCanvas,
    onExitReferencePick,
    zoomCanvasIn,
    zoomCanvasOut,
    focusMode,
    exitFocusMode,
    toggleFocusMode,
    onOpenSearch,
    beginBatchConnection,
    allowCanvasMutations = true,
    canvasRef,
    isNodeInteractionActive,
    onAutoArrange,
    hasPendingConfirmation,
    canToggleShortcuts,
    onOpenCreateMenu,
    onKeepArrangement,
}: UseCanvasKeyboardOptions) {
    const lastPointerRef = useRef<null | { x: number; y: number }>(null);
    useEffect(() => {
        if (!enabled) return;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.isComposing || event.keyCode === 229) return;
            const target = event.target instanceof Element ? event.target : null;
            const canvas = canvasRef?.current;
            const key = event.key.toLowerCase();
            const mod = event.metaKey || event.ctrlKey;
            const editing = isCanvasEditorTarget(target);
            const control = isCanvasControlTarget(target) || Boolean(target?.closest("[data-node-id], [data-connection-id]"));
            const repeat = event.repeat;
            if (editing || !belongsToCanvasChrome(target, canvas) || hasCanvasBlockingOverlay(target, canvas)) return;
            if (event.key === "Tab") {
                if (!isUnmodifiedCanvasKey(event, "tab") || repeat || !allowCanvasMutations || onExitReferencePick || control || selectedNodeIdsRef.current.size || selectedConnectionId || selectedConnectionIdsRef?.current.size) return;
                if (!canvasShortcutAction(event) || !onOpenCreateMenu) return;
                event.preventDefault();
                const point = lastPointerRef.current;
                const rect = canvas?.getBoundingClientRect();
                const inside = point && rect && point.x >= rect.left && point.x <= rect.right && point.y >= rect.top && point.y <= rect.bottom;
                onOpenCreateMenu(inside ? point : undefined);
                return;
            }
            if (mod && !event.altKey && isCanvasZoomKey(key, event.code)) {
                event.preventDefault();
                if (repeat) return;
                if (key === "+" || key === "=" || event.code === "NumpadAdd") zoomCanvasIn();
                else if (key === "-" || key === "_" || event.code === "NumpadSubtract") zoomCanvasOut();
                else if (key === "2") fitCanvasContent();
                else if (key === "3") fitCanvasSelection();
                else zoomToActualSize();
                return;
            }
            if (event.key === "Escape") {
                if (onKeepArrangement && !mod && !event.altKey && !event.shiftKey) {
                    event.preventDefault();
                    event.stopPropagation();
                    if (!repeat) onKeepArrangement();
                    return;
                }
                if (isNodeInteractionActive?.()) {
                    event.preventDefault();
                    event.stopPropagation();
                    canvas?.dispatchEvent(new CustomEvent("canvas:pointer-cancel", { detail: { reason: "escape" } }));
                    return;
                }
                if (onExitReferencePick) {
                    if (document.querySelector("[data-canvas-resource-mention-menu]")) return;
                    event.preventDefault();
                    event.stopPropagation();
                    if (!repeat) onExitReferencePick();
                    return;
                }
                if (focusMode && !selectedNodeIdsRef.current.size && !selectedConnectionId && !selectedConnectionIdsRef?.current.size) {
                    event.stopPropagation();
                    if (!repeat) exitFocusMode();
                    return;
                }
                if (repeat || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
                if (event.defaultPrevented && !selectedNodeIdsRef.current.size && !selectedConnectionIdsRef?.current.size && !selectedConnectionId) return;
                setInfoNodeId(null);
                setCropNodeId(null);
                setRegionEditNodeId(null);
                setAnnotationNodeId(null);
                deselectCanvas();
                return;
            }
            // 画布控件上的无修饰键留给控件自身（按钮、滑杆、菜单项），带修饰键仍是画布命令。
            if (control && !mod) return;
            if (!allowCanvasMutations) return;
            if (mod && !event.altKey && key === "s") {
                event.preventDefault();
                event.stopPropagation();
                if (!repeat) void saveCanvasProject({ requireRemote: false });
                return;
            }
            if (mod && !event.altKey && (key === "f" || event.code === "F5")) {
                event.preventDefault();
                event.stopPropagation();
                if (!repeat) {
                    if (event.shiftKey) toggleFocusMode();
                    else onOpenSearch();
                }
                return;
            }
            if (event.altKey && !mod && !event.shiftKey && key === "l") {
                event.preventDefault();
                if (!repeat && selectedNodeIdsRef.current.size > 0) beginBatchConnection();
                return;
            }
            if (event.key === "?") {
                if (mod || event.altKey) return;
                event.preventDefault();
                if (!repeat && canToggleShortcuts?.() !== false) setShortcutRequestNonce((value) => value + 1);
                return;
            }
            // macOS 的 Option+Shift+F 可能产生非拉丁字符，按物理键识别。
            if (event.altKey && event.shiftKey && !mod && event.code === "KeyF") {
                if (repeat || onExitReferencePick || !onAutoArrange || hasPendingConfirmation?.()) return;
                event.preventDefault();
                event.stopPropagation();
                onAutoArrange();
                return;
            }
            if (mod && !event.altKey && key === "z") {
                event.preventDefault();
                if (repeat) return;
                if (event.shiftKey) redoCanvas();
                else undoCanvas();
                return;
            }
            if (mod && !event.altKey && key === "y") {
                event.preventDefault();
                if (!repeat) redoCanvas();
                return;
            }
            if (mod && !event.altKey && key === "a") {
                event.preventDefault();
                if (repeat) return;
                setSelectedNodeIds(new Set(nodesRef.current.map((node) => node.id)));
                setSelectedConnectionId(null);
                if (selectedConnectionIdsRef) selectedConnectionIdsRef.current = new Set();
                setSelectedConnectionIds?.(new Set());
                setContextMenu(null);
                cancelSelectionBox();
                return;
            }
            if (mod && !event.altKey && key === "c") {
                if (hasCanvasTextSelection(window.getSelection())) return;
                event.preventDefault();
                copySelectedNodes();
                return;
            }
            if (mod && !event.altKey && key === "v") {
                if (repeat) return;
                if (!shouldPreferCopiedNodes()) return;
                event.preventDefault();
                if (pasteCopiedNodes()) return;
                void navigator.clipboard
                    ?.readText?.()
                    .then((text) => {
                        if (restoreCopiedNodesFromText(text)) pasteCopiedNodes();
                    })
                    .catch(() => undefined);
                return;
            }
            if ((event.key === "Delete" || event.key === "Backspace") && !event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey) {
                if (repeat || isNodeInteractionActive?.()) return;
                // 删除会清空选区，先保留本次动作的全部目标。
                const ids = new Set(selectedNodeIdsRef.current);
                const edges = new Set(selectedConnectionIdsRef?.current);
                if (!ids.size && !edges.size && selectedConnectionId) edges.add(selectedConnectionId);
                if (!ids.size && !edges.size) return;
                event.preventDefault();
                if (ids.size) deleteNodes(ids);
                if (edges.size) {
                    deleteConnections(edges);
                    if (selectedConnectionIdsRef) selectedConnectionIdsRef.current = new Set();
                    setSelectedConnectionIds?.(new Set());
                }
            }
        };
        const handlePointerMove = (event: PointerEvent) => {
            lastPointerRef.current = { x: event.clientX, y: event.clientY };
        };
        const handlePaste = (event: ClipboardEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            const host = canvasRef?.current;
            if (!belongsToCanvasChrome(target, host)) return;
            // 粘贴只应让位给真正的输入控件和浮层；画布工具条按钮不接收文本粘贴，但要允许画布粘贴回落。
            if (!allowCanvasMutations || isCanvasEditorTarget(target) || hasCanvasBlockingOverlay(target, host)) return;
            event.preventDefault();
            const marker = extractCanvasNodesMarker({ custom: event.clipboardData?.getData(CANVAS_NODES_CLIPBOARD_CUSTOM_TYPE), html: event.clipboardData?.getData("text/html"), plain: event.clipboardData?.getData("text/plain") });
            if (marker && restoreCopiedNodesFromText(marker) && pasteCopiedNodes()) return;
            if (shouldPreferCopiedNodes() && pasteCopiedNodes()) return;
            void (async () => {
                const handled = await pasteSystemClipboard(undefined, event);
                if (!handled) pasteCopiedNodes();
            })();
        };
        window.addEventListener("keydown", handleKeyDown, true);
        window.addEventListener("pointermove", handlePointerMove, { capture: true, passive: true });
        window.addEventListener("paste", handlePaste, true);
        return () => {
            window.removeEventListener("keydown", handleKeyDown, true);
            window.removeEventListener("pointermove", handlePointerMove, true);
            window.removeEventListener("paste", handlePaste, true);
        };
    }, [
        enabled,
        canvasRef,
        allowCanvasMutations,
        isNodeInteractionActive,
        onAutoArrange,
        hasPendingConfirmation,
        canToggleShortcuts,
        onOpenCreateMenu,
        onKeepArrangement,
        beginBatchConnection,
        cancelSelectionBox,
        copySelectedNodes,
        deleteConnections,
        deleteNodes,
        deselectCanvas,
        exitFocusMode,
        fitCanvasContent,
        fitCanvasSelection,
        focusMode,
        nodesRef,
        onExitReferencePick,
        onOpenSearch,
        pasteCopiedNodes,
        pasteSystemClipboard,
        redoCanvas,
        restoreCopiedNodesFromText,
        saveCanvasProject,
        selectedConnectionId,
        selectedConnectionIdsRef,
        selectedNodeIdsRef,
        setAnnotationNodeId,
        setContextMenu,
        setCropNodeId,
        setInfoNodeId,
        setRegionEditNodeId,
        setSelectedConnectionId,
        setSelectedConnectionIds,
        setSelectedNodeIds,
        setShortcutRequestNonce,
        shouldPreferCopiedNodes,
        toggleFocusMode,
        undoCanvas,
        zoomCanvasIn,
        zoomCanvasOut,
        zoomToActualSize,
    ]);
}
