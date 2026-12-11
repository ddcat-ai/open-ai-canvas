import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("剧本计时跟随任务恢复且不重复提交分析", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/shop-script-timer.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 60000);

test("剧本背景进度按直接生成与弹窗策划隔离", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/shop-script-progress.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 60000);
