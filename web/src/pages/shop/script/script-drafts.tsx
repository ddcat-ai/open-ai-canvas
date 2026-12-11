import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App, Button, Dropdown } from "antd";
import { FileText, MoreHorizontal, Search, Trash2 } from "lucide-react";
import { IconButton } from "@/components/ui/base/buttons/icon-button";
import { useUserStore } from "@/stores/use-user-store";
import { listVideoReplicationProjects } from "@/services/api/video-replication";
import { resourceFileUrl } from "@/services/api/resources";
import { ScriptPop } from "./script-spec";

export function useScriptDrafts(refreshWorks: () => Promise<void>) {
    const user = useUserStore((state) => state.user?.id || "");
    const drafts = useQuery({
        queryKey: ["shop-script-drafts", user],
        enabled: Boolean(user),
        queryFn: async ({ signal }) => (await listVideoReplicationProjects(signal, "viral", 100)).filter((item) => (item.workspace || "script") === "script"),
        refetchInterval: (query) => (query.state.data?.some((item) => item.status === "analyzing" || item.stage === "正在提交视频") ? 2500 : false),
    });
    const submitted = drafts.data
        ?.filter((item) => item.stage === "已提交视频")
        .map((item) => item.id)
        .sort()
        .join(",");
    useEffect(() => {
        if (submitted) void refreshWorks();
    }, [submitted, refreshWorks]);
    return drafts;
}

export function ScriptDrafts({ drafts, current, busy, onOpen, onDelete }: { drafts: ReturnType<typeof useScriptDrafts>; current?: string; busy: boolean; onOpen: (id: string) => Promise<boolean>; onDelete: (id: string) => Promise<void> }) {
    const { modal, message } = App.useApp();
    const [search, setSearch] = useState("");
    const [deleting, setDeleting] = useState<string>();
    const [deletingAll, setDeletingAll] = useState(false);
    const confirmingAll = useRef(false);
    const items = drafts.data || [];
    const filtered = items.filter((item) => `${item.title} ${item.stage}`.toLowerCase().includes(search.trim().toLowerCase()));
    const removeAll = () => {
        if (busy || deleting || deletingAll || confirmingAll.current || !items.length || drafts.isError) return;
        const targets = [...items];
        confirmingAll.current = true;
        modal.confirm({
            title: `删除全部 ${targets.length} 个草稿？`,
            content: "将删除当前草稿列表中的所有项目，包括搜索未显示的草稿，删除后无法恢复。已提交的视频任务和素材会保留；正在处理的草稿无法删除。",
            okText: "全部删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            afterClose: () => {
                confirmingAll.current = false;
            },
            onOk: async () => {
                setDeletingAll(true);
                let failed = 0;
                let reason = "";
                try {
                    // The existing project mutation holds a lock, so delete sequentially.
                    for (const item of targets) {
                        try {
                            await onDelete(item.id);
                        } catch (error) {
                            failed++;
                            reason ||= error instanceof Error ? error.message : "请稍后重试";
                        }
                    }
                    const refreshed = await drafts.refetch();
                    if (failed) message.error(`${failed} 个草稿未删除：${reason}。其余 ${targets.length - failed} 个已删除。`);
                    if (refreshed.isError) message.error("草稿列表刷新失败，请重新获取后查看删除结果。");
                    if (!failed) setSearch("");
                } finally {
                    setDeletingAll(false);
                }
            },
        });
    };
    const remove = (item: (typeof items)[number]) => {
        modal.confirm({
            title: "删除草稿？",
            content: `删除“${item.title}”后无法恢复，已提交的视频任务和素材会保留。`,
            okText: "删除草稿",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                setDeleting(item.id);
                try {
                    await onDelete(item.id);
                    await drafts.refetch();
                    message.success("草稿已删除");
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "草稿删除失败，请重试");
                } finally {
                    setDeleting(undefined);
                }
            },
        });
    };
    return (
        <ScriptPop
            placement="bottom"
            align="end"
            className="ss-draft-pop"
            trigger={(open, toggle) => (
                <button
                    type="button"
                    className="ss-new"
                    aria-expanded={open}
                    onClick={() => {
                        if (!open) {
                            setSearch("");
                            void drafts.refetch();
                        }
                        toggle();
                    }}
                >
                    <FileText className="size-3.5" /> 草稿 <span className="ss-draft-count">{items.length}</span>
                </button>
            )}
        >
            {(close) => (
                <section className="ss-drafts" aria-label="剧本草稿">
                    <header>
                        <strong>
                            草稿 <small>{items.length} 个项目</small>
                        </strong>
                        {items.length > 0 ? (
                            <Button type="text" danger size="small" loading={deletingAll} disabled={busy || Boolean(deleting) || drafts.isError} onClick={removeAll}>
                                全部删除
                            </Button>
                        ) : null}
                        <label>
                            <Search className="size-3.5" />
                            <input type="search" aria-label="搜索草稿" placeholder="搜索草稿" value={search} onChange={(event) => setSearch(event.target.value)} />
                        </label>
                    </header>
                    {drafts.isError ? (
                        <p role="alert">
                            草稿加载失败{" "}
                            <button type="button" onClick={() => void drafts.refetch()}>
                                重新获取
                            </button>
                        </p>
                    ) : null}
                    {!items.length && !drafts.isError ? <p role="status">{drafts.isPending ? "正在读取草稿…" : "还没有草稿"}</p> : null}
                    {items.length > 0 && !filtered.length ? <p>没有匹配的草稿</p> : null}
                    <ul>
                        {filtered.map((item) => (
                            <li key={item.id}>
                                <button
                                    className="ss-draft-open"
                                    type="button"
                                    aria-current={item.id === current || undefined}
                                    disabled={busy || Boolean(deleting) || deletingAll}
                                    onClick={async () => {
                                        if (await onOpen(item.id)) close();
                                    }}
                                >
                                    {item.coverResourceId ? <img src={resourceFileUrl(item.coverResourceId)} alt="" loading="lazy" /> : <FileText className="size-4" aria-hidden="true" />}
                                    <span>
                                        <strong>{item.title}</strong>
                                        <small>{item.stage || "未开始"}</small>
                                    </span>
                                    <time dateTime={item.updatedAt}>{new Date(item.updatedAt).toLocaleDateString()}</time>
                                </button>
                                <Dropdown
                                    trigger={["click"]}
                                    styles={{ root: { minWidth: 128 } }}
                                    getPopupContainer={(trigger) => trigger.closest<HTMLElement>(".ss-draft-pop") || trigger.parentElement!}
                                    menu={{ items: [{ key: "delete", label: "删除草稿", icon: <Trash2 className="size-3.5" />, danger: true, onClick: () => remove(item) }] }}
                                >
                                    <IconButton icon={MoreHorizontal} size="sm" aria-label={`草稿操作：${item.title}`} disabled={busy || Boolean(deleting) || deletingAll} loading={deleting === item.id} />
                                </Dropdown>
                            </li>
                        ))}
                    </ul>
                </section>
            )}
        </ScriptPop>
    );
}
