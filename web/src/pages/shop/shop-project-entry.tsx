import { getCanvasNodesBounds, viewportForBounds } from "@/lib/canvas/canvas-viewport";
import { App } from "antd";
import { useEffect, useState, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { CanvasRefreshShell } from "@/pages/canvas/canvas-refresh-shell";
import { flushCanvasStorePersistence, useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useUserStore } from "@/stores/use-user-store";
import { loadCanvasProjectForEditing, localSavedRemotePendingMessage, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { hasPendingShopMedia, hasPendingVideo, readLegacyShopLayers } from "./shop-canvas-cover-recovery";
import { readShopCanvasProjects, saveShopCanvasProjects } from "./shop-canvas-projects";
import { fillPendingShopMedia, importShopLayers } from "./shop-workflow-import";

async function prepareProject(userId: string, id: string) {
    const session = captureUserSession();
    if (session.scope !== userId) throw new Error("账号已切换，请重新打开项目");
    const project = readShopCanvasProjects(userId).find((item) => item.id === id);
    if (!project) throw new Error("当前账号的本机列表中没有这个项目");
    const hasPending = hasPendingShopMedia(project);
    if (project.unified && project.pendingImages && !hasPending) return;
    let layers;
    try {
        layers = await readLegacyShopLayers(userId, id, project.unified ? project : undefined);
    } catch (error) {
        assertCurrentUserSession(session);
        if (!project.unified || hasPending) throw error;
        // 旧版本已迁移的画布只需补查一次图片，保留快照供下次重试。
        return "旧素材记录读取失败，已保留现有画布，下次打开时会重试";
    }
    assertCurrentUserSession(session);
    const pendingVideoIds = layers.filter(hasPendingVideo).map((layer) => layer.id);
    const pendingImages = layers.flatMap((layer) => (layer.imagePending ? [{ id: layer.id, taskId: layer.imagePending.taskId }] : []));
    const warning = pendingVideoIds.length || pendingImages.length ? "部分旧素材尚未取回，下次打开项目时会继续查询" : undefined;
    const store = useCanvasStore.getState();
    let changed = !project.unified;
    if (project.unified) {
        if (layers.some((layer) => layer.resourceId && !layer.videoFailed)) {
            const current = await loadCanvasProjectForEditing(id);
            assertCurrentUserSession(session);
            if (!current) throw new Error("无法读取画布，已保留旧素材记录");
            const nodes = fillPendingShopMedia(current.nodes, layers);
            changed = nodes.some((node, index) => node !== current.nodes[index]);
            if (changed) store.updateProject(id, { nodes });
        }
    } else if (!store.openProject(id)) {
        const graph = importShopLayers(layers);
        store.createDraftProject(project.name, id);
        const bounds = getCanvasNodesBounds(graph.nodes);
        const viewport = bounds ? viewportForBounds(bounds, { width: window.innerWidth, height: window.innerHeight }, { padding: window.innerWidth < 640 ? 36 : 96, maxScale: 1 }) : undefined;
        store.updateProject(id, { ...graph, ...(viewport ? { viewport } : {}) });
    }
    if (store.getDraftProject(id)) return;
    if (changed) await flushCanvasStorePersistence();
    assertCurrentUserSession(session);
    saveShopCanvasProjects(
        userId,
        readShopCanvasProjects(userId).map((item) => (item.id === id ? { ...item, unified: true, pendingVideoIds: pendingVideoIds.length ? pendingVideoIds : undefined, pendingImages } : item)),
    );
    if (!changed) return warning;
    try {
        await saveRemoteUserDataNow(id);
        return warning;
    } catch (error) {
        assertCurrentUserSession(session);
        return localSavedRemotePendingMessage("已保存到本机", error);
    }
}

const opening = new Map<string, Promise<string | undefined>>();
export default function ShopProjectEntry({ children }: { children: ReactNode }) {
    const { id = "" } = useParams();
    const userId = useUserStore((state) => state.user?.id);
    const hydrated = useCanvasStore((state) => state.hydrated);
    const { message } = App.useApp();
    const navigate = useNavigate();
    const [ready, setReady] = useState("");
    const key = userId + ":" + id;
    useEffect(() => {
        if (!hydrated || !userId) return;
        let active = true;
        const task = opening.get(key) ?? prepareProject(userId, id).finally(() => opening.delete(key));
        opening.set(key, task);
        void task.then(
            (warning) => {
                if (!active) return;
                if (warning) message.warning(warning);
                setReady(key);
            },
            (error) => {
                if (!active) return;
                message.error(error instanceof Error ? error.message : "项目打开失败，请重试");
                navigate("/shop/canvas", { replace: true });
            },
        );
        return () => {
            active = false;
        };
    }, [hydrated, userId, id, key, navigate, message]);
    useEffect(() => {
        if (ready !== key || !userId) return;
        const sync = () => {
            const store = useCanvasStore.getState();
            const project = store.openProject(id);
            if (!project || !store.hydrated || useUserStore.getState().user?.id !== userId) return;
            const current = readShopCanvasProjects(userId);
            const card = current.find((item) => item.id === id);
            const unified = !store.getDraftProject(id);
            if (!card || (card.name === project.title && card.updatedAt === project.updatedAt && Boolean(card.unified) === unified)) return;
            saveShopCanvasProjects(
                userId,
                current.map((item) => (item === card ? { ...item, name: project.title, updatedAt: project.updatedAt, unified } : item)),
            );
        };
        sync();
        return useCanvasStore.subscribe((next, prev) => {
            if (next.projects !== prev.projects || next.drafts !== prev.drafts) sync();
        });
    }, [ready, key, userId, id]);
    return ready === key ? children : <CanvasRefreshShell />;
}
