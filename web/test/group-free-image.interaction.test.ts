import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("分组限时免费表单与报价时间边界", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/group-free-image.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 20000 });
    if (result.exitCode !== 0) throw new Error(new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr));
    expect(result.exitCode).toBe(0);
}, 25000);
