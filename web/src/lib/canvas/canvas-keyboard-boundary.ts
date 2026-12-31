const EDITABLE = 'input, textarea, select, [contenteditable]:not([contenteditable="false"]), [data-lexical-editor="true"], [data-slate-editor="true"]';
const EXTENSIBLE_ENTRY = `${EDITABLE}, [data-canvas-wheel-scroll]`;
const OVERLAY_SELECTOR =
    '.ant-modal-wrap, .ant-drawer-content-wrapper, .ant-dropdown, .ant-select-dropdown, .ant-picker-dropdown, .ant-popover, [role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"], [role="tree"], [role="combobox"], [aria-modal="true"], [data-canvas-context-menu], [data-canvas-resource-mention-menu], [data-canvas-node-type-menu]';
const CONTROL_SELECTOR = `[data-canvas-no-zoom], ${EXTENSIBLE_ENTRY}`;
const GLOBAL_VIEW_KEYS = new Set(["+", "=", "-", "_", "0", "1", "2", "3"]);
const FLOATING_BOUNDARY = ".canvas-node-toolbar, .canvas-node-toolbar-menu, .canvas-project-top-bar, .canvas-bottom-toolbar, .canvas-floating-dock, .canvas-shortcuts-shell";

function rendered(element: Element) {
    if (element.closest("[hidden], [aria-hidden='true'], [inert]")) return false;
    if (typeof window !== "undefined" && window.getComputedStyle(element).visibility === "hidden") return false;
    return element.getClientRects().length > 0;
}

export function isCanvasEditorTarget(target: Element | null) {
    return Boolean(target?.closest(EDITABLE));
}

/** 焦点或事件所在的已渲染浮层属于该输入时，画布不应抢占其按键。 */
export function hasCanvasBlockingOverlay(target: Element | null, canvas?: Element | null) {
    const doc = target?.ownerDocument ?? canvas?.ownerDocument ?? (typeof document === "undefined" ? undefined : document);
    if (!doc) return false;
    if (target?.closest("[aria-expanded='true'], [aria-haspopup='dialog'], [aria-haspopup='menu'], [aria-haspopup='listbox']")) return true;
    return Array.from(doc.querySelectorAll(OVERLAY_SELECTOR)).some((element) => {
        // 常驻节点里的树和下拉输入只接管自身焦点，弹出的菜单和模态层接管整个画布。
        if (!element.contains(target) && element.matches('[role="tree"], [role="combobox"]:not([aria-expanded="true"])')) return false;
        return rendered(element);
    });
}

export function isCanvasControlTarget(target: Element | null) {
    return Boolean(
        target?.closest(
            `${CONTROL_SELECTOR}, button, a[href], summary, [role="button"], [role="textbox"], [role="checkbox"], [role="switch"], [role="slider"], [role="separator"][tabindex], [role="tab"], [role="menuitem"], [aria-pressed], ${FLOATING_BOUNDARY}`,
        ),
    );
}

export function belongsToCanvasChrome(target: Element | null, canvas: Element | null | undefined) {
    if (!target) return false;
    if (!canvas) return true;
    if (!canvas.isConnected) return false;
    const doc = target.ownerDocument;
    if (target === doc.body || target === doc.documentElement) return doc === canvas.ownerDocument;
    const viewport = target.closest("[data-canvas-viewport]");
    if (viewport) return viewport === canvas;
    const owner = target.closest("[data-canvas-owner]");
    if (owner) return owner.getAttribute("data-canvas-owner") === canvas.getAttribute("data-canvas-owner");
    return Boolean(target.closest("main#canvas-main")?.contains(canvas));
}

export function isUnmodifiedCanvasKey(event: KeyboardEvent, key: string) {
    return !event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey && event.key.toLowerCase() === key;
}

export function isCanvasZoomKey(key: string, code?: string) {
    return GLOBAL_VIEW_KEYS.has(key.toLowerCase()) || code === "NumpadAdd" || code === "NumpadSubtract" || code === "Numpad0";
}
