import { ArrowRight, Check, Clapperboard, FileText, Film, ImageOff, Images, Music2, PenLine, SlidersHorizontal, Sparkles, Upload } from "lucide-react";
import { useMemo, type ReactNode } from "react";

import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";
import { parseDirectorScript, shotImageNumbers } from "../director/shot-data";
import type { WorkbenchReference } from "./workbench-composer";
import { missingWorkbenchInput, workbenchPromptRequired, workbenchSubmitLabel } from "./workbench-input";

export type WorkbenchGuideProps = {
    prompt: string;
    references: WorkbenchReference[];
    settings: string;
    count: number;
    issue?: string;
    onAdd?: () => void;
    onEdit: () => void;
    onSettings: () => void;
    onAssist: () => void;
};

function ScriptSummary({ prompt, references, onEdit }: Pick<WorkbenchGuideProps, "prompt" | "references" | "onEdit">) {
    const { shots } = useMemo(() => parseDirectorScript(prompt), [prompt]);
    const images = references.filter((ref) => ref.kind === "image");
    return (
        <section className="wb-guide-summary">
            <header>
                <h3>{shots.length ? `分镜预览 · ${shots.length} 段` : "脚本预览"}</h3>
                <button type="button" className="wb-stage-link" onClick={onEdit}>
                    <PenLine /> 编辑脚本
                </button>
            </header>
            {shots.length ? (
                <ol>
                    {shots.map((shot, index) => {
                        const image = images[shotImageNumbers(shot)[0] - 1];
                        const visual =
                            shot.fields
                                .filter((field) => field.kind === "visual")
                                .map((field) => field.text)
                                .join(" ") || shot.fields[0]?.text;
                        const voice = shot.fields.find((field) => field.kind === "voice")?.text;
                        return (
                            <li key={index}>
                                {image?.previewUrl && <img src={image.previewUrl} alt={image.name} />}
                                <div>
                                    <strong>{shot.time}</strong>
                                    <p>{visual}</p>
                                    {voice && voice !== visual && <small>{voice}</small>}
                                </div>
                            </li>
                        );
                    })}
                </ol>
            ) : (
                <p>{prompt}</p>
            )}
        </section>
    );
}

export function WorkbenchGuide({
    kind,
    prompt,
    references,
    settings,
    count,
    issue,
    onAdd,
    onEdit,
    onSettings,
    onAssist,
    tool,
    onReturn,
    children,
}: WorkbenchGuideProps & { kind: WorkbenchKind; tool: WorkbenchTool | null; onReturn: () => void; children?: ReactNode }) {
    const image = kind === "image";
    const media = image ? "图片" : "视频";
    const text = image ? "描述" : "脚本";
    const submitLabel = workbenchSubmitLabel(kind, count);
    const requiredSlot = missingWorkbenchInput(tool, references);
    const uploading = references.some((item) => item.uploading);
    const failed = references.some((item) => item.error);
    const hasPrompt = Boolean(prompt.trim());
    const needsPrompt = workbenchPromptRequired(tool) && !hasPrompt;
    const hasMedia = references.length > 0;
    const step = requiredSlot || uploading || failed || (!hasMedia && onAdd && needsPrompt) ? 1 : needsPrompt ? 2 : 3;
    const guidance =
        step === 3
            ? issue
                ? `请先解决下方提示，再生成${media}。`
                : `核对设置后，点击「${submitLabel}」。`
            : step === 2
              ? image
                  ? hasMedia
                      ? "写下想修改的地方和要保留的细节。"
                      : "描述主体、场景和画面风格。"
                  : "写下希望看到的画面、动作和台词。"
              : requiredSlot || hasMedia
                ? `添加素材，写下${text}，再确认生成设置。`
                : image
                  ? "可以添加参考图，也可以直接写描述。"
                  : "可以先添加素材，也可以直接写脚本。";
    const materialHint = failed
        ? "请移除失效或上传失败的素材"
        : uploading
          ? "正在上传素材…"
          : requiredSlot
            ? `请添加${requiredSlot.name || "所需素材"}`
            : hasMedia
              ? image
                  ? `已添加 ${references.length} 张参考图`
                  : `已添加 ${references.length} 个素材`
              : onAdd
                ? image
                    ? "选填，上传想修改或参考的图"
                    : "可选，添加人物、场景或商品参考图"
                : "当前使用文字生成";
    const steps = [
        { title: image ? "添加参考图" : "添加素材", hint: materialHint, icon: Upload, onClick: failed || (hasMedia && !onAdd) ? onReturn : onAdd, complete: hasMedia && step > 1 },
        { title: "写" + text, hint: hasPrompt ? "已填写" : needsPrompt ? (image ? "描述想要的画面" : "描述想拍的画面") : "选填", icon: PenLine, onClick: onEdit, complete: hasPrompt },
        { title: "生成设置", hint: settings, icon: SlidersHorizontal, onClick: onSettings, complete: false },
    ];
    return (
        <div className="wb-guide">
            <section className="wb-guide-steps" aria-label={`${media}创作步骤`}>
                <header>
                    <div>
                        <h2>{step === 3 ? `确认${media}设置` : `开始创作${media}`}</h2>
                        <p>{guidance}</p>
                    </div>
                    <span className="wb-guide-counter" aria-label={`第 ${step} 步，共 3 步`}>
                        <b>0{step}</b> / 03
                    </span>
                </header>
                <ol>
                    {steps.map(({ title, hint, icon: Icon, onClick, complete }, index) => (
                        <li key={title} aria-current={step === index + 1 ? "step" : undefined}>
                            <button type="button" onClick={onClick} disabled={!onClick}>
                                <span className="wb-guide-step-index">{complete ? <Check size={15} /> : `0${index + 1}`}</span>
                                <span className="wb-guide-step-content">
                                    <strong>{title}</strong>
                                    <small>{hint}</small>
                                    {index === 0 && hasMedia && (
                                        <span className="wb-guide-materials">
                                            {references.slice(0, 5).map((ref) => (
                                                <span key={ref.id} title={ref.name}>
                                                    {ref.error || !ref.previewUrl ? <ImageOff size={15} /> : ref.kind === "image" ? <img src={ref.previewUrl} alt={ref.name} /> : ref.kind === "audio" ? <Music2 size={15} /> : <Film size={15} />}
                                                </span>
                                            ))}
                                            {references.length > 5 && <span>+{references.length - 5}</span>}
                                        </span>
                                    )}
                                </span>
                                {onClick && <Icon size={17} aria-hidden />}
                            </button>
                        </li>
                    ))}
                </ol>
                {issue && step === 3 && (
                    <p className="wb-guide-issue" role="status">
                        {issue}
                    </p>
                )}
            </section>
            {hasPrompt &&
                (image ? (
                    <section className="wb-guide-summary">
                        <header>
                            <h3>画面描述</h3>
                            <button type="button" className="wb-stage-link" onClick={onEdit}>
                                <PenLine /> 编辑描述
                            </button>
                        </header>
                        <p>{prompt}</p>
                    </section>
                ) : (
                    <ScriptSummary prompt={prompt} references={references} onEdit={onEdit} />
                ))}
            <button type="button" className="wb-guide-assist" onClick={onAssist}>
                <span className="wb-guide-art" aria-hidden>
                    <FileText />
                    {image ? <Images /> : <Clapperboard />}
                    <Sparkles />
                </span>
                <span>
                    <strong>{image ? "AI 帮我写" : "智能编导"}</strong>
                    <small>{image ? "说说你的想法，AI 帮你补充构图、光线和风格。" : "从商品图提炼卖点，规划镜头和台词。"}</small>
                    <span className="wb-guide-assist-action">
                        {image ? (hasPrompt ? "润色描述" : "帮我写描述") : hasPrompt ? "打开智能编导" : "帮我写脚本"} <ArrowRight size={15} />
                    </span>
                </span>
            </button>
            {children}
            <button type="button" className="wb-chip wb-guide-return" onClick={onReturn}>
                返回创作 <ArrowRight size={15} />
            </button>
        </div>
    );
}
