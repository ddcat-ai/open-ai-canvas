import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("画布工具选择器仅在确认后交接个人素材", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-tool-picker.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(result.exitCode, result.stdout.toString() + result.stderr.toString()).toBe(0);
}, 35000);
