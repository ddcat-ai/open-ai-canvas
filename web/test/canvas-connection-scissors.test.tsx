import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("M04 scissors waits 120 ms and exits in 150 ms; re-entry cancels and hidden scissors cannot cut", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-connection-scissors.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 20000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
});
