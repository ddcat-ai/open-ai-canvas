const levels = ["pressure", "conservative", "balanced", "high"] as const;
export type CanvasRenderTier = (typeof levels)[number];

const policies = {
    pressure: { textureMiB: 448, sliceMs: 1, refineMs: 48, prefetchMs: 400, batch: 2 },
    conservative: { textureMiB: 512, sliceMs: 2, refineMs: 24, prefetchMs: 250, batch: 4 },
    balanced: { textureMiB: 768, sliceMs: 2, refineMs: 8, prefetchMs: 150, batch: 6 },
    high: { textureMiB: 1024, sliceMs: 3, refineMs: 0, prefetchMs: 100, batch: 8 },
} as const;

const renderers = new WeakMap<HTMLElement, CanvasRenderGovernor>();

export function registerCanvasRenderer(container: HTMLElement, renderer: CanvasRenderGovernor) {
    renderers.set(container, renderer);
    return () => renderers.delete(container);
}

export function canvasRenderPolicy(container?: HTMLElement | null) {
    const renderer = container && renderers.get(container);
    return policies[renderer?.tier ?? "conservative"];
}

/** 给两层 RGBA 画布分配预算的四分之一，其他空间留给媒体、解码和临时缓冲。 */
export function canvasRasterPixelRatio(width: number, height: number, dpr: number, budgetMiB: number) {
    const pixels = Math.max(1, width * height);
    const cap = Math.sqrt((budgetMiB * 1024 * 1024) / (4 * 2 * 4 * pixels));
    return Math.max(1, Math.min(dpr || 1, cap, 3));
}

function emptyWindow() {
    return { frames: 0, elapsed: 0, heavy: 0, known: 0, slow: 0, good: 0 };
}

/** 只接收交互帧，按互不重叠的窗口计票。停手不重复使用最后一批样本。 */
export class CanvasRenderGovernor {
    private readonly lowMemory: boolean;
    private level: number;
    private dpr = 0;
    private last?: number;
    private lastChange = -Infinity;
    private intervals: number[] = [];
    private baseline = 0;
    private streak = 0;
    private window = emptyWindow();
    private queued: number | null = null;

    constructor(memoryGiB?: number, threads?: number) {
        this.lowMemory = (memoryGiB ?? Infinity) <= 4 || (threads ?? Infinity) <= 2;
        this.level = this.lowMemory ? 0 : 1;
    }

    get tier(): CanvasRenderTier {
        return levels[this.level];
    }
    get pending() {
        return this.queued !== null;
    }
    snapshot() {
        return { tier: this.tier, pending: this.pending, baseline: this.baseline || null, streak: this.streak, ...this.window };
    }

    breakSequence() {
        this.last = undefined;
    }

    sample(time: number, cpuMs: number, dpr: number) {
        if (!Number.isFinite(time) || !Number.isFinite(cpuMs) || cpuMs < 0 || cpuMs > 250) {
            this.breakSequence();
            return;
        }
        const gap = this.last === undefined ? 0 : time - this.last;
        this.last = time;
        if (dpr !== this.dpr || gap > 250) {
            this.dpr = dpr;
            this.baseline = this.streak = 0;
            this.intervals.length = 0;
            this.queued = null;
            this.window = emptyWindow();
            return;
        }
        if (gap <= 0) return;
        if (gap >= 3 && gap <= 40) {
            this.intervals.push(gap);
            if (this.intervals.length === 12) {
                this.intervals.sort((a, b) => a - b);
                const candidate = this.intervals[2];
                if (this.intervals[4] <= candidate * 1.12 && (!this.baseline || candidate < this.baseline * 0.9)) this.baseline = candidate;
                this.intervals.length = 0;
            }
        }
        const sample = this.window;
        sample.frames++;
        sample.elapsed += gap;
        if (cpuMs > 12) sample.heavy++;
        if (this.baseline) sample.known++;
        if (gap >= (this.baseline ? this.baseline * 1.5 : 34)) sample.slow++;
        if (cpuMs <= 4 && gap <= (this.baseline ? Math.min(22, this.baseline * 1.35) : 22)) sample.good++;
        if (sample.elapsed < 2000 || sample.frames < 30) return;

        this.window = emptyWindow();
        const poor = sample.heavy >= sample.frames * 0.25 || (sample.known >= sample.frames * 0.5 && sample.slow >= sample.frames * 0.2);
        const direction = poor ? -1 : sample.good >= sample.frames * 0.95 ? 1 : 0;
        this.streak = direction === Math.sign(this.streak) ? this.streak + direction : direction;
        if (this.streak > -2 && this.streak < 3) return;
        this.streak = 0;
        const next = Math.min(this.lowMemory ? 1 : levels.length - 1, Math.max(0, this.level + direction));
        this.queued = next === this.level || time - this.lastChange < 15_000 ? null : next;
    }

    apply(now: number) {
        if (this.queued === null || now - this.lastChange < 15_000) return false;
        this.level = this.queued;
        this.lastChange = now;
        this.queued = null;
        this.window = emptyWindow();
        this.streak = 0;
        return true;
    }
}
