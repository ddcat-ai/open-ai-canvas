import { useQuery } from "@tanstack/react-query";
import { App, Button, Input } from "antd";
import { Check, CheckCircle2, ChevronDown, ChevronRight, Copy, Laptop, Lock, Pencil, RefreshCw, ShieldCheck, X, XCircle } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ClipboardEvent, type KeyboardEvent } from "react";

import { decideBridgePairing, previewBridgePairing } from "@/services/api/bridge";
import { useUserStore } from "@/stores/use-user-store";
import { formatShortFingerprint, getBridgeOsLabel, getBridgePairStatusMeta } from "./bridge-labels";

function cleanRawCode(raw: string): string {
    return raw
        .toUpperCase()
        .replace(/[^A-Z0-9]/g, "")
        .slice(0, 8);
}

function formatCode(clean: string): string {
    return clean.length > 4 ? `${clean.slice(0, 4)}-${clean.slice(4)}` : clean;
}

export function BridgePairPanel({ initialCode = "", onApproved, onDone, onClose, onOpenGuide }: { initialCode?: string; onApproved?: () => void; onDone?: () => void; onClose?: () => void; onOpenGuide?: () => void }) {
    const { message } = App.useApp();
    const user = useUserStore((state) => state.user);
    const normalizedInitial = cleanRawCode(initialCode);
    const [chars, setChars] = useState<string[]>(() => Array.from({ length: 8 }, (_, i) => normalizedInitial[i] || ""));
    const [queryCode, setQueryCode] = useState(normalizedInitial.length === 8 ? formatCode(normalizedInitial) : "");
    const [deviceName, setDeviceName] = useState("");
    const [showSecurity, setShowSecurity] = useState(false);
    const [submitting, setSubmitting] = useState<"approve" | "deny" | null>(null);
    const [doneState, setDoneState] = useState<"approved" | "denied" | null>(null);
    const slotRefs = useRef<Array<HTMLInputElement | null>>([]);

    const preview = useQuery({
        queryKey: ["bridge", "pairing-preview", queryCode],
        queryFn: ({ signal }) => previewBridgePairing(queryCode, signal),
        enabled: queryCode.length === 9,
        retry: false,
    });

    useEffect(() => {
        if (preview.data?.deviceName && !deviceName) {
            setDeviceName(preview.data.deviceName);
        }
    }, [preview.data?.deviceName, deviceName]);

    useEffect(() => {
        if (!normalizedInitial) {
            const timer = window.setTimeout(() => slotRefs.current[0]?.focus(), 60);
            return () => window.clearTimeout(timer);
        }
    }, [normalizedInitial]);

    const joinedCode = chars.join("");
    const origin = typeof window === "undefined" ? "" : window.location.origin;
    const hostLabel = useMemo(() => {
        try {
            return new URL(origin).host;
        } catch {
            return origin;
        }
    }, [origin]);
    const userDisplay = user?.displayName || user?.username || "当前账号";
    const userInitial = userDisplay.trim().slice(0, 1).toUpperCase() || "影";

    const triggerLookup = (raw8: string) => {
        const clean = cleanRawCode(raw8);
        if (clean.length !== 8) {
            message.warning("请输入完整的 8 位配对码");
            return;
        }
        setDoneState(null);
        setDeviceName("");
        setShowSecurity(false);
        setQueryCode(formatCode(clean));
    };

    const handleSlotChange = (index: number, raw: string) => {
        const clean = cleanRawCode(raw);
        if (!clean) {
            setChars((prev) => {
                const next = [...prev];
                next[index] = "";
                return next;
            });
            return;
        }
        if (clean.length > 1) {
            const next = [...chars];
            for (let i = 0; i < clean.length && index + i < 8; i++) {
                next[index + i] = clean[i];
            }
            setChars(next);
            const focusIdx = Math.min(7, index + clean.length);
            slotRefs.current[focusIdx]?.focus();
            if (next.join("").length === 8) {
                triggerLookup(next.join(""));
            }
            return;
        }
        const next = [...chars];
        next[index] = clean[0];
        setChars(next);
        if (index < 7) slotRefs.current[index + 1]?.focus();
        if (next.every(Boolean)) {
            triggerLookup(next.join(""));
        }
    };

    const handleSlotKeyDown = (index: number, event: KeyboardEvent<HTMLInputElement>) => {
        if (event.key === "Backspace" && !chars[index] && index > 0) {
            event.preventDefault();
            slotRefs.current[index - 1]?.focus();
            setChars((prev) => {
                const next = [...prev];
                next[index - 1] = "";
                return next;
            });
        } else if (event.key === "ArrowLeft" && index > 0) {
            slotRefs.current[index - 1]?.focus();
        } else if (event.key === "ArrowRight" && index < 7) {
            slotRefs.current[index + 1]?.focus();
        } else if (event.key === "Enter" && joinedCode.length === 8) {
            triggerLookup(joinedCode);
        }
    };

    const handlePaste = (event: ClipboardEvent<HTMLInputElement>) => {
        event.preventDefault();
        const pasted = cleanRawCode(event.clipboardData.getData("text"));
        if (!pasted) return;
        const next = Array.from({ length: 8 }, (_, i) => pasted[i] || "");
        setChars(next);
        const focusIdx = Math.min(7, pasted.length);
        slotRefs.current[focusIdx]?.focus();
        if (pasted.length === 8) {
            triggerLookup(pasted);
        }
    };

    const handleResetCode = () => {
        setQueryCode("");
        setDeviceName("");
        setDoneState(null);
        setShowSecurity(false);
        setChars(Array.from({ length: 8 }, () => ""));
        window.setTimeout(() => slotRefs.current[0]?.focus(), 40);
    };

    const handleCopyFingerprint = () => {
        if (!preview.data?.keyThumbprint) return;
        void navigator.clipboard
            ?.writeText(preview.data.keyThumbprint)
            .then(() => message.success("已复制完整安全指纹"))
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    const handleDecide = async (decision: "approve" | "deny") => {
        if (!preview.data) return;
        setSubmitting(decision);
        try {
            await decideBridgePairing({
                userCode: preview.data.userCode,
                decision,
                deviceName: decision === "approve" ? deviceName.trim() || preview.data.deviceName : undefined,
            });
            setDoneState(decision === "approve" ? "approved" : "denied");
            if (decision === "approve") {
                onApproved?.();
                message.success("设备绑定成功，正在自动上线");
            } else {
                message.success("已拒绝本次配对请求");
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败，请重试");
        } finally {
            setSubmitting(null);
        }
    };

    const isConfirmView = Boolean(preview.data?.userCode) && !doneState;
    const osMeta = preview.data ? getBridgeOsLabel(preview.data.platform, preview.data.arch) : null;
    const statusMeta = preview.data ? getBridgePairStatusMeta(preview.data.status) : null;
    const finalDeviceName = deviceName.trim() || preview.data?.deviceName || "这台电脑";

    return (
        <div className="bp-shell">
            {/* 弹窗顶栏 */}
            <header className="bp-header">
                <div className="bp-header-main">
                    <span className={`bp-header-icon ${doneState === "approved" ? "is-ok" : doneState === "denied" ? "is-muted" : ""}`} aria-hidden="true">
                        {doneState === "approved" ? <CheckCircle2 className="size-[18px]" /> : doneState === "denied" ? <XCircle className="size-[18px]" /> : <Laptop className="size-[18px]" />}
                    </span>
                    <div className="min-w-0">
                        <h2 className="bp-title">{doneState === "approved" ? "电脑已绑定成功" : doneState === "denied" ? "已拒绝配对请求" : "绑定本地电脑"}</h2>
                        <p className="bp-subtitle">{doneState ? "你可以随时回到「本地连接」管理已绑定的电脑。" : isConfirmView ? "请确认这台电脑是你本人发起的绑定请求" : "输入桌面客户端或命令行显示的 8 位配对码"}</p>
                    </div>
                </div>
                {onClose ? (
                    <button type="button" className="bp-close-btn" onClick={onClose} aria-label="关闭弹窗">
                        <X className="size-4" />
                    </button>
                ) : null}
            </header>

            {/* 主体内容 */}
            <div className="bp-body">
                {doneState ? (
                    <div className="bp-done">
                        <div className={`bp-done-badge ${doneState === "approved" ? "is-ok" : "is-muted"}`} aria-hidden="true">
                            {doneState === "approved" ? <Check className="size-7" strokeWidth={2.5} /> : <X className="size-7" strokeWidth={2.2} />}
                        </div>
                        <div className="bp-done-title">{doneState === "approved" ? `「${finalDeviceName}」正在连接` : "已拦截本次连接请求"}</div>
                        <p className="bp-done-desc">
                            {doneState === "approved" ? "加密通道建立完成后，设备会在数秒内显示为「在线」。你可以在桌面客户端中继续配置工作目录、剪映草稿箱或本地知识库。" : "此配对码已失效。若误点拒绝，请在电脑客户端重新发起配对。"}
                        </p>
                    </div>
                ) : isConfirmView && preview.data && osMeta && statusMeta ? (
                    <>
                        {/* 设备 <-> 账号可视化连接卡 */}
                        <div className="bp-bridge-card">
                            <div className="bp-endpoint">
                                <span className="bp-endpoint-icon is-device" aria-hidden="true">
                                    <Laptop className="size-4" />
                                </span>
                                <div className="min-w-0">
                                    <div className="bp-endpoint-name" title={finalDeviceName}>
                                        {finalDeviceName}
                                    </div>
                                    <div className="bp-endpoint-sub">{osMeta.full}</div>
                                </div>
                            </div>

                            <div className="bp-link-mid" aria-hidden="true">
                                <span className="bp-link-line" />
                                <span className="bp-link-dot">
                                    <Lock className="size-3" />
                                </span>
                                <span className="bp-link-line" />
                            </div>

                            <div className="bp-endpoint is-right">
                                <span className="bp-avatar" aria-hidden="true">
                                    {userInitial}
                                </span>
                                <div className="min-w-0">
                                    <div className="bp-endpoint-name" title={userDisplay}>
                                        {userDisplay}
                                    </div>
                                    <div className="bp-endpoint-sub">{hostLabel}</div>
                                </div>
                            </div>
                        </div>

                        {/* 状态与配对码元信息（配对码只出现一次） */}
                        <div className="bp-meta-bar">
                            <div className="flex flex-wrap items-center gap-2">
                                <span className={`bridge-chip ${statusMeta.toneClass}`}>{statusMeta.label}</span>
                                <span className="bp-meta-text">客户端 v{preview.data.clientVersion}</span>
                            </div>
                            <button type="button" className="bp-code-reset" onClick={handleResetCode} title="更换配对码">
                                <span className="font-mono">{preview.data.userCode}</span>
                                <span className="bp-meta-sep">·</span>
                                <span>更换</span>
                            </button>
                        </div>

                        {/* 备注名称 */}
                        <label className="bp-field">
                            <span className="bp-field-label">给这台电脑起个好认的名字</span>
                            <Input value={deviceName} onChange={(e) => setDeviceName(e.target.value)} maxLength={120} prefix={<Pencil className="size-3.5 text-muted-foreground" />} placeholder="例如：剪映工作站、办公室 4090 主机" />
                        </label>

                        {/* 简洁权限边界清单 */}
                        <div className="bp-perm-card">
                            <div className="bp-perm-row">
                                <span className="bp-perm-icon is-ok" aria-hidden="true">
                                    <Check className="size-3" strokeWidth={2.6} />
                                </span>
                                <span>仅建立加密连接，并同步系统配置与可用软件版本</span>
                            </div>
                            <div className="bp-perm-row">
                                <span className="bp-perm-icon is-lock" aria-hidden="true">
                                    <ShieldCheck className="size-3" />
                                </span>
                                <span>默认关闭命令行、文件写入与本地工具，需稍后在桌面客户端手动开启</span>
                            </div>
                        </div>

                        {/* 折叠式安全校验信息 */}
                        <div className="bp-sec-wrap">
                            <button type="button" className="bp-sec-toggle" aria-expanded={showSecurity} onClick={() => setShowSecurity((v) => !v)}>
                                {showSecurity ? <ChevronDown className="size-3.5" aria-hidden="true" /> : <ChevronRight className="size-3.5" aria-hidden="true" />}
                                <span>安全校验信息（防钓鱼）</span>
                                {!showSecurity ? <span className="bp-sec-hint font-mono">{formatShortFingerprint(preview.data.keyThumbprint)}</span> : null}
                            </button>
                            {showSecurity ? (
                                <div className="bp-sec-grid">
                                    <span className="bp-sec-k">当前服务地址</span>
                                    <span className="bp-sec-v font-mono">{origin}</span>
                                    <span className="bp-sec-k">绑定账号</span>
                                    <span className="bp-sec-v">{user ? `${userDisplay} (@${user.username})` : "未登录"}</span>
                                    <span className="bp-sec-k">设备安全指纹</span>
                                    <span className="bp-sec-v flex items-center gap-1.5">
                                        <span className="font-mono break-all">{preview.data.keyThumbprint}</span>
                                        <button type="button" className="bp-copy-inline" onClick={handleCopyFingerprint} aria-label="复制设备安全指纹">
                                            <Copy className="size-3.5" />
                                        </button>
                                    </span>
                                </div>
                            ) : null}
                        </div>
                    </>
                ) : (
                    /* 8 位分段配对码输入视图 */
                    <div className="bp-entry">
                        <div className="bp-otp-row" role="group" aria-label="8 位配对码">
                            <div className="bp-otp-group">
                                {[0, 1, 2, 3].map((i) => (
                                    <input
                                        key={i}
                                        ref={(el) => {
                                            slotRefs.current[i] = el;
                                        }}
                                        value={chars[i]}
                                        onChange={(e) => handleSlotChange(i, e.target.value)}
                                        onKeyDown={(e) => handleSlotKeyDown(i, e)}
                                        onPaste={handlePaste}
                                        inputMode="text"
                                        autoComplete="one-time-code"
                                        aria-label={`配对码第 ${i + 1} 位`}
                                        className={`bp-otp-slot ${chars[i] ? "is-filled" : ""}`}
                                    />
                                ))}
                            </div>
                            <span className="bp-otp-dash" aria-hidden="true">
                                —
                            </span>
                            <div className="bp-otp-group">
                                {[4, 5, 6, 7].map((i) => (
                                    <input
                                        key={i}
                                        ref={(el) => {
                                            slotRefs.current[i] = el;
                                        }}
                                        value={chars[i]}
                                        onChange={(e) => handleSlotChange(i, e.target.value)}
                                        onKeyDown={(e) => handleSlotKeyDown(i, e)}
                                        onPaste={handlePaste}
                                        inputMode="text"
                                        autoComplete="off"
                                        aria-label={`配对码第 ${i + 1} 位`}
                                        className={`bp-otp-slot ${chars[i] ? "is-filled" : ""}`}
                                    />
                                ))}
                            </div>
                        </div>

                        <p className="bp-entry-hint">支持直接粘贴完整配对码，输满 8 位自动识别</p>

                        {preview.isFetching ? (
                            <div className="bp-status-note">
                                <RefreshCw className="size-3.5 animate-spin" aria-hidden="true" />
                                <span>正在核对配对码…</span>
                            </div>
                        ) : null}

                        {preview.data && !preview.data.userCode && !preview.isFetching ? (
                            <div className="bp-error-note" role="alert">
                                <XCircle className="size-4 shrink-0" aria-hidden="true" />
                                <span>未读取到有效的配对信息，请检查配对码后重试</span>
                            </div>
                        ) : null}

                        {preview.isError ? (
                            <div className="bp-error-note" role="alert">
                                <XCircle className="size-4 shrink-0" aria-hidden="true" />
                                <span>{preview.error instanceof Error ? preview.error.message : "未能找到该配对请求，请确认客户端已启动且配对码未过期"}</span>
                            </div>
                        ) : null}
                    </div>
                )}
            </div>

            {/* 底部操作区 */}
            <footer className="bp-footer">
                {doneState ? (
                    <Button type="primary" block onClick={onDone || onClose}>
                        {doneState === "approved" ? "完成并查看设备" : "关闭"}
                    </Button>
                ) : isConfirmView && preview.data ? (
                    <>
                        <Button disabled={preview.data.status !== "pending" || submitting !== null} loading={submitting === "deny"} onClick={() => void handleDecide("deny")}>
                            拒绝
                        </Button>
                        <Button type="primary" className="bp-primary-grow" disabled={preview.data.status !== "pending" || submitting !== null} loading={submitting === "approve"} onClick={() => void handleDecide("approve")}>
                            {preview.data.status === "pending" ? "确认绑定这台电脑" : `当前状态：${statusMeta?.label || "不可用"}`}
                        </Button>
                    </>
                ) : (
                    <>
                        {onOpenGuide ? (
                            <button type="button" className="bp-text-link" onClick={onOpenGuide}>
                                还没装客户端？查看指南
                            </button>
                        ) : (
                            <span />
                        )}
                        <Button type="primary" disabled={joinedCode.length !== 8} loading={preview.isFetching} onClick={() => triggerLookup(joinedCode)}>
                            下一步
                        </Button>
                    </>
                )}
            </footer>
        </div>
    );
}
