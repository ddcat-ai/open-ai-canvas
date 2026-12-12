import { Input } from "antd";
import { ChevronRight, FileText, GalleryVerticalEnd, ImageOff } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { resourceStorageKey } from "@/services/api/resources";
import type { DirectorImage } from "./director-draft";
import { parseDirectorScript, serializeDirectorScript, shotImageNumbers, type DirectorScript } from "./shot-data";
import "./shot-editor.css";

type ShotEditorProps = {
    script: string;
    images: DirectorImage[];
    onChange: (script: string) => void;
};

function ShotDetails({ title, children }: { title: string; children: ReactNode }) {
    const [expanded, setExpanded] = useState(false);
    return (
        <details className="dir-shot-details" onToggle={(event) => setExpanded(event.currentTarget.open)}>
            <summary>
                <ChevronRight size={14} aria-hidden />
                {title}
            </summary>
            {expanded && children}
        </details>
    );
}

function ShotReferences({ images, numbers }: { images: DirectorImage[]; numbers: number[] }) {
    if (!numbers.length) return null;
    return (
        <div className="dir-shot-refs" role="group" aria-label="引用的图片">
            {numbers.map((number) => {
                const image = images[number - 1];
                return image ? (
                    <figure key={image.resourceId} title={image.name}>
                        <CachedResourceImage storageKey={resourceStorageKey(image.resourceId)} variant="thumbnail" alt={image.name} fallback={<ImageOff size={17} />} />
                        <figcaption>图 {number}</figcaption>
                    </figure>
                ) : (
                    <span key={number} role="alert">
                        找不到图片 {number}
                    </span>
                );
            })}
        </div>
    );
}

export function ShotEditor({ script, images, onChange }: ShotEditorProps) {
    // 卡片编辑过程中固定分段，输入换行、冒号时不重建当前输入框。全文编辑后再按新内容分段。
    const [edited, setEdited] = useState<{ script: string; data: DirectorScript }>();
    const data = useMemo(() => (edited?.script === script ? edited.data : parseDirectorScript(script)), [edited, script]);
    const [fullText, setFullText] = useState(!data.shots.length);
    const showText = fullText || !data.shots.length;
    const update = (next: DirectorScript) => {
        const value = serializeDirectorScript(next);
        setEdited({ script: value, data: next });
        onChange(value);
    };
    return (
        <div className="dir-shot-editor">
            <div className="dir-shot-toolbar">
                <div className="dir-shot-view" role="group" aria-label="脚本视图">
                    <button type="button" aria-pressed={!showText} disabled={!data.shots.length} onClick={() => setFullText(false)}>
                        <GalleryVerticalEnd size={15} aria-hidden />
                        分镜卡片
                    </button>
                    <button type="button" aria-pressed={showText} onClick={() => setFullText(true)}>
                        <FileText size={15} aria-hidden />
                        完整脚本
                    </button>
                </div>
                <span>{showText ? "每段以时间范围开头，如 0–3 秒" : data.shots.length + " 个时间段，可直接修改画面和台词"}</span>
            </div>
            {showText ? (
                <Input.TextArea
                    aria-label="分镜脚本"
                    className="dir-script"
                    rows={14}
                    value={script}
                    onChange={(event) => {
                        setFullText(true);
                        setEdited(undefined);
                        onChange(event.target.value);
                    }}
                />
            ) : (
                <>
                    <ShotDetails title="场景与整体风格">
                        <Input.TextArea aria-label="场景与整体风格" placeholder="可补充整条视频的场景、光线和风格" autoSize value={data.intro} onChange={(event) => update({ ...data, intro: event.target.value })} />
                    </ShotDetails>
                    {data.shots.map((shot, index) => {
                        const fields = shot.fields.map((field, i) => (
                            <label key={i} className="dir-shot-field">
                                <span>{field.label}</span>
                                <Input.TextArea
                                    aria-label={shot.time + " " + field.label}
                                    autoSize={{ minRows: 1 }}
                                    value={field.text}
                                    onChange={(event) => {
                                        const fields = shot.fields.map((entry) => (entry === field ? { ...field, text: event.target.value } : entry));
                                        const shots = data.shots.map((entry) => (entry === shot ? { ...shot, fields } : entry));
                                        update({ ...data, shots });
                                    }}
                                />
                            </label>
                        ));
                        const details = fields.filter((_, i) => shot.fields[i].kind === "detail");
                        return (
                            <article className="dir-shot-card" key={index} aria-label={shot.time}>
                                <div className="dir-shot-heading">
                                    <strong>
                                        <span>{String(index + 1).padStart(2, "0")}</span>
                                        {shot.time}
                                    </strong>
                                    <ShotReferences images={images} numbers={shotImageNumbers(shot)} />
                                </div>
                                <div className="dir-shot-fields">{fields.filter((_, i) => shot.fields[i].kind !== "detail")}</div>
                                {details.length > 0 && (
                                    <ShotDetails title="拍摄与声音细节">
                                        <div className="dir-shot-fields">{details}</div>
                                    </ShotDetails>
                                )}
                            </article>
                        );
                    })}
                </>
            )}
        </div>
    );
}
