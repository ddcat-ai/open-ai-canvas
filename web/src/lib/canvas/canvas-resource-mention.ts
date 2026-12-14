import { applyCanvasConnectionPromptSync, buildCanvasNodeMentionReferenceMap, buildCanvasResourceReferences, type CanvasResourceKind } from "./canvas-resource-references";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeTypeId } from "@/types/canvas";

export function getDisallowedCanvasReferenceTypes(targetType: CanvasNodeTypeId) {
    switch (targetType) {
        case CanvasNodeType.Image:
            return [CanvasNodeType.Video, CanvasNodeType.Audio];
        case CanvasNodeType.Audio:
            return [CanvasNodeType.Image, CanvasNodeType.Video];
        default:
            return [];
    }
}

export function isCanvasReferenceTypeAllowed(disallowedTypes: readonly CanvasNodeTypeId[], kind: CanvasResourceKind) {
    return !disallowedTypes.some((type) => type === kind);
}

export function canvasResourceMentionConfigId(nodes: CanvasNodeData[], connections: CanvasConnection[], targetId: string) {
    return connections.find((edge) => edge.fromNodeId === targetId && nodes.find((node) => node.id === edge.toNodeId)?.type === CanvasNodeType.Config)?.toNodeId;
}

export function canvasResourceMentionReceiverId(nodes: CanvasNodeData[], connections: CanvasConnection[], targetId: string) {
    const configId = canvasResourceMentionConfigId(nodes, connections, targetId);
    if (!configId) return targetId;
    const configNode = nodes.find((node) => node.id === configId);
    const configReferences = configNode && buildCanvasNodeMentionReferenceMap(nodes, connections, [configNode]).get(configId);
    return configReferences?.some((reference) => reference.nodeId !== targetId) ? configId : targetId;
}

export function canvasReferenceCycleNodeIds(connections: CanvasConnection[], receiverId: string) {
    const outgoing = new Map<string, string[]>();
    for (const { fromNodeId, toNodeId } of connections) {
        const targets = outgoing.get(fromNodeId);
        if (targets) targets.push(toNodeId);
        else outgoing.set(fromNodeId, [toNodeId]);
    }
    const pending = [receiverId];
    const visited = new Set<string>();
    while (pending.length) {
        const id = pending.pop()!;
        if (visited.has(id)) continue;
        visited.add(id);
        for (const targetId of outgoing.get(id) ?? []) pending.push(targetId);
    }
    return visited;
}

export function connectCanvasResourceMention(nodes: CanvasNodeData[], connections: CanvasConnection[], targetId: string, sourceId: string, connectionId: string) {
    const target = nodes.find((node) => node.id === targetId);
    const source = buildCanvasResourceReferences(nodes, connections).find((reference) => reference.nodeId === sourceId);
    if (!target || !source || sourceId === targetId || target.metadata?.locked) throw new Error("无法引用该素材节点");
    if (!isCanvasReferenceTypeAllowed(getDisallowedCanvasReferenceTypes(target.type), source.kind)) throw new Error("当前节点类型不支持该参考素材");
    const receiverId = canvasResourceMentionReceiverId(nodes, connections, targetId);
    if (nodes.find((node) => node.id === receiverId)?.metadata?.locked) throw new Error("无法修改锁定节点的引用");
    if (canvasReferenceCycleNodeIds(connections, receiverId).has(sourceId)) throw new Error("该引用会形成循环连线");
    const nextConnections = connections.some((edge) => edge.fromNodeId === sourceId && edge.toNodeId === receiverId) ? connections : [...connections, { id: connectionId, fromNodeId: sourceId, toNodeId: receiverId }];
    const nextNodes = applyCanvasConnectionPromptSync(nodes, connections, nodes, nextConnections);
    const reference = buildCanvasNodeMentionReferenceMap(nextNodes, nextConnections)
        .get(targetId)
        ?.find((item) => item.nodeId === sourceId);
    if (!reference) throw new Error("素材引用未建立");
    return { nodes: nextNodes, connections: nextConnections, reference };
}
