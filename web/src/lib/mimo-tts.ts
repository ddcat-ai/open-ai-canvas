export const mimoTtsReferenceAccept = ".wav,.mp3,audio/wav,audio/x-wav,audio/wave,audio/mpeg,audio/mp3";

export function mimoTtsReferenceMimeType(file: Pick<File, "type" | "name">): "audio/wav" | "audio/mpeg" | undefined {
    const type = file.type.toLowerCase().split(";")[0].trim();
    if (type === "audio/wav" || type === "audio/x-wav" || type === "audio/wave") return "audio/wav";
    if (type === "audio/mpeg" || type === "audio/mp3") return "audio/mpeg";
    if (type && type !== "application/octet-stream") return;
    if (/\.wav$/i.test(file.name)) return "audio/wav";
    if (/\.mp3$/i.test(file.name)) return "audio/mpeg";
}
