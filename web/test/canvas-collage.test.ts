import { expect, test } from "bun:test";

import { COLLAGE_LAYOUTS, collageImageRect, createCollageSlot, DEFAULT_COLLAGE_CONFIG, orderCollageLayouts, planCanvasCollage, reconcileCollageSlots, zoomCollageSlot } from "../src/lib/canvas/canvas-collage";

const inputs = ["first", "second"];
const portrait = { width: 400, height: 600 };
const images = new Map(inputs.map((id) => [id, portrait]));

test("Smart collage chooses a row on 16:9 and a column on 9:16 for two portraits", () => {
    const config = reconcileCollageSlots(DEFAULT_COLLAGE_CONFIG, inputs);
    const wide = planCanvasCollage(config, images, inputs.length);
    const tall = planCanvasCollage({ ...config, aspectRatio: "9:16" }, images, inputs.length);

    expect(wide.size).toEqual({ width: 2048, height: 1152 });
    expect(wide.rects[0].y).toBe(wide.rects[1].y);
    expect(wide.rects[1].x - wide.rects[0].x - wide.rects[0].width).toBeCloseTo(config.gap);
    expect(tall.size).toEqual({ width: 1152, height: 2048 });
    expect(tall.rects[0].x).toBe(tall.rects[1].x);
    expect(tall.rects[1].y - tall.rects[0].y - tall.rects[0].height).toBeCloseTo(config.gap);
});

test("a fixed template preserves image assignments and exposes an empty third slot", () => {
    const original = reconcileCollageSlots(DEFAULT_COLLAGE_CONFIG, inputs);
    original.slots[0] = { ...original.slots[0], offsetX: 0.2 };
    const config = reconcileCollageSlots(original, inputs, "three-main-left");
    const { rects } = planCanvasCollage(config, images, inputs.length);

    expect(config.slots.map((slot) => slot.sourceNodeId)).toEqual(["first", "second", undefined]);
    expect(config.slots[0].offsetX).toBe(0.2);
    expect(rects[0].height).toBeGreaterThan(rects[1].height);
    expect(rects[2].y - rects[1].y - rects[1].height).toBeCloseTo(config.gap);
    expect(reconcileCollageSlots(config, ["second"]).slots[0].sourceNodeId).toBeUndefined();
});

test("one layout list puts smart and matching layouts first and includes the remaining layouts once", () => {
    const two = orderCollageLayouts(2);
    const five = orderCollageLayouts(5);
    const all = Object.keys(COLLAGE_LAYOUTS);
    expect(two.slice(0, 3)).toEqual(["smart", "two-horizontal", "two-vertical"]);
    expect(five.slice(0, 3)).toEqual(["smart", "five-grid", "five-main-left"]);
    expect(five.slice(3)).toEqual(all.filter((id) => !["smart", "five-grid", "five-main-left"].includes(id)));
    expect(five.slice(-3)).toEqual(["stitch-horizontal", "stitch-vertical", "custom"]);
});

test("images keep their crop and order when a layout becomes smaller and grows again", () => {
    const sourceIds = [...inputs, "third", "fourth", "fifth"];
    const map = new Map(sourceIds.map((id) => [id, portrait]));
    const original = reconcileCollageSlots(DEFAULT_COLLAGE_CONFIG, sourceIds, "five-main-left");
    const fifth = { ...createCollageSlot("fifth", "contain"), zoom: 1.35, offsetX: -0.2 };
    original.slots[4] = fifth;

    const smaller = reconcileCollageSlots(original, sourceIds, "two-horizontal");
    expect(planCanvasCollage(smaller, map, sourceIds.length).rects).toHaveLength(2);
    expect(smaller.slots[4]).toEqual(fifth);

    const custom = reconcileCollageSlots({ ...smaller, customGrid: { rows: 3, columns: 2 } }, sourceIds, "custom");
    const customPlan = planCanvasCollage(custom, map, sourceIds.length);
    expect(custom.slots.map((slot) => slot.sourceNodeId)).toEqual([...sourceIds, undefined]);
    expect(custom.slots[4]).toEqual(fifth);
    expect(customPlan.rects).toHaveLength(6);
    expect(customPlan.rects[2].x).toBe(customPlan.rects[0].x);
    expect(customPlan.rects[2].y).toBeGreaterThan(customPlan.rects[0].y);

    const hero = planCanvasCollage(original, map, sourceIds.length).rects;
    expect(hero).toHaveLength(5);
    expect(hero[0].height).toBeGreaterThan(hero[1].height);
    expect(hero[3].x).toBe(hero[1].x);
    expect(hero[3].y).toBeGreaterThan(hero[1].y);
});

test("stitch preserves natural proportions, uses all inputs and expands beyond the regular canvas edge", () => {
    const sourceIds = [...inputs, "third", "fourth", "fifth", "sixth"];
    const landscape = { width: 600, height: 400 };
    const map = new Map(sourceIds.map((id, index) => [id, index === 0 ? landscape : portrait]));
    const config = reconcileCollageSlots({ ...DEFAULT_COLLAGE_CONFIG, padding: 24 }, sourceIds, "stitch-vertical");
    const configHorizontal = reconcileCollageSlots(config, sourceIds, "stitch-horizontal");
    const vertical = planCanvasCollage(config, map, sourceIds.length);
    const horizontal = planCanvasCollage(configHorizontal, map, sourceIds.length);

    expect(config.aspectRatio).toBe("auto");
    expect(vertical.rects).toHaveLength(6);
    expect(vertical.size.height).toBeGreaterThan(vertical.size.width * 6);
    expect(vertical.rects[0].width).toBeCloseTo(vertical.rects[1].width);
    expect(vertical.rects[0].height / vertical.rects[0].width).toBeCloseTo(2 / 3);
    expect(vertical.rects[1].height / vertical.rects[1].width).toBeCloseTo(1.5);
    expect(vertical.rects[1].y - (vertical.rects[0].y + vertical.rects[0].height)).toBeCloseTo(config.gap);
    expect(vertical.rects[0].x).toBeCloseTo(24, 0);
    expect(horizontal.size.width).toBeGreaterThan(2048);
    expect(horizontal.rects[0].height).toBeCloseTo(horizontal.rects[1].height);
    expect(horizontal.rects[0].width / horizontal.rects[0].height).toBeCloseTo(1.5);
    expect(horizontal.rects[1].width / horizontal.rects[1].height).toBeCloseTo(2 / 3);
});

test("automatic board size follows the source proportions and the layout direction", () => {
    const config = reconcileCollageSlots({ ...DEFAULT_COLLAGE_CONFIG, aspectRatio: "auto", padding: 24 }, inputs);
    const wide = planCanvasCollage(reconcileCollageSlots(config, inputs, "two-horizontal"), images, inputs.length);
    const tall = planCanvasCollage(reconcileCollageSlots(config, inputs, "two-vertical"), images, inputs.length);
    const smart = planCanvasCollage(config, images, inputs.length);

    expect(wide.size).toEqual({ width: 2048, height: 1542 });
    expect(tall.size).toEqual({ width: 712, height: 2048 });
    expect(smart.size).toEqual(wide.size);
    expect(wide.rects[0].width / wide.rects[0].height).toBeCloseTo(portrait.width / portrait.height);
    expect(tall.rects[0].width / tall.rects[0].height).toBeCloseTo(portrait.width / portrait.height);
});

test("outer padding and the gaps between images are independent on a fixed board", () => {
    const config = reconcileCollageSlots({ ...DEFAULT_COLLAGE_CONFIG, padding: 24, gap: 16 }, inputs, "two-horizontal");
    const {
        size,
        rects: [first, second],
    } = planCanvasCollage(config, images, inputs.length);

    expect(size).toEqual({ width: 2048, height: 1152 });
    expect(first).toEqual({ x: 24, y: 24, width: 992, height: 1104 });
    expect(second.x - (first.x + first.width)).toBe(16);
    expect(size.width - (second.x + second.width)).toBe(24);
    expect(size.height - (second.y + second.height)).toBe(24);
});

test("fill, fit and offset use the same slot coordinates", () => {
    const bounds = { x: 15, y: 10, width: 100, height: 100 };
    const image = { width: 400, height: 200 };
    const cover = collageImageRect(createCollageSlot("first"), image, bounds);
    const contain = collageImageRect({ ...createCollageSlot("first", "contain"), offsetX: 0.2, offsetY: -0.1 }, image, bounds);

    expect(cover).toEqual({ x: -35, y: 10, width: 200, height: 100 });
    expect(contain).toEqual({ x: 35, y: 25, width: 100, height: 50 });
});

test("mouse zoom keeps the image point under the cursor in place", () => {
    const bounds = { x: 15, y: 10, width: 100, height: 100 };
    const image = { width: 400, height: 200 };
    const slot = { ...createCollageSlot("first"), offsetX: 0.05 };
    const before = collageImageRect(slot, image, bounds);
    const zoomed = zoomCollageSlot(slot, 1.2, 0.7, 0.25);
    const after = collageImageRect(zoomed, image, bounds);
    const cursorX = bounds.x + 0.7 * bounds.width;
    const cursorY = bounds.y + 0.25 * bounds.height;

    expect(zoomed.zoom).toBe(1.2);
    expect((cursorX - after.x) / after.width).toBeCloseTo((cursorX - before.x) / before.width);
    expect((cursorY - after.y) / after.height).toBeCloseTo((cursorY - before.y) / before.height);
    expect(zoomCollageSlot(slot, 100, 0.5, 0.5).zoom).toBe(5);
    expect(zoomCollageSlot(slot, 0.01, 0.5, 0.5).zoom).toBe(0.3);
});
