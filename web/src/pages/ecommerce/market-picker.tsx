import { Button } from "antd";
import { Check, ChevronDown, X } from "lucide-react";
import { GlobeIcon } from "@/components/ui/ecommerce-icons";
import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { commercePlatformGroups, labelOf, languageVisuals, languages, platforms } from "./catalog";
import { commerceKnowledgeFor, commercePlatformKnowledge } from "./platform-knowledge";
import "./market-picker.css";

export function PlatformMark({ platform }: { platform: string }) {
    return <img className="commerce-platform-logo" data-monochrome={["amazon", "tiktok", "douyin", "ozon", "dewu"].includes(platform)} src={`/commerce/platforms/${platform}.svg`} alt="" width={28} height={28} />;
}

export function LanguageFlag({ language }: { language: string }) {
    const flag = languageVisuals[language]?.flag;
    return flag ? <img className="commerce-language-flag" src={`/commerce/flags/${flag}.svg`} alt="" width={20} height={15} /> : <GlobeIcon size={16} />;
}

const groups = [
    ["domestic", "中文电商"],
    ["crossBorder", "跨境电商"],
] as const;

/** 投放平台与输出语言：居中弹窗，单层表面，平台按分组平铺。 */
export function CommerceMarketPicker({
    platform,
    language,
    region,
    onPlatform,
    onLanguage,
    onRegion,
    onClose,
}: {
    platform: string;
    language: string;
    region: string;
    onPlatform: (value: string) => void;
    onLanguage: (value: string) => void;
    onRegion: (value: string) => void;
    onClose: () => void;
}) {
    const [languageOpen, setLanguageOpen] = useState(false);
    const dialogNodeRef = useRef<HTMLElement | null>(null);
    const languageTriggerRef = useRef<HTMLButtonElement>(null);
    const languageOptionsRef = useRef<HTMLDivElement>(null);
    const knowledge = commerceKnowledgeFor(platform);
    const bindDialogAccessibility = (node: HTMLDivElement | null) => {
        if (!node) {
            if (dialogNodeRef.current) {
                dialogNodeRef.current.removeAttribute("aria-labelledby");
                dialogNodeRef.current.removeAttribute("aria-label");
                dialogNodeRef.current = null;
            }
            return;
        }
        const dialogNode = node.closest<HTMLElement>('[role="dialog"]');
        if (dialogNode) {
            dialogNode.setAttribute("aria-labelledby", "commerce-market-title");
            dialogNode.setAttribute("aria-label", "电商平台与语言");
            dialogNodeRef.current = dialogNode;
        }
    };
    useEffect(() => {
        if (!languageOpen) return;
        const container = languageOptionsRef.current;
        if (!container) return;
        container.scrollIntoView?.({ block: "nearest" });
        const selected = container.querySelector<HTMLButtonElement>('[role="option"][aria-selected="true"]') ?? container.querySelector<HTMLButtonElement>('[role="option"]');
        selected?.focus();
    }, [languageOpen]);
    const handleLanguageOptionsKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
        const keys = ["ArrowRight", "ArrowLeft", "ArrowDown", "ArrowUp", "Home", "End"];
        if (!keys.includes(event.key)) return;
        const options = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="option"]'));
        if (!options.length) return;
        const currentIndex = Math.max(
            0,
            options.findIndex((item) => item === document.activeElement),
        );
        const firstTop = options[0].getBoundingClientRect?.().top ?? 0;
        const cols = options.filter((item) => Math.abs((item.getBoundingClientRect?.().top ?? 0) - firstTop) <= 2).length;
        const rowStep = cols > 1 && cols < options.length ? cols : 1;
        let nextIndex = currentIndex;
        if (event.key === "ArrowRight") nextIndex = (currentIndex + 1) % options.length;
        else if (event.key === "ArrowLeft") nextIndex = (currentIndex - 1 + options.length) % options.length;
        else if (event.key === "ArrowDown") nextIndex = currentIndex + rowStep < options.length ? currentIndex + rowStep : currentIndex % rowStep;
        else if (event.key === "ArrowUp") {
            if (currentIndex - rowStep >= 0) nextIndex = currentIndex - rowStep;
            else {
                const col = currentIndex % rowStep;
                const lastRowStart = Math.floor((options.length - 1) / rowStep) * rowStep;
                nextIndex = Math.min(options.length - 1, lastRowStart + col);
            }
        } else if (event.key === "Home") nextIndex = 0;
        else if (event.key === "End") nextIndex = options.length - 1;
        event.preventDefault();
        options[nextIndex]?.focus();
    };
    return (
        <AppModal open flush closable={false} footer={null} width="min(680px, calc(100vw - 32px))" onCancel={onClose} centered className="commerce-market-modal">
            <div
                ref={bindDialogAccessibility}
                className="commerce-market"
                data-canvas-no-zoom
                onKeyDown={(event) => {
                    if (!languageOpen || event.key !== "Escape") return;
                    event.stopPropagation();
                    setLanguageOpen(false);
                    languageTriggerRef.current?.focus();
                }}
            >
                <header className="commerce-market-head">
                    <div>
                        <h2 id="commerce-market-title">投放平台与语言</h2>
                        <p>平台决定图片规范与文案约束，语言决定图中文字。</p>
                    </div>
                    <button type="button" className="commerce-market-close" aria-label="关闭参数" onClick={onClose}>
                        <X size={16} />
                    </button>
                </header>
                <div className="commerce-market-body" data-canvas-wheel-scroll>
                    {groups.map(([group, title]) => (
                        <section key={group} className="commerce-market-group">
                            <h3>{title}</h3>
                            <div className="commerce-market-grid">
                                {commercePlatformGroups[group].map((id) => (
                                    <button type="button" key={id} className={platform === id ? "is-selected" : ""} aria-pressed={platform === id} title={labelOf(platforms, id)} onClick={() => onPlatform(id)}>
                                        <span className="commerce-market-logo" aria-hidden="true">
                                            <PlatformMark platform={id} />
                                        </span>
                                        <span className="commerce-market-name">{labelOf(platforms, id)}</span>
                                    </button>
                                ))}
                            </div>
                        </section>
                    ))}
                    <div className="commerce-market-fields">
                        <div className="commerce-market-field">
                            <h3 id="commerce-language-label">输出语言</h3>
                            <button
                                ref={languageTriggerRef}
                                className="commerce-language-trigger"
                                type="button"
                                aria-labelledby="commerce-language-label commerce-language-value"
                                aria-expanded={languageOpen}
                                aria-controls="commerce-language-options"
                                onClick={() => setLanguageOpen((open) => !open)}
                                onKeyDown={(event) => {
                                    if (languageOpen || (event.key !== "ArrowDown" && event.key !== "ArrowUp")) return;
                                    event.preventDefault();
                                    setLanguageOpen(true);
                                }}
                            >
                                <LanguageFlag language={language} />
                                <strong id="commerce-language-value">{languageVisuals[language]?.label || labelOf(languages, language)}</strong>
                                <ChevronDown size={14} className={languageOpen ? "is-open" : ""} />
                            </button>
                        </div>
                        <label className="commerce-market-field">
                            <h3>目标地区（可选）</h3>
                            <input aria-label="目标国家或地区" value={region} maxLength={80} placeholder="例如：美国、日本" onChange={(event) => onRegion(event.target.value)} />
                        </label>
                    </div>
                    {languageOpen ? (
                        <div ref={languageOptionsRef} id="commerce-language-options" className="commerce-language-options" role="listbox" aria-label="输出语言" onKeyDown={handleLanguageOptionsKeyDown}>
                            {languages.map(([id, label]) => {
                                const displayLabel = languageVisuals[id]?.label || label;
                                return (
                                    <button
                                        type="button"
                                        key={id}
                                        role="option"
                                        aria-selected={language === id}
                                        title={displayLabel}
                                        onClick={() => {
                                            onLanguage(id);
                                            setLanguageOpen(false);
                                            languageTriggerRef.current?.focus();
                                        }}
                                    >
                                        <LanguageFlag language={id} />
                                        <strong>{displayLabel}</strong>
                                        {language === id ? <Check size={14} /> : null}
                                    </button>
                                );
                            })}
                        </div>
                    ) : null}
                    {knowledge ? (
                        <details className="commerce-market-rules" aria-label="所选平台图片规则">
                            <summary>{labelOf(platforms, platform)} 的图片与内容要求</summary>
                            <div>
                                {[knowledge.style, knowledge.risk, knowledge.scope].filter(Boolean).map((text) => (
                                    <p key={text}>{text}</p>
                                ))}
                                {knowledge.officialRules.length ? (
                                    <ul>
                                        {knowledge.officialRules.map((rule) => (
                                            <li key={rule}>{rule}</li>
                                        ))}
                                    </ul>
                                ) : null}
                                <p className="commerce-market-source">
                                    {knowledge.reviewStatus === "pending" ? "详细规则待官方后台核实" : `已核对部分公开资料 · ${knowledge.checkedAt}`}
                                    {knowledge.sources.map((url, index) => (
                                        <a key={url} href={url} target="_blank" rel="noopener noreferrer">
                                            官方资料 {index + 1}
                                        </a>
                                    ))}
                                </p>
                                <p className="commerce-market-source">
                                    通用风险词示例：{commercePlatformKnowledge.restrictedPhrases.join("、")}（非完整官方禁词表）。{commercePlatformKnowledge.boundary}
                                </p>
                            </div>
                        </details>
                    ) : null}
                </div>
                <footer className="commerce-market-foot">
                    <span>
                        当前：{labelOf(platforms, platform)} · {languageVisuals[language]?.label || labelOf(languages, language)}
                        {region.trim() ? ` · ${region.trim()}` : ""}
                    </span>
                    <Button type="primary" onClick={onClose}>
                        完成
                    </Button>
                </footer>
            </div>
        </AppModal>
    );
}
