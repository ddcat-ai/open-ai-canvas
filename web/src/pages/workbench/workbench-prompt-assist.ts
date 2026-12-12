import { runBackendGenerationTask } from "@/services/api/generation-task";
import { resourceStorageKey } from "@/services/api/resources";
import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";
import { selectableModelsByCapability, type AiConfig } from "@/stores/use-config-store";

import type { WorkbenchReference } from "./workbench-composer";

export type WorkbenchAiDirection = {
    id: string;
    title: string;
    description: string;
    guidance: string;
};

const COMMERCE_AI_DIRECTIONS: Record<WorkbenchKind, WorkbenchAiDirection[]> = {
    image: [
        {
            id: "hero",
            title: "高点击主图 / 柔影棚拍",
            description: "突出商品主体与结构质感，干净耐看，适配电商主图",
            guidance: "构图居中饱满，商业棚拍柔光与真实底部接触阴影，严格保留商品外观、Logo 与材质细节。",
        },
        {
            id: "lifestyle",
            title: "生活种草 / 氛围场景",
            description: "融入原木桌面、清晨窗光或日常居家环境，适合小红书种草",
            guidance: "真实自然的居家或户外生活环境，柔和窗光与浅景深虚化，呈现高级松弛的实拍质感。",
        },
        {
            id: "model",
            title: "模特实拍 / 上身展示",
            description: "自然展现穿戴、手持或使用状态，提升买家代入感",
            guidance: "自然时尚的模特展示商品上身或手持使用状态，姿态放松真实，光线均匀通透，保留版型与材质。",
        },
        {
            id: "detail",
            title: "细节特写 / 卖点放大",
            description: "聚焦核心工艺、面料肌理或五金质感，适合详情页配图",
            guidance: "微距商业特写构图，侧逆光清晰勾勒材质肌理与精致工艺细节，背景干净不喧宾夺主。",
        },
    ],
    video: [
        {
            id: "short-ad",
            title: "3 秒吸睛带货短片",
            description: "前 3 秒快速露出商品 + 卖点特写 + 结尾清晰定格",
            guidance: "开场 3 秒内完整露出主体，包含推近或环绕镜头突出核心卖点，节奏明快，结尾定格展示商品 1 秒。",
        },
        {
            id: "hero-loop",
            title: "主图高级展示视频",
            description: "镜头平稳推进或环绕扫光，画面干净高级，适配主图视频",
            guidance: "固定或匀速缓慢推近运镜，柔和光线扫过产品表面高光，主体稳定不形变，高级商业棚拍质感。",
        },
        {
            id: "usage",
            title: "真实开箱 / 使用演示",
            description: "第一视角上手使用或展示功能，增强买家信任感",
            guidance: "真实自然的第一视角或近景演示，人物动作自然连贯，清晰呈现核心使用过程与产品细节。",
        },
        {
            id: "model-walk",
            title: "模特动态穿搭 / 试穿",
            description: "展示服装动态垂感与日常通勤氛围，适合抖音/小红书",
            guidance: "模特在自然光街景或室内中缓步走动并轻转身，跟拍稳定流畅，真实还原服装版型与面料垂感。",
        },
    ],
};

const COMMERCE_AI_PREFERENCES: Record<WorkbenchKind, string[]> = {
    image: ["保留原包装与细节", "柔和自然窗光", "一侧留白方便加字", "极简高级质感"],
    video: ["开场 3 秒露出商品", "运镜缓慢平稳", "结尾定格 1 秒", "自然环境音配乐"],
};

export function resolveWorkbenchAssistTextModel(config: AiConfig): string {
    const models = selectableModelsByCapability(config, "text");
    if (!models.length) return "";
    if (config.textModel && models.includes(config.textModel)) return config.textModel;
    if (config.model && models.includes(config.model)) return config.model;
    return models[0] || "";
}

export function stripPromptMarkdownFence(text: string): string {
    return text
        .trim()
        .replace(/^```[^\n]*\n([\s\S]*?)\n```$/u, "$1")
        .trim();
}

const GENERAL_AI_DIRECTIONS: Record<WorkbenchKind, WorkbenchAiDirection[]> = {
    image: [
        { id: "follow", title: "按我的想法", description: "补充画面细节", guidance: "紧扣用户指定的主体、用途和画风，补充必要的构图、光线与氛围细节。" },
        { id: "illustration", title: "插画", description: "强调配色和画风", guidance: "按用户的想法细化插画风格、色彩和画面层次。" },
        { id: "photo", title: "自然照片", description: "强调真实光线和质感", guidance: "在用户的题材下使用自然光和可信的摄影细节。" },
    ],
    video: [
        { id: "follow", title: "按我的想法", description: "补充动作和画面变化", guidance: "按用户的意图描述主体的动作和起止状态，保持短片可一次生成。" },
        { id: "still", title: "固定镜头", description: "让画面里的主体动起来", guidance: "保持构图与机位稳定，突出一个自然、清晰的动作。" },
        { id: "camera", title: "镜头移动", description: "让景别或视角自然变化", guidance: "为用户的场景选择一种缓慢且连贯的镜头移动。" },
    ],
};

export function workbenchAssistOptions(kind: WorkbenchKind, commerce: boolean) {
    return {
        directions: (commerce ? COMMERCE_AI_DIRECTIONS : GENERAL_AI_DIRECTIONS)[kind],
        preferences: commerce ? COMMERCE_AI_PREFERENCES[kind] : kind === "image" ? ["保留主体外观", "自然光", "一侧留白"] : ["动作自然", "保持原构图", "镜头平稳"],
    };
}

export function workbenchAssistInstructions(kind: WorkbenchKind, commerce: boolean, maxChars: number) {
    const format = kind === "image" ? "一段可直接用于生成图片的画面描述" : "一段可直接用于生成视频的画面描述";
    const role = commerce ? "你是商品营销内容的视觉策划。保留商品外观，使用已知卖点，避免虚构品牌、规格或功效。" : "你帮助用户创作图片或视频。尊重用户的题材、风格和用途，参考素材只用于用户希望保留或修改的内容。";
    const details = kind === "image" ? "写清主体、背景、构图与需要保留或修改的细节。" : "写清主体动作、镜头与画面变化；按用户需求组织单个短镜头。";
    return {
        systemPrompt: `${role}请输出${format}。${details}只输出正文；如果输入包含素材引用，请原样保留合适的 @名称。总字数不超过 ${Math.min(kind === "image" ? 1800 : 2400, maxChars)} 字。`,
        defaultIdea: commerce ? "根据参考素材构思一段商品展示画面。" : kind === "image" ? "根据参考素材构思画面，保留主体特征。" : "根据参考素材构思一个自然、连贯的动作，保持主体特征。",
    };
}

export async function generateWorkbenchPromptAssist(input: {
    kind: WorkbenchKind;
    idea: string;
    commerce: boolean;
    direction: WorkbenchAiDirection;
    preferences: string[];
    tool: WorkbenchTool | null;
    references: WorkbenchReference[];
    maxChars: number;
    config: AiConfig;
    textModel: string;
    signal?: AbortSignal;
    onTextDelta?: (text: string) => void;
}): Promise<string> {
    const textModel = input.textModel.trim();
    if (!textModel) throw new Error("当前没有可用的文本模型，请先在模型设置中启用一个文本模型");

    const readyRefs = input.references.filter((item) => item.resourceId && !item.uploading && !item.error);
    const idea = input.idea.trim();
    if (!idea && !readyRefs.length) throw new Error("请写一句想法，或添加参考素材");

    const imageRefs = readyRefs.filter((item) => item.kind === "image").slice(0, 4);
    const refNotes = readyRefs.map((item) => ({
        mention: `@${item.name}`,
        kind: item.kind,
    }));

    const { systemPrompt, defaultIdea } = workbenchAssistInstructions(input.kind, input.commerce, input.maxChars);

    const userPayload = {
        targetType: input.kind === "image" ? "image_prompt" : "video_script",
        direction: { title: input.direction.title, guidance: input.direction.guidance },
        preferences: input.preferences,
        ...(input.tool ? { sceneTemplate: { name: input.tool.name, description: input.tool.description } } : {}),
        idea: idea || defaultIdea,
        references: refNotes,
    };

    const result = await runBackendGenerationTask({
        mode: "text",
        prompt: JSON.stringify(userPayload),
        config: {
            ...input.config,
            model: textModel,
            taskWorkflowProvider: "model",
            systemPrompt,
        },
        referenceImages: imageRefs.map((item) => ({
            id: item.id,
            name: item.name,
            type: "image/*",
            storageKey: resourceStorageKey(item.resourceId!),
            dataUrl: "",
        })),
        metadata: { source: "workbench-prompt-assist", workbenchKind: input.kind },
        signal: input.signal,
        onTextDelta: input.onTextDelta ? (delta) => input.onTextDelta?.(stripPromptMarkdownFence(delta)) : undefined,
    });

    const cleaned = stripPromptMarkdownFence(result.text || "");
    if (!cleaned) throw new Error("AI 暂时没有生成内容，请调整想法后重试");
    return cleaned.slice(0, input.maxChars);
}
