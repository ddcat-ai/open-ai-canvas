import { lazy, Suspense, useEffect, useState } from "react";

import { useEcommerceVideo } from "@/pages/ecommerce/video/use-ecommerce-video";
import { EcommerceVideoResults } from "@/pages/ecommerce/video/video-results";
import { useUserStore } from "@/stores/use-user-store";
import "@/pages/ecommerce/output-gallery.css";
import "@/pages/ecommerce/video/ecommerce-video.css";
import "./shop-video.css";

import { ShopCreationPortal } from "./shop-creation-dock";
import { ShopVideoComposer } from "./shop-video-composer";
import { ShopVideoPending } from "./shop-video-pending";
import { ShopVideoKindPicker, type ShopVideoKind } from "./shop-video-kind-picker";

const ShopVideoGeneration = lazy(() => import("./shop-video-generation").then((module) => ({ default: module.ShopVideoGeneration })));

/** 生成记录中的视频工作区：普通生成与复刻各自持有草稿、报价和任务。 */
export function ShopImageVideo({ active }: { active: boolean }) {
    const scope = useUserStore((store) => store.user?.id);
    const [submittedAt, setSubmittedAt] = useState(0);
    const [generation, setGeneration] = useState(true);
    const state = useEcommerceVideo({ draftNamespace: "shop-image-video", identifyProducts: active && !generation });
    const [generationMounted, setGenerationMounted] = useState(active);

    useEffect(() => {
        if (active && generation) setGenerationMounted(true);
    }, [active, generation]);
    useEffect(() => {
        if (state.feature === "viral") state.setFeature("replace");
    }, [state.feature, state.setFeature]);
    useEffect(() => {
        setSubmittedAt(state.submitting ? Date.now() : 0);
    }, [state.submitting]);

    const selectKind = (value: ShopVideoKind) => {
        setGeneration(value === "generate");
        if (value === "generate") {
            setGenerationMounted(true);
            return;
        }
        if (value === "dance") state.setFeature("dance");
        else {
            state.setFeature("replace");
            state.setKind(value);
        }
    };
    const kindPicker = <ShopVideoKindPicker value={generation ? "generate" : state.feature === "dance" ? "dance" : state.kind} disabledKinds={state.disabledKinds} disabled={state.submitting} onChange={selectKind} />;
    // 剧本创作有自己的历史区；这里展示真实复刻项目。
    const resultState = { ...state, projects: state.projects.filter((project) => !project.parameters.viralSource) };
    return (
        <>
            {generationMounted ? (
                <Suspense fallback={<div role="status">正在载入视频创作…</div>}>
                    <ShopVideoGeneration key={scope} active={active && generation} kindPicker={kindPicker} />
                </Suspense>
            ) : null}
            <div hidden={!active || generation}>
                <div className="sp-page sp-image sim-video ms-scope">
                    <div className="sim-video-results">
                        <EcommerceVideoResults
                            gallery
                            state={resultState}
                            emptyDescription="添加参考视频和替换素材，开始视频复刻"
                            pending={submittedAt ? <ShopVideoPending ratio={state.ratio} since={submittedAt} label="视频生成中" phrases={["上传素材", "登记参考视频", "AI 正在理解原片", "准备逐段生成"]} /> : null}
                        />
                    </div>
                    {active && !generation ? (
                        <ShopCreationPortal>
                            <ShopVideoComposer state={state} toolbarStart={kindPicker} />
                        </ShopCreationPortal>
                    ) : null}
                </div>
            </div>
        </>
    );
}
