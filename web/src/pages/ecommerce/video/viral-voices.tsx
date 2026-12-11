import { useNativeDropState } from "@/hooks/use-native-drop-state";
import { Button, Switch } from "antd";
import { Check, Link2, Music2, Pause, Play, X } from "lucide-react";
import { useEffect, useRef, useState, type DragEvent } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { resourceFileUrl } from "@/services/api/resources";
import type { ViralVoiceBinding } from "@/services/api/viral-plan";
import type { EcommerceVideoState } from "./use-ecommerce-video";
import type { ViralPlan } from "./use-viral-plan";
import type { MaterialSlot } from "./video-kinds";
import { useViralMedia, type ViralMedia } from "./viral-script-panel";

const VOICE_ROLES = ["旁白", "主播", "配角"] as const;

function clock(ms?: number) {
    if (!ms) return "";
    const s = Math.round(ms / 1000);
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

function stop(event: DragEvent) {
    event.preventDefault();
    event.stopPropagation();
}

/** 参考音色：列表（@音频N、试听、时长、移除）+ 多段时的音色与图片绑定 + 上传条。 */
export function ViralVoices({ state, slot, p }: { state: EcommerceVideoState; slot: MaterialSlot; p: ViralPlan }) {
    const input = useRef<HTMLInputElement>(null);
    const player = useRef<HTMLAudioElement | null>(null);
    const [playing, setPlaying] = useState("");
    const [dragging, setDragging] = useNativeDropState();
    const [binding, setBinding] = useState(false);
    const media = useViralMedia(p);
    const items = state.slotImages(slot.key).filter((image) => image.category === slot.category);
    const full = items.length >= slot.max;
    const labelOf = (resourceId: string) => media.voices.find((v) => v.resourceId === resourceId)?.label || "";
    useEffect(() => {
        const audio = new Audio();
        audio.preload = "none";
        audio.onended = () => setPlaying("");
        audio.onerror = () => setPlaying("");
        player.current = audio;
        return () => {
            audio.pause();
            audio.removeAttribute("src");
            player.current = null;
        };
    }, []);
    const toggle = (resourceId: string) => {
        const audio = player.current;
        if (!audio) return;
        if (playing === resourceId) {
            audio.pause();
            setPlaying("");
            return;
        }
        audio.pause();
        audio.src = resourceFileUrl(resourceId);
        setPlaying(resourceId);
        void audio.play().catch(() => setPlaying(""));
    };
    const remove = (id: string, resourceId: string) => {
        if (playing && playing === resourceId) {
            player.current?.pause();
            setPlaying("");
        }
        state.removeImage(id);
    };
    return (
        <div className="vp-voices">
            {items.length ? (
                <ul>
                    {items.map((voice) => {
                        const label = voice.resourceId && !voice.error ? labelOf(voice.resourceId) : "";
                        const on = Boolean(voice.resourceId) && playing === voice.resourceId;
                        return (
                            <li key={voice.id} className={voice.error ? "is-error" : undefined} title={voice.error || voice.name}>
                                {label ? <span className="vp-voice-tag">@{label}</span> : null}
                                <button type="button" className="vp-voice-play-btn" disabled={!voice.resourceId} aria-pressed={on} aria-label={`${on ? "暂停" : "试听"} ${voice.name}`} onClick={() => toggle(voice.resourceId)}>
                                    {on ? <Pause size={12} fill="currentColor" /> : <Play size={12} fill="currentColor" />}
                                </button>
                                <span className="vp-voice-name">{voice.name}</span>
                                <small>{voice.progress !== undefined ? `${Math.round(voice.progress * 100)}%` : voice.error ? "上传失败" : clock(voice.durationMs)}</small>
                                <button type="button" className="vp-voice-remove" onClick={() => remove(voice.id, voice.resourceId)}>
                                    移除
                                </button>
                            </li>
                        );
                    })}
                </ul>
            ) : null}
            {media.voices.length > 0 ? (
                <div className="vp-bind-row">
                    <button type="button" className="vp-bind-btn" onClick={() => setBinding(true)}>
                        <Link2 size={13} /> 设置音色与图片绑定
                    </button>
                    <BindingSummary bindings={p.options.bindings} voices={media.voices} images={media.images} />
                </div>
            ) : null}
            {!full ? (
                <button
                    type="button"
                    className={`vp-voice-upload${dragging ? " is-dragging" : ""}`}
                    onClick={() => input.current?.click()}
                    onDragEnter={(e) => {
                        stop(e);
                        setDragging(true);
                    }}
                    onDragOver={stop}
                    onDragLeave={(e) => {
                        stop(e);
                        setDragging(false);
                    }}
                    onDrop={(e) => {
                        stop(e);
                        setDragging(false);
                        void state.addImageFiles(slot, Array.from(e.dataTransfer.files));
                    }}
                >
                    <Music2 size={18} strokeWidth={1.7} />
                    <strong>{items.length ? "再传一段参考音色" : "点击上传参考音色"}</strong>
                    <small>mp3 / wav · 可多选</small>
                </button>
            ) : null}
            <input
                ref={input}
                hidden
                type="file"
                accept="audio/*,.mp3,.wav,.m4a"
                multiple={slot.max > 1}
                onChange={(event) => {
                    void state.addImageFiles(slot, Array.from(event.target.files || []));
                    event.target.value = "";
                }}
            />
            <VoiceBindingModal open={binding} bindings={p.options.bindings} voices={media.voices} images={media.images} onClose={() => setBinding(false)} onSave={(bindings) => p.patch({ bindings })} />
        </div>
    );
}

/** 绑定摘要：「主播 @音频1 · 1 张」带缩略图、默认音色、未绑定且不会被用到的音色提示。 */
function BindingSummary({ bindings, voices, images }: { bindings: ViralVoiceBinding[]; voices: ViralMedia[]; images: ViralMedia[] }) {
    const parts = voices.map((v) => ({ voice: v, binding: bindings.find((b) => b.audioResourceId === v.resourceId) }));
    const bound = parts.filter((x) => x.binding?.imageResourceIds.length);
    const def = parts.find((x) => x.binding?.default);
    const idle = parts.filter((x) => !x.binding?.imageResourceIds.length && !x.binding?.default);
    return (
        <div className="vp-bind-summary">
            {bound.map(({ voice, binding }) => (
                <span key={voice.resourceId} className="vp-bind-item">
                    {binding!.role} @{voice.label} · {binding!.imageResourceIds.length} 张
                    <span className="vp-bind-thumbs" aria-hidden>
                        {binding!.imageResourceIds.slice(0, 3).map((id) => (images.some((i) => i.resourceId === id) ? <img key={id} src={resourceFileUrl(id)} alt="" /> : null))}
                    </span>
                </span>
            ))}
            {def ? (
                <span className="vp-bind-item">
                    默认 @{def.voice.label}
                    {def.binding?.role && def.binding.role !== "旁白" ? `（${def.binding.role}）` : ""}
                </span>
            ) : null}
            {idle.length ? (
                <span className="vp-bind-item is-warn">
                    {idle.map((x) => "@" + x.voice.label).join("、")} 未绑定，有 {idle.length} 段音色不会被用到
                </span>
            ) : null}
        </div>
    );
}

/** 「音色与图片绑定」弹窗：左侧选音色，右侧选角色、默认音色与出镜图片（一张图只归一段音色）。 */
function VoiceBindingModal({ open, bindings, voices, images, onClose, onSave }: { open: boolean; bindings: ViralVoiceBinding[]; voices: ViralMedia[]; images: ViralMedia[]; onClose: () => void; onSave: (bindings: ViralVoiceBinding[]) => void }) {
    const [draft, setDraft] = useState<ViralVoiceBinding[]>([]);
    const [active, setActive] = useState("");
    useEffect(() => {
        if (!open) return;
        setDraft(voices.map((v) => bindings.find((b) => b.audioResourceId === v.resourceId) || { audioResourceId: v.resourceId, role: "旁白", default: false, imageResourceIds: [] }));
        setActive(voices[0]?.resourceId || "");
        // 每次打开从当前绑定开始编辑。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open]);
    const current = draft.find((b) => b.audioResourceId === active);
    const label = voices.find((v) => v.resourceId === active)?.label || "";
    const update = (fn: (b: ViralVoiceBinding) => ViralVoiceBinding) => setDraft((all) => all.map((b) => (b.audioResourceId === active ? fn(b) : b)));
    // 一张图只能归一段音色：选给当前音色时从其他音色移除。
    const assign = (ids: string[]) => setDraft((all) => all.map((b) => (b.audioResourceId === active ? { ...b, imageResourceIds: ids } : { ...b, imageResourceIds: b.imageResourceIds.filter((id) => !ids.includes(id)) })));
    const toggleImage = (id: string) => {
        if (!current) return;
        assign(current.imageResourceIds.includes(id) ? current.imageResourceIds.filter((x) => x !== id) : [...current.imageResourceIds, id]);
    };
    const setDefault = (on: boolean) =>
        setDraft((all) => {
            if (on) return all.map((b) => ({ ...b, default: b.audioResourceId === active }));
            // 必须保留一段默认音色：关掉当前时交给下一段。
            const next = all.find((b) => b.audioResourceId !== active);
            return all.map((b) => ({ ...b, default: next ? b.audioResourceId === next.audioResourceId : true }));
        });
    const owner = (id: string) => draft.find((b) => b.audioResourceId !== active && b.imageResourceIds.includes(id));
    return (
        <AppModal open={open} onCancel={onClose} width={780} footer={null} flush title={null} closable={false} centered className="vp-bind-modal">
            <div className="vp-bind">
                <header className="vp-bind-head">
                    <div>
                        <h2>音色与图片绑定</h2>
                        <p>先选一段音色，再勾选它出镜的图片；没指定音色的镜头用默认音色</p>
                    </div>
                    <button type="button" className="vp-icon-btn is-round" aria-label="关闭" onClick={onClose}>
                        <X size={16} />
                    </button>
                </header>
                <div className="vp-bind-body">
                    <ul className="vp-bind-voices" role="tablist" aria-label="参考音色">
                        {draft.map((b) => {
                            const v = voices.find((x) => x.resourceId === b.audioResourceId);
                            if (!v) return null;
                            return (
                                <li key={b.audioResourceId}>
                                    <button type="button" role="tab" aria-selected={b.audioResourceId === active} onClick={() => setActive(b.audioResourceId)}>
                                        <span>
                                            <span className="vp-voice-tag">@{v.label}</span>
                                            <strong>{v.name}</strong>
                                        </span>
                                        <small>
                                            {b.role} · {b.imageResourceIds.length ? `绑定 ${b.imageResourceIds.length} 张` : "未绑定"}
                                            {b.default ? " · 默认" : ""}
                                        </small>
                                    </button>
                                </li>
                            );
                        })}
                    </ul>
                    {current ? (
                        <div className="vp-bind-main">
                            <div className="vp-bind-tools">
                                <span>角色</span>
                                <div className="vp-chips" role="radiogroup" aria-label="角色">
                                    {VOICE_ROLES.map((r) => (
                                        <button key={r} type="button" role="radio" aria-checked={current.role === r} onClick={() => update((b) => ({ ...b, role: r }))}>
                                            {r}
                                        </button>
                                    ))}
                                </div>
                                <label className="vp-bind-default">
                                    <Switch size="small" checked={current.default} disabled={current.default && draft.length < 2} onChange={setDefault} />
                                    设为默认
                                </label>
                            </div>
                            {images.length ? (
                                <ul className="vp-bind-images">
                                    {images.map((img) => {
                                        const on = current.imageResourceIds.includes(img.resourceId);
                                        const other = owner(img.resourceId);
                                        const otherLabel = other ? voices.find((v) => v.resourceId === other.audioResourceId)?.label : "";
                                        return (
                                            <li key={img.resourceId}>
                                                <button type="button" aria-pressed={on} onClick={() => toggleImage(img.resourceId)} title={otherLabel ? `已绑定 @${otherLabel}，勾选后改绑到 @${label}` : undefined}>
                                                    <img src={resourceFileUrl(img.resourceId)} alt={img.name} />
                                                    <span className="vp-bind-check">{on ? <Check size={12} strokeWidth={3} /> : null}</span>
                                                    {otherLabel ? <span className="vp-bind-owner">@{otherLabel}</span> : null}
                                                    <span className="vp-bind-label">@{img.label}</span>
                                                </button>
                                            </li>
                                        );
                                    })}
                                </ul>
                            ) : (
                                <p className="vp-muted vp-bind-empty">先上传商品图，才能把音色绑定到出镜人物或商品。</p>
                            )}
                        </div>
                    ) : null}
                </div>
                <footer className="vp-bind-foot">
                    <Button size="small" disabled={!images.length} onClick={() => assign(images.map((i) => i.resourceId))}>
                        全选
                    </Button>
                    <Button size="small" onClick={() => assign([])}>
                        清空
                    </Button>
                    <span>
                        @{label} 已选 {current?.imageResourceIds.length || 0} 张
                    </span>
                    <Button
                        type="primary"
                        shape="round"
                        className="vp-bind-done"
                        onClick={() => {
                            onSave(draft);
                            onClose();
                        }}
                    >
                        完成
                    </Button>
                </footer>
            </div>
        </AppModal>
    );
}
