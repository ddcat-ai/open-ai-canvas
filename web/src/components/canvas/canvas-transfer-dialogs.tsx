import { App, Alert, Button, Progress, Radio } from "antd";
import { useEffect, useRef, useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { useCanvasTransferStore } from "@/stores/canvas/use-canvas-transfer-store";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { subscribeUserSessionInvalidation, captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { readCanvasTransferArchive, prepareTransferArchive, runCanvasTransferImport, resumeTransferArchive, discardTransferArchive, applyCanvasTransferResult, type PreparedTransferArchive } from "@/services/canvas-transfer";
import { cancelCanvasTransferImport, closeCanvasTransferExport, getCanvasTransferImport, listCanvasTransferImports, listCanvasTransferExports, type CanvasTransferMode, type TransferImportStatus, type TransferExport } from "@/services/api/canvas-transfer";
import { useCanvasTransferAccess } from "@/hooks/use-canvas-transfer-access";

export default function CanvasTransferDialogs() {
    const { message } = App.useApp();
    const access = useCanvasTransferAccess();
    const choice = useCanvasTransferStore((state) => state.exportChoice);
    const request = useCanvasTransferStore((state) => state.importRequest);
    const resolveExport = useCanvasTransferStore((state) => state.resolveExport);
    const closeImport = useCanvasTransferStore((state) => state.closeImport);
    const [mode, setMode] = useState<CanvasTransferMode>("internal");
    const [exports, setExports] = useState<TransferExport[]>([]);
    const [exportError, setExportError] = useState("");
    const [archive, setArchive] = useState<PreparedTransferArchive | null>(null);
    const [state, setState] = useState<TransferImportStatus | null>(null);
    const [busy, setBusy] = useState(false);
    const [label, setLabel] = useState("");
    const [error, setError] = useState("");
    const [targetMode, setTargetMode] = useState<"new" | "merge">("new");
    const [resumable, setResumable] = useState<TransferImportStatus[]>([]);
    const controller = useRef<AbortController | null>(null);
    const requestId = useRef(crypto.randomUUID());
    const input = useRef<HTMLInputElement>(null);

    useEffect(() => {
        if (!choice) return;
        setMode(choice.initialMode);
        setExportError("");
        let active = true;
        if (!access.allowed) {
            setExportError(access.reason);
            return;
        }
        void listCanvasTransferExports()
            .then(({ items }) => {
                if (active) setExports(items.filter((item) => item.mode === "internal"));
            })
            .catch((failure) => {
                if (active) setExportError(failure instanceof Error ? failure.message : "无法读取最近导出");
            });
        return () => {
            active = false;
        };
    }, [choice, access.allowed, access.reason]);
    useEffect(() => {
        const unsubscribe = subscribeUserSessionInvalidation(() => {
            controller.current?.abort();
            resolveExport(null);
            closeImport();
            setArchive(null);
            setState(null);
        });
        return () => {
            unsubscribe();
        };
    }, [closeImport, resolveExport]);

    useEffect(() => {
        if (!request) return;
        const operation = new AbortController();
        controller.current = operation;
        setArchive(null);
        setState(null);
        setError("");
        setLabel("");
        setBusy(false);
        setTargetMode(request.target?.canvasId ? "merge" : "new");
        requestId.current = crypto.randomUUID();
        if (request.file) {
            setBusy(true);
            setLabel("正在检查画布包…");
            void readCanvasTransferArchive(request.file, (text) => !operation.signal.aborted && setLabel(text))
                .then((value) => {
                    if (!operation.signal.aborted) setArchive(value);
                })
                .catch((failure) => {
                    if (!operation.signal.aborted) setError(failure instanceof Error ? failure.message : "压缩包读取失败");
                })
                .finally(() => {
                    if (!operation.signal.aborted) setBusy(false);
                });
        } else {
            void listCanvasTransferImports()
                .then(({ items }) => {
                    if (!operation.signal.aborted) setResumable(items.filter((item) => ["prepared", "importing", "failed"].includes(item.status)));
                })
                .catch((failure) => {
                    if (!operation.signal.aborted) setError(failure instanceof Error ? failure.message : "无法读取未完成导入");
                });
        }
        return () => operation.abort();
    }, [request]);

    const resume = async (id: string) => {
        controller.current?.abort();
        const operation = new AbortController();
        controller.current = operation;
        setBusy(true);
        setError("");
        setLabel("正在恢复导入…");
        try {
            const [saved, savedArchive] = await Promise.all([getCanvasTransferImport(id), resumeTransferArchive(id)]);
            if (operation.signal.aborted) return;
            setState(saved);
            setArchive(savedArchive);
        } catch (failure) {
            if (!operation.signal.aborted) setError(failure instanceof Error ? failure.message : "无法恢复导入");
        } finally {
            if (!operation.signal.aborted) setBusy(false);
        }
    };

    const run = async () => {
        if (busy || (!archive && !state)) return;
        if (!access.allowed) {
            setError(access.reason);
            return;
        }
        const operation = new AbortController();
        controller.current = operation;
        setBusy(true);
        setError("");
        let current = state;
        try {
            if (!current) {
                setLabel("正在检查权限与容量…");
                current = await prepareTransferArchive(archive!, targetMode === "merge" ? request?.target || {} : {}, requestId.current, operation.signal);
                setState(current);
            }
            current = await runCanvasTransferImport(current.id, archive, operation.signal, (text, next) => {
                setLabel(text);
                if (next) setState(next);
            });
            setState(current);
            setLabel("已保存，正在同步画布…");
            await applyCanvasTransferResult(current);
            message.success(current.target.canvasId ? "已加入当前画布，可整组撤销" : `已导入 ${current.projectCount} 张画布`);
            closeImport();
        } catch (failure) {
            if (!operation.signal.aborted) {
                setError(failure instanceof Error ? failure.message : "导入失败，请重试");
                if (current) {
                    try {
                        const saved = await getCanvasTransferImport(current.id, operation.signal);
                        if (!operation.signal.aborted) setState(saved);
                    } catch {}
                }
            }
        } finally {
            setBusy(false);
        }
    };

    const cancel = async () => {
        const session = captureUserSession();
        controller.current?.abort();
        if (state && state.status !== "succeeded") {
            setBusy(true);
            try {
                const cancelled = await cancelCanvasTransferImport(state.id);
                assertCurrentUserSession(session);
                if (cancelled.status === "succeeded") {
                    await applyCanvasTransferResult(cancelled);
                    message.success("导入已完成");
                }
                await discardTransferArchive(state.id);
                closeImport();
            } catch (failure) {
                if (!session.signal.aborted) setError(failure instanceof Error ? failure.message : "取消未完成，请重试");
            } finally {
                if (!session.signal.aborted) setBusy(false);
            }
        } else closeImport();
    };

    const selectFile = async (file?: File) => {
        if (!file) return;
        controller.current?.abort();
        const operation = new AbortController();
        controller.current = operation;
        setBusy(true);
        setError("");
        setLabel("正在检查画布包…");
        try {
            const value = await readCanvasTransferArchive(file, (text) => !operation.signal.aborted && setLabel(text));
            if (!operation.signal.aborted) setArchive(value);
        } catch (failure) {
            if (!operation.signal.aborted) setError(failure instanceof Error ? failure.message : "读取失败");
        } finally {
            if (!operation.signal.aborted) setBusy(false);
        }
    };
    const projectCount = state?.projectCount || archive?.manifest.snapshot?.projects.length;
    const targetTitle = request?.target?.canvasId ? useCanvasStore.getState().openProject(request.target.canvasId)?.title : "";
    const completed = state?.completedFiles.length || 0;
    const total = state?.files.length || 0;

    return (
        <>
            <AppModal
                title="导出画布"
                open={!!choice}
                onCancel={() => resolveExport(null)}
                footer={
                    <>
                        <Button onClick={() => resolveExport(null)}>取消</Button>
                        <Button type="primary" disabled={!access.allowed} onClick={() => resolveExport(mode)}>
                            开始导出
                        </Button>
                    </>
                }
            >
                {choice?.warning && <Alert className="mb-3" type="warning" showIcon title={choice.warning} />}
                <Radio.Group value={mode} onChange={(event) => setMode(event.target.value)} className="flex flex-col gap-4">
                    <Radio value="internal">
                        <strong>站内轻量导出</strong>
                        <p className="mt-1 text-sm text-muted-foreground">适合同站账号之间转交。不复制媒体文件，包有效期 30 天，已导入副本持续可用。</p>
                    </Radio>
                    <Radio value="portable">
                        <strong>完整导出</strong>
                        <p className="mt-1 text-sm text-muted-foreground">包含全部依赖文件，可导入其他站点。文件较大时需要等待下载。</p>
                    </Radio>
                </Radio.Group>
                <p className="mt-4 text-sm text-muted-foreground">
                    {access.isTeam ? `正在转交「${access.teamName || "当前团队"}」的画布与素材。导入后的资产归接收空间，团队已有内容保持独立。` : "导入后资产归接收方，双方后续修改和删除互不影响。"}个人 OSS 请使用完整模式。
                </p>
                {exports.length > 0 && (
                    <details className="mt-4">
                        <summary className="cursor-pointer text-sm">管理最近的站内导出包</summary>
                        <div className="mt-2 flex max-h-48 flex-col gap-2 overflow-auto">
                            {exports.map((item) => (
                                <div key={item.id} className="flex items-center gap-2 text-sm">
                                    <span className="min-w-0 flex-1 truncate">
                                        {item.title || "画布"} · {new Date(item.expiresAt).toLocaleDateString()} 到期
                                    </span>
                                    <Button
                                        size="small"
                                        disabled={!item.enabled}
                                        onClick={() =>
                                            void closeCanvasTransferExport(item.id)
                                                .then(() => setExports((current) => current.map((entry) => (entry.id === item.id ? { ...entry, enabled: false } : entry))))
                                                .catch((failure) => setExportError(failure instanceof Error ? failure.message : "关闭失败"))
                                        }
                                    >
                                        {item.enabled ? "关闭分享" : "已关闭"}
                                    </Button>
                                </div>
                            ))}
                        </div>
                        <p className="mt-2 text-xs text-muted-foreground">关闭只阻止后续导入，已有副本不受影响。</p>
                    </details>
                )}
                {exportError && <Alert className="mt-3" type="error" title={exportError} />}
            </AppModal>
            <AppModal
                title="导入画布"
                open={!!request}
                maskClosable={!busy}
                keyboard={!busy}
                onCancel={() => void cancel()}
                footer={
                    <>
                        <Button onClick={() => void cancel()}>{busy ? "取消导入" : "关闭"}</Button>
                        <Button type="primary" loading={busy} disabled={!access.allowed || (!archive && !state) || state?.status === "cancelled"} onClick={() => void run()}>
                            {state?.status === "succeeded" ? "同步已导入画布" : state?.reason === "transfer_target_conflict" ? "按当前画布重试" : state ? "继续导入" : "一键导入"}
                        </Button>
                    </>
                }
            >
                <input
                    ref={input}
                    type="file"
                    accept="application/zip,.zip"
                    className="hidden"
                    onChange={(event) => {
                        void selectFile(event.target.files?.[0]);
                        event.target.value = "";
                    }}
                />
                <div className="flex flex-col gap-4">
                    {!archive && (
                        <Button disabled={busy} onClick={() => input.current?.click()}>
                            {state ? "重新选择原 ZIP" : "选择画布 ZIP"}
                        </Button>
                    )}
                    {archive && <p>{archive.manifest.mode === "internal" ? "站内轻量包 · 领取时检查权限和有效期" : `完整包 · ${projectCount} 张画布 · ${archive.manifest.snapshot?.files.length || 0} 个文件`}</p>}
                    {!state && request?.target?.canvasId && (
                        <Radio.Group value={targetMode} onChange={(event) => setTargetMode(event.target.value)} disabled={busy}>
                            <Radio value="merge">加入「{targetTitle || "当前画布"}」</Radio>
                            <Radio value="new">新建画布</Radio>
                        </Radio.Group>
                    )}
                    {state?.target.canvasId && <p className="text-sm text-muted-foreground">导入到已有画布，原有内容保留。</p>}
                    {!archive && !state && resumable.length > 0 && (
                        <div className="flex flex-col gap-2">
                            <p className="text-sm text-muted-foreground">未完成的导入</p>
                            {resumable.map((item) => (
                                <Button key={item.id} disabled={busy} onClick={() => void resume(item.id)}>
                                    继续 {item.projectCount} 张画布的导入（{item.completedFiles.length}/{item.files.length}）
                                </Button>
                            ))}
                        </div>
                    )}
                    {(busy || state) && (
                        <div role="status" aria-live="polite">
                            <p className="text-sm">{label}</p>
                            {total > 0 && <Progress percent={Math.round((completed / total) * 100)} status={error ? "exception" : busy ? "active" : "normal"} />}
                        </div>
                    )}
                    {error && <Alert type="error" showIcon title={error} />}
                    {!access.allowed && <Alert type="warning" showIcon title={access.reason} />}
                    <p className="text-sm text-muted-foreground">{access.isTeam ? `素材会登记到「${access.teamName || "当前团队"}」，由团队共同持有。` : "素材会登记到你的账号。"}只有服务端全部保存成功后才完成导入；失败可重试，正在上传的进度可恢复。</p>
                </div>
            </AppModal>
        </>
    );
}
