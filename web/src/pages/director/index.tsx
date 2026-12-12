import { App, Button, Popconfirm, Popover, Spin } from "antd";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, ArrowRight, Check, Copy, History, Plus, Sparkles, Trash2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import type { VideoCapabilityConfig } from "@/lib/model-capabilities";
import { ModelPicker } from "@/components/model-picker";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { systemModelQuoteRequest } from "@/lib/model-pricing";
import { modelCompatibilityError } from "@/lib/model-selection";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { parseBackendGenerationResult } from "@/services/api/generation-task";
import { quoteModel } from "@/services/api/logical-models";
import { directorIssue } from "../workbench/director-import";
import { workbenchVideoOperation } from "../workbench/workbench-input";
import { waitForGenerationTask } from "@/services/api/task-center";
import { resolveWorkbenchResourceURL } from "@/services/api/workbench";
import { selectableModelsByCapability, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { WorkbenchAssetPicker } from "../workbench/workbench-asset-picker";
import { resolveWorkbenchAssistTextModel, stripPromptMarkdownFence } from "../workbench/workbench-prompt-assist";
import {
    archiveDirectorDraft,
    directorInput,
    directorTransfer,
    freshDraft,
    imageLimit,
    openDirectorDraft,
    productInsight,
    scriptInputs,
    steps,
    type DirectorDraft,
    type DirectorHistory,
    type DirectorImage,
    type DirectorInitial,
    type DirectorTransfer,
    type DirectorStage,
} from "./director-draft";
import { readDirectorVideo, startDirectorTask, uploadDirectorFiles } from "./director-tasks";
import { MaterialPanel, CreativePanel, recommendation } from "./director-panels";
import { ShotEditor } from "./shot-editor";
import "./director.css";

const storageKey = "director-draft-v1";
const labels = { analyze: "分析素材", breakdown: "拆解参考视频", script: "生成脚本" };
type DirectorStudioProps = {
    userId: string;
    initial?: DirectorInitial;
    videoProfile?: VideoCapabilityConfig;
    otherMedia?: ReadonlyArray<{ kind: string }>;
    onApply: (draft: DirectorTransfer, switched: boolean) => void;
    onClose: () => void;
};

export function DirectorStudio(props: DirectorStudioProps) {
    return <Studio key={props.userId} {...props} />;
}

function Studio({ userId, initial, videoProfile, otherMedia, onApply, onClose }: DirectorStudioProps) {
    const { message } = App.useApp();
    const config = useEffectiveConfig();
    const { videoWorkbenchEnabled, creditsEnabled } = useUserStore((s) => s.features);
    const [model, setModel] = useState("");
    const preferredModel = model || resolveWorkbenchAssistTextModel(config);
    const [draft, setDraft] = useState<DirectorDraft>(freshDraft);
    const [history, setHistory] = useState<DirectorHistory>([]);
    const [historyOpen, setHistoryOpen] = useState(false);
    const beforeDelete = useRef<DirectorHistory | null>(null);
    const [revision, setRevision] = useState(0);
    const [ready, setReady] = useState(false);
    const [storageError, setStorageError] = useState(false);
    const [busy, setBusy] = useState("");
    const [error, setError] = useState("");
    const [picker, setPicker] = useState<"image" | "video" | null>(null);
    const [videoURL, setVideoURL] = useState("");
    const [storage] = useState(() => localForageStorageForScope(userId));
    const active = useRef<AbortController | null>(null);
    const scroll = useRef<HTMLDivElement>(null);
    const [entry] = useState(initial);
    const { images, step, video, pending } = draft;
    const byVideo = draft.mode === "reference";
    const locked = !!busy || !!pending;
    const stage: DirectorStage = step === 0 ? "analyze" : step === 1 && byVideo && !draft.report.trim() ? "breakdown" : "script";
    const hasMaterial = !!(images.length || draft.idea.trim() || draft.facts.trim());
    const canRun = images.length <= imageLimit && (stage === "analyze" ? !!(images.length || draft.idea.trim()) : stage === "breakdown" ? !!video : hasMaterial);
    const videoIssue = step > 0 ? directorIssue({ images, seconds: draft.seconds, ratio: draft.ratio, prompt: step === 2 ? draft.script : "" }, videoProfile, revision ? undefined : otherMedia) : "";
    const input = step < 2 && canRun ? directorInput(draft, stage).input : undefined;
    const textIssue = (candidate: string) => (input ? modelCompatibilityError(config, candidate, { capability: "text", input }) : "");
    const textModel = !model && preferredModel && textIssue(preferredModel) ? selectableModelsByCapability(config, "text").find((candidate) => !textIssue(candidate)) || preferredModel : preferredModel;
    const issue = images.length > imageLimit ? "请先将商品图减少到 " + imageLimit + " 张以内" : !textModel ? "请先配置文本模型" : textIssue(textModel);
    const quoteRequest = creditsEnabled && input && !issue ? systemModelQuoteRequest(config, textModel, "text", { capability: "text", input }) : undefined;
    const quote = useQuery({
        queryKey: ["director-quote", userId, quoteRequest],
        enabled: !!quoteRequest && !locked,
        queryFn: ({ signal }) => quoteModel(quoteRequest!, signal),
        retry: false,
        staleTime: 30000,
    });
    const price = quote.data?.quote.amountMicrocredits;
    const patch = (changes: Partial<DirectorDraft>) => {
        setError("");
        setDraft((d) => ({ ...d, ...changes }));
    };
    const go = (step: number) => patch({ step });
    const deleteDraft = (entry: DirectorHistory[number]) => {
        if (locked || storageError || !history.includes(entry)) return;
        beforeDelete.current = history;
        setHistory(history.filter((item) => item !== entry));
        if (history.length === 1) setHistoryOpen(false);
    };
    const switchDraft = (next: DirectorDraft) => {
        if (locked) return;
        setHistory(
            archiveDirectorDraft(
                history.filter((item) => item.draft !== next),
                draft,
            ),
        );
        setHistoryOpen(false);
        setError("");
        setRevision((value) => value + 1);
        setDraft(next);
    };
    useEffect(() => {
        let live = true;
        void Promise.resolve(storage.getItem(storageKey))
            .then((raw) => {
                if (!live) return;
                const { history: recent = [], ...saved } = raw ? JSON.parse(raw) : freshDraft;
                if (!Array.isArray(saved.images) || !steps[saved.step]) throw new Error();
                const previous = { ...freshDraft, ...saved };
                const next = openDirectorDraft(previous, entry);
                if (previous.pending && entry) setRevision(1);
                const list = Array.isArray(recent) ? recent.filter((item) => Array.isArray(item?.draft?.images) && steps[item.draft.step]).slice(0, 8) : [];
                setHistory(next === previous ? list : archiveDirectorDraft(list, previous));
                setDraft(next);
            })
            .catch(() => {
                if (live) {
                    setDraft(openDirectorDraft(freshDraft, entry));
                    setStorageError(true);
                }
            })
            .finally(() => {
                if (live) setReady(true);
            });
        return () => {
            live = false;
            active.current?.abort();
        };
    }, [storage, entry]);
    useEffect(() => {
        if (!ready || storageError) return;
        const previous = beforeDelete.current;
        beforeDelete.current = null;
        void Promise.resolve(storage.setItem(storageKey, JSON.stringify({ ...draft, history }))).catch(() => {
            if (previous) {
                setHistory((current) => (current === history ? previous : current));
                message.error("未能删除草稿，请检查本机存储。");
            }
            setStorageError(true);
        });
    }, [draft, history, ready, storage, storageError, message]);
    useEffect(() => {
        if (scroll.current) scroll.current.scrollTop = 0;
    }, [step, revision]);
    useEffect(() => {
        let live = true;
        setVideoURL("");
        if (video && byVideo && step === 1)
            void resolveWorkbenchResourceURL(video.resourceId, "original").then((url) => {
                if (live) {
                    setVideoURL(url || "");
                    if (!url) setError("参考视频预览加载失败，请重新选择视频");
                }
            });
        return () => {
            live = false;
        };
    }, [video, byVideo, step]);

    async function run() {
        if (active.current || (!pending && (!canRun || issue))) return;
        const action = pending?.stage || stage;
        const controller = new AbortController();
        active.current = controller;
        const signal = controller.signal;
        setBusy(labels[action] + "中…");
        setError("");
        try {
            const session = captureUserSession();
            const id = pending?.id || (await startDirectorTask(draft, action, config, textModel, signal)).id;
            assertCurrentUserSession(session);
            if (!id) throw new Error("未获得任务编号");
            if (!pending) {
                const next = { ...draft, pending: { id, stage: action } };
                if (!signal.aborted) setDraft(next);
                await Promise.resolve(storage.setItem(storageKey, JSON.stringify({ ...next, history }))).catch(() => setStorageError(true));
            }
            signal.throwIfAborted();
            const task = await waitForGenerationTask(id, {
                signal,
                onTaskUpdate: (t) => {
                    if (!signal.aborted && (t.status === "failed" || t.status === "cancelled")) patch({ pending: null });
                },
            });
            assertCurrentUserSession(session);
            signal.throwIfAborted();
            patch({ pending: null });
            const text = stripPromptMarkdownFence(parseBackendGenerationResult(task).text || "");
            if (!text) throw new Error("模型未返回文本，请检查模型设置");
            if (action === "analyze") {
                const { direction, style } = recommendation(text);
                patch({ facts: text, ...(!draft.script && !byVideo ? { direction, style } : {}) });
            } else if (action === "breakdown") patch({ report: text });
            else {
                if (draft.script) setHistory(archiveDirectorDraft(history, { ...draft, pending: null }));
                patch({ step: 2, script: text, scriptInputs: scriptInputs(draft) });
            }
        } catch (reason) {
            if (!signal.aborted) setError(reason instanceof Error ? reason.message : "任务失败，请稍后再试");
        } finally {
            active.current = null;
            if (!signal.aborted) setBusy("");
        }
    }

    async function select(kind: "image" | "video", source: DirectorImage[] | FileList) {
        if (locked || active.current) return;
        setError("");
        setBusy("正在读取素材…");
        try {
            if (!source.length || source.length > (kind === "video" ? 1 : imageLimit - images.length)) throw new Error("超出可选素材数量");
            const selected = Array.isArray(source) ? source : await uploadDirectorFiles(Array.from(source), kind);
            if (kind === "video") {
                const next = await readDirectorVideo(selected[0]!);
                if (next.resourceId !== video?.resourceId) patch({ video: next, report: "" });
            } else {
                const merged = Array.from(new Map([...images, ...selected].map((i) => [i.resourceId, i])).values());
                if (merged.length !== images.length) patch({ images: merged, facts: "" });
                else message.info("这些图片已添加");
            }
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "读取失败，请重新选择");
        } finally {
            setBusy("");
        }
    }
    function transfer() {
        try {
            const director = directorTransfer(draft, userId);
            onApply(director, revision > 0);
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "无法带入脚本");
        }
    }
    const copy = async () => {
        try {
            await navigator.clipboard.writeText(draft.script);
            message.success("已复制脚本");
        } catch {
            setError("复制失败，请选中脚本手动复制");
        }
    };
    const modelSelector = (
        <div className="dir-model">
            <span>文本模型</span>
            <ModelPicker config={config} value={textModel} capability="text" requirements={input ? { capability: "text", input } : undefined} variant="creation" fullWidth onChange={setModel} placeholder="选择文本模型" />
        </div>
    );
    const hasFacts = !!draft.facts.trim();
    const closeBlocked = !!busy && !pending;
    const runDisabled = locked || !canRun || !!issue || quote.isFetching;
    const fee = !canRun
        ? stage === "breakdown"
            ? "请先添加要参考的视频"
            : step === 1
              ? "请返回上一步补充商品图或想法"
              : "请添加图片或写下想法"
        : !creditsEnabled
          ? ""
          : quote.isFetching
            ? "正在估价…"
            : price != null
              ? labels[stage] + "预计 " + price / 1e6 + " 积分"
              : "暂时无法估价，提交可能产生费用";
    const runButton =
        stage === "script" && draft.script ? (
            <Popconfirm title="重新生成会替换上次脚本，是否继续？" okText="重新生成" cancelText="取消" onConfirm={() => void run()}>
                <Button type="primary" disabled={runDisabled}>
                    重新生成脚本
                </Button>
            </Popconfirm>
        ) : stage === "analyze" && hasFacts ? (
            canRun && (
                <Popconfirm title="重新分析会替换已填写的商品信息，是否继续？" okText="重新分析" cancelText="取消" onConfirm={() => void run()}>
                    <Button type="text" disabled={runDisabled}>
                        重新分析
                    </Button>
                </Popconfirm>
            )
        ) : (
            <Button type="primary" icon={<Sparkles size={16} />} onClick={() => void run()} disabled={runDisabled}>
                {labels[stage]}
            </Button>
        );
    const layout = (
        <div className="dir-studio">
            <header className="dir-line dir-heading">
                <h1>
                    <Sparkles size={19} />
                    智能编导
                </h1>
                <small>{storageError ? "本机无法保存，请及时复制脚本" : "草稿自动保存在本机"}</small>
                {history.length > 0 && (
                    <Popover
                        placement="bottom"
                        trigger="click"
                        title="最近的编导草稿"
                        open={historyOpen && !locked}
                        onOpenChange={setHistoryOpen}
                        destroyOnHidden
                        content={
                            <div className="dir-history">
                                {history.map((entry, index) => {
                                    const { updatedAt, draft: item } = entry;
                                    const title = productInsight(item.facts).商品名称 || item.idea || item.images[0]?.name || item.script || "未命名草稿";
                                    return (
                                        <div className="dir-history-row" key={updatedAt + "-" + index}>
                                            <button type="button" className="dir-history-restore" onClick={() => switchDraft(item)}>
                                                <strong>{title}</strong>
                                                <small>
                                                    {steps[item.step]} · {item.images.length} 张图 · {new Date(updatedAt).toLocaleString("zh-CN")}
                                                </small>
                                            </button>
                                            <Popconfirm title="删除这份草稿？" description="当前脚本和素材库中的文件会保留。" okText="确认删除" cancelText="取消" okButtonProps={{ danger: true }} onConfirm={() => deleteDraft(entry)}>
                                                <button type="button" className="dir-history-delete" disabled={storageError || locked} title={storageError ? "本机存储不可用" : "删除草稿"} aria-label={`删除草稿「${title.slice(0, 36)}」`}>
                                                    <Trash2 size={16} />
                                                </button>
                                            </Popconfirm>
                                        </div>
                                    );
                                })}
                            </div>
                        }
                    >
                        <Button type="text" disabled={locked} icon={<History size={15} />}>
                            最近草稿
                        </Button>
                    </Popover>
                )}
                <Popconfirm title="新建脚本？" description={storageError ? "本机无法保存，当前内容将被替换。" : "本机会保留最近 8 份草稿，素材库中的文件会保留。"} onConfirm={() => switchDraft(freshDraft)} okText="新建" cancelText="取消">
                    <Button type="text" disabled={locked || !ready} icon={<Plus size={15} />}>
                        新建脚本
                    </Button>
                </Popconfirm>
                <Button type="text" disabled={closeBlocked} aria-label="关闭智能编导" icon={<X size={18} />} onClick={() => onClose()} />
            </header>
            {!ready ? (
                <div className="dir-intro">
                    <Spin />
                </div>
            ) : (
                <>
                    <ol className="dir-steps">
                        {steps.map((label, i) => (
                            <li key={label} aria-current={i === step ? "step" : undefined} className={i <= step ? "dir-active" : ""}>
                                <b>{step > i ? <Check size={14} /> : i + 1}</b>
                                {label}
                            </li>
                        ))}
                    </ol>
                    <div className="dir-scroll" ref={scroll}>
                        <fieldset disabled={locked} inert={locked} className="dir-layout" key={revision + "-" + step}>
                            {step === 0 ? (
                                <MaterialPanel draft={draft} patch={patch} modelSelector={modelSelector} onPick={() => setPicker("image")} onFiles={(files) => void select("image", files)} />
                            ) : step === 1 ? (
                                <CreativePanel
                                    draft={draft}
                                    patch={patch}
                                    modelSelector={modelSelector}
                                    onPick={() => setPicker("video")}
                                    videoURL={videoURL}
                                    videoProfile={videoProfile}
                                    operation={workbenchVideoOperation(revision ? [] : otherMedia || [], images.length)}
                                />
                            ) : (
                                <section className="dir-stack dir-preview">
                                    <div className="dir-line">
                                        <h2>分镜脚本</h2>
                                        <small>
                                            {byVideo ? "参考视频" : draft.style} · {draft.seconds} 秒 · {draft.ratio === "adaptive" ? "自适应" : draft.ratio} · {images.length} 张图
                                        </small>
                                    </div>
                                    <ShotEditor script={draft.script} images={images} onChange={(script) => patch({ script })} />
                                </section>
                            )}
                        </fieldset>
                    </div>
                    {(error || videoIssue) && (
                        <div className="dir-error" role="alert">
                            {error || videoIssue + "。应用后可在工作台调整。"}
                        </div>
                    )}
                    <footer className="dir-line">
                        {busy ? (
                            <span role="status">
                                <Spin size="small" /> {busy}
                                {pending && !storageError ? " 可稍后重新打开编导取回结果。" : ""}
                            </span>
                        ) : pending ? (
                            <>
                                <span>上次任务尚未取回，继续查询不会重新提交。</span>
                                <Button type="text" onClick={() => patch({ pending: null })}>
                                    放弃等待
                                </Button>
                                <Button type="primary" onClick={() => void run()}>
                                    取回结果
                                </Button>
                            </>
                        ) : (
                            <>
                                {step > 0 && (
                                    <Button icon={<ArrowLeft size={15} />} onClick={() => go(step - 1)}>
                                        上一步
                                    </Button>
                                )}
                                {step < 2 ? (
                                    <>
                                        <span className="dir-price">{issue ? issue + (images.length <= imageLimit ? "，可在高级设置中选择文本模型" : "") : stage === "analyze" && hasFacts && !canRun ? "" : fee}</span>
                                        {step === 1 &&
                                            draft.script &&
                                            (draft.scriptInputs === scriptInputs(draft) ? (
                                                <Button onClick={() => go(2)}>查看上次脚本</Button>
                                            ) : (
                                                <Popconfirm title="恢复上次脚本和对应素材？" description="当前修改的配置将被替换。" okText="恢复" cancelText="取消" onConfirm={() => patch({ ...JSON.parse(draft.scriptInputs), step: 2 })}>
                                                    <Button>恢复上次脚本</Button>
                                                </Popconfirm>
                                            ))}
                                        {step === 0 && !hasFacts && hasMaterial && images.length <= imageLimit && (
                                            <Button type="text" onClick={() => go(1)}>
                                                跳过分析
                                            </Button>
                                        )}
                                        {runButton}
                                        {step === 0 && hasFacts && (
                                            <Button disabled={images.length > imageLimit} type="primary" onClick={() => go(1)}>
                                                下一步
                                                <ArrowRight size={15} />
                                            </Button>
                                        )}
                                    </>
                                ) : (
                                    <>
                                        <span className="dir-price">{videoWorkbenchEnabled ? "应用后可继续编辑，确认生成视频时再提交。" : "视频工作台未开放，可复制脚本使用"}</span>
                                        <Button icon={<Copy size={15} />} onClick={() => void copy()} disabled={!draft.script.trim()}>
                                            复制脚本
                                        </Button>
                                        {videoWorkbenchEnabled && (
                                            <Button type="primary" onClick={transfer} disabled={!draft.script.trim()}>
                                                应用脚本
                                                <ArrowRight size={15} />
                                            </Button>
                                        )}
                                    </>
                                )}
                            </>
                        )}
                    </footer>
                    {picker && (
                        <WorkbenchAssetPicker
                            open
                            accept={[picker]}
                            maxCount={picker === "video" ? 1 : imageLimit - images.length}
                            slotName={picker === "video" ? "参考视频" : "商品图"}
                            onClose={() => setPicker(null)}
                            onPick={(items) => void select(picker, items)}
                            onUploadFiles={(files) => void select(picker, files)}
                        />
                    )}
                </>
            )}
        </div>
    );
    return (
        <AppModal
            open
            flush
            footer={null}
            closable={false}
            centered
            width="min(1000px, calc(100vw - 24px))"
            onCancel={() => {
                if (!closeBlocked) onClose();
            }}
            className="dir-modal"
            title={null}
            aria-label="智能编导"
        >
            {layout}
        </AppModal>
    );
}
