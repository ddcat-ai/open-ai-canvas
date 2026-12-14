import { getCanvasNodesBounds, viewportForBounds } from "@/lib/canvas/canvas-viewport";
import { App } from "antd";
import { useEffect, useState, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { CanvasRefreshShell } from "@/pages/canvas/canvas-refresh-shell";
import { flushCanvasStorePersistence, useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useUserStore } from "@/stores/use-user-store";
import { localSavedRemotePendingMessage, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { recoverCanvasCoverNodes } from "./shop-canvas-cover-recovery";
import { readShopCanvasProjects, saveShopCanvasProjects, shopCanvasProjectLayerKey } from "./shop-canvas-projects";
import { importShopLayers } from "./shop-workflow-import";

async function prepareProject(userId: string, id: string) {
    const session = captureUserSession();
    if (session.scope !== userId) throw new Error("账号已切换，请重新打开项目");
    const project = readShopCanvasProjects(userId).find((item) => item.id === id);
    if (!project) throw new Error("当前账号的本机列表中没有这个项目");
    if (project.unified) return;
    const storage = localForageStorageForScope(userId);
    const key = shopCanvasProjectLayerKey(userId, id);
    const [snapshot, draftData] = await Promise.all([storage.getItem(key), storage.getItem("shop-canvas-drafts:" + id)]);
    const raw = JSON.parse(snapshot ?? localStorage.getItem(key) ?? "[]");
    if (!Array.isArray(raw)) throw new Error("项目数据无法读取，已保留原始内容");
    const layers = await recoverCanvasCoverNodes(userId, raw);
    assertCurrentUserSession(session);
    if (layers.length !== raw.length) throw new Error("旧项目包含无法读取的节点，已保留原始数据");
    const drafts = new Map<string, unknown>(JSON.parse(draftData || "[]"));
    const store = useCanvasStore.getState();
    if (!store.openProject(id)) {
        const graph = importShopLayers(layers.map((layer) => ({ ...layer, config: drafts.get(layer.id) ?? layer.config })));
        store.createDraftProject(project.name, id);
        const bounds = getCanvasNodesBounds(graph.nodes);
        const viewport = bounds ? viewportForBounds(bounds, { width: window.innerWidth, height: window.innerHeight }, { padding: window.innerWidth < 640 ? 36 : 96, maxScale: 1 }) : undefined;
        store.updateProject(id, { ...graph, ...(viewport ? { viewport } : {}) });
    }
    if (store.getDraftProject(id)) return;
    await flushCanvasStorePersistence();
    assertCurrentUserSession(session);
    saveShopCanvasProjects(
        userId,
        readShopCanvasProjects(userId).map((item) => (item.id === id ? { ...item, unified: true } : item)),
    );
    try {
        await saveRemoteUserDataNow(id);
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
