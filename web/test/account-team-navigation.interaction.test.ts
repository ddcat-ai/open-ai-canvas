import { test } from "bun:test";
import { resolve } from "node:path";

test("个人中心两处入口进入公司与团队", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/account-team-navigation.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    if (result.exitCode !== 0) throw new Error(new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr));
}, 35000);
