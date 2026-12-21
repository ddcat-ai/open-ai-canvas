import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("技能浏览、文件选用与管理权限通过真实组件回归", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/skills-user-access.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60_000 });
    expect(result.exitCode, new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr)).toBe(0);
}, 65_000);
