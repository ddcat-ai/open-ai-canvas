import { expect, mock, test } from "bun:test";
import { ApiError } from "../../src/services/api/request";
import { useCanvasTransferStore } from "../../src/stores/canvas/use-canvas-transfer-store";
import type { CanvasTransferMode } from "../../src/services/api/canvas-transfer";

const modes: CanvasTransferMode[] = [];
let reason = "transfer_requires_portable";
mock.module("../../src/services/user-data-sync", () => ({ saveRemoteUserDataNow: async () => {}, refreshCanvasAfterAgent: async () => {} }));
mock.module("../../src/services/canvas-transfer-drawings", () => ({ prepareCanvasTransferDrawings: async () => [] }));
mock.module("../../src/services/api/canvas-transfer", () => ({
    createCanvasTransferExport: async (_ids: string[], mode: CanvasTransferMode) => {
        modes.push(mode);
        throw new ApiError("节点「封面」的素材：个人存储需完整导出", { status: 409, reason });
    },
    downloadCanvasTransferExport: async () => {
        throw new Error("未经确认不得下载");
    },
    closeCanvasTransferExport: async () => {},
    prepareCanvasTransferImport: async () => {},
    uploadCanvasTransferFile: async () => {},
    commitCanvasTransferImport: async () => {},
    getCanvasTransferImport: async () => {},
    refreshCanvasTransferTarget: async () => {},
}));
const { exportCanvasTransfer } = await import("../../src/services/canvas-transfer");

test("个人存储限制推荐完整包，等待再次确认且取消不发起第二次导出", async () => {
    modes.length = 0;
    reason = "transfer_requires_portable";
    const pending = exportCanvasTransfer([], "画布", () => {});
    useCanvasTransferStore.getState().resolveExport("internal");
    for (let i = 0; i < 20 && !useCanvasTransferStore.getState().exportChoice; i++) await new Promise((resolve) => setTimeout(resolve, 0));
    expect(useCanvasTransferStore.getState().exportChoice).toMatchObject({ initialMode: "portable", warning: expect.stringContaining("封面") });
    expect(modes).toEqual(["internal"]);
    useCanvasTransferStore.getState().resolveExport(null);
    expect(await pending).toBe(false);
    expect(modes).toEqual(["internal"]);
});

test("托管归属不明保留原错误，不诱导切换完整包", async () => {
    modes.length = 0;
    reason = "transfer_storage_unresolved";
    const pending = exportCanvasTransfer([], "画布", () => {});
    const failure = pending.catch((error: unknown) => error);
    useCanvasTransferStore.getState().resolveExport("internal");
    expect(await failure).toMatchObject({ reason });
    expect(useCanvasTransferStore.getState().exportChoice).toBeNull();
    expect(modes).toEqual(["internal"]);
});
