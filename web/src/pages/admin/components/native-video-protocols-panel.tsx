import { Alert, Button, Skeleton, Tag } from "antd";
import { RefreshCw, Video } from "lucide-react";
import { useEffect, useState } from "react";

import { getNativeVideoProtocols, type NativeVideoProtocolSetting } from "@/services/api/native-video-protocols";

function formatBytes(bytes: number) {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${Number((bytes / 1024).toFixed(2))} KB`;
    return `${Number((bytes / (1024 * 1024)).toFixed(2))} MB`;
}

export default function NativeVideoProtocolsPanel() {
    const [setting, setSetting] = useState<NativeVideoProtocolSetting | null>(null);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");

    const load = async () => {
        setLoading(true);
        setError("");
        try {
            setSetting(await getNativeVideoProtocols());
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "读取视频输入能力失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, []);

    return (
        <div className="admin-settings-stack" aria-busy={loading}>
            <section className="admin-settings-card">
                <div className="flex flex-wrap items-start justify-between gap-4">
                    <div className="min-w-0">
                        <h2 className="flex items-center gap-2 text-base font-semibold">
                            <Video className="size-4" aria-hidden="true" />
                            完整视频输入能力
                        </h2>
                        <p className="mt-1 text-sm text-foreground/60">查看协议插件声明的视频输入能力。使用时，模型仍需开启视频识别并配置可输入的视频数量。</p>
                    </div>
                    <Button icon={<RefreshCw className="size-4" aria-hidden="true" />} loading={loading} onClick={() => void load()}>
                        重新加载
                    </Button>
                </div>

                <Alert
                    className="mt-4"
                    type="info"
                    showIcon
                    title="旧白名单已废弃"
                    description={setting?.legacySettingPresent ? "检测到旧白名单设置，现已不再作为放行条件。视频输入能力以协议插件声明为准，此处仅供查看。" : "旧白名单不再作为放行条件。视频输入能力以协议插件声明为准，此处仅供查看。"}
                />

                {loading ? (
                    <Skeleton className="mt-5" active paragraph={{ rows: 6 }} />
                ) : error ? (
                    <Alert className="mt-4" type="error" showIcon title="视频输入能力加载失败" description={error} />
                ) : (
                    <>
                        <div className="mt-5 grid gap-3 md:grid-cols-2">
                            {setting?.protocols.map((item) => (
                                <article key={item.id} className="rounded-xl border border-border/70 bg-surface px-4 py-3">
                                    <h3 className="flex flex-wrap items-center gap-2 text-sm font-medium">
                                        {item.label}
                                        <Tag variant="filled">{item.id}</Tag>
                                        {item.enabled === false ? <Tag variant="filled">未启用</Tag> : null}
                                    </h3>
                                    <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                                        <dt className="text-foreground/60">输入方式</dt>
                                        <dd>{item.video.transports.map((transport) => (transport === "url" ? "URL" : "Base64（Data URI）")).join("、") || "未声明"}</dd>
                                        <dt className="text-foreground/60">视频音轨</dt>
                                        <dd>{item.video.includesAudio ? "包含音轨" : "不包含音轨"}</dd>
                                        <dt className="text-foreground/60">视频格式</dt>
                                        <dd className="break-words">{item.video.mimeTypes.join("、") || "未声明"}</dd>
                                        <dt className="text-foreground/60">数量上限</dt>
                                        <dd>{item.video.maxCount === undefined ? "未声明" : `${item.video.maxCount} 个`}</dd>
                                        <dt className="text-foreground/60">文件大小上限</dt>
                                        <dd>{item.video.maxBytes === undefined ? "未声明" : formatBytes(item.video.maxBytes)}</dd>
                                        <dt className="text-foreground/60">Base64 大小上限</dt>
                                        <dd>{item.video.maxEncodedBytes === undefined ? "未声明" : formatBytes(item.video.maxEncodedBytes)}</dd>
                                        <dt className="text-foreground/60">时长上限</dt>
                                        <dd>{item.video.maxDurationSeconds === undefined ? "未声明" : `${item.video.maxDurationSeconds} 秒`}</dd>
                                    </dl>
                                </article>
                            ))}
                        </div>
                        {setting?.protocols.length === 0 ? <p className="mt-4 text-sm text-foreground/55">暂无声明支持完整视频输入的协议。请在插件管理中查看可用协议。</p> : null}
                        <p className="mt-4 text-xs text-foreground/50">共 {setting?.protocols.length ?? 0} 个协议。未声明的上限请以服务方说明为准。</p>
                    </>
                )}
            </section>
        </div>
    );
}
