import { expect, test } from "bun:test";
import { canvasReferenceCycleNodeIds, connectCanvasResourceMention, getDisallowedCanvasReferenceTypes, isCanvasReferenceTypeAllowed } from "@/lib/canvas/canvas-resource-mention";
import { buildNodeGenerationContext } from "@/components/canvas/canvas-node-generation";
import { canvasResourceMentionToken } from "@/lib/canvas/canvas-resource-references";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const nodes: CanvasNodeData[] = [
    { id: "text", type: CanvasNodeType.Text, title: "镜头正文", position: { x: 0, y: 0 }, width: 300, height: 200, metadata: { content: "清晨，人物推开木门" } },
    { id: "video", type: CanvasNodeType.Video, title: "镜头1", position: { x: 500, y: 0 }, width: 300, height: 200 },
];

test("selecting an unconnected text mention connects and expands its content for video generation", () => {
    const linked = connectCanvasResourceMention(nodes, [], "video", "text", "edge");
    expect(linked.connections).toEqual([{ id: "edge", fromNodeId: "text", toNodeId: "video" }]);
    expect(linked.reference.active).toBe(true);
    const prompt = `${canvasResourceMentionToken(linked.reference)} 缓慢运镜`;
    const context = buildNodeGenerationContext("video", linked.nodes, linked.connections, prompt, []);
    expect(context.prompt).toContain("清晨，人物推开木门");
    expect(context.prompt).toContain("缓慢运镜");
    expect(connectCanvasResourceMention(linked.nodes, linked.connections, "video", "text", "duplicate").connections).toHaveLength(1);
});

test("text mentions follow a connected Config and reject cycles, self references and locked targets", () => {
    const config: CanvasNodeData = { ...nodes[1], id: "config", type: CanvasNodeType.Config };
    const other: CanvasNodeData = { ...nodes[0], id: "other" };
    const linked = connectCanvasResourceMention(
        [...nodes, config, other],
        [
            { id: "config-edge", fromNodeId: "video", toNodeId: "config" },
            { id: "existing", fromNodeId: "other", toNodeId: "config" },
        ],
        "video",
        "text",
        "edge",
    );
    expect(linked.connections[2].toNodeId).toBe("config");
    expect(linked.reference.label).toBe("文本2");
    expect(linked.reference.nodeId).toBe("text");
    expect(() => connectCanvasResourceMention(nodes, [{ id: "reverse", fromNodeId: "video", toNodeId: "text" }], "video", "text", "edge")).toThrow("循环");
    expect(() => connectCanvasResourceMention(nodes, [], "text", "text", "edge")).toThrow();
    expect(() =>
        connectCanvasResourceMention(
            nodes.map((node) => (node.id === "video" ? { ...node, metadata: { locked: true } } : node)),
            [],
            "video",
            "text",
            "edge",
        ),
    ).toThrow();
});

test("appending a text reference preserves existing mention numbering with an empty Config", () => {
    const other: CanvasNodeData = { ...nodes[0], id: "other", metadata: { content: "原有文本" } };
    const config: CanvasNodeData = { ...nodes[1], id: "config", type: CanvasNodeType.Config };
    const linked = connectCanvasResourceMention(
        [...nodes, other, config],
        [
            { id: "old", fromNodeId: "other", toNodeId: "video" },
            { id: "config", fromNodeId: "video", toNodeId: "config" },
        ],
        "video",
        "text",
        "new",
    );
    expect(linked.connections[2].toNodeId).toBe("video");
    expect(linked.reference.label).toBe("文本2");
    const context = buildNodeGenerationContext("video", linked.nodes, linked.connections, "@文本1 @文本2", []);
    expect(context.prompt).toContain("原有文本");
    expect(context.prompt).toContain("清晨，人物推开木门");
});

for (const type of [CanvasNodeType.Image, CanvasNodeType.Video]) {
    test(`selecting an unconnected ${type} creates an active media input`, () => {
        const source: CanvasNodeData = { ...nodes[0], id: "media", type, metadata: { content: "https://example.com/media", storageKey: "resource:media" } };
        const linked = connectCanvasResourceMention([...nodes, source], [], "video", source.id, "media-edge");
        expect(linked.connections).toEqual([{ id: "media-edge", fromNodeId: "media", toNodeId: "video" }]);
        expect(linked.reference.active).toBe(true);
        expect(linked.reference.kind).toBe(type === CanvasNodeType.Image ? "image" : "video");
        const context = buildNodeGenerationContext("video", linked.nodes, linked.connections, canvasResourceMentionToken(linked.reference), []);
        expect(type === CanvasNodeType.Image ? context.referenceImages : context.referenceVideos).toHaveLength(1);
        expect(connectCanvasResourceMention(linked.nodes, linked.connections, "video", "media", "duplicate").connections).toHaveLength(1);
    });
}

test("canvas and asset reference menus share the generation node type restrictions", () => {
    const types = [CanvasNodeType.Text, CanvasNodeType.Image, CanvasNodeType.Video, CanvasNodeType.Audio] as const;
    const allowedTypes = (type: CanvasNodeType) => types.filter((source) => isCanvasReferenceTypeAllowed(getDisallowedCanvasReferenceTypes(type), source));
    expect(allowedTypes(CanvasNodeType.Text)).toEqual(types);
    expect(allowedTypes(CanvasNodeType.Video)).toEqual(types);
    expect(allowedTypes(CanvasNodeType.Image)).toEqual([CanvasNodeType.Text, CanvasNodeType.Image]);
    expect(allowedTypes(CanvasNodeType.Audio)).toEqual([CanvasNodeType.Text, CanvasNodeType.Audio]);
    expect(isCanvasReferenceTypeAllowed(getDisallowedCanvasReferenceTypes(CanvasNodeType.Audio), "character")).toBe(true);

    const image = { ...nodes[1], id: "image", type: CanvasNodeType.Image };
    const video = { ...nodes[1], metadata: { storageKey: "resource:video" } };
    expect(() => connectCanvasResourceMention([image, video], [], image.id, video.id, "invalid")).toThrow("当前节点类型不支持");
});

test("canvas picker excludes direct and transitive cycle candidates", () => {
    const edges = [
        { id: "one", fromNodeId: "target", toNodeId: "child" },
        { id: "two", fromNodeId: "child", toNodeId: "grandchild" },
        { id: "three", fromNodeId: "already-linked", toNodeId: "target" },
        { id: "four", fromNodeId: "grandchild", toNodeId: "child" },
    ];
    expect(canvasReferenceCycleNodeIds(edges, "target")).toEqual(new Set(["target", "child", "grandchild"]));
});
