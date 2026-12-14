import { expect, test } from "bun:test";
import { useCanvasTransferStore } from "../src/stores/canvas/use-canvas-transfer-store";
import { workspaceApiPath } from "../src/lib/workspace-routes";

test("团队迁移请求使用当前团队空间接口", () => {
    expect(workspaceApiPath("/canvas-transfers/exports", "team-one", "post")).toBe("/teams/team-one/workspace/canvas-transfers/exports");
    expect(workspaceApiPath("/canvas-transfers/imports/session/commit", "team-two", "post")).toBe("/teams/team-two/workspace/canvas-transfers/imports/session/commit");
});

test("真实导出按错误分类推荐模式，且切换必须再次确认", async () => {
    const child = Bun.spawn([process.execPath, "test", "./test/helpers/canvas-transfer-fallback.worker.ts"], { cwd: import.meta.dir + "/..", stdout: "pipe", stderr: "pipe" });
    const [code, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()]);
    expect({ code, output: stdout + stderr }).toMatchObject({ code: 0 });
});

test("取消模式选择会关闭弹窗、结束等待并允许重新导出", async () => {
    const controller = new AbortController();
    const pending = useCanvasTransferStore.getState().chooseExport(controller.signal);
    expect(useCanvasTransferStore.getState().exportChoice).not.toBeNull();
    controller.abort();
    expect(useCanvasTransferStore.getState().exportChoice).toBeNull();
    expect(await pending).toBeNull();
    const retry = useCanvasTransferStore.getState().chooseExport();
    useCanvasTransferStore.getState().resolveExport("internal");
    expect(await retry).toBe("internal");
});

test("已取消的选择不打开弹窗，旧中止信号不能关闭下一次选择", async () => {
    const controller = new AbortController();
    const first = useCanvasTransferStore.getState().chooseExport(controller.signal);
    const second = useCanvasTransferStore.getState().chooseExport();
    expect(await first).toBeNull();
    controller.abort();
    expect(useCanvasTransferStore.getState().exportChoice).not.toBeNull();
    useCanvasTransferStore.getState().resolveExport("portable");
    expect(await second).toBe("portable");
    expect(await useCanvasTransferStore.getState().chooseExport(controller.signal)).toBeNull();
    expect(useCanvasTransferStore.getState().exportChoice).toBeNull();
});
