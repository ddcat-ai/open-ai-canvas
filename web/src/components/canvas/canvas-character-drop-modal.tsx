import { App, Alert } from "antd";
import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { AppModal } from "@/components/ui/product/app-modal";
import { canBindCharacterMedia, type CharacterMediaDrop } from "@/lib/canvas/canvas-character-drop";
import { bindCharacterVoice, getCharacter, replaceCharacterRepresentations, type ProjectCharacterDetail } from "@/services/api/projects";
import { importResourceFromUrl, resourceIdFromStorageKey, uploadResourceFile } from "@/services/api/resources";
import { getImageBlob } from "@/services/image-storage";
import { getMediaBlob, resolveMediaUrl } from "@/services/file-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { buildCharacterOutfitPersistence, parseCharacterOutfits } from "@/components/canvas/character-outfits";

export function CanvasCharacterDropModal({ drop, getNodes, onClose, onUpdated }: { drop: CharacterMediaDrop; getNodes: () => CanvasNodeData[]; onClose: () => void; onUpdated: (detail: ProjectCharacterDetail) => void }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [busy, setBusy] = useState(false);
    const submitting = useRef(false);
    const scope = useRef(getActiveUserScope());
    const mounted = useRef(true);
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);
    const assetId = drop.target.metadata!.characterAssetId!;
    const isImage = drop.source.type === CanvasNodeType.Image;
    const kind = isImage ? "image" : "audio";
    const label = isImage ? "图片" : "音频";
    const detail = useQuery({ queryKey: ["character-studio", assetId], queryFn: () => getCharacter(assetId), staleTime: 0 });
    const preview = useQuery({ queryKey: ["character-drop-preview", drop.source.id, drop.source.metadata?.storageKey, drop.source.metadata?.content], queryFn: () => resolveMediaUrl(drop.source.metadata?.storageKey, drop.source.metadata?.content || "") });
    const hasBinding = isImage ? Boolean(detail.data?.character.representations.length) : Boolean(detail.data?.character.voice);
    const validate = () => {
        const nodes = getNodes();
        const source = nodes.find((node) => node.id === drop.source.id);
        const target = nodes.find((node) => node.id === drop.target.id);
        if (
            !mounted.current ||
            scope.current !== getActiveUserScope() ||
            !source ||
            !target ||
            !canBindCharacterMedia(source, target) ||
            source.metadata?.storageKey !== drop.source.metadata?.storageKey ||
            source.metadata?.content !== drop.source.metadata?.content ||
            target.metadata?.characterAssetId !== assetId
        )
            throw new Error("素材或角色卡已变更，请重新拖入");
        return source;
    };
    const confirm = async () => {
        if (submitting.current || !detail.data || detail.isFetching) return;
        submitting.current = true;
        setBusy(true);
        try {
            const source = validate();
            const fresh = await getCharacter(assetId);
            if (fresh.character.version !== detail.data.character.version) {
                client.setQueryData(["character-studio", assetId], fresh);
                throw new Error("角色卡已更新，请核对后再次确认");
            }
            let resourceId = resourceIdFromStorageKey(source.metadata?.storageKey);
            if (!resourceId) {
                const key = source.metadata?.storageKey;
                const blob = key ? await (isImage ? getImageBlob(key) : getMediaBlob(key)) : null;
                if (blob) resourceId = (await uploadResourceFile(blob, kind, { fileName: source.title, idempotencyKey: `character-drop:${scope.current}:${source.id}:${key}` })).id;
                else {
                    const url = source.metadata?.content || "";
                    if (/^https?:\/\//i.test(url)) resourceId = (await importResourceFromUrl(url, kind)).id;
                    else if (/^(blob:|data:)/.test(url)) {
                        const response = await fetch(url);
                        if (!response.ok) throw new Error("无法读取素材内容");
                        resourceId = (await uploadResourceFile(await response.blob(), kind, { fileName: source.title })).id;
                    } else throw new Error("素材尚未上传完成，请稍后重试");
                }
            }
            validate();
            const next = isImage ? await bindCharacterImage(detail.data, resourceId, source.title) : await bindCharacterVoice(assetId, { sampleResourceId: resourceId, voiceName: source.title });
            if (!mounted.current || scope.current !== getActiveUserScope()) return;
            client.setQueryData(["character-studio", assetId], next);
            onUpdated(next);
            void client.invalidateQueries({ queryKey: ["characters"] });
            void client.invalidateQueries({ queryKey: ["canvas-workspace-assets"] });
            void client.invalidateQueries({ queryKey: ["asset-library"] });
            message.success(isImage ? "角色形象已绑定" : "角色声音已绑定");
            onClose();
        } catch (error) {
            if (mounted.current) message.error(error instanceof Error ? error.message : "绑定失败，请重试");
        } finally {
            submitting.current = false;
            if (mounted.current) setBusy(false);
        }
    };
    return (
        <AppModal
            open
            title={`挂载${label}到角色卡`}
            width={440}
            onCancel={() => {
                if (!busy) onClose();
            }}
            onOk={() => void confirm()}
            okText={hasBinding ? "替换并绑定" : "确认绑定"}
            cancelText="取消"
            confirmLoading={busy}
            okButtonProps={{ disabled: !detail.data || detail.isFetching || detail.isError }}
            cancelButtonProps={{ disabled: busy }}
            closable={!busy}
            maskClosable={!busy}
            keyboard={!busy}
        >
            <div className="space-y-4" data-canvas-no-drag>
                <p>
                    是否将此{label}挂载到角色卡「{detail.data?.asset.title || drop.target.title}」？
                </p>
                {preview.data ? isImage ? <img src={preview.data} alt={drop.source.title} className="max-h-56 w-full rounded-lg bg-muted object-contain" /> : <audio src={preview.data} controls className="w-full" /> : null}
                <p className="break-words text-sm font-medium">{drop.source.title || `未命名${label}`}</p>
                {detail.isError ? <Alert type="error" title="读取角色信息失败，请关闭后重新拖入" /> : null}
                {hasBinding ? <Alert type="warning" title={isImage ? "将新增一套角色造型，已有造型仍保留。" : "将替换角色已有声音，原音频仍保留。"} /> : null}
            </div>
        </AppModal>
    );
}

async function bindCharacterImage(detail: ProjectCharacterDetail, resourceId: string, sourceTitle: string) {
    const definition = detail.character.definition || {};
    const outfits = parseCharacterOutfits(definition, detail.character.representations);
    const existing = outfits.find((item) => item.resourceId === resourceId);
    const nextOutfits = existing ? outfits : [...outfits, { id: `outfit-drop-${Date.now().toString(36)}`, name: sourceTitle.trim() || `造型 ${outfits.length + 1}`, resourceId }];
    const active = existing || nextOutfits[nextOutfits.length - 1];
    const payload = buildCharacterOutfitPersistence(definition, nextOutfits, active.id);
    return replaceCharacterRepresentations(detail.asset.id, payload.representations, payload.definition);
}
