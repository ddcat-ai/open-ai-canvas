import { useQuery } from "@tanstack/react-query";
import { App, Button, Input, Spin } from "antd";
import { AlertCircle, Check, ClipboardPaste, LayoutGrid, Link2, Loader2, Search, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { WorkspacePage } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { identifyPlatform, matchPlatform, parseCredits, platformCategories, platformGuide, platformIcon, splitPlatformTracks, type PlatformCategory } from "@/lib/media-parse";
import { ApiError } from "@/services/api/request";
import { mediaParseQuery, submitMediaParse, type ParsedWork, type ParserConfig, type PublicPlatform } from "@/services/api/media-parse";
import { useUserStore } from "@/stores/use-user-store";
import { MediaParseResult } from "./media-parse-result";
import "./media-parse.css";

const PARSE_STAGES = ["识别平台链接", "提取无水印源文件", "整理媒体与字幕"] as const;

function buildSeamlessHalf<T>(items: T[], minItems = 10): Array<{ item: T; duplicate: boolean; key: string }> {
    if (!items.length) return [];
    const repeats = Math.max(1, Math.ceil(minItems / items.length));
    const list: Array<{ item: T; duplicate: boolean; key: string }> = [];
    for (let cycle = 0; cycle < repeats; cycle++) {
        items.forEach((item, index) => {
            list.push({ item, duplicate: cycle > 0, key: `${cycle}-${index}` });
        });
    }
    return list;
}

function PlatformPill({ platform, active, duplicate, onSelect }: { platform: PublicPlatform; active: boolean; duplicate: boolean; onSelect: (id: string) => void }) {
    const maintenance = platform.state === "maintenance";
    return (
        <button
            type="button"
            className={duplicate ? "mp-pill mp-marquee-dup" : "mp-pill"}
            aria-hidden={duplicate || undefined}
            tabIndex={duplicate ? -1 : undefined}
            aria-expanded={!duplicate ? active : undefined}
            data-active={active}
            data-maintenance={maintenance}
            onClick={() => onSelect(platform.id)}
        >
            <img src={platformIcon(platform.id)} alt="" loading="eager" width={24} height={24} />
            <span className="mp-pill-name">{platform.name}</span>
            {maintenance && <small className="mp-pill-tag">维护中</small>}
        </button>
    );
}

function PlatformDirectoryModal({ open, platforms, selectedId, onClose, onSelect }: { open: boolean; platforms: PublicPlatform[]; selectedId: string; onClose: () => void; onSelect: (id: string) => void }) {
    const [query, setQuery] = useState("");
    const [category, setCategory] = useState<PlatformCategory>("all");

    const availableCategories = useMemo(() => {
        const counts = new Map<PlatformCategory, number>();
        counts.set("all", platforms.length);
        for (const p of platforms) {
            const cat = p.category;
            counts.set(cat, (counts.get(cat) ?? 0) + 1);
        }
        return platformCategories.filter((item) => item.id === "all" || (counts.get(item.id) ?? 0) > 0).map((item) => ({ ...item, count: counts.get(item.id) ?? 0 }));
    }, [platforms]);

    const filtered = useMemo(() => {
        return platforms.filter((p) => {
            if (category !== "all" && p.category !== category) return false;
            return !query.trim() || matchPlatform(p, query);
        });
    }, [platforms, category, query]);

    function handleClose() {
        setQuery("");
        setCategory("all");
        onClose();
    }

    return (
        <AppModal flush open={open} footer={null} closable={false} width={680} className="mp-dir-modal" onCancel={handleClose}>
            <div className="mp-dir-shell">
                <div className="mp-dir-head">
                    <div>
                        <div className="mp-dir-title-row">
                            <h3>支持平台目录</h3>
                            <span className="mp-count-pill">{platforms.length} 个平台</span>
                        </div>
                        <p className="mp-help">支持中文名、拼音简称（如 dy、xhs、b站）检索，点击查看复制链接方法</p>
                    </div>
                    <button type="button" className="mp-icon-btn" aria-label="关闭平台目录" onClick={handleClose}>
                        <X size={16} />
                    </button>
                </div>

                <div className="mp-dir-controls">
                    <Input allowClear autoFocus aria-label="搜索平台" placeholder="搜索平台，如抖音、B站、即梦、小红书、网易云" prefix={<Search size={15} />} value={query} onChange={(e) => setQuery(e.target.value)} />
                    <div className="mp-dir-cats" role="group" aria-label="平台分类">
                        {availableCategories.map((cat) => (
                            <button key={cat.id} type="button" className="mp-cat-chip" aria-pressed={category === cat.id} onClick={() => setCategory(cat.id)}>
                                <span>{cat.label}</span>
                                <small>{cat.count}</small>
                            </button>
                        ))}
                    </div>
                </div>

                <div className="mp-dir-body">
                    {filtered.length ? (
                        <div className="mp-dir-grid">
                            {filtered.map((p) => {
                                const maintenance = p.state === "maintenance";
                                return (
                                    <button
                                        key={p.id}
                                        type="button"
                                        className="mp-dir-item"
                                        data-active={selectedId === p.id}
                                        data-maintenance={maintenance}
                                        onClick={() => {
                                            onSelect(p.id);
                                            handleClose();
                                        }}
                                    >
                                        <img src={platformIcon(p.id)} alt="" loading="lazy" width={34} height={34} />
                                        <div className="mp-dir-item-meta">
                                            <div className="mp-dir-item-head">
                                                <strong>{p.name}</strong>
                                                {maintenance && <small>维护中</small>}
                                            </div>
                                            <span>{p.kinds.slice(0, 3).join(" · ")}</span>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    ) : (
                        <p className="mp-dir-empty">没有找到匹配的平台，请尝试其他名称或简称。</p>
                    )}
                </div>
            </div>
        </AppModal>
    );
}

function PlatformsShowcase({ platforms }: { platforms: PublicPlatform[] }) {
    const [selectedId, setSelectedId] = useState("");
    const [directoryOpen, setDirectoryOpen] = useState(false);
    const guideRef = useRef<HTMLDivElement>(null);

    const [row1, row2] = useMemo(() => splitPlatformTracks(platforms), [platforms]);
    const useMarquee = platforms.length > 4;
    const row1Half = useMemo(() => buildSeamlessHalf(row1), [row1]);
    const row2Half = useMemo(() => buildSeamlessHalf(row2), [row2]);
    const current = useMemo(() => platforms.find((p) => p.id === selectedId), [platforms, selectedId]);

    useEffect(() => {
        if (selectedId) {
            guideRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
        }
    }, [selectedId]);

    if (!platforms.length) return null;

    function toggleSelect(id: string) {
        setSelectedId((prev) => (prev === id ? "" : id));
    }

    return (
        <section className="mp-platforms" aria-label="支持平台">
            <div className="mp-platforms-head">
                <div className="mp-platforms-title">
                    <h2>支持平台</h2>
                    <span className="mp-count-pill">{platforms.length} 个平台</span>
                    <span className="mp-help mp-platforms-hint">悬停暂停，点击查看复制链接教程</span>
                </div>
                <button type="button" className="mp-all-btn" onClick={() => setDirectoryOpen(true)}>
                    <LayoutGrid size={14} />
                    <span>全部 {platforms.length} 个平台</span>
                </button>
            </div>

            {useMarquee ? (
                <div className="mp-marquee-stack">
                    <div className="mp-marquee-row">
                        <div className="mp-marquee-track">
                            {row1Half.map(({ item, duplicate, key }) => (
                                <PlatformPill key={`r1a-${item.id}-${key}`} platform={item} active={selectedId === item.id} duplicate={duplicate} onSelect={toggleSelect} />
                            ))}
                            {row1Half.map(({ item, key }) => (
                                <PlatformPill key={`r1b-${item.id}-${key}`} platform={item} active={selectedId === item.id} duplicate onSelect={toggleSelect} />
                            ))}
                        </div>
                    </div>

                    {row2Half.length > 0 && (
                        <div className="mp-marquee-row">
                            <div className="mp-marquee-track is-reverse">
                                {row2Half.map(({ item, duplicate, key }) => (
                                    <PlatformPill key={`r2a-${item.id}-${key}`} platform={item} active={selectedId === item.id} duplicate={duplicate} onSelect={toggleSelect} />
                                ))}
                                {row2Half.map(({ item, key }) => (
                                    <PlatformPill key={`r2b-${item.id}-${key}`} platform={item} active={selectedId === item.id} duplicate onSelect={toggleSelect} />
                                ))}
                            </div>
                        </div>
                    )}
                </div>
            ) : (
                <div className="mp-marquee-static">
                    {platforms.map((item) => (
                        <PlatformPill key={item.id} platform={item} active={selectedId === item.id} duplicate={false} onSelect={toggleSelect} />
                    ))}
                </div>
            )}

            {current && (
                <div ref={guideRef} className="mp-guide-card" aria-live="polite">
                    <div className="mp-guide-head">
                        <div className="mp-guide-brand">
                            <img src={platformIcon(current.id)} alt="" width={38} height={38} data-maintenance={current.state === "maintenance"} />
                            <div className="mp-guide-meta">
                                <div className="mp-guide-title">
                                    <strong>{current.name}</strong>
                                    <span className="mp-status-pill" data-tone={current.state === "maintenance" ? "warning" : "success"}>
                                        {current.state === "maintenance" ? "正在维护" : current.watermark ? "正常可用 · 部分保留原水印" : "正常可用"}
                                    </span>
                                </div>
                                <p>{current.state === "maintenance" ? "该平台暂时无法解析，请稍后再试。" : platformGuide(current)}</p>
                            </div>
                        </div>
                        <button type="button" className="mp-icon-btn" aria-label="关闭平台说明" onClick={() => setSelectedId("")}>
                            <X size={16} />
                        </button>
                    </div>
                    {current.state !== "maintenance" && current.kinds.length > 0 && (
                        <div className="mp-guide-kinds">
                            <span className="mp-help">可提取</span>
                            {current.kinds.map((kind) => (
                                <span key={kind} className="mp-kind-chip">
                                    {kind}
                                </span>
                            ))}
                        </div>
                    )}
                </div>
            )}

            <PlatformDirectoryModal open={directoryOpen} platforms={platforms} selectedId={selectedId} onClose={() => setDirectoryOpen(false)} onSelect={(id) => setSelectedId(id)} />
        </section>
    );
}

function ParsingProgress({ platform, onCancel }: { platform?: PublicPlatform; onCancel: () => void }) {
    const [stageIndex, setStageIndex] = useState(0);

    useEffect(() => {
        const t1 = window.setTimeout(() => setStageIndex(1), 400);
        const t2 = window.setTimeout(() => setStageIndex(2), 1900);
        return () => {
            window.clearTimeout(t1);
            window.clearTimeout(t2);
        };
    }, []);

    return (
        <section className="mp-progress" role="status" aria-live="polite">
            <div className="mp-progress-head">
                <div className="mp-progress-brand">
                    {platform ? (
                        <img src={platformIcon(platform.id)} alt="" width={36} height={36} />
                    ) : (
                        <span className="mp-mark mp-mark-sm">
                            <Link2 size={16} />
                        </span>
                    )}
                    <div>
                        <strong>{platform ? `正在解析 ${platform.name} 作品…` : "正在解析作品链接…"}</strong>
                        <p className="mp-help">正在提取无水印高清源文件与文案信息</p>
                    </div>
                </div>
                <button type="button" className="mp-ghost-btn" onClick={onCancel}>
                    取消解析
                </button>
            </div>

            <div className="mp-scan-track" aria-hidden="true">
                <div className="mp-scan-beam" />
            </div>

            <div className="mp-stage-list">
                {PARSE_STAGES.map((label, index) => {
                    const done = index < stageIndex;
                    const active = index === stageIndex;
                    return (
                        <div key={label} className="mp-stage-item" data-state={done ? "done" : active ? "active" : "pending"}>
                            <span className="mp-stage-dot">{done ? <Check size={11} /> : active ? <Loader2 size={11} className="mp-spin" /> : index + 1}</span>
                            <span>{label}</span>
                        </div>
                    );
                })}
            </div>
        </section>
    );
}

function ParseForm({ config, refresh, userID }: { config: ParserConfig; refresh: () => void; userID: string }) {
    const { message } = App.useApp();
    const [text, setText] = useState("");
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState("");
    const [work, setWork] = useState<ParsedWork>();
    const active = useRef<AbortController | null>(null);
    const box = useRef<HTMLTextAreaElement>(null);

    const price = config.priceMicrocredits;
    // 仅用于判断余额是否足够以引导充值，余额由平台顶栏统一展示。
    const { account } = useWalletBalance(userID, price > 0);
    const insufficient = account != null && account.availableMicrocredits < price;

    const detected = identifyPlatform(text, config.platforms);
    const platform = detected.platform;
    const invalid = platform?.state === "maintenance" ? `${platform.name}正在维护，请稍后再试` : detected.problem;
    const enabledCount = useMemo(() => config.platforms.filter((p) => p.state === "enabled").length, [config.platforms]);

    useEffect(
        () => () => {
            active.current?.abort();
        },
        [],
    );

    function change(next: string) {
        setText(next);
        setProblem("");
        setWork(undefined);
    }

    function reset() {
        active.current?.abort();
        active.current = null;
        setBusy(false);
        change("");
        box.current?.focus();
    }

    function cancelParse() {
        active.current?.abort();
        active.current = null;
        setBusy(false);
    }

    async function paste() {
        try {
            const content = await navigator.clipboard.readText();
            if (!content.trim()) throw new Error();
            if (content.length > 2048) {
                message.warning("分享内容过长，请单独粘贴链接");
                return;
            }
            if (!active.current) change(content);
        } catch {
            box.current?.focus();
            message.info("请在输入框内长按粘贴，或按 Ctrl / ⌘ + V。");
        }
    }

    async function submit() {
        if (active.current) return;
        if (insufficient) {
            openWorkspaceWallet({ tab: "topup", category: "credits" });
            return;
        }
        if (invalid || !platform) {
            box.current?.focus();
            setProblem(invalid || "请先粘贴作品链接");
            return;
        }
        const controller = new AbortController();
        active.current = controller;
        setProblem("");
        setBusy(true);
        setWork(undefined);
        try {
            const result = await submitMediaParse(text.trim(), price, controller.signal);
            if (!controller.signal.aborted) setWork(result);
        } catch (e) {
            if (!controller.signal.aborted) {
                setProblem(e instanceof Error ? e.message : "解析失败，请稍后重试");
                if (e instanceof ApiError && [409, 403].includes(e.status ?? 0)) refresh();
            }
        } finally {
            if (active.current === controller) {
                active.current = null;
                setBusy(false);
            }
            window.dispatchEvent(new CustomEvent("wallet:updated"));
        }
    }

    const composerState = !text.trim() ? "idle" : invalid ? "error" : platform ? "detected" : "idle";

    return (
        <div className="mp-flow">
            <header className="mp-hero">
                <div className="mp-hero-eyebrow">
                    <span className="mp-live-dot" aria-hidden="true" />
                    <span>{enabledCount > 0 ? `支持 ${enabledCount} 个主流平台 · ` : ""}视频 / 图集 / 实况 / 音频 / 字幕</span>
                </div>
                <div className="mp-hero-heading">
                    <span className="mp-mark" aria-hidden="true">
                        <Link2 size={20} />
                    </span>
                    <h1>素材解析</h1>
                </div>
                <p className="mp-intro">点「分享」→「复制链接」，将链接或整段分享口令粘贴到下方即可提取高清原素材。</p>
            </header>

            <section className="mp-composer" data-state={composerState}>
                <textarea
                    aria-label="作品分享链接或完整分享文案"
                    ref={box}
                    rows={3}
                    maxLength={2048}
                    value={text}
                    readOnly={busy}
                    spellCheck={false}
                    placeholder="粘贴作品链接或整段分享文案（如抖音口令、小红书笔记、B站视频、即梦AI链接…）"
                    onChange={(e) => change(e.target.value)}
                    onKeyDown={(e) => {
                        if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !busy) {
                            e.preventDefault();
                            void submit();
                        }
                    }}
                />
                <div className="mp-composer-dock">
                    <div className="mp-detect" aria-live="polite">
                        {!text.trim() ? (
                            <span className="mp-help">支持提取：视频 · 图集 · 实况照片 · 音频 · 文案 · 字幕</span>
                        ) : invalid ? (
                            <span className="mp-warning">
                                <AlertCircle size={15} />
                                {invalid}
                            </span>
                        ) : (
                            platform && (
                                <div className="mp-detected-group">
                                    <span className="mp-identified">
                                        <img width={18} height={18} src={platformIcon(platform.id)} alt="" />
                                        <span>已识别 · {platform.name}</span>
                                    </span>
                                    <div className="mp-detected-kinds">
                                        {platform.kinds.slice(0, 4).map((kind) => (
                                            <span key={kind} className="mp-kind-chip">
                                                {kind}
                                            </span>
                                        ))}
                                    </div>
                                </div>
                            )
                        )}
                    </div>

                    <div className="mp-composer-actions">
                        {text ? (
                            <button
                                className="mp-ghost-btn"
                                type="button"
                                disabled={busy}
                                onClick={() => {
                                    change("");
                                    box.current?.focus();
                                }}
                            >
                                <X size={14} />
                                <span>清空</span>
                            </button>
                        ) : (
                            <button className="mp-ghost-btn" type="button" onClick={() => void paste()}>
                                <ClipboardPaste size={14} />
                                <span>一键粘贴</span>
                            </button>
                        )}

                        <button type="button" className="mp-primary" aria-busy={busy} disabled={busy || Boolean(text.trim() && invalid)} onClick={() => void submit()}>
                            {busy ? (
                                <>
                                    <Loader2 size={15} className="mp-spin" />
                                    <span>正在解析…</span>
                                </>
                            ) : insufficient ? (
                                "积分不足，去充值"
                            ) : price > 0 ? (
                                `立即解析 · ${parseCredits(price)} 积分`
                            ) : (
                                "免费解析"
                            )}
                        </button>
                    </div>
                </div>
            </section>

            <div className="mp-subline">
                <span className="mp-help">{price > 0 ? "每次解析成功后扣费，失败不扣费" : "当前免费使用"}</span>
            </div>

            {problem && (
                <div className="mp-alert" role="alert">
                    <AlertCircle size={16} />
                    <span>{problem}</span>
                    <button type="button" className="mp-icon-btn" aria-label="关闭错误提示" onClick={() => setProblem("")}>
                        <X size={14} />
                    </button>
                </div>
            )}

            {busy && <ParsingProgress platform={platform} onCancel={cancelParse} />}

            {work && <MediaParseResult work={work} onReset={reset} />}

            {!work && !busy && <PlatformsShowcase platforms={config.platforms} />}
        </div>
    );
}

export default function MediaParsePage() {
    const query = useQuery(mediaParseQuery);
    const userID = useUserStore((s) => s.user?.id);
    return (
        <WorkspacePage className="mp-page">
            <div className="mp-wrap">
                {query.isLoading ? (
                    <div className="mp-center-state">
                        <Spin />
                    </div>
                ) : query.isError && !query.data ? (
                    <div className="mp-empty-box" role="alert">
                        <p>{query.error.message}</p>
                        <Button onClick={() => void query.refetch()}>重新加载</Button>
                    </div>
                ) : query.data?.enabled && userID ? (
                    <ParseForm key={userID} config={query.data} refresh={() => void query.refetch()} userID={userID} />
                ) : (
                    <div className="mp-empty-box">
                        <span className="mp-mark" aria-hidden="true">
                            <Link2 size={20} />
                        </span>
                        <h1>素材解析暂未开放</h1>
                        <p className="mp-intro">请稍后再来。</p>
                    </div>
                )}
            </div>
        </WorkspacePage>
    );
}
