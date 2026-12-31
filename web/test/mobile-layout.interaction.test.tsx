import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("phone layout hooks follow viewport changes without leaking browser globals into other suites", () => {
    const run = Bun.spawnSync([process.execPath, "test", "./test/fixtures/mobile-layout.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60_000 });
    expect(run.exitCode, new TextDecoder().decode(run.stdout) + new TextDecoder().decode(run.stderr)).toBe(0);
}, 60_000);
