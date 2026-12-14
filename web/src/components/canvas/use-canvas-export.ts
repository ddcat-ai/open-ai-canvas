import { App } from "antd";
import { createElement, useId, useRef, useState } from "react";

import { exportCanvasTransfer } from "@/services/canvas-transfer";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { useCanvasTransferAccess } from "@/hooks/use-canvas-transfer-access";

/** 所有画布导出入口共用加载反馈和异常处理，重复点击不再启动额外下载。 */
export function useCanvasExport() {
    const { message } = App.useApp();
    const access = useCanvasTransferAccess();
    const running = useRef(false);
    const [exporting, setExporting] = useState(false);
    const messageKey = useId();

    const exportProjects = async (load: () => Promise<CanvasProject[]>, fileName: string) => {
        if (running.current) return;
        if (!access.allowed) {
            message.info(access.reason);
            return;
        }
        running.current = true;
        const controller = new AbortController();
        setExporting(true);
        const onProgress = (content: string) => {
            void message.loading({
                key: messageKey,
                content: createElement("span", null, content, createElement("button", { type: "button", className: "ml-3 underline", onClick: () => controller.abort(new DOMException("已取消导出", "AbortError")) }, "取消")),
                duration: 0,
            });
        };
        try {
            onProgress("正在读取画布，准备导出…");
            const projects = await load();
            if (!projects.length) throw new Error("请先选择要导出的画布");
            const exported = await exportCanvasTransfer(projects, fileName, onProgress, controller.signal);
            if (!exported) {
                message.destroy(messageKey);
                return;
            }
            message.success({ key: messageKey, content: "画布已打包，已发起下载", duration: 3 });
        } catch (error) {
            if (controller.signal.aborted) {
                message.info({ key: messageKey, content: "已取消导出", duration: 3 });
                return;
            }
            message.error({ key: messageKey, content: error instanceof Error ? error.message : "导出失败，请重试", duration: 5 });
        } finally {
            running.current = false;
            setExporting(false);
        }
    };

    return { exporting, exportProjects, canTransfer: access.allowed, transferHint: access.reason };
}
