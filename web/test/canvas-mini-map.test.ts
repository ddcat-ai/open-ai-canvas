import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("小地图显隐、点按导航、拖拽预览与锁定", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-mini-map.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 35000);
