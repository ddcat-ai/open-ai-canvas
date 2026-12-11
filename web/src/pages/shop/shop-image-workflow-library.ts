import type { ShopWorkflow } from "./shop-canvas-workflows";

// Each subject has its own material constraints; each recipe defines a distinct deliverable.
export const IMAGE_WORKFLOW_SUBJECTS = [
    ["skincare", "护肤品", "保留瓶身比例、泵头、瓶盖、标签与液体颜色，避免虚构功效文字"],
    ["perfume", "香水", "保留瓶体切面、玻璃厚度、液体色与喷头，控制玻璃高光不过曝"],
    ["jewelry", "首饰", "保留宝石数量、镶嵌位置、链条结构与金属色，不添加钻石"],
    ["bag", "箱包", "保留包型、肩带、缝线、五金与皮革纹理，不增加口袋"],
    ["shoes", "鞋履", "保留鞋楦、鞋底厚度、鞋带与鞋面拼接，不改变左右脚结构"],
    ["apparel", "服装", "保留版型、面料、领口、袖口、印花与褶皱，采用静物陈列，不生成模特"],
    ["watch", "腕表", "保留表盘刻度、指针、表冠、表带与金属质感，不编造品牌"],
    ["headphones", "耳机", "保留耳机轮廓、按键、接口、头梁与充电盒结构，不添加配件"],
    ["cup", "杯具", "保留杯口、把手、釉面、容量比例与真实图案，不增加餐具"],
    ["coffee", "咖啡包装", "保留包装轮廓、封口、标签与原有文字，不编造产地和认证"],
    ["lamp", "台灯", "保留灯罩、底座、开关与电线连接方式，光照符合真实灯具结构"],
    ["chair", "座椅", "保留椅背、椅腿、扶手、坐垫比例与材质，避免改变承重结构"],
] as const;

export const IMAGE_WORKFLOW_RECIPES = [
    ["white", "白底主图", "纯白无缝背景，柔和接触阴影，商品居中完整呈现，占画面约75%，正面平视商业摄影"],
    ["stone", "石台质感", "浅米色石灰岩展台，侧面大柔光，细腻石材表面，商品完整，留白克制的高端静物摄影"],
    ["window", "窗边日光", "真实窗边自然光，浅色木桌与柔和窗格投影，温暖生活方式摄影，背景虚化且不遮挡商品"],
    ["dark", "暗调轮廓", "深灰摄影棚背景，双侧条形轮廓光，低调曝光但商品细节清晰，接触面真实，避免黑色细节丢失"],
    ["botanical", "绿植清新", "浅绿色背景与少量绿叶置于远景，散射晨光，清新自然，不让植物覆盖产品、不暗示成分功效"],
    ["sand", "沙色自然", "干净细沙色背景和原石陈列，暖色斜侧光，商品置于平稳干净台面，保留材质细节"],
    ["color", "纯色海报", "根据商品主色选择低饱和互补色背景，几何展台，明快柔光，商品居中，上方留出四分之一空白，不生成文字"],
    ["flatlay", "俯拍陈列", "垂直俯拍，米白摄影台面，商品自然平放、边缘完整，柔和均匀照明，保持真实重力与比例，不增加套装数量"],
    ["reflection", "镜面倒影", "干净浅灰亮面展台与柔和渐暗背景，自然物理倒影，棚拍柔光，商品锐利且高光不过曝"],
    ["editorial", "杂志留白", "横向编辑摄影构图，商品置于右侧三分之一，左侧大面积干净留白，浅灰背景与侧光，不添加标题、文字或标识"],
] as const;

export const IMAGE_WORKFLOW_LIBRARY: ShopWorkflow[] = IMAGE_WORKFLOW_SUBJECTS.flatMap(([subject, label, constraints]) =>
    IMAGE_WORKFLOW_RECIPES.map(([recipe, title, direction]) => {
        const id = `image-${subject}-${recipe}`;
        return {
            id,
            name: `${label} · ${title}`,
            category: ["bag", "shoes", "apparel"].includes(subject) ? "服饰" : "商品",
            description: `替换一张${label}图片，生成${title}与同风格细节图。`,
            requirements: [`一张清晰的${label}商品图`],
            limitation: "节点图展示制作流程。添加自己的商品图后即可生成。",
            nodes: [
                { id: "product", type: "draft", draftKind: "upload-card", text: `替换${label}商品图`, x: 80, y: 100, materialCategory: "product_image" },
                {
                    id: "hero",
                    type: "draft",
                    draftKind: "chat",
                    text: title,
                    x: 500,
                    y: 100,
                    inputs: ["product"],
                    prompt: `以连接的商品图为唯一商品依据，制作${label}电商${title}。${direction}。${constraints}。保持商品身份、数量、颜色和可见结构一致；不要复制示例商品，不添加水印，不生成拼图。输出一张清晰的商业摄影图片。`,
                },
                {
                    id: "detail",
                    type: "draft",
                    draftKind: "chat",
                    text: "同风格细节图",
                    x: 500,
                    y: 480,
                    inputs: ["product"],
                    prompt: `以连接的商品原图为依据，制作${label}单张材质特写。延续以下光线与背景：${direction}。只选择原图清楚可见的局部，保留真实纹理；${constraints}。不臆造不可见结构、不添加功能说明、文字、水印或拼图。`,
                },
            ],
        };
    }),
);
