import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import { readFileSync } from "node:fs";
import type { ComponentProps } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { CanvasConnectionBeam, canvasConnectionPath, ConnectionPath } from "../src/components/canvas/canvas-connections";
import { CanvasConnectionDrafts } from "../src/components/canvas/canvas-connection-drafts";
import { CanvasViewport } from "../src/components/canvas/canvas-viewport";
import { batchCellHandle } from "../src/lib/canvas/canvas-batch-references";
import { planCanvasConnectionFlow } from "../src/lib/canvas/canvas-connection-flow";
import { canvasScreenStrokeWidth } from "../src/lib/canvas/canvas-live-viewport";
import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "../src/lib/canvas-theme";
import { CanvasGestureRenderWindow } from "../src/pages/canvas/canvas-gesture-render-window";
import { CanvasProjectWorldLayers } from "../src/pages/canvas/canvas-project-world-layers";
import { useCanvasRenderModel } from "../src/pages/canvas/use-canvas-render-model";
import { CanvasNodeType, type CanvasDisplayConnection, type CanvasNodeData } from "../src/types/canvas";

const from = { id: "from", title: "来源", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 200, height: 100 };
const to = { ...from, id: "to", position: { x: 500, y: 200 } };
const connection = { id: "edge", fromNodeId: from.id, toNodeId: to.id };

function render(active: boolean, hideVisual = false) {
    return renderToStaticMarkup(<ConnectionPath connection={connection} from={from} to={to} active={active} hideVisual={hideVisual} visualMode="hover-only" onSelect={() => {}} />);
}

type WorldProps = ComponentProps<typeof CanvasProjectWorldLayers>;

function renderConnections(displayConnections: CanvasDisplayConnection[], options: Partial<WorldProps> = {}) {
    const props = {
        containerRef: { current: null },
        viewportScale: 1,
        connectionLayerBounds: { left: 0, top: 0, width: 1200, height: 900 },
        displayConnections,
        nodeById: new Map(displayConnections.flatMap(({ from, to }) => [from, to]).map((node) => [node.id, node])),
        relatedConnectionIds: new Set<string>(),
        scriptScrollTopById: {},
        candidateNodes: [],
        gestureNodes: [],
        ...options,
    } as WorldProps;
    return renderToStaticMarkup(<CanvasProjectWorldLayers {...props} />);
}

test("a running 50% image shows four staggered, continuously moving tapered beams", () => {
    const sources = [CanvasNodeType.Image, CanvasNodeType.Video, CanvasNodeType.Audio, CanvasNodeType.Text].map((type, index) => ({ ...from, id: type, type, position: { x: 0, y: index * 160 } }));
    const target: CanvasNodeData = { ...to, type: CanvasNodeType.Image, metadata: { status: "loading", taskId: "task", taskStatus: "running", taskStage: "provider_processing", taskProgress: 50 } };
    const connections = sources.map((source) => ({ ...connection, id: `edge-${source.id}`, fromNodeId: source.id }));
    const viewport = { x: 64, y: 40, k: 0.75 };
    const size = { width: 1000, height: 700 };
    const containerRef = { current: null };
    const selectedNodeIds = new Set<string>();
    function Scene() {
        const options = { nodes: [...sources, target], connections, viewport, viewportSize: size, selectedNodeIds, assets: [], addedSkills: [], collapsingBatchIds: new Set<string>(), dragPreview: null };
        const model = useCanvasRenderModel(options as Parameters<typeof useCanvasRenderModel>[0]);
        return (
            <CanvasGestureRenderWindow containerRef={containerRef} viewport={viewport} size={size} connections={model.displayConnections} sourceConnections={connections} query={model.queryGesturePreview} filterConnections={(entries) => entries}>
                {(gestureNodes, displayConnections) => {
                    const props = {
                        ...model,
                        containerRef,
                        viewportScale: viewport.k,
                        displayConnections,
                        gestureNodes,
                        selectedNodeIds,
                        relatedConnectionIds: model.relatedHighlight.connectionIds,
                        relatedNodeIds: model.relatedHighlight.nodeIds,
                        scriptScrollTopById: {},
                        nodeStackOrder: [],
                        openingBatchIds: new Set(),
                        collapsingBatchIds: new Set(),
                        isNodeDragging: false,
                    } as WorldProps;
                    return (
                        <CanvasViewport containerRef={containerRef} viewport={viewport} onViewportChange={() => {}}>
                            <CanvasProjectWorldLayers {...props} />
                        </CanvasViewport>
                    );
                }}
            </CanvasGestureRenderWindow>
        );
    }
    const dom = new Window();
    try {
        const { document } = dom;
        const css = readFileSync(new URL("../src/components/canvas/canvas-connections.css", import.meta.url), "utf8");
        const style = document.createElement("style");
        style.textContent = css.match(/@layer components\s*\{([\s\S]*?)\n\}/)![1];
        document.head.append(style);
        document.body.innerHTML = renderToStaticMarkup(<Scene />);
        const status = document.querySelector('[data-node-id="to"] [data-canvas-node-state="loading"]');
        expect(status?.textContent).toContain("正在生成图片");
        expect(status?.textContent).toContain("50%");
        const beams = document.querySelectorAll("[data-canvas-world-layer] [data-connection-beam][data-generating]");
        expect(beams).toHaveLength(4);
        expect(Array.from(beams, (beam) => beam.style.animationDelay).sort()).toEqual(["-1200ms", "-2000ms", "-2800ms", "-400ms"]);
        expect(new Set(Array.from(beams, (beam) => beam.querySelector("linearGradient")?.id)).size).toBe(4);
        for (const beam of beams) {
            const paths = Array.from(beam.querySelectorAll("path"));
            expect(paths.map((path) => path.getAttribute("stroke-opacity"))).toEqual(["0.26", "0.52", "1"]);
            expect(paths.map((path) => path.getAttribute("stroke-width"))).toEqual([0.7, 1.1, 1.5].map(canvasScreenStrokeWidth));
            expect(paths.map((path) => path.getAttribute("stroke-dasharray"))).toEqual(["132 168", "88 212", "54 246"]);
            const gradient = beam.querySelector("linearGradient")!;
            const patterns = beam.querySelectorAll("pattern");
            expect(patterns).toHaveLength(3);
            for (const [index, path] of paths.entries()) {
                expect(path.getAttribute("d")).toBe(paths[0].getAttribute("d"));
                expect(path.getAttribute("pathLength")).toBe("300");
                expect(path.getAttribute("stroke-linecap")).not.toBe("round");
                const pattern = patterns[index];
                expect(path.getAttribute("stroke")).toBe(`url(#${pattern.id})`);
                expect(pattern.getAttribute("patternUnits")).toBe("userSpaceOnUse");
                expect(pattern.getAttribute("width")).toBe("300");
                expect(pattern.querySelector("g")?.getAttribute("fill")).toBe(`url(#${gradient.id})`);
                const [current, next] = Array.from(pattern.querySelectorAll("rect"));
                const start = Number(current.getAttribute("x"));
                expect(Number(next.getAttribute("x")) - start).toBe(300);
                expect(current.getAttribute("width")).toBe(path.getAttribute("stroke-dasharray")!.split(" ")[0]);
                expect(path.getAttribute("stroke-dashoffset")).toBe(`calc(${-start}px - var(--canvas-beam-travel))`);
                expect(dom.getComputedStyle(path).animation).not.toContain("canvas-connection-flow");
            }
            const computed = dom.getComputedStyle(beam);
            expect(computed.visibility).not.toBe("hidden");
            expect(beam.style.animationDuration).toBe("3200ms");
            expect(computed.animation).toContain("linear infinite");
        }
        const animationName = dom.getComputedStyle(beams[0]).animation;
        const animation = style.sheet!.cssRules.find((rule) => rule instanceof dom.CSSKeyframesRule && animationName.includes(rule.name));
        if (!(animation instanceof dom.CSSKeyframesRule)) throw new Error(`Missing keyframes: ${animationName}`);
        const frames = animation.cssRules.filter((frame) => frame instanceof dom.CSSKeyframeRule);
        expect(frames.map((frame) => frame.style.getPropertyValue("--canvas-beam-travel"))).toEqual(["0px", "300px"]);
        expect(frames.every((frame) => !frame.style.opacity)).toBe(true);
        expect(css).toMatch(/@property --canvas-beam-travel\s*\{\s*syntax: "<length>";\s*inherits: true;/);
        expect(css).toContain("transform: translateX(var(--canvas-beam-travel))");
        const connectionGroup = beams[0].parentElement!;
        for (const attribute of ["data-canvas-viewport-interacting", "data-canvas-node-dragging"]) {
            connectionGroup.setAttribute(attribute, "true");
            expect(dom.getComputedStyle(beams[0]).animationPlayState).toBe("paused");
            connectionGroup.removeAttribute(attribute);
            expect(dom.getComputedStyle(beams[0]).animationPlayState).not.toBe("paused");
        }
    } finally {
        dom.close();
    }
});

test("phase order is stable by connection ID and only depends on animated inputs to the same target", () => {
    const first: CanvasNodeData = { ...to, metadata: { status: "loading" } };
    const second = { ...first, id: "other-target" };
    const nodeById = new Map([first, second].map((node) => [node.id, node]));
    const input = (id: string, target: CanvasNodeData) => ({ from, to: target, connection: { ...connection, id, toNodeId: target.id } });
    const entries = [input("edge-3", first), input("edge-2", second), input("edge-1", first)];
    for (const displayConnections of [entries, [...entries].reverse()]) {
        const { generation } = planCanvasConnectionFlow({ displayConnections, nodeById });
        expect(generation.get("edge-1")).toEqual({ mode: "animated", delayMs: -800 });
        expect(generation.get("edge-3")).toEqual({ mode: "animated", delayMs: -2400 });
        expect(generation.get("edge-2")).toEqual({ mode: "animated", delayMs: -1600 });
    }
});

test("all reference types flow along the existing source-to-target path only while the target generates", () => {
    const types = [CanvasNodeType.Image, CanvasNodeType.Video, CanvasNodeType.Audio, CanvasNodeType.Text];
    for (const type of types) {
        const target: CanvasNodeData = { ...to, type, metadata: { status: "loading" } };
        const entries = types.map((sourceType, index) => {
            const source = { ...from, id: sourceType, type: sourceType, position: { x: 0, y: 120 * index } };
            return { connection: { ...connection, id: `edge-${source.id}`, fromNodeId: source.id }, from: source, to: target };
        });
        const markup = renderConnections(entries);
        expect(markup.match(/data-connection-beam/g)).toHaveLength(4);
        expect(markup).not.toContain("canvas-connection-flow-persistent");
        for (const entry of entries) expect(markup).toContain(`<path d="${canvasConnectionPath(entry.connection, entry.from, target).pathD}" pathLength="300"`);
    }
});

test("source generation, idle and terminal targets do not start a beam; live tasks do", () => {
    const source: CanvasNodeData = { ...from, metadata: { status: "loading" } };
    const renderTarget = (metadata: CanvasNodeData["metadata"]) => renderConnections([{ connection, from: source, to: { ...to, metadata } }]);
    for (const status of ["idle", "success", "error"] as const) expect(renderTarget({ status })).not.toContain("data-connection-beam");
    for (const taskStatus of ["succeeded", "failed", "cancelled"]) expect(renderTarget({ status: "loading", taskId: "task", taskStatus })).not.toContain("data-connection-beam");
    for (const taskStatus of ["queued", "running"]) expect(renderTarget({ status: "idle", taskId: "task", taskStatus })).toContain("data-connection-beam");
});

test("generation takes priority over bulk selection without duplicating beams or bypassing the animation cap", () => {
    const entries = Array.from({ length: 24 }, (_, index) => ({ connection: { ...connection, id: `edge-${index}`, fromNodeId: `source-${index}` }, from: { ...from, id: `source-${index}` }, to }));
    const target: CanvasNodeData = { ...to, id: "generating", metadata: { status: "loading" } };
    const incoming = entries.map((entry) => ({ ...entry, connection: { ...entry.connection, toNodeId: target.id }, to: target }));
    const selectedConnectionIds = new Set(entries.map((entry) => entry.connection.id));
    const mixed = renderConnections([...entries.slice(0, -1), incoming.at(-1)!], { selectedConnectionIds });
    expect(mixed.match(/data-connection-beam/g)).toHaveLength(1);
    const many = renderConnections(incoming);
    expect(many.match(/data-connection-beam/g)).toHaveLength(20);
    expect(many.match(/canvas-connection-visible/g)).toHaveLength(4);
    const drag = renderConnections(incoming, { isNodeDragging: true, selectedConnectionIds });
    expect(drag).not.toContain("data-connection-beam");
    expect(drag).not.toContain("canvas-connection-visible");
    expect(drag.match(/data-connection-id=/g)).toHaveLength(24);
});

test("batch cell paths and their clipped tails flow together only for busy rows", () => {
    const rows = ["queued", "output", "failed"].map((id) => ({ id, enabled: true, inputNodeIds: [from.id], prompt: "", outputNodeId: `output-${id}` }));
    const table: CanvasNodeData = {
        ...to,
        type: CanvasNodeType.BatchTable,
        height: 600,
        metadata: {
            batchTable: { operation: "creative", concurrency: 2, rows },
            generationBatches: [
                {
                    id: "batch",
                    projectId: "project",
                    sourceNodeId: to.id,
                    mode: "batch_image",
                    status: "running",
                    createdAt: "",
                    updatedAt: "",
                    items: [
                        { id: "first", rowId: "queued", nodeId: "output-queued", status: "queued", retryCount: 0 },
                        { id: "last", rowId: "failed", nodeId: "output-failed", status: "failed", retryCount: 0 },
                    ],
                },
            ],
        },
    };
    const output: CanvasNodeData = { ...to, id: "output-output", metadata: { status: "loading" } };
    const entries = rows.map((row) => ({ from, to: table, connection: { ...connection, id: row.id, toHandleId: batchCellHandle(row.id, "reference-1") } }));
    const nodeById = new Map([from, table, output].map((node) => [node.id, node]));
    const markup = renderConnections(entries, { nodeById });
    expect(markup.match(/data-connection-beam="true" data-generating="true"/g)).toHaveLength(4);
    expect(markup.match(/animation-delay:-\d+ms/g)).toEqual(["animation-delay:-2400ms", "animation-delay:-800ms", "animation-delay:-2400ms", "animation-delay:-800ms"]);
    for (const entry of entries) {
        const beam = `<path d="${canvasConnectionPath(entry.connection, from, table).pathD}" pathLength="300"`;
        expect(markup.split(beam).length - 1).toBe(entry.connection.id === "failed" ? 0 : 6);
    }
    expect(renderConnections(entries, { nodeById, isNodeDragging: true })).not.toContain("data-batch-cell-connections");
});

test("focusing a node displays beams even without hovering the connection", () => {
    expect(render(true)).toContain("data-connection-beam");
    expect(render(false)).not.toContain("data-connection-beam");
});

test("dragging hides static beams while preserving the connection hit target", () => {
    const markup = render(true, true);
    expect(markup).not.toContain("data-connection-beam");
    expect(markup).toContain('data-connection-id="edge"');
    expect(markup).toContain('stroke-width="16"');
    expect(markup).toContain("stroke-width:calc(16px * var(--canvas-control-inverse-scale, var(--canvas-live-inverse-scale, 1)))");
});

test("both themes use a single fine neutral highlight with zoom-compensated width", () => {
    for (const theme of [canvasThemes.light, canvasThemes.dark]) {
        const rgb = theme.connection.beam.match(/[a-f0-9]{2}/gi)!;
        expect(new Set(rgb).size).toBe(1);
        const markup = renderToStaticMarkup(<CanvasConnectionBeam pathD="M 0 0 C 100 0 100 200 200 200" color={theme.connection.beam} />);
        expect(markup).toContain(`stroke="${theme.connection.beam}"`);
        expect(markup).toContain("pointer-events:none");
        expect(markup).toContain("canvas-connection-flow");
        expect(markup).toContain('pathLength="300"');
        expect(CANVAS_CONNECTION_STROKE_WIDTH).toBe(1);
        expect(markup).toContain('stroke-width="calc(1.25px * var(--canvas-control-inverse-scale, var(--canvas-live-inverse-scale, 1)))"');
        expect(markup.match(/<path\b/g)).toHaveLength(1);
    }
});

test("generating gradients fade at both ends in the active theme, including horizontal and reversed paths", () => {
    for (const theme of [canvasThemes.light, canvasThemes.dark]) {
        for (const endX of [500, -100]) {
            const path = canvasConnectionPath(connection, from, { ...to, position: { x: endX, y: 0 } });
            const markup = renderToStaticMarkup(
                <svg>
                    <CanvasConnectionBeam path={path} color={theme.connection.beam} generationFlow={{ mode: "animated", delayMs: -800 }} />
                </svg>,
            );
            expect(markup).toContain(`patternTransform="translate(200 50) rotate(${endX === 500 ? 0 : 180}) scale(1 1)"`);
            const stops = Array.from(markup.matchAll(/<stop offset="([^"]+)" stop-color="([^"]+)" stop-opacity="([^"]+)"/g));
            expect(stops.map((stop) => stop[3])).toEqual(["0", "0.08", "0.6", "1", "0.25", "0"]);
            expect(stops.every((stop) => stop[2] === theme.connection.beam)).toBe(true);
        }
    }
});

test("a gap longer than the edge prevents repeated dots and reduce motion removes the accent", () => {
    const markup = renderToStaticMarkup(<CanvasConnectionBeam pathD="M 0 0 L 300 0" color={canvasThemes.light.connection.beam} />);
    expect(markup).toContain('stroke-dasharray="42 342"');
    expect(markup).toContain('stroke-opacity="0.54"');
    expect(renderToStaticMarkup(<CanvasConnectionBeam pathD="M 0 0 L 30 0" color={canvasThemes.dark.connection.beam} reducedMotion />)).toBe("");
    expect(markup).toContain('stroke-linecap="round"');
});

test("hover keeps the beam flowing during interaction; invalid drafts do not flow", () => {
    const markup = renderToStaticMarkup(<CanvasConnectionBeam pathD="M 0 0 L 300 0" color={canvasThemes.light.connection.beam} persistent />);
    expect(markup).toContain("canvas-connection-flow-persistent");
    expect(markup).toContain('class="canvas-connection-flow canvas-connection-flow-persistent"');
    const css = readFileSync(new URL("../src/components/canvas/canvas-connections.css", import.meta.url), "utf8");
    expect(css).toContain("3s linear infinite");
    expect(css).toContain("visibility: hidden");
    expect(css).toContain("animation-play-state: paused");
    expect(css).toContain("prefers-reduced-motion: reduce");
});

test("M05 valid drafts keep a persistent beam; invalid drafts remain a static gray path", () => {
    const renderDraft = (status: "valid" | "invalid") =>
        renderToStaticMarkup(
            <CanvasConnectionDrafts
                containerRef={{ current: null }}
                viewport={{ x: 0, y: 0, k: 1 }}
                theme={canvasThemes.dark}
                connectingParams={{ nodeId: from.id, handleType: "source" }}
                batchConnectionPreview={{ sourceNodeIds: [from.id], targetNodeId: status === "valid" ? to.id : null, mouseWorld: { x: 300, y: 50 }, status }}
                mouseWorld={{ x: 300, y: 50 }}
                nodeById={
                    new Map([
                        [from.id, from],
                        [to.id, to],
                    ])
                }
                scriptScrollTopById={{}}
            />,
        );
    const valid = renderDraft("valid");
    expect(valid).toContain('data-connection-valid="true"');
    expect(valid).toContain("data-connection-beam");
    expect(valid).toContain("canvas-connection-flow-persistent");
    const invalid = renderDraft("invalid");
    expect(invalid).toContain('data-connection-valid="false"');
    expect(invalid).not.toContain("data-connection-beam");
    expect(invalid).toContain(`stroke="${canvasThemes.dark.node.stroke}"`);
});
