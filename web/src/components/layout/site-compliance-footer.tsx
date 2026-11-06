import { ExternalLink } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";

import { cn } from "@/lib/utils";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { AGREEMENT_KINDS, AGREEMENT_TITLES, AGREEMENTS_UPDATED_EVENT, fetchPublicAgreementsCached, type PublicAgreements } from "@/services/api/agreements";

const MIIT_FILING_URL = "https://beian.miit.gov.cn/";

export function SiteComplianceFooter({ className, variant = "default" }: { className?: string; variant?: "default" | "auth" }) {
    const appearance = useAppearanceStore((state) => state.appearance);
    const [agreements, setAgreements] = useState<PublicAgreements | null>(null);
    const { t } = useTranslation();

    useEffect(() => {
        let cancelled = false;
        const load = () => {
            void fetchPublicAgreementsCached()
                .then((docs) => { if (!cancelled) setAgreements(docs); })
                .catch(() => { if (!cancelled) setAgreements(null); });
        };
        load();
        window.addEventListener(AGREEMENTS_UPDATED_EVENT, load);
        return () => {
            cancelled = true;
            window.removeEventListener(AGREEMENTS_UPDATED_EVENT, load);
        };
    }, []);

    return (
        <footer className={cn("site-compliance-footer", variant === "auth" && "is-auth", className)} aria-label={t("account.layout.footer.label")}>
            <span>{appearance.footerCopyright}</span>
            {AGREEMENT_KINDS.filter((kind) => agreements?.[kind].content.trim()).map((kind) => (
                <Link key={kind} to={`/agreement/${kind}`} className="site-compliance-agreement-link">
                    {AGREEMENT_TITLES[kind]}
                </Link>
            ))}
            {appearance.icpFilingEnabled && appearance.icpFilingNumber ? (
                <a href={MIIT_FILING_URL} target="_blank" rel="noopener noreferrer" aria-label={t("account.layout.footer.icpLink", { number: appearance.icpFilingNumber })}>
                    {appearance.icpFilingNumber}
                    <ExternalLink aria-hidden="true" />
                </a>
            ) : null}
        </footer>
    );
}
