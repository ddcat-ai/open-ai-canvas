/// <reference lib="webworker" />

import { FaceDetector, FaceLandmarker } from "@mediapipe/tasks-vision";

import type { CanvasFaceContour, DetectFaceResponse } from "./canvas-face-detection";

type DetectFaceRequest = {
    id: number;
    image: ImageBitmap;
    contours: boolean;
};

const visionFiles = {
    wasmLoaderPath: "/mediapipe/wasm/vision_wasm_module_internal.js",
    wasmBinaryPath: "/mediapipe/wasm/vision_wasm_module_internal.wasm",
};

let detectorPromise: Promise<FaceDetector> | null = null;
let landmarkerPromise: Promise<FaceLandmarker> | null = null;

const workerGlobal = self as typeof self & {
    importScripts: (...urls: string[]) => void;
    import?: (url: string) => Promise<unknown>;
};

// MediaPipe 会在模块 Worker 中从 importScripts 失败分支转向 self.import。
// 这里显式标记为运行时 URL，避免 Vite 将 public loader 当作源码模块转换。
workerGlobal.importScripts = () => {
    throw new TypeError("module worker uses dynamic import");
};
workerGlobal.import = async (url: string) => {
    const response = await fetch(url.replace(/\?import(?:&.*)?$/, ""));
    if (!response.ok) throw new Error(`MediaPipe loader 加载失败：${response.status}`);
    const blobUrl = URL.createObjectURL(new Blob([await response.text()], { type: "text/javascript" }));
    try {
        return await import(/* @vite-ignore */ blobUrl);
    } finally {
        URL.revokeObjectURL(blobUrl);
    }
};

function getDetector() {
    if (!detectorPromise) {
        detectorPromise = FaceDetector.createFromOptions(visionFiles, {
            baseOptions: { modelAssetPath: "/canvas/models/blaze-face-full-range-sparse.tflite" },
            runningMode: "IMAGE",
            minDetectionConfidence: 0.25,
            minSuppressionThreshold: 0.3,
        }).catch((error) => {
            detectorPromise = null;
            throw error;
        });
    }
    return detectorPromise;
}

function getLandmarker() {
    if (!landmarkerPromise) {
        landmarkerPromise = FaceLandmarker.createFromOptions(visionFiles, {
            baseOptions: { modelAssetPath: "/canvas/models/face_landmarker.task" },
            runningMode: "IMAGE",
            // 需要知道是否为合照，不自动替用户挑选其中一人。
            numFaces: 2,
        }).catch((error) => {
            landmarkerPromise = null;
            throw error;
        });
    }
    return landmarkerPromise;
}

// 侧脸时，远侧脸颊会投影到鼻尖和嘴唇内侧。按网格的横截面取左右可见边缘，
// 避免只沿脸颊轮廓裁剪时切掉五官，也不把整块矩形背景带进来。
function projectedContour(points: CanvasFaceContour): CanvasFaceContour {
    const edges = FaceLandmarker.FACE_LANDMARKS_TESSELATION;
    const rows = Array.from(new Set(edges.map(({ start }) => points[start].y))).sort((a, b) => a - b);
    const left: CanvasFaceContour = [];
    const right: CanvasFaceContour = [];
    for (const y of rows) {
        let minX = Infinity;
        let maxX = -Infinity;
        for (const { start, end } of edges) {
            const a = points[start];
            const b = points[end];
            if (y < Math.min(a.y, b.y) || y > Math.max(a.y, b.y)) continue;
            const x = a.y === b.y ? a.x : a.x + ((y - a.y) / (b.y - a.y)) * (b.x - a.x);
            minX = Math.min(minX, x);
            maxX = Math.max(maxX, x);
        }
        left.push({ x: minX, y });
        right.push({ x: maxX, y });
    }
    return left.concat(right.reverse());
}

self.onmessage = async (event: MessageEvent<DetectFaceRequest>) => {
    const { id, image, contours } = event.data;
    const response: DetectFaceResponse = { id, imageWidth: image.width, imageHeight: image.height };
    try {
        if (contours) {
            const landmarker = await getLandmarker();
            response.contours = landmarker.detect(image).faceLandmarks.map(projectedContour);
        } else {
            const detector = await getDetector();
            response.faces = detector.detect(image).detections.flatMap((detection, index) => {
                const box = detection.boundingBox;
                if (!box) return [];
                return [
                    {
                        id: `face-${id}-${index}`,
                        x: box.originX,
                        y: box.originY,
                        width: box.width,
                        height: box.height,
                        confidence: detection.categories[0]?.score,
                        source: "detected" as const,
                    },
                ];
            });
        }
    } catch (error) {
        response.error = error instanceof Error ? error.message : "人脸识别失败";
    } finally {
        image.close();
    }
    self.postMessage(response);
};

export {};
