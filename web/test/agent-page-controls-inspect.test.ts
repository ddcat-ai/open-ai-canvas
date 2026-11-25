import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import { agentCommandRef, applyAgentPageControl } from "../src/lib/agent-page-controls";

test("读取密集页面时，回执符合服务端上限并保留已登记的操作", () => {
    const browser = new Window();
    const originals = new Map<string, PropertyDescriptor | undefined>();
    for (const [key, value] of Object.entries({ HTMLInputElement: browser.HTMLInputElement, HTMLTextAreaElement: browser.HTMLTextAreaElement, HTMLSelectElement: browser.HTMLSelectElement, getComputedStyle: browser.getComputedStyle.bind(browser) })) {
        originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
        Object.defineProperty(globalThis, key, { configurable: true, value });
    }
    try {
        const addButton = (label: string) => {
            const button = browser.document.createElement("button");
            button.textContent = label;
            button.style.visibility = "visible";
            Object.defineProperty(button, "getClientRects", { value: () => [{ width: 40, height: 20 }] });
            browser.document.body.append(button);
            return button;
        };
        const inspect = () => applyAgentPageControl({ action: "inspect", label: "" }, undefined, browser.document as unknown as Document).observation;
        addButton("🎥".repeat(200));
        addButton("影".repeat(201));
        expect(inspect()?.controls?.map((control) => control.label)).toEqual(["🎥".repeat(200)]);
        for (let index = 0; index < 105; index++) addButton(`分集 ${index}`);
        addButton("分集 0");
        const command = addButton("返回作品列表");
        agentCommandRef("projects")(command as unknown as HTMLElement);
        const result = inspect();
        expect(result?.controls).toHaveLength(100);
        expect(result?.controls?.[0]).toEqual({ label: "返回作品列表", type: "button", executable: true });
        expect(result?.message).toContain("108 个操作位置，本次列出 100 个");
    } finally {
        for (const [key, descriptor] of originals) {
            if (descriptor) Object.defineProperty(globalThis, key, descriptor);
            else Reflect.deleteProperty(globalThis, key);
        }
        void browser.happyDOM.close();
    }
});
