import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { CanvasConnectionGlint, ConnectionPath, GLINT_PERIOD, connectionGlintDelay } from "../src/components/canvas/canvas-connections";
import { CanvasNodeType } from "../src/types/canvas";

const from = { id: "from", title: "来源", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 200, height: 100 };
const to = { ...from, id: "to", position: { x: 500, y: 200 } };
const connection = { id: "edge", fromNodeId: from.id, toNodeId: to.id };

function glintMarkup(dual: boolean) {
    return renderToStaticMarkup(<CanvasConnectionGlint pathD="M 0 0 C 100 0 400 200 500 200" dual={dual} delay={0.4} />);
}

test("普通连线只渲染一组光带，强调态渲染双流光", () => {
    const single = glintMarkup(false);
    const dual = glintMarkup(true);
    expect(single.match(/data-glint-layer="tail"/g)).toHaveLength(1);
    expect(dual.match(/data-glint-layer="tail"/g)).toHaveLength(2);
    expect(dual.match(/data-glint-layer="head"/g)).toHaveLength(2);
    expect(dual).toContain('data-connection-glint');
    expect(dual).toContain("pointer-events:none");
});

test("光带由 26 实 + 120 空的尾部与 9 实的亮头组成", () => {
    const markup = glintMarkup(false);
    expect(markup).toContain(`stroke-dasharray="26 ${GLINT_PERIOD - 26}"`);
    expect(markup).toContain(`stroke-dasharray="9 ${GLINT_PERIOD - 9}"`);
});

test("同一连线的延迟稳定，不同连线错开相位", () => {
    expect(connectionGlintDelay("edge-a")).toBe(connectionGlintDelay("edge-a"));
    expect(connectionGlintDelay("edge-a")).not.toBe(connectionGlintDelay("edge-b"));
    for (const id of ["a", "b", "edge-1", "connection-2"]) {
        const delay = connectionGlintDelay(id);
        expect(delay).toBeGreaterThanOrEqual(0);
        expect(delay).toBeLessThan(2.4);
    }
});

test("选中连线用双流光替换旧的白色水滴", () => {
    const markup = renderToStaticMarkup(<ConnectionPath connection={connection} from={from} to={to} active visualMode="hover-only" onSelect={() => {}} />);
    expect(markup).toContain("data-connection-glint");
    expect(markup).not.toContain("data-connection-beam");
    const inactive = renderToStaticMarkup(<ConnectionPath connection={connection} from={from} to={to} active={false} visualMode="hover-only" onSelect={() => {}} />);
    expect(inactive).not.toContain("data-connection-glint");
    expect(inactive).toContain('data-connection-id="edge"');
});
