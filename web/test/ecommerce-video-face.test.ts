import { describe, expect, test } from "bun:test";
import { videoFaceCrop, prepareVideoFaceReferences } from "../src/pages/ecommerce/video/face-reference";

const portrait = [
    { x: 0.55, y: 0.2 },
    { x: 0.65, y: 0.45 },
    { x: 0.55, y: 0.7 },
    { x: 0.45, y: 0.45 },
];

describe("电商视频换脸白底参考图", () => {
    test("横图中偏右的人脸保持原比例，轮廓居中并留白", () => {
        const crop = videoFaceCrop([portrait], 2000, 1000);
        expect(crop.size).toBeGreaterThanOrEqual(512);
        expect(crop.size).toBeLessThanOrEqual(1024);
        expect(crop.left + crop.side / 2).toBeCloseTo(1100);
        expect(crop.top + crop.side / 2).toBeCloseTo(450);
        expect(crop.side).toBeGreaterThan(500);
        expect(crop.contour).toHaveLength(4);
        expect(crop.contour[1].x - crop.contour[3].x).toBeCloseTo(400);
        expect(crop.contour[2].y - crop.contour[0].y).toBeCloseTo(500);
    });

    test("拒绝无脸、多人、轮廓出界和看不清的照片", () => {
        expect(() => videoFaceCrop([], 2000, 1000)).toThrow("未识别到");
        expect(() => videoFaceCrop([portrait, portrait], 2000, 1000)).toThrow("多张人脸");
        expect(() => videoFaceCrop([[...portrait, { x: -0.1, y: 0.5 }]], 2000, 1000)).toThrow("完整");
        expect(() => videoFaceCrop([portrait], 100, 100)).toThrow("太小");
    });

    test("未授权不读照片，不把其他模式或音频当作人脸", async () => {
        const assets = [{ category: "face_image", resourceId: "source" }];
        expect(await prepareVideoFaceReferences({ replaceMode: "model", faceConsent: true }, assets)).toBeUndefined();
        expect(await prepareVideoFaceReferences({ replaceMode: "face", faceConsent: true, viralSource: "draft-1" }, assets)).toBeUndefined();
        await expect(prepareVideoFaceReferences({ replaceMode: "face", faceConsent: false }, assets)).rejects.toThrow("肖像授权");
        await expect(prepareVideoFaceReferences({ replaceMode: "face", faceConsent: true }, [{ category: "voice_audio", resourceId: "voice" }])).rejects.toThrow("人脸照片");
    });
});
