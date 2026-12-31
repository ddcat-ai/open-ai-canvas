import { memo, useRef, useState } from "react";
import { Button, Dropdown, Input } from "antd";
import { Ellipsis, FolderInput, Library, Plus, Search } from "lucide-react";
import { CanvasAssetThumbnail, canvasAssetKindIcon } from "@/components/canvas/canvas-asset-preview";
import { CANVAS_ASSET_KIND_LABELS } from "@/lib/canvas/canvas-asset-catalog";
import { defaultCutDestination, type CanvasCutSource, type CutDestination } from "@/lib/canvas/canvas-cut";
import { formatClock } from "@/lib/drama/episode-cut";

export const CUT_SOURCE_MIME = "application/x-yingce-canvas-cut";
const filters = [
    ["all", "全部"],
    ["video", "视频"],
    ["image", "图片"],
    ["audio", "音频"],
    ["txt", "文字"],
] as const;
type LibraryProps = {
    sources: CanvasCutSource[];
    disabled: boolean;
    hasMusic: boolean;
    hasOverlay: boolean;
    onAdd: (source: CanvasCutSource | File, target?: CutDestination, at?: "head" | number) => void;
};

export const CanvasCutLibrary = memo(function CanvasCutLibrary({ sources, disabled, hasMusic, hasOverlay, onAdd }: LibraryProps) {
    const [filter, setFilter] = useState("all");
    const [query, setQuery] = useState("");
    const local = useRef<HTMLInputElement>(null);
    const search = query.toLowerCase().trim();
    const visible = sources.filter(({ kind, name }) => (filter === "all" || filter === kind || (filter === "txt" && kind === "markdown")) && name.toLowerCase().includes(search));
    return (
        <aside className="canvas-cut-library" aria-label="画布素材">
            <header>
                <Library />
                <h3>画布素材</h3>
                <span>{sources.length}</span>
                <Button size="small" type="text" icon={<FolderInput />} disabled={disabled} onClick={() => local.current?.click()}>
                    本机导入
                </Button>
                <input
                    hidden
                    ref={local}
                    type="file"
                    accept="video/*,image/*,audio/*"
                    onChange={(event) => {
                        const file = event.target.files?.[0];
                        event.target.value = "";
                        if (file) onAdd(file);
                    }}
                />
            </header>
            <Input allowClear prefix={<Search />} placeholder="搜索画布素材" aria-label="搜索画布素材" value={query} onChange={(event) => setQuery(event.target.value)} />
            <div className="canvas-cut-filters" role="group" aria-label="素材类型">
                {filters.map(([id, name]) => (
                    <button type="button" key={id} aria-pressed={filter === id} onClick={() => setFilter(id)}>
                        {name}
                    </button>
                ))}
            </div>
            <div className="canvas-cut-items thin-scrollbar">
                {!visible.length && <p>{sources.length ? "没有匹配的素材" : "当前画布暂无素材，可从本机导入图片、视频或音频。"}</p>}
                {visible.map((source) => {
                    const { key, node, kind, name } = source;
                    const target = defaultCutDestination(kind);
                    const action = target === "picture" ? "追加画面" : target === "captions" ? "添加字幕" : hasMusic ? "添加环境声" : "添加配乐";
                    const items =
                        target === "picture"
                            ? [
                                  { key: "picture", label: "插入播放头位置" },
                                  { key: "overlay", label: hasOverlay ? "替换画中画" : "添加画中画" },
                              ]
                            : [
                                  { key: "audio", label: hasMusic ? "替换配乐" : "添加配乐" },
                                  { key: "voice", label: "添加独立配音" },
                                  { key: "ambience", label: "添加环境声" },
                              ];
                    const duration = node.metadata?.durationMs;
                    return (
                        <div className="canvas-cut-item" key={key}>
                            <button
                                type="button"
                                disabled={disabled}
                                draggable={!disabled}
                                data-cut-source={key}
                                aria-label={`${action} ${name}`}
                                title={`${name} · ${action}`}
                                onClick={() => onAdd(source)}
                                onDragStart={(event) => {
                                    event.dataTransfer.effectAllowed = "copy";
                                    event.dataTransfer.setData(CUT_SOURCE_MIME, key);
                                }}
                            >
                                <span className="canvas-cut-thumb">
                                    <CanvasAssetThumbnail node={node} kind={kind} />
                                    <span>
                                        {canvasAssetKindIcon(kind)}
                                        {duration ? formatClock(duration) : CANVAS_ASSET_KIND_LABELS[kind]}
                                    </span>
                                    <Plus />
                                </span>
                                <span className="canvas-cut-name">{name}</span>
                            </button>
                            {target !== "captions" && (
                                <Dropdown disabled={disabled} trigger={["click"]} menu={{ items, onClick: ({ key: destination }) => onAdd(source, destination as CutDestination, "head") }}>
                                    <button type="button" disabled={disabled} className="canvas-cut-more" aria-label={`${name} 的入轨方式`} title="选择入轨方式">
                                        <Ellipsis />
                                    </button>
                                </Dropdown>
                            )}
                        </div>
                    );
                })}
            </div>
            <small>单击添加，或拖到时间线指定位置</small>
        </aside>
    );
});
