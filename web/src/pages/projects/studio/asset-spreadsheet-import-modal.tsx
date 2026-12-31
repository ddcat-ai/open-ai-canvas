import { useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Tag } from "antd";
import { AlertTriangle, FileSpreadsheet, Upload, X } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { importDramaCastSpreadsheet, type DramaSpreadsheetImportResult } from "@/services/api/drama";

const MAX_SPREADSHEET_BYTES = 50 * 1024 * 1024;

const KIND_LABELS: Record<string, string> = {
    character: "角色",
    scene: "场景",
    prop: "道具",
};

const ACTION_LABELS: Record<string, { label: string; color: string }> = {
    create: { label: "新建", color: "green" },
    update: { label: "覆盖", color: "blue" },
    skip: { label: "跳过", color: "default" },
    error: { label: "校验失败", color: "red" },
};

export function validateSpreadsheetFile(file: File): string {
    if (!file.name.toLowerCase().endsWith(".xlsx")) return "仅支持 .xlsx 格式的资产表格";
    if (file.size <= 0 || file.size > MAX_SPREADSHEET_BYTES) return "资产表格大小须在 1 字节至 50 MB 之间";
    return "";
}

/** 从带单元格嵌图的 Excel（.xlsx）批量导入短剧角色、场景与道具设定，支持预演校验后再写入。 */
export function AssetSpreadsheetImportModal({ open, projectId, onClose }: { open: boolean; projectId: string; onClose: () => void }) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const inputRef = useRef<HTMLInputElement>(null);
    const [file, setFile] = useState<File | null>(null);
    const [replaceExisting, setReplaceExisting] = useState(false);
    const [preview, setPreview] = useState<DramaSpreadsheetImportResult | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");

    const runPreview = async (nextFile: File, replace: boolean) => {
        setLoading(true);
        setError("");
        try {
            const res = await importDramaCastSpreadsheet(projectId, nextFile, { dryRun: true, replaceExisting: replace });
            setPreview(res);
        } catch (cause) {
            setPreview(null);
            setError(cause instanceof Error ? cause.message : "解析资产表格失败");
        } finally {
            setLoading(false);
        }
    };

    const handleFilePicked = (picked?: File) => {
        if (!picked) return;
        const problem = validateSpreadsheetFile(picked);
        if (problem) {
            setError(problem);
            return;
        }
        setFile(picked);
        void runPreview(picked, replaceExisting);
    };

    const handleReplaceToggle = (checked: boolean) => {
        setReplaceExisting(checked);
        if (file) void runPreview(file, checked);
    };

    const handleConfirmImport = async () => {
        if (!file || loading) return;
        setLoading(true);
        setError("");
        try {
            const res = await importDramaCastSpreadsheet(projectId, file, { dryRun: false, replaceExisting });
            await Promise.all([queryClient.invalidateQueries({ queryKey: dramaKeys.summary(projectId) }), queryClient.invalidateQueries({ queryKey: dramaKeys.cast(projectId) })]);
            message.success(`导入完成：新建 ${res.imported} 项，更新 ${res.updated} 项，跳过 ${res.skipped} 项${res.errorRows ? `，${res.errorRows} 行校验未通过` : ""}`);
            onClose();
        } catch (cause) {
            const text = cause instanceof Error ? cause.message : "导入资产表格失败";
            setError(text);
            message.error(text);
        } finally {
            setLoading(false);
        }
    };

    const actionableCount = preview ? preview.rows.filter((row) => row.action === "create" || row.action === "update").length : 0;

    return (
        <AppModal open={open} onCancel={loading ? undefined : onClose} footer={null} title={null} closable={false} flush centered width="min(720px, calc(100vw - 32px))" rootClassName="drama-root" aria-label="导入资产表格">
            <div className="drama-composer drama-transfer">
                <header className="drama-composer-head">
                    <div className="min-w-0">
                        <strong>导入资产表格（.xlsx）</strong>
                        <span>支持标准表头（名称、类型、形态、图片，可选别名）及 Excel 浮动图 / WPS 单元格嵌图，先预演再写入。</span>
                    </div>
                    <Button type="text" icon={<X className="size-4" />} aria-label="关闭" disabled={loading} onClick={onClose} />
                </header>
                <div className="drama-transfer-body thin-scrollbar space-y-4">
                    <div className="flex flex-wrap items-center gap-3">
                        <input
                            ref={inputRef}
                            type="file"
                            hidden
                            accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                            onChange={(event) => {
                                handleFilePicked(event.target.files?.[0]);
                                event.target.value = "";
                            }}
                        />
                        <Button icon={<Upload className="size-4" />} loading={loading && !preview} onClick={() => inputRef.current?.click()}>
                            {file ? "重新选择 .xlsx 文件" : "选择 .xlsx 资产表格"}
                        </Button>
                        {file ? (
                            <span className="inline-flex items-center gap-1.5 text-sm text-foreground/75">
                                <FileSpreadsheet className="size-4" />
                                {file.name}
                            </span>
                        ) : null}
                        <span className="flex-1" />
                        <Checkbox checked={replaceExisting} disabled={loading} onChange={(event) => handleReplaceToggle(event.target.checked)}>
                            覆盖同名同类型已有设定图
                        </Checkbox>
                    </div>
                    {error ? (
                        <div role="alert" className="flex items-start gap-2 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-300">
                            <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                            <span>{error}</span>
                        </div>
                    ) : null}
                    {preview ? (
                        <div className="space-y-3">
                            <div className="flex flex-wrap items-center gap-2 text-xs text-foreground/70">
                                <span>共 {preview.totalRows} 行</span>
                                <span>· 可导入 {actionableCount} 行</span>
                                {preview.skipped ? <span>· 跳过 {preview.skipped} 行</span> : null}
                                {preview.errorRows ? <span className="text-red-500">· 校验失败 {preview.errorRows} 行</span> : null}
                            </div>
                            <div className="max-h-72 overflow-y-auto rounded-lg border border-border/70">
                                <table className="w-full border-collapse text-left text-xs">
                                    <thead className="sticky top-0 bg-muted/80 backdrop-blur">
                                        <tr>
                                            <th className="px-3 py-2">行号</th>
                                            <th className="px-3 py-2">名称</th>
                                            <th className="px-3 py-2">类型</th>
                                            <th className="px-3 py-2">形态</th>
                                            <th className="px-3 py-2">操作 / 提示</th>
                                        </tr>
                                    </thead>
                                    <tbody className="divide-y divide-border/50">
                                        {preview.rows.slice(0, 200).map((row) => {
                                            const badge = ACTION_LABELS[row.action] || { label: row.action, color: "default" };
                                            return (
                                                <tr key={row.key}>
                                                    <td className="px-3 py-2 text-foreground/55">#{row.row}</td>
                                                    <td className="px-3 py-2 font-medium">{row.name || "-"}</td>
                                                    <td className="px-3 py-2">{KIND_LABELS[row.kind] || "-"}</td>
                                                    <td className="max-w-[200px] truncate px-3 py-2" title={row.state}>
                                                        {row.state || "-"}
                                                    </td>
                                                    <td className="px-3 py-2">
                                                        <Tag color={badge.color} className="m-0">
                                                            {badge.label}
                                                        </Tag>
                                                        {row.errors?.length ? <span className="ml-2 text-red-500">{row.errors.join("；")}</span> : null}
                                                    </td>
                                                </tr>
                                            );
                                        })}
                                    </tbody>
                                </table>
                            </div>
                        </div>
                    ) : null}
                </div>
                <footer className="drama-composer-foot">
                    <span className="drama-composer-count">每张嵌图上限 20 MB，单表上限 50 MB</span>
                    <span className="flex-1" />
                    <Button disabled={loading} onClick={onClose}>
                        取消
                    </Button>
                    <Button type="primary" disabled={!file || !actionableCount || loading} loading={loading && Boolean(preview)} onClick={() => void handleConfirmImport()}>
                        确认导入（{actionableCount}）
                    </Button>
                </footer>
            </div>
        </AppModal>
    );
}
