import { useEffect, useRef, useState, type Ref } from "react";
import { Modal } from "antd";
import { ApiError } from "@/services/api/request";
import { getVideoReplicationConfig } from "@/services/api/video-replication";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { motion, AnimatePresence, MotionConfig } from "motion/react";
import { ArrowRight, Check, Clapperboard, CloudUpload, Film, LoaderCircle, ScanLine, Sparkles, X } from "lucide-react";
import { hotApi, type HotVideo } from "@/services/api/douyin";
import { uploadResourceFile } from "@/services/api/resources";
import { prepareHotLaunch } from "./hot-launch";
import { HotReportView } from "./hot-report";
import "./hot-studio.css";

export function HotPlayer({ v, player }: { v: HotVideo; player?: Ref<HTMLVideoElement> }) {
    const [status, set] = useState<"pending" | "ready" | "embed">("pending");
    return (
        <div className="hs-video">
            {status === "embed" ? (
                <>
                    <iframe title="抖音原作播放器" allow="fullscreen; autoplay" src={"https://open.douyin.com/player/video?vid=" + v.item_id + "&autoplay=0"} />
                    <button type="button" onClick={() => set("pending")}>
                        重试站内播放
                    </button>
                </>
            ) : (
                <>
                    <video controls playsInline ref={player} preload="metadata" poster={v.item_cover_url || undefined} src={hotApi.play(v)} onLoadedMetadata={() => set("ready")} onError={() => set("embed")} />
                    {status === "pending" && (
                        <span role="status">
                            <LoaderCircle className="hs-spin" size={16} />
                            正在载入原片
                        </span>
                    )}
                </>
            )}
        </div>
    );
}
type Mode = "ai" | "remix";
export function HotStudio({ mode, close, v }: { mode: Mode | null; close: () => void; v: HotVideo }) {
    const [locked, lock] = useState(false);
    const last = useRef<Mode>("ai");
    if (mode) last.current = mode;
    return (
        <Modal
            open={!!mode}
            centered
            width={960}
            rootClassName="hs-modal ms-scope"
            title={null}
            footer={null}
            closable={false}
            destroyOnHidden
            onCancel={() => {
                if (!locked) close();
            }}
            mask={{ closable: !locked }}
        >
            <MotionConfig reducedMotion="user">
                <StudioBody key={last.current + v.item_id} mode={last.current} v={v} close={close} lock={lock} />
            </MotionConfig>
        </Modal>
    );
}
function StudioBody({ mode, v, close, lock }: { mode: Mode; v: HotVideo; close: () => void; lock: (b: boolean) => void }) {
    const remix = mode === "remix";
    const pricing = useQuery({
        queryKey: ["hot-studio-pricing", mode],
        queryFn: async ({ signal }) => {
            if (remix) return (await getVideoReplicationConfig(signal)).viralRecognizeCredits ?? 0;
            return (await hotApi.analysisPrice(signal)).hotAnalysisCredits;
        },
        retry: false,
        gcTime: 0,
    });
    const price = pricing.isSuccess && !pricing.isFetching ? pricing.data : undefined;
    const nav = useNavigate();
    const [file, setFile] = useState<File>();
    const [preview, setPreview] = useState("");
    const [note, setNote] = useState("");
    const [exact, setExact] = useState(false);
    const [error, setError] = useState("");
    const [stage, setStage] = useState("");
    const [drag, setDrag] = useState(false);
    const once = useRef(false);
    const player = useRef<HTMLVideoElement>(null);
    useEffect(() => {
        if (!file) {
            setPreview("");
            return;
        }
        const url = URL.createObjectURL(file);
        setPreview(url);
        return () => URL.revokeObjectURL(url);
    }, [file]);
    function choose(f?: File) {
        if (!f) return;
        if (!["image/jpeg", "image/png", "image/webp"].includes(f.type) || !f.size || f.size > 20 * 1024 * 1024) {
            setFile(undefined);
            setError("请上传 20 MB 以内的 JPG、PNG 或 WebP 图片");
            return;
        }
        setError("");
        setFile(f);
    }
    const analysis = useMutation({
        mutationFn: (credits: number) => hotApi.analyze(v, credits),
        retry: false,
        onError: async (error) => {
            if (error instanceof ApiError && error.reason === "hot_analysis_price_changed") await pricing.refetch();
        },
    });
    const busy = !!stage || analysis.isPending;
    async function run() {
        if (once.current || price == null) return;
        if (!remix) {
            lock(true);
            once.current = true;
            analysis.mutate(price, {
                onSettled: () => {
                    once.current = false;
                    lock(false);
                    if (price > 0) window.dispatchEvent(new Event("wallet:updated"));
                },
            });
            return;
        }
        if (!file) return;
        once.current = true;
        lock(true);
        setError("");
        try {
            setStage("正在读取参考视频");
            const ref = await hotApi.remix(v);
            if (ref.durationMs < 3950) throw Error("视频不足 4 秒，无法用于复刻");
            setStage("正在上传商品图");
            const image = await uploadResourceFile(file, "image", { fileName: file.name });
            const prompt = (exact ? "保留原片镜头顺序、构图、运镜与节奏，替换为上传的商品。" : "参考原片节奏与创意，用上传的商品重新设计镜头。") + "以实物图为准，保持商品结构与使用方式真实。" + note.trim();
            const hotLaunch = prepareHotLaunch({ replaceMode: "product", prompt, materials: [ref, { category: "product_image", resourceId: image.id, name: file.name, width: image.width || 0, height: image.height || 0, durationMs: 0 }] }, price);
            setStage("正在进入视频复刻");
            nav("/shop/video", { state: { videoFeature: "replace", hotLaunch } });
        } catch (e) {
            setError(e instanceof Error ? e.message : "导入失败，请重试");
            setStage("");
            once.current = false;
        } finally {
            lock(false);
        }
    }
    const report = analysis.data?.video ? analysis.data.analysis : null;
    let notice = "正在读取费用…";
    let action = remix ? "做同款" : "开始解析原片";
    if (pricing.isError) {
        notice = "费用读取失败，请重新打开弹窗。";
    } else if (price != null) {
        if (remix) {
            notice = `Agent 分析 ${price} 积分，生成按复刻页当前模型和规格另计。点击确认有权使用素材并自动提交。`;
        } else {
            notice = "点击确认有权保存原片并交由视频模型解析。" + (price > 0 ? "解析失败退回积分。" : "");
            action += price === 0 ? " · 免费" : ` · ${price} 积分`;
        }
    }
    return (
        <motion.div className="hs-shell" initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.22 }}>
            <div className="hs-preview">
                <HotPlayer v={v} player={player} />
            </div>
            <section className="hs-editor">
                <header>
                    <h2>
                        {remix ? <Clapperboard /> : <Sparkles />}
                        {remix ? "爆款复刻" : "AI 爆款解析"}
                    </h2>
                    <button aria-label="关闭" disabled={busy} onClick={close}>
                        <X size={19} />
                    </button>
                </header>
                {report ? (
                    <HotReportView report={report} player={player} />
                ) : (
                    <>
                        <div className="hs-scroll">
                            <p className="hs-source">{v.item_title || v.nick_name}</p>
                            <AnimatePresence mode="wait">
                                {remix ? (
                                    <motion.div key="compose" className="hs-stack" animate={{ opacity: 1 }}>
                                        <strong>
                                            上传商品图 <em>*</em>
                                        </strong>
                                        <label
                                            className="hs-upload"
                                            data-active={drag}
                                            onDragOver={(e) => {
                                                e.preventDefault();
                                                setDrag(true);
                                            }}
                                            onDragLeave={() => setDrag(false)}
                                            onDrop={(e) => {
                                                e.preventDefault();
                                                setDrag(false);
                                                if (!busy) choose(e.dataTransfer.files[0]);
                                            }}
                                        >
                                            <input
                                                type="file"
                                                aria-label="上传商品图"
                                                accept="image/jpeg,image/png,image/webp"
                                                disabled={busy}
                                                onChange={(e) => {
                                                    choose(e.target.files?.[0]);
                                                    e.target.value = "";
                                                }}
                                            />
                                            {preview ? (
                                                <>
                                                    <img
                                                        src={preview}
                                                        alt="商品预览"
                                                        onError={() => {
                                                            setFile(undefined);
                                                            setError("图片无法读取，请重新选择");
                                                        }}
                                                    />
                                                    <span>更换商品图</span>
                                                </>
                                            ) : (
                                                <>
                                                    <CloudUpload size={26} />
                                                    点击或拖入商品图<small>JPG、PNG、WebP · 最大 20 MB</small>
                                                </>
                                            )}
                                        </label>
                                        <strong>复刻模式</strong>
                                        <div className="hs-modes">
                                            {["创意复刻", "镜头复刻"].map((name, i) => (
                                                <button key={name} disabled={busy} aria-pressed={exact === !!i} onClick={() => setExact(!!i)}>
                                                    {i ? <Film size={16} /> : <Sparkles size={16} />}
                                                    {name}
                                                    {exact === !!i && <Check size={14} />}
                                                </button>
                                            ))}
                                        </div>
                                        <small>{exact ? "沿用原片运镜和镜头顺序，替换商品主体。" : "借鉴原片节奏，围绕新商品重新构思画面。"}</small>
                                        <strong>描述</strong>
                                        <textarea aria-label="复刻描述" disabled={busy} value={note} maxLength={400} onChange={(e) => setNote(e.target.value)} placeholder="选填，例如保留开场反转，重点展示商品的使用过程" />
                                    </motion.div>
                                ) : (
                                    <motion.div key="intro" className="hs-intro" exit={{ opacity: 0 }}>
                                        <ScanLine size={26} />
                                        <h3>{busy ? "正在解析原片…" : "这条视频最值得学什么？"}</h3>
                                        <p>{busy ? "正在核对原片画面与声音，整理关键时刻和原创分镜。" : "看开头提出了什么问题、结尾如何回应，再复制一版 15 秒原创视频提示词。"}</p>
                                        {busy ? <div className="hs-load" /> : ["核心看点", "原片拆解", "视频提示词"].map((t) => <span key={t}>{t}</span>)}
                                    </motion.div>
                                )}
                            </AnimatePresence>
                            {(error || analysis.error) && <p role="alert">{error || analysis.error?.message}</p>}
                        </div>
                        <footer>
                            <small>{notice}</small>
                            <button disabled={busy || price == null || (remix && !file)} onClick={run}>
                                {busy ? <LoaderCircle size={16} className="hs-spin" /> : null}
                                {stage || (analysis.isPending ? "正在解析视频" : action)}
                                {!busy && <ArrowRight size={16} />}
                            </button>
                        </footer>
                    </>
                )}
            </section>
        </motion.div>
    );
}
