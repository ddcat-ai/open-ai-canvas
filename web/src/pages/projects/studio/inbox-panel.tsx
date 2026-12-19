import { useMemo, useState } from "react";
import { Button } from "antd";
import { AlertTriangle, ArrowRight, CheckCheck, Film, Image, Inbox, PackageCheck, PauseCircle, Play, RotateCcw, ScrollText } from "lucide-react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import type { DramaInboxItem, DramaRetryScope, DramaSummary } from "@/services/api/drama";
import { CAST_KIND_LABEL } from "../drama-shared";

const ROW_TYPES = {
    paused: { label: "制作暂停", icon: PauseCircle, action: "去设置", order: 0 },
    images: { label: "图片失败", icon: Image, action: "查看设定", order: 1 },
    videos: { label: "分镜视频失败", icon: Film, action: "查看分镜", order: 2 },
    prompt: { label: "提示词失败", icon: ScrollText, action: "查看提示词", order: 3 },
    episode_error: { label: "剧集异常", icon: ScrollText, action: "查看剧集", order: 4 },
    episode_warning: { label: "剧集提示", icon: AlertTriangle, action: "查看剧集", order: 5 },
    review: { label: "待审阅", icon: CheckCheck, action: "去审阅", order: 6 },
    media_ready: { label: "待放行", icon: PackageCheck, action: "全部开始生成", order: 7 },
};

function rowType(item: DramaInboxItem): keyof typeof ROW_TYPES {
    if (item.kind === "cast_failed") return "images";
    if (item.kind === "segment_failed") return item.media === "prompt" ? "prompt" : "videos";
    return item.kind;
}

type InboxFilter = "all" | "images" | "videos" | "review";
const FILTERS: { value: InboxFilter; label: string }[] = [
    { value: "all", label: "全部事项" },
    { value: "images", label: "图片" },
    { value: "videos", label: "分镜视频" },
    { value: "review", label: "待审阅" },
];
const RETRIES: { scope: DramaRetryScope; label: string }[] = [
    { scope: "images", label: "重试图片" },
    { scope: "videos", label: "重试分镜视频" },
    { scope: "all", label: "重试全部失败" },
];

export function InboxPanel({
    items,
    total,
    failureCount,
    retryCounts,
    paused,
    retrying,
    releasing,
    onRetry,
    onOpen,
    onReleaseAll,
}: {
    items: DramaInboxItem[];
    total: number;
    failureCount: number;
    retryCounts: DramaSummary["inboxRetryCounts"];
    paused: boolean;
    retrying?: DramaRetryScope;
    releasing: boolean;
    onRetry: (scope: DramaRetryScope) => void;
    onOpen: (item: DramaInboxItem) => void;
    onReleaseAll: () => void;
}) {
    const [filter, setFilter] = useState<InboxFilter>("all");
    const rows = useMemo(() => items.map((item) => ({ item, type: rowType(item) })).sort((first, second) => ROW_TYPES[first.type].order - ROW_TYPES[second.type].order), [items]);
    const visible = filter === "all" ? rows : rows.filter((row) => row.type === filter);
    const filteredTotal = filter === "all" ? total : filter === "review" ? visible.length : retryCounts[filter];
    return (
        <div className="drama-view drama-inbox">
            <section className="drama-view-main" aria-labelledby="drama-inbox-title">
                <header className="drama-view-head">
                    <div className="drama-inbox-bar">
                        <div className="drama-inbox-heading">
                            <h2 id="drama-inbox-title" className="drama-view-title">
                                待处理
                            </h2>
                            <span>共 {total} 项</span>
                            {failureCount > 0 && <span className="drama-inbox-failures">{failureCount} 项失败</span>}
                        </div>
                        {failureCount > 0 && (
                            <div className="drama-inbox-actions" role="group" aria-label="全剧失败项重试">
                                {RETRIES.map(({ scope, label }) => {
                                    const count = scope === "all" ? failureCount : retryCounts[scope];
                                    return (
                                        <Button
                                            key={scope}
                                            size="small"
                                            type={scope === "all" ? "text" : "default"}
                                            icon={<RotateCcw className="size-3.5" />}
                                            disabled={!count || Boolean(retrying) || releasing}
                                            loading={retrying === scope}
                                            onClick={() => onRetry(scope)}
                                        >
                                            {label} <span className="drama-inbox-count">{count}</span>
                                        </Button>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                </header>
                <div className="drama-view-scroll thin-scrollbar">
                    {total > 0 ? (
                        <div className="drama-inbox-content">
                            <SegmentedControl size="sm" ariaLabel="筛选待处理事项" options={FILTERS} value={filter} onChange={setFilter} />
                            {paused && failureCount > 0 && <p className="drama-inbox-note">作品已暂停。重试会恢复制作，已放行的任务也会继续。</p>}
                            {visible.length > 0 && (
                                <table className="drama-inbox-table" aria-label="待处理事项">
                                    <thead>
                                        <tr>
                                            <th scope="col">类型</th>
                                            <th scope="col">处理对象</th>
                                            <th scope="col">原因与说明</th>
                                            <th scope="col">操作</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {visible.map(({ item, type }) => {
                                            const { label, icon: Icon, action } = ROW_TYPES[type];
                                            return (
                                                <tr key={item.id}>
                                                    <td>
                                                        <span className={`drama-inbox-type is-${item.severity}`}>
                                                            <Icon size={15} />
                                                            {label}
                                                        </span>
                                                    </td>
                                                    <th scope="row">
                                                        {item.title}
                                                        {item.castKind && <small>{CAST_KIND_LABEL[item.castKind]}</small>}
                                                    </th>
                                                    <td className="drama-inbox-detail">{item.detail || "—"}</td>
                                                    <td>
                                                        {type === "media_ready" ? (
                                                            <Button size="small" icon={<Play size={14} />} loading={releasing} disabled={Boolean(retrying)} onClick={onReleaseAll}>
                                                                {action}
                                                            </Button>
                                                        ) : (
                                                            <Button type="text" size="small" aria-label={`${action}：${item.title}`} onClick={() => onOpen(item)}>
                                                                {action}
                                                                <ArrowRight size={14} />
                                                            </Button>
                                                        )}
                                                    </td>
                                                </tr>
                                            );
                                        })}
                                    </tbody>
                                </table>
                            )}
                            {filteredTotal > visible.length ? (
                                <p className="drama-inbox-note">
                                    已列出 {visible.length} / {filteredTotal} 项。批量重试包含全剧符合条件的失败项。
                                </p>
                            ) : visible.length === 0 ? (
                                <p className="drama-inbox-note">当前没有这类待处理事项。</p>
                            ) : null}
                        </div>
                    ) : (
                        <div className="drama-empty is-tall">
                            <Inbox className="size-8" />
                            <strong>一切顺利</strong>
                            <span>当前没有待处理事项。</span>
                        </div>
                    )}
                </div>
            </section>
        </div>
    );
}
