import { App, Button, Space } from "antd";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { WorkspacePage } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal";
import { createClientUUID } from "@/lib/client-id";
import { getActiveUserScope } from "@/lib/user-scope";
import type { EcommerceDraft } from "@/services/api/ecommerce";
import { clearDetailProduct, readDetailProduct, startDetailProduct, type DetailCreationMode } from "./detail-entry-state";

const ReferenceDetailWorkbench = lazy(() => import("@/pages/shop/reference-detail-workbench").then((module) => ({ default: module.ReferenceDetailWorkbench })));

export function DetailModeChooser({ scope, draft, onClose, onFree }: { scope: string; draft: EcommerceDraft; onClose: () => void; onFree?: () => void }) {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const [pending, setPending] = useState<DetailCreationMode>();
    const lock = useRef(false);
    const mounted = useRef(false);
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);
    const choose = async (mode: DetailCreationMode) => {
        if (lock.current) return;
        if (mode === "free" && onFree) {
            onFree();
            onClose();
            return;
        }
        lock.current = true;
        setPending(mode);
        try {
            const url = await startDetailProduct(scope, draft, mode);
            if (mounted.current && getActiveUserScope() === scope) {
                onClose();
                navigate(url);
            }
        } catch {
            if (mounted.current) message.error("商品资料暂存失败，请重试");
        } finally {
            lock.current = false;
            if (mounted.current) setPending(undefined);
        }
    };
    return (
        <AppModal open centered title="选择详情图创作方式" footer={null} onCancel={onClose} closable={!pending} mask={{ closable: !pending }} keyboard={!pending}>
            <Space orientation="vertical" style={{ width: "100%" }}>
                <Button block size="large" loading={pending === "free"} disabled={Boolean(pending)} onClick={() => void choose("free")}>
                    自由创作
                </Button>
                <p>在商品创作面板中编写需求，调整策划与生图参数。</p>
                <Button block size="large" loading={pending === "reference"} disabled={Boolean(pending)} onClick={() => void choose("reference")}>
                    参考创作
                </Button>
                <p>选择主图、自动套餐或详情图，按商品素材和参考版式出图。</p>
            </Space>
        </AppModal>
    );
}

export function ReferenceDetailEntry({ scope }: { scope: string }) {
    const [params] = useSearchParams();
    const navigate = useNavigate();
    const id = params.get("new");
    const projectId = params.get("project") || undefined;
    const [seed, setSeed] = useState<{ id: string; draft?: EcommerceDraft; error?: string }>();
    const [copy, setCopy] = useState<EcommerceDraft>();
    useEffect(() => {
        if (!id || projectId) return;
        let cancelled = false;
        readDetailProduct(scope, id)
            .then((draft) => {
                if (!cancelled) setSeed({ id, draft: draft || undefined });
            })
            .catch(() => {
                if (!cancelled) setSeed({ id, error: "本机商品资料读取失败，请刷新重试" });
            });
        return () => {
            cancelled = true;
        };
    }, [scope, id, projectId]);
    const back = () => navigate(`/ecommerce?new=${createClientUUID()}`);
    return (
        <WorkspacePage fluid className="ecommerce-page">
            {!projectId && id && seed?.id !== id ? (
                <p role="status">正在恢复商品资料…</p>
            ) : !projectId && seed?.error ? (
                <p role="alert">{seed.error}</p>
            ) : (
                <Suspense fallback={<p role="status">正在加载参考创作…</p>}>
                    <ReferenceDetailWorkbench
                        key={projectId || id || "new"}
                        workspaceKey={projectId ? undefined : id || undefined}
                        projectId={projectId}
                        initialDraft={seed?.id === id ? seed?.draft : undefined}
                        onBack={back}
                        onCopyProduct={setCopy}
                        onProjectCreated={(created) => {
                            const next = new URLSearchParams({ detailMode: "reference", project: created });
                            if (id) void clearDetailProduct(scope, id).catch(() => undefined);
                            navigate(`/ecommerce?${next}`, { replace: true });
                        }}
                    />
                </Suspense>
            )}
            {copy && <DetailModeChooser scope={scope} draft={copy} onClose={() => setCopy(undefined)} />}
        </WorkspacePage>
    );
}
