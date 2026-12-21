import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CloudAgentChatMessage } from "../src/components/canvas/canvas-cloud-agent-chat-ui";
import { applyAgentEvent } from "../src/lib/canvas/cloud-agent-events";
import { agentQuestionMode, pendingAgentQuestion } from "../src/lib/canvas/cloud-agent-plan";
import { canvasThemes } from "../src/lib/canvas-theme";

// 这里只测不依赖 React onChange 的行为。「其它」一栏的输入模拟放在 test/fixtures/agent-sidebar-presentation.harness.tsx：
// React DOM 是否为原生 input 事件派发 onChange，在它第一次被求值时就按当时有没有 window.document 定死了；
// bun 把所有测试文件放在同一进程里，只要有别的文件抢先加载它，这里的输入模拟就会随文件求值顺序时灵时不灵。

// DOM 全局变量在 beforeAll 里装、afterAll 里拆，依赖它的模块也在装好之后才加载，不放在模块顶层：
// 按用例名过滤时，文件里没有命中的用例就不执行钩子，顶层装上的 DOM 会留在共享进程里，
// 后面的文件第一次加载 @vidstack/react、file-saver 这类按 window 判断运行环境的依赖时就会出错。
let dom: Window;
let originals: Map<string, PropertyDescriptor | undefined>;
let act: typeof import("react").act;
let createRoot: typeof import("react-dom/client").createRoot;
let AgentChoiceQuestionCard: typeof import("../src/components/canvas/canvas-agent-choice-question-card").AgentChoiceQuestionCard;
beforeAll(async () => {
    dom = new Window({ url: "http://localhost/" });
    originals = new Map();
    for (const [key, value] of Object.entries({
        window: dom,
        document: dom.document,
        navigator: dom.navigator,
        HTMLElement: dom.HTMLElement,
        Element: dom.Element,
        Node: dom.Node,
        SVGElement: dom.SVGElement,
        getComputedStyle: dom.getComputedStyle.bind(dom),
        IS_REACT_ACT_ENVIRONMENT: true,
    })) {
        originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
        Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    }
    ({ act } = await import("react"));
    ({ createRoot } = await import("react-dom/client"));
    ({ AgentChoiceQuestionCard } = await import("../src/components/canvas/canvas-agent-choice-question-card"));
});
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

/** 按后端 `user_question` 事件的原样载荷走一遍归约，拿到面板实际会渲染的那道题。 */
function asked(options: Array<Record<string, unknown>>, extra: Record<string, unknown> = {}) {
    let messages: CloudAgentChatMessage[] = [];
    applyAgentEvent(
        {
            eventId: "run-1:2",
            runId: "run-1",
            seq: 2,
            type: "user_question",
            payload: { phase: "question", kind: "choice", question: "先做哪一步？", questionId: "first-step", options, allowFreeform: true, round: 1, maxRounds: 2, ...extra },
            createdAt: "2026-12-13T00:00:00Z",
        },
        (update) => {
            messages = typeof update === "function" ? update(messages) : update;
        },
        () => {},
        () => {},
    );
    const question = pendingAgentQuestion(messages)!;
    return { question, mode: agentQuestionMode(question) };
}

const options = [{ label: "直接开始" }, { label: "先出分镜", recommended: true }, { label: "先定风格", detail: "先对齐美术方向" }];
type Question = ReturnType<typeof asked>["question"];

async function cardFixture(question: Question, disabled = false) {
    const host = document.createElement("div");
    document.body.append(host);
    const errors: unknown[] = [];
    const answers: string[] = [];
    let ignored = 0;
    const root = createRoot(host, { onUncaughtError: (error) => errors.push(error) });
    const render = (next: Question, nextDisabled = disabled) =>
        act(async () => root.render(<AgentChoiceQuestionCard question={next} theme={canvasThemes.light} disabled={nextDisabled} onAnswer={(answer) => answers.push(answer)} onIgnore={() => (ignored += 1)} />));
    const dispose = async () => {
        await act(async () => root.unmount());
        host.remove();
    };
    try {
        await render(question);
        return { host, errors, answers, render, dispose, ignored: () => ignored };
    } catch (error) {
        await dispose();
        throw error;
    }
}

const optionButtons = (host: HTMLElement) => Array.from(host.querySelectorAll<HTMLButtonElement>(".agent-choice-question-option:not(.agent-choice-question-free)"));
const pressedLabels = (host: HTMLElement) =>
    optionButtons(host)
        .filter((button) => button.getAttribute("aria-pressed") === "true")
        .map((button) => button.querySelector(".agent-choice-question-option-text")!.textContent);
const footerButton = (host: HTMLElement, text: string) => Array.from(host.querySelectorAll<HTMLButtonElement>("button")).find((item) => item.textContent === text)!;
const freeRow = (host: HTMLElement) => host.querySelector<HTMLElement>(".agent-choice-question-free")!;

describe("ask_user 单选提问卡", () => {
    test("事件里的 recommended 被保留下来，这道题按单选形态渲染", async () => {
        const { question, mode } = asked(options);
        expect(mode).toBe("choice");
        expect(question.options).toEqual([
            { label: "直接开始", recommended: false },
            { label: "先出分镜", recommended: true },
            { label: "先定风格", detail: "先对齐美术方向", recommended: false },
        ]);
        const fixture = await cardFixture(question);
        try {
            expect(fixture.host.textContent).toContain("先做哪一步？");
        } finally {
            await fixture.dispose();
        }
    });

    test("预选模型标记的推荐项；都没标时预选第一项", async () => {
        const recommended = await cardFixture(asked(options).question);
        let plain: Awaited<ReturnType<typeof cardFixture>> | undefined;
        try {
            expect(pressedLabels(recommended.host)).toEqual(["先出分镜"]);
            plain = await cardFixture(asked([{ label: "直接开始" }, { label: "先出分镜" }]).question);
            expect(pressedLabels(plain.host)).toEqual(["直接开始"]);
        } finally {
            await recommended.dispose();
            await plain?.dispose();
        }
    });

    test("点选项只是选中，不会直接发送；点「继续」才把选中的那一项发出去", async () => {
        const fixture = await cardFixture(asked(options).question);
        try {
            await act(async () => optionButtons(fixture.host)[2].click());
            expect(fixture.answers).toEqual([]);
            expect(pressedLabels(fixture.host)).toEqual(["先定风格"]);
            await act(async () => footerButton(fixture.host, "继续").click());
            expect(fixture.answers).toEqual(["先定风格"]);
        } finally {
            await fixture.dispose();
        }
    });

    test("什么都不改直接「继续」：发出预选的推荐项", async () => {
        const fixture = await cardFixture(asked(options).question);
        try {
            await act(async () => footerButton(fixture.host, "继续").click());
            expect(fixture.answers).toEqual(["先出分镜"]);
        } finally {
            await fixture.dispose();
        }
    });

    test("只聚焦「其它」而没输入内容时不算改选，「继续」发送的仍是选中的选项", async () => {
        const fixture = await cardFixture(asked(options).question);
        try {
            const input = fixture.host.querySelector<HTMLInputElement>(".agent-choice-question-input")!;
            await act(async () => input.dispatchEvent(new dom.FocusEvent("focusin", { bubbles: true })));
            expect(freeRow(fixture.host).hasAttribute("data-active")).toBe(false);
            expect(input.getAttribute("aria-label")).toBe("其它，请直接输入");
            expect(pressedLabels(fixture.host)).toEqual(["先出分镜"]);
            await act(async () => footerButton(fixture.host, "继续").click());
            expect(fixture.answers).toEqual(["先出分镜"]);
        } finally {
            await fixture.dispose();
        }
    });

    test("「忽略」只收起这道题，不发送任何答案", async () => {
        const fixture = await cardFixture(asked(options).question);
        try {
            await act(async () => footerButton(fixture.host, "忽略").click());
            expect(fixture.ignored()).toBe(1);
            expect(fixture.answers).toEqual([]);
        } finally {
            await fixture.dispose();
        }
    });

    test("模型声明不接受自由输入时，没有「其它」一栏", async () => {
        const fixture = await cardFixture(asked(options, { allowFreeform: false }).question);
        try {
            expect(freeRow(fixture.host)).toBeNull();
            expect(optionButtons(fixture.host)).toHaveLength(3);
        } finally {
            await fixture.dispose();
        }
    });

    test("禁用时不能选、不能提交也不能忽略", async () => {
        const fixture = await cardFixture(asked(options).question, true);
        try {
            expect(Array.from(fixture.host.querySelectorAll<HTMLButtonElement>("button")).every((item) => item.disabled)).toBe(true);
            expect(fixture.host.querySelector<HTMLInputElement>(".agent-choice-question-input")!.disabled).toBe(true);
            await act(async () => footerButton(fixture.host, "继续").click());
            await act(async () => footerButton(fixture.host, "忽略").click());
            await act(async () => optionButtons(fixture.host)[0].click());
            expect(fixture.answers).toEqual([]);
            expect(fixture.ignored()).toBe(0);
            expect(pressedLabels(fixture.host)).toEqual(["先出分镜"]);
        } finally {
            await fixture.dispose();
        }
    });

    test("选项都在滚动区里，「忽略」和「继续」固定在滚动区外", async () => {
        const fixture = await cardFixture(asked(Array.from({ length: 6 }, (_, index) => ({ label: `方向 ${index + 1}` }))).question);
        try {
            const scroll = fixture.host.querySelector(".agent-choice-question-options")!;
            expect(scroll.getAttribute("data-canvas-wheel-scroll")).not.toBeNull();
            expect(scroll.contains(optionButtons(fixture.host)[5])).toBe(true);
            expect(scroll.contains(footerButton(fixture.host, "继续"))).toBe(false);
            expect(scroll.contains(footerButton(fixture.host, "忽略"))).toBe(false);
        } finally {
            await fixture.dispose();
        }
    });

    test("换一道题后，选中状态从头开始", async () => {
        const second = asked([{ label: "直接出片", recommended: true }, { label: "再确认一次" }], { questionId: "second-step", question: "现在出片吗？" }).question;
        const fixture = await cardFixture(asked(options).question);
        try {
            await act(async () => optionButtons(fixture.host)[2].click());
            await fixture.render(second);
            expect(fixture.host.textContent).toContain("现在出片吗？");
            expect(pressedLabels(fixture.host)).toEqual(["直接出片"]);
            expect(fixture.errors).toEqual([]);
        } finally {
            await fixture.dispose();
        }
    });
});
