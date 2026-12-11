import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("剧本参考视频和参考音频使用共用素材库完成选择与上传", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/shop-script-media-library.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 60000);
