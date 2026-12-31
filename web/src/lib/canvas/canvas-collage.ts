import type { ImageCropRect, PixelSize } from "./image-operation-plan";

export const COLLAGE_MAX_IMAGES = 9;
export const COLLAGE_MAX_GAP = 64;
export const COLLAGE_MAX_PADDING = 128;
export const COLLAGE_MAX_RADIUS = 128;
export const COLLAGE_ASPECT_RATIOS = ["auto", "3:2", "9:16", "16:9", "1:1", "4:5"] as const;
const COLLAGE_MIN_ZOOM = 0.3;
const COLLAGE_MAX_ZOOM = 5;
const COLLAGE_OUTPUT_EDGE = 2048;
const STITCH_PREFERRED_SHORT_EDGE = 640;
const STITCH_MAX_EDGE = 8192;

export const COLLAGE_LAYOUTS = {
    smart: { label: "智能拼图", grid: [[0, 1]] },
    "two-horizontal": { label: "左右双图", grid: [[0, 1]] },
    "two-vertical": { label: "上下双图", grid: [[0], [1]] },
    "three-main-left": {
        label: "主图在左",
        grid: [
            [0, 1],
            [0, 2],
        ],
    },
    "three-main-top": {
        label: "主图在上",
        grid: [
            [0, 0],
            [1, 2],
        ],
    },
    "three-horizontal": { label: "三列", grid: [[0, 1, 2]] },
    "three-vertical": { label: "三行", grid: [[0], [1], [2]] },
    "four-grid": {
        label: "四宫格",
        grid: [
            [0, 1],
            [2, 3],
        ],
    },
    "four-main-left": {
        label: "左一右三",
        grid: [
            [0, 1],
            [0, 2],
            [0, 3],
        ],
    },
    "five-grid": {
        label: "五格",
        grid: [
            [0, 0, 0, 1, 1, 1],
            [2, 2, 3, 3, 4, 4],
        ],
    },
    "five-main-left": {
        label: "一主四辅",
        grid: [
            [0, 0, 0, 1, 2],
            [0, 0, 0, 3, 4],
        ],
    },
    "six-grid": {
        label: "六格横排",
        grid: [
            [0, 1, 2],
            [3, 4, 5],
        ],
    },
    "six-vertical": {
        label: "六格竖排",
        grid: [
            [0, 1],
            [2, 3],
            [4, 5],
        ],
    },
    "seven-grid": {
        label: "七格",
        grid: [
            [0, 0, 0, 1, 1, 1],
            [2, 2, 3, 3, 4, 4],
            [5, 5, 5, 6, 6, 6],
        ],
    },
    "eight-grid": {
        label: "八格",
        grid: [
            [0, 0, 1, 1, 2, 2],
            [3, 3, 4, 4, 5, 5],
            [6, 6, 6, 7, 7, 7],
        ],
    },
    "nine-grid": {
        label: "九宫格",
        grid: [
            [0, 1, 2],
            [3, 4, 5],
            [6, 7, 8],
        ],
    },
    "stitch-horizontal": { label: "横向拼接", grid: [[0, 1, 2]] },
    "stitch-vertical": { label: "纵向拼接", grid: [[0], [1], [2]] },
    custom: {
        label: "自定义网格",
        grid: [
            [0, 1],
            [2, 3],
        ],
    },
} as const;

export type CollageLayoutId = keyof typeof COLLAGE_LAYOUTS;
export type CollageAspectRatio = (typeof COLLAGE_ASPECT_RATIOS)[number];
type CollageGrid = readonly (readonly number[])[];
type CollageCustomGrid = { rows: number; columns: number };
export type CanvasCollageSlot = {
    sourceNodeId?: string;
    fit: "cover" | "contain";
    zoom: number;
    offsetX: number;
    offsetY: number;
};
export type CanvasCollageConfig = {
    layoutId: CollageLayoutId;
    customGrid: CollageCustomGrid;
    aspectRatio: CollageAspectRatio;
    background: string;
    gap: number;
    padding: number;
    radius: number;
    slots: CanvasCollageSlot[];
};

export type CanvasCollageImage = PixelSize & { picture: HTMLImageElement };

export const DEFAULT_COLLAGE_CONFIG: CanvasCollageConfig = {
    layoutId: "smart",
    customGrid: { rows: 2, columns: 2 },
    aspectRatio: "16:9",
    background: "#FFFFFF",
    gap: 8,
    padding: 0,
    radius: 0,
    slots: [],
};

export function createCollageSlot(sourceNodeId?: string, fit: CanvasCollageSlot["fit"] = "cover"): CanvasCollageSlot {
    return { sourceNodeId, fit, zoom: 1, offsetX: 0, offsetY: 0 };
}

const COLLAGE_LAYOUT_IDS = Object.keys(COLLAGE_LAYOUTS) as CollageLayoutId[];
const FIXED_LAYOUT_IDS = COLLAGE_LAYOUT_IDS.filter((id) => id !== "smart" && id !== "custom" && !isStitchLayout(id));

function fixedSlotCount(id: CollageLayoutId) {
    const grid: CollageGrid = COLLAGE_LAYOUTS[id].grid;
    return Math.max(...grid.flat()) + 1;
}

export function isStitchLayout(id: CollageLayoutId) {
    return id === "stitch-horizontal" || id === "stitch-vertical";
}

export function orderCollageLayouts(sourceCount: number): CollageLayoutId[] {
    const count = Math.max(2, sourceCount);
    const recommended = new Set<CollageLayoutId>(["smart", ...FIXED_LAYOUT_IDS.filter((id) => fixedSlotCount(id) === count)]);
    return [...recommended, ...COLLAGE_LAYOUT_IDS.filter((id) => !recommended.has(id))];
}

function collageSlotCount(config: CanvasCollageConfig, sourceCount: number) {
    if (config.layoutId === "custom") return config.customGrid.rows * config.customGrid.columns;
    if (config.layoutId === "smart" || isStitchLayout(config.layoutId)) return Math.min(COLLAGE_MAX_IMAGES, Math.max(2, sourceCount));
    return fixedSlotCount(config.layoutId);
}

export function reconcileCollageSlots(config: CanvasCollageConfig, sourceIds: readonly string[], layoutId = config.layoutId): CanvasCollageConfig {
    const layoutChanged = layoutId !== config.layoutId;
    const next = { ...config, layoutId };
    const count = collageSlotCount(next, sourceIds.length);
    const available = config.slots.map((slot) => (slot.sourceNodeId && !sourceIds.includes(slot.sourceNodeId) ? createCollageSlot() : slot));
    const retained = layoutChanged ? available.filter((slot) => slot.sourceNodeId) : available;
    const retainedIds = new Set(retained.map((slot) => slot.sourceNodeId));
    const unassigned = sourceIds.filter((id) => !retainedIds.has(id));

    return {
        ...next,
        aspectRatio: layoutChanged && isStitchLayout(layoutId) ? "auto" : config.aspectRatio,
        // Keep images outside a smaller layout so they can reappear with their crop when it grows again.
        slots: Array.from({ length: Math.max(count, retained.length) }, (_, index) => retained[index] ?? createCollageSlot(unassigned.shift())),
    };
}

function collageOutputSize(ratio: number, horizontalSpacing = 0, verticalSpacing = 0, edge = COLLAGE_OUTPUT_EDGE): PixelSize {
    const height = Math.min((edge - horizontalSpacing) / ratio, edge - verticalSpacing);
    return {
        width: Math.max(Math.ceil(horizontalSpacing) + 1, Math.round(height * ratio + horizontalSpacing)),
        height: Math.max(Math.ceil(verticalSpacing) + 1, Math.round(height + verticalSpacing)),
    };
}

function collageLayoutGrid(id: CollageLayoutId, custom: CollageCustomGrid): CollageGrid {
    if (id !== "custom") return COLLAGE_LAYOUTS[id].grid;
    return Array.from({ length: custom.rows }, (_, row) => Array.from({ length: custom.columns }, (_, col) => row * custom.columns + col));
}

export function collageTemplateRects(id: CollageLayoutId, size: PixelSize, gap: number, custom = DEFAULT_COLLAGE_CONFIG.customGrid): ImageCropRect[] {
    return collageGridRects(collageLayoutGrid(id, custom), size, gap);
}

function collageGridRects(grid: CollageGrid, { width, height }: PixelSize, gap: number): ImageCropRect[] {
    const columns = grid[0].length;
    const cellWidth = (width - (columns - 1) * gap) / columns;
    const cellHeight = (height - (grid.length - 1) * gap) / grid.length;
    const rects: ImageCropRect[] = [];

    grid.forEach((row, rowIndex) =>
        row.forEach((slot, colIndex) => {
            const x = colIndex * (cellWidth + gap);
            const y = rowIndex * (cellHeight + gap);
            const prior = rects[slot];
            rects[slot] = prior ? { ...prior, width: Math.max(prior.width, x + cellWidth - prior.x), height: Math.max(prior.height, y + cellHeight - prior.y) } : { x, y, width: cellWidth, height: cellHeight };
        }),
    );

    return rects;
}

function smartPairRects({ width, height }: PixelSize, gap: number, left: PixelSize, right: PixelSize): ImageCropRect[] {
    const firstRatio = left.width / left.height;
    const secondRatio = right.width / right.height;
    const rowHeight = Math.min(height, (width - gap) / (firstRatio + secondRatio));
    const firstWidth = rowHeight * firstRatio;
    const secondWidth = rowHeight * secondRatio;
    const columnWidth = Math.min(width, (height - gap) / (1 / firstRatio + 1 / secondRatio));
    const firstHeight = columnWidth / firstRatio;
    const secondHeight = columnWidth / secondRatio;

    if ((firstWidth + secondWidth) * rowHeight >= (firstHeight + secondHeight) * columnWidth) {
        const x = (width - firstWidth - secondWidth - gap) / 2;
        const y = (height - rowHeight) / 2;
        return [
            { x, y, width: firstWidth, height: rowHeight },
            { x: x + firstWidth + gap, y, width: secondWidth, height: rowHeight },
        ];
    }

    const x = (width - columnWidth) / 2;
    const y = (height - firstHeight - secondHeight - gap) / 2;
    return [
        { x, y, width: columnWidth, height: firstHeight },
        { x, y: y + firstHeight + gap, width: columnWidth, height: secondHeight },
    ];
}

function autoCollageSize(ratio: number, padding: number, horizontalGaps: number, verticalGaps: number) {
    return collageOutputSize(Math.max(1 / 3, Math.min(3, ratio)), 2 * padding + horizontalGaps, 2 * padding + verticalGaps);
}

function autoGridSize(grid: CollageGrid, dimensions: readonly (PixelSize | undefined)[], gap: number, padding: number) {
    const columns = grid[0].length;
    const rows = grid.length;
    // Each slot's share of the board determines the board ratio that would fit its image without a crop.
    const ratios = collageGridRects(grid, { width: 1, height: 1 }, 0).flatMap((rect, index) => {
        const image = dimensions[index];
        return image ? [(image.width * rect.height) / (image.height * rect.width)] : [];
    });
    const ratio = ratios.length ? Math.exp(ratios.reduce((total, value) => total + Math.log(value), 0) / ratios.length) : columns / rows;
    return autoCollageSize(ratio, padding, (columns - 1) * gap, (rows - 1) * gap);
}

function autoPairSize(first: PixelSize, second: PixelSize, gap: number, padding: number) {
    const rowRatio = first.width / first.height + second.width / second.height;
    const columnRatio = 1 / (first.height / first.width + second.height / second.width);
    const horizontal = Math.abs(Math.log(rowRatio)) <= Math.abs(Math.log(columnRatio));
    return autoCollageSize(horizontal ? rowRatio : columnRatio, padding, horizontal ? gap : 0, horizontal ? 0 : gap);
}

function planStitch(config: CanvasCollageConfig, dimensions: readonly (PixelSize | undefined)[], fixedSize?: PixelSize) {
    const vertical = config.layoutId === "stitch-vertical";
    const weights = dimensions.map((image) => (image ? (vertical ? image.height / image.width : image.width / image.height) : 1));
    const totalWeight = weights.reduce((total, weight) => total + weight, 0);
    const gaps = (weights.length - 1) * config.gap;
    const border = 2 * config.padding;
    const preferredEdge = Math.max(STITCH_PREFERRED_SHORT_EDGE, STITCH_PREFERRED_SHORT_EDGE * totalWeight + gaps) + border;
    const edge = Math.min(STITCH_MAX_EDGE, Math.max(COLLAGE_OUTPUT_EDGE, Math.ceil(preferredEdge)));
    const size = fixedSize ?? collageOutputSize(vertical ? 1 / totalWeight : totalWeight, border + (vertical ? 0 : gaps), border + (vertical ? gaps : 0), edge);

    const length = (vertical ? size.height : size.width) - border;
    const breadth = (vertical ? size.width : size.height) - border;
    const commonSize = Math.min(breadth, (length - gaps) / totalWeight);
    const across = (breadth - commonSize) / 2;
    let position = (length - commonSize * totalWeight - gaps) / 2;
    const rects = weights.map((weight) => {
        const span = weight * commonSize;
        const rect = vertical ? { x: across, y: position, width: commonSize, height: span } : { x: position, y: across, width: span, height: commonSize };
        position += span + config.gap;
        return rect;
    });

    return { size, rects };
}

function planCollageContent(config: CanvasCollageConfig, dimensions: readonly (PixelSize | undefined)[]) {
    const { aspectRatio, layoutId, gap, padding } = config;
    let fixedSize: PixelSize | undefined;
    if (aspectRatio !== "auto") {
        const [width, height] = aspectRatio.split(":").map(Number);
        fixedSize = collageOutputSize(width / height);
    }
    if (isStitchLayout(layoutId)) return planStitch(config, dimensions, fixedSize);

    const contentSize = (size: PixelSize): PixelSize => ({ width: size.width - 2 * padding, height: size.height - 2 * padding });
    const planGrid = (id: CollageLayoutId) => {
        const grid = collageLayoutGrid(id, config.customGrid);
        const size = fixedSize ?? autoGridSize(grid, dimensions, gap, padding);
        return { size, rects: collageGridRects(grid, contentSize(size), gap) };
    };
    if (layoutId !== "smart") return planGrid(layoutId);

    const [first, second] = dimensions;
    if (dimensions.length === 2 && first && second) {
        const size = fixedSize ?? autoPairSize(first, second, gap, padding);
        return { size, rects: smartPairRects(contentSize(size), gap, first, second) };
    }

    const fallback = planGrid(fixedSize && fixedSize.width < fixedSize.height ? "two-vertical" : "two-horizontal");
    if (dimensions.length <= 2) return fallback;
    let best = fallback;
    let bestScore = -1;
    for (const id of FIXED_LAYOUT_IDS) {
        if (fixedSlotCount(id) !== dimensions.length) continue;
        const candidate = planGrid(id);
        const score = candidate.rects.reduce((total, rect, index) => {
            const image = dimensions[index];
            if (!image) return total;
            const ratio = (image.width * rect.height) / (image.height * rect.width);
            return total + Math.min(ratio, 1 / ratio);
        }, 0);
        if (score <= bestScore) continue;
        bestScore = score;
        best = candidate;
    }
    return best;
}

export function planCanvasCollage(config: CanvasCollageConfig, images: ReadonlyMap<string, PixelSize>, sourceCount: number) {
    const dimensions = Array.from({ length: collageSlotCount(config, sourceCount) }, (_, index) => {
        const id = config.slots[index]?.sourceNodeId;
        return id ? images.get(id) : undefined;
    });
    const { size, rects } = planCollageContent(config, dimensions);
    return { size, rects: rects.map((rect) => ({ ...rect, x: rect.x + config.padding, y: rect.y + config.padding })) };
}

export function clampCollageOffset(value: number) {
    return Math.max(-1, Math.min(1, value));
}

export function zoomCollageSlot(slot: CanvasCollageSlot, factor: number, x: number, y: number): CanvasCollageSlot {
    const zoom = Math.max(COLLAGE_MIN_ZOOM, Math.min(COLLAGE_MAX_ZOOM, slot.zoom * factor));
    const scale = zoom / slot.zoom;
    const xFromCenter = x - 0.5;
    const yFromCenter = y - 0.5;
    return {
        ...slot,
        zoom,
        offsetX: clampCollageOffset(xFromCenter + (slot.offsetX - xFromCenter) * scale),
        offsetY: clampCollageOffset(yFromCenter + (slot.offsetY - yFromCenter) * scale),
    };
}

export function collageImageRect(slot: CanvasCollageSlot, image: PixelSize, rect: ImageCropRect): ImageCropRect {
    const sizeRatios = [rect.width / image.width, rect.height / image.height];
    const scale = (slot.fit === "cover" ? Math.max(...sizeRatios) : Math.min(...sizeRatios)) * slot.zoom;
    const width = image.width * scale;
    const height = image.height * scale;
    return {
        x: rect.x + (rect.width - width) / 2 + slot.offsetX * rect.width,
        y: rect.y + (rect.height - height) / 2 + slot.offsetY * rect.height,
        width,
        height,
    };
}

export function drawCanvasCollage(context: CanvasRenderingContext2D, config: CanvasCollageConfig, { size, rects }: ReturnType<typeof planCanvasCollage>, images: ReadonlyMap<string, CanvasCollageImage>) {
    if (config.background === "transparent") {
        context.clearRect(0, 0, size.width, size.height);
    } else {
        context.fillStyle = config.background;
        context.fillRect(0, 0, size.width, size.height);
    }

    rects.forEach((rect, index) => {
        const slot = config.slots[index];
        const image = slot?.sourceNodeId ? images.get(slot.sourceNodeId) : undefined;
        if (!image) return;
        const placed = collageImageRect(slot, image, rect);
        context.save();
        context.beginPath();
        context.roundRect(rect.x, rect.y, rect.width, rect.height, Math.min(config.radius, rect.width / 2, rect.height / 2));
        context.clip();
        context.drawImage(image.picture, placed.x, placed.y, placed.width, placed.height);
        context.restore();
    });
}
