import { Button, Popover } from "antd";
import { Check, FolderOpen, Music2, Pause, Play, Plus } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { AntTooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { VOICE_PRESETS, voicePresetDisabledReason, voicePresetUrl, type VoicePreset } from "./voice-presets";
import "./voice-preset-library.css";

type VoiceFilter = "all" | VoicePreset["gender"];
const VOICE_FILTERS: { value: VoiceFilter; label: string }[] = [
    { value: "all", label: "全部" },
    { value: "female", label: "女声" },
    { value: "male", label: "男声" },
];

export function VoicePresetLibrary({
    children,
    remainingSlots,
    remainingMs,
    selectedNames,
    onAdd,
    onPersonalLibrary,
}: {
    children: ReactNode;
    remainingSlots: number;
    remainingMs: number;
    selectedNames: readonly string[];
    onAdd: (preset: VoicePreset) => Promise<boolean>;
    onPersonalLibrary: () => void;
}) {
    const [open, setOpen] = useState(false);
    const [playing, setPlaying] = useState("");
    const [adding, setAdding] = useState("");
    const [error, setError] = useState("");
    const [filter, setFilter] = useState<VoiceFilter>("all");
    const audio = useRef<HTMLAudioElement | null>(null);
    const locked = useRef(false);
    const trigger = useRef<HTMLElement | null>(null);
    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            setOpen(false);
            audio.current?.pause();
            setPlaying("");
            trigger.current?.focus();
        };
        document.addEventListener("keydown", onKeyDown);
        return () => document.removeEventListener("keydown", onKeyDown);
    }, [open]);
    useEffect(() => {
        const player = new Audio();
        player.preload = "none";
        player.onended = () => setPlaying("");
        player.onerror = () => {
            setPlaying("");
            setError("音色试听加载失败，请重试。");
        };
        audio.current = player;
        return () => {
            player.pause();
            player.removeAttribute("src");
            player.onended = null;
            player.onerror = null;
            audio.current = null;
        };
    }, []);
    const toggle = async (preset: VoicePreset) => {
        const player = audio.current;
        if (!player) return;
        setError("");
        if (playing === preset.id) {
            player.pause();
            setPlaying("");
            return;
        }
        player.pause();
        player.src = voicePresetUrl(preset);
        setPlaying(preset.id);
        try {
            await player.play();
        } catch (e) {
            if (e instanceof DOMException && e.name === "AbortError") return;
            setPlaying("");
            setError("音色试听未能播放，请重试。");
        }
    };
    const add = async (preset: VoicePreset) => {
        if (locked.current || voicePresetDisabledReason(preset, remainingSlots, remainingMs, selectedNames)) return;
        locked.current = true;
        setAdding(preset.id);
        setError("");
        try {
            if (!(await onAdd(preset))) setError("音色未添加，请检查数量、时长限制或上传状态。");
        } catch (e) {
            setError(e instanceof Error ? e.message : "音色添加失败，请重试。");
        } finally {
            locked.current = false;
            setAdding("");
        }
    };
    return (
        <Popover
            open={open}
            onOpenChange={(value) => {
                if (value) trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
                setOpen(value);
                if (!value) {
                    audio.current?.pause();
                    setPlaying("");
                }
            }}
            trigger="click"
            placement="rightBottom"
            arrow={false}
            classNames={{ root: "app-user-overlays vp-voice-popover" }}
            content={
                <div className="vp-voice-library">
                    <header>
                        <span className="vp-voice-badge" aria-hidden="true">
                            <Music2 size={15} />
                        </span>
                        <div>
                            <strong>推荐音色</strong>
                            <small>AI 合成 · 先试听，再添加为参考音色</small>
                        </div>
                    </header>
                    <div className="vp-voice-filter" role="group" aria-label="按性别筛选音色">
                        {VOICE_FILTERS.map((item) => (
                            <button key={item.value} type="button" aria-pressed={filter === item.value} onClick={() => setFilter(item.value)}>
                                {item.label}
                            </button>
                        ))}
                    </div>
                    <ul className="vp-voice-list">
                        {VOICE_PRESETS.filter((preset) => filter === "all" || preset.gender === filter).map((preset) => {
                            const reason = voicePresetDisabledReason(preset, remainingSlots, remainingMs, selectedNames);
                            const selected = reason === "这段音色已添加";
                            const isPlaying = playing === preset.id;
                            return (
                                <li key={preset.id} className="vp-voice-item" data-gender={preset.gender} data-playing={isPlaying} data-selected={selected}>
                                    <button type="button" className="vp-voice-play" aria-pressed={isPlaying} aria-label={`${isPlaying ? "暂停" : "试听"}${preset.name}`} onClick={() => void toggle(preset)}>
                                        {isPlaying ? <Pause size={14} /> : <Play size={14} />}
                                    </button>
                                    <div className="vp-voice-label">
                                        <strong>{preset.name}</strong>
                                        {isPlaying ? (
                                            <span className="vp-voice-wave" aria-hidden="true">
                                                <i />
                                                <i />
                                                <i />
                                                <i />
                                                <i />
                                            </span>
                                        ) : (
                                            <small>{preset.description}</small>
                                        )}
                                    </div>
                                    <span className="vp-voice-duration">{Math.round(preset.durationMs / 1000)}s</span>
                                    <AntTooltip title={selected ? "" : reason}>
                                        <span>
                                            <Button
                                                size="small"
                                                className="vp-voice-add"
                                                disabled={Boolean(reason) || Boolean(adding)}
                                                aria-label={selected ? `已添加${preset.name}` : `添加${preset.name}`}
                                                loading={adding === preset.id}
                                                icon={selected ? <Check size={13} /> : <Plus size={13} />}
                                                onClick={() => void add(preset)}
                                            >
                                                {selected ? "已添加" : "添加"}
                                            </Button>
                                        </span>
                                    </AntTooltip>
                                </li>
                            );
                        })}
                    </ul>
                    {error ? <p role="alert">{error}</p> : adding ? <p role="status">正在添加音色…</p> : null}
                    <footer>
                        <span>
                            还可添加 <b>{Math.max(0, remainingSlots)}</b> 段
                        </span>
                        <Button
                            type="text"
                            size="small"
                            icon={<FolderOpen size={14} />}
                            onClick={() => {
                                audio.current?.pause();
                                setPlaying("");
                                setOpen(false);
                                onPersonalLibrary();
                            }}
                        >
                            我的音频素材
                        </Button>
                    </footer>
                </div>
            }
        >
            {children}
        </Popover>
    );
}
