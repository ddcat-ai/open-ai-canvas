export function paintCutCaption(canvas: HTMLCanvasElement, text: string) {
    const context = canvas.getContext("2d");
    if (!context) throw new Error("无法绘制字幕");
    const { width, height } = canvas;
    context.clearRect(0, 0, width, height);
    if (!text.trim()) return;
    const fontSize = Math.round(Math.min(width, height) / 24);
    context.font = `600 ${fontSize}px system-ui, sans-serif`;
    context.textAlign = "center";
    context.lineJoin = "round";
    context.lineWidth = fontSize / 9;
    context.strokeStyle = "#161616";
    context.fillStyle = "white";
    const lines: string[] = [];
    for (const paragraph of text.split("\n")) {
        let line = "";
        for (const char of paragraph) {
            if (line && context.measureText(line + char).width > width * 0.88) {
                lines.push(line);
                line = "";
            }
            line += char;
        }
        lines.push(line);
    }
    lines.forEach((line, index) => {
        const baseline = height * 0.89 - (lines.length - index - 1) * fontSize * 1.3;
        context.strokeText(line, width / 2, baseline);
        context.fillText(line, width / 2, baseline);
    });
}
