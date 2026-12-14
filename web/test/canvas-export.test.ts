import { expect, test } from "bun:test";

test("画布导出不会被首个慢素材阻断其他素材读取", async () => {
    const child = Bun.spawn([process.execPath, "test", "./test/helpers/canvas-export.worker.ts"], { cwd: import.meta.dir + "/..", stdout: "pipe", stderr: "pipe" });
    const [code, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()]);
    expect({ code, output: stdout + stderr }).toMatchObject({ code: 0 });
});
