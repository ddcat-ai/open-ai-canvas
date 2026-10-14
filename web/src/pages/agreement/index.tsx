import { useEffect, useState } from "react";
import dayjs from "dayjs";
import { ArrowLeft } from "lucide-react";
import { Button } from "antd";
import { Link, useNavigate, useParams } from "react-router";

import { WorkspaceState } from "@/components/layout/workspace-state";
import { FullScreenLoader } from "@/components/ui/aceternity/full-screen-loader";
import { AnnouncementContent } from "@/components/ui/announcement-content";
import { AGREEMENT_KINDS, AGREEMENT_TITLES, getPublicAgreements, isAgreementKind, type AgreementKind, type PublicAgreements } from "@/services/api/agreements";
import { cn } from "@/lib/utils";

// 公开协议页：未登录可访问（登录/注册勾选处从这里打开全文）。
export default function AgreementPage() {
    const { kind } = useParams();
    const [docs, setDocs] = useState<PublicAgreements | null>(null);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");

    useEffect(() => {
        const controller = new AbortController();
        setLoading(true);
        setLoadError("");
        getPublicAgreements(controller.signal)
            .then(setDocs)
            .catch((error) => {
                if (!controller.signal.aborted) setLoadError(error instanceof Error ? error.message : "协议读取失败");
            })
            .finally(() => {
                if (!controller.signal.aborted) setLoading(false);
            });
        return () => controller.abort();
    }, []);

    if (!isAgreementKind(kind)) {
        return (
            <AgreementShell>
                <WorkspaceState icon="error" title="协议不存在" description="请从站点页脚或登录页的协议链接进入。" action={<Link to="/"><Button>返回首页</Button></Link>} />
            </AgreementShell>
        );
    }
    const activeKind = kind;

    if (loading) return <FullScreenLoader label="正在打开协议" detail="读取协议全文" />;

    if (loadError || !docs) {
        return (
            <AgreementShell>
                <WorkspaceState icon="error" title="协议暂不可用" description={loadError || "请稍后重试。"} action={<Button onClick={() => window.location.reload()}>重试</Button>} />
            </AgreementShell>
        );
    }

    const doc = docs[activeKind];
    if (!doc.content.trim()) {
        return (
            <AgreementShell>
                <WorkspaceState icon="empty" title={`${AGREEMENT_TITLES[activeKind]}尚未发布`} description="管理员还未发布这份协议内容。" action={<Link to="/"><Button>返回首页</Button></Link>} />
            </AgreementShell>
        );
    }

    return (
        <AgreementShell>
            <header className="mb-6 text-center">
                <h1 className="text-2xl font-semibold tracking-tight text-foreground">{AGREEMENT_TITLES[activeKind]}</h1>
                {doc.updatedAt ? <p className="mt-2 text-xs text-foreground/50">更新于 {dayjs(doc.updatedAt).format("YYYY年MM月DD日")}</p> : null}
            </header>
            {AGREEMENT_KINDS.filter((candidate) => docs[candidate].content.trim()).length > 1 ? (
                <nav className="mb-6 flex flex-wrap justify-center gap-2" aria-label="协议切换">
                    {AGREEMENT_KINDS.filter((candidate) => docs[candidate].content.trim()).map((candidate) => (
                        <Link
                            key={candidate}
                            to={`/agreement/${candidate}`}
                            className={cn(
                                "rounded-full border px-3 py-1.5 text-xs font-medium transition-colors",
                                candidate === activeKind ? "border-primary/40 bg-primary/10 text-primary" : "border-border text-foreground/60 hover:text-foreground",
                            )}
                        >
                            {AGREEMENT_TITLES[candidate]}
                        </Link>
                    ))}
                </nav>
            ) : null}
            <article className="px-1 py-4 sm:px-4 sm:py-6">
                <AnnouncementContent content={doc.content} className="text-sm leading-7 text-foreground/85" />
            </article>
        </AgreementShell>
    );
}

function AgreementShell({ children }: { children: React.ReactNode }) {
    const navigate = useNavigate();
    return (
        <main className="agreement-page bg-background">
            <div className="mx-auto w-full max-w-3xl px-4 py-8 sm:px-6">
                <button type="button" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate("/"))} className="mb-6 inline-flex items-center gap-1.5 rounded-md text-sm text-foreground/60 transition-colors hover:text-foreground">
                    <ArrowLeft className="size-4" aria-hidden="true" />
                    返回
                </button>
                {children}
            </div>
        </main>
    );
}
