import { CANVAS_WHEEL_GESTURE_IDLE_MS } from "./canvas-wheel-intent";

// 长帧后计时器可能先于最后一次绘制触发。等预览落地并连续两帧没有新输入再提交。
export function createCanvasViewportIdle() {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let frame: number | undefined;
    let sequence = 0;

    function cancel() {
        sequence++;
        if (timer !== undefined) clearTimeout(timer);
        if (frame !== undefined) cancelAnimationFrame(frame);
        timer = undefined;
        frame = undefined;
    }

    function schedule(pending: () => boolean, commit: () => void) {
        cancel();
        const input = sequence;
        let quiet = 0;
        const check = () => {
            if (input !== sequence) return;
            quiet = pending() ? 0 : quiet + 1;
            if (quiet < 2) {
                frame = requestAnimationFrame(check);
                return;
            }
            frame = undefined;
            commit();
        };
        timer = setTimeout(() => {
            if (input !== sequence) return;
            timer = undefined;
            frame = requestAnimationFrame(check);
        }, CANVAS_WHEEL_GESTURE_IDLE_MS);
    }

    return { schedule, cancel, active: () => timer !== undefined || frame !== undefined };
}
