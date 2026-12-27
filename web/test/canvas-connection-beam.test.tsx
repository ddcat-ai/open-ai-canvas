import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { CanvasConnectionBeam, ConnectionPath } from "../src/components/canvas/canvas-connections";
import { CanvasConnectionDrafts } from "../src/components/canvas/canvas-connection-drafts";
import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "../src/lib/canvas-theme";
import { CanvasNodeType } from "../src/types/canvas";

const from = { id: "from", title: "来源", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 200, height: 100 };
const to = { ...from, id: "to", position: { x: 500, y: 200 } };
const connection = { id: "edge", fromNodeId: from.id, toNodeId: to.id };

function render(active: boolean, hideVisual = false) {
    return renderToStaticMarkup(<ConnectionPath connection={connection} from={from} to={to} active={active} hideVisual={hideVisual} visualMode="hover-only" onSelect={() => {}} />);
}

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
