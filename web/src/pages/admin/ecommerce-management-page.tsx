import { lazy, Suspense, useMemo } from "react";
import { Skeleton } from "antd";
import { useLocation } from "react-router";
import { AdminPageFrame } from "./components/admin-shell";
import "./ecommerce-management.css";

const EcommerceKnowledgePage = lazy(() => import("./ecommerce-knowledge-page"));
const EcommerceSkillsPage = lazy(() => import("./ecommerce-skills-page"));
const EcommerceCategoriesPage = lazy(() => import("./ecommerce-categories-page"));

type Tab = "knowledge" | "skills" | "categories";

/** 电商 Agent 策划时依赖的知识、技能方法与行业品类；子视图切换由页头下方的 AdminHubTabs 统一承载。 */
export default function EcommerceManagementPage() {
    const { pathname } = useLocation();
    const active = useMemo<Tab>(() => (pathname.endsWith("/skills") ? "skills" : pathname.endsWith("/categories") ? "categories" : "knowledge"), [pathname]);

    return (
        <AdminPageFrame title={active === "skills" ? "创作 Skills" : active === "categories" ? "行业品类" : "视觉知识库"} description="电商 Agent 策划时检索的视觉知识、调用的创作 Skills，以及按商品定位方法的行业品类" scroll>
            <div className="eal-page">
                <Suspense fallback={<Skeleton active paragraph={{ rows: 8 }} />}>
                    {active === "knowledge" ? <EcommerceKnowledgePage /> : null}
                    {active === "skills" ? <EcommerceSkillsPage /> : null}
                    {active === "categories" ? <EcommerceCategoriesPage /> : null}
                </Suspense>
            </div>
        </AdminPageFrame>
    );
}
