import { env, InferenceSession, Tensor } from "onnxruntime-web/wasm";
import wasmUrl from "onnxruntime-web/ort-wasm-simd-threaded.wasm?url";

// The worker owns one session and one display range for the duration of a video.
env.wasm.numThreads = 1;
env.wasm.wasmPaths = { wasm: new URL(wasmUrl, self.location.origin).href };
const modelUrl = `${import.meta.env.BASE_URL}models/depth-anything-v2-small/model_quantized.onnx`;
let session: InferenceSession | undefined;
let displayRange: { low: number; high: number } | undefined;

function canvasContext(width: number, height: number) {
    const context = new OffscreenCanvas(width, height).getContext("2d");
    if (!context) throw new Error("浏览器无法创建深度视频所需的离屏画布");
    return context;
}

function preprocess(frame: ImageBitmap) {
    // DINOv2 uses 14px patches. Bound the long edge as well for panoramic videos.
    const scale = 518 / Math.max(frame.width, frame.height);
    const width = 14 * Math.max(1, Math.round((frame.width * scale) / 14));
    const height = 14 * Math.max(1, Math.round((frame.height * scale) / 14));
    const context = canvasContext(width, height);
    context.imageSmoothingQuality = "high";
    context.drawImage(frame, 0, 0, width, height);
    const rgba = context.getImageData(0, 0, width, height).data;
    const pixels = width * height;
    const input = new Float32Array(3 * pixels);
    for (let i = 0; i < pixels; i++) {
        input[i] = (rgba[i * 4] / 255 - 0.485) / 0.229;
        input[pixels + i] = (rgba[i * 4 + 1] / 255 - 0.456) / 0.224;
        input[2 * pixels + i] = (rgba[i * 4 + 2] / 255 - 0.406) / 0.225;
    }
    return new Tensor("float32", input, [1, 3, height, width]);
}

function renderDepth(depth: Tensor, frameWidth: number, frameHeight: number) {
    const [, height, width] = depth.dims;
    const values = depth.data as Float32Array;
    let low = Infinity;
    let high = -Infinity;
    for (const value of values) {
        low = Math.min(low, value);
        high = Math.max(high, value);
    }
    // Smooth exposure across frames without blurring moving silhouettes.
    displayRange = displayRange ? { low: displayRange.low * 0.75 + low * 0.25, high: displayRange.high * 0.75 + high * 0.25 } : { low, high };
    const gain = 255 / Math.max(displayRange.high - displayRange.low, 1e-5);
    const image = new ImageData(width, height);
    for (let i = 0; i < values.length; i++) {
        const gray = (values[i] - displayRange.low) * gain;
        image.data[i * 4] = gray;
        image.data[i * 4 + 1] = gray;
        image.data[i * 4 + 2] = gray;
        image.data[i * 4 + 3] = 255;
    }
    const mask = canvasContext(width, height);
    mask.putImageData(image, 0, 0);
    const result = canvasContext(frameWidth, frameHeight);
    result.drawImage(mask.canvas, 0, 0, frameWidth, frameHeight);
    return result.canvas.convertToBlob({ type: "image/png" });
}

self.onmessage = async ({ data }: MessageEvent<Blob>) => {
    try {
        session ??= await InferenceSession.create(modelUrl, { executionProviders: ["wasm"] });
        const frame = await createImageBitmap(data);
        const { width, height } = frame;
        let input: Tensor;
        try {
            input = preprocess(frame);
        } finally {
            frame.close();
        }
        const output = await session.run({ pixel_values: input });
        self.postMessage({ frame: await renderDepth(output.predicted_depth, width, height) });
    } catch (error) {
        self.postMessage({ error: error instanceof Error ? error.message : String(error) });
    }
};
