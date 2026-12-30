import type { CreationMode } from "@/lib/creation-mode";

export type Preset = {
    title: string;
    hint?: string;
    cover?: number;
    mode: CreationMode;
    prompt: string;
};

type Tool = Preset & { hint: string; cover: number };

// 工具图集为 4 × 4，按行优先从零编号。
export function toolCoverPosition(cover: number) {
    return `${((cover % 4) * 100) / 3}% ${(Math.floor(cover / 4) * 100) / 3}%`;
}

export const shortcutPresets = {
    product: { title: "商品档案", mode: "text", prompt: "根据我提供的商品资料，整理品类、规格、材质、适用人群和核心卖点。缺少的信息标为待确认。商品资料：" },
    detail: { title: "电商详情页", mode: "image", prompt: "以参考商品为主体，设计一张电商详情页长图，依次呈现主视觉、卖点、材质特写和使用场景，保持商品外观一致。商品信息：" },
    research: { title: "爆款调研", mode: "text", prompt: "对比以下商品案例的目标人群、定价和内容卖点，结合我提供的数据分析表现差异，列出可以验证的选题。案例：" },
    remix: { title: "视频复刻", mode: "video", prompt: "参照样片的运镜、构图和剪辑节奏，为参考商品生成带货短片，保留商品的包装、比例和标识。样片及商品说明：" },
    breakdown: { title: "智能拉片", mode: "text", prompt: "按时间顺序拆解提供的样片或分镜描述，用表格列出景别、镜头运动、画面、台词和转场，最后总结叙事节奏。素材：" },
    analysis: { title: "素材解析", mode: "text", prompt: "分析我提供的参考素材，拆解主体、背景、光线、色彩和构图，整理成可复用的拍摄方案。素材：" },
    marketing: { title: "营销中心", mode: "text", prompt: "为这款商品规划一次营销活动，列出目标受众、内容主题、发布节奏和三条不同角度的短视频脚本。商品与渠道：" },
} satisfies Record<string, Preset>;

export const recommended: Tool[] = [
    { title: "视频创作", hint: "口播、带货与广告", cover: 0, mode: "video", prompt: "制作一支商品短片。先用真实使用场景吸引注意，再用特写呈现核心卖点，最后定格在商品主视觉。商品与风格：" },
    { title: "深度复刻", hint: "保留运镜，替换主体", cover: 1, mode: "video", prompt: "遵循参考片逐镜的景别、动作与镜头节奏，按以下要求替换主体与场景，保持各镜头间的光线和人物连续。替换要求：" },
    { title: "对话生图", hint: "多图对话生成", cover: 4, mode: "image", prompt: "结合参考图中的主体、构图和光线，生成新的商品场景图。画面要求：" },
    { title: "换装", hint: "试穿指定服饰", cover: 5, mode: "image", prompt: "让人物穿上服装参考图中的衣服，保留人物的姿势、五官和原始背景，准确还原面料纹理与自然褶皱。" },
    { title: "换背景", hint: "替换图片场景", cover: 6, mode: "image", prompt: "保持商品主体、包装文字和构图不变，根据新场景调整接触阴影与环境反射。新背景：" },
    { title: "高清放大", hint: "提升分辨率", cover: 7, mode: "image", prompt: "对参考图进行高清重绘，保留原构图、色彩和文字，补足边缘与表面纹理细节，避免过度锐化。" },
    { title: "图片抠图", hint: "提取商品主体", cover: 8, mode: "image", prompt: "提取参考图中的商品，保留完整轮廓、细小边缘和原始比例，去掉背景与无关物体，输出透明背景的商品图。" },
    { title: "智能重绘", hint: "修复模糊细节", cover: 9, mode: "image", prompt: "根据参考图重绘商品主视觉，保留外形和标识，重新处理材质、布光和高光。风格要求：" },
    { title: "局部重绘", hint: "修改指定区域", cover: 10, mode: "image", prompt: "只修改参考图中指定的区域，保持其他区域与原图一致，注意过渡处的色彩与光影。修改区域与内容：" },
    { title: "详情图", hint: "生成详情长图", cover: 11, mode: "image", prompt: "制作一张突出单个卖点的电商详情图，包含局部特写、清晰的使用场景和文字留白。商品卖点：" },
];

export const videoTools: Tool[] = [
    { title: "叙事短片", hint: "故事转连续镜头", cover: 2, mode: "video", prompt: "用全景交代空间，用中景推动动作，用特写收束情绪，生成一段镜头连贯的叙事短片。故事：" },
    { title: "角色短剧", hint: "演绎角色对手戏", cover: 3, mode: "video", prompt: "基于角色参考图生成一场对手戏，用视线、动作和正反打呈现冲突。人物关系和场景：" },
    { title: "角色设定", hint: "角色四视图", cover: 12, mode: "image", prompt: "绘制同一角色的正面、左侧、右侧和背面四视图，统一身高、服装和光线。角色描述：" },
    { title: "短剧脚本", hint: "策划剧情和台词", cover: 13, mode: "text", prompt: "根据以下主题编写一分钟短剧，分场标出人物、动作、对白与结尾悬念。主题：" },
    { title: "镜头设计", hint: "拆解机位与运镜", cover: 14, mode: "text", prompt: "将以下剧本拆成可拍摄的镜头表，包含时长、机位、景别、焦点和运动轨迹。剧本：" },
    { title: "口播视频", hint: "人物出镜讲解", cover: 15, mode: "video", prompt: "生成自然的正面口播视频，人物看向镜头，表情和手势与文案一致。人物和口播文案：" },
    { title: "商品展示", hint: "材质与细节特写", cover: 4, mode: "video", prompt: "环绕拍摄参考商品，镜头由整体缓推至材质特写，背景干净，保持外观与标识清晰。" },
    { title: "穿搭展示", hint: "模特转身展示", cover: 5, mode: "video", prompt: "模特从远处走近镜头，自然转身展示服装细节，布料随动作轻摆。服装与场地：" },
    { title: "场景空镜", hint: "交代环境氛围", cover: 6, mode: "video", prompt: "拍摄一段无人环境空镜，镜头缓慢横移，前景与远处形成视差。地点和时间：" },
    { title: "分镜九宫格", hint: "多机位构图", cover: 1, mode: "image", prompt: "绘制同一场景的九宫格电影分镜，保持人物与光照统一，只改变机位、景别和构图。场景：" },
];

export const editingTool = { title: "视频剪辑", mode: "video", prompt: "根据提供的镜头和目标时长安排剪辑节奏。" } satisfies Preset;

const productImage = { title: "商品作图", mode: "image", prompt: "为参考商品拍摄一张电商主图，保留包装与商标，突出主体的材质和细节。商品和场景：" } satisfies Preset;

export const allCreationPresets = [...Object.values(shortcutPresets), ...recommended, ...videoTools, editingTool, productImage];
