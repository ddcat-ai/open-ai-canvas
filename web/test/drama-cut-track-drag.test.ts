import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("成片主轨与副轨的定位、拖动和取消", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-cut-track-drag.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("3 pass");
});
