import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("真实视口滚轮、动画交接和多指回放", () => {
    const run = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-camera-interaction.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 45_000 });
    expect(run.exitCode, new TextDecoder().decode(run.stdout) + new TextDecoder().decode(run.stderr)).toBe(0);
}, 50_000);
