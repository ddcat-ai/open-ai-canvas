import { expect, test } from "bun:test";
import { resolve } from "node:path";

test.each(["personal", "team"])(
    "%s 作用域的电商助手持久化、幂等重试和流式回复",
    (space) => {
        const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/shop-canvas-assistant.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), env: { ...process.env, SHOP_ASSISTANT_SPACE: space }, timeout: 30000 });
        const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
        expect(result.exitCode, output).toBe(0);
        expect(output).toContain("0 fail");
    },
    40000,
);
