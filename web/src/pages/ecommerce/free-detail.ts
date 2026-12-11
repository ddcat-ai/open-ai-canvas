import type { EcommerceDraft, EcommercePlan, EcommercePlanImage } from "@/services/api/ecommerce";

export const isFreeDetail = (draft: EcommerceDraft) => draft.imageType === "detail" && draft.detailCreationMode === "free";

export function freeDetailPlannerPrompt(draft: EcommerceDraft) {
    return `为本商品原创一张连续长详情页，严格按用户选择的 ${draft.count} 屏输出；参考图选填，仅借鉴设计灵感，不按长图分屏，不循环参考包装。根据后台知识库、商品事实与用户补充要求组织完整购买叙事。
从商品本色与包装提取主色、辅助色、中性色和文字色，用户明确配色优先；在 visualStrategy 写色值、比例、字体层级、版心、用光与材质。不同屏根据内容安排局部微距、场景、人物、图解、参数和纯信息，不要求每屏商品出镜。
逐项落实 instruction 和每屏大纲，不能将灵感图的品牌、参数或功效当作商品事实。unknown 写 uncertainFacts；所有上图文案使用所选语言，copy 只写成品文字，不能写内部指令。
每屏 productView 为 whole/detail/supporting/none；非末屏 bottomJoin 必填左中右颜色、纹理、渐变方向、曲面和装饰经过接线的位置、尺度及切线方向。下一屏上沿沿用上一屏 bottomJoin，自然延伸为同一整体，不加分隔条、框线或空白。人物脸、标题与商品关键细节避开接线。
输入：${JSON.stringify(draft)}
输出严格 JSON：{"productSummary":string,"confirmedFacts":string[],"uncertainFacts":string[],"visualStrategy":string,"qualityChecks":string[],"images":[{"id":string,"imageType":"detail","platform":string,"language":string,"goal":string,"theme":string,"composition":string,"mainVisual":string,"verifiedClaims":string,"performanceAngle":string,"informationComponent":string,"copy":string,"lighting":string,"fidelity":string,"prompt":string,"negativePrompt":string,"imageModel":string,"ratio":string,"resolution":string,"productView":"whole"|"detail"|"supporting"|"none","bottomJoin":string}]}。
id 从 image-1 起递增，按 autoPackage.slots 的比例、主题和顺序出图，其他设置采用输入值。performanceAngle 以已证实性能/可见设计/实际操作/场景体验/选购决策之一加“｜”描述依据；informationComponent 以卖点总览/标题导语/细节放大窗/场景注释/侧栏目录/规格卡/步骤编号/双栏对照/图标组/留白收束/无文字陈列之一加“｜”描述具体位置、层级和间距。每张 prompt 重述整套视觉系统及本页主体。禁止 referenceScreen、taskId、manualPrompt。`;
}

export function freeDetailImageDirection(image: EcommercePlanImage, pages?: EcommercePlan["images"]) {
    const subject =
        image.productView === "none"
            ? "本屏商品不出镜，不补入整件、包装或商品缩略图。"
            : image.productView === "detail"
              ? "只呈现指定的真实局部，不补全整件，不另摆包装。"
              : image.productView === "supporting"
                ? "商品仅作配角，让人物、环境或信息主导。"
                : "商品整件作为主视觉，保持真实外观与比例。";
    const index = pages?.findIndex((page) => page.id === image.id) ?? -1;
    return [
        subject,
        index > 0 && pages?.[index - 1].bottomJoin && "【上边缘衔接】" + pages[index - 1].bottomJoin,
        image.bottomJoin && "【下边缘衔接】" + image.bottomJoin,
        "统一商品主辅色、字体、版心和光向；背景纹理、台面与曲面满版延伸到接线，不加横色条、外框、页脚或空白隔断。参考图仅作灵感，不强制复制布局。只生成本屏。",
    ]
        .filter(Boolean)
        .join("\n");
}
