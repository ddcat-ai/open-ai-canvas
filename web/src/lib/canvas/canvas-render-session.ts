import { observeCanvasGestureActive, takeCanvasViewportUpdateMs } from "./canvas-live-viewport";
import { CANVAS_PRESSURE_SETTLE_MS, CANVAS_REFINE_IDLE_MS, CANVAS_RESAMPLE_IDLE_MS } from "./canvas-leafer-viewport";
import { CanvasRenderGovernor, canvasRenderPolicy, registerCanvasRenderer } from "./canvas-render-motion";

type Scene = "underlay" | "overlay";
type Paint = "paint" | "resample" | "rebase" | "settle" | "refine" | "pressure";
type Frame = { time: number; kind: Paint | "transform"; scene: Scene; cpuMs: number };
type RenderCallbacks = {
    resample: () => void;
    refine: () => void;
    changeTier: () => void;
};

// Only collect the per-paint trace on demand. A long editing session must not retain every event.
const MAX_TRACE = 1024;

export function startCanvasRenderSession(container: HTMLDivElement, callbacks: RenderCallbacks) {
    const device = navigator as Navigator & { deviceMemory?: number };
    const governor = new CanvasRenderGovernor(device.deviceMemory, device.hardwareConcurrency);
    const unregister = registerCanvasRenderer(container, governor);
    let active = false;
    let disposed = false;
    let needsRefine = false;
    let frame = 0;
    let resample = 0;
    let refine = 0;
    let pressure = 0;
    let cpuMs = 0;
    let phase: Paint = "paint";
    const starts: Record<Scene, number> = { underlay: 0, overlay: 0 };
    const counters: Record<string, number> = {};
    let trace: Frame[] | undefined;
    const doc = container.ownerDocument;
    const visible = () => doc.visibilityState !== "hidden" && container.isConnected && container.clientWidth > 0 && container.clientHeight > 0;
    const count = (name: string) => {
        counters[name] = (counters[name] ?? 0) + 1;
    };
    const record = (scene: Scene, kind: Frame["kind"], elapsed: number) => {
        count(`${scene}.${kind}`);
        if (!trace) return;
        if (trace.length >= MAX_TRACE) trace.splice(0, MAX_TRACE / 4);
        trace.push({ scene, kind, time: performance.now(), cpuMs: elapsed });
    };
    const statistics = (event: Event) => {
        const request = (event as CustomEvent<{ reset?: boolean; stop?: boolean; result?: unknown }>).detail;
        if (!request || event.target !== container || typeof request !== "object") return;
        if (request.reset) {
            trace = [];
            for (const key of Object.keys(counters)) delete counters[key];
        }
        request.result = {
            engine: "leafer",
            device: { dpr: window.devicePixelRatio, hardwareConcurrency: device.hardwareConcurrency, deviceMemoryGiB: device.deviceMemory },
            counters: { ...counters },
            frames: trace?.map((item) => ({ ...item })) ?? [],
            scheduler: governor.snapshot(),
            policy: { ...canvasRenderPolicy(container) },
        };
        if (request.stop) trace = undefined;
    };
    const sample = (time: number) => {
        if (!active || disposed || doc.hidden) return;
        governor.sample(time, cpuMs + takeCanvasViewportUpdateMs(container), window.devicePixelRatio);
        cpuMs = 0;
        frame = requestAnimationFrame(sample);
    };
    const paint = (kind: Paint, action: () => void) => {
        const before = phase;
        phase = kind;
        try {
            action();
        } finally {
            phase = before;
        }
    };
    const stopTimers = () => {
        cancelAnimationFrame(frame);
        window.clearTimeout(resample);
        window.clearTimeout(refine);
        window.clearTimeout(pressure);
    };
    const scheduleRefine = () => {
        window.clearTimeout(refine);
        refine = window.setTimeout(() => {
            refine = 0;
            if (disposed || !needsRefine || !visible() || container.dataset.canvasNodeDragging === "true") return;
            needsRefine = false;
            count("refineChecks");
            paint("refine", callbacks.refine);
        }, CANVAS_REFINE_IDLE_MS);
    };
    const scheduleIdle = () => {
        window.clearTimeout(pressure);
        if (needsRefine && !refine) scheduleRefine();
        if (governor.pending)
            pressure = window.setTimeout(() => {
                if (disposed || active || !visible()) return;
                if (governor.apply(performance.now())) {
                    count("tierChanges");
                    paint("pressure", callbacks.changeTier);
                }
            }, CANVAS_PRESSURE_SETTLE_MS);
    };
    const onActivity = () => {
        const next = container.dataset.canvasViewportInteracting === "true" || container.dataset.canvasNodeDragging === "true";
        if (active === next) return;
        active = next;
        cancelAnimationFrame(frame);
        window.clearTimeout(resample);
        window.clearTimeout(pressure);
        governor.breakSequence();
        cpuMs = 0;
        takeCanvasViewportUpdateMs(container);
        if (active) {
            window.clearTimeout(refine);
            refine = 0;
            needsRefine = true;
            frame = requestAnimationFrame(sample);
        } else scheduleIdle();
    };
    const visibility = () => {
        stopTimers();
        refine = 0;
        governor.breakSequence();
        if (doc.hidden) return;
        if (active) {
            frame = requestAnimationFrame(sample);
            if (needsRefine) scheduleRefine();
        } else scheduleIdle();
    };
    const unsubscribe = observeCanvasGestureActive(doc, onActivity);
    doc.addEventListener("visibilitychange", visibility);
    container.addEventListener("canvas:render-stats", statistics);

    return {
        paint,
        startPaint(scene: Scene) {
            starts[scene] = performance.now();
        },
        endPaint(scene: Scene) {
            const duration = performance.now() - starts[scene];
            if (active) cpuMs += duration;
            record(scene, phase, duration);
        },
        transform(scene: Scene) {
            record(scene, "transform", 0);
        },
        preview(resampleScale: boolean) {
            if (!active) return;
            // 每个有效视口变化都重置精化时间，缩放重采和手势结束各自计时。
            needsRefine = true;
            scheduleRefine();
            if (!resampleScale) return;
            window.clearTimeout(resample);
            resample = window.setTimeout(() => {
                if (disposed || !active || !visible()) return;
                count("resampleChecks");
                paint("resample", callbacks.resample);
            }, CANVAS_RESAMPLE_IDLE_MS);
        },
        dispose() {
            disposed = true;
            stopTimers();
            unregister();
            unsubscribe();
            doc.removeEventListener("visibilitychange", visibility);
            container.removeEventListener("canvas:render-stats", statistics);
        },
    };
}
