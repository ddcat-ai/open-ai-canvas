import { lazy, Suspense, useState } from "react";

import type { SubscriptionPlanView } from "@/services/api/subscriptions";
import "./subscriptions.css";

import { AdminPageFrame } from "../components/admin-shell";
import { BillingCopyPanel } from "./billing-copy-panel";
import { CustomTopupPanel } from "./custom-topup-panel";

const SubscriptionsPanel = lazy(() => import("./subscriptions-panel"));

export default function SubscriptionsPage() {
    const [editorOpen, setEditorOpen] = useState(false);
    const [editingPlan, setEditingPlan] = useState<SubscriptionPlanView | null>(null);

    return (
        <AdminPageFrame title="订阅套餐" description="套餐规格、额度、权益与可用范围运营" scroll>
            <BillingCopyPanel />
            <CustomTopupPanel />
            <Suspense fallback={<div className="py-16 text-center text-sm text-foreground/50">正在读取订阅套餐...</div>}>
                <SubscriptionsPanel
                    editorOpen={editorOpen}
                    onEditorOpenChange={setEditorOpen}
                    editingPlan={editingPlan}
                    onEditingPlanChange={setEditingPlan}
                />
            </Suspense>
        </AdminPageFrame>
    );
}
