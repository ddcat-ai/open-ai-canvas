import { detectCanvasFaceContours, type CanvasFaceContour } from "@/lib/canvas/canvas-face-detection";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import * as resources from "@/services/api/resources";
import type { VideoReplicationParameters } from "@/services/api/video-replication";

export function videoFaceCrop(contours: CanvasFaceContour[], width: number, height: number) {
    if (!contours.length) throw new Error("未识别到人脸，请换一张清晰的单人近照");
    if (contours.length > 1) throw new Error("检测到多张人脸，请换成单人照片");
    const contour = contours[0].map(({ x, y }) => ({ x: x * width, y: y * height }));
    if (contour.length < 3 || contour.some(({ x, y }) => !(x >= 0 && x <= width && y >= 0 && y <= height))) {
        throw new Error("脸部轮廓不完整，请换一张露出完整脸部的照片");
    }
    const xs = contour.map((point) => point.x);
    const ys = contour.map((point) => point.y);
    const minX = Math.min(...xs);
    const minY = Math.min(...ys);
    const faceWidth = Math.max(...xs) - minX;
    const faceHeight = Math.max(...ys) - minY;
    // 与试衣裁脸相同，原图五官小于 48px 时放大也无法补回细节。
    if (Math.min(faceWidth, faceHeight) < 48) throw new Error("照片中的脸部太小，请换一张清晰的近照");
    const side = Math.max(faceWidth, faceHeight) * 1.12;
    const size = Math.min(1024, Math.max(512, Math.ceil(side)));
    return { contour, left: minX + (faceWidth - side) / 2, top: minY + (faceHeight - side) / 2, side, size };
}

export async function makeWhiteFaceReference(source: Blob, signal?: AbortSignal) {
    let image: ImageBitmap;
    try {
        image = await createImageBitmap(source);
    } catch (cause) {
        throw new Error("无法解码照片，请换一张清晰的 JPG、PNG 或 WebP 单人照", { cause });
    }
    try {
        const outlines = await detectCanvasFaceContours(image, signal).catch((cause) => {
            if (signal?.aborted) throw cause;
            throw new Error("人脸识别组件运行失败，请刷新页面后重试", { cause });
        });
        const { contour, left, top, side, size } = videoFaceCrop(outlines, image.width, image.height);
        const canvas = document.createElement("canvas");
        canvas.width = canvas.height = size;
        const ctx = canvas.getContext("2d");
        if (!ctx) throw new Error("浏览器无法处理照片，请换用支持画布的浏览器");
        ctx.fillStyle = "#fff";
        ctx.fillRect(0, 0, size, size);
        const scale = size / side;
        ctx.setTransform(scale, 0, 0, scale, -left * scale, -top * scale);
        ctx.beginPath();
        for (const { x, y } of contour) ctx.lineTo(x, y);
        ctx.closePath();
        ctx.clip();
        ctx.imageSmoothingQuality = "high";
        ctx.drawImage(image, 0, 0);
        const blob = await new Promise<Blob>((resolve, reject) => {
            canvas.toBlob((output) => (output ? resolve(output) : reject(new Error("无法生成白底人脸图，请换图后重试"))), "image/png");
        });
        return { blob, size };
    } finally {
        image.close();
    }
}

export async function prepareVideoFaceReferences(params: Pick<VideoReplicationParameters, "replaceMode" | "faceConsent" | "viralSource">, assets: readonly { category: string; resourceId: string }[]): Promise<Record<string, string> | undefined> {
    if (params.replaceMode !== "face" || params.viralSource) return;
    if (!params.faceConsent) throw new Error("请确认已取得肖像授权");
    const photos = assets.filter((asset) => asset.category === "face_image");
    if (!photos.length) throw new Error("请先上传人脸照片");
    const session = captureUserSession();
    const prepared = [];
    // 逐张解码并释放原图。全部角度合格后才上传副本。
    for (const [index, { resourceId }] of photos.entries()) {
        assertCurrentUserSession(session);
        try {
            const source = await resources.getResourceBlob(resources.resourceStorageKey(resourceId), "browser-process");
            if (!source) throw new Error("无法读取原照片，请重新上传");
            const face = await makeWhiteFaceReference(source, session.signal);
            prepared.push({ resourceId, ...face });
        } catch (error) {
            assertCurrentUserSession(session);
            const detail = error instanceof Error ? error.message : "无法提取人脸，请换一张清晰的单人照片";
            throw new Error(`第 ${index + 1} 张人脸照片处理失败，${detail}`, { cause: error });
        }
    }
    const ids: Record<string, string> = {};
    for (const { resourceId, blob, size } of prepared) {
        assertCurrentUserSession(session);
        const clean = await resources.uploadResourceFile(blob, "image", {
            fileName: "face-reference.png",
            width: size,
            height: size,
            idempotencyKey: `video-face-white:v1:${resourceId}`,
            expectedUserId: session.scope,
            signal: session.signal,
        });
        ids[resourceId] = clean.id;
    }
    assertCurrentUserSession(session);
    return ids;
}
