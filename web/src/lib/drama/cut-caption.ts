function textLines(context: CanvasRenderingContext2D, text: string, maxWidth: number) {
    const lines: string[] = [];
    for (const paragraph of text.split("\n")) {
        let line = "";
        for (const char of paragraph) {
            if (line && context.measureText(line + char).width > maxWidth) {
                lines.push(line);
                line = "";
            }
            line += char;
        }
        lines.push(line);
    }
    return lines;
}

export function paintCutTitleCard(canvas: HTMLCanvasElement, text: string) {
    const context = canvas.getContext("2d");
    if (!context) throw new Error("无法绘制黑底字卡");
    const { width, height } = canvas;
    context.fillStyle = "black";
    context.fillRect(0, 0, width, height);
    const fontSize = Math.round(Math.min(width, height) / 16);
    context.font = `600 ${fontSize}px system-ui, sans-serif`;
    context.fillStyle = "white";
    context.textAlign = "center";
    context.textBaseline = "middle";
    const lines = textLines(context, text, width * 0.82);
    lines.forEach((line, index) => context.fillText(line, width / 2, height / 2 + (index - (lines.length - 1) / 2) * fontSize * 1.4));
}

import type { CutCaptionStyle } from "./episode-cut";

export const CUT_CAPTION_STYLE_OPTIONS: Array<{ value: CutCaptionStyle; label: string }> = [
    { value: "classic", label: "经典描边白字" },
    { value: "drama_gold", label: "短剧爆款黄字" },
    { value: "cinema_bar", label: "影院黑底字幕条" },
    { value: "minimal_white", label: "极简质感白字" },
];

export function paintCutCaption(canvas: HTMLCanvasElement, text: string, style: CutCaptionStyle = "classic") {
    const context = canvas.getContext("2d");
    if (!context) throw new Error("无法绘制字幕");
    const { width, height } = canvas;
    context.clearRect(0, 0, width, height);
    if (!text.trim()) return;
    const portrait = height > width;
    const baseSize = Math.round(Math.min(width, height) / (style === "drama_gold" ? 21 : style === "minimal_white" ? 26 : 24));
    const maxWidth = width * (portrait ? 0.8 : 0.86);
    context.font = `${style === "minimal_white" ? 500 : 600} ${baseSize}px system-ui, -apple-system, sans-serif`;
    context.textAlign = "center";
    context.textBaseline = "alphabetic";
    context.lineJoin = "round";
    const lines = textLines(context, text, maxWidth);
    const lineHeight = baseSize * (style === "minimal_white" ? 1.4 : 1.32);
    // 竖屏爆款黄字主动抬高至 0.78，避开抖音/红果底部标题与进度条遮挡区。
    const anchorY = height * (style === "drama_gold" && portrait ? 0.78 : portrait ? 0.83 : 0.89);

    if (style === "cinema_bar") {
        const widest = Math.max(...lines.map((line) => context.measureText(line).width));
        const padX = baseSize * 0.65;
        const padY = baseSize * 0.36;
        const blockHeight = lines.length * lineHeight;
        const boxY = anchorY - blockHeight + (lineHeight - baseSize) * 0.45 - padY;
        const boxW = Math.min(width * 0.92, widest + padX * 2);
        const boxH = blockHeight + padY * 1.8;
        const boxX = (width - boxW) / 2;
        const radius = Math.round(baseSize * 0.28);
        context.fillStyle = "rgba(12, 12, 14, 0.76)";
        context.beginPath();
        context.roundRect(boxX, boxY, boxW, boxH, radius);
        context.fill();
        context.fillStyle = "#ffffff";
        lines.forEach((line, index) => {
            const baseline = anchorY - (lines.length - index - 1) * lineHeight;
            context.fillText(line, width / 2, baseline);
        });
        return;
    }

    if (style === "minimal_white") {
        context.shadowColor = "rgba(0, 0, 0, 0.72)";
        context.shadowBlur = baseSize * 0.28;
        context.shadowOffsetY = Math.max(1, Math.round(baseSize * 0.06));
        context.fillStyle = "rgba(255, 255, 255, 0.96)";
        lines.forEach((line, index) => {
            const baseline = anchorY - (lines.length - index - 1) * lineHeight;
            context.fillText(line, width / 2, baseline);
        });
        context.shadowColor = "transparent";
        return;
    }

    if (style === "drama_gold") {
        context.lineWidth = Math.max(3, baseSize / 7);
        context.strokeStyle = "#16120c";
        context.shadowColor = "rgba(0, 0, 0, 0.55)";
        context.shadowBlur = baseSize * 0.2;
        context.shadowOffsetY = Math.max(2, Math.round(baseSize * 0.08));
        context.fillStyle = "#FFE44D";
        lines.forEach((line, index) => {
            const baseline = anchorY - (lines.length - index - 1) * lineHeight;
            context.strokeText(line, width / 2, baseline);
            context.fillText(line, width / 2, baseline);
        });
        context.shadowColor = "transparent";
        return;
    }

    context.lineWidth = baseSize / 9;
    context.strokeStyle = "#161616";
    context.fillStyle = "white";
    lines.forEach((line, index) => {
        const baseline = anchorY - (lines.length - index - 1) * lineHeight;
        context.strokeText(line, width / 2, baseline);
        context.fillText(line, width / 2, baseline);
    });
}
