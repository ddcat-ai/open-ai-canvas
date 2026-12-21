import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("team wallet navigation and pagination work in an isolated DOM", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/team-wallet-pagination.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = result.stdout.toString() + result.stderr.toString();
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("1 pass");
}, 35000);
