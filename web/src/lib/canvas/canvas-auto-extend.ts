import { nanoid } from "nanoid";

import { layoutCanvasAuto } from "@/lib/canvas/canvas-layout";
import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/types/canvas";

export type CanvasAutoExtendKind = "all" | "story" | "character" | "scene" | "storyboard";
export type CanvasAutoExtendDepth = "light" | "standard" | "deep";
export type CanvasAutoExtendSource = "blank" | "continue";

export type CanvasAutoExtendRequest = {
    idea: string;
    kind: CanvasAutoExtendKind;
    depth: CanvasAutoExtendDepth;
    source: CanvasAutoExtendSource;
};

export type CanvasAutoExtendNodeType = "text" | "image" | "video";

export type CanvasAutoExtendNode = {
    key: string;
    type: CanvasAutoExtendNodeType;
    title: string;
    content?: string;
    prompt?: string;
    parentKey?: string;
};

export type CanvasAutoExtendPlan = {
    title: string;
    summary: string;
    nodes: CanvasAutoExtendNode[];
};

const KIND_LABEL: Record<CanvasAutoExtendKind, string> = {
    all: "故事、人物、场景、分镜全套",
    story: "故事骨架与分场",
    character: "人物卡与人物关系",
    scene: "场景卡与场景参考图",
    storyboard: "分镜表与分镜画面",
};

const DEPTH_LIMIT: Record<CanvasAutoExtendDepth, number> = {
    light: 6,
    standard: 12,
    deep: 20,
};

const NODE_TYPE: Record<CanvasAutoExtendNodeType, string> = {
    text: CanvasNodeType.Text,
    image: CanvasNodeType.Image,
    video: CanvasNodeType.Video,
};

function shortIdea(idea: string, length = 26) {
    const text = idea.replace(/\s+/g, " ").trim();
    return text.length > length ? `${text.slice(0, length)}…` : text || "未命名故事";
}

function fallbackNodes(request: CanvasAutoExtendRequest): CanvasAutoExtendNode[] {
    const subject = shortIdea(request.idea, 18);
    const core: CanvasAutoExtendNode[] = [
        {
            key: "story",
            type: "text",
            title: `故事骨架 · ${subject}`,
            content: `一句话设定：${request.idea || "延续当前画布，补完故事骨架。"}\n\n核心冲突：主角想要什么、被什么阻挡、代价是什么。\n\n三幕推进：\n1. 建立日常与缺口；\n2. 意外事件把主角推入不可逆的选择；\n3. 在最坏的时刻完成反击，留下余味。`,
            prompt: "把这句话扩写成三幕故事骨架，明确主角欲望、阻力、转折与结局。",
        },
        {
            key: "character-lead",
            type: "text",
            title: "人物卡 · 主角",
            content: `姓名：待定\n年龄：28 岁左右\n外观：清瘦、眼神警觉，常穿深色旧外套。\n性格：克制、嘴硬、对陌生人保持距离。\n欲望：证明自己不是失败者。\n秘密：曾经做过一件无法挽回的事。\n人物弧光：从逃避到承担。`,
            prompt: "人物三视图，28岁亚洲男性，清瘦，深色旧外套，克制警觉的眼神，电影感写实，中性灰背景，全身，正面/侧面/背面。",
            parentKey: "story",
        },
        {
            key: "character-ally",
            type: "text",
            title: "人物卡 · 同伴",
            content: `姓名：待定\n年龄：24 岁左右\n外观：短发、明亮眼睛、随身旧相机。\n性格：话多、直觉准、在关键时刻异常冷静。\n功能：替观众提问，也替主角保留人性。\n与主角关系：互相不信任，但被迫同行。`,
            prompt: "人物三视图，24岁亚洲女性，短发，明亮眼睛，旧相机，轻便外套，电影感写实，中性灰背景，全身。",
            parentKey: "story",
        },
        {
            key: "scene-home",
            type: "text",
            title: "场景卡 · 主角的住处",
            content: `时间：深夜\n地点：城中村顶层加盖房\n光线：走廊冷白灯 + 窗外霓虹\n美术：潮湿墙面、旧风扇、堆满外卖箱的角落\n气味：油烟、雨水、铁锈\n情绪：疲惫但暂时安全。`,
            prompt: "电影场景概念图，城中村顶层加盖房，深夜，潮湿墙面，旧风扇，窗外霓虹，冷白灯与暖色台灯混合，写实，压抑但有人情味。",
            parentKey: "story",
        },
        {
            key: "scene-key",
            type: "text",
            title: "场景卡 · 关键地点",
            content: `时间：暴雨夜\n地点：24 小时便利店门口\n光线：店内冷白荧光 + 店外粉蓝霓虹\n美术：积水反光、玻璃门、货架剪影\n情绪：诱捕感、命运感。`,
            prompt: "电影场景概念图，暴雨夜的24小时便利店门口，积水反光，粉蓝霓虹，玻璃门，冷白荧光，写实电影感，宽银幕。",
            parentKey: "story",
        },
        {
            key: "shot-01",
            type: "image",
            title: "分镜 01 · 暴雨夜的外卖员",
            prompt: "电影分镜，35mm，暴雨夜，外卖员骑电动车穿过积水街道，霓虹倒影，手持跟拍，冷蓝色调，高对比，真实雨滴，宽银幕。",
            parentKey: "scene-key",
        },
        {
            key: "shot-02",
            type: "image",
            title: "分镜 02 · 便利店门口的相遇",
            prompt: "电影分镜，中景，便利店门口，主角与同伴隔着玻璃门对视，店内冷白荧光与店外粉蓝霓虹对撞，雨声，浅景深，35mm，写实。",
            parentKey: "scene-key",
        },
        {
            key: "shot-03",
            type: "image",
            title: "分镜 03 · 手机屏幕的三分钟",
            prompt: "电影分镜，特写，雨中手机屏幕亮起，倒计时 03:00，冷光打在主角脸上，雨滴落在屏幕，浅景深，紧张感，写实。",
            parentKey: "scene-key",
        },
    ];
    const counts: Record<CanvasAutoExtendKind, number> = { all: 8, story: 5, character: 4, scene: 5, storyboard: 5 };
    const allowed: Record<CanvasAutoExtendKind, CanvasAutoExtendNode["key"][]> = {
        all: core.map((item) => item.key),
        story: ["story", "character-lead", "character-ally", "scene-home", "scene-key"],
        character: ["character-lead", "character-ally", "scene-home", "scene-key"],
        scene: ["scene-home", "scene-key", "shot-01", "shot-02", "shot-03"],
        storyboard: ["story", "scene-key", "shot-01", "shot-02", "shot-03"],
    };
    return core.filter((item) => allowed[request.kind].includes(item.key)).slice(0, counts[request.kind]);
}

export function buildAutoExtendPlanPrompt(request: CanvasAutoExtendRequest, canvasContext: string) {
    const depth = request.depth === "light" ? "4–6" : request.depth === "deep" ? "14–20" : "8–12";
    return [
        "你是电影/AI 短剧的画布策划。请把用户的一句话设定拆成可以直接落到画布上的节点计划。",
        "只输出一个 JSON 对象，不要 Markdown，不要解释，不要代码围栏。",
        "JSON 结构：",
        '{"title":"这批节点的总标题","summary":"一句话说明铺了什么","nodes":[{"key":"唯一短键","type":"text|image|video","title":"节点标题","content":"text 节点写完整正文","prompt":"image/video 节点写完整生成提示词","parentKey":"父节点 key，没有就省略"}]}',
        "规则：",
        `1. 本次范围：${KIND_LABEL[request.kind]}；节点数量：${depth} 个。`,
        `2. 用户设定：${request.idea || "延续当前画布，补完最需要的下一步。"}`,
        request.source === "continue"
            ? "3. 这是续写：阅读下方画布现状，从末端继续，不要重复已有内容；parentKey 尽量指向已有末端节点或本批新节点。"
            : "3. 这是新开：在空白区域铺一条完整创作链，不要重复画布已有节点。",
        "4. text 节点必须写完整人物小传/场景卡/故事梗概，不能写“同上”“待补充”。",
        "5. image/video 节点只写提示词，不要求真的生成画面；提示词要包含主体、外观、环境、光线、机位、景别、风格、画质和负面约束。",
        "6. 人物卡要写年龄、外观、服装、气质、欲望、秘密、人物弧光；场景卡要写时间、地点、光线、美术、气味、情绪。",
        "7. 分镜节点要写景别、机位、构图、动作、情绪、镜头运动和时长建议。",
        "8. 连线关系用 parentKey 表达，保证故事 → 人物/场景 → 分镜的层次。",
        "",
        "当前画布现状：",
        canvasContext || "（空画布）",
    ].join("\n");
}

function extractJSON(raw: string) {
    const text = raw.trim().replace(/^```(?:json)?/i, "").replace(/```$/i, "").trim();
    const start = text.indexOf("{");
    const end = text.lastIndexOf("}");
    if (start < 0 || end <= start) return null;
    try {
        return JSON.parse(text.slice(start, end + 1)) as unknown;
    } catch {
        return null;
    }
}

export function parseAutoExtendPlan(raw: string): CanvasAutoExtendPlan | null {
    const parsed = extractJSON(raw);
    if (!parsed || typeof parsed !== "object") return null;
    const record = parsed as Record<string, unknown>;
    const rawNodes = Array.isArray(record.nodes) ? record.nodes : [];
    const nodes = rawNodes
        .map((value): CanvasAutoExtendNode | null => {
            if (!value || typeof value !== "object") return null;
            const node = value as Record<string, unknown>;
            const key = String(node.key || "").trim();
            const title = String(node.title || "").trim();
            const type = String(node.type || "text").trim() as CanvasAutoExtendNodeType;
            if (!key || !title || !["text", "image", "video"].includes(type)) return null;
            return {
                key,
                type,
                title,
                content: typeof node.content === "string" ? node.content.trim() : undefined,
                prompt: typeof node.prompt === "string" ? node.prompt.trim() : undefined,
                parentKey: typeof node.parentKey === "string" && node.parentKey.trim() ? node.parentKey.trim() : undefined,
            };
        })
        .filter((node): node is CanvasAutoExtendNode => Boolean(node))
        .slice(0, 30);
    if (!nodes.length) return null;
    return {
        title: String(record.title || "AI 自动延伸").trim() || "AI 自动延伸",
        summary: String(record.summary || "").trim(),
        nodes,
    };
}

export function fallbackAutoExtendPlan(request: CanvasAutoExtendRequest): CanvasAutoExtendPlan {
    return {
        title: `自动延伸 · ${shortIdea(request.idea, 20)}`,
        summary: `模型暂不可用，已按「${KIND_LABEL[request.kind]}」铺好可直接编辑的骨架。`,
        nodes: fallbackNodes(request),
    };
}

export function canvasContextForAutoExtend(nodes: CanvasNodeData[], connections: CanvasConnection[], limit = 40) {
    if (!nodes.length) return "";
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const selected = [...nodes]
        .sort((left, right) => right.position.x - left.position.x || right.position.y - left.position.y)
        .slice(0, limit);
    return selected
        .map((node) => {
            const parents = connections
                .filter((connection) => connection.toNodeId === node.id)
                .map((connection) => byId.get(connection.fromNodeId)?.title)
                .filter(Boolean)
                .slice(0, 4);
            const content = (node.metadata?.content || node.metadata?.prompt || "").replace(/\s+/g, " ").slice(0, 120);
            return `- [${node.type}] ${node.title}${parents.length ? `（上游：${parents.join("、")}）` : ""}${content ? `：${content}` : ""}`;
        })
        .join("\n");
}

export function materializeAutoExtendPlan(
    plan: CanvasAutoExtendPlan,
    existingNodes: CanvasNodeData[],
    origin: Position,
    anchorNodeId?: string,
) {
    const created: CanvasNodeData[] = [];
    const idByKey = new Map<string, string>();
    const pending = [...plan.nodes];
    const placed = new Set<string>();
    let guard = 0;
    while (pending.length && guard++ < 100) {
        let progressed = false;
        for (let index = pending.length - 1; index >= 0; index--) {
            const item = pending[index]!;
            if (item.parentKey && !idByKey.has(item.parentKey) && pending.some((node) => node.key === item.parentKey)) continue;
            pending.splice(index, 1);
            const depth = item.parentKey && idByKey.has(item.parentKey) ? 1 : 0;
            const node = createCanvasNode(
                NODE_TYPE[item.type],
                { x: origin.x + depth * 380 + created.length * 36, y: origin.y + created.length * 220 },
                item.type === "text"
                    ? { content: item.content || item.prompt || "", prompt: item.prompt || item.content || "", status: "success", fontSize: 14 }
                    : { prompt: item.prompt || item.content || "", status: "idle" },
            );
            node.title = item.title;
            idByKey.set(item.key, node.id);
            placed.add(item.key);
            created.push(node);
            progressed = true;
        }
        if (!progressed) {
            const item = pending.shift()!;
            const node = createCanvasNode(NODE_TYPE[item.type], { x: origin.x, y: origin.y + created.length * 220 }, item.type === "text" ? { content: item.content || "", prompt: item.prompt || "", status: "success", fontSize: 14 } : { prompt: item.prompt || "", status: "idle" });
            node.title = item.title;
            idByKey.set(item.key, node.id);
            created.push(node);
        }
    }
    const connections: CanvasConnection[] = [];
    for (const item of plan.nodes) {
        if (!item.parentKey) continue;
        const from = idByKey.get(item.parentKey);
        const to = idByKey.get(item.key);
        if (from && to) connections.push({ id: nanoid(), fromNodeId: from, toNodeId: to });
    }
    if (anchorNodeId && plan.nodes[0] && idByKey.has(plan.nodes[0].key)) {
        connections.push({ id: nanoid(), fromNodeId: anchorNodeId, toNodeId: idByKey.get(plan.nodes[0].key)! });
    }
    const positions = layoutCanvasAuto(created, connections, existingNodes);
    for (const node of created) {
        const position = positions.get(node.id);
        if (position) node.position = position;
    }
    return { nodes: created, connections };
}
