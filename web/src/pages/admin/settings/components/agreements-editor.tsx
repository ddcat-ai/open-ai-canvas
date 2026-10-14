import { App, Button, Input, Segmented, Skeleton } from "antd";
import type { TextAreaRef } from "antd/es/input/TextArea";
import dayjs from "dayjs";
import { Bold, Heading1, Heading2, Heading3, Italic, Link2, List, ListOrdered, Minus, RotateCcw, Save, ScrollText, TextQuote } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { AdminStatusBadge, SettingsSectionCard } from "@/pages/admin/components/admin-ui";
import { AnnouncementContent } from "@/components/ui/announcement-content";
import { AGREEMENT_KINDS, AGREEMENT_TITLES, AGREEMENTS_UPDATED_EVENT, getAdminAgreements, updateAdminAgreements, type AgreementKind } from "@/services/api/agreements";

type Docs = Record<AgreementKind, string>;

type MarkdownAction = "h1" | "h2" | "h3" | "bold" | "italic" | "ul" | "ol" | "quote" | "link" | "hr";

const LINE_PREFIXES: Partial<Record<MarkdownAction, string>> = { h1: "# ", h2: "## ", h3: "### ", ul: "- ", ol: "1. ", quote: "> " };

/**
 * 轻量 Markdown 工具栏动作：行前缀类（标题/列表/引用）按选区覆盖的行整行切换，
 * 包裹类（加粗/斜体/链接）作用于选区，光标处插入占位文本。纯函数便于回归。
 */
export function applyMarkdownAction(value: string, start: number, end: number, action: MarkdownAction): { value: string; start: number; end: number } {
    const prefix = LINE_PREFIXES[action];
    if (prefix) {
        const lineStart = value.lastIndexOf("\n", start - 1) + 1;
        const newlineAt = value.indexOf("\n", end);
        const lineEnd = newlineAt === -1 ? value.length : newlineAt;
        const lines = value.slice(lineStart, lineEnd).split("\n");
        const allHave = lines.every((line) => line.startsWith(prefix));
        const nextLines = lines.map((line) => {
            if (allHave) return line.slice(prefix.length);
            const headingMatch = line.match(/^#{1,3} /);
            if (headingMatch) return prefix + line.slice(headingMatch[0].length);
            return prefix + line;
        });
        const next = value.slice(0, lineStart) + nextLines.join("\n") + value.slice(lineEnd);
        return { value: next, start: lineStart, end: lineStart + nextLines.join("\n").length };
    }
    if (action === "hr") {
        const insert = "\n\n---\n\n";
        const next = value.slice(0, start) + insert + value.slice(end);
        const cursor = start + insert.length;
        return { value: next, start: cursor, end: cursor };
    }
    const wrap: Record<Exclude<MarkdownAction, "h1" | "h2" | "h3" | "ul" | "ol" | "quote" | "hr">, { mark: string; placeholder: string; trailingMark?: string }> = {
        bold: { mark: "**", placeholder: "加粗文字" },
        italic: { mark: "*", placeholder: "斜体文字" },
        link: { mark: "[", placeholder: "链接文字", trailingMark: "](https://)" },
    };
    const { mark, placeholder, trailingMark } = wrap[action as keyof typeof wrap];
    const selected = value.slice(start, end) || placeholder;
    const inner = mark + selected + (trailingMark ?? mark);
    const next = value.slice(0, start) + inner + value.slice(end);
    if (trailingMark) {
        const urlStart = start + mark.length + selected.length + 2;
        const urlEnd = urlStart + "https://".length;
        return { value: next, start: urlStart, end: urlEnd };
    }
    return { value: next, start: start + mark.length, end: start + mark.length + selected.length };
}

export function AgreementsEditor() {
    const { message } = App.useApp();
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const [saving, setSaving] = useState(false);
    const [docs, setDocs] = useState<Docs>({ user: "", privacy: "", credits: "" });
    const [savedDocs, setSavedDocs] = useState<Docs>({ user: "", privacy: "", credits: "" });
    const [stamps, setStamps] = useState<Partial<Record<AgreementKind, string>>>({});
    const [activeKind, setActiveKind] = useState<AgreementKind>("user");
    const textareaRef = useRef<TextAreaRef>(null);

    const dirty = AGREEMENT_KINDS.some((kind) => docs[kind] !== savedDocs[kind]);
    const configured = AGREEMENT_KINDS.some((kind) => savedDocs[kind].trim() !== "");
    const value = docs[activeKind];

    const applySetting = useCallback((setting: Awaited<ReturnType<typeof getAdminAgreements>>) => {
        const next: Docs = { user: setting.user.content, privacy: setting.privacy.content, credits: setting.credits.content };
        setDocs(next);
        setSavedDocs(next);
        setStamps({
            user: setting.user.updatedAt,
            privacy: setting.privacy.updatedAt,
            credits: setting.credits.updatedAt,
        });
    }, []);

    const load = useCallback(async () => {
        setLoading(true);
        setLoadError("");
        try {
            applySetting(await getAdminAgreements());
        } catch (error) {
            setLoadError(error instanceof Error ? error.message : "读取站点协议失败");
        } finally {
            setLoading(false);
        }
    }, [applySetting]);

    useEffect(() => {
        void load();
    }, [load]);

    useEffect(() => {
        if (!dirty || saving) return;
        const beforeUnload = (event: BeforeUnloadEvent) => event.preventDefault();
        window.addEventListener("beforeunload", beforeUnload);
        return () => window.removeEventListener("beforeunload", beforeUnload);
    }, [dirty, saving]);

    const setValue = (next: string) => setDocs((current) => ({ ...current, [activeKind]: next }));

    // AntD TextArea 受控改值后，用 rAF 恢复选区，避免工具栏操作后光标跳到末尾。
    const runAction = (action: MarkdownAction) => {
        const native = textareaRef.current?.resizableTextArea?.textArea;
        if (!native) return;
        const { selectionStart, selectionEnd } = native;
        const result = applyMarkdownAction(value, selectionStart, selectionEnd, action);
        setValue(result.value);
        requestAnimationFrame(() => {
            native.focus();
            native.setSelectionRange(result.start, result.end);
        });
    };

    const save = async () => {
        if (saving) return;
        setSaving(true);
        try {
            applySetting(await updateAdminAgreements({ user: docs.user, privacy: docs.privacy, credits: docs.credits }));
            window.dispatchEvent(new CustomEvent(AGREEMENTS_UPDATED_EVENT));
            message.success("站点协议已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存站点协议失败");
        } finally {
            setSaving(false);
        }
    };

    const discard = () => {
        setDocs(savedDocs);
        message.info("已撤销未保存的协议调整");
    };

    const status = useMemo(() => {
        if (dirty) return <AdminStatusBadge label="未保存" tone="warning" />;
        return <AdminStatusBadge label={configured ? "已发布" : "未发布"} tone={configured ? "success" : "neutral"} />;
    }, [dirty, configured]);

    if (loading) {
        return (
            <SettingsSectionCard icon={<ScrollText className="size-4" aria-hidden="true" />} title="站点协议" description="用户协议、隐私协议与积分协议">
                <Skeleton active paragraph={{ rows: 6 }} />
            </SettingsSectionCard>
        );
    }

    return (
        <SettingsSectionCard
            className="admin-appearance-section"
            icon={<ScrollText className="size-4" aria-hidden="true" />}
            title="站点协议"
            description="维护用户协议、隐私协议与积分协议，支持轻量 Markdown 与实时预览。用户协议和隐私协议发布后，登录与注册需要勾选同意；保存独立于本页上方的外观保存按钮。"
            status={status}
        >
            {loadError ? (
                <div className="flex flex-wrap items-center gap-3 text-sm text-red-600 dark:text-red-400">
                    <span>{loadError}</span>
                    <Button size="small" onClick={() => void load()}>重试</Button>
                </div>
            ) : (
                <div className="space-y-3">
                    <Segmented
                        value={activeKind}
                        onChange={(next) => setActiveKind(next as AgreementKind)}
                        options={AGREEMENT_KINDS.map((kind) => ({ label: AGREEMENT_TITLES[kind], value: kind }))}
                    />
                    <div className="grid gap-3 lg:grid-cols-2">
                        <div className="flex min-w-0 flex-col gap-2">
                            <div className="flex flex-wrap items-center gap-1" role="toolbar" aria-label="Markdown 工具栏">
                                <ToolbarButton label="一级标题" onClick={() => runAction("h1")}><Heading1 className="size-4" /></ToolbarButton>
                                <ToolbarButton label="二级标题" onClick={() => runAction("h2")}><Heading2 className="size-4" /></ToolbarButton>
                                <ToolbarButton label="三级标题" onClick={() => runAction("h3")}><Heading3 className="size-4" /></ToolbarButton>
                                <ToolbarButton label="加粗" onClick={() => runAction("bold")}><Bold className="size-4" /></ToolbarButton>
                                <ToolbarButton label="斜体" onClick={() => runAction("italic")}><Italic className="size-4" /></ToolbarButton>
                                <ToolbarButton label="无序列表" onClick={() => runAction("ul")}><List className="size-4" /></ToolbarButton>
                                <ToolbarButton label="有序列表" onClick={() => runAction("ol")}><ListOrdered className="size-4" /></ToolbarButton>
                                <ToolbarButton label="引用" onClick={() => runAction("quote")}><TextQuote className="size-4" /></ToolbarButton>
                                <ToolbarButton label="链接" onClick={() => runAction("link")}><Link2 className="size-4" /></ToolbarButton>
                                <ToolbarButton label="分割线" onClick={() => runAction("hr")}><Minus className="size-4" /></ToolbarButton>
                            </div>
                            <Input.TextArea
                                ref={textareaRef}
                                value={value}
                                maxLength={80_000}
                                onChange={(event) => setValue(event.target.value)}
                                placeholder={`在此编写${AGREEMENT_TITLES[activeKind]}，支持标题、加粗、列表等 Markdown 语法`}
                                autoSize={{ minRows: 16, maxRows: 26 }}
                                className="font-mono text-[13px] leading-6"
                                spellCheck={false}
                            />
                            <div className="flex items-center justify-between text-xs text-foreground/55">
                                <span>{value.length.toLocaleString()} 字符 · 最多 80,000</span>
                                <span>{stamps[activeKind] ? `${AGREEMENT_TITLES[activeKind]}更新于 ${dayjs(stamps[activeKind]).format("YYYY-MM-DD HH:mm")}` : "尚未发布"}</span>
                            </div>
                        </div>
                        <div className="flex min-w-0 flex-col">
                            <div className="mb-2 text-xs font-medium text-foreground/55">实时预览</div>
                            <div className="min-h-0 flex-1 overflow-y-auto rounded-lg border border-border bg-background px-4 py-3 lg:max-h-[560px]">
                                {value.trim() ? (
                                    <AnnouncementContent content={value} className="text-sm leading-6" />
                                ) : (
                                    <p className="py-10 text-center text-sm text-foreground/40">暂无内容</p>
                                )}
                            </div>
                        </div>
                    </div>
                    <div className="flex items-center justify-end gap-2">
                        <Button icon={<RotateCcw className="size-4" />} disabled={!dirty || saving} onClick={discard}>撤销调整</Button>
                        <Button type="primary" icon={<Save className="size-4" />} loading={saving} disabled={!dirty} onClick={() => void save()}>保存协议</Button>
                    </div>
                </div>
            )}
        </SettingsSectionCard>
    );
}

function ToolbarButton({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
    return (
        <button
            type="button"
            aria-label={label}
            title={label}
            onClick={onClick}
            className="inline-flex size-8 items-center justify-center rounded-md border border-border text-foreground/70 transition-colors hover:bg-muted hover:text-foreground"
        >
            {children}
        </button>
    );
}
