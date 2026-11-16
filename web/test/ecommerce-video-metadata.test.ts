import { expect, test } from "bun:test";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

test("素材库参考视频元数据、浏览器事件和异步选择身份保护", () => {
    const result = spawnSync(process.execPath, [fileURLToPath(new URL("./fixtures/ecommerce-video-metadata.fixture.tsx", import.meta.url))], { cwd: fileURLToPath(new URL("..", import.meta.url)), encoding: "utf8", timeout: 60000 });
    expect({ status: result.status, output: result.stdout + result.stderr }).toEqual({ status: 0, output: expect.stringContaining("ecommerce video metadata: passed") });
}, 60000);
