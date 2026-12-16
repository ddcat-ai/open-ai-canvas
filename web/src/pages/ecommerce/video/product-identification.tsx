import { LoaderCircle, RotateCw } from "lucide-react";
import type { ReactNode } from "react";
import type { ProductIdentificationField } from "./use-product-identification";
import "./product-identification.css";

export function ProductIdentification({ field, label, children }: { field: ProductIdentificationField; label: string; children: ReactNode }) {
    if (!field.visible) return null;
    if (field.pending)
        return (
            <div role="status" className="ecv-identifying">
                <LoaderCircle size={14} className="animate-spin" aria-hidden />
                <span>{label}</span>
                <span>正在识别…</span>
                <button type="button" onClick={() => field.change("")}>
                    跳过
                </button>
            </div>
        );
    const uncertain = field.status === "failed" || field.status === "unclear";
    return (
        <div className="ecv-identified">
            {children}
            {(uncertain || field.cleared) && (
                <div className="ecv-identification-note" role="status">
                    {uncertain && <span>{field.status === "failed" ? "识别暂时不可用" : "未能确定商品"}，可以留空或修改</span>}
                    <button type="button" aria-label={"重新识别" + label} onClick={field.retry}>
                        <RotateCw size={12} aria-hidden />
                        重新识别
                    </button>
                </div>
            )}
        </div>
    );
}
