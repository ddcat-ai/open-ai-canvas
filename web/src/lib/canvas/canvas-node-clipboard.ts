/** 复制节点时写入系统剪贴板的格式约定。
 * text/plain 是给文本框看的提示句；节点标记走自定义格式与 text/html 注释，
 * 画布粘贴靠标记识别，不再把内部 ID 暴露到纯文本里。 */
export const CANVAS_NODES_CLIPBOARD_PREFIX = "open-ai-canvas-nodes:";
export const CANVAS_NODES_JSON_CLIPBOARD_PREFIX = "open-ai-canvas-nodes-json:";
export const CANVAS_NODES_CLIPBOARD_CUSTOM_TYPE = "web application/x-open-ai-canvas-nodes";

export function canvasNodesClipboardPlainText(brandName: string) {
    return `当前内容只能在${brandName.trim() || "影策"}画布中粘贴，如需复制图片，请使用右键菜单中“复制为图片”`;
}

export function canvasNodesClipboardMarker(count: number, now = Date.now()) {
    return `${CANVAS_NODES_CLIPBOARD_PREFIX}${now}:${count}`;
}

export function canvasNodesClipboardHtml(marker: string, plainText: string) {
    return `<!--${marker}-->${plainText}`;
}

/** 从自定义格式 / text/html / 旧版 text/plain 里提取节点标记。 */
export function extractCanvasNodesMarker(values: { custom?: string | null; html?: string | null; plain?: string | null }) {
    const custom = values.custom?.trim();
    if (custom?.startsWith(CANVAS_NODES_CLIPBOARD_PREFIX) || custom?.startsWith(CANVAS_NODES_JSON_CLIPBOARD_PREFIX)) return custom;
    const htmlMatch = values.html?.match(/<!--(open-ai-canvas-nodes(?:-json)?:[^>]*?)-->/);
    if (htmlMatch) return htmlMatch[1];
    const plain = values.plain?.trim();
    if (plain?.startsWith(CANVAS_NODES_CLIPBOARD_PREFIX) || plain?.startsWith(CANVAS_NODES_JSON_CLIPBOARD_PREFIX)) return plain;
    return null;
}

/** 纯文本是否为节点复制的提示句或旧标记（画布粘贴时不要当普通文本建节点）。 */
export function isCanvasNodesClipboardPlainText(value: string) {
    const trimmed = value.trim();
    return (
        trimmed.startsWith(CANVAS_NODES_CLIPBOARD_PREFIX) ||
        trimmed.startsWith(CANVAS_NODES_JSON_CLIPBOARD_PREFIX) ||
        /^当前复制的内容只能在.+画布中识别$/.test(trimmed) ||
        /^当前内容只能在.+画布中粘贴，如需复制图片，请使用右键菜单中“复制为图片”$/.test(trimmed)
    );
}
