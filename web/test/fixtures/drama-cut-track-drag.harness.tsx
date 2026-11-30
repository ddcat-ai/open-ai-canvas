import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import { cutLayout, wholeClip, type CutEdit } from "../../src/lib/drama/episode-cut";

const dom = new Window({ url: "http://localhost/projects/drama" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true })) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { CutPictureLane } = await import("../../src/pages/projects/studio/cut-picture-lane");
const { CutTimedBlock } = await import("../../src/pages/projects/studio/cut-track-block");

const clip = wholeClip({ id: "film", name: "本集成片", origin: "episode", durationMs: 6000 }, "first");
const layout = cutLayout([
    { ...clip, outMs: 1000 },
    { ...clip, id: "middle", inMs: 1000, outMs: 3000 },
    { ...clip, id: "last", inMs: 3000 },
]);
let host: HTMLElement;
let root: ReturnType<typeof createRoot>;

function bounds(element: Element, left: number, width: number) {
    element.getBoundingClientRect = () => new dom.DOMRect(left, 0, width, 40) as DOMRect;
}

beforeEach(() => {
    host = document.createElement("div");
    host.className = "cut-track-scroll";
    document.body.append(host);
    bounds(host, 50, 600);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
});
afterAll(() => dom.happyDOM.abort());

async function picture() {
    const seeks: number[] = [];
    const edits: CutEdit[] = [];
    await act(async () => root.render(<CutPictureLane duration={6000} disabled={false} anchors={[]} layout={layout} storageKey="test" onChange={(edit) => edits.push(edit)} onSeek={(time) => seeks.push(time)} />));
    const lane = host.firstElementChild!;
    bounds(lane, 50, 600);
    const middle = lane.querySelector<HTMLButtonElement>('[aria-label^="选择片段 2"]')!;
    bounds(middle.parentElement!, 150, 200);
    bounds(middle, 150, 200);
    return { lane, middle, seeks, edits };
}

async function pointer(target: Element, type: string, clientX: number) {
    await act(async () => {
        target.dispatchEvent(new dom.PointerEvent(type, { bubbles: true, clientX, pointerId: 1, isPrimary: true, button: 0 }) as unknown as Event);
        if (type === "pointermove") await new Promise((resolve) => dom.requestAnimationFrame(resolve));
    });
}

test("点在片段内按指针定位，键盘激活仍定位片首", async () => {
    const { middle, seeks } = await picture();
    await act(async () => middle.dispatchEvent(new dom.MouseEvent("click", { bubbles: true, detail: 1, clientX: 275 }) as unknown as Event));
    await act(async () => middle.click());
    expect(seeks).toEqual([2250, 1000]);
});

test("主轨松手才换序，取消不落位，拖完保持抓住的画面", async () => {
    const { middle, seeks, edits, lane } = await picture();
    await pointer(middle, "pointerdown", 250);
    await pointer(middle, "pointermove", 51);
    expect(lane.textContent).toContain("第 1 段 · 00:00:00:00");
    expect(edits).toEqual([]);
    await pointer(middle, "pointercancel", 51);
    expect(lane.querySelector(".cut-insertion")).toBeNull();
    expect(edits).toEqual([]);

    await pointer(middle, "pointerdown", 250);
    await pointer(middle, "pointermove", 649);
    expect(lane.textContent).toContain("第 3 段 · 00:00:04:00");
    expect(edits).toEqual([]);
    await pointer(middle, "pointerup", 649);
    await act(async () => middle.dispatchEvent(new dom.MouseEvent("click", { bubbles: true, detail: 1, clientX: 649 }) as unknown as Event));
    expect(edits).toEqual([{ type: "move", id: "middle", to: 2 }]);
    expect(seeks.at(-1)).toBe(5000);
});

test("副轨片尾吸附并单次提交，方向键可逐帧微调", async () => {
    const onMove = mock((_time: number) => {});
    const onOpen = mock(() => {});
    await act(async () =>
        root.render(
            <div>
                <CutTimedBlock start={1000} length={500} duration={6000} maxStart={5500} anchors={[3000]} className="cut-caption-block" label="编辑字幕" disabled={false} onOpen={onOpen} onMove={onMove}>
                    对白
                </CutTimedBlock>
            </div>,
        ),
    );
    const block = host.querySelector("button")!;
    bounds(block.parentElement!, 50, 600);
    await pointer(block, "pointerdown", 160);
    await pointer(block, "pointermove", 308);
    expect(block.querySelector("output")?.textContent).toBe("00:00:02:15");
    expect(onMove).not.toHaveBeenCalled();
    await pointer(block, "pointerup", 308);
    await act(async () => block.dispatchEvent(new dom.MouseEvent("click", { bubbles: true, detail: 1 }) as unknown as Event));
    expect(onMove.mock.calls).toEqual([[2500]]);
    expect(onOpen).not.toHaveBeenCalled();
    await act(async () => block.dispatchEvent(new dom.KeyboardEvent("keydown", { bubbles: true, key: "ArrowRight" }) as unknown as Event));
    expect(onMove.mock.calls.at(-1)).toEqual([1033]);
});
