import { useCallback, useEffect, useMemo, useState } from "react";
import { Alert, Button, Checkbox, Skeleton, Tag, Typography } from "antd";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import {
    listAdminS3MigrationCandidates,
    switchAdminS3Migration,
    verifyAdminS3Migration,
    type AdminS3MigrationReason,
    type AdminS3MigrationScanPage,
    type AdminS3MigrationSwitchItem,
    type AdminS3MigrationSwitchResult,
    type AdminS3MigrationVerifyItem,
    type AdminS3MigrationVerifyPage,
} from "@/services/api/admin-storage";

const PAGE_LIMIT = 20;

export type S3MigrationModalProps = {
    open: boolean;
    onClose: () => void;
};

const REASON_LABELS: Record<string, string> = {
    already_target: "已在目标位置",
    source_not_ready: "来源状态不可迁移",
    source_key_missing: "缺少对象键",
    source_local: "本地存储不在范围",
    source_not_s3: "非平台 S3 来源",
    source_personal_storage: "个人对象存储",
    source_ownership_unknown: "归属未知",
    no_ready_resources: "无就绪资源",
    resource_not_ready: "关联资源未就绪",
    export_pinned: "导出包保留引用",
    deletion_pending: "存在待删除任务",
    thumbnail_busy: "存在缩略图或任务",
    playback_busy: "存在播放副本或转码",
    object_not_found: "对象不存在",
    confirmation_required: "需显式确认 size_only",
    target_changed: "目标存储已变化",
    source_changed: "来源绑定已变化",
    source_busy: "来源新增引用或任务",
    target_object_conflict: "目标存在冲突记录",
};

const shortId = (id: string) => (id.length > 12 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id);
const isConflict = (err: unknown) => {
    const e = err as { status?: number; response?: { status?: number } } | null;
    return e?.status === 409 || e?.response?.status === 409;
};
const isAbort = (err: unknown) => {
    const e = err as { name?: string; code?: string } | null;
    return e?.name === "AbortError" || e?.name === "CanceledError" || e?.code === "ERR_CANCELED";
};

const VERIFICATION_TAG_META: Record<string, { color?: string; label: string }> = {
    sha256_match: { color: "success", label: "SHA-256 匹配（已校验内容）" },
    size_only: { color: "warning", label: "只确认对象可读且大小相同，未验证内容" },
    size_only_confirmed: { color: "warning", label: "size_only_confirmed（已确认未验证内容）" },
    size_mismatch: { color: "error", label: "大小不一致" },
    hash_mismatch: { color: "error", label: "SHA-256 不一致" },
    forbidden: { color: "error", label: "403 无权读取目标对象" },
    not_found: { color: "error", label: "404 目标对象缺失" },
    timeout: { color: "error", label: "读取超时" },
    unavailable: { color: "error", label: "目标暂不可读" },
    skipped: { label: "已跳过" },
};

function renderVerificationTag(verification?: string) {
    if (!verification) return null;
    const meta = VERIFICATION_TAG_META[verification];
    if (!meta) return <Tag>{verification}</Tag>;
    return <Tag color={meta.color}>{meta.label}</Tag>;
}

function verificationTag(item?: AdminS3MigrationVerifyItem) {
    if (!item) return <Tag>未核验</Tag>;
    return renderVerificationTag(item.verification) ?? <Tag>已跳过</Tag>;
}

function mergeSwitchResults(prev: AdminS3MigrationSwitchResult | null, next: AdminS3MigrationSwitchResult): AdminS3MigrationSwitchResult {
    if (!prev) {
        return {
            ...next,
            switched: [...next.switched],
            skipped: [...next.skipped],
            needsConfirmation: [...next.needsConfirmation],
        };
    }
    const switchedMap = new Map<string, AdminS3MigrationSwitchItem>();
    for (const item of prev.switched) switchedMap.set(item.objectId, item);
    for (const item of next.switched) switchedMap.set(item.objectId, item);

    const skippedMap = new Map<string, AdminS3MigrationSwitchItem>();
    for (const item of prev.skipped) skippedMap.set(item.objectId, item);
    for (const item of next.skipped) skippedMap.set(item.objectId, item);
    for (const id of switchedMap.keys()) skippedMap.delete(id);

    const needsSet = new Set([...prev.needsConfirmation, ...next.needsConfirmation]);
    for (const id of switchedMap.keys()) needsSet.delete(id);

    return {
        target: next.target,
        switched: Array.from(switchedMap.values()),
        skipped: Array.from(skippedMap.values()),
        needsConfirmation: Array.from(needsSet),
        targetChanged: prev.targetChanged || next.targetChanged,
    };
}

function snapshotChanged(scanItems: AdminS3MigrationScanPage["items"], verifyItems: AdminS3MigrationVerifyItem[]): boolean {
    if (scanItems.length !== verifyItems.length) return true;
    const scanMap = new Map(scanItems.map((item) => [item.objectId, item]));
    for (const v of verifyItems) {
        const s = scanMap.get(v.objectId);
        if (!s) return true;
        if (s.eligible !== v.eligible || (s.reason ?? "") !== (v.reason ?? "")) {
            return true;
        }
    }
    return false;
}

export function S3MigrationModal({ open, onClose }: S3MigrationModalProps) {
    const [loadingScan, setLoadingScan] = useState(false);
    const [verifying, setVerifying] = useState(false);
    const [switching, setSwitching] = useState(false);
    const [verifyController, setVerifyController] = useState<AbortController | null>(null);

    const [scanPage, setScanPage] = useState<AdminS3MigrationScanPage | null>(null);
    const [verifyPage, setVerifyPage] = useState<AdminS3MigrationVerifyPage | null>(null);
    const [switchResult, setSwitchResult] = useState<AdminS3MigrationSwitchResult | null>(null);

    const [cursor, setCursor] = useState("");
    const [cursorHistory, setCursorHistory] = useState<string[]>([]);
    const [confirmSizeOnly, setConfirmSizeOnly] = useState(false);
    const [confirmOpen, setConfirmOpen] = useState(false);
    const [error, setError] = useState("");
    const [needRescan, setNeedRescan] = useState(false);

    const resetVerifyAndConfirm = useCallback(() => {
        setVerifyPage(null);
        setConfirmSizeOnly(false);
        setConfirmOpen(false);
    }, []);

    const loadCandidates = useCallback(
        async (nextCursor: string, nextHistory: string[]) => {
            setLoadingScan(true);
            setError("");
            setNeedRescan(false);
            setScanPage(null);
            setSwitchResult(null);
            resetVerifyAndConfirm();
            try {
                const page = await listAdminS3MigrationCandidates({
                    cursor: nextCursor || undefined,
                    limit: PAGE_LIMIT,
                });
                setScanPage(page);
                setCursor(nextCursor);
                setCursorHistory(nextHistory);
            } catch (err) {
                setError(err instanceof Error ? err.message : "扫描历史 S3 候选对象失败");
            } finally {
                setLoadingScan(false);
            }
        },
        [resetVerifyAndConfirm],
    );

    useEffect(() => {
        if (!open) return;
        void loadCandidates("", []);
    }, [open, loadCandidates]);

    const handleClose = () => {
        if (switching) return;
        verifyController?.abort();
        setVerifyController(null);
        resetVerifyAndConfirm();
        onClose();
    };

    const handleVerify = async () => {
        if (!scanPage || verifying || switching || needRescan) return;
        const controller = new AbortController();
        setVerifyController(controller);
        setVerifying(true);
        setError("");
        setSwitchResult(null);
        resetVerifyAndConfirm();
        try {
            const page = await verifyAdminS3Migration(
                {
                    cursor: cursor || undefined,
                    limit: PAGE_LIMIT,
                    targetStorageLocationId: scanPage.target.storageLocationId,
                },
                controller.signal,
            );
            const scannedIds = scanPage.items.map((item) => item.objectId).sort();
            const verifiedIds = page.items.map((item) => item.objectId).sort();
            if (page.target.storageLocationId !== scanPage.target.storageLocationId || scannedIds.length !== verifiedIds.length || scannedIds.some((id, index) => id !== verifiedIds[index])) {
                setNeedRescan(true);
                setError("目标存储或当前页候选对象已变化，请重新扫描。");
                return;
            }
            setVerifyPage(page);
            if (snapshotChanged(scanPage.items, page.items)) {
                setNeedRescan(true);
                setError("当前页候选对象的可迁移状态或原因已变化，已更新为最新核验结果，请重新扫描后再切换。");
            }
        } catch (err) {
            if (isAbort(err)) {
                setError("已取消本页核验。");
            } else if (isConflict(err)) {
                setNeedRescan(true);
                setError("平台 S3 目标存储已变化，请重新扫描。");
            } else {
                setError(err instanceof Error ? err.message : "核验当前页对象失败");
            }
        } finally {
            setVerifying(false);
            setVerifyController(null);
        }
    };

    const shaIds = useMemo(() => (verifyPage?.items ?? []).filter((item) => item.eligible && item.verification === "sha256_match" && item.contentVerified).map((item) => item.objectId), [verifyPage]);
    const sizeOnlyIds = useMemo(() => (verifyPage?.items ?? []).filter((item) => item.eligible && item.verification === "size_only").map((item) => item.objectId), [verifyPage]);
    const submitIds = confirmSizeOnly ? [...shaIds, ...sizeOnlyIds] : shaIds;

    const handleSwitch = async () => {
        if (!scanPage || !verifyPage || switching || needRescan || submitIds.length === 0) return;
        const targetLocationId = verifyPage.target.storageLocationId;
        const batches: Array<{ objectIds: string[]; confirmSizeOnly: boolean }> = [];
        if (shaIds.length > 0) {
            batches.push({ objectIds: shaIds, confirmSizeOnly: false });
        }
        if (confirmSizeOnly && sizeOnlyIds.length > 0) {
            batches.push({ objectIds: sizeOnlyIds, confirmSizeOnly: true });
        }
        if (batches.length === 0) return;

        setSwitching(true);
        setConfirmOpen(false);
        setError("");
        let combined: AdminS3MigrationSwitchResult | null = null;
        try {
            for (let i = 0; i < batches.length; i += 1) {
                const batch = batches[i];
                const result = await switchAdminS3Migration({
                    targetStorageLocationId: targetLocationId,
                    objectIds: batch.objectIds,
                    confirmSizeOnly: batch.confirmSizeOnly,
                });
                combined = mergeSwitchResults(combined, result);
                if (result.targetChanged) {
                    const remainingSkipped: AdminS3MigrationSwitchItem[] = [];
                    for (let j = i + 1; j < batches.length; j += 1) {
                        for (const objectId of batches[j].objectIds) {
                            remainingSkipped.push({
                                objectId,
                                reason: "target_changed",
                                message: "平台 S3 目标存储已变化，未执行",
                            });
                        }
                    }
                    if (remainingSkipped.length > 0) {
                        combined = mergeSwitchResults(combined, {
                            target: result.target,
                            switched: [],
                            skipped: remainingSkipped,
                            needsConfirmation: [],
                            targetChanged: true,
                        });
                    }
                    break;
                }
            }
            if (combined) {
                setSwitchResult(combined);
                setScanPage(null);
                setCursor("");
                setCursorHistory([]);
                resetVerifyAndConfirm();
                setNeedRescan(true);
                if (combined.targetChanged) {
                    setError("平台 S3 目标存储已变化，已切换项保留，其余未执行，请重新扫描。");
                } else if (combined.needsConfirmation.length > 0) {
                    setError("部分 SHA-256 匹配对象在复核时降级为 size_only，未越权切换，请重新扫描并核验。");
                } else if (combined.skipped.length > 0) {
                    setError("部分对象未切换，请重新扫描并核验剩余对象。");
                }
            }
        } catch (err) {
            if (combined) {
                setSwitchResult(combined);
            }
            setScanPage(null);
            setCursor("");
            setCursorHistory([]);
            resetVerifyAndConfirm();
            setNeedRescan(true);
            const baseMsg = isConflict(err) ? "目标或来源发生并发冲突，请重新扫描或重验。" : `${err instanceof Error ? err.message : "切换失败"}（请先重新扫描再继续）`;
            setError(combined ? `前序批次已完成切换，后续批次失败：${baseMsg}` : baseMsg);
        } finally {
            setSwitching(false);
        }
    };

    const verifyMap = useMemo(() => new Map((verifyPage?.items ?? []).map((i) => [i.objectId, i])), [verifyPage]);
    const displayItems = useMemo(() => (verifyPage ? verifyPage.items : (scanPage?.items ?? [])), [verifyPage, scanPage]);
    const target = scanPage?.target ?? switchResult?.target;
    const eligibleCount = displayItems.filter((i) => i.eligible).length;
    const reasonText = (reason?: AdminS3MigrationReason) => (reason ? REASON_LABELS[reason] || reason : "已跳过");

    return (
        <AppModal flush open={open} onCancel={handleClose} closable={!switching} mask={{ closable: !switching }} keyboard={!switching} width={880} title={null} footer={null}>
            <div className="flex max-h-[85vh] flex-col bg-background text-foreground">
                <div className="border-b px-6 py-4">
                    <h2 className="text-base font-semibold">迁移历史 S3 资源（核验并切换绑定）</h2>
                    <p className="mt-1 text-xs text-muted-foreground">只验证已复制到当前活跃平台 S3 的对象并切换数据库绑定；不复制、不覆盖、不删除对象，也不请求旧桶。</p>
                </div>

                <div className="flex-1 space-y-3 overflow-y-auto px-6 py-4 text-xs">
                    {error ? <Alert type={needRescan ? "warning" : "error"} showIcon title={error} /> : null}
                    {loadingScan && !scanPage ? <Skeleton active paragraph={{ rows: 4 }} /> : null}

                    {target ? (
                        <div className="grid gap-2 rounded border p-3 sm:grid-cols-2">
                            <div>
                                <div className="font-medium">目标活跃平台 S3（只读固定）</div>
                                <div>位置 ID：{target.storageLocationId}</div>
                                <div>Region：{target.region || "未记录"}</div>
                            </div>
                            {scanPage ? (
                                <div>
                                    <div className="font-medium">待迁移汇总 / 当前页</div>
                                    <div>
                                        总计对象：{scanPage.totals.objectCount} · 就绪资源：{scanPage.totals.readyResourceCount}
                                    </div>
                                    <div>
                                        本页可核验：{eligibleCount} · 本页跳过：{displayItems.length - eligibleCount}
                                    </div>
                                </div>
                            ) : (
                                <div>
                                    <div className="font-medium">待迁移汇总 / 当前页</div>
                                    <div className="text-muted-foreground">旧候选列表已清空，请点击“重新扫描”拉取最新对象。</div>
                                </div>
                            )}
                        </div>
                    ) : null}

                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-2">
                            <Button loading={loadingScan} disabled={verifying || switching} onClick={() => void loadCandidates("", [])}>
                                重新扫描
                            </Button>
                            <Button type="primary" loading={verifying} disabled={!scanPage || loadingScan || switching || needRescan || eligibleCount === 0} onClick={() => void handleVerify()}>
                                核验本页目标对象
                            </Button>
                            {verifying ? (
                                <Button danger onClick={() => verifyController?.abort()}>
                                    取消核验
                                </Button>
                            ) : null}
                        </div>
                        <div className="flex items-center gap-2">
                            <Button size="small" disabled={cursorHistory.length === 0 || loadingScan || verifying || switching} onClick={() => void loadCandidates(cursorHistory[cursorHistory.length - 1] ?? "", cursorHistory.slice(0, -1))}>
                                上一页
                            </Button>
                            <Button size="small" disabled={!scanPage?.hasMore || !scanPage.nextCursor || loadingScan || verifying || switching} onClick={() => void loadCandidates(scanPage!.nextCursor!, [...cursorHistory, cursor])}>
                                下一页
                            </Button>
                        </div>
                    </div>

                    {verifyPage ? (
                        <div className="flex flex-wrap items-center gap-2">
                            <Tag color="success">SHA-256 匹配：{verifyPage.counts.contentVerified}</Tag>
                            <Tag color="warning">size_only（未验证内容）：{verifyPage.counts.sizeOnly}</Tag>
                            <Tag color="error">失败：{verifyPage.counts.failed}</Tag>
                            <Tag>跳过：{verifyPage.counts.skipped}</Tag>
                        </div>
                    ) : null}

                    {sizeOnlyIds.length > 0 && !needRescan ? (
                        <Alert
                            type="warning"
                            showIcon
                            title="包含未验证内容的 size_only 对象"
                            description={
                                <Checkbox checked={confirmSizeOnly} disabled={switching || confirmOpen} onChange={(e) => setConfirmSizeOnly(e.target.checked)}>
                                    只确认对象可读且大小相同，未验证内容；我显式确认附带切换这 {sizeOnlyIds.length} 项
                                </Checkbox>
                            }
                        />
                    ) : null}

                    {switchResult ? (
                        <div className="space-y-1 rounded border p-3" role="status">
                            <div className="font-medium">
                                切换结果：已切换绑定 {switchResult.switched.length} 项 · 跳过/失败 {switchResult.skipped.length} 项{switchResult.targetChanged ? "（目标已变化，请重扫）" : ""}
                            </div>
                            {switchResult.switched.map((item) => (
                                <div key={`sw-${item.objectId}`} className="flex flex-wrap items-center gap-1">
                                    <span>已切换：</span>
                                    <Typography.Text code>{shortId(item.objectId)}</Typography.Text>
                                    {renderVerificationTag(item.verification)}
                                    <span>（未执行对象复制）</span>
                                </div>
                            ))}
                            {switchResult.skipped.map((item) => (
                                <div key={`sk-${item.objectId}`} className="flex flex-wrap items-center gap-1">
                                    <span>跳过：</span>
                                    <Typography.Text code>{shortId(item.objectId)}</Typography.Text>
                                    {renderVerificationTag(item.verification)}
                                    <span>· {reasonText(item.reason)}</span>
                                    {item.message ? <span>（{item.message}）</span> : null}
                                </div>
                            ))}
                        </div>
                    ) : null}

                    {displayItems.length > 0 ? (
                        <table className="w-full border-collapse text-left">
                            <thead>
                                <tr className="border-b text-muted-foreground">
                                    <th className="py-2 pr-2">对象 ID</th>
                                    <th className="py-2 pr-2">大小 / 资源数</th>
                                    <th className="py-2">状态 / 核验结果</th>
                                </tr>
                            </thead>
                            <tbody>
                                {displayItems.map((item) => {
                                    const v = verifyMap.get(item.objectId);
                                    return (
                                        <tr key={item.objectId} className="border-b last:border-b-0">
                                            <td className="py-2 pr-2">
                                                <Typography.Text code>{shortId(item.objectId)}</Typography.Text>
                                            </td>
                                            <td className="py-2 pr-2">
                                                {item.size} B / {item.resourceCount}
                                            </td>
                                            <td className="py-2">
                                                {!item.eligible ? (
                                                    <span>
                                                        <Tag>跳过：{reasonText(item.reason)}</Tag>
                                                        {item.message}
                                                    </span>
                                                ) : (
                                                    <span>
                                                        {verificationTag(v)}
                                                        {v?.detail ? <span className="ml-1 text-muted-foreground">{v.detail}</span> : null}
                                                    </span>
                                                )}
                                            </td>
                                        </tr>
                                    );
                                })}
                            </tbody>
                        </table>
                    ) : null}

                    {confirmOpen ? (
                        <div className="space-y-2 rounded border border-amber-500/40 bg-amber-500/5 p-3" role="alertdialog" aria-label="确认切换历史 S3 绑定">
                            <div className="font-medium">
                                确认切换 {submitIds.length} 项绑定至 {target?.storageLocationId}？
                            </div>
                            <div className="text-muted-foreground">
                                保留原有资源业务 ID，不复制、不覆盖、不删除对象。SHA-256 匹配 {shaIds.length} 项{confirmSizeOnly && sizeOnlyIds.length > 0 ? `；另含未验证内容的 size_only ${sizeOnlyIds.length} 项（已确认）` : ""}。
                            </div>
                            <div className="flex items-center gap-2">
                                <Button type="primary" loading={switching} onClick={() => void handleSwitch()}>
                                    确认切换
                                </Button>
                                <Button disabled={switching} onClick={() => setConfirmOpen(false)}>
                                    返回
                                </Button>
                            </div>
                        </div>
                    ) : null}
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-t px-6 py-3 text-xs">
                    <span>
                        可提交：SHA-256 匹配 {shaIds.length} 项{sizeOnlyIds.length > 0 ? ` · size_only ${sizeOnlyIds.length} 项（${confirmSizeOnly ? "已确认" : "未勾选不提交"}）` : ""}
                    </span>
                    <div className="flex items-center gap-2">
                        <Button disabled={switching} onClick={handleClose}>
                            取消
                        </Button>
                        <Button type="primary" loading={switching} disabled={!verifyPage || switching || needRescan || submitIds.length === 0} onClick={() => setConfirmOpen(true)}>
                            切换所选绑定（{submitIds.length}）
                        </Button>
                    </div>
                </div>
            </div>
        </AppModal>
    );
}
