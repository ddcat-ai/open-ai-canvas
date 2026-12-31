import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("画布入口、焦点、锚点与入场时序", () => {
    const run = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-entry.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 45_000 });
    expect(run.exitCode, new TextDecoder().decode(run.stdout) + new TextDecoder().decode(run.stderr)).toBe(0);
}, 50_000);
