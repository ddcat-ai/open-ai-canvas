import { create } from "zustand";
import type { CanvasTransferMode, TransferTarget } from "@/services/api/canvas-transfer";

type TransferState = {
    exportChoice: { resolve: (mode: CanvasTransferMode | null) => void; initialMode: CanvasTransferMode; warning?: string } | null;
    importRequest: { file?: File; target?: TransferTarget; resumeId?: string } | null;
    chooseExport: (signal?: AbortSignal, initialMode?: CanvasTransferMode, warning?: string) => Promise<CanvasTransferMode | null>;
    openImport: (request: NonNullable<TransferState["importRequest"]>) => void;
    closeImport: () => void;
    resolveExport: (mode: CanvasTransferMode | null) => void;
};

export const useCanvasTransferStore = create<TransferState>((set, get) => ({
    exportChoice: null,
    importRequest: null,
    chooseExport: (signal, initialMode = "internal", warning) =>
        new Promise((resolve) => {
            if (signal?.aborted) {
                resolve(null);
                return;
            }
            get().exportChoice?.resolve(null);
            const finish = (mode: CanvasTransferMode | null) => {
                signal?.removeEventListener("abort", cancel);
                // 旧选择结束或旧会话中止时，只能关闭自己的弹窗。
                if (get().exportChoice?.resolve === finish) set({ exportChoice: null });
                resolve(mode);
            };
            const cancel = () => finish(null);
            signal?.addEventListener("abort", cancel, { once: true });
            set({ exportChoice: { resolve: finish, initialMode, warning } });
        }),
    resolveExport: (mode) => {
        get().exportChoice?.resolve(mode);
    },
    openImport: (request) => set({ importRequest: request }),
    closeImport: () => set({ importRequest: null }),
}));
