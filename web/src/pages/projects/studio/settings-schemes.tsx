import { useId, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Input, Skeleton } from "antd";
import { ArrowRight, BookCopy, Check, ChevronRight, Clapperboard, Clock3, Download, FolderOpen, LockKeyhole, Pencil, Plus, Search, Trash2, Upload, X } from "lucide-react";
import { saveAs } from "file-saver";

import { WorkspaceSignalIcon } from "@/components/ui/aceternity/workspace-signal-icon";
import { AppModal } from "@/components/ui/product/app-modal";
import { previewRecommendedDramaSettingsPreset, useRecommendedDramaSettingsPreset } from "@/lib/drama/platform-preset";
import { DRAMA_PRESET_FILE_MAX_BYTES, DRAMA_PRESET_NAME_MAX, parseDramaSettingsPresetFile, previewDramaSettingsPreset, serializeDramaSettingsPresetFile } from "@/lib/drama/settings-presets";
import { dialogueRule, PACING_LABEL } from "@/lib/drama/storyboard";
import { downloadName } from "@/lib/media-package";
import { formatAbsoluteDateTime, formatRelativeTime } from "@/lib/relative-time";
import { createDramaSettingsPreset, deleteDramaSettingsPreset, listDramaSettingsPresets, renameDramaSettingsPreset, type DramaSettingsPreset, type DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";
import { useUserStore } from "@/stores/use-user-store";
import { REVIEW_LABEL } from "../drama-shared";
import "./settings-schemes.css";

type Props = { open: boolean; onClose: () => void; afterClose?: () => void; current: DramaSettingsSnapshot; canEditGrouping: boolean; onApply: (next: DramaSettingsSnapshot) => void };
type PortablePreset = Omit<DramaSettingsPreset, "id">;
type Selection = { kind: "platform" } | { kind: "saved"; id?: string } | { kind: "new" } | { kind: "import"; file: string; preset: PortablePreset };
type Edit = "rename" | "delete" | null;
type Write = { kind: "create"; name: string; snapshot: DramaSettingsSnapshot } | { kind: "rename"; id: string; name: string } | { kind: "delete"; id: string };

export function DramaSettingsSchemes({ open, afterClose, ...props }: Props) {
    const userId = useUserStore((state) => state.user?.id);
    return (
        <AppModal open={open} onCancel={props.onClose} afterClose={afterClose} footer={null} title={null} closable={false} flush centered width="min(920px, calc(100vw - 24px))" rootClassName="drama-root" aria-label="设置方案">
            {open && <SchemesWorkspace key={userId} {...props} userId={userId} />}
        </AppModal>
    );
}

function SchemesWorkspace({ onClose, current, canEditGrouping, onApply, userId }: Omit<Props, "open" | "afterClose"> & { userId?: string }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const queryKey = useMemo(() => ["drama-settings-presets", userId], [userId]);
    const list = useQuery({ queryKey, queryFn: ({ signal }) => listDramaSettingsPresets(signal), enabled: Boolean(userId) });
    const recommendation = useRecommendedDramaSettingsPreset();
    const platform = recommendation.data;
    const [selection, setSelection] = useState<Selection>({ kind: "platform" });
    const [edit, setEdit] = useState<Edit>(null);
    const [search, setSearch] = useState("");
    const [name, setName] = useState("");
    const [notice, setNotice] = useState("");
    const [reading, setReading] = useState(false);
    const fileInput = useRef<HTMLInputElement>(null);
    const nameId = useId();
    const presets = list.data ?? [];
    const keyword = search.trim().toLocaleLowerCase();
    const filtered = presets.filter((preset) => preset.name.toLocaleLowerCase().includes(keyword));
    const selected = selection.kind === "saved" ? (filtered.find((preset) => preset.id === selection.id) ?? filtered[0]) : undefined;
    const personal = selection.kind === "new" ? current : selection.kind === "import" ? selection.preset : selected;
    const isPlatform = selection.kind === "platform";
    const preview = useMemo(() => {
        if (isPlatform) return platform && previewRecommendedDramaSettingsPreset(current, platform, { canEditGrouping });
        return personal && previewDramaSettingsPreset(current, personal, { canEditGrouping });
    }, [current, platform, isPlatform, personal, canEditGrouping]);
    const snapshot = isPlatform ? preview : personal;
    const newName = name.trim();
    const duplicate = Boolean(newName) && presets.some((preset) => preset.name === newName && !(edit === "rename" && preset.id === selected?.id));
    const longName = Array.from(newName).length > DRAMA_PRESET_NAME_MAX;
    const nameProblem = duplicate ? (selection.kind === "import" ? "方案库已有同名方案。可直接套用，或换个名称另存。" : "已有同名方案，请换个名称。") : longName ? `名称最多 ${DRAMA_PRESET_NAME_MAX} 个字。` : "";

    const choose = (next: Selection) => {
        setSelection(next);
        setEdit(null);
        setName(next.kind === "import" ? next.preset.name : "");
        setNotice("");
    };

    const mutation = useMutation({
        mutationFn: async (operation: Write) => {
            if (operation.kind === "create") return createDramaSettingsPreset({ name: operation.name, settings: operation.snapshot.settings, budgetMicrocredits: operation.snapshot.budgetMicrocredits });
            if (operation.kind === "rename") return renameDramaSettingsPreset(operation.id, operation.name);
            await deleteDramaSettingsPreset(operation.id);
            return null;
        },
        onSuccess: async (saved, operation) => {
            await client.cancelQueries({ queryKey });
            client.setQueryData<DramaSettingsPreset[]>(queryKey, (previous = []) => (saved ? [saved, ...previous.filter((preset) => preset.id !== saved.id)] : previous.filter((preset) => operation.kind !== "delete" || preset.id !== operation.id)));
            setSearch("");
            choose({ kind: "saved", id: saved?.id });
            message.success(operation.kind === "create" ? "方案已保存到我的方案" : operation.kind === "rename" ? "方案名称已更新" : "方案已删除");
            void client.invalidateQueries({ queryKey });
        },
        onError: (error) => setNotice(error.message),
    });
    const busy = reading || mutation.isPending;
    const canSaveName = Boolean(newName && !nameProblem && userId && !busy && !(edit === "rename" && selected?.name === newName));
    const saveName = () => {
        if (!canSaveName || !snapshot) return;
        setNotice("");
        if (edit === "rename" && selected) mutation.mutate({ kind: "rename", id: selected.id, name: newName });
        else mutation.mutate({ kind: "create", name: newName, snapshot });
    };

    const openFile = async (file?: File) => {
        if (!file) return;
        setReading(true);
        setNotice("");
        try {
            if (file.size > DRAMA_PRESET_FILE_MAX_BYTES) throw new Error(`方案文件过大，请选择 ${Math.floor(DRAMA_PRESET_FILE_MAX_BYTES / 1024)} KB 以内的 JSON 文件。`);
            const preset = parseDramaSettingsPresetFile(await file.text());
            choose({ kind: "import", preset, file: file.name });
        } catch (error) {
            setNotice(error instanceof Error ? error.message : "读取失败，请重新选择方案 JSON 文件。");
        } finally {
            setReading(false);
        }
    };

    const exportFile = (preset: PortablePreset) => {
        try {
            const json = serializeDramaSettingsPresetFile(preset);
            saveAs(new Blob([json], { type: "application/json;charset=utf-8" }), `${downloadName(preset.name)}.json`);
        } catch (error) {
            setNotice(error instanceof Error ? error.message : "导出失败");
        }
    };
    const exportCurrent = () => {
        const timestamp = new Date().toISOString();
        exportFile({ ...current, name: newName || "制作设置方案", createdAt: timestamp, updatedAt: timestamp });
    };
    const changes = preview?.groups.reduce((sum, group) => sum + group.changes.length, 0) ?? 0;
    const writingName = selection.kind === "new" || selection.kind === "import" || edit === "rename";
    const showSearch = presets.length > 5 || Boolean(search);

    return (
        <div className="drama-schemes">
            <header className="drama-schemes-head">
                <BookCopy aria-hidden="true" />
                <h2>设置方案</h2>
                <Button type="text" icon={<X size={17} />} aria-label="关闭设置方案" onClick={onClose} />
            </header>
            <div className="drama-schemes-workspace">
                <aside className="drama-schemes-library" aria-label="方案库">
                    <section className="drama-schemes-platform" aria-label="平台推荐">
                        <div className="drama-schemes-library-head">
                            <h3>平台推荐</h3>
                        </div>
                        <button type="button" className="drama-schemes-record" aria-pressed={isPlatform} disabled={busy} onClick={() => choose({ kind: "platform" })}>
                            <span>
                                <strong>{platform?.name ?? "新作品默认方案"}</strong>
                                {platform ? <small>新作品默认</small> : recommendation.isLoading ? <small>正在读取</small> : null}
                            </span>
                            <ChevronRight size={14} aria-hidden="true" />
                        </button>
                    </section>
                    <div className="drama-schemes-library-head">
                        <h3>我的方案</h3>
                        {list.data && <span>{presets.length}</span>}
                    </div>
                    <div className="drama-schemes-source-actions">
                        <Button icon={<Plus size={16} />} onClick={() => choose({ kind: "new" })} disabled={busy}>
                            保存当前设置为方案
                        </Button>
                        <Button icon={<Upload size={15} />} loading={reading} disabled={mutation.isPending} onClick={() => fileInput.current?.click()}>
                            导入 JSON
                        </Button>
                        <input
                            ref={fileInput}
                            type="file"
                            accept=".json,application/json"
                            aria-label="选择设置方案 JSON 文件"
                            hidden
                            onChange={(event) => {
                                const file = event.currentTarget.files?.[0];
                                event.currentTarget.value = "";
                                void openFile(file);
                            }}
                        />
                    </div>
                    {showSearch && (
                        <Input
                            size="small"
                            allowClear
                            prefix={<Search size={14} />}
                            aria-label="搜索方案"
                            placeholder="搜索方案名称"
                            value={search}
                            onChange={(event) => {
                                setSearch(event.target.value);
                                setEdit(null);
                            }}
                        />
                    )}
                    <div className="drama-schemes-list thin-scrollbar" aria-label="已保存的设置方案" aria-busy={list.isLoading}>
                        {list.isLoading && <Skeleton active paragraph={{ rows: 2 }} title={false} />}
                        {list.isError && (
                            <div className="drama-schemes-list-notice" role="alert">
                                {list.error.message}
                                <Button size="small" onClick={() => void list.refetch()}>
                                    重新读取
                                </Button>
                            </div>
                        )}
                        {list.isSuccess && !filtered.length && <p className="drama-schemes-list-notice">{keyword ? "没有找到同名方案。" : "已保存的方案会列在这里。"}</p>}
                        {filtered.map((preset) => (
                            <button type="button" key={preset.id} className="drama-schemes-record" aria-label={`查看方案 ${preset.name}`} aria-pressed={preset.id === selected?.id} disabled={busy} onClick={() => choose({ kind: "saved", id: preset.id })}>
                                <span>
                                    <strong title={preset.name}>{preset.name}</strong>
                                    <time dateTime={preset.updatedAt} title={formatAbsoluteDateTime(preset.updatedAt)}>
                                        {formatRelativeTime(preset.updatedAt)}更新
                                    </time>
                                </span>
                                <ChevronRight size={14} aria-hidden="true" />
                            </button>
                        ))}
                    </div>
                </aside>
                <section className="drama-schemes-detail" aria-label="方案预览">
                    <div className="drama-schemes-scroll thin-scrollbar">
                        {notice && (
                            <p className="drama-schemes-error" role="alert">
                                {notice}
                            </p>
                        )}
                        {selection.kind === "saved" && !snapshot && list.isSuccess && (
                            <div className="drama-schemes-empty">
                                <WorkspaceSignalIcon variant="settings" />
                                <h3>{keyword ? "没有匹配的方案" : "保存你的第一份设置方案"}</h3>
                                <p>{keyword ? "更换搜索词，或保存一份新的方案。" : "给这套制作设置起个名字，下次做短剧时就能直接套用。"}</p>
                            </div>
                        )}
                        {!snapshot && (isPlatform ? recommendation.isLoading : list.isLoading) && <Skeleton active paragraph={{ rows: 3 }} />}
                        {isPlatform && recommendation.isError && (
                            <div className="drama-schemes-list-notice" role="alert">
                                平台推荐读取失败。{recommendation.error.message}
                                <Button size="small" onClick={() => void recommendation.refetch()}>
                                    重新读取推荐
                                </Button>
                            </div>
                        )}
                        {!snapshot && !userId && <p className="drama-schemes-caption">登录后可查看平台推荐和我的方案，也可导入他人分享的 JSON。</p>}
                        {snapshot && preview && (
                            <>
                                {selection.kind !== "new" && (
                                    <div className="drama-schemes-eyebrow">
                                        {selection.kind === "platform" ? (
                                            <>
                                                <Clapperboard size={14} />
                                                平台推荐
                                            </>
                                        ) : selection.kind === "import" ? (
                                            <>
                                                <Upload size={14} />
                                                导入预览
                                            </>
                                        ) : (
                                            <>
                                                <FolderOpen size={14} />
                                                已保存方案
                                            </>
                                        )}
                                    </div>
                                )}
                                <div className="drama-schemes-title-row">
                                    <h3>{isPlatform ? platform?.name : selection.kind === "new" ? "保存当前设置为方案" : selection.kind === "import" ? selection.preset.name : selected?.name}</h3>
                                    {selected && !edit && (
                                        <div className="drama-schemes-tools">
                                            <Button
                                                size="small"
                                                type="text"
                                                icon={<Pencil size={15} />}
                                                title="重命名方案"
                                                aria-label="重命名方案"
                                                onClick={() => {
                                                    setEdit("rename");
                                                    setName(selected.name);
                                                    setNotice("");
                                                }}
                                            />
                                            <Button
                                                size="small"
                                                type="text"
                                                icon={<Trash2 size={15} />}
                                                title="删除方案"
                                                aria-label="删除方案"
                                                onClick={() => {
                                                    setEdit("delete");
                                                    setNotice("");
                                                }}
                                            />
                                        </div>
                                    )}
                                </div>
                                {selected && (
                                    <p className="drama-schemes-timestamp">
                                        <Clock3 size={13} />
                                        <span>
                                            创建于 <time dateTime={selected.createdAt}>{formatAbsoluteDateTime(selected.createdAt)}</time>
                                            {selected.updatedAt !== selected.createdAt && (
                                                <>
                                                    {" "}
                                                    · 更新于 <time dateTime={selected.updatedAt}>{formatAbsoluteDateTime(selected.updatedAt)}</time>
                                                </>
                                            )}
                                        </span>
                                    </p>
                                )}
                                {selection.kind === "import" && (
                                    <p className="drama-schemes-timestamp">
                                        来自 {selection.file} · 原方案保存于 {formatAbsoluteDateTime(selection.preset.updatedAt)}
                                    </p>
                                )}
                                {selection.kind === "new" && <p className="drama-schemes-caption">方案包含表单里刚改过的设置，可在其他作品复用。</p>}
                                {isPlatform && <p className="drama-schemes-caption">{platform?.description}</p>}
                                {writingName && (
                                    <div className="drama-schemes-name">
                                        <label htmlFor={nameId}>方案名称</label>
                                        <Input
                                            id={nameId}
                                            autoFocus={selection.kind === "new" || edit === "rename"}
                                            placeholder="例如：对白驱动 · 稳定机位"
                                            value={name}
                                            aria-invalid={Boolean(nameProblem)}
                                            aria-describedby={nameProblem ? `${nameId}-problem` : undefined}
                                            status={nameProblem ? "error" : undefined}
                                            disabled={busy}
                                            onChange={(event) => setName(event.target.value)}
                                            onPressEnter={(event) => {
                                                if (!event.nativeEvent.isComposing) saveName();
                                            }}
                                        />
                                        {nameProblem && (
                                            <small id={`${nameId}-problem`} role="alert">
                                                {nameProblem}
                                            </small>
                                        )}
                                        {edit === "rename" && (
                                            <div className="drama-schemes-inline-actions">
                                                <Button size="small" type="primary" onClick={saveName} disabled={!canSaveName} loading={mutation.isPending}>
                                                    保存名称
                                                </Button>
                                                <Button size="small" onClick={() => setEdit(null)} disabled={busy}>
                                                    取消
                                                </Button>
                                            </div>
                                        )}
                                    </div>
                                )}
                                {edit === "delete" && selected && (
                                    <div className="drama-schemes-confirm" role="alert">
                                        <strong>删除「{selected.name}」？</strong>
                                        <p>删除后将无法从方案库恢复。已套用的作品会保留自己的设置。</p>
                                        <div className="drama-schemes-inline-actions">
                                            <Button size="small" danger onClick={() => mutation.mutate({ kind: "delete", id: selected.id })} loading={mutation.isPending}>
                                                确认删除
                                            </Button>
                                            <Button size="small" onClick={() => setEdit(null)} disabled={busy}>
                                                取消
                                            </Button>
                                        </div>
                                    </div>
                                )}
                                <SchemeSummary snapshot={snapshot} platform={isPlatform} />
                                {selection.kind !== "new" && (
                                    <div className="drama-schemes-comparison" key={selected?.id || (selection.kind === "import" ? selection.file : selection.kind)}>
                                        <div className="drama-schemes-section-title">
                                            <h4>与当前设置对比</h4>
                                            {changes > 0 && <span>{changes} 项变化</span>}
                                        </div>
                                        {changes === 0 ? (
                                            <p className="drama-schemes-match">
                                                <Check size={15} />
                                                可套用的设置均与当前一致
                                            </p>
                                        ) : (
                                            preview.groups.map((group, index) => (
                                                <details className="drama-schemes-group" key={group.key} open={index === 0}>
                                                    <summary>
                                                        <ChevronRight size={14} />
                                                        <strong>{group.label}</strong>
                                                        <span>{group.changes.length} 项</span>
                                                    </summary>
                                                    <table>
                                                        <thead>
                                                            <tr>
                                                                <th scope="col">设置项</th>
                                                                <th scope="col">当前设置</th>
                                                                <th scope="col">方案设置</th>
                                                            </tr>
                                                        </thead>
                                                        <tbody>
                                                            {group.changes.map((change) => (
                                                                <tr key={change.label}>
                                                                    <th scope="row">{change.label}</th>
                                                                    <td>
                                                                        <div tabIndex={change.before.length > 120 ? 0 : undefined}>{change.before}</div>
                                                                    </td>
                                                                    <td>
                                                                        <div tabIndex={change.after.length > 120 ? 0 : undefined}>{change.after}</div>
                                                                    </td>
                                                                </tr>
                                                            ))}
                                                        </tbody>
                                                    </table>
                                                </details>
                                            ))
                                        )}
                                        {preview.skipped.length > 0 && (
                                            <div className="drama-schemes-locked">
                                                <LockKeyhole size={15} />
                                                <p>沿用本作品设置：{preview.skipped.join("、")}</p>
                                            </div>
                                        )}
                                    </div>
                                )}
                                {(selected || selection.kind === "new") && <p className="drama-schemes-privacy">分享的 JSON 包含预算、作品世界锚卡及自填提示词。</p>}
                            </>
                        )}
                    </div>
                    {snapshot && preview && (
                        <footer className="drama-schemes-footer">
                            {selection.kind === "new" ? (
                                <>
                                    <Button icon={<Download size={15} />} onClick={exportCurrent} disabled={busy || longName}>
                                        导出 JSON
                                    </Button>
                                    <Button type="primary" onClick={saveName} disabled={!canSaveName} loading={mutation.isPending}>
                                        保存方案
                                    </Button>
                                </>
                            ) : (
                                <>
                                    {selected ? (
                                        <Button icon={<Download size={15} />} onClick={() => exportFile(selected)} disabled={busy}>
                                            导出 JSON
                                        </Button>
                                    ) : selection.kind === "import" ? (
                                        <Button onClick={saveName} disabled={!canSaveName} loading={mutation.isPending}>
                                            保存到我的方案
                                        </Button>
                                    ) : null}
                                    <div className="drama-schemes-apply">
                                        <span>{isPlatform ? "沿用当前模型与预算，保存设置后生效" : "套用后可调整，再保存到作品"}</span>
                                        <Button
                                            type="primary"
                                            icon={<ArrowRight size={15} />}
                                            iconPlacement="end"
                                            disabled={busy || Boolean(edit) || changes === 0}
                                            onClick={() => {
                                                onApply({ settings: preview.settings, budgetMicrocredits: preview.budgetMicrocredits });
                                                onClose();
                                            }}
                                        >
                                            套用到当前设置
                                        </Button>
                                    </div>
                                </>
                            )}
                        </footer>
                    )}
                </section>
            </div>
        </div>
    );
}

function SchemeSummary({ snapshot: { settings, budgetMicrocredits }, platform }: { snapshot: DramaSettingsSnapshot; platform: boolean }) {
    const budget = budgetMicrocredits === 0 ? "不限" : `${(budgetMicrocredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 })} 积分`;
    return (
        <dl className="drama-schemes-summary">
            <div>
                <dt>单集时长</dt>
                <dd>{settings.episodeSeconds} 秒</dd>
            </div>
            <div>
                <dt>镜头节奏</dt>
                <dd>{PACING_LABEL[settings.storyboard.pacing]}</dd>
            </div>
            <div>
                <dt>{platform ? "对白语速" : "审阅方式"}</dt>
                <dd>{platform ? `${dialogueRule(settings.storyboard).speechRate} 字/秒` : REVIEW_LABEL[settings.reviewMode].title}</dd>
            </div>
            <div>
                <dt>{platform ? "运镜动感" : "作品预算"}</dt>
                <dd>{platform ? `${settings.storyboard.cameraMotion} / 10` : budget}</dd>
            </div>
        </dl>
    );
}
