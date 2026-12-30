import { useState } from "react";
import { useNavigate } from "react-router";
import { AssetLibraryPickerModal, remoteAssetToPickerItem, type AssetLibraryPickerItem } from "@/components/assets/asset-library-picker-modal";
import { ASSET_CATEGORY_LABELS } from "@/lib/asset-category";
import { creationCanvasHandoffPath } from "@/lib/canvas/canvas-asset-handoff";
import { canvasToolKind, type CanvasTool } from "@/lib/creation/canvas-tools";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { workspaceTeamId } from "@/lib/workspace-routes";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import { uploadCreationAsset } from "./creation-upload";
import { localSavedRemotePendingMessage, saveRemoteAssetsNow } from "@/services/user-data-sync";
import { flushAssetStorePersistence, useAssetStore, type Asset } from "@/stores/use-asset-store";
import { useUserStore } from "@/stores/use-user-store";
import "./canvas-tool-picker.css";

const categories = { all: "全部素材", ...ASSET_CATEGORY_LABELS };
const nextSteps: Record<CanvasTool, string> = {
    remake: "进入画布后，添加参考图，再生成复刻视频。",
    breakdown: "将在画布中创建拉片草稿，运行后生成分镜表。",
    cut: "进入剪辑台后，将视频拖到时间线上开始剪辑。",
    "remove-background": "进入画布后，提取主体并预览透明背景。",
    "try-on": "进入画布后，在换装表中添加服装图。",
    upscale: "选择目标尺寸和插值方式，放大后保留原图。",
    region: "框选想改的区域，再描述每处要改的内容。",
    edit: "进入画布后，描述你想调整的画面细节。",
};

function unavailableReason(asset: Asset) {
    if ((asset.kind !== "image" && asset.kind !== "video") || !resourceIdFromStorageKey(asset.data.storageKey)) return "素材缺少云端文件，请从本机重新上传";
}

function personalSession() {
    const session = captureUserSession();
    const { user, hydrated } = useUserStore.getState();
    if (!user?.id || !hydrated || session.scope !== user.id || workspaceTeamId) throw new Error("请在登录后的个人空间中选择素材");
    return session;
}

export function CanvasToolPicker({ tool, title, onClose }: { tool: CanvasTool; title: string; onClose: () => void }) {
    const navigate = useNavigate();
    const kind = canvasToolKind(tool);
    const media = tool === "try-on" ? "人物图" : kind === "video" ? "视频" : "图片";
    // 远端分页由选择器读取。只补充本次已成功同步的上传，避免把本机缓存 ID 当作远端素材传递。
    const [uploads, setUploads] = useState<AssetLibraryPickerItem[]>([]);
    const onUpload = async (files: FileList) => {
        const session = personalSession();
        const file = files[0];
        if (files.length !== 1 || !file.type.startsWith(`${kind}/`)) throw new Error(`请选择一个${media}文件`);
        const { asset } = await uploadCreationAsset(file);
        assertCurrentUserSession(session);
        if (asset?.kind !== kind) throw new Error(`上传的文件无法用作${media}`);
        const id = useAssetStore.getState().addAsset(asset);
        await flushAssetStorePersistence();
        assertCurrentUserSession(session);
        try {
            await saveRemoteAssetsNow();
        } catch (error) {
            assertCurrentUserSession(session);
            throw new Error(localSavedRemotePendingMessage("素材已保存在本机，云端同步尚未完成", error), { cause: error });
        }
        assertCurrentUserSession(session);
        const saved = useAssetStore.getState().assets.find((item) => item.id === id);
        if (!saved) throw new Error("未找到上传的素材，请刷新素材库后再试");
        const item = remoteAssetToPickerItem(saved, undefined, true);
        setUploads((current) => [item, ...current]);
        return [id];
    };
    return (
        <AssetLibraryPickerModal
            open
            remoteLibrary
            remoteKind={kind}
            remoteItemDisabledReason={unavailableReason}
            acceptRemoteItems
            allowOfficial={false}
            multiple={false}
            items={uploads}
            categoryLabels={categories}
            title={`${title} · 选择${media}`}
            quickPick={{ nextStep: nextSteps[tool], dropLabel: `松开以上传${media}到个人素材库` }}
            emptyDescription={`上传${media}到个人素材库，确认后在画布中打开。`}
            footerNote={`从个人素材库选择${media}，或从本机上传。`}
            confirmLabel={() => "在画布中打开"}
            upload={{ accept: `${kind}/*`, description: `可拖入单个${media}文件`, onUpload }}
            onClose={onClose}
            onConfirm={(ids, items = uploads) => {
                personalSession();
                const item = items.find((entry) => entry.remoteAssetId === ids[0]);
                if (ids.length !== 1 || !item?.asset || item.asset.id !== ids[0] || item.asset.kind !== kind || item.asset.status === "archived") throw new Error(`请重新选择可用的${media}`);
                const path = creationCanvasHandoffPath(ids, 1);
                if (!path) throw new Error("素材 ID 无效，请重新选择");
                onClose();
                navigate(`${path}&studioTool=${encodeURIComponent(tool)}`);
            }}
        />
    );
}
