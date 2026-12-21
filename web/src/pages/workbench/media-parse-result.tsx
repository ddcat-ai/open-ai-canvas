import { App, Button, Image } from "antd";
import { Check, CheckCircle2, Copy, Download, FileText, ImageIcon, Music, Play, RotateCcw, Subtitles } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { parseCredits, toSRT } from "@/lib/media-parse";
import type { ParsedMedia, ParsedWork, Subtitle } from "@/services/api/media-parse";
import { saveAs } from "file-saver";

function formatClock(seconds: number) {
    const total = Math.max(0, Math.floor(seconds));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const pad = (n: number) => String(n).padStart(2, "0");
    return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

function CopyAction({ value, label, variant = "default" }: { value: string; label: string; variant?: "default" | "darkroom" | "compact" }) {
    const { message } = App.useApp();
    const [copied, setCopied] = useState(false);
    const timer = useRef<number | null>(null);

    useEffect(
        () => () => {
            if (timer.current != null) window.clearTimeout(timer.current);
        },
        [],
    );

    async function copy() {
        try {
            await navigator.clipboard.writeText(value);
            setCopied(true);
            message.success(`已复制${label}`);
            if (timer.current != null) window.clearTimeout(timer.current);
            timer.current = window.setTimeout(() => setCopied(false), 1600);
        } catch {
            message.error("浏览器未允许复制，请长按或选中文字复制。");
        }
    }

    return (
        <button type="button" className={`mp-action-btn is-${variant}`} onClick={() => void copy()}>
            {copied ? <Check size={14} /> : <Copy size={14} />}
            <span>{copied ? "已复制" : variant === "compact" ? "复制" : `复制${label}`}</span>
        </button>
    );
}

function DownloadLink({ url, label, variant = "default" }: { url: string; label: string; variant?: "default" | "darkroom-primary" | "darkroom-ghost" }) {
    return (
        <a className={`mp-dl-btn is-${variant}`} href={url} download target="_blank" rel="noopener noreferrer">
            <Download size={14} />
            <span>{label}</span>
        </a>
    );
}

function PhotoCard({ item, index }: { item: ParsedMedia; index: number }) {
    const [failed, setFailed] = useState(false);
    const [liveOpen, setLiveOpen] = useState(false);
    const hasLive = Boolean(item.liveUrl);
    const title = hasLive ? `实况照片 ${index + 1}` : `图片 ${index + 1}`;

    return (
        <article className="mp-photo-card">
            <div className="mp-photo-stage">
                {hasLive && (
                    <button type="button" className="mp-live-pill" aria-pressed={liveOpen} onClick={() => setLiveOpen((open) => !open)}>
                        <Play size={11} />
                        <span>{liveOpen ? "返回静态图" : "LIVE 实况"}</span>
                    </button>
                )}

                {liveOpen && item.liveUrl ? (
                    <video controls playsInline autoPlay loop preload="metadata" src={item.liveUrl} className="mp-photo-live" />
                ) : failed ? (
                    <div className="mp-media-fallback">
                        <p className="mp-help">无法预览，请直接下载查看。</p>
                    </div>
                ) : (
                    <Image alt={title} src={item.url} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} />
                )}
            </div>

            <div className="mp-photo-foot">
                <DownloadLink url={liveOpen && item.liveUrl ? item.liveUrl : item.url} label={liveOpen && item.liveUrl ? "下载实况视频" : "下载原图"} />
                <CopyAction value={liveOpen && item.liveUrl ? item.liveUrl : item.url} label="链接" variant="compact" />
            </div>
        </article>
    );
}

type InspectorTabKey = "copy" | "subtitles" | "audio" | "cover";

function InspectorPanel({
    text,
    subtitles,
    audios,
    covers,
    previewAudio,
    onSaveText,
}: {
    text: string;
    subtitles: Subtitle[];
    audios: ParsedMedia[];
    covers: ParsedMedia[];
    previewAudio: boolean;
    onSaveText: (content: string, extension: string) => void;
}) {
    const caption = useMemo(() => subtitles.map((s) => s.text).join("\n"), [subtitles]);
    const tabs = useMemo(() => {
        const list: Array<{ key: InspectorTabKey; label: string }> = [];
        if (text) list.push({ key: "copy", label: "作品文案" });
        if (subtitles.length > 0) list.push({ key: "subtitles", label: `字幕 · ${subtitles.length}` });
        if (audios.length > 0) list.push({ key: "audio", label: `音频 · ${audios.length}` });
        if (covers.length > 0) list.push({ key: "cover", label: covers.length > 1 ? `封面 · ${covers.length}` : "封面原图" });
        return list;
    }, [text, subtitles.length, audios.length, covers.length]);

    const [activeTab, setActiveTab] = useState<InspectorTabKey>(tabs[0]?.key ?? "copy");
    const [failedCovers, setFailedCovers] = useState<Record<string, boolean>>({});
    const currentTab = tabs.some((t) => t.key === activeTab) ? activeTab : tabs[0]?.key;

    if (!tabs.length || !currentTab) return null;

    return (
        <div className="mp-inspector-tabs">
            <div className="mp-tablist" role="tablist" aria-label="解析附属内容">
                {tabs.map((tab) => (
                    <button key={tab.key} type="button" role="tab" aria-selected={currentTab === tab.key} className="mp-tab-btn" onClick={() => setActiveTab(tab.key)}>
                        {tab.key === "copy" && <FileText size={13} />}
                        {tab.key === "subtitles" && <Subtitles size={13} />}
                        {tab.key === "audio" && <Music size={13} />}
                        {tab.key === "cover" && <ImageIcon size={13} />}
                        <span>{tab.label}</span>
                    </button>
                ))}
            </div>

            {currentTab === "copy" && text && (
                <div className="mp-tab-panel" role="tabpanel">
                    <div className="mp-copy-box">{text}</div>
                    <div className="mp-panel-actions">
                        <CopyAction value={text} label="文案" />
                        <button type="button" className="mp-action-btn is-default" onClick={() => onSaveText(text, "txt")}>
                            <Download size={14} />
                            <span>下载 TXT</span>
                        </button>
                    </div>
                </div>
            )}

            {currentTab === "subtitles" && subtitles.length > 0 && (
                <div className="mp-tab-panel" role="tabpanel">
                    <div className="mp-subtitle-list">
                        {subtitles.map((sub, i) => (
                            <div key={`${sub.start}-${i}`} className="mp-subtitle-row">
                                <span className="mp-subtitle-time">{formatClock(sub.start)}</span>
                                <span>{sub.text}</span>
                            </div>
                        ))}
                    </div>
                    <div className="mp-panel-actions">
                        <CopyAction value={caption} label="字幕" />
                        <button type="button" className="mp-action-btn is-default" onClick={() => onSaveText(toSRT(subtitles), "srt")}>
                            <Download size={14} />
                            <span>下载 SRT</span>
                        </button>
                    </div>
                </div>
            )}

            {currentTab === "audio" && audios.length > 0 && (
                <div className="mp-tab-panel" role="tabpanel">
                    <div className="mp-audio-list">
                        {audios.map((audio, i) => (
                            <div key={audio.url} className="mp-audio-card">
                                <div className="mp-audio-head">
                                    <strong>{previewAudio ? `试听片段 ${i + 1}` : `音频 ${i + 1}`}</strong>
                                    <Music size={14} />
                                </div>
                                <audio controls preload="none" src={audio.url} />
                                {previewAudio ? (
                                    <p className="mp-help">来源平台仅提供试听片段，无法下载完整音频。</p>
                                ) : (
                                    <div className="mp-panel-actions">
                                        <DownloadLink url={audio.url} label="下载音频" />
                                        <CopyAction value={audio.url} label="链接" variant="compact" />
                                    </div>
                                )}
                            </div>
                        ))}
                    </div>
                </div>
            )}

            {currentTab === "cover" && covers.length > 0 && (
                <div className="mp-tab-panel" role="tabpanel">
                    <div className="mp-cover-list">
                        {covers.map((cover, i) => (
                            <div key={cover.url} className="mp-cover-card">
                                {failedCovers[cover.url] ? (
                                    <p className="mp-help">无法预览封面，请直接下载查看。</p>
                                ) : (
                                    <Image alt={`封面 ${i + 1}`} src={cover.url} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailedCovers((prev) => ({ ...prev, [cover.url]: true }))} />
                                )}
                                <div className="mp-panel-actions">
                                    <DownloadLink url={cover.url} label="下载封面" />
                                    <CopyAction value={cover.url} label="链接" variant="compact" />
                                </div>
                            </div>
                        ))}
                    </div>
                </div>
            )}
        </div>
    );
}

// Browser-only archive. Never proxy external downloads or buffer an unbounded gallery.
async function saveAlbum(images: ParsedMedia[], name: string) {
    const { zipSync } = await import("fflate");
    const entries: Record<string, Uint8Array> = {};
    let remaining = 64 * 1024 * 1024;
    for (const [i, image] of images.entries()) {
        const response = await fetch(image.url, { credentials: "omit", referrerPolicy: "no-referrer", signal: AbortSignal.timeout(20000) });
        const mime = response.headers.get("content-type")?.split(";")[0]?.toLowerCase() || "";
        const ext = ({ "image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/avif": "avif", "image/gif": "gif" } as Record<string, string>)[mime];
        if (!response.ok || !response.body || !ext || Number(response.headers.get("content-length")) > remaining) {
            await response.body?.cancel();
            throw new Error();
        }
        const reader = response.body.getReader();
        const blocks: Uint8Array[] = [];
        let size = 0;
        while (true) {
            const { value, done } = await reader.read();
            if (done) break;
            remaining -= value.byteLength;
            if (remaining < 0) {
                await reader.cancel();
                throw new Error();
            }
            size += value.byteLength;
            blocks.push(value);
        }
        if (!size) throw new Error();
        const data = new Uint8Array(size);
        let offset = 0;
        for (const block of blocks) {
            data.set(block, offset);
            offset += block.byteLength;
        }
        entries[String(i + 1).padStart(3, "0") + "." + ext] = data;
    }
    saveAs(new Blob([new Uint8Array(zipSync(entries, { level: 0 }))], { type: "application/zip" }), name + ".zip");
}

export function MediaParseResult({ work, onReset }: { work: ParsedWork; onReset?: () => void }) {
    const [zipping, setZipping] = useState(false);
    const [zipFailed, setZipFailed] = useState(false);
    const [videoIndex, setVideoIndex] = useState(0);
    const [audioIndex, setAudioIndex] = useState(0);
    const [failedUrls, setFailedUrls] = useState<Record<string, boolean>>({});

    const videos = useMemo(() => work.items.filter((i) => i.kind === "video"), [work.items]);
    const images = useMemo(() => work.items.filter((i) => i.kind === "image"), [work.items]);
    const covers = useMemo(() => work.items.filter((i) => i.kind === "cover"), [work.items]);
    const audios = useMemo(() => work.items.filter((i) => i.kind === "audio"), [work.items]);
    const liveCount = useMemo(() => images.filter((i) => Boolean(i.liveUrl)).length, [images]);

    const name = (work.title || work.platform).slice(0, 48).replace(/[\\/:*?"<>|]/g, "_");
    const text = work.description || work.title;
    const subtitles = work.subtitles ?? [];
    const metaLine = [work.platform, work.author, work.authorId].filter(Boolean).join(" · ");

    const hasSplitStage = videos.length > 0 || (audios.length > 0 && images.length === 0);
    const activeVideo = videos[videoIndex] ?? videos[0];
    const activeAudio = audios[audioIndex] ?? audios[0];
    const primaryCover = covers[0];

    async function pack() {
        setZipping(true);
        setZipFailed(false);
        try {
            await saveAlbum(images, name);
        } catch {
            setZipFailed(true);
        } finally {
            setZipping(false);
        }
    }

    function saveText(content: string, extension: string) {
        saveAs(new Blob([content], { type: "text/plain;charset=utf-8" }), `${name}.${extension}`);
    }

    function markFailed(url: string) {
        setFailedUrls((prev) => ({ ...prev, [url]: true }));
    }

    return (
        <section className="mp-result" aria-label="解析结果">
            <div className="mp-result-ribbon" role="status">
                <div className="mp-result-ribbon-left">
                    <span className="mp-done-tag">
                        <CheckCircle2 size={15} />
                        <span>解析成功</span>
                    </span>
                    <span className="mp-charge-pill">{work.chargedMicrocredits ? `已扣除 ${parseCredits(work.chargedMicrocredits)} 积分` : "本次未扣积分"}</span>
                </div>
                <div className="mp-result-ribbon-right">
                    <span className="mp-help">直链具时效性，请及时下载保存</span>
                    {onReset && (
                        <button type="button" className="mp-ghost-btn mp-reset-btn" onClick={onReset}>
                            <RotateCcw size={13} />
                            <span>解析新链接</span>
                        </button>
                    )}
                </div>
            </div>

            {hasSplitStage && (
                <div className="mp-studio-split">
                    <div className="mp-darkroom">
                        <div className="mp-darkroom-head">
                            <span className="mp-darkroom-badge">
                                <span className="mp-darkroom-dot" aria-hidden="true" />
                                {activeVideo ? (videos.length > 1 ? `视频 ${videoIndex + 1} / ${videos.length}` : "高清原视频") : work.preview ? "试听片段" : audios.length > 1 ? `音频 ${audioIndex + 1} / ${audios.length}` : "无损音频"}
                            </span>

                            {activeVideo && videos.length > 1 && (
                                <div className="mp-darkroom-switcher">
                                    {videos.map((v, idx) => (
                                        <button key={v.url} type="button" aria-pressed={idx === videoIndex} onClick={() => setVideoIndex(idx)}>
                                            {idx + 1}
                                        </button>
                                    ))}
                                </div>
                            )}
                            {!activeVideo && audios.length > 1 && (
                                <div className="mp-darkroom-switcher">
                                    {audios.map((a, idx) => (
                                        <button key={a.url} type="button" aria-pressed={idx === audioIndex} onClick={() => setAudioIndex(idx)}>
                                            {idx + 1}
                                        </button>
                                    ))}
                                </div>
                            )}
                        </div>

                        <div className="mp-darkroom-media">
                            {activeVideo ? (
                                failedUrls[activeVideo.url] ? (
                                    <div className="mp-darkroom-fallback">
                                        <p>视频无法在线预览，请点击下方直接下载。</p>
                                    </div>
                                ) : (
                                    <video key={activeVideo.url} controls playsInline preload="metadata" poster={primaryCover?.url} src={activeVideo.url} onError={() => markFailed(activeVideo.url)} />
                                )
                            ) : activeAudio ? (
                                <div className="mp-darkroom-audio">
                                    {primaryCover && !failedUrls[primaryCover.url] ? (
                                        <img src={primaryCover.url} alt="" referrerPolicy="no-referrer" className="mp-darkroom-cover" onError={() => markFailed(primaryCover.url)} />
                                    ) : (
                                        <span className="mp-darkroom-disc" aria-hidden="true">
                                            <Music size={28} />
                                        </span>
                                    )}
                                    {failedUrls[activeAudio.url] ? (
                                        <p className="mp-darkroom-hint">无法在线播放，{work.preview ? "请在原平台试听。" : "请尝试直接下载。"}</p>
                                    ) : (
                                        <audio key={activeAudio.url} controls preload="metadata" src={activeAudio.url} onError={() => markFailed(activeAudio.url)} />
                                    )}
                                </div>
                            ) : null}
                        </div>

                        <div className="mp-darkroom-actions">
                            {activeVideo ? (
                                <>
                                    <DownloadLink url={activeVideo.url} label="下载原视频" variant="darkroom-primary" />
                                    <CopyAction value={activeVideo.url} label="直链" variant="darkroom" />
                                    {primaryCover && <DownloadLink url={primaryCover.url} label="下载封面" variant="darkroom-ghost" />}
                                </>
                            ) : activeAudio ? (
                                work.preview ? (
                                    <span className="mp-darkroom-hint">来源平台仅提供试听片段，无法下载完整音频。</span>
                                ) : (
                                    <>
                                        <DownloadLink url={activeAudio.url} label="下载音频" variant="darkroom-primary" />
                                        <CopyAction value={activeAudio.url} label="直链" variant="darkroom" />
                                        {primaryCover && <DownloadLink url={primaryCover.url} label="下载封面" variant="darkroom-ghost" />}
                                    </>
                                )
                            ) : null}
                        </div>
                    </div>

                    <div className="mp-inspector">
                        <div className="mp-inspector-head">
                            <span className="mp-help">{metaLine}</span>
                            <h2>{work.title || "解析结果"}</h2>
                        </div>

                        {text || subtitles.length > 0 || (activeVideo && audios.length > 0) || covers.length > 0 ? (
                            <InspectorPanel text={text} subtitles={subtitles} audios={activeVideo ? audios : []} covers={covers} previewAudio={work.preview} onSaveText={saveText} />
                        ) : (
                            <p className="mp-help">已提取高清媒体直链，可在左侧直接预览或下载到设备。</p>
                        )}
                    </div>
                </div>
            )}

            {images.length > 0 && (
                <div className="mp-gallery-card">
                    <div className="mp-gallery-head">
                        <div className="mp-gallery-title">
                            {!hasSplitStage && <span className="mp-help">{metaLine}</span>}
                            <h2>{!hasSplitStage ? work.title || "解析结果" : `图集素材 · ${images.length} 张`}</h2>
                            <span className="mp-help">
                                共 {images.length} 张高清原图{liveCount > 0 ? `（含 ${liveCount} 张实况）` : ""}
                            </span>
                        </div>
                        {images.length > 1 && (
                            <Button type="primary" loading={zipping} icon={<Download size={14} />} onClick={() => void pack()}>
                                打包下载 {images.length} 张图片
                            </Button>
                        )}
                    </div>

                    {zipFailed && (
                        <p role="alert" className="mp-warning">
                            来源平台限制读取或图片总量超过 64 MB，无法打包，请逐张下载。
                        </p>
                    )}

                    <Image.PreviewGroup>
                        <div className="mp-gallery-grid">
                            {images.map((item, index) => (
                                <PhotoCard key={item.url} item={item} index={index} />
                            ))}
                        </div>
                    </Image.PreviewGroup>
                </div>
            )}

            {!hasSplitStage && (text || subtitles.length > 0 || audios.length > 0 || covers.length > 0) && (
                <div className="mp-extra-card">
                    {images.length === 0 && (
                        <div className="mp-inspector-head">
                            <span className="mp-help">{metaLine}</span>
                            <h2>{work.title || "解析结果"}</h2>
                        </div>
                    )}
                    <InspectorPanel text={text} subtitles={subtitles} audios={audios} covers={covers} previewAudio={work.preview} onSaveText={saveText} />
                </div>
            )}
        </section>
    );
}
