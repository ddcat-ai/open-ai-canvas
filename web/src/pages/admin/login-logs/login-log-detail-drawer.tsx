import { Alert, Button, Skeleton } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";
import { AdminDrawer } from "@/pages/admin/ui/overlays";
import { AdminRecordFacts } from "../ui/record";
import { AdminStatusBadge } from "../components/admin-ui";
import { getAdminLoginLog, type LoginLog } from "@/services/api/login-logs";
import { loginEventLabels, loginLogDevice, loginMethodLabels, loginSourceLabels } from "./login-log-display";

export function LoginLogDetailDrawer({ id, onClose }: { id: string | null; onClose: () => void }) {
    const [detail, setDetail] = useState<LoginLog | null>(null);
    const [error, setError] = useState("");
    const [retry, setRetry] = useState(0);
    useEffect(() => {
        setDetail(null);
        setError("");
        if (!id) return;
        const controller = new AbortController();
        void getAdminLoginLog(id, controller.signal)
            .then(({ log }) => {
                if (!controller.signal.aborted) setDetail(log);
            })
            .catch((cause) => {
                if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "读取日志详情失败");
            });
        return () => controller.abort();
    }, [id, retry]);
    const device = detail ? loginLogDevice(detail.userAgent) : null;
    return (
        <AdminDrawer
            detail
            title={<div className="flex flex-wrap items-center gap-3">登录日志详情{detail && <AdminStatusBadge label={detail.result === "success" ? "成功" : "失败"} tone={detail.result === "success" ? "success" : "error"} />}</div>}
            open={Boolean(id)}
            onClose={onClose}
        >
            {error ? (
                <Alert
                    type="error"
                    showIcon
                    title="详情读取失败"
                    description={error}
                    action={
                        <Button size="small" onClick={() => setRetry((value) => value + 1)}>
                            重试
                        </Button>
                    }
                />
            ) : !detail ? (
                <Skeleton active />
            ) : (
                <div className="admin-record-layout">
                    <AdminRecordFacts
                        title="登录事件"
                        entries={[
                            ["时间", dayjs(detail.createdAt).format("YYYY-MM-DD HH:mm:ss.SSS Z")],
                            ["用户昵称", detail.displayName || "未关联用户"],
                            ["账号", detail.username || detail.account || "未识别"],
                            ["事件", loginEventLabels[detail.event]],
                            ["来源", loginSourceLabels[detail.source]],
                            ["登录方式", loginMethodLabels[detail.method]],
                        ]}
                    />
                    <div className="grid gap-6">
                        {detail.result === "failed" && (
                            <AdminRecordFacts
                                title="失败原因"
                                entries={[
                                    ["原因", detail.message || "未记录"],
                                    ["原因码", detail.reason || "未记录"],
                                ]}
                            />
                        )}
                        <AdminRecordFacts
                            title="设备与网络"
                            entries={[
                                ["IP", detail.ip || "未记录"],
                                ["浏览器", device?.browser],
                                ["操作系统", device?.os],
                                ["User-Agent", detail.userAgent || "未记录"],
                            ]}
                        />
                        <AdminRecordFacts
                            title="关联标识"
                            entries={[
                                ["用户 ID", detail.userId || "未关联用户"],
                                ["会话标识", detail.sessionRef || "未关联会话"],
                                ["日志 ID", detail.id],
                            ]}
                        />
                    </div>
                </div>
            )}
        </AdminDrawer>
    );
}
