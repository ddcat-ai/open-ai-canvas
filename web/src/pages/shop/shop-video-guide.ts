import type { MaterialSlot, ReplaceKind } from "@/pages/ecommerce/video/video-kinds";

type Guide = {
    title: string;
    summary: string;
    direction: string;
    material: string;
    example: string;
};

export const VIDEO_GUIDES: Record<ReplaceKind | "dance", Guide> = {
    model: {
        title: "更换模特",
        summary: "沿用原片动作与走位",
        direction: "选用光线均匀的全身照，让新模特沿用原片的姿态与步伐。",
        material: "模特全身照",
        example: "模特转身时看向镜头，保留原片的步伐和光线。",
    },
    clothing: {
        title: "更换服饰",
        summary: "保留人物，展示新款服饰",
        direction: "先上传服装正面图，遇到转身镜头可补充背面图。",
        material: "服装正面图",
        example: "保留模特的发型和配饰，转身时展现裙摆的垂坠感。",
    },
    face: {
        title: "更换人脸",
        summary: "仅换面部，保留发型与造型",
        direction: "选择已获授权的清晰人像，尽量避免遮挡五官。",
        material: "正脸照",
        example: "沿用原片的表情和视线方向，保留发型与耳饰。",
    },
    background: {
        title: "更换背景",
        summary: "保留主体，切换拍摄场景",
        direction: "选择与原片视角接近的场景图，让人物和商品自然融入新环境。",
        material: "场景图",
        example: "将场景换成临窗展台，让光线从画面左侧照向商品。",
    },
    product: {
        title: "更换商品",
        summary: "沿用原片的商品展示方式",
        direction: "用新产品延续原片的展示节奏，细节与包装可另配参考图。",
        material: "商品主图",
        example: "保留手持动作，特写时让瓶身标识清晰可见。",
    },
    "precise-product": {
        title: "框选商品替换",
        summary: "多件商品中，只换指定一件",
        direction: "框选原片中的商品，确认跟踪结果后，用新产品替换。",
        material: "商品主图",
        example: "只替换手里的白色瓶子，桌面上的同款商品保持原样。",
    },
    "precise-person": {
        title: "框选人物替换",
        summary: "多人同框时，只换指定人物",
        direction: "框选原片中的人物，确认跟踪结果后，换成指定模特。",
        material: "模特全身照",
        example: "只替换画面左侧的模特，保留其他人的动作和服饰。",
    },
    combination: {
        title: "组合替换",
        summary: "自由搭配商品、模特与背景",
        direction: "至少选择一类素材，可同时更换商品、模特和背景。",
        material: "商品图、模特照或背景图",
        example: "换成新模特和新产品，保留原片的展台与拍摄角度。",
    },
    dance: {
        title: "舞蹈复刻",
        summary: "让新舞者跟随原片起舞",
        direction: "选择舞步完整的参考视频，上传新舞者的全身照。",
        material: "舞者全身照",
        example: "沿用原片的舞步和节拍，转身时保持全身入镜。",
    },
};

// 上传提示只用于空白素材位。保留原有素材名，避免更改 @ 引用和提交内容。
export function uploadGuide(slot: MaterialSlot, mode: ReplaceKind | "dance") {
    const range = slot.max === 1 ? "1 张" : `1–${slot.max} 张`;
    const count = `按需 · ${range}`;
    switch (slot.key) {
        case "product":
            return ["上传需要替换的产品", mode === "combination" ? count : `新产品主图 · ${range}`];
        case "detail":
            return ["补充细节图或参数表", `选填 · 最多 ${slot.max} 张`];
        case "packaging":
            return ["补充产品包装图", "选填 · 1 张"];
        case "model":
            return [mode === "dance" ? "上传舞者全身照" : "上传新模特全身照", mode === "combination" ? count : `同一人物 · ${range}`];
        case "face":
            return ["上传清晰正脸照", `同一人物 · ${range}`];
        case "front":
            return ["上传服装正面图", "平铺或上身照 · 1 张"];
        case "back":
            return ["补充服装背面图", "选填 · 1 张"];
        case "background":
            return ["上传新的背景图", mode === "combination" ? count : `同一场景 · ${range}`];
        default:
            return [`上传${slot.label}`, range];
    }
}
