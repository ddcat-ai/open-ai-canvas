import { useState, type RefObject } from "react";
import { Check, Copy, Play } from "lucide-react";
import type { HotReport } from "@/services/api/douyin";

const views = ["核心看点", "原片拆解", "视频提示词"] as const;
type View = (typeof views)[number];

function clock(seconds: number) {
    return [Math.floor(seconds / 60), seconds % 60].map((part) => String(part).padStart(2, "0")).join(":");
}

function sourceLines(m: HotReport["moments"][number]) {
    return [m.visual, m.subtitle && `画面文字「${m.subtitle}」`, m.speech && `原声「${m.speech}」`, m.sound && `声音 · ${m.sound}`].filter(Boolean).join("\n");
}

function shootingPlan(r: HotReport) {
    let end = 0;
    const shots = r.shots.map((shot) => {
        const start = end;
        end += shot.seconds;
        const lines = [shot.camera, shot.action, shot.voice ? `台词「${shot.voice}」` : "无台词", `声音 · ${shot.audio}`, shot.caption && `后期字幕「${shot.caption}」`];
        return { time: `${start}–${end} 秒`, text: lines.filter(Boolean).join("\n") };
    });
    const scene = `9:16 竖屏，${end} 秒。画面不生成文字或水印，字幕留给后期。\n${r.setting}`;
    const prompt = [scene, ...shots.map((s) => s.time + "\n" + s.text), "连续性要求\n" + r.continuity].join("\n\n");
    return { scene, shots, prompt };
}

export function HotReportView({ report: r, player }: { report: HotReport; player: RefObject<HTMLVideoElement | null> }) {
    const [view, setView] = useState<View>("核心看点");
    const [copied, setCopied] = useState<View>();
    const [manual, setManual] = useState("");
    const [notice, setNotice] = useState("");
    const plan = shootingPlan(r);
    const summary = [
        ["可能吸引谁", r.audience],
        ["结尾兑现了吗", r.payoff],
        ["怎么借鉴", r.reuse],
        ["需要核实", r.limit],
    ];
    const promptView = view === "视频提示词";
    const text = promptView
        ? plan.prompt
        : ["核心看点（分析判断）\n" + r.insight, ...summary.map(([label, value]) => label + "\n" + value), "原片拆解", ...r.moments.map((m) => `${clock(m.at)} ${m.label}\n${sourceLines(m)}\n看点分析 · ${m.why}`)].join("\n\n");
    async function copy() {
        try {
            await navigator.clipboard.writeText(text);
            setCopied(view);
            setManual("");
        } catch {
            setManual(text);
        }
    }
    function seek(at: number) {
        const video = player.current;
        if (!video || !video.readyState || at >= video.duration || (at > 0 && (!video.seekable.length || video.seekable.end(video.seekable.length - 1) < at))) {
            setNotice(`请在原片播放器中手动定位到 ${clock(at)}`);
            return;
        }
        video.currentTime = at;
        setNotice("");
        void video.play().catch(() => setNotice("已定位，请在播放器中点击播放"));
    }
    return (
        <>
            <div className="hs-report">
                <nav aria-label="解析内容">
                    {views.map((tab) => (
                        <button
                            key={tab}
                            aria-pressed={view === tab}
                            onClick={() => {
                                setView(tab);
                                setNotice("");
                                setCopied(undefined);
                                setManual("");
                            }}
                        >
                            {tab}
                        </button>
                    ))}
                </nav>
                {notice && <small role="status">{notice}</small>}
                <div className="hs-scroll" key={view} tabIndex={0} aria-label={view}>
                    {view === "核心看点" ? (
                        <>
                            <div className="hs-insight">
                                <small>开头为什么能留人</small>
                                <h3>{r.insight}</h3>
                                <p>{r.moments[0].why}</p>
                                <p className="hs-proof">
                                    开场画面 · {r.moments[0].visual}
                                    {r.moments[0].subtitle && `，字幕「${r.moments[0].subtitle}」`}
                                </p>
                            </div>
                            {summary.map(([label, value]) => (
                                <section key={label}>
                                    <h3 className={label === "需要核实" ? "hs-caution" : label === "怎么借鉴" ? "hs-method" : undefined}>{label}</h3>
                                    <p>{value}</p>
                                </section>
                            ))}
                        </>
                    ) : view === "原片拆解" ? (
                        <>
                            <small>点击时间回看原片，时间为约数</small>
                            {r.moments.map((m) => (
                                <section key={m.at}>
                                    <h3>
                                        <button className="hs-time" aria-label={`播放原片 ${clock(m.at)}`} onClick={() => seek(m.at)}>
                                            <Play size={12} />
                                            {clock(m.at)}
                                        </button>
                                        {m.label}
                                    </h3>
                                    <p>{sourceLines(m)}</p>
                                    <p>
                                        <b className="hs-method">看点分析</b>
                                        {m.why}
                                    </p>
                                </section>
                            ))}
                        </>
                    ) : (
                        <>
                            <h3>原创拍法 · {plan.shots.length} 镜</h3>
                            <p>{plan.scene}</p>
                            {plan.shots.map((s, i) => (
                                <section key={s.time}>
                                    <h3>
                                        <b className="hs-method">{s.time}</b>镜头 {i + 1}
                                    </h3>
                                    <p>{s.text}</p>
                                </section>
                            ))}
                            <section>
                                <h3>连续性要求</h3>
                                <p>{r.continuity}</p>
                            </section>
                        </>
                    )}
                </div>
            </div>
            <footer>
                {manual && (
                    <>
                        <small role="alert">无法自动复制，请选中下方文字手动复制</small>
                        <textarea readOnly aria-label="手动复制" value={manual} onFocus={(e) => e.currentTarget.select()} />
                    </>
                )}
                <button onClick={copy} aria-live="polite">
                    {copied === view ? (
                        <>
                            <Check size={16} />
                            已复制
                        </>
                    ) : (
                        <>
                            <Copy size={16} />
                            {promptView ? "复制视频提示词" : "复制看点与原片拆解"}
                        </>
                    )}
                </button>
            </footer>
        </>
    );
}
