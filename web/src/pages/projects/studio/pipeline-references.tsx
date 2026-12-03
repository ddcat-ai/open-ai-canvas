import { useDeferredValue, useMemo, useState, type ReactElement } from "react";
import { Button, Input, Popover } from "antd";
import { ArrowUp, Check, ChevronRight, Plus, RotateCcw, Search, Trash2 } from "lucide-react";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { AppModal } from "@/components/ui/product/app-modal";
import { DRAMA_ASSET_KIND_LABEL } from "@/lib/drama/asset-references";
import type { DramaCast, DramaSegment, DramaSegmentReference, DramaSegmentReferencePatch } from "@/services/api/drama";
import { MediaThumb } from "../drama-shared";

function AssetPeek({ resource, name, children }: { resource?: string; name: string; children: ReactElement }) {
    if (!resource) return children;
    return (
        <Popover
            trigger={["hover", "focus"]}
            mouseEnterDelay={0.2}
            placement="left"
            content={
                <figure className="drama-sdx-prefix-preview">
                    <CachedResourceImage storageKey={`resource:${resource}`} alt={name} eager />
                    <figcaption>{name}</figcaption>
                </figure>
            }
        >
            {children}
        </Popover>
    );
}

function AssetThumb({ resource, name }: { resource?: string; name: string }) {
    return (
        <span className="drama-sheet-thumb" aria-hidden>
            <MediaThumb resourceId={resource} alt="" fallback={<span>{name.slice(0, 1)}</span>} />
        </span>
    );
}

export function ReferencePool({ segment, onOpenModal }: { segment: DramaSegment; onOpenModal: () => void }) {
    const { references, referenceCapacity } = segment.request;
    const sent = references.filter((ref) => ref.sent);
    return (
        <div className="drama-sheet-pool">
            {references.length ? (
                <button type="button" className="drama-sheet-pool-open" aria-label={`管理 ${references.length} 个关联资产`} onClick={onOpenModal}>
                    <span className="drama-sheet-thumbstrip">
                        {references.slice(0, 3).map((ref) => (
                            <AssetThumb key={ref.castId || ref.resourceId} resource={ref.resourceId} name={ref.name} />
                        ))}
                        {references.length > 3 && <span className="drama-sheet-extra">+{references.length - 3}</span>}
                    </span>
                    <span className="drama-sheet-quota">
                        {references.length > 3 && <span className="drama-sheet-quota-count">{references.length} 关联 ·</span>}
                        附图 {sent.length}/{referenceCapacity}
                        <ChevronRight size={11} />
                    </span>
                </button>
            ) : (
                <button type="button" className="drama-sheet-empty-refs" onClick={onOpenModal}>
                    <Plus size={12} />
                    关联资产
                </button>
            )}
        </div>
    );
}

export function PipelineReferenceModal({
    open,
    segment,
    shotLabel,
    casts,
    segments,
    busy,
    onEdit,
    onClose,
    onOpenFull,
}: {
    open: boolean;
    segment?: DramaSegment;
    shotLabel: string;
    casts: Map<string, DramaCast>;
    segments: DramaSegment[];
    busy: boolean;
    onEdit: (segment: DramaSegment, patch: DramaSegmentReferencePatch) => void;
    onClose: () => void;
    onOpenFull?: () => void;
}) {
    const [kind, setKind] = useState("all");
    const [query, setQuery] = useState("");
    const search = useDeferredValue(query.trim().toLowerCase());
    const counts = useMemo(() => {
        const map = new Map<string, number>();
        for (const seg of segments) for (const ref of seg.request.references) if (ref.castId) map.set(ref.castId, (map.get(ref.castId) || 0) + 1);
        return map;
    }, [segments]);

    const references = segment?.request.references || [];
    const referenceCapacity = segment?.request.referenceCapacity || 0;
    const warning = segment?.request.warning;
    const sent = references.filter((ref) => ref.sent);
    const other = references.filter((ref) => !ref.sent);
    const currentCastIds = references.filter((ref) => ref.castId).map((ref) => ref.castId);
    const currentImages = references.filter((ref) => !ref.castId && ref.resourceId).map((ref) => ({ resourceId: ref.resourceId!, name: ref.name }));
    const linked = new Set(currentCastIds);

    const matches = [...casts.values()].filter((cast) => (kind === "all" || cast.kind === kind) && `${cast.name} ${cast.lookName || ""} ${cast.aliasesJson || ""}`.toLowerCase().includes(search));
    const used = matches.filter((c) => counts.has(c.id)).sort((a, b) => counts.get(b.id)! - counts.get(a.id)!);

    const toggleCast = (castId: string) => {
        if (!segment) return;
        const next = linked.has(castId) ? currentCastIds.filter((id) => id !== castId) : [...currentCastIds, castId];
        onEdit(segment, { referenceCastIds: next });
    };

    const removeRef = (ref: DramaSegmentReference) => {
        if (!segment) return;
        if (ref.castId) {
            onEdit(segment, { referenceCastIds: currentCastIds.filter((id) => id !== ref.castId) });
        } else if (ref.resourceId) {
            onEdit(segment, { referenceImages: currentImages.filter((img) => img.resourceId !== ref.resourceId) });
        }
    };

    const renderLinkedRow = (ref: DramaSegmentReference) => {
        if (!segment) return null;
        const key = ref.castId ? `cast:${ref.castId}` : `resource:${ref.resourceId}`;
        return (
            <div className="drama-sheet-ref" key={key}>
                <AssetPeek resource={ref.resourceId} name={ref.name}>
                    <button type="button" className="drama-sheet-ref-item" disabled={busy} onClick={() => onEdit(segment, { mentionReference: key })} title={`点击将 ${ref.name} 插入提示词`}>
                        <AssetThumb resource={ref.resourceId} name={ref.name} />
                        <span className="drama-sheet-ref-meta">
                            <b>{ref.name}</b>
                            <small>{ref.sent ? ref.label : ref.resourceId ? "仅文字带入" : "缺参考图"}</small>
                        </span>
                    </button>
                </AssetPeek>
                <div className="drama-sheet-ref-ops">
                    {!ref.sent && ref.resourceId && referenceCapacity > 0 && (
                        <Button size="small" type="text" disabled={busy} icon={<ArrowUp size={12} />} onClick={() => onEdit(segment, { prioritizeReference: key })}>
                            优先附图
                        </Button>
                    )}
                    <Button size="small" type="text" disabled={busy} onClick={() => onEdit(segment, { mentionReference: key })}>
                        插入 @
                    </Button>
                    <Button size="small" type="text" danger disabled={busy} aria-label={`移除 ${ref.name}`} icon={<Trash2 size={12} />} onClick={() => removeRef(ref)} />
                </div>
            </div>
        );
    };

    return (
        <AppModal
            open={open && Boolean(segment)}
            onCancel={onClose}
            centered
            width="min(820px, calc(100vw - 48px))"
            footer={
                <div className="drama-ref-modal-footer">
                    {onOpenFull ? (
                        <Button
                            onClick={() => {
                                onClose();
                                onOpenFull();
                            }}
                        >
                            打开完整剧情段设置
                        </Button>
                    ) : (
                        <span />
                    )}
                    <Button type="primary" onClick={onClose}>
                        完成
                    </Button>
                </div>
            }
            title={
                <div className="drama-ref-modal-head">
                    <span>参考资产 · {shotLabel}</span>
                    {segment && (
                        <span className="drama-ref-modal-quota">
                            随图发送 {sent.length} / {referenceCapacity}
                        </span>
                    )}
                </div>
            }
            rootClassName="drama-root drama-ref-modal"
        >
            {segment && (
                <div className="drama-ref-modal-body">
                    <section className="drama-ref-modal-section" aria-label="本段已关联资产">
                        <div className="drama-ref-modal-section-head">
                            <h4>
                                本段已关联 <span>{references.length} 项</span>
                            </h4>
                            {segment.referenceMode === "custom" && (
                                <Button size="small" type="text" disabled={busy} icon={<RotateCcw size={12} />} onClick={() => onEdit(segment, { autoReferences: true })}>
                                    恢复自动参考
                                </Button>
                            )}
                        </div>
                        {references.length > 0 ? (
                            <div className="drama-sheet-ref-grid">
                                {sent.map(renderLinkedRow)}
                                {other.map(renderLinkedRow)}
                            </div>
                        ) : (
                            <p className="drama-sheet-ref-empty">本段暂未关联资产，可从下方项目资产库点选添加。</p>
                        )}
                        {warning && <small className="drama-sheet-ref-note">{warning}</small>}
                    </section>

                    <section className="drama-ref-modal-section" aria-label="项目资产库">
                        <div className="drama-ref-modal-toolbar">
                            <Input allowClear value={query} prefix={<Search size={14} />} placeholder="搜索资产名称或别名" aria-label="搜索资产名称或别名" onChange={(e) => setQuery(e.target.value)} />
                            <div className="drama-sheet-kinds" role="group" aria-label="按资产类型筛选">
                                {Object.entries({ all: "全部", character: "角色", scene: "场景", prop: "道具" }).map(([key, label]) => (
                                    <button type="button" key={key} aria-pressed={kind === key} onClick={() => setKind(key)}>
                                        {label}
                                    </button>
                                ))}
                            </div>
                        </div>
                        <div className="drama-sheet-library-list thin-scrollbar">
                            {[
                                { title: "本集高频", items: used },
                                { title: "全剧通用", items: matches.filter((c) => !counts.has(c.id)) },
                            ].map(({ title, items }) => {
                                if (!items.length) return null;
                                return (
                                    <div key={title} className="drama-ref-library-group">
                                        <h5>
                                            {title}
                                            <span>{items.length}</span>
                                        </h5>
                                        <div className="drama-ref-library-grid">
                                            {items.map((cast) => {
                                                const name = [cast.name, cast.lookName].filter(Boolean).join(" · ");
                                                const isLinked = linked.has(cast.id);
                                                return (
                                                    <AssetPeek key={cast.id} resource={cast.imageResourceId} name={name}>
                                                        <button
                                                            type="button"
                                                            className={`drama-sheet-asset ${isLinked ? "is-linked" : ""}`}
                                                            disabled={busy}
                                                            aria-pressed={isLinked}
                                                            aria-label={`${isLinked ? "取消关联" : "关联"} ${name}`}
                                                            onClick={() => toggleCast(cast.id)}
                                                        >
                                                            <AssetThumb resource={cast.imageResourceId} name={name} />
                                                            <span className="drama-sheet-asset-name">{name}</span>
                                                            <small>{DRAMA_ASSET_KIND_LABEL[cast.kind]}</small>
                                                            {isLinked ? <Check size={13} aria-label="已关联" /> : <Plus size={13} />}
                                                        </button>
                                                    </AssetPeek>
                                                );
                                            })}
                                        </div>
                                    </div>
                                );
                            })}
                            {!matches.length && <p className="drama-sheet-ref-empty">没有匹配的资产</p>}
                        </div>
                    </section>
                </div>
            )}
        </AppModal>
    );
}
