/**
 * 节点高亮闪一下：复用 Agent 镜头跟随的外圈 pulse 样式
 * （canvas-agent-focus.css 的 [data-agent-focus-pulse]），动画结束移除标记。
 */
const PULSE_MS = 1400;
const timers = new Map<HTMLElement, ReturnType<typeof setTimeout>>();

export function pulseCanvasNodes(nodeIds: readonly string[]) {
    if (typeof document === "undefined" || !nodeIds.length) return;
    // 等新节点挂载后再打标记，首帧就能看到闪烁。
    requestAnimationFrame(() => {
        for (const id of nodeIds) {
            const element = document.querySelector<HTMLElement>(`[data-node-id="${CSS.escape(id)}"]`);
            if (!element) continue;
            const previous = timers.get(element);
            if (previous) clearTimeout(previous);
            // 先移除再强制回流，连续粘贴同一位置时动画能重新播放。
            delete element.dataset.agentFocusPulse;
            void element.offsetWidth;
            element.dataset.agentFocusPulse = "true";
            timers.set(
                element,
                setTimeout(() => {
                    delete element.dataset.agentFocusPulse;
                    timers.delete(element);
                }, PULSE_MS),
            );
        }
    });
}
