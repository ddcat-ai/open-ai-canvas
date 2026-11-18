import { useEffect, useState } from "react";

const EVENT = "yingce:maintenance";
const PROBE_INTERVAL = 8000;

/** 服务端发布/重启期间的全屏兜底，避免用户继续操作或看到生硬的 5xx 报错。 */
export function MaintenanceOverlay() {
    const [visible, setVisible] = useState(false);

    useEffect(() => {
        const show = () => setVisible(true);
        window.addEventListener(EVENT, show);
        return () => window.removeEventListener(EVENT, show);
    }, []);

    useEffect(() => {
        if (!visible) return;
        let cancelled = false;
        let timer = 0;
        const probe = async () => {
            try {
                const response = await fetch("/api/health/ready", { cache: "no-store", credentials: "same-origin" });
                if (response.ok) {
                    const payload = await response.json().catch(() => null);
                    if (payload?.data?.ready && !cancelled) {
                        window.location.reload();
                        return;
                    }
                }
            } catch {
                // 维护期间网络失败属预期，下一次探测继续。
            }
            if (!cancelled) timer = window.setTimeout(probe, PROBE_INTERVAL);
        };
        timer = window.setTimeout(probe, PROBE_INTERVAL);
        return () => {
            cancelled = true;
            window.clearTimeout(timer);
        };
    }, [visible]);

    if (!visible) return null;
    return (
        <div
            role="alertdialog"
            aria-modal="true"
            aria-label="系统升级维护中"
            style={{ position: "fixed", inset: 0, zIndex: 2147483000, display: "grid", placeItems: "center", padding: 24, background: "rgba(24,22,20,.55)", backdropFilter: "blur(6px)" }}
        >
            <div style={{ width: "min(420px,100%)", padding: "36px 32px", borderRadius: 20, background: "#fff", textAlign: "center", boxShadow: "0 30px 80px -30px rgba(0,0,0,.45)" }}>
                <div aria-hidden="true" style={{ width: 48, height: 48, margin: "0 auto 18px", borderRadius: 14, background: "#1c1b1a", color: "#fff", display: "grid", placeItems: "center", fontSize: 20 }}>
                    升
                </div>
                <h2 style={{ margin: "0 0 10px", fontSize: 20 }}>系统升级维护中</h2>
                <p style={{ margin: 0, color: "#6f6a63", fontSize: 14, lineHeight: 1.8 }}>我们正在发布新版本，预计需要 10–20 分钟。页面会自动恢复，无需手动刷新。</p>
                <div style={{ marginTop: 22, height: 4, borderRadius: 999, background: "#eee7dd", overflow: "hidden" }}>
                    <div style={{ width: "38%", height: "100%", borderRadius: 999, background: "#c8552c", animation: "yingce-maint-slide 2.4s ease-in-out infinite" }} />
                </div>
                <style>{"@keyframes yingce-maint-slide{0%{transform:translateX(-100%)}100%{transform:translateX(320%)}}"}</style>
            </div>
        </div>
    );
}
