import { useEffect, useState } from "react";
import { Button } from "antd";
import { Eye, LogIn, Share2 } from "lucide-react";
import { Link, useParams } from "react-router";

import { AuthLoginLink } from "@/components/auth/auth-login-link";
import { ReadOnlyCanvasStage } from "@/components/canvas/read-only-canvas-stage";
import { FullScreenLoader } from "@/components/ui/aceternity/full-screen-loader";
import { WorkspaceState } from "@/components/layout/workspace-state";
import { canvasAppearanceBaseTheme, canvasAppearanceForTheme, normalizeCanvasAppearance } from "@/lib/canvas/canvas-appearance";
import { canvasThemes } from "@/lib/canvas-theme";
import { getPublicCanvasShare, type PublicCanvasShareProject } from "@/services/api/canvas-share";
import { useCanvasThemeStore, useCanvasThemeScope } from "@/stores/canvas/use-canvas-theme-store";
import { useThemePack } from "@/themes/use-theme-pack";
import { useAppearanceStore } from "@/stores/use-appearance-store";

export default function SharedCanvasPage() {
    useCanvasThemeScope();
    const { token = "" } = useParams();
    const colorTheme = useCanvasThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [project, setProject] = useState<PublicCanvasShareProject | null>(null);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const pack = useThemePack();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);

    useEffect(() => {
        let active = true;
        const themeBeforeShare = useCanvasThemeStore.getState().theme;
        let appliedShareTheme: typeof themeBeforeShare | null = null;
        let themeChangedAfterApply = false;
        const unsubscribeTheme = useCanvasThemeStore.subscribe((state, previous) => {
            if (appliedShareTheme && state.theme !== previous.theme && state.theme !== appliedShareTheme) themeChangedAfterApply = true;
        });
        setLoading(true);
        setLoadError("");
        getPublicCanvasShare(token)
            .then(({ project: nextProject }) => {
                if (!active) return;
                setProject(nextProject);
                const nextAppearance = nextProject.appearance ? normalizeCanvasAppearance(nextProject.appearance, themeBeforeShare) : canvasAppearanceForTheme(themeBeforeShare);
                appliedShareTheme = canvasAppearanceBaseTheme(nextAppearance, themeBeforeShare);
                useCanvasThemeStore.getState().setTheme(appliedShareTheme);
            })
            .catch((error) => {
                if (active) setLoadError(error instanceof Error ? error.message : "分享链接无效或已失效");
            })
            .finally(() => {
                if (active) setLoading(false);
            });
        return () => {
            active = false;
            unsubscribeTheme();
            if (appliedShareTheme && !themeChangedAfterApply && useCanvasThemeStore.getState().theme === appliedShareTheme) {
                useCanvasThemeStore.getState().setTheme(themeBeforeShare);
            }
        };
    }, [token]);

    if (loading) return <FullScreenLoader label="正在打开共享画布" detail="读取节点、连线和视图状态" />;
    if (loadError || !project)
        return (
            <div className="grid h-screen place-items-center px-5" style={{ background: theme.canvas.background }}>
                <WorkspaceState
                    icon="error"
                    title="分享链接不可用"
                    description={loadError || "分享链接无效或已失效"}
                    action={
                        <Link to="/">
                            <Button>返回首页</Button>
                        </Link>
                    }
                />
            </div>
        );

    return (
        <main className="relative h-screen overflow-hidden">
            <header className="pointer-events-none absolute inset-x-0 top-0 z-[var(--z-panel-floating)] flex h-16 items-center justify-between px-5" style={{ color: theme.node.text }}>
                <div className="pointer-events-auto flex min-w-0 items-center gap-3">
                    <Share2 className="size-4" style={{ color: theme.node.muted }} />
                    <span className="max-w-[45vw] truncate text-base font-semibold">{project.title || "共享画布"}</span>
                    <span className="inline-flex items-center gap-1 text-xs" style={{ color: theme.node.muted }}>
                        <Eye className="size-3.5" />
                        只读分享
                    </span>
                </div>
                <AuthLoginLink className="pointer-events-auto">
                    <Button type="text" icon={<LogIn className="size-4" />}>
                        登录
                    </Button>
                </AuthLoginLink>
            </header>

            <ReadOnlyCanvasStage
                project={project}
                allowTempNodes
                readOnlyMessage="未授权：分享画布仅供查看，该操作不会执行。"
                className="relative h-screen overflow-hidden"
                footerHint={
                    <>
                        访客操作仅在当前页面临时生效
                        {pack?.copy?.sealGlyph ? (
                            <span className="shared-canvas-signature">
                                <i aria-hidden="true">{pack.copy.sealGlyph}</i>
                                {brandName}
                            </span>
                        ) : null}
                    </>
                }
            />
        </main>
    );
}
