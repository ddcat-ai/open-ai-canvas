import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("分享链接 /register?ref= 在 page 与 modal 路由路径下都能预填推广码且不泄漏到登录", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/auth-referral-link.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 45000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 50000);
