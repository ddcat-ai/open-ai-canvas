import { Button, Input } from "antd";
import { Check, Copy, LoaderCircle, RefreshCw, Sparkles, Trash2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { CanvasResourceMentionTextarea, type CanvasResourceMentionTextareaActions } from "@/components/canvas/canvas-resource-mention-textarea";
import { ModelPicker } from "@/components/model-picker";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { cn } from "@/lib/utils";
import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";
import type { AiConfig } from "@/stores/use-config-store";

import type { WorkbenchReference } from "./workbench-composer";
import { generateWorkbenchPromptAssist, resolveWorkbenchAssistTextModel, workbenchAssistOptions } from "./workbench-prompt-assist";
import type { WorkbenchSavedPrompt } from "./workbench-storage";

export function WorkbenchAiAssistModal({
    open,
    kind,
    tool,
    commerce,
    references,
    currentPrompt,
    maxChars,
    config,
    onClose,
    onApply,
}: {
    open: boolean;
    kind: WorkbenchKind;
    tool: WorkbenchTool | null;
    commerce: boolean;
    references: WorkbenchReference[];
    currentPrompt: string;
    maxChars: number;
    config: AiConfig;
    onClose: () => void;
    onApply: (prompt: string) => void;
}) {
    const { directions, preferences: preferenceChips } = workbenchAssistOptions(kind, commerce);
    const defaultModel = resolveWorkbenchAssistTextModel(config);
    const [showDraft, setShowDraft] = useState(false);
    const [idea, setIdea] = useState("");
    const [directionId, setDirectionId] = useState("");
    const [preferences, setPreferences] = useState<string[]>([]);
    const [selectedTextModel, setSelectedTextModel] = useState("");
    const [draft, setDraft] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const abortRef = useRef<AbortController | null>(null);
    const textModel = selectedTextModel || defaultModel;
    const readyRefs = references.filter((item) => item.resourceId && !item.uploading && !item.error);
    const canGenerate = Boolean(textModel && (idea.trim() || readyRefs.length));

    useEffect(() => {
        if (open) {
            setShowDraft(false);
            setIdea(currentPrompt.trim());
            setDirectionId("");
            setPreferences([]);
            setSelectedTextModel("");
            setDraft("");
            setBusy(false);
            setError("");
        }
        return () => abortRef.current?.abort();
    }, [commerce, currentPrompt, kind, open]);

    const runGenerate = async () => {
        if (!canGenerate) return;
        abortRef.current?.abort();
        const controller = new AbortController();
        abortRef.current = controller;
        setShowDraft(true);
        setBusy(true);
        setError("");
        setDraft("");
        try {
            const generated = await generateWorkbenchPromptAssist({
                kind,
                idea,
                commerce,
                direction: directions.find((item) => item.id === directionId) || directions[0]!,
                preferences,
                tool,
                references: readyRefs,
                maxChars,
                config,
                textModel,
                signal: controller.signal,
                onTextDelta: (value) => setDraft(value),
            });
            if (!controller.signal.aborted) setDraft(generated);
        } catch (reason) {
            if (!controller.signal.aborted) setError(reason instanceof Error && reason.message ? reason.message : "生成失败，请稍后重试");
        } finally {
            if (!controller.signal.aborted) setBusy(false);
        }
    };

    const editIdea = () => {
        abortRef.current?.abort();
        setBusy(false);
        setShowDraft(false);
    };
    const isImage = kind === "image";

    return (
        <AppModal open={open} flush footer={null} closable={false} centered width="min(640px, calc(100vw - 32px))" onCancel={onClose} className="wb-assist-modal" title={null}>
            <div className="wb-assist-dialog">
                <header className="wb-assist-dialog-head">
                    <div className="wb-assist-dialog-title">
                        <Sparkles />
                        <h2>{commerce ? "帮我写商品展示描述" : "帮我写描述"}</h2>
                    </div>
                    <button type="button" className="wb-icon-button" data-icon-only aria-label="关闭" onClick={onClose}>
                        <X />
                    </button>
                </header>
                <div className="wb-assist-main">
                    <div className="wb-assist-content">
                        {showDraft ? (
                            <div className="wb-assist-pane">
                                <div className="wb-assist-result-head">
                                    <label className="wb-field-label" htmlFor="wb-assist-result">
                                        生成的描述（可编辑）
                                    </label>
                                    {busy ? (
                                        <span className="wb-assist-status" role="status">
                                            <LoaderCircle className="wb-spin" />
                                            正在编写…
                                        </span>
                                    ) : null}
                                </div>
                                {error ? (
                                    <p className="wb-inline-error" role="alert">
                                        {error}
                                    </p>
                                ) : null}
                                <Input.TextArea id="wb-assist-result" rows={7} value={draft} readOnly={busy} onChange={(event) => setDraft(event.target.value)} maxLength={maxChars} />
                            </div>
                        ) : (
                            <div className="wb-assist-pane">
                                <div className="wb-assist-field">
                                    <label className="wb-field-label" htmlFor="wb-assist-idea">
                                        {commerce ? "想展示什么？" : isImage ? "你想画什么，或修改哪里？" : "你想让画面怎么动？"}
                                    </label>
                                    <Input.TextArea
                                        id="wb-assist-idea"
                                        rows={4}
                                        value={idea}
                                        onChange={(event) => setIdea(event.target.value)}
                                        placeholder={commerce ? "例如：展示陶瓷杯的釉面和杯柄细节" : isImage ? "例如：给这张照片换上雨后的街景背景" : "例如：让窗边的猫轻轻眨眼"}
                                    />
                                    {readyRefs.length ? (
                                        <div className="wb-assist-ref-tags">
                                            {readyRefs.map((ref) => (
                                                <span key={ref.id} className="wb-tag">
                                                    @{ref.name}
                                                </span>
                                            ))}
                                        </div>
                                    ) : null}
                                </div>
                                {textModel ? (
                                    <details className="wb-assist-options">
                                        <summary>写作偏好与模型</summary>
                                        <div className="wb-assist-field">
                                            <div className="wb-assist-dir-grid">
                                                {directions.map((item) => (
                                                    <button
                                                        key={item.id}
                                                        type="button"
                                                        className={cn("wb-assist-dir", (directionId || directions[0]?.id) === item.id && "is-active")}
                                                        aria-pressed={(directionId || directions[0]?.id) === item.id}
                                                        onClick={() => setDirectionId(item.id)}
                                                    >
                                                        <strong>{item.title}</strong>
                                                        <small>{item.description}</small>
                                                    </button>
                                                ))}
                                            </div>
                                            <div className="wb-assist-pref-chips">
                                                {preferenceChips.map((item) => (
                                                    <button
                                                        key={item}
                                                        type="button"
                                                        className="wb-chip"
                                                        aria-pressed={preferences.includes(item)}
                                                        onClick={() => setPreferences((current) => (current.includes(item) ? current.filter((entry) => entry !== item) : [...current, item]))}
                                                    >
                                                        {item}
                                                    </button>
                                                ))}
                                            </div>
                                            <ModelPicker config={config} value={textModel} capability="text" variant="creation" fullWidth onChange={setSelectedTextModel} placeholder="选择文本模型" />
                                        </div>
                                    </details>
                                ) : (
                                    <div className="wb-inline-error">
                                        <span>暂无可用的文本模型</span>
                                        <a href="/settings?section=models" target="_blank" rel="noreferrer">
                                            去模型设置
                                        </a>
                                    </div>
                                )}
                            </div>
                        )}
                    </div>
                    <footer className="wb-assist-dialog-foot">
                        {showDraft ? <Button onClick={editIdea}>修改想法</Button> : <span />}
                        <div className="wb-assist-foot-right">
                            {showDraft ? (
                                <>
                                    <Button icon={<RefreshCw className="size-3.5" />} disabled={busy} onClick={() => void runGenerate()}>
                                        重新写
                                    </Button>
                                    <Button
                                        type="primary"
                                        disabled={busy || !draft.trim()}
                                        onClick={() => {
                                            onApply(draft.trim());
                                            onClose();
                                        }}
                                    >
                                        采用描述
                                    </Button>
                                </>
                            ) : (
                                <Button type="primary" disabled={!canGenerate} onClick={() => void runGenerate()}>
                                    生成描述
                                </Button>
                            )}
                        </div>
                    </footer>
                </div>
            </div>
        </AppModal>
    );
}

export function SavedPromptsModal({ open, kind, items, onClose, onApply, onDelete }: { open: boolean; kind: WorkbenchKind; items: WorkbenchSavedPrompt[]; onClose: () => void; onApply: (prompt: string) => void; onDelete: (id: string) => void }) {
    return (
        <AppModal open={open} flush footer={null} closable={false} centered width="min(620px, calc(100vw - 32px))" onCancel={onClose} className="wb-simple-modal" title={null}>
            <div className="wb-simple-dialog">
                <header className="wb-simple-dialog-head">
                    <div>
                        <h2>我的常用提示词</h2>
                        <p>保存在当前浏览器（按账号隔离），方便下次一键复用{kind === "image" ? "画面描述" : "视频脚本"}</p>
                    </div>
                    <button type="button" className="wb-icon-button" data-icon-only aria-label="关闭" onClick={onClose}>
                        <X />
                    </button>
                </header>

                <div className="wb-simple-dialog-body">
                    {items.length ? (
                        <div className="wb-saved-list">
                            {items.map((item) => (
                                <div key={item.id} className="wb-saved-item">
                                    <div className="wb-saved-copy">
                                        <strong>{item.title}</strong>
                                        <p>{item.prompt}</p>
                                    </div>
                                    <div className="wb-saved-actions">
                                        <Button
                                            size="small"
                                            type="primary"
                                            onClick={() => {
                                                onApply(item.prompt);
                                                onClose();
                                            }}
                                        >
                                            套用
                                        </Button>
                                        <button type="button" className="wb-icon-button" data-icon-only aria-label="删除提示词" onClick={() => onDelete(item.id)}>
                                            <Trash2 />
                                        </button>
                                    </div>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div className="wb-saved-empty">
                            <strong>还没有保存过常用提示词</strong>
                            <p>在左侧编辑好满意的描述后，点击工具栏上的「保存」图标，就会出现在这里。</p>
                        </div>
                    )}
                </div>
            </div>
        </AppModal>
    );
}

export function ExpandedPromptModal({
    open,
    kind,
    prompt,
    maxChars,
    references,
    promptReferences,
    onChange,
    onCopy,
    onClose,
}: {
    open: boolean;
    kind: WorkbenchKind;
    prompt: string;
    maxChars: number;
    references: WorkbenchReference[];
    promptReferences: CanvasResourceReference[];
    onChange: (value: string) => void;
    onCopy: () => void;
    onClose: () => void;
}) {
    const actionsRef = useRef<CanvasResourceMentionTextareaActions | null>(null);

    const insertMention = (name: string) => {
        const token = `@${name} `;
        if (actionsRef.current?.insertTextAtSelection(token)) return;
        onChange(prompt ? `${prompt.trimEnd()} ${token}` : token);
    };

    return (
        <AppModal open={open} flush footer={null} closable={false} centered width="min(840px, calc(100vw - 32px))" onCancel={onClose} className="wb-simple-modal" title={null}>
            <div className="wb-simple-dialog">
                <header className="wb-simple-dialog-head">
                    <div>
                        <h2>{kind === "image" ? "画面描述 · 放大编辑" : "视频脚本 · 放大编辑"}</h2>
                        <p>输入 @ 可随时引用已上传的参考素材</p>
                    </div>
                    <div className="wb-simple-dialog-head-actions">
                        <Button size="small" icon={<Copy className="size-3.5" />} disabled={!prompt.trim()} onClick={onCopy}>
                            复制
                        </Button>
                        <button type="button" className="wb-icon-button" data-icon-only aria-label="收起" onClick={onClose}>
                            <X />
                        </button>
                    </div>
                </header>

                <div className="wb-simple-dialog-body">
                    {references.length ? (
                        <div className="wb-mention-bar">
                            <span>点击插入引用：</span>
                            {references.map((item) => (
                                <button key={item.id} type="button" className="wb-mention-chip" onClick={() => insertMention(item.name)}>
                                    @{item.name}
                                </button>
                            ))}
                        </div>
                    ) : null}

                    <div className="wb-expanded-editor-wrap">
                        <CanvasResourceMentionTextarea
                            aria-label="放大编辑画面描述"
                            actionsRef={actionsRef}
                            className="wb-prompt-input is-expanded"
                            containerClassName="wb-prompt-editor is-expanded"
                            value={prompt}
                            references={promptReferences}
                            onChange={onChange}
                            sendOnEnter={false}
                            style={{ color: "var(--wb-ink)" }}
                            placeholder={kind === "image" ? "写清商品主体、环境背景、光线和需要保留的细节…" : "写清开场画面、主体动作、镜头运动、节奏与结尾定格…"}
                            maxLength={maxChars}
                        />
                    </div>

                    <footer className="wb-expanded-foot">
                        <span className={cn("wb-char-count", prompt.length > maxChars * 0.9 && "is-warning")}>
                            {prompt.length.toLocaleString("zh-CN")} / {maxChars.toLocaleString("zh-CN")}
                        </span>
                        <Button type="primary" onClick={onClose}>
                            完成并返回
                        </Button>
                    </footer>
                </div>
            </div>
        </AppModal>
    );
}
