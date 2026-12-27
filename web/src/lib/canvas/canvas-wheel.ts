export type CanvasZoomProfile = "auto" | "standard" | "sensitive";

// 浏览器可能将一个滚轮刻度拆成若干事件。速度只依赖输入协议和用户偏好，禁止从单次幅度推断。
export function canvasWheelZoomFactor(deltaY: number, deltaMode: number, profile: CanvasZoomProfile, macPinch: boolean) {
    if (!Number.isFinite(deltaY)) return 1;
    if (profile === "auto") {
        const units = deltaMode === 0 ? 0.002 : deltaMode === 1 ? 0.05 : 1;
        return 2 ** (-deltaY * units * (macPinch ? 10 : 1));
    }
    const pixels = deltaY * (deltaMode === 1 ? 16 : deltaMode === 2 ? 720 : 1);
    return 1.1 ** (-pixels / (profile === "sensitive" ? 24 : 72));
}
