import { App, Button, Form, Input, InputNumber, Skeleton } from "antd";
import { Clock3, CloudUpload, Database, Download, KeyRound, RefreshCw, Save, ShieldCheck, Square, Wifi } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useBlocker } from "react-router";
import { saveAs } from "file-saver";
import { Switch } from "@/pages/admin/ui/controls";
import { Select } from "@/components/ui/base/select";
import { getS3PresetHints, S3_PRESET_OPTIONS, type OSSProvider, type S3Preset } from "@/lib/oss-settings";
import { AdminPageFrame } from "../components/admin-shell";
import { AdminStatusBadge, AdminTableEmpty, SettingsSectionCard } from "../components/admin-ui";
import { accessKeyIdLabel, accessKeySecretLabel, storageProviderLabel } from "./storage-settings-model";
import {
    cancelDatabaseBackup,
    databaseBackupDownloadURL,
    downloadDatabaseBackupKey,
    generateDatabaseBackupKey,
    getDatabaseBackupSettings,
    listDatabaseBackups,
    startDatabaseBackup,
    testDatabaseBackupStorage,
    updateDatabaseBackupSettings,
    type DatabaseBackupDraft,
    type DatabaseBackupRecord,
    type DatabaseBackupSettings,
    type DatabaseBackupStatus,
} from "@/services/api/database-backup";
import "./database-backup-settings-page.css";

const statusLabels: Record<DatabaseBackupStatus, string> = { queued: "排队中", exporting: "正在导出", uploading: "正在上传", succeeded: "备份完成", failed: "备份失败", cancelled: "已取消", interrupted: "已中断" };
const providers: OSSProvider[] = ["aliyun", "tencent", "qiniu", "volcengine", "s3"];
const weekdays = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];
const active = (record: DatabaseBackupRecord) => ["queued", "exporting", "uploading"].includes(record.status);
const draftFrom = (data: DatabaseBackupSettings): DatabaseBackupDraft => ({
    ...data.setting,
    schedule: { ...data.setting.schedule },
    storage: { ...data.setting.storage, independent: { ...data.setting.storage.independent, accessKeySecret: "", sessionToken: "" } },
});
const dateText = (value?: string | null) => (value ? new Date(value).toLocaleString() : "—");
const sizeText = (value: number) => (value >= 1024 * 1024 ? `${(value / 1024 / 1024).toFixed(1)} MiB` : `${Math.ceil(value / 1024)} KiB`);

function storageError(draft: DatabaseBackupDraft, configured?: DatabaseBackupSettings) {
    if (draft.storage.mode === "local") return draft.localKeepCount < 1 ? "仅本地存储至少保留 1 份备份。" : "";
    if (draft.storage.mode !== "independent") return "";
    const value = draft.storage.independent;
    if (!value.bucket.trim()) return "请填写独立存储 Bucket。";
    if (!value.accessKeyId.trim()) return `请填写 ${accessKeyIdLabel(value.provider)}。`;
    if (!value.accessKeySecret?.trim() && !(configured?.setting.storage.independent.provider === value.provider && configured.setting.storage.independent.hasAccessKeySecret)) return `请填写 ${accessKeySecretLabel(value.provider)}。`;
    if (!value.endpoint.trim() && !["tencent", "volcengine"].includes(value.provider)) return "请填写独立存储 Endpoint。";
    if (["tencent", "volcengine"].includes(value.provider) && !value.region.trim() && !value.endpoint.trim()) return "请填写 Region 或 Endpoint。";
    return "";
}

export default function DatabaseBackupSettingsPage() {
    const { message, modal } = App.useApp();
    const [data, setData] = useState<DatabaseBackupSettings | null>(null);
    const [draft, setDraft] = useState<DatabaseBackupDraft | null>(null);
    const [items, setItems] = useState<DatabaseBackupRecord[]>([]);
    const [loading, setLoading] = useState(true);
    const [busy, setBusy] = useState("");
    const [error, setError] = useState("");
    const [historyError, setHistoryError] = useState("");
    const [testResult, setTestResult] = useState("");
    const [refreshVersion, setRefreshVersion] = useState(0);
    const mounted = useRef(false);
    const actionRef = useRef(false);
    const readController = useRef<AbortController | null>(null);
    const listRequest = useRef<Promise<void> | null>(null);
    const listController = useRef<AbortController | null>(null);
    const [form] = Form.useForm<DatabaseBackupDraft>();
    const dirty = Boolean(data && draft && JSON.stringify(draft) !== JSON.stringify(draftFrom(data)));
    const blocker = useBlocker(dirty || Boolean(busy));
    const confirmOpen = useRef(false);
    const hasActive = items.some(active);

    const refreshHistory = useCallback(() => {
        if (actionRef.current) return Promise.resolve();
        if (listRequest.current) return listRequest.current;
        const controller = new AbortController();
        listController.current = controller;
        const pending = listDatabaseBackups(controller.signal)
            .then((result) => {
                if (controller.signal.aborted || !mounted.current) return;
                setItems(result.items);
                setData((current) => (current ? { ...current, nextRunAt: result.nextRunAt } : current));
                setHistoryError("");
            })
            .catch((cause) => {
                if (!controller.signal.aborted && mounted.current) setHistoryError(cause instanceof Error ? cause.message : "读取备份记录失败");
            })
            .finally(() => {
                if (listRequest.current === pending) listRequest.current = null;
            });
        listRequest.current = pending;
        return pending;
    }, []);

    const load = useCallback(async () => {
        readController.current?.abort();
        const controller = new AbortController();
        readController.current = controller;
        setLoading(true);
        setError("");
        try {
            const result = await getDatabaseBackupSettings(controller.signal);
            if (controller.signal.aborted || !mounted.current) return;
            setData(result);
            setDraft(draftFrom(result));
            form.setFieldsValue(draftFrom(result));
            form.setFields([]);
            setTestResult("");
            await refreshHistory();
        } catch (cause) {
            if (!controller.signal.aborted && mounted.current) setError(cause instanceof Error ? cause.message : "读取数据库备份配置失败");
        } finally {
            if (!controller.signal.aborted && mounted.current) setLoading(false);
        }
    }, [form, refreshHistory]);

    useEffect(() => {
        mounted.current = true;
        void load();
        return () => {
            mounted.current = false;
            readController.current?.abort();
            listController.current?.abort();
        };
    }, [load]);

    useEffect(() => {
        if (!hasActive) return;
        let stopped = false;
        let timer: ReturnType<typeof setTimeout>;
        const poll = async () => {
            await refreshHistory();
            if (!stopped) timer = setTimeout(() => void poll(), 5000);
        };
        timer = setTimeout(() => void poll(), 3000);
        return () => {
            stopped = true;
            clearTimeout(timer);
            listController.current?.abort();
        };
    }, [hasActive, refreshHistory, refreshVersion]);

    useEffect(() => {
        const handler = (event: BeforeUnloadEvent) => {
            if (dirty || busy) event.preventDefault();
        };
        window.addEventListener("beforeunload", handler);
        return () => window.removeEventListener("beforeunload", handler);
    }, [dirty, busy]);

    useEffect(() => {
        if (blocker.state !== "blocked" || confirmOpen.current) return;
        confirmOpen.current = true;
        modal.confirm({
            title: busy ? "操作仍在进行，离开此页面？" : "放弃未保存的备份配置？",
            content: busy ? "离开页面不会取消已经受理的备份任务。" : "未保存的配置将丢失，已保存的计划继续生效。",
            okText: "离开页面",
            cancelText: "继续操作",
            onOk: () => {
                confirmOpen.current = false;
                blocker.proceed();
            },
            onCancel: () => {
                confirmOpen.current = false;
                blocker.reset();
            },
        });
    }, [blocker, busy, modal]);

    const run = async (name: string, action: () => Promise<void>) => {
        if (actionRef.current) return;
        actionRef.current = true;
        listController.current?.abort();
        setBusy(name);
        setError("");
        try {
            await listRequest.current;
            await action();
        } catch (cause) {
            if (mounted.current) setError(cause instanceof Error ? cause.message : "操作失败，请重试");
        } finally {
            actionRef.current = false;
            if (mounted.current) {
                setBusy("");
                if (name === "start" || name.startsWith("cancel:")) void refreshHistory();
            }
        }
    };

    const refresh = () => {
        if (busy) return;
        if (!dirty) {
            void load();
            return;
        }
        modal.confirm({ title: "放弃调整并重新读取？", content: "当前草稿将被服务端已保存配置替换。", okText: "放弃并刷新", cancelText: "继续编辑", onOk: () => load() });
    };

    const save = async () => {
        if (!data || !draft || busy) return;
        try {
            await form.validateFields();
        } catch {
            return;
        }
        const value = { ...draft, schedule: { ...draft.schedule, timezone: draft.schedule.timezone.trim() }, storage: { ...draft.storage, independent: { ...draft.storage.independent } } };
        if (value.enabled && (!data.key.configured || !data.key.exported)) {
            setError("请先生成并下载恢复密钥，再启用自动备份。");
            return;
        }
        if (value.enabled && !data.capability.available) {
            setError(data.capability.message || "当前数据库暂不支持备份。");
            return;
        }
        if (storageError(value, data)) {
            setError(storageError(value, data));
            return;
        }
        await run("save", async () => {
            const saved = await updateDatabaseBackupSettings(value);
            if (!mounted.current) return;
            setData(saved);
            setDraft(draftFrom(saved));
            form.setFieldsValue(draftFrom(saved));
            message.success("数据库备份配置已保存");
        });
    };

    const generateKey = () =>
        run("key", async () => {
            const result = await generateDatabaseBackupKey();
            if (!mounted.current) return;
            setData((current) => (current ? { ...current, key: result.key } : current));
            message.success("恢复密钥已生成，请下载并单独保存");
        });
    const downloadKey = () =>
        run("key-download", async () => {
            const blob = await downloadDatabaseBackupKey();
            if (!mounted.current) return;
            if (!blob.size) throw new Error("恢复密钥文件为空，请重新下载");
            saveAs(blob, "yingce-database-backup-recovery-key.txt");
            const controller = new AbortController();
            readController.current = controller;
            const current = await getDatabaseBackupSettings(controller.signal);
            if (mounted.current) {
                setData((saved) => (saved ? { ...saved, key: current.key } : saved));
                message.success("已发起密钥下载，请确认文件已保存");
            }
        });
    const backupNow = () =>
        run("start", async () => {
            const result = await startDatabaseBackup();
            if (mounted.current) {
                setItems((current) => [result.backup, ...current.filter((item) => item.id !== result.backup.id)].slice(0, 30));
                message.success("备份任务已创建");
            }
        });
    const cancel = (record: DatabaseBackupRecord) =>
        run(`cancel:${record.id}`, async () => {
            const result = await cancelDatabaseBackup(record.id);
            if (mounted.current) {
                setItems((current) => current.map((item) => (item.id === record.id ? result.backup : item)));
                if (active(result.backup)) {
                    message.success("取消请求已提交，任务结束后会更新状态");
                } else if (result.backup.status === "cancelled") {
                    message.success("备份已取消");
                } else {
                    message.info(`备份任务已结束（${statusLabels[result.backup.status]}）`);
                }
            }
        });
    const testStorage = () => {
        if (!draft || !data) return;
        const invalid = storageError(draft, data);
        if (invalid) {
            setError(invalid);
            return;
        }
        void run("test", async () => {
            setTestResult("");
            const result = await testDatabaseBackupStorage(draft.storage);
            if (!result.ok) throw new Error("存储连接测试未通过");
            if (mounted.current) setTestResult("当前配置连接测试通过；如有修改，请保存配置。");
        });
    };

    const page = (content: ReactNode) => (
        <AdminPageFrame title="数据库备份" description="定时保存加密数据库备份，按保留份数清理历史副本。" scroll>
            {content}
        </AdminPageFrame>
    );
    if (loading && !data) return page(<Skeleton active paragraph={{ rows: 8 }} />);
    if (!data || !draft)
        return page(
            <div className="admin-db-backup-error" role="alert">
                {error || "无法读取备份配置"}
                <Button onClick={() => void load()} icon={<RefreshCw className="size-4" />}>
                    重新读取
                </Button>
            </div>,
        );
    const independent = draft.storage.independent;
    const secretSaved = data.setting.storage.independent.provider === independent.provider && data.setting.storage.independent.hasAccessKeySecret;
    const canStart = data.capability.available && data.key.configured && data.key.exported && !dirty && !hasActive && !busy && !loading && !storageError(draftFrom(data), data);
    const startHint = dirty ? "请先保存配置后再立即备份。" : !data.key.exported ? "先生成并下载恢复密钥，才能开始备份。" : hasActive ? "已有备份任务正在执行。" : !data.capability.available ? data.capability.message : storageError(draftFrom(data), data);
    const s3Hints = getS3PresetHints(independent.s3Preset);
    const updateDraft = () => {
        setDraft(form.getFieldsValue(true));
        setTestResult("");
        setError("");
    };

    return page(
        <div className="admin-settings-stack admin-db-backup">
            <div className="admin-db-backup-toolbar">
                <div>
                    <AdminStatusBadge label={data.setting.enabled ? "自动备份已开启" : "自动备份已关闭"} tone={data.setting.enabled ? "success" : "neutral"} />
                    <span>
                        {data.capability.databaseType} · 下次计划：{dateText(data.nextRunAt)}
                    </span>
                </div>
                <div className="admin-db-backup-actions">
                    <Button icon={<RefreshCw className="size-4" />} disabled={Boolean(busy)} loading={loading} onClick={refresh}>
                        重新读取
                    </Button>
                    <Button type="primary" icon={<Save className="size-4" />} disabled={!dirty || loading || Boolean(busy)} loading={busy === "save"} onClick={() => void save()}>
                        保存配置
                    </Button>
                </div>
            </div>
            {error ? (
                <div className="admin-db-backup-error" role="alert">
                    {error}
                </div>
            ) : null}
            {!data.capability.available ? (
                <div className="admin-db-backup-note" role="status">
                    {data.capability.message || "当前数据库环境不支持执行备份，可先保存配置。"}
                </div>
            ) : null}
            <SettingsSectionCard
                icon={<KeyRound className="size-4" />}
                title="恢复密钥"
                description="备份采用 age 加密。恢复密钥用于离线解密，请与备份文件分开保管。"
                status={<AdminStatusBadge label={!data.key.configured ? "待生成" : data.key.exported ? "已导出" : "待下载"} tone={data.key.exported ? "success" : "warning"} />}
            >
                <div className="admin-db-backup-section">
                    <p>备份包含数据库以及当前实例已有的 .settings-key。媒体文件需单独备份。</p>
                    <p className="admin-db-backup-note">单份备份最大 4 GiB；大型数据库请使用专用备份工具。</p>
                    {data.key.configured ? (
                        <p className="admin-db-backup-fingerprint">
                            密钥指纹 <code>{data.key.fingerprint}</code>
                        </p>
                    ) : null}
                    <div className="admin-db-backup-actions">
                        <Button icon={<KeyRound className="size-4" />} disabled={data.key.configured || Boolean(busy) || loading} loading={busy === "key"} onClick={() => void generateKey()}>
                            生成恢复密钥
                        </Button>
                        <Button icon={<Download className="size-4" />} disabled={!data.key.configured || Boolean(busy) || loading} loading={busy === "key-download"} onClick={() => void downloadKey()}>
                            下载恢复密钥
                        </Button>
                    </div>
                </div>
            </SettingsSectionCard>
            <Form form={form} layout="vertical" requiredMark={false} disabled={Boolean(busy) || loading} initialValues={draft} onValuesChange={updateDraft} className="admin-db-backup-form">
                <SettingsSectionCard icon={<Clock3 className="size-4" />} title="备份计划" description="按所选时区执行，建议安排在业务访问较少的时间。">
                    <div className="admin-db-backup-section">
                        <Form.Item name="enabled" valuePropName="checked" label="启用自动备份">
                            <Switch aria-label="启用自动备份" />
                        </Form.Item>
                        <div className="admin-db-backup-grid">
                            <Form.Item name={["schedule", "kind"]} label="执行频率">
                                <Select
                                    options={[
                                        { value: "daily", label: "每天" },
                                        { value: "weekly", label: "每周" },
                                        { value: "interval", label: "间隔小时" },
                                    ]}
                                    ariaLabel="备份执行频率"
                                />
                            </Form.Item>
                            {draft.schedule.kind === "weekly" ? (
                                <Form.Item name={["schedule", "weekday"]} label="星期">
                                    <Select options={weekdays.map((label, value) => ({ label, value }))} ariaLabel="备份星期" />
                                </Form.Item>
                            ) : null}
                            {draft.schedule.kind !== "interval" ? (
                                <Form.Item
                                    name={["schedule", "time"]}
                                    label="执行时间"
                                    rules={[
                                        { required: true, message: "请选择执行时间" },
                                        { pattern: /^([01]\d|2[0-3]):[0-5]\d$/, message: "时间格式为 HH:mm" },
                                    ]}
                                >
                                    <Input type="time" aria-label="备份执行时间" />
                                </Form.Item>
                            ) : (
                                <Form.Item name={["schedule", "intervalHours"]} label="间隔小时" rules={[{ required: true, type: "number", min: 1, max: 720, message: "间隔为 1–720 小时" }]}>
                                    <InputNumber min={1} max={720} precision={0} suffix="小时" />
                                </Form.Item>
                            )}
                            <Form.Item name={["schedule", "timezone"]} label="时区" rules={[{ required: true, whitespace: true, message: "请输入时区" }]} extra="使用 IANA 时区名称，例如 Asia/Shanghai 或 UTC。">
                                <Input placeholder="Asia/Shanghai" />
                            </Form.Item>
                        </div>
                    </div>
                </SettingsSectionCard>
                <SettingsSectionCard icon={<CloudUpload className="size-4" />} title="备份存储" description="可使用服务器本地磁盘、当前平台对象存储，或专用于备份的独立存储。">
                    <div className="admin-db-backup-section">
                        <Form.Item name={["storage", "mode"]} label="存储方式">
                            <Select
                                ariaLabel="备份存储方式"
                                options={[
                                    { value: "local", label: "仅服务器本地" },
                                    { value: "platform", label: "使用现有平台存储" },
                                    { value: "independent", label: "独立对象存储" },
                                ]}
                            />
                        </Form.Item>
                        {draft.storage.mode === "platform" ? <p className="admin-db-backup-note">复用“存储服务”中已保存的平台对象存储配置，不使用用户个人存储。</p> : null}
                        {draft.storage.mode === "independent" ? (
                            <>
                                <div className="admin-db-backup-grid">
                                    <Form.Item name={["storage", "independent", "provider"]} label="存储厂商">
                                        <Select<OSSProvider>
                                            ariaLabel="备份存储厂商"
                                            options={providers.map((value) => ({ value, label: storageProviderLabel(value) }))}
                                            onChange={() => {
                                                form.setFieldValue(["storage", "independent", "accessKeySecret"], "");
                                                form.setFieldValue(["storage", "independent", "sessionToken"], "");
                                                updateDraft();
                                            }}
                                        />
                                    </Form.Item>
                                    {independent.provider === "s3" ? (
                                        <Form.Item name={["storage", "independent", "s3Preset"]} label="S3 预设">
                                            <Select<S3Preset> ariaLabel="备份 S3 预设" options={S3_PRESET_OPTIONS} />
                                        </Form.Item>
                                    ) : null}
                                    <Form.Item name={["storage", "independent", "region"]} label="Region">
                                        <Input placeholder={independent.provider === "s3" ? s3Hints.region : "存储桶所在区域"} />
                                    </Form.Item>
                                    <Form.Item name={["storage", "independent", "endpoint"]} label="Endpoint" extra={independent.provider === "s3" ? s3Hints.help : "填写存储服务地址；腾讯云与火山引擎可由 Region 生成。"}>
                                        <Input placeholder={independent.provider === "s3" ? s3Hints.endpoint : "https://"} />
                                    </Form.Item>
                                    <Form.Item name={["storage", "independent", "bucket"]} label="Bucket">
                                        <Input placeholder="备份存储桶" />
                                    </Form.Item>
                                    <Form.Item name={["storage", "independent", "pathPrefix"]} label="路径前缀">
                                        <Input placeholder="database-backups" />
                                    </Form.Item>
                                    <Form.Item name={["storage", "independent", "accessKeyId"]} label={accessKeyIdLabel(independent.provider)}>
                                        <Input autoComplete="off" />
                                    </Form.Item>
                                    <Form.Item name={["storage", "independent", "accessKeySecret"]} label={accessKeySecretLabel(independent.provider)} extra={secretSaved ? "已配置；留空保留原密钥。" : "仅在服务端加密保存。"}>
                                        <Input.Password autoComplete="new-password" placeholder={secretSaved ? "留空保留原密钥" : "输入访问密钥"} />
                                    </Form.Item>
                                    {independent.provider === "s3" ? (
                                        <Form.Item name={["storage", "independent", "sessionToken"]} label="Session Token（可选）" extra={independent.hasSessionToken ? "已配置；留空保留原 Token。" : "仅使用临时访问凭据时填写。"}>
                                            <Input.Password autoComplete="new-password" />
                                        </Form.Item>
                                    ) : null}
                                    {independent.provider === "s3" ? (
                                        <Form.Item name={["storage", "independent", "pathStyle"]} label="路径式访问" valuePropName="checked">
                                            <Switch aria-label="备份存储使用路径式访问" />
                                        </Form.Item>
                                    ) : null}
                                </div>
                            </>
                        ) : null}
                        {draft.storage.mode !== "local" ? (
                            <div className="admin-db-backup-actions">
                                <Button icon={<Wifi className="size-4" />} loading={busy === "test"} disabled={Boolean(busy) || loading} onClick={testStorage}>
                                    测试存储连接
                                </Button>
                                {testResult ? <span role="status">{testResult}</span> : null}
                            </div>
                        ) : null}
                    </div>
                </SettingsSectionCard>
                <SettingsSectionCard icon={<ShieldCheck className="size-4" />} title="保留与运行限制" description="限制导出与传输速度，避免多个备份同时执行；实际 CPU 和数据库负载仍取决于数据规模与数据库环境。">
                    <div className="admin-db-backup-section admin-db-backup-grid">
                        <Form.Item
                            name="localKeepCount"
                            label="本地保留份数"
                            rules={[{ required: true, type: "number", min: draft.storage.mode === "local" ? 1 : 0, max: 100, message: draft.storage.mode === "local" ? "仅本地模式保留 1–100 份" : "保留 0–100 份" }]}
                            extra="默认 3 份；使用远端存储时可设为 0。"
                        >
                            <InputNumber min={draft.storage.mode === "local" ? 1 : 0} max={100} precision={0} suffix="份" />
                        </Form.Item>
                        <Form.Item name="remoteKeepCount" label="远端保留份数" rules={[{ required: true, type: "number", min: 1, max: 100, message: "远端保留 1–100 份" }]} extra="默认 7 份，仅对象存储模式生效。">
                            <InputNumber min={1} max={100} precision={0} disabled={draft.storage.mode === "local" || Boolean(busy) || loading} suffix="份" />
                        </Form.Item>
                        <Form.Item name="maxRateMiB" label="速度上限" rules={[{ required: true, type: "number", min: 1, max: 100, message: "速度为 1–100 MiB/s" }]} extra="默认 5 MiB/s；限制 I/O 速度，不是 CPU 使用率上限。">
                            <InputNumber min={1} max={100} precision={0} suffix="MiB/s" />
                        </Form.Item>
                        <Form.Item name="timeoutMinutes" label="单次超时" rules={[{ required: true, type: "number", min: 1, max: 1440, message: "超时为 1–1440 分钟" }]} extra="默认 60 分钟；到期终止本次任务并显示结果。">
                            <InputNumber min={1} max={1440} precision={0} suffix="分钟" />
                        </Form.Item>
                    </div>
                </SettingsSectionCard>
            </Form>
            <SettingsSectionCard
                layout="stacked"
                icon={<Database className="size-4" />}
                title="备份记录"
                description="最近 30 次任务。下载的是加密文件，需要恢复密钥才能离线解密。"
                status={
                    <Button
                        icon={<RefreshCw className="size-4" />}
                        disabled={Boolean(busy)}
                        onClick={() => {
                            void refreshHistory();
                            setRefreshVersion((value) => value + 1);
                        }}
                    >
                        刷新记录
                    </Button>
                }
            >
                <div className="admin-db-backup-section">
                    <div className="admin-db-backup-toolbar">
                        <div>
                            <Button icon={<Database className="size-4" />} disabled={!canStart} loading={busy === "start"} onClick={() => void backupNow()}>
                                立即备份
                            </Button>
                            {startHint ? <span>{startHint}</span> : null}
                        </div>
                        {hasActive ? <span role="status">执行中的任务每 5 秒刷新</span> : null}
                    </div>
                    {historyError ? (
                        <div className="admin-db-backup-error" role="alert">
                            记录刷新失败：{historyError}。当前显示上次读取结果。
                        </div>
                    ) : null}
                    {!items.length ? (
                        <AdminTableEmpty title="暂无备份记录" description="生成并下载恢复密钥、保存存储配置后，可立即创建第一份备份。" />
                    ) : (
                        <div className="admin-db-backup-history">
                            {items.map((record) => (
                                <article className="admin-db-backup-record" key={record.id}>
                                    <div className="admin-db-backup-record-title">
                                        <strong>{record.filename || `备份 ${record.id}`}</strong>
                                        <AdminStatusBadge
                                            label={statusLabels[record.status]}
                                            tone={record.status === "succeeded" ? "success" : record.status === "failed" || record.status === "interrupted" ? "error" : active(record) ? "info" : "neutral"}
                                        />
                                    </div>
                                    <div className="admin-db-backup-record-meta">
                                        <span>
                                            {record.trigger === "manual" ? "手动备份" : "计划备份"} · {record.databaseType}
                                        </span>
                                        <span>{dateText(record.createdAt)}</span>
                                        <span>{record.storageLabel}</span>
                                        {record.size > 0 ? <span>{sizeText(record.size)}</span> : null}
                                    </div>
                                    {record.error ? (
                                        <p className="admin-db-backup-error" role="status">
                                            {record.error}
                                        </p>
                                    ) : null}
                                    {record.cleanupError ? (
                                        <p className="admin-db-backup-error" role="status">
                                            副本清理未完成：{record.cleanupError}
                                        </p>
                                    ) : null}
                                    <div className="admin-db-backup-record-meta">
                                        <span>本地：{record.localAvailable ? "可用" : "无副本"}</span>
                                        <span>远端：{record.remoteAvailable ? "可用" : "无副本"}</span>
                                        {record.finishedAt ? <span>结束于 {dateText(record.finishedAt)}</span> : null}
                                    </div>
                                    <div className="admin-db-backup-actions">
                                        {active(record) ? (
                                            <Button icon={<Square className="size-4" />} disabled={Boolean(busy)} loading={busy === `cancel:${record.id}`} onClick={() => void cancel(record)}>
                                                取消备份
                                            </Button>
                                        ) : (
                                            <Button
                                                icon={<Download className="size-4" />}
                                                disabled={Boolean(busy) || !(record.localAvailable || record.remoteAvailable)}
                                                href={databaseBackupDownloadURL(record.id)}
                                                download={record.filename || `database-backup-${record.id}.age`}
                                            >
                                                下载密文
                                            </Button>
                                        )}
                                        {record.sha256 || record.keyFingerprint ? (
                                            <details>
                                                <summary>校验信息</summary>
                                                <dl>
                                                    <dt>SHA-256</dt>
                                                    <dd>
                                                        <code>{record.sha256 || "—"}</code>
                                                    </dd>
                                                    <dt>恢复密钥指纹</dt>
                                                    <dd>
                                                        <code>{record.keyFingerprint || "—"}</code>
                                                    </dd>
                                                </dl>
                                            </details>
                                        ) : null}
                                    </div>
                                </article>
                            ))}
                        </div>
                    )}
                </div>
            </SettingsSectionCard>
        </div>,
    );
}
